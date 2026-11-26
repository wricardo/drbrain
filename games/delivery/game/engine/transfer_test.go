package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func transferWorld(t *testing.T) (*World, *CityConfig, *Order, *Car, *Car) {
	t.Helper()
	tier := tierZero()
	tier.Unlocks = append(tier.Unlocks, string(MechTransfer), string(MechColdChain))
	w, cfg := tierWorld(t, []TierConfig{tier})
	to, err := w.BuyCar("scooter", "d1")
	if err != nil {
		t.Fatal(err)
	}
	from := w.Cars[0]
	w.Tick = 7
	o := &Order{ID: "transfer-order", Item: "pizza", Kind: KindStandard, Quantity: 2,
		KitchenID: "k1", CustomerID: "c1", State: OrderPending, DeadlineTick: 1000, DeadlineQuoted: true}
	w.Orders = append(w.Orders, o)
	if err := w.AssignOrder(o.ID, from.ID); err != nil {
		t.Fatal(err)
	}
	from.Pos = w.City.Kitchens[0].Pos
	w.resolveTileInteractions(from)
	if o.State != OrderPickedUp || from.Load() != 2 {
		t.Fatal("transfer fixture did not pick up cargo")
	}
	from.Pos = to.Pos
	return w, cfg, o, from, to
}

func transferJSON(t *testing.T, w *World) []byte {
	t.Helper()
	raw, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestTransferOrderAtDepot(t *testing.T) {
	w, cfg, o, from, to := transferWorld(t)
	before := w.ExportState()
	paused, speed := w.Paused, w.Speed
	quoted := *o
	if err := w.TransferOrder(o.ID, to.ID); err != nil {
		t.Fatal(err)
	}
	if from.Load() != 0 || len(from.Cargo) != 0 || to.Load() != 2 || len(to.Cargo) != 1 || to.Cargo[0] != o.ID {
		t.Fatalf("cargo after transfer: from=%v/%d to=%v/%d", from.Cargo, from.Load(), to.Cargo, to.Load())
	}
	quoted.AssignedCar = to.ID
	if *o != quoted {
		t.Fatalf("transfer changed order beyond assigned car: got %+v, want %+v", *o, quoted)
	}
	after := w.ExportState()
	if after.Tick != before.Tick || w.Paused != paused || w.Speed != speed ||
		from.Battery != before.Cars[0].Battery || to.Battery != before.Cars[1].Battery ||
		w.Ledger.Money != before.Ledger.Money || len(after.Events) != len(before.Events)+1 {
		t.Fatal("transfer advanced time, charged money, changed battery or emitted extra events")
	}
	event := w.Events[len(w.Events)-1]
	if event.Type != EventTransfer || event.CarID != to.ID || event.Pos != to.Pos || event.Tick != w.Tick {
		t.Fatalf("transfer event = %+v", event)
	}
	for _, id := range []string{o.ID, from.ID, to.ID, "d1"} {
		if !strings.Contains(event.Message, id) {
			t.Fatalf("event %q omits %q", event.Message, id)
		}
	}
	var saved SavedState
	if err := json.Unmarshal(transferJSON(t, w), &saved); err != nil {
		t.Fatal(err)
	}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(transferJSON(t, w), transferJSON(t, fresh)) {
		t.Fatal("transferred cargo or assignment did not round-trip")
	}
	restoredTo, _ := fresh.Car(to.ID)
	if restoredTo.Load() != 2 {
		t.Fatalf("restored destination load = %d", restoredTo.Load())
	}
	restoredTo.Pos = fresh.City.Customers[0].Pos
	fresh.resolveTileInteractions(restoredTo)
	restoredOrder, _ := fresh.Order(o.ID)
	if restoredOrder.State != OrderDone || restoredOrder.AssignedCar != to.ID || restoredTo.Load() != 0 {
		t.Fatal("receiving car could not finish the transferred order")
	}
}

func TestTransferOrderRejectsAtomically(t *testing.T) {
	for _, tc := range []struct {
		name           string
		change         func(*World, *Order, *Car, *Car)
		orderID, carID string
		want           error
	}{
		{name: "unknown order", orderID: "missing", want: ErrNoOrder},
		{name: "unknown destination", carID: "missing", want: ErrNoCar},
		{name: "not picked up", change: func(_ *World, o *Order, _, _ *Car) { o.State = OrderAssigned }},
		{name: "missing carrying car", change: func(_ *World, o *Order, _, _ *Car) { o.AssignedCar = "missing" }, want: ErrNoCar},
		{name: "same car", change: func(_ *World, _ *Order, from, to *Car) { to.ID = from.ID }},
		{name: "missing cargo", change: func(_ *World, o *Order, from, _ *Car) { from.removeCargo(o.ID, o.Boxes()) }},
		{name: "different positions", change: func(_ *World, _ *Order, _, to *Car) { to.Pos = Position{3, 1} }},
		{name: "same road", change: func(_ *World, _ *Order, from, to *Car) { from.Pos, to.Pos = Position{3, 1}, Position{3, 1} }},
		{name: "different depots", change: func(w *World, _ *Order, _ *Car, to *Car) {
			to.Pos = Position{3, 1}
			if err := w.City.SetTerrain(to.Pos, DepotTile); err != nil {
				t.Fatal(err)
			}
			w.City.Depots = append(w.City.Depots, Depot{ID: "satellite", Pos: to.Pos})
		}},
		{name: "full cargo", change: func(w *World, _ *Order, _, to *Car) {
			w.Orders = append(w.Orders, &Order{ID: "carried", State: OrderPickedUp, AssignedCar: to.ID, Quantity: 1})
			to.addCargo("carried", 1)
		}},
		{name: "reserved capacity", change: func(w *World, _ *Order, _, to *Car) {
			w.Orders = append(w.Orders, &Order{ID: "reserved", State: OrderAssigned, AssignedCar: to.ID, Quantity: 1})
		}},
		{name: "cold into loaded hold", change: func(w *World, o *Order, _, to *Car) {
			o.Kind, o.SpoilTick = KindCold, 30
			to.Class.Capacity = 4
			w.Orders = append(w.Orders, &Order{ID: "carried", State: OrderPickedUp, AssignedCar: to.ID, Quantity: 1})
			to.addCargo("carried", 1)
		}, want: errColdChain},
		{name: "standard into cold hold", change: func(w *World, _ *Order, _, to *Car) {
			to.Class.Capacity = 4
			w.Orders = append(w.Orders, &Order{ID: "cold", Kind: KindCold, State: OrderPickedUp, AssignedCar: to.ID, Quantity: 1})
			to.addCargo("cold", 1)
		}, want: errColdChain},
		{name: "spoiled cold", change: func(w *World, o *Order, _, _ *Car) { o.Kind, o.SpoilTick = KindCold, w.Tick-1 }},
		{name: "locked", change: func(w *World, _ *Order, _, _ *Car) { delete(w.unlocked, MechTransfer) }, want: ErrLocked},
		{name: "run over", change: func(w *World, _ *Order, _, _ *Car) { w.EndRun(EndRetired) }, want: ErrRunOver},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, o, from, to := transferWorld(t)
			if tc.change != nil {
				tc.change(w, o, from, to)
			}
			orderID, carID := o.ID, to.ID
			if tc.orderID != "" {
				orderID = tc.orderID
			}
			if tc.carID != "" {
				carID = tc.carID
			}
			before := transferJSON(t, w)
			err := w.TransferOrder(orderID, carID)
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("TransferOrder error = %v, want rejection matching %v", err, tc.want)
			}
			if !bytes.Equal(before, transferJSON(t, w)) {
				t.Fatal("rejected transfer changed state")
			}
		})
	}
}

func TestTransferColdKeepsOriginalClock(t *testing.T) {
	w, _, o, from, to := transferWorld(t)
	o.Kind, o.SpoilTick = KindCold, 30
	w.Tick = o.SpoilTick
	pickedUpTick := o.PickedUpTick
	if err := w.TransferOrder(o.ID, to.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.TransferOrder(o.ID, from.ID); err != nil {
		t.Fatal(err)
	}
	if o.PickedUpTick != pickedUpTick || o.SpoilTick != 30 || w.Tick != 30 {
		t.Fatal("handoff refreshed a cold-chain clock")
	}
	w.Tick++
	w.stepOrderKinds()
	if o.State != OrderSpoiled || from.Load() != 0 || to.Load() != 0 {
		t.Fatal("transferred cold cargo did not spoil on its original clock")
	}
}

func TestTransferRequiresExplicitTierUnlock(t *testing.T) {
	w, _, o, _, to := transferWorld(t)
	w.tiers = nil
	if w.Unlocked(MechTransfer) || !errors.Is(w.TransferOrder(o.ID, to.ID), ErrLocked) {
		t.Fatal("tierless city silently enabled transfer")
	}
	start := tierZero()
	next := TierConfig{ID: "transfer", Title: "Hub and spoke", Unlocks: []string{string(MechTransfer)}}
	w, _ = tierWorld(t, []TierConfig{start, next})
	if w.Unlocked(MechTransfer) {
		t.Fatal("future tier enabled transfer early")
	}
	if err := w.BuyTier(); err != nil {
		t.Fatal(err)
	}
	if !w.Unlocked(MechTransfer) {
		t.Fatal("applied tier did not unlock transfer")
	}
}
