// Chat-model client. One request per turn: the system message (rules and the
// static city, stable for the session so the provider can cache it) and one
// user message with the turn, answered through Chat Completions with a strict
// JSON schema that holds this turn's action plan.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultModel = "deepseek-v4.1-flash"
	// goChatURL is OpenCode Go's OpenAI-compatible Chat Completions endpoint.
	goChatURL = "https://opencode.ai/inference/go/openai/v1/chat/completions"
)

// Usage is what one request cost.
type Usage struct {
	InputTokens     int
	CachedTokens    int
	OutputTokens    int
	ReasoningTokens int
	Cost            float64
}

// LLMClient holds the credentials and the model for one run.
type LLMClient struct {
	Model   string
	Effort  string // reasoning_effort; "" leaves the provider default
	Key     string
	URL     string
	Session string // x-opencode-session: stable per play session for routing and prompt caching
	HTTP    *http.Client
	// Retries is how many attempts one turn gets even if the deadline would
	// allow more, so a fast-failing provider cannot spin.
	Retries int
	// calls counts provider requests, failed attempts included, which is what
	// quota and billing see. Single-goroutine player, so no lock.
	calls int
}

// Calls reports how many provider requests this run has made.
func (c *LLMClient) Calls() int { return c.calls }

// sessionHeader is the x-opencode-session value for one play session: stable
// across turns and resumes, so the provider routes and caches consistently.
func sessionHeader(playID string) string { return "ses_drbrain_delivery_llm_" + playID }

func NewLLMClient(model, effort string) (*LLMClient, error) {
	// Work from the player directory, the repo root, or next to the binary.
	_ = loadDotEnv(".env")
	_ = loadDotEnv("exp_players/delivery_llm/.env")
	if exe, err := os.Executable(); err == nil {
		_ = loadDotEnv(filepath.Join(filepath.Dir(exe), ".env"))
	}
	key := ""
	for _, name := range []string{"OPENCODEGO_KEY", "OPENCODE_API_KEY"} {
		if v := os.Getenv(name); v != "" {
			key = v
			break
		}
	}
	if key == "" {
		return nil, errors.New("no OpenCode Go API key: set OPENCODEGO_KEY or OPENCODE_API_KEY in .env or the environment")
	}
	url := os.Getenv("LLM_CHAT_URL")
	if url == "" {
		url = goChatURL
	}
	timeout := 300
	if v := os.Getenv("LLM_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			timeout = n
		}
	}
	retries := 2
	if v := os.Getenv("LLM_RETRIES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			retries = n
		}
	}
	return &LLMClient{
		Model:   model,
		Effort:  effort,
		Key:     key,
		URL:     url,
		HTTP:    &http.Client{Timeout: time.Duration(timeout) * time.Second},
		Retries: retries,
	}, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model           string         `json:"model"`
	Messages        []chatMessage  `json:"messages"`
	ResponseFormat  responseFormat `json:"response_format"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string         `json:"name"`
	Strict bool           `json:"strict"`
	Schema map[string]any `json:"schema"`
}

// askOnce sends one turn and returns the reply text, the model that answered
// and the usage.
// httpError is a non-200 reply with the provider's own words and, when it sent
// one, how long it wants the caller to wait.
type httpError struct {
	Status     string
	Body       string
	RetryAfter time.Duration
}

func (e *httpError) Error() string { return e.Status + ": " + e.Body }

// parseRetryAfter reads a Retry-After header in seconds. A missing or malformed
// value is 0, leaving the caller's own backoff in charge.
func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 0
}

// retryable reports whether a failure is worth another attempt.
//
// An HTTP reply is judged by its meaning: a rate limit, an overloaded provider
// or a 5xx is worth another try, a rejected model, a bad key or an empty
// balance never is. Anything else is a transport or decode failure — a
// connection reset, a stalled read, a reply that does not parse — and those are
// all worth another try. Listing transport messages instead was the bug: the
// provider resets connections under load, "connection reset by peer" matched no
// entry, and every turn ended the run after a single attempt.
func retryable(err error) bool {
	if err == nil {
		return false
	}
	// Asking again cannot change any of these: the account's plan, its balance,
	// its privacy settings, its key, or the free tier's daily allowance.
	permanent := []string{
		"isn't included in opencode go", "not included in opencode go",
		"insufficient balance", "freeusagelimiterror", "free usage limit",
		"trains on request data", "invalid api key", "unauthorized",
	}
	var he *httpError
	if errors.As(err, &he) {
		body := strings.ToLower(he.Body)
		for _, p := range permanent {
			if strings.Contains(body, p) {
				return false
			}
		}
		switch {
		case strings.Contains(he.Status, "429"):
			return true
		case len(he.Status) >= 3 && he.Status[0] == '5':
			return true
		}
		for _, transient := range []string{"overloaded", "rate limit", "try again", "temporarily"} {
			if strings.Contains(body, transient) {
				return true
			}
		}
		return false
	}
	// Context cancellation is the caller stopping, not the provider failing.
	if errors.Is(err, context.Canceled) {
		return false
	}
	// A transport failure (reset, EOF, timeout) or a reply that does not decode
	// is worth another try: the provider is reachable in general and this one
	// request was not.
	return true
}

func (c *LLMClient) askOnce(ctx context.Context, system, user string, schema map[string]any) (string, string, Usage, error) {
	body, err := json.Marshal(chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		ResponseFormat:  responseFormat{Type: "json_schema", JSONSchema: jsonSchema{Name: "plan", Strict: true, Schema: schema}},
		ReasoningEffort: c.Effort,
	})
	if err != nil {
		return "", "", Usage{}, err
	}

	c.calls++
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return "", "", Usage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "drbrain-llmplayer/2.0")
	req.Header.Set("x-opencode-session", c.Session)

	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", "", Usage{}, err
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return "", "", Usage{}, err
	}
	if res.StatusCode != http.StatusOK {
		return "", "", Usage{}, &httpError{
			Status:     res.Status,
			Body:       strings.TrimSpace(string(payload)),
			RetryAfter: parseRetryAfter(res.Header.Get("Retry-After")),
		}
	}

	var wire struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens        int     `json:"prompt_tokens"`
			CompletionTokens    int     `json:"completion_tokens"`
			Cost                float64 `json:"cost"`
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionTokensDetails struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
			OpenCode struct {
				ListCost *float64 `json:"list_cost"`
			} `json:"opencode"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return "", "", Usage{}, fmt.Errorf("decoding response: %w", err)
	}
	if len(wire.Choices) == 0 {
		return "", "", Usage{}, fmt.Errorf("response has no choices: %s", strings.TrimSpace(string(payload)))
	}
	u := Usage{
		InputTokens:     wire.Usage.PromptTokens,
		CachedTokens:    wire.Usage.PromptTokensDetails.CachedTokens,
		OutputTokens:    wire.Usage.CompletionTokens,
		ReasoningTokens: wire.Usage.CompletionTokensDetails.ReasoningTokens,
		Cost:            wire.Usage.Cost,
	}
	if wire.Usage.OpenCode.ListCost != nil {
		u.Cost = *wire.Usage.OpenCode.ListCost
	}
	model := wire.Model
	if model == "" {
		model = c.Model
	}
	if fr := wire.Choices[0].FinishReason; fr != "" && fr != "stop" {
		return "", model, u, fmt.Errorf("reply ended with finish_reason %s", fr)
	}
	return wire.Choices[0].Message.Content, model, u, nil
}

// askPlan asks and parses the reply into a plan. One loop, bounded by the
// deadline, owns every retry: a timeout, a 429, an overloaded provider, a
// dropped connection or a reply that does not decode. Retrying inside both the
// request and the parse used to give one turn 25 provider calls, which is what
// turned a rate limit into a stalled run.
func (c *LLMClient) askPlan(ctx context.Context, system, user string, schema map[string]any, spec planSpec) (Plan, []string, string, Usage, string, error) {
	var lastErr error
	var lastUsage Usage
	for attempt := 1; ; attempt++ {
		content, model, usage, err := c.askOnce(ctx, system, user, schema)
		if err == nil {
			var plan Plan
			var dropped []string
			plan, dropped, err = parsePlan(content, spec)
			if err == nil {
				return plan, dropped, model, usage, content, nil
			}
		}
		lastErr, lastUsage = err, usage
		wait := backoff(attempt, err)
		if !retryable(err) || attempt > c.Retries+1 {
			break
		}
		// Stop when the next wait cannot fit in the turn's budget: a run that
		// sleeps past its context ends here anyway, and saying so is clearer
		// than a bare "context deadline exceeded".
		if dl, ok := ctx.Deadline(); ok && time.Until(dl) < wait {
			errorf("  turn attempt %d failed (%v); %s left, not enough for another try", attempt, err, time.Until(dl).Round(time.Second))
			break
		}
		errorf("  turn attempt %d failed (%v); retrying in %s", attempt, err, wait)
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return Plan{}, nil, "", lastUsage, "", lastErr
		}
	}
	return Plan{}, nil, "", lastUsage, "", lastErr
}

// backoff is how long to wait before the next attempt. A provider that says
// Retry-After is believed (capped, so a long value cannot outlive the turn);
// otherwise the wait doubles from 15s.
func backoff(attempt int, err error) time.Duration {
	var he *httpError
	if errors.As(err, &he) && he.RetryAfter > 0 {
		return min(he.RetryAfter, 120*time.Second)
	}
	wait := 15 * time.Second << min(attempt-1, 4)
	return min(wait, 240*time.Second)
}

// askTimeout is the wall-clock budget for one turn, including its retries.
func askTimeout(c *LLMClient) time.Duration {
	if c.HTTP == nil || c.HTTP.Timeout <= 0 {
		return 5 * time.Minute
	}
	// One slow request plus room for a rate-limited retry inside the same turn.
	return c.HTTP.Timeout + 5*time.Minute
}

// loadDotEnv sets variables from a .env file without overriding the real
// environment. Missing file is not an error.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, value)
		}
	}
	return scanner.Err()
}
