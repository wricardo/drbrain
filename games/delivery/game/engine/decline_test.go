package engine

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDeclinePendingSettlesWithoutPenalty(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	w.Tick = 4
	money := w.Ledger.Money
	cash := len(w.Ledger.Cash)
	if err := w.DeclineOrder(o.ID); err != nil {
		t.Fatal(err)
	}
	if o.State != OrderDeclined || o.DeclinedTick != 4 || w.Ledger.DeclinedOrders != 1 || w.Ledger.TerminalOutcomes() != 1 {
		t.Fatalf("decline = %+v, ledger = %+v", o, w.Ledger)
	}
	if len(w.OpenOrders()) != 0 || w.customerPresent(o.CustomerID) {
		t.Fatal("declined order remains live")
	}
	if w.Ledger.Money != money || len(w.Ledger.Cash) != cash {
		t.Fatal("decline charged a cash penalty")
	}
	if w.Ledger.Reputation != w.maxReputation*0.5 {
		t.Fatal("decline was not represented by the rolling service aggregate")
	}
	if w.spawn.NextEligibleTick[o.CustomerID] <= w.Tick {
		t.Fatal("declined customer did not start its rest interval")
	}
	if err := w.AssignOrder(o.ID, w.Cars[0].ID); err == nil {
		t.Fatal("assigned a declined order")
	}
	if err := w.DeclineOrder(o.ID); err == nil {
		t.Fatal("declined twice")
	}
	w.Tick = o.DeadlineTick + 1
	w.expireOrders()
	if w.Ledger.DeclinedOrders != 1 || w.Ledger.ExpiredOrders != 0 {
		t.Fatal("terminal order was counted twice")
	}
	var events int
	for _, e := range w.Events {
		if e.Type == EventDeclined {
			events++
		}
	}
	if events != 1 {
		t.Fatalf("decline events = %d, want 1", events)
	}
}

func TestDeclineAssignedFreesReservation(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	o.Quantity = car.Class.Capacity
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	next := *o
	next.ID, next.State, next.AssignedCar = "next", OrderPending, ""
	w.Orders = append(w.Orders, &next)
	if err := w.AssignOrder(next.ID, car.ID); err == nil {
		t.Fatal("overbooked the full reserved hold")
	}
	if err := w.DeclineOrder(o.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.AssignOrder(next.ID, car.ID); err != nil {
		t.Fatalf("decline did not free reservation: %v", err)
	}
	if o.AssignedCar != car.ID || car.Load() != 0 {
		t.Fatal("decline lost assignment history or changed cargo")
	}
}

func TestDeclineRejectsCargoAndTerminalStates(t *testing.T) {
	for _, state := range []OrderState{OrderPickedUp, OrderDone, OrderExpired, OrderDeclined} {
		t.Run(string(state), func(t *testing.T) {
			w := orderWorld(t)
			w.Advance()
			o := firstOrder(t, w)
			o.State = state
			before := w.ExportState()
			err := w.DeclineOrder(o.ID)
			if err == nil {
				t.Fatal("declined a non-declinable order")
			}
			if state == OrderPickedUp && !strings.Contains(err.Error(), "cargo on board: deliver it or let it expire") {
				t.Fatalf("cargo error = %v", err)
			}
			if !reflect.DeepEqual(before, w.ExportState()) {
				t.Fatal("rejected decline changed world")
			}
		})
	}
}

func TestDeclineGuardsRunAndMechanic(t *testing.T) {
	// Tier 1 must not apply on the first tick, or decline would already be
	// unlocked by the time the guard is checked.
	w, _ := tierWorld(t, []TierConfig{tierZero(), {ID: "t1", Title: "Triage",
		Requires: TierRequires{MinTick: 1000}, Unlocks: []string{string(MechDecline)}}})
	w.Advance()
	o := firstOrder(t, w)
	if err := w.DeclineOrder(o.ID); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked decline = %v", err)
	}
	if err := w.ApplyNextTierForTest(); err != nil {
		t.Fatal(err)
	}
	if err := w.DeclineOrder(o.ID); err != nil {
		t.Fatalf("unlocked decline = %v", err)
	}
	legacy := orderWorld(t)
	if err := legacy.DeclineOrder("missing"); !errors.Is(err, ErrNoOrder) {
		t.Fatalf("unknown order = %v", err)
	}
	legacy.EndRun(EndRetired)
	if err := legacy.DeclineOrder("missing"); !errors.Is(err, ErrRunOver) {
		t.Fatalf("finished run = %v", err)
	}
}

func TestDeclineSaveRoundTripAndLegacyDefaults(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	w.Tick = 7
	if err := w.DeclineOrder(firstOrder(t, w).ID); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	restored := orderWorld(t)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(restored.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("round trip changed state:\n%s\n%s", data, got)
	}
	old := orderWorld(t).ExportState()
	old.Version = 3
	if err := restored.ImportState(old); err != nil {
		t.Fatal(err)
	}
	if restored.Ledger.DeclinedOrders != 0 {
		t.Fatal("old save gained declined outcomes")
	}
}

func TestTerminalTransitionsRecordOneOutcome(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(map[bool]string{false: "on_time", true: "late"}[late], func(t *testing.T) {
			w := orderWorld(t)
			w.Advance()
			o := firstOrder(t, w)
			car := w.Cars[0]
			if err := w.AssignOrder(o.ID, car.ID); err != nil {
				t.Fatal(err)
			}
			kitchen, _ := w.kitchenByID(o.KitchenID)
			customer, _ := w.customerByID(o.CustomerID)
			car.Pos = kitchen.Pos
			w.resolveTileInteractions(car)
			if late {
				w.Tick = o.DeadlineTick + 1
			}
			car.Pos = customer.Pos
			w.resolveTileInteractions(car)
			w.resolveTileInteractions(car)
			w.expireOrders()
			if o.State != OrderDone || w.Ledger.TerminalOutcomes() != 1 || w.Ledger.DeliveriesByItem[o.Item] != 1 {
				t.Fatalf("delivery counted incorrectly: %+v", w.Ledger)
			}
			if late && (w.Ledger.LateDeliveries != 1 || w.Ledger.Deliveries != 0) || !late && (w.Ledger.Deliveries != 1 || w.Ledger.LateDeliveries != 0) {
				t.Fatalf("wrong delivery outcome: %+v", w.Ledger)
			}
		})
	}
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	w.Tick = o.DeadlineTick + 1
	w.expireOrders()
	w.expireOrders()
	if w.Ledger.ExpiredOrders != 1 || w.Ledger.TerminalOutcomes() != 1 {
		t.Fatalf("expiry counted incorrectly: %+v", w.Ledger)
	}
}
