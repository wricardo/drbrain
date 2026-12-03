package engine

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func kitchenWorld(t *testing.T, prep, slots int) *World {
	t.Helper()
	w := orderWorld(t)
	w.City.Kitchens[0].PrepTicks = map[string]int{"pizza": prep}
	w.City.Kitchens[0].Slots = slots
	grant(w, MechKitchenPrep)
	return w
}

func TestKitchenParallelSlotsAndDeterminism(t *testing.T) {
	var previous []byte
	for range 2 {
		w := kitchenWorld(t, 8, 2)
		for range 3 {
			if !w.spawnOneFor(w.City.Customers[0]) {
				t.Fatal("spawn failed")
			}
		}
		got := []int64{w.Orders[0].ReadyTick, w.Orders[1].ReadyTick, w.Orders[2].ReadyTick}
		if !reflect.DeepEqual(got, []int64{8, 8, 16}) {
			t.Fatalf("ready ticks = %v, want [8 8 16]", got)
		}
		if w.KitchenSlots("k1") != 2 || w.KitchenQueue("k1") != 3 {
			t.Fatalf("slots/queue = %d/%d, want 2/3", w.KitchenSlots("k1"), w.KitchenQueue("k1"))
		}
		state, err := json.Marshal(w.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && !bytes.Equal(previous, state) {
			t.Fatal("same seed and commands produced different saves")
		}
		previous = state
		w.Tick = 8
		if w.KitchenQueue("k1") != 1 {
			t.Fatalf("queue at tick 8 = %d, want 1", w.KitchenQueue("k1"))
		}
	}
}

func TestKitchenSameTickFIFOUsesID(t *testing.T) {
	w := kitchenWorld(t, 8, 1)
	w.orderSeq = 8
	for range 3 {
		w.spawnOneFor(w.City.Customers[0])
	}
	for _, o := range w.Orders {
		want := map[string]int64{"ord_10": 8, "ord_11": 16, "ord_9": 24}[o.ID]
		if o.ReadyTick != want {
			t.Fatalf("%s ready = %d, want %d", o.ID, o.ReadyTick, want)
		}
		base := w.estimateTicks(w.City.Kitchens[0].Pos, w.City.Customers[0].Pos, 0)
		if o.DeadlineTick != base+want {
			t.Fatalf("%s deadline = %d, want %d", o.ID, o.DeadlineTick, base+want)
		}
	}
}

func TestKitchenPreservesOlderReservations(t *testing.T) {
	w := kitchenWorld(t, 8, 2)
	for range 3 {
		w.spawnOneFor(w.City.Customers[0])
	}
	w.Tick = 4
	w.spawnOneFor(w.City.Customers[0])
	if got := w.Orders[3].ReadyTick; got != 16 {
		t.Fatalf("fourth ready = %d, want 16", got)
	}
	if w.Orders[0].ReadyTick != 8 || w.Orders[1].ReadyTick != 8 || w.Orders[2].ReadyTick != 16 {
		t.Fatal("spawning rewrote older reservations")
	}
	w.Orders[0].State = OrderDeclined
	w.Tick = 9
	w.spawnOneFor(w.City.Customers[0])
	if got := w.Orders[4].ReadyTick; got != 24 {
		t.Fatalf("fifth ready = %d, want 24", got)
	}
}

func TestKitchenEarlyArrivalWaitsUntilReadyWithoutMoving(t *testing.T) {
	w := kitchenWorld(t, 8, 2)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	if o.State != OrderAssigned || car.WaitingAt == nil {
		t.Fatalf("early arrival state/wait = %s/%v", o.State, car.WaitingAt)
	}
	for w.Tick < o.ReadyTick {
		w.Advance()
		if o.State != OrderAssigned {
			t.Fatalf("picked up before ready tick %d", o.ReadyTick)
		}
	}
	w.Advance()
	if o.State != OrderPickedUp || len(car.Cargo) != 1 || car.WaitingAt != nil {
		t.Fatalf("ready pickup state/cargo/wait = %s/%v/%v", o.State, car.Cargo, car.WaitingAt)
	}
}

func TestKitchenLateArrivalPicksUpImmediately(t *testing.T) {
	w := kitchenWorld(t, 3, 1)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	for w.Tick <= o.ReadyTick {
		w.Advance()
	}
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	if o.State != OrderPickedUp {
		t.Fatalf("late arrival state = %s, want PICKED_UP", o.State)
	}
}

func TestKitchenAssignmentWhileParkedDoesNotCountAsArrival(t *testing.T) {
	w := kitchenWorld(t, 4, 1)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	for w.Tick <= o.ReadyTick+1 {
		w.Advance()
	}
	if o.State != OrderAssigned || car.WaitingAt != nil {
		t.Fatalf("parked assignment picked up: state/wait = %s/%v", o.State, car.WaitingAt)
	}
	driveTo(t, w, car, Position{3, 1})
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	if o.State != OrderPickedUp {
		t.Fatalf("return arrival state = %s, want PICKED_UP", o.State)
	}
}

func TestKitchenLeavingClearsWaitingEligibility(t *testing.T) {
	w := kitchenWorld(t, 8, 1)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	driveTo(t, w, car, Position{3, 1})
	if car.WaitingAt != nil {
		t.Fatal("leaving kitchen retained waiting position")
	}
	// A restored or externally moved car must not use a stale arrival marker.
	stale := w.City.Kitchens[0].Pos
	car.WaitingAt = &stale
	w.Tick = o.ReadyTick
	w.resolveWaitingKitchens()
	if o.State != OrderAssigned || car.WaitingAt != nil {
		t.Fatal("stale waiting marker collected an order away from the kitchen")
	}
}

func TestKitchenPrepIncludedInSpawnAndAssignmentDeadline(t *testing.T) {
	w := kitchenWorld(t, 20, 1)
	w.Advance()
	o := firstOrder(t, w)
	k, cu := w.City.Kitchens[0], w.City.Customers[0]
	base := w.estimateFrom(w.City.Depots[0].Pos, k.Pos, cu.Pos, 0, 0)
	if o.DeadlineTick != o.CreatedTick+base+20 {
		t.Fatalf("spawn deadline = %d, want %d", o.DeadlineTick, o.CreatedTick+base+20)
	}
	w.Tick = 5
	car := w.Cars[0]
	car.Pos = Position{5, 5}
	want := w.Tick + w.estimateFrom(car.Pos, k.Pos, cu.Pos, 0, 0) + 15
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	if o.DeadlineTick != want {
		t.Fatalf("assignment deadline = %d, want %d", o.DeadlineTick, want)
	}
	w.Tick = o.ReadyTick + 1
	if got := w.estimateFrom(car.Pos, k.Pos, cu.Pos, o.ReadyTick, 0); got != w.estimateFrom(car.Pos, k.Pos, cu.Pos, 0, 0) {
		t.Fatal("finished prep still extends deadline estimate")
	}
}

func TestKitchenReadyOnDeadlinePicksUpBeforeExpiry(t *testing.T) {
	w := kitchenWorld(t, 8, 1)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	o.DeadlineTick = o.ReadyTick
	for w.Tick <= o.ReadyTick {
		w.Advance()
	}
	if o.State != OrderPickedUp {
		t.Fatalf("ready-on-deadline state = %s, want PICKED_UP", o.State)
	}
}

func TestKitchenGatingAndUnlimitedParking(t *testing.T) {
	w := orderWorld(t)
	w.spawnOneFor(w.City.Customers[0])
	if w.KitchenSlots("k1") != 0 || w.KitchenQueue("k1") != 0 || w.Orders[0].ReadyTick != 0 {
		t.Fatal("undeclared kitchen prep ran without an unlock")
	}
	if got := w.City.CarCapacity(w.City.Kitchens[0].Pos); got != UnlimitedCarCapacity {
		t.Fatalf("kitchen car capacity = %d, want unlimited", got)
	}
	if got := w.City.CarCapacity(w.City.Customers[0].Pos); got != UnlimitedCarCapacity {
		t.Fatalf("customer car capacity = %d, want unlimited", got)
	}
	w = kitchenWorld(t, 8, 2)
	w.unlocked = map[Mechanic]bool{}
	w.spawnOneFor(w.City.Customers[0])
	if w.KitchenSlots("k1") != 0 || w.KitchenQueue("k1") != 0 || w.Orders[0].ReadyTick != 0 {
		t.Fatal("locked kitchen prep still ran")
	}
	grant(w, MechKitchenPrep)
	if w.KitchenSlots("k1") != 2 {
		t.Fatal("tier unlock did not enable declared kitchen prep")
	}
	if w.KitchenSlots("missing") != 0 || w.KitchenQueue("missing") != 0 {
		t.Fatal("unknown kitchen has slots or queue")
	}
}

func TestKitchenCityCloneOwnsPreparationMap(t *testing.T) {
	w := kitchenWorld(t, 8, 2)
	clone := w.City.Clone()
	clone.Kitchens[0].PrepTicks["pizza"] = 99
	clone.Kitchens[0].Menu[0] = "other"
	if w.City.Kitchens[0].PrepTicks["pizza"] != 8 || w.City.Kitchens[0].Menu[0] != "pizza" {
		t.Fatal("cloned kitchen aliases source configuration")
	}
}

func TestKitchenWaitingSaveRoundTrip(t *testing.T) {
	w := kitchenWorld(t, 8, 1)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	before := w.ExportState()
	data, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	restored := kitchenWorld(t, 8, 1)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	after := restored.ExportState()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("kitchen wait state changed across save round trip")
	}
	if restored.Orders[0].ReadyTick != o.ReadyTick || restored.Cars[0].WaitingAt == nil {
		t.Fatal("kitchen preparation or arrival was not saved")
	}
	after.Cars[0].WaitingAt.X++
	if restored.Cars[0].WaitingAt.X != car.Pos.X {
		t.Fatal("exported waiting position aliases live car")
	}
	for restored.Tick <= restored.Orders[0].ReadyTick {
		restored.Advance()
	}
	if restored.Orders[0].State != OrderPickedUp {
		t.Fatal("restored waiting car did not collect ready order")
	}
}

// An arrival covers the work that was assigned before it. Work assigned to the
// same car while it waits does not ride along: it still needs its own arrival,
// so the car leaves and comes back instead of standing still.
func TestKitchenWaitDoesNotCoverLaterAssignment(t *testing.T) {
	w := kitchenWorld(t, 8, 1)
	w.Advance()
	first := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(first.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	if !w.spawnOneFor(w.City.Customers[0]) {
		t.Fatal("second order did not spawn")
	}
	later := w.Orders[1]
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	if car.WaitingAt == nil || car.WaitingFor(later.ID) {
		t.Fatalf("arrival state = %v/%v, want a wait for the first order only", car.WaitingAt, car.WaitingOrders)
	}
	if err := w.AssignOrder(later.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	for w.Tick <= later.ReadyTick {
		w.Advance()
	}
	if first.State != OrderPickedUp {
		t.Fatalf("covered order state = %s, want PICKED_UP", first.State)
	}
	if later.State != OrderAssigned || car.WaitingFor(later.ID) {
		t.Fatalf("later assignment state/wait = %s/%v, want it waiting for an arrival", later.State, car.WaitingOrders)
	}
	driveTo(t, w, car, Position{3, 1})
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	if later.State != OrderPickedUp {
		t.Fatalf("return arrival state = %s, want PICKED_UP", later.State)
	}
}

// The quote charges the out-and-back a parked car owes before pickup fires, and
// still exempts a car whose registered arrival covers the order.
func TestKitchenParkedQuoteChargesTheDetour(t *testing.T) {
	w := kitchenWorld(t, 8, 1)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	kitchen, customer := w.City.Kitchens[0].Pos, w.City.Customers[0].Pos
	driveTo(t, w, car, kitchen)
	_, deliveryEnergy, ok := w.RouteQuote(car, kitchen, customer)
	if !ok {
		t.Fatal("no delivery route")
	}

	q, err := w.AssignQuote(o.ID, car.ID)
	if err != nil {
		t.Fatal(err)
	}
	if q.DeadheadTiles != pickupDetourSteps || q.Energy != deliveryEnergy+pickupDetourSteps {
		t.Fatalf("parked quote = %+v, want %d deadhead tiles and the detour's energy", q, pickupDetourSteps)
	}
	if q.BatteryAfter != car.Battery-q.Energy {
		t.Fatalf("battery after = %d, want %d", q.BatteryAfter, car.Battery-q.Energy)
	}
	want := w.Tick + w.estimateFrom(kitchen, kitchen, customer, o.ReadyTick, pickupDetourSteps)
	if got, ok := w.AssignmentDeadline(o, car.Pos); !ok || got != want || q.DeadlineTick != want {
		t.Fatalf("deadline = %d/%d, want %d with the detour", q.DeadlineTick, got, want)
	}

	// A real arrival that already covers the order needs no detour at all.
	w2 := kitchenWorld(t, 8, 1)
	w2.Advance()
	o2 := firstOrder(t, w2)
	car2 := w2.Cars[0]
	if err := w2.AssignOrder(o2.ID, car2.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w2, car2, kitchen)
	if !w2.waitingFor(car2, o2) {
		t.Fatal("arrival did not register a wait for the assigned order")
	}
	if q2, err := w2.AssignQuote(o2.ID, car2.ID); err != nil || q2.DeadheadTiles != 0 || q2.Energy != deliveryEnergy {
		t.Fatalf("waiting quote = %+v (err %v), want no detour", q2, err)
	}
}
