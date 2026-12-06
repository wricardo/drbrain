package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// jevServer answers one question per call with the supplied answers and
// records the request it saw.
func jevServer(t *testing.T, answers map[string]any, seen *map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if seen != nil {
			*seen = req
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model":   "test-jev",
			"answers": answers,
			"usage":   map[string]any{"input_tokens": 10, "output_tokens": 2, "cost": 0.001},
		})
	}))
}

func testClient(t *testing.T, srv *httptest.Server) *JevClient {
	t.Helper()
	return &JevClient{Model: "test-jev", Key: "k", BaseURL: srv.URL, HTTP: srv.Client()}
}

func TestDecideTargetMapsAnswerToDestination(t *testing.T) {
	var seen map[string]any
	srv := jevServer(t, map[string]any{
		"target": map[string]any{"type": "choice", "choice": "1,0", "probabilities": map[string]float64{"1,0": 0.9}},
	}, &seen)
	defer srv.Close()

	g, w := testState()
	dests := destinations(g, w, 3)
	target, res, err := testClient(t, srv).DecideTarget(context.Background(), "state text", dests)
	if err != nil {
		t.Fatal(err)
	}
	if target.P != (point{1, 0}) || target.Kind != "park" {
		t.Fatalf("target = %+v, want park at (1,0)", target)
	}
	if res.Usage.InputTokens != 10 {
		t.Fatalf("usage not captured: %+v", res.Usage)
	}
	if seen["state"] != "state text" {
		t.Fatalf("state sent = %v", seen["state"])
	}
	questions, _ := seen["questions"].(map[string]any)
	targetQ, _ := questions["target"].(map[string]any)
	criteria, _ := targetQ["criteria"].(map[string]any)
	if _, ok := criteria["1,0"]; !ok {
		t.Fatalf("park criterion missing: %+v", criteria)
	}
	if _, ok := criteria["2,1"]; !ok {
		t.Fatalf("charger criterion missing: %+v", criteria)
	}
}

func TestDecideTargetRejectsUnlistedCell(t *testing.T) {
	srv := jevServer(t, map[string]any{
		"target": map[string]any{"type": "choice", "choice": "99,99"},
	}, nil)
	defer srv.Close()

	g, w := testState()
	_, _, err := testClient(t, srv).DecideTarget(context.Background(), "state", destinations(g, w, 3))
	if err == nil || !strings.Contains(err.Error(), "not one of the offered") {
		t.Fatalf("err = %v, want an unlisted-destination error", err)
	}
}

func TestDecideTargetRequiresAnAnswer(t *testing.T) {
	srv := jevServer(t, map[string]any{}, nil)
	defer srv.Close()

	g, w := testState()
	_, _, err := testClient(t, srv).DecideTarget(context.Background(), "state", destinations(g, w, 3))
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("err = %v, want a missing-answer error", err)
	}
}

func TestDecideAgain(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    float64
		want bool
	}{
		{"restart", 0.8, true},
		{"stop", 0.2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := jevServer(t, map[string]any{
				"again": map[string]any{"type": "noul", "noul": tc.p},
			}, nil)
			defer srv.Close()
			got, _, err := testClient(t, srv).DecideAgain(context.Background(), "ended")
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("again = %v, want %v", got, tc.want)
			}
		})
	}
}
