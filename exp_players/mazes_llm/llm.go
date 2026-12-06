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

// llm.go is the chat-model transport: one OpenAI-compatible Chat Completions
// request per turn, answered through a strict JSON schema that holds the plan.
// It knows nothing about mazes; plan.go parses and checks the reply.

const (
	DefaultModel = "deepseek-v4.1-flash"
	// goChatURL is OpenCode Go's OpenAI-compatible Chat Completions endpoint.
	goChatURL = "https://opencode.ai/inference/go/openai/v1/chat/completions"
)

// Usage is what one request cost.
type Usage struct {
	InputTokens     int     `json:"input_tokens"`
	OutputTokens    int     `json:"output_tokens"`
	ReasoningTokens int     `json:"reasoning_tokens"`
	Cost            float64 `json:"cost"`
}

// LLMClient holds the credentials and the model for one run.
type LLMClient struct {
	Model   string
	Effort  string // reasoning_effort; "" leaves the provider default
	Key     string
	URL     string
	Session string // x-opencode-session: stable per play session
	HTTP    *http.Client
	Retries int
	calls   int
	usage   Usage
}

// Calls reports how many provider requests this run has made.
func (c *LLMClient) Calls() int { return c.calls }

// Usage returns the accumulated provider usage.
func (c *LLMClient) Usage() Usage { return c.usage }

// NewLLMClient loads credentials from .env or the environment.
func NewLLMClient(model, effort, playID string) (*LLMClient, error) {
	_ = loadDotEnv(".env")
	_ = loadDotEnv("exp_players/mazes_llm/.env")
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
	url := envOr("LLM_CHAT_URL", goChatURL)
	timeout := 180
	if n, err := strconv.Atoi(os.Getenv("LLM_TIMEOUT_SECONDS")); err == nil && n > 0 {
		timeout = n
	}
	retries := 2
	if n, err := strconv.Atoi(os.Getenv("LLM_RETRIES")); err == nil && n >= 0 {
		retries = n
	}
	return &LLMClient{
		Model:   model,
		Effort:  effort,
		Key:     key,
		URL:     url,
		Session: "ses_drbrain_mazes_llm_" + playID,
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

type httpError struct {
	Status     string
	Body       string
	RetryAfter time.Duration
}

func (e *httpError) Error() string { return e.Status + ": " + e.Body }

// retryable reports whether another attempt could succeed.
func retryable(err error) bool {
	if err == nil {
		return false
	}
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
		if strings.Contains(he.Status, "429") || (len(he.Status) >= 3 && he.Status[0] == '5') {
			return true
		}
		for _, transient := range []string{"overloaded", "rate limit", "try again", "temporarily"} {
			if strings.Contains(body, transient) {
				return true
			}
		}
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

// Ask sends one turn and returns the reply text, the answering model and usage.
func (c *LLMClient) Ask(ctx context.Context, system, user string, schema map[string]any) (string, string, Usage, error) {
	var lastErr error
	attempts := c.Retries + 1
	for attempt := 1; attempt <= attempts; attempt++ {
		content, model, usage, err := c.askOnce(ctx, system, user, schema)
		if err == nil {
			return content, model, usage, nil
		}
		lastErr = err
		if !retryable(err) || attempt == attempts {
			break
		}
		delay := time.Duration(attempt) * 2 * time.Second
		var he *httpError
		if errors.As(err, &he) && he.RetryAfter > 0 {
			delay = he.RetryAfter
		}
		errorf("llm: attempt %d failed (%v); retrying in %s", attempt, err, delay)
		select {
		case <-ctx.Done():
			return "", "", Usage{}, ctx.Err()
		case <-time.After(delay):
		}
	}
	return "", "", Usage{}, lastErr
}

func (c *LLMClient) askOnce(ctx context.Context, system, user string, schema map[string]any) (string, string, Usage, error) {
	body, err := json.Marshal(chatRequest{
		Model:           c.Model,
		Messages:        []chatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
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
	req.Header.Set("User-Agent", "drbrain-mazes-llmplayer/1.0")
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
		return "", "", Usage{}, &httpError{Status: res.Status, Body: strings.TrimSpace(string(payload))}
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
		} `json:"usage"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return "", "", Usage{}, fmt.Errorf("decoding response: %w", err)
	}
	if len(wire.Choices) == 0 {
		return "", "", Usage{}, fmt.Errorf("response has no choices: %s", strings.TrimSpace(string(payload)))
	}
	if fr := wire.Choices[0].FinishReason; fr != "" && fr != "stop" {
		return "", "", Usage{}, fmt.Errorf("reply ended with finish_reason %s", fr)
	}
	u := Usage{
		InputTokens:     wire.Usage.PromptTokens,
		OutputTokens:    wire.Usage.CompletionTokens,
		ReasoningTokens: wire.Usage.CompletionTokensDetails.ReasoningTokens,
		Cost:            wire.Usage.Cost,
	}
	c.usage.InputTokens += u.InputTokens
	c.usage.OutputTokens += u.OutputTokens
	c.usage.ReasoningTokens += u.ReasoningTokens
	c.usage.Cost += u.Cost
	model := wire.Model
	if model == "" {
		model = c.Model
	}
	return wire.Choices[0].Message.Content, model, u, nil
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

// envOr returns the environment value or the default.
func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
