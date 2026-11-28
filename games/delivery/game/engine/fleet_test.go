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
