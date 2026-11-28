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
	w.City.Kitchens[0].Bays = 2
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
	base := w.estimateFrom(w.City.Depots[0].Pos, k.Pos, cu.Pos, 0)
	if o.DeadlineTick != o.CreatedTick+base+20 {
		t.Fatalf("spawn deadline = %d, want %d", o.DeadlineTick, o.CreatedTick+base+20)
	}
	w.Tick = 5
	car := w.Cars[0]
	car.Pos = Position{5, 5}
	want := w.Tick + w.estimateFrom(car.Pos, k.Pos, cu.Pos, 0) + 15
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	if o.DeadlineTick != want {
		t.Fatalf("assignment deadline = %d, want %d", o.DeadlineTick, want)
	}
	w.Tick = o.ReadyTick + 1
	if got := w.estimateFrom(car.Pos, k.Pos, cu.Pos, o.ReadyTick); got != w.estimateFrom(car.Pos, k.Pos, cu.Pos, 0) {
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

func TestKitchenGatingAndBays(t *testing.T) {
	w := orderWorld(t)
	w.spawnOneFor(w.City.Customers[0])
	if w.KitchenSlots("k1") != 0 || w.KitchenQueue("k1") != 0 || w.Orders[0].ReadyTick != 0 {
		t.Fatal("undeclared kitchen prep ran without an unlock")
	}
	if got := w.City.CarCapacity(w.City.Kitchens[0].Pos); got != 1 {
		t.Fatalf("default kitchen bays = %d, want 1", got)
	}
	w = kitchenWorld(t, 8, 2)
	if got := w.City.CarCapacity(w.City.Kitchens[0].Pos); got != 2 {
		t.Fatalf("authored kitchen bays = %d, want 2", got)
	}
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
