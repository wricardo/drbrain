package session

import (
	"context"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// TestOrderTickGaugesRecordEveryTick covers the write path: every completed
// tick leaves one gauge row, nothing is pruned, and deleting the session
// removes them.
func TestOrderTickGaugesRecordEveryTick(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("gauges-1", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 8)

	ctx := context.Background()
	var firstTick, lastTick int64
	var rows int
	waitFor(t, func() bool {
		err := mgr.history.pool.QueryRow(ctx, `
SELECT count(*), min(tick), max(tick) FROM delivery_order_ticks WHERE session_id = $1`,
			s.ID).Scan(&rows, &firstTick, &lastTick)
		return err == nil && rows == 8 && lastTick == 8
	})
	if firstTick != 1 {
		t.Fatalf("oldest gauge tick = %d, want 1", firstTick)
	}

	var wantOpen, wantUnassigned, wantCarrying int
	s.Do(func(w *engine.World) {
		wantOpen, wantUnassigned, wantCarrying = orderCounts(w.Orders)
	})
	var gotOpen, gotUnassigned, gotCarrying int
	if err := mgr.history.pool.QueryRow(ctx, `
SELECT open_orders, unassigned_orders, carrying_orders
FROM delivery_order_ticks WHERE session_id = $1 ORDER BY tick DESC LIMIT 1`,
		s.ID).Scan(&gotOpen, &gotUnassigned, &gotCarrying); err != nil {
		t.Fatalf("read latest gauge: %v", err)
	}
	if gotOpen != wantOpen || gotUnassigned != wantUnassigned || gotCarrying != wantCarrying {
		t.Fatalf("latest gauge = %d/%d/%d, want %d/%d/%d",
			gotOpen, gotUnassigned, gotCarrying, wantOpen, wantUnassigned, wantCarrying)
	}

	// Saving makes the session summary (and current order rows) visible to the
	// analytics reader, which then appends the live count as the last point.
	if err := s.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	for _, tt := range []struct {
		metric Metric
		want   int
	}{
		{MetricOrdersOpen, wantOpen},
		{MetricOrdersUnassigned, wantUnassigned},
		{MetricOrdersCarrying, wantCarrying},
	} {
		series, err := mgr.MetricHistory(ctx, tt.metric, SeriesRequest{IDs: []string{s.ID}, MaxPoints: 50})
		if err != nil {
			t.Fatalf("%s: %v", tt.metric, err)
		}
		if len(series) != 1 || len(series[0].Points) == 0 {
			t.Fatalf("%s series = %+v, want one non-empty series", tt.metric, series)
		}
		last := series[0].Points[len(series[0].Points)-1]
		if last.Tick != 8 || last.Value != float64(tt.want) {
			t.Fatalf("%s last point = %+v, want tick 8 value %d", tt.metric, last, tt.want)
		}
	}

	if err := mgr.Delete(s.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	var leftover int
	if err := mgr.history.pool.QueryRow(ctx,
		`SELECT count(*) FROM delivery_order_ticks WHERE session_id = $1`, s.ID).Scan(&leftover); err != nil {
		t.Fatalf("count after delete: %v", err)
	}
	if leftover != 0 {
		t.Fatalf("gauge rows after delete = %d, want 0", leftover)
	}
}

// TestStreakGaugeRecordsResets covers the streak chart: the column tracks the
// ledger level on every tick, so a reset is visible in the series rather than
// only in the live counter.
func TestStreakGaugeRecordsResets(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("streak-1", 11, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx := context.Background()

	s.Do(func(w *engine.World) { w.Ledger.OnTimeStreak = 4 })
	advance(t, s, 2)
	s.Do(func(w *engine.World) { w.Ledger.OnTimeStreak = 0 })
	advance(t, s, 2)

	waitFor(t, func() bool {
		var rows int
		err := mgr.history.pool.QueryRow(ctx,
			`SELECT count(*) FROM delivery_order_ticks WHERE session_id = $1`, s.ID).Scan(&rows)
		return err == nil && rows == 4
	})
	var highest, latest int
	if err := mgr.history.pool.QueryRow(ctx, `
SELECT max(on_time_streak), (array_agg(on_time_streak ORDER BY tick DESC))[1]
FROM delivery_order_ticks WHERE session_id = $1`, s.ID).Scan(&highest, &latest); err != nil {
		t.Fatalf("read streak gauges: %v", err)
	}
	if highest != 4 || latest != 0 {
		t.Fatalf("streak gauges = max %d latest %d, want max 4 latest 0", highest, latest)
	}

	if err := s.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	series, err := mgr.MetricHistory(ctx, MetricStreak, SeriesRequest{IDs: []string{s.ID}, MaxPoints: 50})
	if err != nil {
		t.Fatalf("streak history: %v", err)
	}
	if len(series) != 1 || len(series[0].Points) == 0 {
		t.Fatalf("streak series = %+v, want one non-empty series", series)
	}
	assertSeries(t, series[0].Points, []SeriesPoint{
		{Tick: 1, Value: 4},
		{Tick: 2, Value: 4},
		{Tick: 3, Value: 0},
		{Tick: 4, Value: 0},
	})
}

// TestStreakGaugeSkipsPreMigrationRows covers an existing session whose early
// gauge rows were written before the streak column existed: those rows are
// NULL, and drawing 0 for them would invent a reset that never happened.
func TestStreakGaugeSkipsPreMigrationRows(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("streak-legacy", 10, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx := context.Background()

	s.Do(func(w *engine.World) { w.Ledger.OnTimeStreak = 6 })
	advance(t, s, 3)
	waitFor(t, func() bool {
		var rows int
		err := mgr.history.pool.QueryRow(ctx,
			`SELECT count(*) FROM delivery_order_ticks WHERE session_id = $1`, s.ID).Scan(&rows)
		return err == nil && rows == 3
	})
	// Simulate the pre-migration shape: the first two ticks knew no streak.
	if _, err := mgr.history.pool.Exec(ctx, `
UPDATE delivery_order_ticks SET on_time_streak = NULL
WHERE session_id = $1 AND tick < 3`, s.ID); err != nil {
		t.Fatalf("null early gauges: %v", err)
	}
	if err := s.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	series, err := mgr.MetricHistory(ctx, MetricStreak, SeriesRequest{IDs: []string{s.ID}, MaxPoints: 50})
	if err != nil {
		t.Fatalf("streak history: %v", err)
	}
	if len(series) != 1 {
		t.Fatalf("series = %d, want 1", len(series))
	}
	assertSeries(t, series[0].Points, []SeriesPoint{{Tick: 3, Value: 6}})
}
