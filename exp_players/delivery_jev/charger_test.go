package main

import (
	"fmt"
	"strings"
	"testing"
)

// map1 is a one-row street of the given length: ground for the whole width.
func map1(width int) string {
	return strings.Repeat(".", width)
}

// chargerFixture puts a kitchen, a customer and one existing charger on a
// one-row map, with cash and the shipped charging numbers in place.
func chargerFixture(kitchenX, customerX, chargerX int) *Snapshot {
	return &Snapshot{
		Tick:           100,
		Ledger:         Ledger{Money: 10000},
		Infrastructure: &Infrastructure{AllowedKinds: []string{"CHARGER"}},
		City: City{
			ID: "c", Width: 20, Height: 1,
			Rows:      []string{map1(20)},
			Kitchens:  []Point{{ID: "k1", Name: "K", X: kitchenX}},
			Customers: []Point{{ID: "c1", Name: "C", X: customerX}},
			Chargers:  []Point{{ID: "ch_authored", X: chargerX}},
		},
	}
}

func withRates(t *testing.T, r chargeRates) {
	t.Helper()
	old := rates
	t.Cleanup(func() { rates = old })
	rates = r
}

func shippedRates() chargeRates {
	return chargeRates{Depot: 12, Charger: 4, Price: 1}
}

// TestChargerOfferedOnlyWhenItSavesRealDriving pins the offer bar in the unit a
// tour is planned in. Before this, the value was a sum of squared distances,
// which no reader (Jev included) could price, and the question was offered every
// cycle with "makes 0 orders reachable" and still no answer.
func TestChargerOfferedOnlyWhenItSavesRealDriving(t *testing.T) {
	withRates(t, shippedRates())

	// Stops 10 and 12 steps from the only charger: a spot beside them saves 20
	// steps of detour, well past the bar.
	far := analyze(chargerFixture(10, 12, 0)).Spots
	if len(far) == 0 {
		t.Fatal("no charger offered although a spot beside the stops saves 20 steps")
	}
	if far[0].Steps < chargerMinSteps {
		t.Fatalf("offered spot saves only %d steps, bar is %d", far[0].Steps, chargerMinSteps)
	}
	if far[0].Unlocks != 0 {
		t.Fatalf("no pending order should be unlocked here, got %d", far[0].Unlocks)
	}

	// Stops 1 and 3 steps from the charger: every candidate saves a step or two,
	// which is noise next to a delivery, so nothing is offered.
	near := analyze(chargerFixture(1, 3, 0)).Spots
	if len(near) != 0 {
		t.Fatalf("offered a charger worth %d steps, bar is %d", near[0].Steps, chargerMinSteps)
	}
}

// TestDepotBaysCutTheChargeRate pins the bay model: the engine charges at most
// ChargeSlots cars per depot tick, so a fleet larger than the bays fills in
// turns rather than all at once.
func TestDepotBaysCutTheChargeRate(t *testing.T) {
	withRates(t, shippedRates())
	depot := Point{ID: "d_main", X: 2, Y: 0, ChargeSlots: 4}
	s := &Snapshot{
		City: City{ID: "c", Width: 8, Height: 1, Rows: []string{map1(8)}, Depots: []Point{depot}},
	}
	for i := range 9 {
		s.Cars = append(s.Cars, Car{ID: fmt.Sprintf("car_%d", i), X: 2, Y: 0})
	}
	g := newGrid(s)
	// 9 cars sharing 4 bays at 12/tick: each car gains 12*4/9 = 5 per tick.
	if got := g.rateAt(depot); got != 5 {
		t.Fatalf("depot rate with 9 cars and 4 bays = %d, want 5", got)
	}
	// A car on its own gets the full rate.
	s.Cars = s.Cars[:1]
	if got := newGrid(s).rateAt(depot); got != rates.Depot {
		t.Fatalf("depot rate with one car = %d, want %d", got, rates.Depot)
	}
	// A standalone charger has no slot limit: crowding does not scale it.
	charger := Point{ID: "ch1", X: 5, Y: 0}
	s.City.Chargers = []Point{charger}
	s.Cars = []Car{{ID: "a", X: 5, Y: 0}, {ID: "b", X: 5, Y: 0}}
	if got := newGrid(s).rateAt(charger); got != rates.Charger {
		t.Fatalf("charger rate = %d, want %d", got, rates.Charger)
	}
}

// TestChargerOfferedWhenItUnlocksAnOrder pins the other half of the bar: a
// charger that makes a blocked order deliverable is worth buying even when the
// map-wide detour saving is small.
func TestChargerOfferedWhenItUnlocksAnOrder(t *testing.T) {
	withRates(t, shippedRates())
	s := chargerFixture(8, 10, 0)
	s.City.Chargers = nil // no charge tile anywhere: the order is out of range
	s.Cars = []Car{{
		ID: "car_1", ClassName: "scooter", X: 5, Y: 0,
		Battery: 3, MaxBattery: 24, Capacity: 4, FreeBoxes: 4,
	}}
	s.OpenOrders = []Order{{
		ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"},
		State: "PENDING", TicksLeft: 100, Reward: 100, PayMultiplier: 1,
	}}
	an := analyze(s)
	if f := an.Fact("ord_1"); f == nil || f.A.OK {
		t.Fatalf("fixture must leave the order unservable: %+v", f)
	}
	if len(an.Spots) == 0 {
		t.Fatal("no charger offered although one beside the kitchen unlocks the order")
	}
	if an.Spots[0].Unlocks == 0 {
		t.Fatalf("offered %d spots but none unlocks the order", len(an.Spots))
	}
}

// The quote uses each order's district pay, not aggregate reputation.
func TestRewardIsQuotedAtWhatItPays(t *testing.T) {
	for _, tt := range []struct {
		multiplier float64
		want       string
	}{
		{1, "reward $500"},
		{0.85, "reward $500, pays $425 at district pay x0.85"},
		{0, "reward $500, pays $0 at district pay x0.00"},
	} {
		o := Order{ID: "ord_1", District: "north", Reward: 500, PayMultiplier: tt.multiplier}
		if got := rewardLine(o); got != tt.want {
			t.Errorf("district multiplier %g: got %q, want %q", tt.multiplier, got, tt.want)
		}
	}
}
