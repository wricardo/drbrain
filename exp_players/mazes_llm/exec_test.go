package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fixtureSession is a 3x1 single-level session used by the execution tests.
func fixtureSession() *Session {
	return &Session{
		ID:   "s1",
		Map:  MapMeta{Name: "Test", LevelCount: 1, MaxMoves: 20},
		View: LevelView{Level: 0, LevelCount: 1, Rows: []string{"SooF"}},
		State: GameState{
			Pos:    at(0, 0, 0),
			Status: "PLAYING",
			Path:   []Position{at(0, 0, 0)},
		},
	}
}

// graphqlServer serves one fixture session and applies moves by advancing the
// position, so execution can be checked without the real engine.
func graphqlServer(t *testing.T, s *Session) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		var payload any
		switch {
		case strings.Contains(req.Query, "move("):
			dir, _ := req.Variables["dir"].(string)
			d, ok := directionByName(dir)
			if !ok {
				t.Errorf("bad dir %q", dir)
			}
			next := *s
			next.State.Pos = Position{Level: s.State.Pos.Level, X: s.State.Pos.X + d.Dx, Y: s.State.Pos.Y + d.Dy}
			next.State.Moves++
			next.State.Path = append(append([]Position{}, s.State.Path...), next.State.Pos)
			if tileOf(s.View.Rows, next.State.Pos.X, next.State.Pos.Y) == 'F' {
				next.State.Status = "WON"
			}
			*s = next
			payload = map[string]any{"mazes": map[string]any{"move": next}}
		case strings.Contains(req.Query, "reset("):
			fresh := fixtureSession()
			*s = *fresh
			payload = map[string]any{"mazes": map[string]any{"reset": fresh}}
		default:
			payload = map[string]any{"mazes": map[string]any{"session": s}}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": payload})
	}))
}

func directionByName(name string) (direction, bool) {
	for _, d := range directions {
		if strings.EqualFold(d.Name, name) {
			return d, true
		}
	}
	return direction{}, false
}

func TestExecutePlanGotoWalksAndRunsStop(t *testing.T) {
	s := fixtureSession()
	srv := graphqlServer(t, s)
	defer srv.Close()

	client := NewClient(srv.URL, s.ID, "tok")
	mem := NewMemory()
	mem.Observe(s.View)
	var recent []string
	plan := Plan{Actions: []Action{{Kind: "goto", Target: "F(3,0)"}}}
	next, results := executePlan(context.Background(), client, s, mem, plan, &recent)
	if !results[0].OK {
		t.Fatalf("results = %+v", results)
	}
	if next.State.Status != "WON" || next.State.Moves != 3 {
		t.Fatalf("session = %+v", next.State)
	}
	if len(recent) != 3 {
		t.Fatalf("recent moves = %v", recent)
	}
}

func TestExecutePlanRefusesUnknownTargetAndStops(t *testing.T) {
	s := fixtureSession()
	srv := graphqlServer(t, s)
	defer srv.Close()

	client := NewClient(srv.URL, s.ID, "tok")
	var recent []string
	plan := Plan{Actions: []Action{{Kind: "goto", Target: "F(9,9)"}, {Kind: "step", Dir: "RIGHT"}}}
	next, results := executePlan(context.Background(), client, s, NewMemory(), plan, &recent)
	if results[0].OK {
		t.Fatalf("unknown target accepted: %+v", results[0])
	}
	if !strings.Contains(results[0].Detail, "offered: F(3,0)") {
		t.Fatalf("refusal detail = %q", results[0].Detail)
	}
	if next.State.Moves != 0 {
		t.Fatalf("session moved after a refusal: %+v", next.State)
	}
	if len(results) != 2 || results[1].OK || !strings.Contains(results[1].Detail, "not reached") {
		t.Fatalf("second action = %+v", results[1])
	}
}

func TestParsePlanThenExecute(t *testing.T) {
	s := fixtureSession()
	srv := graphqlServer(t, s)
	defer srv.Close()

	plan, err := parsePlan(`{"read":"walk to finish","note":"","actions":[{"kind":"step","target":"","dir":"RIGHT"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	next, _ := executePlan(context.Background(), NewClient(srv.URL, s.ID, "tok"), s, NewMemory(), plan, nil)
	if next.State.Pos != at(0, 1, 0) {
		t.Fatalf("pos = %v", next.State.Pos)
	}
}

// llmServer answers one turn with the supplied JSON plan.
func llmServer(t *testing.T, plan string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model": "test-model",
			"choices": []any{map[string]any{
				"message":       map[string]any{"content": plan},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 2, "cost": 0.001},
		})
	}))
}

func TestPlayExecutesOneTurnThenStops(t *testing.T) {
	s := fixtureSession()
	gql := graphqlServer(t, s)
	defer gql.Close()

	// Turn 1 walks to F; turn 2 returns an empty plan, which stops the loop.
	calls := 0
	plans := []string{
		`{"read":"walk","note":"done","actions":[{"kind":"goto","target":"F(3,0)","dir":""}]}`,
		`{"read":"over","note":"","actions":[]}`,
	}
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := plans[calls]
		if calls < len(plans)-1 {
			calls++
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model": "test-model",
			"choices": []any{map[string]any{
				"message":       map[string]any{"content": content},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 2, "cost": 0.001},
		})
	}))
	defer llmSrv.Close()

	llm := &LLMClient{Model: "test-model", Key: "k", URL: llmSrv.URL, HTTP: llmSrv.Client(), Session: "s"}
	if err := play(context.Background(), NewClient(gql.URL, s.ID, "tok"), llm, config{turns: 3}); err != nil {
		t.Fatal(err)
	}
	if s.State.Status != "WON" {
		t.Fatalf("session did not win: %+v", s.State)
	}
	if s.State.Moves != 3 {
		t.Fatalf("moves = %d, want 3", s.State.Moves)
	}
}

func TestExecutePlanResetStartsANewAttempt(t *testing.T) {
	s := fixtureSession()
	s.State.Moves = 7
	s.State.Status = "LOST"
	srv := graphqlServer(t, s)
	defer srv.Close()

	plan := Plan{Actions: []Action{{Kind: "reset"}, {Kind: "step", Dir: "RIGHT"}}}
	next, results := executePlan(context.Background(), NewClient(srv.URL, s.ID, "tok"), s, NewMemory(), plan, nil)
	if !results[0].OK {
		t.Fatalf("reset results = %+v", results)
	}
	if next.State.Status != "PLAYING" || next.State.Moves != 0 {
		t.Fatalf("state after reset = %+v", next.State)
	}
	if results[1].OK || !strings.Contains(results[1].Detail, "not reached") {
		t.Fatalf("post-reset action = %+v", results[1])
	}
}

func TestActionResultString(t *testing.T) {
	ok := ActionResult{Index: 1, Action: Action{Kind: "goto", Target: "U(1,3)"}, OK: true, Detail: "walked 4 step(s)"}
	bad := ActionResult{Index: 2, Action: Action{Kind: "step", Dir: "UP"}, OK: false, Detail: "refused by the engine"}
	if got := ok.String(); !strings.Contains(got, "goto U(1,3)") || !strings.HasSuffix(got, "ok") {
		t.Fatalf("ok string = %q", got)
	}
	if got := bad.String(); !strings.Contains(got, "step UP") || !strings.HasSuffix(got, "refused") {
		t.Fatalf("bad string = %q", got)
	}
}

var _ = fmt.Sprintf

func TestOppositeKeepsTheDirectionName(t *testing.T) {
	for _, d := range directions {
		o := opposite(d)
		if o.Dx != -d.Dx || o.Dy != -d.Dy || o.Name == d.Name {
			t.Fatalf("opposite(%s) = %+v", d.Name, o)
		}
	}
}

func TestEscapeDeadEndStepsOffAndBack(t *testing.T) {
	// Level 1 has only the paired D at (1,0) plus a stone at (1,1); stepping
	// down and back up returns to level 0.
	v := LevelView{Level: 1, LevelCount: 2, Rows: []string{"oD", "oo"}}
	s := &Session{
		ID:    "dead",
		Map:   MapMeta{Name: "D", LevelCount: 2, MaxMoves: 20},
		View:  v,
		State: GameState{Pos: at(1, 1, 0), Status: "PLAYING", Path: []Position{at(1, 1, 0)}},
	}
	gql := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		dir, _ := req.Variables["dir"].(string)
		switch strings.ToUpper(dir) {
		case "DOWN":
			s.State.Pos = at(1, 2, 1)
		case "UP":
			s.State.Pos = at(0, 1, 0) // landed on level 0 at the paired stair
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"mazes": map[string]any{"move": s}}})
	}))
	defer gql.Close()

	next, err := escapeDeadEnd(context.Background(), NewClient(gql.URL, s.ID, "tok"), s)
	if err != nil {
		t.Fatal(err)
	}
	if next.State.Pos != at(0, 1, 0) {
		t.Fatalf("pos = %v, want level 0 (1,0)", next.State.Pos)
	}
}

func TestAppendRecentReportsCollectedKey(t *testing.T) {
	key := "a"
	s := sessionWith([]string{"So"}, at(0, 1, 0), []Position{at(0, 0, 0), at(0, 1, 0)})
	s.LastEvent = &MoveEvent{Via: "WALK", CollectedKey: &key}
	var recent []string
	appendRecent(&recent, s, at(0, 0, 0), "right")
	if len(recent) != 1 || !strings.Contains(recent[0], "collected key a") {
		t.Fatalf("recent = %v, want the key pickup", recent)
	}
}
