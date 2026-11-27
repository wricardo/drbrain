package graph

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

func TestLateMechanicsSnapshotProjection(t *testing.T) {
	snap := snapshotFrom(session.Snapshot{
		Forecast:          []engine.Disruption{{ID: "storm-next", Kind: engine.DisruptionStorm, AnnounceTick: 2, StartTick: 4, EndTick: 8, Tiles: []engine.Position{{X: 1, Y: 2}}}},
		ActiveDisruptions: []engine.Disruption{{ID: "strike-now", Kind: engine.DisruptionStrike, KitchenID: "k1"}},
		ContractOffers:    []engine.ContractOffer{{ID: "offer", Kind: engine.ContractZeroExpiry, Target: 30}},
		ActiveContracts:   []engine.Contract{{ContractOffer: engine.ContractOffer{ID: "accepted", Kind: engine.ContractDistrictVolume}, Delivered: 3}},
		ContractHistory:   []engine.Contract{{ContractOffer: engine.ContractOffer{ID: "done"}, Settled: true, Succeeded: true}},
		Builds:            []engine.Build{{Kind: engine.BuildRoad, Pos: engine.Position{X: 4, Y: 5}, Tick: 7}},
		Infrastructure:    []engine.InfrastructureOption{{Kind: engine.BuildRoad, Enabled: true, Unlocked: true, Price: 42, DemolishPrice: 84}},
	})
	if len(snap.Forecast) != 1 || snap.Forecast[0].Tiles[0].Y != 2 || snap.Forecast[0].StartTick != 4 {
		t.Fatal("forecast projection lost footprint or interval")
	}
	if len(snap.ActiveDisruptions) != 1 || snap.ActiveDisruptions[0].KitchenID != "k1" {
		t.Fatal("active disruption lost target")
	}
	if len(snap.ContractOffers) != 1 || snap.ContractOffers[0].Target != 30 || snap.ActiveContracts[0].Delivered != 3 || !snap.ContractHistory[0].Succeeded {
		t.Fatal("contract projection lost quote or progress")
	}
	if len(snap.Builds) != 1 || string(snap.Builds[0].Kind) != "ROAD" || snap.Builds[0].X != 4 {
		t.Fatal("build projection lost kind or position")
	}
	if !snap.Infrastructure.Enabled || snap.Infrastructure.Prices.RoadGround != 42 || snap.Infrastructure.Prices.RoadDemolish != 84 || len(snap.Infrastructure.AllowedKinds) != 1 {
		t.Fatal("infrastructure projection lost canonical prices or gates")
	}
}

// newSnapshotServer wires a manager and returns the live session so a test can
// advance the world directly.
func newSnapshotServer(t *testing.T) (*httptest.Server, *session.Session) {
	t.Helper()
	pool := pgtest.Pool(t)
	cat := newCityCatalog(t, pool)
	mgr, err := session.NewManager(cat, pool)
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	sess, _, err := mgr.Create("snap-gql", 3, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	sess.Do(func(w *engine.World) {
		for range 5 {
			w.Advance()
		}
	})

	ts := httptest.NewServer(testHandler(mgr, cat))
	t.Cleanup(ts.Close)
	return ts, sess
}

// tickSnapshotJSON is the wire shape of one frame.
type tickSnapshotJSON struct {
	SessionID       string
	Tick            int
	RecordedAt      time.Time
	DurationSeconds int
	Money           int
	Reputation      float64
	Cars            []struct {
		ID      string
		X       int
		Y       int
		Battery int
	}
	Orders []struct {
		ID    string
		State string
	}
	City struct {
		Name   string
		Width  int
		Height int
		Rows   []string
	}
	Closures []struct {
		ID string
	}
}

const tickSnapshotsQuery = `query ($sessionId: ID!, $fromTick: Int, $toTick: Int, $afterTick: Int, $limit: Int) {
	tickSnapshots(sessionId: $sessionId, fromTick: $fromTick, toTick: $toTick, afterTick: $afterTick, limit: $limit) {
		sessionId
		tick
		recordedAt
		durationSeconds
		money
		reputation
		cars { id x y battery }
		orders { id state }
		city { name width height rows }
		forecast { id }
		activeDisruptions { id }
	}
}`

func readSnapshots(t *testing.T, ts *httptest.Server, vars map[string]any) []tickSnapshotJSON {
	t.Helper()
	res := query(t, ts, tickSnapshotsQuery, vars)
	if len(res.Errors) > 0 {
		t.Fatalf("tickSnapshots: %v", res.Errors)
	}
	var out struct{ TickSnapshots []tickSnapshotJSON }
	if err := json.Unmarshal(res.Data, &out); err != nil {
		t.Fatal(err)
	}
	return out.TickSnapshots
}

func snapshotTicks(rows []tickSnapshotJSON) []int {
	out := make([]int, len(rows))
	for i, r := range rows {
		out[i] = r.Tick
	}
	return out
}

// TestTickSnapshotsQuery covers the read path end to end: the writer is
// asynchronous, so the test polls until the frames land, then checks filtering,
// keyset paging and the frame's shape.
func TestTickSnapshotsQuery(t *testing.T) {
	ts, sess := newSnapshotServer(t)
	vars := map[string]any{"sessionId": sess.ID}

	var rows []tickSnapshotJSON
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rows = readSnapshots(t, ts, vars)
		if len(rows) == 5 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := snapshotTicks(rows); len(got) != 5 || got[0] != 1 || got[4] != 5 {
		t.Fatalf("ticks = %v, want [1 2 3 4 5]", got)
	}
	first := rows[0]
	if first.SessionID != sess.ID || first.RecordedAt.IsZero() {
		t.Fatalf("frame identity = %+v", first)
	}
	if len(first.Cars) == 0 {
		t.Fatal("frame has no cars")
	}
	if first.Cars[0].ID == "" || first.Cars[0].Battery < 0 {
		t.Fatalf("car = %+v", first.Cars[0])
	}
	if first.City.Name == "" || first.City.Width <= 0 || len(first.City.Rows) != first.City.Height {
		t.Fatalf("frame city = %+v", first.City)
	}
	if first.City.Rows[0] == "" {
		t.Fatal("frame city has empty rows")
	}
	if first.DurationSeconds != 0 {
		t.Fatalf("first frame duration = %d, want 0", first.DurationSeconds)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].DurationSeconds < rows[i-1].DurationSeconds {
			t.Fatalf("durations went backwards at tick %d", rows[i].Tick)
		}
	}

	// Inclusive tick window.
	rows = readSnapshots(t, ts, map[string]any{"sessionId": sess.ID, "fromTick": 2, "toTick": 4})
	if got := snapshotTicks(rows); len(got) != 3 || got[0] != 2 || got[2] != 4 {
		t.Fatalf("window ticks = %v, want [2 3 4]", got)
	}

	// Keyset paging: afterTick is exclusive and combined with limit.
	rows = readSnapshots(t, ts, map[string]any{"sessionId": sess.ID, "afterTick": 3, "limit": 2})
	if got := snapshotTicks(rows); len(got) != 2 || got[0] != 4 || got[1] != 5 {
		t.Fatalf("page ticks = %v, want [4 5]", got)
	}

	// An unknown session is NOT_FOUND, not an empty page.
	res := query(t, ts, tickSnapshotsQuery, map[string]any{"sessionId": "nope"})
	if len(res.Errors) == 0 {
		t.Fatal("unknown session returned no error")
	}

	// Invalid arguments are rejected instead of silently clamped.
	for _, vars := range []map[string]any{
		{"sessionId": sess.ID, "limit": 0},
		{"sessionId": sess.ID, "fromTick": 5, "toTick": 2},
		{"sessionId": sess.ID, "fromTick": -1},
	} {
		res := query(t, ts, tickSnapshotsQuery, vars)
		if len(res.Errors) == 0 {
			t.Fatalf("args %v were accepted", vars)
		}
	}
}

// TestTickDurationsQuery covers the analytics timing series end to end: one
// point per recorded tick, anchored at tick 0, with seconds since the first
// frame as the value.
func TestTickDurationsQuery(t *testing.T) {
	ts, sess := newSnapshotServer(t)
	if err := sess.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	const q = `query ($ids: [ID!]) {
		tickDurations(ids: $ids) {
			sessionId cityId points { tick value }
		}
	}`
	var out struct {
		TickDurations []struct {
			SessionID string
			CityID    string
			Points    []struct {
				Tick  int
				Value float64
			}
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		res := query(t, ts, q, map[string]any{"ids": []string{sess.ID}})
		if len(res.Errors) > 0 {
			t.Fatalf("tickDurations: %v", res.Errors)
		}
		if err := json.Unmarshal(res.Data, &out); err != nil {
			t.Fatal(err)
		}
		if len(out.TickDurations) == 1 && len(out.TickDurations[0].Points) == 6 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(out.TickDurations) != 1 {
		t.Fatalf("series = %+v, want one session", out.TickDurations)
	}
	series := out.TickDurations[0]
	if series.SessionID != sess.ID || series.CityID != "city" {
		t.Fatalf("series identity = %+v", series)
	}
	for want, point := range series.Points {
		if point.Tick != want {
			t.Fatalf("point %d tick = %d, want %d", want, point.Tick, want)
		}
		if point.Value < 0 {
			t.Fatalf("point %d value = %v, want >= 0", want, point.Value)
		}
	}
}
