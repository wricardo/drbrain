package session

import (
	"context"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// TestFleetCensusRecordsEachTick covers the write path: every completed tick
// leaves one total row and one row per class present, and the total always
// equals the sum of the classes (one function computes both). Deleting the
// session removes them.
func TestFleetCensusRecordsEachTick(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("fleet-census", 7, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	ctx := context.Background()

	var startFleet int
	s.Do(func(w *engine.World) { startFleet = len(w.Cars) })
	if startFleet == 0 {
		t.Fatal("shipped city starts with no cars; this test needs a fleet")
	}
	advance(t, s, 2)

	// Buying is what moves the census: a class the run did not start with must
	// appear only from the tick it was added.
	s.Do(func(w *engine.World) {
		van := w.Cars[0].Clone()
		van.ID = "car_van_test"
		van.ClassName = "van"
		w.Cars = append(w.Cars, van)
	})
	advance(t, s, 2)

	waitFor(t, func() bool {
		var ticks int
		err := mgr.history.pool.QueryRow(ctx,
			`SELECT count(DISTINCT tick) FROM delivery_fleet_ticks WHERE session_id = $1`, s.ID).Scan(&ticks)
		return err == nil && ticks == 4
	})

	rows, err := mgr.history.pool.Query(ctx, `
SELECT tick, car_class, cars FROM delivery_fleet_ticks
WHERE session_id = $1 ORDER BY tick, car_class`, s.ID)
	if err != nil {
		t.Fatalf("read census: %v", err)
	}
	defer rows.Close()
	perTick := map[int64]map[string]int{}
	for rows.Next() {
		var tick int64
		var class string
		var cars int
		if err := rows.Scan(&tick, &class, &cars); err != nil {
			t.Fatalf("scan census: %v", err)
		}
		if perTick[tick] == nil {
			perTick[tick] = map[string]int{}
		}
		perTick[tick][class] = cars
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read census: %v", err)
	}
	for tick := int64(1); tick <= 4; tick++ {
		classes := perTick[tick]
		if classes == nil {
			t.Fatalf("tick %d has no census rows", tick)
		}
		sum := 0
		for class, cars := range classes {
			if class == fleetTotalClass {
				continue
			}
			sum += cars
		}
		want := startFleet
		if tick >= 3 {
			want++
		}
		if total := classes[fleetTotalClass]; total != want || sum != want {
			t.Fatalf("tick %d census = total %d, classes sum %d, want %d (%v)",
				tick, total, sum, want, classes)
		}
		if tick < 3 {
			if _, ok := classes["van"]; ok {
				t.Fatalf("tick %d recorded a van the run did not own yet: %v", tick, classes)
			}
			continue
		}
		if classes["van"] != 1 {
			t.Fatalf("tick %d van count = %d, want 1 (%v)", tick, classes["van"], classes)
		}
	}

	if err := mgr.Delete(s.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	var leftover int
	if err := mgr.history.pool.QueryRow(ctx,
		`SELECT count(*) FROM delivery_fleet_ticks WHERE session_id = $1`, s.ID).Scan(&leftover); err != nil {
		t.Fatalf("count after delete: %v", err)
	}
	if leftover != 0 {
		t.Fatalf("census rows after delete = %d, want 0", leftover)
	}
}

// TestFleetHistorySeriesAndClasses covers the read path: the total is its own
// series, each class is its own, and a class starts at the tick it was owned
// rather than being drawn at zero for the whole run.
func TestFleetHistorySeriesAndClasses(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("fleet-history", 9, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	advance(t, s, 3)
	s.Do(func(w *engine.World) {
		van := w.Cars[0].Clone()
		van.ID = "car_van_test"
		van.ClassName = "van"
		w.Cars = append(w.Cars, van)
	})
	advance(t, s, 2)
	waitFor(t, func() bool {
		var ticks int
		err := mgr.history.pool.QueryRow(context.Background(),
			`SELECT count(DISTINCT tick) FROM delivery_fleet_ticks WHERE session_id = $1`, s.ID).Scan(&ticks)
		return err == nil && ticks == 5
	})
	if err := s.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	rows, err := mgr.FleetHistory(context.Background(), SeriesRequest{IDs: []string{s.ID}, MaxPoints: 50})
	if err != nil {
		t.Fatalf("fleet history: %v", err)
	}
	byClass := map[string][]SeriesPoint{}
	for _, row := range rows {
		if row.SessionID != s.ID || row.CityID != "city" {
			t.Fatalf("row owner = %+v, want the selected session and city", row)
		}
		byClass[row.Class] = row.Points
	}
	total, ok := byClass[fleetTotalClass]
	if !ok {
		t.Fatalf("no whole-fleet series: %+v", rows)
	}
	if len(total) != 5 || total[0].Tick != 1 || total[4].Tick != 5 {
		t.Fatalf("total series = %+v, want ticks 1..5", total)
	}
	// The fleet grew by exactly one van at tick 4.
	if total[4].Value != total[2].Value+1 {
		t.Fatalf("total series = %+v, want one more car after the van", total)
	}
	van, ok := byClass["van"]
	if !ok {
		t.Fatalf("no van series: %+v", byClass)
	}
	if len(van) != 2 || van[0].Tick != 4 || van[0].Value != 1 {
		t.Fatalf("van series = %+v, want a single car from tick 4", van)
	}
}
