package engine

import (
	"fmt"
	"strings"
	"testing"
)

// TestAdvanceReturnsItsOwnEventsWhenTheLogIsFull pins a silent data-loss bug.
//
// Advance used to return `w.Events[start:]`. Once the retained log hit
// max_events, emit trimmed from the front and the slice came back empty, so a
// caller polling Advance for "what just happened" got nothing — exactly when a
// long-running session most needs the feed.
func TestAdvanceReturnsItsOwnEventsWhenTheLogIsFull(t *testing.T) {
	w := tinyWorld(t)
	car := w.Cars[0]

	// Fill the retained log past its cap. Blocked moves now report once per
	// streak, so the log is filled directly: this test is about which events
	// Advance returns, not about what produces them.
	for range w.maxEvents + 50 {
		w.emit(EventBlocked, car, "filler")
	}
	if len(w.Events) != w.maxEvents {
		t.Fatalf("precondition: retained log is %d events, want it pinned at the %d cap",
			len(w.Events), w.maxEvents)
	}

	evs := func() []Event {
		car.Pos = Position{1, 1}
		_ = w.QueueMove(car.ID, West)
		return w.Advance()
	}()

	if len(evs) == 0 {
		t.Fatal("Advance returned no events with a full log: the feed silently drops")
	}
	if !strings.Contains(evs[0].Message, string(WaterTile)) {
		t.Errorf("first event = %q, want the block just reported", evs[0].Message)
	}
	if len(w.Events) > w.maxEvents {
		t.Errorf("retained log is %d events, over the %d cap", len(w.Events), w.maxEvents)
	}
}

// TestImportDropsLegacyFeedRows: sessions saved before movement and order
// spawns left the feed still carry car_moved and order_spawned rows. Reloading
// must not resurrect them in the activity panel, while every event the player
// can act on survives.
func TestImportDropsLegacyFeedRows(t *testing.T) {
	w := tinyWorld(t)
	saved := w.ExportState()
	saved.Events = []Event{
		{Tick: 1, Type: legacyEventMoved, Message: "S1 moved S"},
		{Tick: 2, Type: legacyEventSpawned, Message: "C wants 1× Pizza"},
		{Tick: 3, Type: EventBlocked, Message: "S1 has no battery left"},
	}

	restored := tinyWorld(t)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}

	if len(restored.Events) != 1 {
		t.Fatalf("restored %d events, want the movement and spawn rows dropped", len(restored.Events))
	}
	if restored.Events[0].Type != EventBlocked {
		t.Fatalf("kept event = %q, want the blocked event", restored.Events[0].Type)
	}
}

// TestBlockedRowsCollapsePerStreak pins the feed's noise floor. A car refused
// every tick for the same reason filled the capped ring with one car's
// problem, hiding the deliveries and expiries behind it; the row must appear
// once, come back when the reason changes, and come back after the car moves.
func TestBlockedRowsCollapsePerStreak(t *testing.T) {
	w := tinyWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 1}

	// The depot's west edge is water: a queued westward step is refused on
	// every tick, and the queue is refilled each time so the car keeps trying.
	blockedRows := func() int {
		n := 0
		for _, e := range w.Events {
			if e.Type == EventBlocked {
				n++
			}
		}
		return n
	}
	for range 5 {
		_ = w.QueueMove(car.ID, West)
		w.Advance()
	}
	if got := blockedRows(); got != 1 {
		t.Fatalf("blocked rows = %d after 5 identical refusals, want 1", got)
	}
	if car.RejectedSteps != 5 {
		t.Fatalf("RejectedSteps = %d, want every refused step counted", car.RejectedSteps)
	}

	// A different obstacle is a different row: the message changes, so the
	// player learns the car is now stuck on something else.
	_ = w.QueueMove(car.ID, North)
	w.Advance()
	if got := blockedRows(); got != 2 {
		t.Fatalf("blocked rows = %d after a different refusal, want 2", got)
	}

	// Driving resets the streak, so the next refusal reports again.
	car.Pos = Position{2, 2}
	_ = w.QueueMove(car.ID, West)
	evs := w.Advance()
	if len(evs) != 0 {
		t.Fatalf("a successful step emitted %v, want nothing", evs)
	}
	_ = w.QueueMove(car.ID, West)
	w.Advance()
	if got := blockedRows(); got != 3 {
		t.Fatalf("blocked rows = %d after moving then being refused, want 3", got)
	}
}

// TestExpiredRowNamesTheCustomerAndBothCosts: the expiry row is the only place
// a player learns an order was lost, so it must carry who it was for, how much,
// and what the miss cost. The order is terminal by then and gone from the live
// list, so nothing else in the snapshot says whose it was.
func TestExpiredRowNamesTheCustomerAndBothCosts(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	o.Quantity = 3

	w.Tick = o.DeadlineTick + 1
	w.expireOrders()

	var row *Event
	for i := range w.Events {
		if w.Events[i].Type == EventExpired {
			row = &w.Events[i]
		}
	}
	if row == nil {
		t.Fatal("no expiry row")
	}
	for _, want := range []string{"Cust", "3×", "Pizza", fmt.Sprintf("-$%d", o.Penalty), "rep -"} {
		if !strings.Contains(row.Message, want) {
			t.Errorf("expiry message %q is missing %q", row.Message, want)
		}
	}
}

// TestOffGridMoveIsReportedAsOffGrid pins the distinction between the map edge
// and unexplored fog. Both block, but reporting a boundary as "unexplored" told
// the player to buy a district that does not exist.
func TestOffGridMoveIsReportedAsOffGrid(t *testing.T) {
	w := tinyWorld(t)
	car := w.Cars[0]

	// Make the western border walkable and park the car on it, so the only
	// thing that can reject a westward step is the edge of the grid.
	if err := w.City.SetTerrain(Position{0, 1}, RoadTile); err != nil {
		t.Fatal(err)
	}
	car.Pos = Position{0, 1}

	if err := w.QueueMove(car.ID, West); err != nil {
		t.Fatal(err)
	}
	w.Advance()

	if car.LastReject != RejectOffGrid {
		t.Fatalf("stepping off the grid: LastReject = %q, want %q", car.LastReject, RejectOffGrid)
	}
	if car.Pos != (Position{0, 1}) {
		t.Fatalf("car moved off-grid to %s", car.Pos)
	}
}

// TestBlockedMoveIntoTerrainNamesTheTerrain keeps the message useful without
// leaking what is under the fog.
func TestBlockedMoveIntoTerrainNamesTheTerrain(t *testing.T) {
	w := tinyWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 1}

	if err := w.QueueMove(car.ID, North); err != nil {
		t.Fatal(err)
	}
	evs := w.Advance()

	if car.LastReject != RejectBlocked {
		t.Fatalf("LastReject = %q, want %q", car.LastReject, RejectBlocked)
	}
	if len(evs) == 0 || !strings.Contains(evs[0].Message, string(WaterTile)) {
		t.Fatalf("blocked event should name the terrain, got %v", evs)
	}
}

// TestHiddenTileBlocksWithoutRevealingTerrain: a fogged tile must report
// "unexplored", never the terrain underneath, or the fog leaks the map.
func TestHiddenTileBlocksWithoutRevealingTerrain(t *testing.T) {
	w := tinyWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 1}
	w.City.HideRect(1, 0, 1, 0) // hide the water tile north of the depot

	if err := w.QueueMove(car.ID, North); err != nil {
		t.Fatal(err)
	}
	evs := w.Advance()

	if car.LastReject != RejectBlocked {
		t.Fatalf("LastReject = %q, want %q", car.LastReject, RejectBlocked)
	}
	if len(evs) == 0 {
		t.Fatal("no event for a blocked move")
	}
	if !strings.Contains(evs[0].Message, "unexplored") {
		t.Fatalf("fogged tile should read as unexplored, got %q", evs[0].Message)
	}
	if strings.Contains(evs[0].Message, string(WaterTile)) {
		t.Fatalf("blocked message leaks hidden terrain: %q", evs[0].Message)
	}
}

// Orders for the same customer all complete on one arrival. The dropoff loop
// used to break after the first, so a loaded van had to leave and re-enter the
// address once per box — invisible with a 1-slot scooter, wrong with a van.
func TestAllCargoForOneCustomerIsDeliveredOnArrival(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	car := w.Cars[0]
	car.Class.Capacity = 12

	// A customer address that is walkable from a neighbouring tile, read from
	// the map rather than hardcoded.
	var anna Position
	for _, cu := range w.City.Customers {
		if cu.ID == "c_anna" {
			anna = cu.Pos
		}
	}
	if anna == (Position{}) {
		t.Fatal("shipped city has no c_anna")
	}
	car.Pos = anna
	car.Cargo = nil
	car.cargoBoxes = 0
	for i := range 3 {
		o := &Order{
			ID: "x" + string(rune('a'+i)), Item: "pizza", KitchenID: "k_pizza",
			CustomerID: "c_anna", State: OrderPickedUp, AssignedCar: car.ID,
			DeadlineTick: 10000, Reward: 40, Quantity: 2,
		}
		w.Orders = append(w.Orders, o)
		car.addCargo(o.ID, o.Boxes())
	}
	// resolveTileInteractions only runs for cars that moved; step in from a
	// walkable neighbour and back onto the customer tile.
	approach, ok := firstWalkableNeighbour(w.City, anna)
	if !ok {
		t.Fatal("customer tile has no walkable neighbour")
	}
	car.Pos = approach
	dir := directionBetween(approach, anna)
	if dir == "" {
		t.Fatal("no direction from approach to customer")
	}
	_ = w.QueueMove(car.ID, dir)
	w.Advance()
	done := 0
	for _, o := range w.Orders {
		if o.State == OrderDone {
			done++
		}
	}
	if done != 3 {
		t.Errorf("only %d of 3 same-customer orders delivered on arrival", done)
	}
}

// firstWalkableNeighbour returns any walkable neighbour of p.
func firstWalkableNeighbour(c *City, p Position) (Position, bool) {
	for _, d := range AllDirections {
		if n, ok := p.Neighbour(d); ok && c.Walkable(n) {
			return n, true
		}
	}
	return Position{}, false
}

// directionBetween returns the single step that takes from to to.
func directionBetween(from, to Position) Direction {
	for _, d := range AllDirections {
		if n, ok := from.Neighbour(d); ok && n == to {
			return d
		}
	}
	return ""
}
