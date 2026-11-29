package main

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// TestPerfectSurvivesAGrowingGrid pins the crash that killed a multi-seed
// balance run: a tier with a grow_grid effect enlarges the city mid-run, and
// anything holding a row-major index computed from the OLD width then reads past
// the end of its arrays.
//
// The engine's own City.growGrid is the only supported way to grow a map (it
// extends Grid and Hidden together), so the test uses it rather than assigning
// Width directly — assigning the fields alone leaves the grid ragged and would
// be testing the test.
func TestPerfectSurvivesAGrowingGrid(t *testing.T) {
	city, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)

	// Populate the planner's distance maps for the original dimensions.
	pl.step()
	target := w.City.Depots[0].Pos
	pl.dm(target, w.Cars[0].Class)
	if len(pl.dmCache) == 0 {
		t.Fatal("the distance cache never filled, so growth cannot invalidate it")
	}
	oldCells := pl.dmCells

	// Grow exactly as a grow_grid tier does, then ask for a distance map again.
	// Before the fix this indexed the old arrays with a new-width offset and
	// panicked with "index out of range".
	startW, startH := w.City.Width, w.City.Height
	if err := w.City.GrowGridForTest(startW+6, startH+4); err != nil {
		t.Fatalf("grow: %v", err)
	}
	w.InvalidateRoutesForTest()

	pl.dm(target, w.Cars[0].Class)
	if want := pl.cols() * pl.rows(); pl.dmCells != want {
		t.Fatalf("dmCells = %d, want %d for the grown grid (was %d)", pl.dmCells, want, oldCells)
	}

	// And the planner keeps running on the grown map without a panic.
	for range 40 {
		if w.RunOver {
			break
		}
		pl.step()
		pl.after(w.Advance())
	}
}
