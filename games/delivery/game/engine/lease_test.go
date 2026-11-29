package engine

import "testing"

// leaseWorld builds the fixture city with fleet financing unlocked and priced,
// so the tests state the rules without depending on the shipped numbers.
func leaseWorld(t *testing.T) *World {
	t.Helper()
	city, cfg := loadFixtureCity(t)
	w := newShippedWorld(t, city, cfg, 9)
	w.unlocked[MechFleetFinancing] = true
	w.leaseCfg = &LeaseConfig{DepositShare: 20, MonthlyShare: 30, TermMonths: 3, ExitFeeShare: 20}
	w.gigCfg = &GigConfig{PaySharePct: 10, NoShowChancePct: 0}
	return w
}

func depotID(w *World) string {
	if len(w.City.Depots) == 0 {
		return ""
	}
	return w.City.Depots[0].ID
}

func TestLeaseCarChargesDepositAndIsNotCapital(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	offer, err := w.leaseTerms("scooter")
	if err != nil {
		t.Fatal(err)
	}
	money := w.Ledger.Money
	car, err := w.LeaseCar("scooter", depotID(w))
	if err != nil {
		t.Fatalf("lease: %v", err)
	}
	if car.Lease == nil {
		t.Fatal("leased car has no lease terms")
	}
	if w.Ledger.Money != money-offer.Deposit {
		t.Errorf("money = %d, want %d", w.Ledger.Money, money-offer.Deposit)
	}
	// A lease is a rental: the car is not an asset, so it adds nothing to the
	// fleet's sale value or the score's cash term.
	if got := w.CarSaleValue(car); got != 0 {
		t.Errorf("leased car resale = %d, want 0", got)
	}
	before := w.FleetSaleValue()
	if _, _, err := w.SellCar(car.ID); err == nil {
		t.Fatal("selling a leased car was accepted")
	}
	if w.FleetSaleValue() != before {
		t.Errorf("fleet value moved with a leased car: %d -> %d", before, w.FleetSaleValue())
	}
}

func TestLeaseIsRefusedWithoutTheMechanic(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	w.unlocked[MechFleetFinancing] = false
	if _, err := w.LeaseCar("scooter", depotID(w)); err == nil {
		t.Fatal("leasing succeeded while locked")
	}
}

func TestLeaseMonthlyBillsAndEndsWithAnExitFee(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	car, err := w.LeaseCar("scooter", depotID(w))
	if err != nil {
		t.Fatal(err)
	}
	monthly := car.Lease.Monthly
	if monthly <= 0 {
		t.Fatalf("lease monthly = %d", monthly)
	}

	// Bill one accounting month: the payment is charged exactly once.
	before := w.Ledger.Money
	w.billLeases()
	if got := before - w.Ledger.Money; got != monthly {
		t.Errorf("monthly lease charged %d, want %d", got, monthly)
	}

	// Returning it before the term costs the exit fee and nothing more.
	money := w.Ledger.Money
	_, fee, err := w.EndLease(car.ID)
	if err != nil {
		t.Fatalf("end lease: %v", err)
	}
	if fee != car.Lease.ExitFee || fee <= 0 {
		t.Errorf("exit fee = %d, want %d", fee, car.Lease.ExitFee)
	}
	if w.Ledger.Money != money-fee {
		t.Errorf("money = %d, want %d", w.Ledger.Money, money-fee)
	}
	if _, ok := w.Car(car.ID); ok {
		t.Error("returned car is still in the fleet")
	}
}

func TestEndLeaseAfterTheTermIsFree(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	car, err := w.LeaseCar("scooter", depotID(w))
	if err != nil {
		t.Fatal(err)
	}
	w.Tick = car.Lease.EndTick
	money := w.Ledger.Money
	_, fee, err := w.EndLease(car.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fee != 0 || w.Ledger.Money != money {
		t.Errorf("late return charged fee %d, money %d -> %d", fee, money, w.Ledger.Money)
	}
}

func TestEndLeaseRefusals(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	// An owned car is sold, not returned.
	owned := w.Cars[0]
	if _, _, err := w.EndLease(owned.ID); err == nil {
		t.Error("ended the lease on an owned car")
	}
	car, err := w.LeaseCar("scooter", depotID(w))
	if err != nil {
		t.Fatal(err)
	}
	// A car holding work cannot be handed back.
	w.Orders = append(w.Orders, &Order{ID: "o1", State: OrderAssigned, AssignedCar: car.ID, Quantity: 1})
	if _, _, err := w.EndLease(car.ID); err == nil {
		t.Error("returned a leased car with an assigned order")
	}
}

func TestLeaseOffersArePricedForTheCurrentPressure(t *testing.T) {
	w := leaseWorld(t)
	offers := w.LeaseOffers()
	if len(offers) == 0 {
		t.Fatal("no lease offers")
	}
	for _, o := range offers {
		if o.Monthly <= 0 || o.TermMonths <= 0 {
			t.Errorf("%+v has no monthly payment or term", o)
		}
	}
	// Locked, the catalogue is empty rather than advertising prices no one can
	// accept.
	w.unlocked[MechFleetFinancing] = false
	if got := w.LeaseOffers(); len(got) != 0 {
		t.Fatalf("locked mechanic offered %d leases", len(got))
	}
}

func TestGigDriverRemovesTheWageAndTakesAShare(t *testing.T) {
	w := leaseWorld(t)
	if w.economyCfg == nil {
		w.economyCfg = &EconomyConfig{BillingDayTicks: 120, ParkedWageShare: 0.25, ResaleShare: 0.7, ResaleFloor: 0.2, ResaleLifeFactor: 4}
	}
	w.unlocked[MechEconomy] = true
	car := w.Cars[0]
	wageBefore, _ := w.carDailyCosts(car, true)
	if wageBefore == 0 {
		t.Fatalf("fixture class has no wage, so the gig test proves nothing")
	}
	if err := w.SetGigDriver(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if wageAfter, _ := w.carDailyCosts(car, true); wageAfter != 0 {
		t.Errorf("gig wage = %d, want 0", wageAfter)
	}
	// The share is charged as its own row when the delivery settles.
	if share := w.gigPayShare(car, 1000); share != 100 {
		t.Errorf("share of $1000 = %d, want 100 at 10%%", share)
	}
	if err := w.SetGigDriver(car.ID, false); err != nil {
		t.Fatal(err)
	}
	if wageBack, _ := w.carDailyCosts(car, true); wageBack != wageBefore {
		t.Errorf("wage after ending the gig = %d, want %d", wageBack, wageBefore)
	}
}

func TestGigNoShowIsDeterministicAndBlocksMovement(t *testing.T) {
	w := leaseWorld(t)
	w.gigCfg = &GigConfig{PaySharePct: 10, NoShowChancePct: 100}
	car := w.Cars[0]
	if err := w.SetGigDriver(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if !w.GigNoShow(car) {
		t.Fatal("a 100% no-show chance still reported the driver present")
	}
	// The car does not move, and the step is spent rather than replayed.
	dir := East
	car.clearMoves()
	for _, d := range []Direction{North, South, East, West} {
		if next, ok := car.Pos.Neighbour(d); ok && w.City.Walkable(next) {
			dir = d
			break
		}
	}
	car.QueuedMove = dir
	pos := car.Pos
	w.stepCar(car)
	if car.Pos != pos {
		t.Errorf("car moved with an absent driver: %s -> %s", pos, car.Pos)
	}
	if car.LastReject != RejectNoDriver {
		t.Errorf("lastReject = %q, want %q", car.LastReject, RejectNoDriver)
	}

	// The roll is a function of (seed, day, car), so a fresh world with the same
	// seed and clock agrees without anything being saved.
	city, cfg := loadFixtureCity(t)
	same, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	same.Tick = w.Tick
	same.gigCfg = w.gigCfg
	probe := *car
	probe.Gig = true
	if same.GigNoShow(&probe) != w.GigNoShow(car) {
		t.Error("no-show roll is not reproducible for the same seed and day")
	}
}

func TestGigAndLeaseSurviveSaveAndReload(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	car, err := w.LeaseCar("scooter", depotID(w))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SetGigDriver(car.ID, true); err != nil {
		t.Fatal(err)
	}
	city, cfg := loadFixtureCity(t)
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	restored.leaseCfg, restored.gigCfg = w.leaseCfg, w.gigCfg
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatalf("import: %v", err)
	}
	got, ok := restored.Car(car.ID)
	if !ok {
		t.Fatal("car missing after reload")
	}
	if got.Lease == nil || got.Lease.Monthly != car.Lease.Monthly || got.Lease.EndTick != car.Lease.EndTick {
		t.Errorf("lease after reload = %+v, want %+v", got.Lease, car.Lease)
	}
	if !got.Gig {
		t.Error("gig driver lost across reload")
	}
}

func TestLeaseMonthlyEntersTheForecast(t *testing.T) {
	w := leaseWorld(t)
	w.Ledger.Money = 10000
	before := w.LeaseMonthly()
	car, err := w.LeaseCar("scooter", depotID(w))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := w.LeaseMonthly(), before+car.Lease.Monthly; got != want {
		t.Errorf("lease monthly = %d, want %d", got, want)
	}
}

func TestFleetFinancingValidation(t *testing.T) {
	cases := []struct {
		name  string
		lease *LeaseConfig
		gig   *GigConfig
		ok    bool
	}{
		{"valid", &LeaseConfig{DepositShare: 20, MonthlyShare: 30, TermMonths: 3, ExitFeeShare: 20}, &GigConfig{PaySharePct: 10, NoShowChancePct: 10}, true},
		{"lease cheaper than buying", &LeaseConfig{DepositShare: 10, MonthlyShare: 10, TermMonths: 2}, nil, false},
		{"no term", &LeaseConfig{DepositShare: 20, MonthlyShare: 30}, nil, false},
		{"gig with no cost", nil, &GigConfig{}, false},
		{"gig on share only", nil, &GigConfig{PaySharePct: 10}, true},
		{"gig on no-show only", nil, &GigConfig{NoShowChancePct: 10}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			city, cfg := loadFixtureCity(t)
			_ = city
			cfg.SchemaVersion = CitySchemaVersion
			cfg.FleetFinancing = tc.lease
			cfg.GigDriver = tc.gig
			err := cfg.validate()
			if tc.ok && err != nil {
				t.Fatalf("valid config rejected: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}
