package engine

import (
	"bytes"
	"encoding/json"
	"testing"
)

// standoffWorld is the automation world with a second car. Cars start on row 2
// of the open 5x5 street block, where a straight shortest path leaves room to
// go around.
func standoffWorld(t *testing.T, aAt, bAt Position) (*World, *Car, *Car) {
	t.Helper()
	w := automationWorld(t)
	a := w.Cars[0]
	b := a.Clone()
	b.ID, b.Name = "car_zz", "ZZ"
	w.Cars = append(w.Cars, b)
	a.Pos, b.Pos = aAt, bAt
	a.Battery, b.Battery = 20, 20
	return w, a, b
}

func runTicks(w *World, n int) {
	for range n {
		w.Advance()
	}
}

// Two engine-driven cars meeting head-on in one street each plan the same
// straight path. The engine never lets them swap, so without a reroute both
// refuse forever.
func TestAutopilotHeadOnCarsGoAround(t *testing.T) {
	w, a, b := standoffWorld(t, Position{1, 2}, Position{5, 2})
	if err := w.DriveTo(a.ID, Position{5, 2}); err != nil {
		t.Fatal(err)
	}
	if err := w.DriveTo(b.ID, Position{1, 2}); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 40)
	if a.Pos != (Position{5, 2}) || b.Pos != (Position{1, 2}) {
		t.Fatalf("head-on cars stuck: a=%s (%q) b=%s (%q)", a.Pos, a.LastReject, b.Pos, b.LastReject)
	}
}

// A stationary car on the planned path never moves, so the autopilot car has to
// route around it whatever the car ids are. Here the autopilot car has the
// lower id, the case a lower-id-wins tie-break alone would wait on forever.
func TestAutopilotRoutesAroundParkedCar(t *testing.T) {
	w, a, b := standoffWorld(t, Position{1, 2}, Position{3, 2})
	if err := w.DriveTo(a.ID, Position{5, 2}); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 40)
	if a.Pos != (Position{5, 2}) {
		t.Fatalf("car did not get past the parked car: a=%s (%q)", a.Pos, a.LastReject)
	}
	if b.Pos != (Position{3, 2}) {
		t.Fatalf("parked car moved to %s", b.Pos)
	}
}

// Auto-run takes the same detour for an assigned order.
func TestAutoRunRoutesAroundParkedCar(t *testing.T) {
	// The kitchen-to-customer street is one tile wide at (2,2); the parked car
	// sits on it, and the only way through is down column 1.
	w, a, _ := standoffWorld(t, Position{1, 1}, Position{2, 2})
	order := automationOrder("around", "c1", 400)
	w.Orders = append(w.Orders, order)
	if err := w.AssignOrder(order.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 80)
	if order.State != OrderDone {
		t.Fatalf("order = %s after 80 ticks, car at %s (%q)", order.State, a.Pos, a.LastReject)
	}
}

// With no way around, the car keeps its goal and waits rather than giving up:
// the blocker may leave, and cancelling would throw away the player's route.
func TestAutopilotKeepsWaitingWhenNoDetourExists(t *testing.T) {
	w, a, b := standoffWorld(t, Position{1, 2}, Position{3, 2})
	for y := 1; y <= 5; y++ {
		for x := 1; x <= 5; x++ {
			if y != 2 && !(x == 1 && y == 1) && !(x == 2 && y == 1) {
				w.City.Grid[y][x] = WaterTile
			}
		}
	}
	w.invalidateRoutes()
	target := Position{5, 2}
	if err := w.DriveTo(a.ID, target); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 30)
	if len(a.Stops) != 1 || a.Stops[0] != target || a.Pos != (Position{2, 2}) {
		t.Fatalf("car gave up or moved: pos=%s stops=%v", a.Pos, a.Stops)
	}
	if hasAutopilotStuck(w) {
		t.Fatal("autopilot reported itself stuck while only waiting for a blocker")
	}
	// The blocker leaves; the car resumes on its own.
	b.Pos = Position{2, 1}
	runTicks(w, 10)
	if a.Pos != target {
		t.Fatalf("car did not resume after the blocker left: pos=%s (%q)", a.Pos, a.LastReject)
	}
}

// Two cars that need no detour must not be disturbed: a brief block behind a
// moving car clears by itself and routing stays the shortest path.
func TestAutopilotDoesNotDetourForShortBlocks(t *testing.T) {
	w, a, b := standoffWorld(t, Position{1, 2}, Position{2, 2})
	if err := w.DriveTo(a.ID, Position{4, 2}); err != nil {
		t.Fatal(err)
	}
	if err := w.DriveTo(b.ID, Position{5, 2}); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 20)
	if a.Pos != (Position{4, 2}) || a.StepsTaken != 3 {
		t.Fatalf("follower took %d steps to reach %s: it detoured", a.StepsTaken, a.Pos)
	}
}

// A save taken mid-standoff resumes the same detour as an uninterrupted run:
// the standoff counters are part of the saved car.
func TestStandoffSurvivesSaveAndRestore(t *testing.T) {
	w, a, b := standoffWorld(t, Position{1, 2}, Position{5, 2})
	if err := w.DriveTo(a.ID, Position{5, 2}); err != nil {
		t.Fatal(err)
	}
	if err := w.DriveTo(b.ID, Position{1, 2}); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 4)
	if a.StuckTicks == 0 || b.StuckTicks == 0 || a.Pos == (Position{5, 2}) {
		t.Fatalf("no standoff to save: a=%+v b=%+v", a.StuckTicks, b.StuckTicks)
	}
	encoded, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(encoded, &saved); err != nil {
		t.Fatal(err)
	}
	restored := automationWorld(t)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 30)
	runTicks(restored, 30)
	want, _ := json.Marshal(w.ExportState())
	got, err := json.Marshal(restored.ExportState())
	if err != nil || !bytes.Equal(want, got) {
		t.Fatalf("restored standoff diverged: err=%v\n%s\n%s", err, want, got)
	}
}

// The live deadlock: a one-tile pocket T with two entrances. Two cars queue for
// T from both entrances while the car standing on T needs to leave through one
// of them. Nobody can pass the occupant's entrances, so without a retreat the
// cluster never opens and every car waits forever.
func TestAutopilotQueueOpensForOccupantToLeave(t *testing.T) {
	w, a, o := standoffWorld(t, Position{3, 2}, Position{3, 3})
	z := a.Clone()
	z.ID, z.Name = "car_zy", "ZY"
	z.Pos = Position{2, 3}
	w.Cars = append(w.Cars, z)
	// T is (3,3). Its only entrances are (3,2) and (2,3).
	for _, p := range []Position{{4, 3}, {3, 4}} {
		w.City.Grid[p.Y][p.X] = WaterTile
	}
	w.City.Grid[3][2] = RoadTile
	w.invalidateRoutes()
	tile := Position{3, 3}
	out := Position{5, 2}
	if err := w.DriveTo(o.ID, out); err != nil {
		t.Fatal(err)
	}
	if err := w.DriveTo(a.ID, tile); err != nil {
		t.Fatal(err)
	}
	if err := w.DriveTo(z.ID, tile); err != nil {
		t.Fatal(err)
	}
	runTicks(w, 60)
	if o.Pos != out {
		t.Fatalf("occupant never got out: o=%s (%q) a=%s (%q) z=%s (%q)", o.Pos, o.LastReject, a.Pos, a.LastReject, z.Pos, z.LastReject)
	}
	if a.Pos != tile && z.Pos != tile {
		t.Fatalf("nobody took the pocket after the occupant left: a=%s z=%s", a.Pos, z.Pos)
	}
}

// Two cars contesting an empty tile: the one that has waited longest goes first,
// whatever the ids. Otherwise a car that stepped aside to let another out would
// walk straight back into its own gap.
func TestLongestWaitingCarGetsContestedTile(t *testing.T) {
	w, a, b := standoffWorld(t, Position{2, 2}, Position{4, 2})
	a.QueuedMove, b.QueuedMove = East, West
	contested := Position{3, 2}
	b.StuckTile, b.StuckTicks = &contested, 5
	w.Advance()
	if b.Pos != contested || a.Pos != (Position{2, 2}) {
		t.Fatalf("a=%s b=%s: the longer-waiting car should have won", a.Pos, b.Pos)
	}
}
