package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestJevRetriesTransientProviderFailure(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			http.Error(w, "temporarily down", http.StatusServiceUnavailable)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"model": "test",
			"answers": map[string]any{
				"move": map[string]any{"type": "choice", "choice": "up"},
			},
		})
	}))
	defer srv.Close()

	c := &JevClient{Model: "test", Key: "k", BaseURL: srv.URL, HTTP: srv.Client(), RetryDelay: time.Millisecond}
	res, err := c.Ask(context.Background(), "state", map[string]Question{
		"move": Choice{Instructions: "go", Criteria: map[string]string{"up": "up"}},
	})
	if err != nil {
		t.Fatalf("ask after 503: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if _, err := ChoiceOf(res, "move"); err != nil {
		t.Fatal(err)
	}
}

func TestJevDoesNotRetryARealError(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.Error(w, "bad request", http.StatusBadRequest)
	}))
	defer srv.Close()

	c := &JevClient{Model: "test", Key: "k", BaseURL: srv.URL, HTTP: srv.Client(), RetryDelay: time.Millisecond}
	_, err := c.Ask(context.Background(), "state", map[string]Question{
		"move": Choice{Instructions: "go", Criteria: map[string]string{"up": "up"}},
	})
	if err == nil {
		t.Fatal("expected the 400 error")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
