package session

import (
	"context"
	"reflect"
	"testing"

	"github.com/wricardo/drbrain/games/tesla/game/config"
	"github.com/wricardo/drbrain/games/tesla/game/engine"
	"github.com/wricardo/drbrain/games/tesla/game/service"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

// newProgressTestService builds a service over a real manager and map set,
// with the PostgreSQL-backed progress store, and returns both.
func newProgressTestService(t *testing.T) (service.GameService, service.ProgressStore) {
	t.Helper()
	pool := pgtest.Pool(t)
	configManager, err := config.NewManager(config.Options{ConfigDir: "../../maps", CustomDir: t.TempDir()})
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}
	store := NewProgressStore(pool)
	t.Cleanup(func() { _ = store.Close() })
	mgr := NewManager()
	return service.NewGameService(mgr, configManager, service.WithProgress(store)), store
}

// firstMoves logs count attempts, alternating right and left so the car stays
// on the same road. Every attempt is logged whether or not it is accepted, so
// the map's layout cannot make the axis shorter than expected; the loop only
// stops early when the run ends.
func firstMoves(t *testing.T, svc service.GameService, id string, count int) {
	t.Helper()
	for i := range count {
		if state, err := svc.GetGameState(context.Background(), id); err == nil && state.GameOver {
			return
		}
		direction := "right"
		if i%2 == 1 {
			direction = "left"
		}
		if _, err := svc.Move(context.Background(), id, direction, false); err != nil {
			t.Fatalf("Move(%s): %v", direction, err)
		}
	}
}

func TestProgressRecordsMovesAndResets(t *testing.T) {
	svc, store := newProgressTestService(t)
	ctx := context.Background()

	info, err := svc.CreateSession(ctx, "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	id := info.ID

	firstMoves(t, svc, id, 3)
	if _, err := svc.Reset(ctx, id); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	firstMoves(t, svc, id, 2)

	// Close flushes the asynchronous writer, so the log is complete here.
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	series, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs:       []string{id},
		Metric:    service.ProgressMovesSinceReset,
		MaxPoints: 500,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	if len(series) != 1 {
		t.Fatalf("series = %d, want 1", len(series))
	}
	points := series[0].Points
	if len(points) < 6 {
		t.Fatalf("points = %v, want at least start + 3 moves + reset + 2 moves", points)
	}
	if points[0].Move != 0 || points[0].Value != 0 {
		t.Fatalf("first point = %+v, want the run's zero row at move 0", points[0])
	}
	// The reset is visible as the attempt counter returning to zero while the
	// move number keeps climbing.
	sawDip := false
	for i := 1; i < len(points); i++ {
		if points[i].Move > points[i-1].Move && points[i].Value == 0 && points[i-1].Value > 0 {
			sawDip = true
		}
	}
	if !sawDip {
		t.Fatalf("points = %v, want a drop to zero at the reset", points)
	}

	resets, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs:    []string{id},
		Metric: service.ProgressResets,
	})
	if err != nil {
		t.Fatalf("ProgressHistory resets: %v", err)
	}
	if len(resets) != 1 || resets[0].Points[len(resets[0].Points)-1].Value != 1 {
		t.Fatalf("resets = %+v, want one climbing series ending at 1", resets)
	}

	// TOTAL_MOVES is the cumulative axis value as data: it must keep climbing
	// through the reset that zeroes MOVES_SINCE_RESET.
	total, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs:    []string{id},
		Metric: service.ProgressTotalMoves,
	})
	if err != nil {
		t.Fatalf("ProgressHistory total moves: %v", err)
	}
	if len(total) != 1 {
		t.Fatalf("total moves series = %d, want 1", len(total))
	}
	totalPoints := total[0].Points
	for i, p := range totalPoints {
		if p.Value != float64(p.Move) {
			t.Fatalf("total moves point %d = %+v, want value == move", i, p)
		}
		if i > 0 && p.Value <= totalPoints[i-1].Value {
			t.Fatalf("total moves did not climb at %d: %v", i, totalPoints)
		}
	}
}

func TestProgressHistoryRejectsUnknownMetricAndTooManyIDs(t *testing.T) {
	svc, store := newProgressTestService(t)
	info, err := svc.CreateSession(context.Background(), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	_ = svc

	if _, err := store.ProgressHistory(context.Background(), service.ProgressQuery{
		IDs:    []string{info.ID},
		Metric: service.ProgressMetric("NOPE"),
	}); err == nil {
		t.Fatal("unknown metric: want an error")
	}

	ids := make([]string, MaxProgressSessions+1)
	for i := range ids {
		ids[i] = info.ID
	}
	if _, err := store.ProgressHistory(context.Background(), service.ProgressQuery{
		IDs:    ids,
		Metric: service.ProgressResets,
	}); err == nil {
		t.Fatal("too many ids: want an error")
	}
}

func TestProgressHistoryWindowsAndBuckets(t *testing.T) {
	svc, store := newProgressTestService(t)
	ctx := context.Background()
	info, err := svc.CreateSession(ctx, "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	firstMoves(t, svc, info.ID, 8)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	full, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{info.ID}, Metric: service.ProgressParksSinceReset,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	from := int64(3)
	windowed, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{info.ID}, Metric: service.ProgressParksSinceReset, FromMove: &from, MaxPoints: 10,
	})
	if err != nil {
		t.Fatalf("ProgressHistory windowed: %v", err)
	}
	if len(windowed) != 1 {
		t.Fatalf("windowed series = %d, want 1", len(windowed))
	}
	points := windowed[0].Points
	if len(points) == 0 {
		t.Fatal("windowed series is empty")
	}
	if points[0].Move != 0 && points[0].Move < from {
		t.Fatalf("windowed series starts at %d, want an anchor at or below %d", points[0].Move, from)
	}
	if last := points[len(points)-1]; last.Move < full[0].Points[len(full[0].Points)-1].Move-2 {
		t.Fatalf("windowed series ends at %d, want close to the full end", last.Move)
	}
	// A capped read must not emit more points than the requested resolution.
	if len(points) > 12 {
		t.Fatalf("windowed points = %d, want at most maxPoints+anchors", len(points))
	}
}

func TestProgressDeleteRemovesRows(t *testing.T) {
	svc, store := newProgressTestService(t)
	ctx := context.Background()
	info, err := svc.CreateSession(ctx, "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	firstMoves(t, svc, info.ID, 2)
	if err := svc.DeleteSession(ctx, info.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	series, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{info.ID}, Metric: service.ProgressResets,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	if !reflect.DeepEqual(series, []service.ProgressSeries{}) {
		t.Fatalf("series after delete = %+v, want none", series)
	}
}

func TestProgressResetMarkerIsReadableImmediately(t *testing.T) {
	svc, store := newProgressTestService(t)
	ctx := context.Background()

	info, err := svc.CreateSession(ctx, "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	id := info.ID
	firstMoves(t, svc, id, 3)

	// No flush, no sleep: a client refetches as soon as the reset count changes,
	// so the marker must already be committed when Reset returns.
	if _, err := svc.Reset(ctx, id); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	resets, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{id}, Metric: service.ProgressResets,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	if len(resets) != 1 {
		t.Fatalf("resets series = %d, want 1", len(resets))
	}
	last := resets[0].Points[len(resets[0].Points)-1]
	if last.Value != 1 {
		t.Fatalf("resets ends at %v, want 1 committed without a flush", last.Value)
	}

	// The per-attempt counter must read zero at that same move, and an awaited
	// marker must not be overtaken by queued rows for the previous attempt.
	since, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{id}, Metric: service.ProgressMovesSinceReset,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	tail := since[0].Points[len(since[0].Points)-1]
	if tail.Value != 0 {
		t.Fatalf("moves since reset ends at %v, want 0 after the reset", tail.Value)
	}
}

// TestProgressResetDuringBulkMove checks the same contract for a bulk call that
// resets and then moves: the queued per-move row must land after the marker.
func TestProgressResetDuringBulkMove(t *testing.T) {
	svc, store := newProgressTestService(t)
	ctx := context.Background()

	info, err := svc.CreateSession(ctx, "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	id := info.ID
	firstMoves(t, svc, id, 2)

	if _, err := svc.BulkMove(ctx, id, []string{"right", "left"}, true, service.BulkMoveOptions{}); err != nil {
		t.Fatalf("BulkMove: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	resets, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{id}, Metric: service.ProgressResets,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	if last := resets[0].Points[len(resets[0].Points)-1].Value; last != 1 {
		t.Fatalf("resets ends at %v, want 1", last)
	}
	// After the reset the attempt counter climbs again from the marker's zero.
	since, err := store.ProgressHistory(ctx, service.ProgressQuery{
		IDs: []string{id}, Metric: service.ProgressMovesSinceReset,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	points := since[0].Points
	if len(points) < 3 {
		t.Fatalf("points = %+v, want the marker and the moves around it", points)
	}
	// The marker is the zero that follows a climb: the attempt count drops at the
	// reset's move number and starts climbing again from there.
	sawResetDip := false
	for i := 1; i < len(points); i++ {
		if points[i-1].Value > 0 && points[i].Value == 0 {
			sawResetDip = true
		}
	}
	if !sawResetDip {
		t.Fatalf("points = %+v, want a drop to zero at the reset", points)
	}
	if last := points[len(points)-1].Value; last == 0 {
		t.Fatalf("points = %+v, want the queued moves after the reset to land", points)
	}
}

func TestProgressHistoryWithoutStoreIsEmpty(t *testing.T) {
	configManager, err := config.NewManager(config.Options{ConfigDir: "../../maps", CustomDir: t.TempDir()})
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}
	svc := service.NewGameService(NewManager(), configManager)
	info, err := svc.CreateSession(context.Background(), "")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	series, err := svc.ProgressHistory(context.Background(), service.ProgressQuery{
		IDs: []string{info.ID}, Metric: service.ProgressResets,
	})
	if err != nil {
		t.Fatalf("ProgressHistory: %v", err)
	}
	if len(series) != 0 {
		t.Fatalf("series = %+v, want none without a store", series)
	}
}

// TestEngineTotalMovesIsTheAxis pins the assumption the whole feature rests on:
// reset preserves the move counter, so the log's x axis never restarts.
func TestEngineTotalMovesIsTheAxis(t *testing.T) {
	cfg := &engine.GameConfig{
		Name: "axis", GridSize: 5, MaxBattery: 5, StartingBattery: 5,
		Layout: []string{
			"HRRRR",
			"RRRRR",
			"RRPRR",
			"RRRRR",
			"RRRRR",
		},
		Legend: map[string]string{
			"B": string(engine.Building), "H": string(engine.Home), "P": string(engine.Park),
			"R": string(engine.Road), "S": string(engine.Supercharger), "W": string(engine.Water),
		},
	}
	eng, err := engine.NewEngine(cfg)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	eng.Move("right")
	eng.Move("right")
	before := eng.GetState().TotalMoves
	eng.Reset()
	if got := eng.GetState().TotalMoves; got != before {
		t.Fatalf("totalMoves after reset = %d, want %d preserved", got, before)
	}
	if got := eng.GetState().ResetCount; got != 1 {
		t.Fatalf("resetCount = %d, want 1", got)
	}
	if got := eng.GetState().CurrentMovesCount; got != 0 {
		t.Fatalf("currentMovesCount = %d, want 0 after reset", got)
	}
}
