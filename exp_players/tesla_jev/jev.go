// Jev (TypeSafe System One) typed-question client, adapted from
// ~/go/src/github.com/wricardo/jevhelloworld. Unlike a chat model, Jev answers
// typed questions (choice / score / noul) about a text state; the player turns
// those answers into game actions.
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
	"strings"
	"time"
)

const (
	ModelJev113Free = "jev-1.13-free"
	ModelJev113     = "jev-1.13"
	ModelJev114     = "jev-1.14"
	ModelJevLatest  = "jev-latest"
)

func jevEndpoint(model string) string {
	// Go covers Jev 1.14; 1.13 and the free model live on the Console path.
	if model == ModelJev114 || model == ModelJevLatest {
		return "https://opencode.ai/inference/go/systemone/v1/systemone"
	}
	return "https://opencode.ai/inference/systemone/v1/systemone"
}

type Question interface {
	questionType() string
	json.Marshaler
}

type Noul struct{ Instructions string }

func (Noul) questionType() string { return "noul" }

func (q Noul) MarshalJSON() ([]byte, error) {
	if err := requireInstructions("noul", q.Instructions); err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Type         string `json:"type"`
		Instructions string `json:"instructions"`
	}{"noul", q.Instructions})
}

type Choice struct {
	Instructions string
	Criteria     map[string]string
}

func (Choice) questionType() string { return "choice" }

func (q Choice) MarshalJSON() ([]byte, error) {
	if err := requireInstructions("choice", q.Instructions); err != nil {
		return nil, err
	}
	if len(q.Criteria) == 0 {
		return nil, errors.New("choice: criteria must contain at least one option")
	}
	return json.Marshal(struct {
		Type         string            `json:"type"`
		Instructions string            `json:"instructions"`
		Criteria     map[string]string `json:"criteria"`
	}{"choice", q.Instructions, q.Criteria})
}

func requireInstructions(kind, instructions string) error {
	if strings.TrimSpace(instructions) == "" {
		return fmt.Errorf("%s: instructions are empty", kind)
	}
	return nil
}

type JevRequest struct {
	Model     string              `json:"model"`
	State     string              `json:"state"`
	Questions map[string]Question `json:"questions"`
}

type JevUsage struct {
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	Cost         float64 `json:"cost"`
}

type JevAnswer interface {
	answerType() string
	fmt.Stringer
}

type NoulAnswer struct{ P float64 }

func (NoulAnswer) answerType() string { return "noul" }
func (a NoulAnswer) String() string   { return fmt.Sprintf("p=%.3f", a.P) }

type ChoiceAnswer struct {
	Choice        string
	Confidence    *float64
	Probabilities map[string]float64
}

func (ChoiceAnswer) answerType() string { return "choice" }

func (a ChoiceAnswer) String() string {
	return fmt.Sprintf("%q p=%.3f", a.Choice, a.Prob(a.Choice))
}

func (a ChoiceAnswer) Prob(choice string) float64 {
	if a.Probabilities == nil {
		if a.Choice == choice {
			return 1
		}
		return 0
	}
	return a.Probabilities[choice]
}

type JevResult struct {
	Model   string
	Answers map[string]JevAnswer
	Usage   JevUsage
}

type rawAnswer struct {
	Type          string             `json:"type"`
	Noul          *float64           `json:"noul"`
	Choice        string             `json:"choice"`
	Confidence    *float64           `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities"`
}

func (r rawAnswer) answer() (JevAnswer, error) {
	switch r.Type {
	case "noul":
		if r.Noul == nil {
			return nil, errors.New("noul answer has no noul value")
		}
		return NoulAnswer{P: *r.Noul}, nil
	case "choice":
		if r.Choice == "" {
			return nil, errors.New("choice answer has no choice value")
		}
		return ChoiceAnswer{Choice: r.Choice, Confidence: r.Confidence, Probabilities: r.Probabilities}, nil
	case "box":
		return nil, errors.New("box answers are not supported")
	default:
		return nil, fmt.Errorf("unknown answer type %q", r.Type)
	}
}

// JevClient holds the credentials and default model. Fallback is used once,
// with a log line, when the provider rejects the configured model with
// "isn't included in OpenCode Go" (the free tier is not on every key).
type JevClient struct {
	Model    string
	Fallback string
	Key      string
	BaseURL  string
	HTTP     *http.Client
	// calls counts provider requests, fallback retries and failed attempts
	// included, which is what quota and billing see. Single-goroutine player, so
	// no lock.
	calls int
	usage JevUsage
	// RetryDelay spaces transient retries (dropped connections, timeouts,
	// provider 5xx). Zero means the default.
	RetryDelay time.Duration
}

// Calls reports how many provider requests this run has made.
func (j *JevClient) Calls() int { return j.calls }

// Usage returns the provider usage accumulated over this run.
func (j *JevClient) Usage() JevUsage { return j.usage }

func NewJevClient(model, fallback string) (*JevClient, error) {
	// Work from the player directory, the repo root, or next to the binary.
	_ = loadDotEnv(".env")
	_ = loadDotEnv("exp_players/delivery_jev/.env")
	if exe, err := os.Executable(); err == nil {
		_ = loadDotEnv(filepath.Join(filepath.Dir(exe), ".env"))
	}
	baseURL := os.Getenv("JEV_BASE_URL")
	key := ""
	for _, name := range []string{"OPENCODEGO_KEY", "OPENCODE_API_KEY", "TYPESAFE_API_KEY"} {
		if v := os.Getenv(name); v != "" {
			key = v
			break
		}
	}
	if key == "" {
		return nil, errors.New("no Jev API key: set OPENCODEGO_KEY, OPENCODE_API_KEY or TYPESAFE_API_KEY in .env or the environment")
	}
	return &JevClient{
		Model:    model,
		Fallback: fallback,
		Key:      key,
		BaseURL:  baseURL,
		HTTP:     &http.Client{Timeout: 90 * time.Second},
	}, nil
}

func (j *JevClient) Ask(ctx context.Context, state string, qs map[string]Question) (*JevResult, error) {
	res, err := j.ask(ctx, j.Model, state, qs)
	if err != nil && j.Fallback != "" && j.Fallback != j.Model && modelRejected(err) {
		errorf("jev: model %s rejected by provider (%v); falling back to %s", j.Model, err, j.Fallback)
		j.Model = j.Fallback
		res, err = j.ask(ctx, j.Model, state, qs)
	}
	return res, err
}

func modelRejected(err error) bool {
	return strings.Contains(err.Error(), "isn't included in OpenCode Go") ||
		strings.Contains(err.Error(), "is not included in OpenCode Go")
}

// ask retries transient provider failures; a dropped connection must not end a
// long game. Real errors (auth, bad request, model rejection) are returned at
// once so the caller can fall back or stop.
func (j *JevClient) ask(ctx context.Context, model, state string, qs map[string]Question) (*JevResult, error) {
	delay := j.RetryDelay
	if delay <= 0 {
		delay = time.Second
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		res, err := j.askOnce(ctx, model, state, qs)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if !jevTransient(err) || ctx.Err() != nil {
			return nil, err
		}
		time.Sleep(time.Duration(attempt+1) * delay)
	}
	return nil, lastErr
}

// jevTransient reports failures worth retrying: dropped transport and
// temporary provider-side errors. A model rejection or a 4xx is not.
func jevTransient(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	for _, frag := range []string{
		"connection reset", "connection refused", "unexpected EOF", "EOF",
		"timeout", "Timeout", "temporarily unavailable",
		"500 Internal Server Error", "502 Bad Gateway", "503 Service Unavailable", "504 Gateway Timeout",
	} {
		if strings.Contains(s, frag) {
			return true
		}
	}
	return false
}

func (j *JevClient) askOnce(ctx context.Context, model, state string, qs map[string]Question) (*JevResult, error) {
	j.calls++
	body, err := json.Marshal(JevRequest{Model: model, State: state, Questions: qs})
	if err != nil {
		return nil, err
	}
	baseURL := j.BaseURL
	if baseURL == "" {
		baseURL = jevEndpoint(model)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+j.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "drbrain-jevplayer/1.0")

	res, err := j.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(payload)))
	}

	var wire struct {
		Model   string                     `json:"model"`
		Answers map[string]json.RawMessage `json:"answers"`
		Usage   JevUsage                   `json:"usage"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	j.usage.InputTokens += wire.Usage.InputTokens
	j.usage.OutputTokens += wire.Usage.OutputTokens
	j.usage.Cost += wire.Usage.Cost
	out := &JevResult{Model: wire.Model, Answers: make(map[string]JevAnswer, len(wire.Answers)), Usage: wire.Usage}
	for name, raw := range wire.Answers {
		var ra rawAnswer
		if err := json.Unmarshal(raw, &ra); err != nil {
			return nil, fmt.Errorf("answer %q: %w", name, err)
		}
		a, err := ra.answer()
		if err != nil {
			return nil, fmt.Errorf("answer %q: %w", name, err)
		}
		out.Answers[name] = a
	}
	return out, nil
}

// ChoiceOf / NoulOf make reads from JevResult total: a missing or mistyped
// answer is an error, not a silent zero that acts on the world.
func ChoiceOf(r *JevResult, name string) (ChoiceAnswer, error) {
	if r == nil {
		return ChoiceAnswer{}, errors.New("no jev result")
	}
	a, ok := r.Answers[name]
	if !ok {
		return ChoiceAnswer{}, fmt.Errorf("answer %q missing", name)
	}
	c, ok := a.(ChoiceAnswer)
	if !ok {
		return ChoiceAnswer{}, fmt.Errorf("answer %q is %s, want choice", name, a.answerType())
	}
	return c, nil
}

func NoulOf(r *JevResult, name string) (bool, float64, error) {
	if r == nil {
		return false, 0, errors.New("no jev result")
	}
	a, ok := r.Answers[name]
	if !ok {
		return false, 0, fmt.Errorf("answer %q missing", name)
	}
	n, ok := a.(NoulAnswer)
	if !ok {
		return false, 0, fmt.Errorf("answer %q is %s, want noul", name, a.answerType())
	}
	return n.P >= 0.5, n.P, nil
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
