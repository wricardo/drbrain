package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPostRetriesTransientSessionLoss(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			json.NewEncoder(w).Encode(map[string]any{
				"errors": []map[string]string{{"message": `session "x" not found`}},
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"ok": true}})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "x", "t")
	c.HTTP = srv.Client()
	c.RetryDelay = time.Millisecond
	if _, err := c.post(context.Background(), `{ ok }`, nil); err != nil {
		t.Fatalf("post after transient loss: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestPostDoesNotRetryARealError(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		json.NewEncoder(w).Encode(map[string]any{
			"errors": []map[string]string{{"message": "invalid argument"}},
		})
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "x", "t")
	c.HTTP = srv.Client()
	c.RetryDelay = time.Millisecond
	if _, err := c.post(context.Background(), `{ ok }`, nil); err == nil {
		t.Fatal("expected the invalid-argument error")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
