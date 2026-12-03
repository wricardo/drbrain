package engine

import "testing"

func economyWorld(t *testing.T, day int) *World {
	t.Helper()
	w := tinyWorld(t)
	w.fleet = FleetConfig{TowFeePerTile: 2, TowFeeMin: 25}
	w.economyCfg = &EconomyConfig{
		ParkedWageShare: .25, BillingDayTicks: int64(day),
		DepotRentPerMonth: 10, ChargerRentPerMonth: 5,
		ResaleShare: .7, ResaleFloor: .2, ResaleLifeFactor: 4,
	}
	grant(w, MechEconomy)
	w.ticksPerMonth = 60
	w.pressureCfg.Curves.CostMultiplier = Curve{Base: 1, Min: 1, Max: 1}
	for _, car := range w.Cars {
		car.Class.WagePerDay = 4
		car.Class.MaintenancePerDay = 2
		car.Class.AgingSteps = 100
	}
	return w
}

// TestTowChargesByDistance is the fee that stops Tow being a free teleport,
// which is what would otherwise make every upkeep rule optional.
func TestTowChargesByDistance(t *testing.T) {
	w := economyWorld(t, 10)
	car := w.Cars[0]
	car.Pos = Position{5, 5}
	w.Ledger.Money = 1000

	fee := w.TowFee(car, Position{1, 1})
	if fee < 25 {
		t.Fatalf("tow fee = %d, want at least the 25 floor", fee)
	}
	if err := w.Tow(car.ID); err != nil {
		t.Fatalf("tow: %v", err)
	}
	if w.Ledger.Money != 1000-fee {
		t.Fatalf("money = %d, want %d", w.Ledger.Money, 1000-fee)
	}
	if w.Ledger.TowFees != fee {
		t.Fatalf("towFees = %d, want %d", w.Ledger.TowFees, fee)
	}
}

// TestTowWhenBrokeStillWorksClamped is the anti-deadlock rule. A player with a
// stranded car and no money must still be able to recover it: refusing the tow
// would leave abandoning the save as the only exit.
func TestTowWhenBrokeStillWorksClamped(t *testing.T) {
	w := economyWorld(t, 10)
	car := w.Cars[0]
	car.Pos = Position{5, 5}
	car.Battery = 0
	w.Ledger.Money = 0

	if err := w.Tow(car.ID); err != nil {
		t.Fatalf("broke tow must still succeed, got %v", err)
	}
	if car.Pos != (Position{1, 1}) {
		t.Fatalf("car at %s, want depot", car.Pos)
	}
	if w.Ledger.Money != 0 {
		t.Fatalf("money = %d, want 0 (clamped, never negative)", w.Ledger.Money)
	}
}

// TestTowCooldownBlocksMovesAndGrowsWithHistory is the anti-shortcut rule: a
// tow parks the car for a rest it cannot buy its way out of, and the rest grows
// with the car's own recall history. The queue is kept, not spent, because the
// rest is not the player's route failing.
func TestTowCooldownBlocksMovesAndGrowsWithHistory(t *testing.T) {
	w := towTestWorld(t)
	w.fleet.TowCooldownTicks = 20
	w.fleet.TowCooldownGrowth = 10
	car := w.Cars[0]
	car.Pos = Position{1, 5}
	car.Battery = 10
	w.Ledger.Money = 1000

	if err := w.Tow(car.ID); err != nil {
		t.Fatalf("first tow: %v", err)
	}
	if car.Tows != 1 || w.Ledger.Tows != 1 {
		t.Fatalf("tow counts = car %d/ledger %d, want 1/1", car.Tows, w.Ledger.Tows)
	}
	if got := w.TowCooldownRemaining(car); got != 20 {
		t.Fatalf("first cooldown = %d, want 20", got)
	}

	resting := car.Pos
	if err := w.QueueMove(car.ID, East); err != nil {
		t.Fatalf("queue while resting: %v", err)
	}
	for i := 0; i < 20; i++ {
		w.AdvanceNoPause()
	}
	if car.Pos != resting {
		t.Fatalf("car moved to %s during the rest at %s", car.Pos, resting)
	}
	if got := car.PendingMoves(); len(got) != 1 {
		t.Fatalf("queued moves after the rest = %v, want the step kept", got)
	}
	if car.LastReject != RejectTowed {
		t.Fatalf("last reject = %q, want %q", car.LastReject, RejectTowed)
	}

	w.AdvanceNoPause()
	if car.Pos == resting {
		t.Fatalf("car stayed at %s after the cooldown ended", resting)
	}

	// A second recall costs a longer rest: 20 + one prior tow * 10.
	if err := w.Tow(car.ID); err != nil {
		t.Fatalf("second tow: %v", err)
	}
	if got := w.TowCooldownRemaining(car); got != 30 {
		t.Fatalf("second cooldown = %d, want 30", got)
	}
}

// TestTowReleasesAssignedOrdersButKeepsCargo pins what a recall does to the
// work: claims that had not been picked up go back to the pool so the rest of
// the fleet can take them, while boxes already in the hold stay with the car.
// A tow moves the vehicle, not its contents, so there is no second kitchen
// pickup for carried orders.
func TestTowReleasesAssignedOrdersButKeepsCargo(t *testing.T) {
	w := towTestWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 5}
	car.Battery = 0
	w.Ledger.Money = 1000

	assigned := &Order{ID: "o-assigned", State: OrderAssigned, AssignedCar: car.ID, Quantity: 1}
	carried := &Order{ID: "o-carried", State: OrderPickedUp, AssignedCar: car.ID, Quantity: 1}
	batch := &Order{ID: "o-batch", BatchID: "b1", State: OrderAssigned, AssignedCar: car.ID, Quantity: 1}
	other := &Order{ID: "o-other", State: OrderAssigned, AssignedCar: "car_2", Quantity: 1}
	w.Orders = []*Order{assigned, carried, batch, other}
	car.Cargo = []string{carried.ID}
	car.cargoBoxes = 1
	car.WaitingAt = &Position{1, 1}
	car.WaitingOrders = []string{assigned.ID}

	if err := w.Tow(car.ID); err != nil {
		t.Fatalf("tow: %v", err)
	}

	if assigned.State != OrderPending || assigned.AssignedCar != "" {
		t.Fatalf("assigned order = %s/%q, want pending and unassigned", assigned.State, assigned.AssignedCar)
	}
	if carried.State != OrderPickedUp || carried.AssignedCar != car.ID {
		t.Fatalf("carried order = %s/%q, want picked_up on the same car", carried.State, carried.AssignedCar)
	}
	if batch.State != OrderPending || batch.AssignedCar != "" {
		t.Fatalf("batch order = %s/%q, want pending and unassigned", batch.State, batch.AssignedCar)
	}
	if other.State != OrderAssigned || other.AssignedCar != "car_2" {
		t.Fatalf("other car's order = %s/%q, want untouched", other.State, other.AssignedCar)
	}
	if len(car.Cargo) != 1 || car.Cargo[0] != carried.ID || car.Load() != 1 {
		t.Fatalf("cargo after tow = %v (%d boxes), want the carried order kept", car.Cargo, car.Load())
	}
	if car.WaitingAt != nil || len(car.WaitingOrders) != 0 {
		t.Fatalf("wait permission after tow = %v/%v, want cleared", car.WaitingAt, car.WaitingOrders)
	}
}
