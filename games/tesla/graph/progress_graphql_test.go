package graph

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/wricardo/drbrain/games/tesla/game/config"
	"github.com/wricardo/drbrain/games/tesla/game/service"
	"github.com/wricardo/drbrain/games/tesla/game/session"
	"github.com/wricardo/drbrain/games/tesla/graph/generated"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

// progressPoint is one decoded sample from the progressHistory field.
type progressPoint struct {
	Move  int     `json:"move"`
	Value float64 `json:"value"`
}

// progressSeriesRow is one decoded series from the progressHistory field.
type progressSeriesRow struct {
	SessionID string          `json:"sessionId"`
	Points    []progressPoint `json:"points"`
}

// newProgressServer builds a GraphQL server whose service writes a real
// per-move progress log, so the resolver is exercised end to end. The returned
// flush closes the writer, making the queued rows readable.
func newProgressServer(t *testing.T) (*httptest.Server, func()) {
	t.Helper()
	pool := pgtest.Pool(t)
	cfg, err := config.NewManager(config.Options{ConfigDir: "../maps", CustomDir: t.TempDir()})
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}
	store := session.NewProgressStore(pool)
	t.Cleanup(func() { _ = store.Close() })
	svc := service.NewGameService(session.NewManager(), cfg, service.WithProgress(store))
	resolver := NewResolver(svc, nil)
	h := handler.NewDefaultServer(generated.NewExecutableSchema(generated.Config{Resolvers: resolver}))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, func() { _ = store.Close() }
}

// TestProgressHistoryQuery exercises the analytics reader through GraphQL: a
// real session moves, the log is flushed, and the resolver returns the series.
func TestProgressHistoryQuery(t *testing.T) {
	srv, flush := newProgressServer(t)

	resp := gqlPost(t, srv.URL, `mutation { createSession { id ownerToken } }`, nil)
	if len(resp.Errors) > 0 {
		t.Fatalf("createSession: %s", resp.Errors[0].Message)
	}
	var created struct {
		CreateSession struct {
			ID         string `json:"id"`
			OwnerToken string `json:"ownerToken"`
		} `json:"createSession"`
	}
	decodeData(t, resp.Data, &created)
	id := created.CreateSession.ID
	if id == "" {
		t.Fatal("createSession returned no id")
	}
	if created.CreateSession.OwnerToken == "" {
		t.Fatal("createSession returned no owner token")
	}

	for _, dir := range []string{"RIGHT", "RIGHT", "LEFT"} {
		moved := gqlPost(t, srv.URL,
			`mutation ($id: ID!, $tok: String!, $d: Direction!) { move(sessionID: $id, ownerToken: $tok, direction: $d) { success } }`,
			map[string]any{"id": id, "tok": created.CreateSession.OwnerToken, "d": dir})
		if len(moved.Errors) > 0 {
			t.Fatalf("move %s: %s", dir, moved.Errors[0].Message)
		}
	}
	flush()

	resp = gqlPost(t, srv.URL, `
		query ($ids: [ID!]) {
			moves: progressHistory(metric: MOVES_SINCE_RESET, ids: $ids) { sessionId points { move value } }
			resets: progressHistory(metric: RESETS, ids: $ids) { sessionId points { move value } }
			parks: progressHistory(metric: PARKS_SINCE_RESET, ids: $ids) { sessionId points { move value } }
		}`, map[string]any{"ids": []string{id}})
	if len(resp.Errors) > 0 {
		t.Fatalf("progressHistory: %s", resp.Errors[0].Message)
	}
	var out struct {
		Moves  []progressSeriesRow `json:"moves"`
		Resets []progressSeriesRow `json:"resets"`
		Parks  []progressSeriesRow `json:"parks"`
	}
	decodeData(t, resp.Data, &out)

	if len(out.Moves) != 1 {
		t.Fatalf("moves series = %d, want 1", len(out.Moves))
	}
	points := out.Moves[0].Points
	if len(points) < 3 {
		t.Fatalf("moves points = %+v, want the start row plus attempts", points)
	}
	if points[0].Move != 0 || points[0].Value != 0 {
		t.Fatalf("first point = %+v, want the zero row at move 0", points[0])
	}
	if last := points[len(points)-1]; last.Move != 3 || last.Value != 3 {
		t.Fatalf("last point = %+v, want move 3 with 3 attempts", last)
	}
	if len(out.Resets) != 1 || len(out.Parks) != 1 {
		t.Fatalf("resets=%d parks=%d, want one series each", len(out.Resets), len(out.Parks))
	}
}

// TestProgressHistoryIgnoresUnknownIDs pins the documented contract: a missing
// session id yields no series rather than an error, so an overlay of stale links
// still draws the sessions that do exist.
func TestProgressHistoryIgnoresUnknownIDs(t *testing.T) {
	srv, _ := newProgressServer(t)

	resp := gqlPost(t, srv.URL,
		`query { progressHistory(metric: RESETS, ids: ["nope1"]) { sessionId } }`, nil)
	if len(resp.Errors) > 0 {
		t.Fatalf("progressHistory: %s", resp.Errors[0].Message)
	}
	var out struct {
		ProgressHistory []progressSeriesRow `json:"progressHistory"`
	}
	decodeData(t, resp.Data, &out)
	if len(out.ProgressHistory) != 0 {
		t.Fatalf("series = %+v, want none", out.ProgressHistory)
	}
}

// TestProgressServiceErrorCodes checks the sentinel-to-code mapping the resolver
// relies on. The session package owns the cap and metric checks; this pins how
// each failure reaches a client, without creating the seven sessions a GraphQL
// round trip through the cap would need.
func TestProgressServiceErrorCodes(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: %q", service.ErrProgressMetric, "NOPE"), "INVALID_ARGUMENT"},
		{fmt.Errorf("%w: %q", service.ErrProgressID, "a/b"), "INVALID_ARGUMENT"},
		{fmt.Errorf("%w: at most 6", service.ErrProgressLimit), "LIMIT_REACHED"},
		{errors.New("connection reset"), "INTERNAL"},
	}
	for _, tc := range cases {
		err := progressServiceError(tc.err)
		var coded *gqlerror.Error
		if !errors.As(err, &coded) {
			t.Fatalf("%v: not a coded error", tc.err)
		}
		if code, _ := coded.Extensions["code"].(string); code != tc.want {
			t.Fatalf("%v: code = %q, want %q", tc.err, code, tc.want)
		}
	}
	if progressServiceError(nil) != nil {
		t.Fatal("nil error must map to nil")
	}
}
