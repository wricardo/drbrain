package engine

import (
	"errors"
	"math"
	"testing"
)

// fleetWorld is orderWorld with a second car, so a reassignment has somewhere
// to go and a batch can commit to distinct cars.
func fleetWorld(t *testing.T) *World {
	t.Helper()
	w := orderWorld(t)
	second := w.Cars[0].Clone()
	second.ID, second.Name, second.Pos = "car_2", "S2", Position{X: 1, Y: 2}
	w.Cars = append(w.Cars, second)
	return w
}

func pendingCopy(o *Order, id string) *Order {
	cp := *o
	cp.ID, cp.State, cp.AssignedCar = id, OrderPending, ""
	cp.DeadlineQuoted = false
	return &cp
}

func TestAssignOrdersIsAtomic(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	err := w.AssignOrders([]Assignment{
		{OrderID: o.ID, CarID: car.ID},
		{OrderID: "missing", CarID: w.Cars[1].ID},
	})
	if !errors.Is(err, ErrNoOrder) {
		t.Fatalf("assignOrders error = %v, want ErrNoOrder", err)
	}
	// Rolling back restores the world wholesale, so the pointers taken before
	// the call are stale clones by design; every caller identifies orders and
	// cars by id.
	o, ok := w.Order(o.ID)
	if !ok {
		t.Fatal("order vanished in rollback")
	}
	car, ok = w.Car(car.ID)
	if !ok {
		t.Fatal("car vanished in rollback")
	}
	if o.State != OrderPending || o.AssignedCar != "" {
		t.Fatalf("first assignment survived a failed batch: state=%s car=%q", o.State, o.AssignedCar)
	}
	if car.AutoRun || reservedBoxes(w, car) != 0 {
		t.Fatalf("failed batch left car committed: autorun=%v reserved=%d", car.AutoRun, reservedBoxes(w, car))
	}
	if len(w.OpenOrders()) != 1 {
		t.Fatalf("failed batch changed the open queue: %d", len(w.OpenOrders()))
	}
}

func TestAssignOrdersCommitsEveryRow(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	o.Quantity = 1
	other := pendingCopy(o, "order_2")
	w.Orders = append(w.Orders, other)

	if err := w.AssignOrders([]Assignment{
		{OrderID: o.ID, CarID: w.Cars[0].ID},
		{OrderID: other.ID, CarID: w.Cars[1].ID},
	}); err != nil {
		t.Fatal(err)
	}
	if o.AssignedCar != w.Cars[0].ID || other.AssignedCar != w.Cars[1].ID {
		t.Fatalf("batch assignments = %q/%q", o.AssignedCar, other.AssignedCar)
	}
}

func TestAssignOrdersRejectsEmptyBatch(t *testing.T) {
	w := fleetWorld(t)
	if err := w.AssignOrders(nil); err == nil {
		t.Fatal("empty batch accepted")
	}
}

func TestReassignOrderKeepsOriginalOnFailure(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	o.Quantity = 2
	from, to := w.Cars[0], w.Cars[1]
	if err := w.AssignOrder(o.ID, from.ID); err != nil {
		t.Fatal(err)
	}
	deadline := o.DeadlineTick

	// Fill the target's hold so the move is refused after the engine has
	// already been told to leave the old car; the old assignment must survive.
	blocker := pendingCopy(o, "order_blocker")
	blocker.Quantity = to.Class.Capacity
	w.Orders = append(w.Orders, blocker)
	if err := w.AssignOrder(blocker.ID, to.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.ReassignOrder(o.ID, to.ID); err == nil {
		t.Fatal("reassign overbooked the target car")
	}
	if o.AssignedCar != from.ID || o.State != OrderAssigned {
		t.Fatalf("failed reassign lost the original: car=%q state=%s", o.AssignedCar, o.State)
	}
	if o.DeadlineTick != deadline {
		t.Fatalf("failed reassign moved the deadline: %d != %d", o.DeadlineTick, deadline)
	}
}

func TestReassignOrderMovesWithoutExtendingTheDeadline(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	o.Quantity = 1
	from, to := w.Cars[0], w.Cars[1]
	if err := w.AssignOrder(o.ID, from.ID); err != nil {
		t.Fatal(err)
	}
	deadline := o.DeadlineTick
	if err := w.ReassignOrder(o.ID, to.ID); err != nil {
		t.Fatal(err)
	}
	if o.AssignedCar != to.ID || o.State != OrderAssigned {
		t.Fatalf("reassign = car %q state %s", o.AssignedCar, o.State)
	}
	if o.DeadlineTick != deadline {
		t.Fatalf("reassign extended the deadline: %d != %d", o.DeadlineTick, deadline)
	}
	// Reassigning to the same car is a no-op, not an error.
	if err := w.ReassignOrder(o.ID, to.ID); err != nil {
		t.Fatalf("same-car reassign: %v", err)
	}
}

func TestReassignOrderRejectsPendingAndPickedUp(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	o.Quantity = 1
	if err := w.ReassignOrder(o.ID, w.Cars[1].ID); err == nil {
		t.Fatal("reassigned a pending order")
	}
	o.State = OrderPickedUp
	if err := w.ReassignOrder(o.ID, w.Cars[1].ID); err == nil {
		t.Fatal("reassigned an order already aboard")
	}
}

func TestAssignQuotesCoversRequestedCars(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)

	qs, err := w.AssignQuotes(o.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 2 {
		t.Fatalf("fleet quotes = %d", len(qs))
	}
	for _, q := range qs {
		if q.OrderID != o.ID || q.CarID == "" {
			t.Fatalf("quote lost its identity: %+v", q)
		}
	}
	qs, err = w.AssignQuotes(o.ID, []string{w.Cars[0].ID, w.Cars[0].ID, w.Cars[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 2 || qs[0].CarID != w.Cars[0].ID || qs[1].CarID != w.Cars[1].ID {
		t.Fatalf("duplicate car ids not collapsed in request order: %+v", qs)
	}
	if _, err := w.AssignQuotes("missing", nil); !errors.Is(err, ErrNoOrder) {
		t.Fatalf("unknown order = %v", err)
	}
	if _, err := w.AssignQuotes(o.ID, []string{"missing"}); !errors.Is(err, ErrNoCar) {
		t.Fatalf("unknown car = %v", err)
	}
}

func TestCarQuotesSkipsWorkHeldByAnotherCar(t *testing.T) {
	w := fleetWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	o.Quantity = 1
	mine := w.Cars[0]
	other := w.Cars[1]
	if err := w.AssignOrder(o.ID, mine.ID); err != nil {
		t.Fatal(err)
	}
	candidate := pendingCopy(o, "order_candidate")
	held := pendingCopy(o, "order_held")
	w.Orders = append(w.Orders, candidate, held)
	if err := w.AssignOrder(held.ID, other.ID); err != nil {
		t.Fatal(err)
	}

	qs, err := w.CarQuotes(mine.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, q := range qs {
		if q.CarID != mine.ID {
			t.Fatalf("quote for another car: %+v", q)
		}
		got[q.OrderID] = true
	}
	if !got[o.ID] || !got[candidate.ID] {
		t.Fatalf("car quotes = %v, want the assigned order and the pending candidate", got)
	}
	if got[held.ID] {
		t.Fatal("car quotes included work held by another car")
	}
	if qs, err = w.CarQuotes(mine.ID, 1); err != nil || len(qs) != 1 {
		t.Fatalf("limit = %d, %v; want 1", len(qs), err)
	}
	if _, err := w.CarQuotes("missing", 5); !errors.Is(err, ErrNoCar) {
		t.Fatalf("unknown car = %v", err)
	}
}

func TestCarRouteQuotePricesTheEngineRoute(t *testing.T) {
	w := fleetWorld(t)
	car := w.Cars[0]
	q, err := w.CarRouteQuote(car.ID, w.City.Kitchens[0].Pos)
	if err != nil {
		t.Fatal(err)
	}
	if !q.Reachable || q.Tiles == 0 || q.Energy == 0 {
		t.Fatalf("route quote = %+v", q)
	}
	if q.BatteryAfter != car.Battery-q.Energy {
		t.Fatalf("batteryAfter = %d, energy %d, battery %d", q.BatteryAfter, q.Energy, car.Battery)
	}
	if q.EnergyCost != int(math.Ceil(float64(q.Energy)*q.EnergyUnitPrice)) {
		t.Fatalf("energyCost = %d for %d × %v", q.EnergyCost, q.Energy, q.EnergyUnitPrice)
	}
	if same, err := w.CarRouteQuote(car.ID, car.Pos); err != nil || !same.Reachable || same.Tiles != 0 {
		t.Fatalf("same-tile quote = %+v, %v", same, err)
	}
	if _, err := w.CarRouteQuote(car.ID, Position{X: -1, Y: 0}); !errors.Is(err, ErrOffGrid) {
		t.Fatalf("off-grid error = %v", err)
	}
	if _, err := w.CarRouteQuote("missing", Position{}); !errors.Is(err, ErrNoCar) {
		t.Fatalf("unknown car = %v", err)
	}
}

// reservedBoxes is the test-side read of the capacity an assignment holds.
func reservedBoxes(w *World, car *Car) int { return car.Load() + w.reservedBoxes(car.ID, "") }
