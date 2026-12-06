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

func TestDecideTargetMapsAnswerToTheOfferedTarget(t *testing.T) {
	var seen map[string]any
	srv := jevServer(t, map[string]any{
		"target": map[string]any{"type": "choice", "choice": "U(1,1)"},
	}, &seen)
	defer srv.Close()

	s := sessionWith([]string{"SoF", "oUo"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	tg, res, err := testClient(t, srv).DecideTarget(context.Background(), "state text", visibleTargets(s, NewMemory()))
	if err != nil {
		t.Fatal(err)
	}
	if tg.Name() != "U(1,1)" {
		t.Fatalf("target = %q", tg.Name())
	}
	if res.Usage.InputTokens != 10 {
		t.Fatalf("usage not captured: %+v", res.Usage)
	}
	if seen["state"] != "state text" {
		t.Fatalf("state sent = %v", seen["state"])
	}
	questions, _ := seen["questions"].(map[string]any)
	question, _ := questions["target"].(map[string]any)
	criteria, _ := question["criteria"].(map[string]any)
	for _, want := range []string{"F(2,0)", "U(1,1)"} {
		if _, ok := criteria[want]; !ok {
			t.Fatalf("criteria missing %q: %+v", want, criteria)
		}
	}
}

func TestDecideTargetRejectsUnlistedTarget(t *testing.T) {
	srv := jevServer(t, map[string]any{
		"target": map[string]any{"type": "choice", "choice": "F(9,9)"},
	}, nil)
	defer srv.Close()

	s := sessionWith([]string{"SoF", "oUo"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	_, _, err := testClient(t, srv).DecideTarget(context.Background(), "state", visibleTargets(s, NewMemory()))
	if err == nil || !strings.Contains(err.Error(), "not one of the offered") {
		t.Fatalf("err = %v, want an unlisted-target error", err)
	}
}

func TestDecideTargetRequiresAnAnswer(t *testing.T) {
	srv := jevServer(t, map[string]any{}, nil)
	defer srv.Close()

	s := sessionWith([]string{"SoF", "oUo"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	_, _, err := testClient(t, srv).DecideTarget(context.Background(), "state", visibleTargets(s, NewMemory()))
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("err = %v, want a missing-answer error", err)
	}
}

func TestDecideTargetRefusesWhenNothingIsOffered(t *testing.T) {
	srv := jevServer(t, map[string]any{}, nil)
	defer srv.Close()

	if _, _, err := testClient(t, srv).DecideTarget(context.Background(), "state", nil); err == nil {
		t.Fatal("expected an error when there is nothing to ask about")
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

func TestTargetCriteriaNamesKeys(t *testing.T) {
	got := targetCriteria(Target{Glyph: 'a', Pos: at(0, 1, 2), Steps: 3})
	if !strings.Contains(got, "key a") || !strings.Contains(got, "opens every door A") {
		t.Fatalf("key criteria = %q", got)
	}
	if !strings.Contains(targetInstructions, "A door (A, B, C) is a wall") {
		t.Fatal("the target instructions do not explain doors")
	}
}
