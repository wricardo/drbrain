package session

import (
	"context"
	"testing"
	"time"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func advance(t *testing.T, s *Session, ticks int) {
	t.Helper()
	s.Do(func(w *engine.World) {
		for range ticks {
			w.Advance()
		}
	})
}

func ticksOf(snaps []TickSnapshot) []int64 {
	out := make([]int64, len(snaps))
	for i, s := range snaps {
		out[i] = s.Tick
	}
	return out
}

// TestTickSnapshotsRecordEachTick covers the write path: every completed tick,
// including the ticks inside a single multi-tick Do, produces one frame.
func TestTickSnapshotsRecordEachTick(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-1", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 3)

	var snaps []TickSnapshot
	waitFor(t, func() bool {
		var err error
		snaps, err = mgr.TickSnapshots(context.Background(), s.ID, TickSnapshotQuery{})
		return err == nil && len(snaps) == 3
	})
	if got := ticksOf(snaps); got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("ticks = %v, want [1 2 3]", got)
	}
	first := snaps[0].State
	if first.Tick != 1 {
		t.Fatalf("frame tick = %d, want 1", first.Tick)
	}
	if len(first.Cars) == 0 {
		t.Fatal("frame has no cars")
	}
	if first.Ledger == nil {
		t.Fatal("frame has no ledger")
	}
	// The append-only histories and event feed belong to their own projections,
	// not to every frame.
	if first.Ledger.Cash != nil || first.Ledger.ReputationEntries != nil {
		t.Fatal("frame copied the ledger history")
	}
	if first.Events != nil {
		t.Fatal("frame copied the event feed")
	}
}

// TestTickSnapshotsKeepEveryTick proves there is no retention window: after a
// long run the first recorded frame is still tick 1.
func TestTickSnapshotsKeepEveryTick(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-retain", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	const ticks = 60
	advance(t, s, ticks)

	var snaps []TickSnapshot
	waitFor(t, func() bool {
		var err error
		snaps, err = mgr.TickSnapshots(context.Background(), s.ID, TickSnapshotQuery{Limit: ticks})
		return err == nil && len(snaps) == ticks
	})
	if got := ticksOf(snaps); got[0] != 1 || got[ticks-1] != ticks {
		t.Fatalf("ticks = %v..%v, want 1..%d", got[0], got[ticks-1], ticks)
	}
}

// TestTickSnapshotsPageAndFilter covers the reader's window and keyset paging
// contract: inclusive bounds, an exclusive afterTick, and a normalized limit.
func TestTickSnapshotsPageAndFilter(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-page", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 10)
	waitFor(t, func() bool {
		rows, err := mgr.TickSnapshots(context.Background(), s.ID, TickSnapshotQuery{})
		return err == nil && len(rows) == 10
	})

	ctx := context.Background()
	cases := []struct {
		name  string
		query TickSnapshotQuery
		want  []int64
	}{
		{"window", TickSnapshotQuery{FromTick: 3, ToTick: 6}, []int64{3, 4, 5, 6}},
		{"window+limit", TickSnapshotQuery{FromTick: 3, ToTick: 6, Limit: 2}, []int64{3, 4}},
		{"after", TickSnapshotQuery{AfterTick: 4, Limit: 2}, []int64{5, 6}},
		{"after last", TickSnapshotQuery{AfterTick: 8}, []int64{9, 10}},
		{"after beats from", TickSnapshotQuery{FromTick: 2, AfterTick: 7, Limit: 2}, []int64{8, 9}},
		{"limit capped", TickSnapshotQuery{Limit: maxTickSnapshotLimit + 100}, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
	}
	for _, tc := range cases {
		rows, err := mgr.TickSnapshots(ctx, s.ID, tc.query)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got := ticksOf(rows)
		if len(got) != len(tc.want) {
			t.Fatalf("%s: ticks = %v, want %v", tc.name, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s: ticks = %v, want %v", tc.name, got, tc.want)
			}
		}
	}
}

// TestDeleteRemovesTickSnapshots covers cleanup: deleting the save must not
// leave frames behind, even when some were still queued when the delete ran.
func TestDeleteRemovesTickSnapshots(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-del", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 2)
	if err := mgr.Delete(s.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	snaps, err := mgr.TickSnapshots(context.Background(), s.ID, TickSnapshotQuery{})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(snaps) != 0 {
		t.Fatalf("frames after delete = %v, want none", ticksOf(snaps))
	}
}

// TestExportFrameDropsHistory is the engine-side guarantee the storage saving
// depends on: the full save keeps the statements and terminal orders, the
// frame keeps neither.
func TestExportFrameDropsHistory(t *testing.T) {
	city, cfg := testCity(t)
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Cash = []engine.CashEntry{{Seq: 0, Kind: engine.CashOpening, Amount: 100, Balance: 100}}
	w.Ledger.ReputationEntries = []engine.ReputationEntry{{Seq: 0, Reason: engine.ReputationOpening, Balance: 1}}
	w.Events = []engine.Event{{Tick: 1, Type: engine.EventBlocked, Message: "blocked"}}
	baseOrders := len(w.Orders)
	w.Orders = append(w.Orders,
		&engine.Order{ID: "live", State: engine.OrderPending},
		&engine.Order{ID: "done", State: engine.OrderDone},
		&engine.Order{ID: "expired", State: engine.OrderExpired},
		&engine.Order{ID: "declined", State: engine.OrderDeclined, DeclinedTick: 1},
	)

	full := w.ExportState()
	frame := w.ExportFrame()
	if len(full.Ledger.Cash) != 1 || len(full.Ledger.ReputationEntries) != 1 {
		t.Fatal("full export lost its ledger history")
	}
	if frame.Ledger.Cash != nil || frame.Ledger.ReputationEntries != nil || frame.Events != nil {
		t.Fatal("frame kept history")
	}
	if len(full.Orders) != baseOrders+4 {
		t.Fatalf("full export orders = %d, want %d", len(full.Orders), baseOrders+4)
	}
	if len(frame.Orders) != baseOrders+1 || frame.Orders[baseOrders].ID != "live" {
		t.Fatalf("frame orders = %+v, want only the live one", frame.Orders)
	}
	if frame.Ledger.Money != full.Ledger.Money || frame.Tick != full.Tick {
		t.Fatal("frame lost non-history state")
	}
}

// TestFrameViewReplaysCityGrowth proves a replay frame carries the map as it
// was: a charger added by a later tier is absent from an early frame and
// present in a frame after that tier applied.
func TestFrameViewReplaysCityGrowth(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-growth", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 220)

	ctx := context.Background()
	var early, late TickSnapshot
	waitFor(t, func() bool {
		rows, err := mgr.TickSnapshots(ctx, s.ID, TickSnapshotQuery{FromTick: 50, ToTick: 50})
		if err != nil || len(rows) != 1 {
			return false
		}
		early = rows[0]
		rows, err = mgr.TickSnapshots(ctx, s.ID, TickSnapshotQuery{FromTick: 220, ToTick: 220})
		if err != nil || len(rows) != 1 {
			return false
		}
		late = rows[0]
		return true
	})

	hasCharger := func(snap TickSnapshot) bool {
		frame, err := s.FrameView(snap.State)
		if err != nil {
			t.Fatalf("frame view tick %d: %v", snap.Tick, err)
		}
		for _, ch := range frame.City.Chargers {
			if ch.ID == "ch_corner" {
				return true
			}
		}
		return false
	}
	if hasCharger(early) {
		t.Fatal("tick 50 already has the later tier's charger")
	}
	if !hasCharger(late) {
		t.Fatal("tick 220 is missing the tier charger")
	}
}

// TestTickSnapshotTiming covers the read that seeds a rehydrated session's
// duration: the bounds are the first and last recorded frames, and an unknown
// session reports zero rather than an error.
func TestTickSnapshotTiming(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-timing", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 3)

	var first, last time.Time
	waitFor(t, func() bool {
		var err error
		first, last, err = mgr.snapshots.Timing(context.Background(), s.ID)
		return err == nil && !first.IsZero() && !last.IsZero()
	})
	if last.Before(first) {
		t.Fatalf("timing bounds reversed: first=%v last=%v", first, last)
	}
	frames, err := mgr.TickSnapshots(context.Background(), s.ID, TickSnapshotQuery{Limit: 3})
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	if !first.Equal(frames[0].RecordedAt) {
		t.Fatalf("first = %v, want tick 1 recordedAt %v", first, frames[0].RecordedAt)
	}
	if !last.Equal(frames[len(frames)-1].RecordedAt) {
		t.Fatalf("last = %v, want latest recordedAt %v", last, frames[len(frames)-1].RecordedAt)
	}
	if got := frames[0].DurationSeconds; got != 0 {
		t.Fatalf("first frame duration = %d, want 0", got)
	}
	for i := 1; i < len(frames); i++ {
		if frames[i].DurationSeconds < frames[i-1].DurationSeconds {
			t.Fatalf("frame durations went backwards at tick %d: %d -> %d",
				frames[i].Tick, frames[i-1].DurationSeconds, frames[i].DurationSeconds)
		}
	}

	unknownFirst, unknownLast, err := mgr.snapshots.Timing(context.Background(), "no-such-session")
	if err != nil {
		t.Fatalf("unknown session: %v", err)
	}
	if !unknownFirst.IsZero() || !unknownLast.IsZero() {
		t.Fatalf("unknown session bounds = %v, %v; want zero", unknownFirst, unknownLast)
	}
}

// TestTickDurationsBucketsElapsedSeconds covers the analytics timing series: it
// samples elapsed seconds from the first frame, uses the shared bucket width,
// and keeps the last frame in each bucket.
func TestTickDurationsBucketsElapsedSeconds(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("snap-duration", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 5)
	if err := s.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	waitFor(t, func() bool {
		rows, err := mgr.TickSnapshots(context.Background(), s.ID, TickSnapshotQuery{})
		return err == nil && len(rows) == 5
	})

	// Give each frame a distinct wall-clock time: tick 1 at 00:00:00, then one
	// every ten seconds, which the batch flush would otherwise flatten.
	_, err = mgr.snapshots.pool.Exec(context.Background(), `
UPDATE delivery_tick_snapshots
SET created_at = timestamptz '2026-01-01 00:00:00+00' + (tick * interval '10 seconds')
WHERE session_id = $1`, s.ID)
	if err != nil {
		t.Fatalf("rewrite frame times: %v", err)
	}

	atWidthOne, err := mgr.TickDurations(context.Background(), SeriesRequest{IDs: []string{s.ID}, MaxPoints: 50})
	if err != nil {
		t.Fatalf("tick durations: %v", err)
	}
	if len(atWidthOne) != 1 {
		t.Fatalf("series = %d, want 1", len(atWidthOne))
	}
	want := []SeriesPoint{{0, 0}, {1, 0}, {2, 10}, {3, 20}, {4, 30}, {5, 40}}
	got := atWidthOne[0].Points
	if len(got) != len(want) {
		t.Fatalf("points = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("point %d = %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}

	// A narrow point budget widens the buckets and keeps the last frame in
	// each one, which is the highest tick and therefore the longest duration.
	wide, _, err := mgr.Create("snap-duration-wide", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create wide: %v", err)
	}
	advance(t, wide, 25)
	if err := wide.Save(); err != nil {
		t.Fatalf("save wide: %v", err)
	}
	waitFor(t, func() bool {
		rows, err := mgr.TickSnapshots(context.Background(), wide.ID, TickSnapshotQuery{Limit: 25})
		return err == nil && len(rows) == 25
	})
	_, err = mgr.snapshots.pool.Exec(context.Background(), `
UPDATE delivery_tick_snapshots
SET created_at = timestamptz '2026-01-01 00:00:00+00' + (tick * interval '10 seconds')
WHERE session_id = $1`, wide.ID)
	if err != nil {
		t.Fatalf("rewrite wide frame times: %v", err)
	}
	bucketed, err := mgr.TickDurations(context.Background(), SeriesRequest{IDs: []string{wide.ID}, MaxPoints: 10})
	if err != nil {
		t.Fatalf("bucketed durations: %v", err)
	}
	// span 25 over 10 points gives width 3. Each bucket is reported at its
	// first tick (0, 3, 6, ...) with the elapsed time of its last frame, so
	// bucket 0 carries tick 2's 10 seconds and bucket 24 carries tick 25's.
	wantBuckets := []SeriesPoint{
		{0, 10}, {3, 40}, {6, 70}, {9, 100}, {12, 130},
		{15, 160}, {18, 190}, {21, 220}, {24, 240},
	}
	gotBuckets := bucketed[0].Points
	if len(gotBuckets) != len(wantBuckets) {
		t.Fatalf("bucketed points = %v, want %v", gotBuckets, wantBuckets)
	}
	for i := range wantBuckets {
		if gotBuckets[i] != wantBuckets[i] {
			t.Fatalf("bucketed point %d = %v, want %v", i, gotBuckets[i], wantBuckets[i])
		}
	}
}
