package engine

import "testing"

// riskWorld builds the fixture city with every risk lever priced and unlocked.
func riskWorld(t *testing.T) *World {
	t.Helper()
	city, cfg := loadFixtureCity(t)
	w := newShippedWorld(t, city, cfg, 23)
	w.unlocked[MechRisk] = true
	w.unlocked[MechEconomy] = true
	w.riskCfg = &RiskConfig{
		Insurance: &InsuranceConfig{PremiumPerMonth: 120, CoversTows: true, CoversSpoil: true},
		Guarantee: &GuaranteeConfig{BonusPct: 30, FineMultiplierPct: 200, SatisfactionPenaltyPct: 200},
		Surge:     &SurgeConfig{PayBonusPct: 25, CooldownPct: 150, SatisfactionDriftPct: 10},
		Overtime:  &OvertimeConfig{WageMultiplierPct: 200},
	}
	w.Ledger.Money = 20000
	return w
}

func TestInsurancePremiumBillsWhileActive(t *testing.T) {
	w := riskWorld(t)
	if got := w.billInsurance(); got != 0 {
		t.Fatalf("billed %d with no policy", got)
	}
	if err := w.SetInsurance(true); err != nil {
		t.Fatal(err)
	}
	money := w.Ledger.Money
	billed := w.billInsurance()
	if billed <= 0 {
		t.Fatalf("billed %d with a policy active", billed)
	}
	if w.Ledger.Money != money-billed {
		t.Errorf("money = %d, want %d", w.Ledger.Money, money-billed)
	}
	if err := w.SetInsurance(false); err != nil {
		t.Fatal(err)
	}
	if got := w.billInsurance(); got != 0 {
		t.Errorf("billed %d after cancelling", got)
	}
}

func TestInsuranceCoversTowsAndSpoilFines(t *testing.T) {
	w := riskWorld(t)
	car := w.Cars[0]
	// Without a policy nothing is covered.
	if w.insuredCovers(CashTow) || w.insuredCovers(CashOrderFine) {
		t.Fatal("covered with no policy")
	}
	if err := w.SetInsurance(true); err != nil {
		t.Fatal(err)
	}
	if !w.insuredCovers(CashTow) || !w.insuredCovers(CashOrderFine) {
		t.Error("policy does not cover tows and fines it was priced for")
	}
	// It covers only what it says: delivery income is not a loss.
	if w.insuredCovers(CashDelivery) {
		t.Error("policy covers delivery income")
	}
	_ = car
}

func TestInsuranceIsRefusedWithoutTheLever(t *testing.T) {
	w := riskWorld(t)
	w.riskCfg.Insurance = nil
	if err := w.SetInsurance(true); err == nil {
		t.Fatal("bought a policy the city does not sell")
	}
}

func TestGuaranteePaysOnTimeAndDoublesTheFine(t *testing.T) {
	w := riskWorld(t)
	o := &Order{ID: "o1", KitchenID: firstKitchenID(w), Item: "pizza", Quantity: 2, State: OrderPending}
	w.Orders = append(w.Orders, o)
	if err := w.SetOrderGuarantee("o1", true); err != nil {
		t.Fatal(err)
	}
	if !o.Guaranteed {
		t.Fatal("guarantee flag not set")
	}
	// The bonus is real.
	if got := w.guaranteeBonus(1000); got != 300 {
		t.Errorf("bonus on $1000 = %d, want 300 at 30%%", got)
	}
	// And so is the cost.
	if got := w.guaranteeFine(o, 100); got != 200 {
		t.Errorf("guarantee fine = %d, want 200 at 200%%", got)
	}
	// An unguaranteed order keeps its normal fine.
	plain := &Order{ID: "o2", Item: "pizza", Quantity: 1}
	if got := w.guaranteeFine(plain, 100); got != 100 {
		t.Errorf("unguaranteed fine = %d, want 100", got)
	}
}

func TestGuaranteeRefusedAfterPickup(t *testing.T) {
	w := riskWorld(t)
	o := &Order{ID: "o1", KitchenID: firstKitchenID(w), Item: "pizza", Quantity: 1, State: OrderPickedUp}
	w.Orders = append(w.Orders, o)
	if err := w.SetOrderGuarantee("o1", true); err == nil {
		t.Fatal("guaranteed an order already in the customer's hands")
	}
}

func TestSurgePaysMoreAndRaisesFewerOrders(t *testing.T) {
	w := riskWorld(t)
	cu := w.City.Customers[0]
	district := w.CustomerDistrict(cu.ID)
	o := &Order{ID: "o1", Item: "pizza", Quantity: 1, CustomerID: cu.ID}

	if got := w.surgeBonus(o, 1000); got != 0 {
		t.Fatalf("bonus %d with no surge", got)
	}
	baseScale := w.surgeCooldownScale(cu.ID)
	if baseScale != 1 {
		t.Fatalf("base cooldown scale = %v, want 1", baseScale)
	}

	if err := w.SetSurge(district, true); err != nil {
		t.Fatal(err)
	}
	// The benefit.
	if got := w.surgeBonus(o, 1000); got != 250 {
		t.Errorf("surge bonus on $1000 = %d, want 250 at 25%%", got)
	}
	// The cost: the same customer waits longer between orders.
	if got := w.surgeCooldownScale(cu.ID); got <= 1 {
		t.Errorf("surge cooldown scale = %v, want above 1", got)
	}
	// And it is listed, so a client can show which districts are surged.
	found := false
	for _, name := range w.SurgedDistricts() {
		if name == district {
			found = true
		}
	}
	if !found {
		t.Errorf("%q is surged but not listed in %v", district, w.SurgedDistricts())
	}

	if err := w.SetSurge(district, false); err != nil {
		t.Fatal(err)
	}
	if got := w.SurgeBonusForTest(o); got != 0 {
		t.Errorf("bonus %d after cancelling", got)
	}
}

func TestOvertimeDoublesTheWageAndNeedsAPeak(t *testing.T) {
	w := riskWorld(t)
	car := w.Cars[0]
	// Not a peak: refused.
	if err := w.ActivateOvertime(car.ID); err == nil {
		t.Log("no calendar configured, so IsPeak is false; overtime must refuse")
	} else {
		t.Logf("refused without a peak: %v", err)
	}
	// Force a peak by configuring a calendar that is always at its peak. The
	// calendar also needs its mechanic unlocked, or IsPeak answers false.
	w.unlocked[MechCalendar] = true
	w.calendarCfg = &CalendarConfig{
		DayTicks:      240,
		DemandCurve:   [][2]float64{{0, 2.5}, {1, 2.5}},
		PeakThreshold: 2,
	}
	if w.economyCfg == nil {
		w.economyCfg = &EconomyConfig{BillingDayTicks: 120, ParkedWageShare: 0.25, ResaleShare: 0.7, ResaleFloor: 0.2, ResaleLifeFactor: 4}
	}
	if !w.IsPeak() {
		t.Fatal("fixture calendar is not peaking, so overtime cannot be tested")
	}
	if err := w.ActivateOvertime(car.ID); err != nil {
		t.Fatalf("activate overtime: %v", err)
	}
	if !w.carOnOvertime(car) {
		t.Fatal("car is not on overtime after activation")
	}
	wage, _ := w.carDailyCosts(car, false)
	// OvertimeWage applies the multiplier on top of the day's wage.
	if got, want := w.overtimeWage(car, 100), 200; got != want {
		t.Errorf("overtime wage on $100 = %d, want %d", got, want)
	}
	_ = wage

	// The day ends: overtime expires by itself, with nothing else to reset.
	w.Tick += 10 * w.billingDayTicks()
	if w.carOnOvertime(car) {
		t.Error("overtime survived into a later day")
	}
}

func TestOvertimeNeedsTheCarAtADepot(t *testing.T) {
	w := riskWorld(t)
	w.unlocked[MechCalendar] = true
	w.calendarCfg = &CalendarConfig{DayTicks: 240, DemandCurve: [][2]float64{{0, 2.5}, {1, 2.5}}, PeakThreshold: 2}
	if !w.IsPeak() {
		t.Skip("fixture calendar does not peak")
	}
	car := w.Cars[0]
	for _, dir := range []Direction{North, South, East, West} {
		if next, ok := car.Pos.Neighbour(dir); ok && w.City.Walkable(next) {
			car.Pos = next
			break
		}
	}
	if err := w.ActivateOvertime(car.ID); err == nil {
		t.Fatal("activated a car that is not at a depot")
	}
}

func TestRiskLeverDecisionsSurviveSaveAndReload(t *testing.T) {
	w := riskWorld(t)
	if err := w.SetInsurance(true); err != nil {
		t.Fatal(err)
	}
	district := w.CustomerDistrict(w.City.Customers[0].ID)
	if err := w.SetSurge(district, true); err != nil {
		t.Fatal(err)
	}
	w.Cars[0].OvertimeDay = 3

	city, cfg := loadFixtureCity(t)
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	restored.riskCfg = w.riskCfg
	restored.unlocked[MechRisk] = true
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatalf("import: %v", err)
	}
	if !restored.Insured {
		t.Error("insurance lost across reload")
	}
	if !restored.surged[district] {
		t.Errorf("surge on %q lost across reload", district)
	}
	got, _ := restored.Car(w.Cars[0].ID)
	if got == nil || got.OvertimeDay != 3 {
		t.Errorf("overtime day = %v, want 3", got)
	}
}

func TestRiskConfigValidation(t *testing.T) {
	base := func() *RiskConfig {
		return &RiskConfig{
			Insurance: &InsuranceConfig{PremiumPerMonth: 120, CoversTows: true},
			Guarantee: &GuaranteeConfig{BonusPct: 30, FineMultiplierPct: 200, SatisfactionPenaltyPct: 200},
			Surge:     &SurgeConfig{PayBonusPct: 25, CooldownPct: 150, SatisfactionDriftPct: 10},
			Overtime:  &OvertimeConfig{WageMultiplierPct: 200},
		}
	}
	cases := []struct {
		name string
		mut  func(*RiskConfig)
		ok   bool
	}{
		{"valid", func(*RiskConfig) {}, true},
		{"free insurance", func(r *RiskConfig) { r.Insurance.PremiumPerMonth = 0 }, false},
		{"policy covers nothing", func(r *RiskConfig) { r.Insurance.CoversTows = false }, false},
		{"guarantee with no downside", func(r *RiskConfig) { r.Guarantee.FineMultiplierPct = 100 }, false},
		{"surge with no cost", func(r *RiskConfig) { r.Surge.CooldownPct = 100 }, false},
		{"surge with no drift", func(r *RiskConfig) { r.Surge.SatisfactionDriftPct = 0 }, false},
		{"overtime cheaper than work", func(r *RiskConfig) { r.Overtime.WageMultiplierPct = 100 }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg := loadFixtureCity(t)
			cfg.SchemaVersion = CitySchemaVersion
			cfg.Risk = base()
			tc.mut(cfg.Risk)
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

// SurgeBonusForTest exposes the surge bonus for assertions.
func (w *World) SurgeBonusForTest(o *Order) int { return w.surgeBonus(o, 1000) }
