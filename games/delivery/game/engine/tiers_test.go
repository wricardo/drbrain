package engine

import (
	"strings"
	"testing"
)

// tierCity is the tiny 7x7 city with a depot, a customer and a kitchen, used
// by the tier tests. (0,0) is water, so paving it is a visible effect.
func tierCityConfig(tiers []TierConfig) *CityConfig {
	cfg := completeConfig(&CityConfig{
		Name:  "tiers",
		Width: 7, Height: 7,
		TickMS: 100,
		Layout: []string{
			"WWWWWWW",
			"WDKRRRW",
			"WRRRRRW",
			"WRHRRRW",
			"WRRRRRW",
			"WRRRRRW",
			"WWWWWWW",
		},
		Legend: map[string]string{
			"W": "water", "R": "road", "D": "depot", "K": "kitchen", "H": "house",
		},
		Items:  map[string]string{"pizza": "Pizza"},
		Depots: []DepotConfig{{ID: "d1", Pos: Position{1, 1}, ChargeSlots: 2}},
		Kitchens: []KitchenConfig{
			{ID: "k1", Name: "Kitchen", Pos: Position{2, 1}, Menu: []string{"pizza"}},
		},
		Customers: []CustomerConfig{
			{ID: "c1", Name: "Cust", Pos: Position{2, 3}, Demands: []string{"pizza"},
				OrderIntervalTicks: 20, JitterTicks: 0},
		},
		CarClasses: map[string]CarClassConfig{
			"scooter": {Capacity: 2, MaxBattery: 20, StepCost: 1},
			"van":     {Capacity: 3, MaxBattery: 30, StepCost: 1, Price: 100, RequiresGrant: true},
		},
		InitialCars: []InitialCarConfig{{Class: "scooter", Name: "S1", Pos: Position{1, 1}}},
		Orders: OrdersConfig{
			MinSpawnGapTicks:  1,
			RewardBase:        map[string]int{"pizza": 50},
			LatePayMultiplier: 0.5,
		},
		Charging:       ChargingConfig{DepotRate: 5, ChargerRate: 2},
		Infrastructure: &InfrastructureConfig{Prices: InfrastructurePrices{Charger: 10}, Limits: InfrastructureLimits{Chargers: 2}},
		Tiers:          tiers,
	})
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 1, Min: 1, Max: 1}
	cfg.Pressure.Curves.DeadlineSlack = Curve{Base: 3, Min: 3, Max: 3}
	return cfg
}

func tierWorld(t *testing.T, tiers []TierConfig) (*World, *CityConfig) {
	t.Helper()
	cfg := tierCityConfig(tiers)
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatalf("city: %v", err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatalf("world: %v", err)
	}
	return w, cfg
}

func tierZero() TierConfig {
	return TierConfig{ID: "t0", Title: "Start", Unlocks: []string{string(MechChargingPurchase)}}
}

// paveTier is a priced tier whose effect is visible: it paves the water tile
// at (0,0) and licenses the van.
func paveTier(price int, req TierRequires, grace int64, share float64) TierConfig {
	return TierConfig{
		ID: "t1", Title: "Corner", Description: "pave the corner",
		LicensePrice: price, Requires: req, CouncilGraceTicks: grace, ForcedFeeShare: share,
		Effects: []TierEffect{
			{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 0, Y: 0, Terrain: "road"}}},
			{Type: EffectGrantCarClass, Class: "van"},
		},
	}
}

func TestTierZeroAppliesAtConstruction(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{}, 0, 0)})
	if len(w.TierLog) != 1 || w.TierLog[0].Index != 0 || w.TierLog[0].Tick != 0 {
		t.Fatalf("tier log = %+v, want only tier 0 at tick 0", w.TierLog)
	}
	if w.Tier() != 0 {
		t.Fatalf("Tier() = %d, want 0", w.Tier())
	}
	if len(w.Events) != 0 {
		t.Fatalf("construction emitted events: %+v", w.Events)
	}
}

func TestTiersReportsStatus(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{MinTick: 50}, 0, 0)})
	got := w.Tiers()
	if len(got) != 2 {
		t.Fatalf("tiers = %d, want 2", len(got))
	}
	if !got[0].Applied || got[0].Eligible {
		t.Errorf("tier 0 = %+v, want applied and not eligible", got[0])
	}
	if got[1].Applied || got[1].Eligible || got[1].LicensePrice != 100 || got[1].CouncilDueTick != -1 {
		t.Errorf("tier 1 = %+v, want pending, not eligible, $100, no council clock", got[1])
	}
	if len(got[1].Unmet) != 1 || !strings.Contains(got[1].Unmet[0], "tick 50") {
		t.Errorf("unmet = %v, want the tick requirement", got[1].Unmet)
	}
}

func TestBuyTierRejectsIneligibleNamingUnmet(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(),
		paveTier(100, TierRequires{MinTick: 50, MinDeliveries: 3, MinReputation: 6}, 0, 0)})
	w.Ledger.Money = 1000
	err := w.BuyTier()
	if err == nil {
		t.Fatal("ineligible tier was bought")
	}
	for _, want := range []string{"tick 50", "3 on-time deliveries", "reputation 6.0"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	if w.Ledger.Money != 1000 || len(w.TierLog) != 1 {
		t.Errorf("a refused purchase changed the world: money %d, log %+v", w.Ledger.Money, w.TierLog)
	}
}

func TestBuyTierChargesLicenceAndAppliesEffects(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{}, 0, 0)})
	if err := w.BuyCarClass("van"); err == nil {
		t.Fatal("van buyable before its tier")
	}
	w.Ledger.Money = 99
	if err := w.BuyTier(); err == nil || !strings.Contains(err.Error(), "costs $100") {
		t.Fatalf("unaffordable BuyTier error = %v, want the price", err)
	}
	w.Ledger.Money = 250
	if err := w.BuyTier(); err != nil {
		t.Fatalf("BuyTier: %v", err)
	}
	if w.Ledger.Money != 150 {
		t.Errorf("money = %d, want 150", w.Ledger.Money)
	}
	last := w.Ledger.Cash[len(w.Ledger.Cash)-1]
	if last.Kind != CashLicense || last.Amount != -100 {
		t.Errorf("cash entry = %+v, want a -100 licence", last)
	}
	if got, _ := w.City.At(Position{0, 0}); got != RoadTile {
		t.Errorf("(0,0) = %q, want the paved road", got)
	}
	if err := w.BuyCarClass("van"); err != nil {
		t.Errorf("van still locked after its tier: %v", err)
	}
	if w.Tier() != 1 || w.TierLog[1].Forced || w.TierLog[1].Fee != 100 {
		t.Errorf("tier log = %+v, want a bought tier 1 with fee 100", w.TierLog)
	}
	if err := w.BuyTier(); err == nil {
		t.Error("bought a tier past the end of the ladder")
	}
	checkCashChain(t, w)
}

func TestBuyTierRefusedOnceRunIsOver(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(0, TierRequires{}, 0, 0)})
	w.RunOver = true
	if err := w.BuyTier(); err == nil {
		t.Fatal("BuyTier worked on a finished run")
	}
}

func TestCouncilForcesTierAfterGraceWithFee(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{MinTick: 5}, 10, 0.5)})
	w.Ledger.Money = 200
	for w.Tick < 15 {
		w.AdvanceNoPause()
		if len(w.TierLog) > 1 {
			t.Fatalf("council forced the tier at tick %d, before eligible-since 5 + grace 10", w.Tick)
		}
	}
	w.AdvanceNoPause() // tick 15
	if len(w.TierLog) != 2 {
		t.Fatalf("tier log = %+v, want the council to have forced tier 1 at tick 15", w.TierLog)
	}
	got := w.TierLog[1]
	if !got.Forced || got.Fee != 50 || got.Tick != 15 {
		t.Errorf("entry = %+v, want forced, fee 50, tick 15", got)
	}
	if w.Ledger.Money != 150 {
		t.Errorf("money = %d, want 150 after the $50 fee", w.Ledger.Money)
	}
	var forced bool
	for _, e := range w.Events {
		forced = forced || e.Type == EventTierForced
	}
	if !forced {
		t.Error("no tier_forced event")
	}
}

// The ledger clamps spends at the balance until the bankruptcy ticket widens
// it, so a council fee that exceeds the balance takes what is there. The tier
// still applies and the log keeps the nominal fee.
func TestCouncilForcesTierEvenWhenBroke(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(1000, TierRequires{}, 3, 1)})
	w.Ledger.Money = 40
	for range 6 {
		w.AdvanceNoPause()
	}
	if len(w.TierLog) != 2 || w.TierLog[1].Fee != 1000 {
		t.Fatalf("tier log = %+v, want a forced tier with nominal fee 1000", w.TierLog)
	}
	if w.Ledger.Money != 0 {
		t.Errorf("money = %d, want the whole $40 taken", w.Ledger.Money)
	}
}

func TestCouncilNeverForcesWithoutGrace(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{}, 0, 0.5)})
	for range 200 {
		w.AdvanceNoPause()
	}
	if len(w.TierLog) != 1 {
		t.Fatalf("council forced a tier with grace 0: %+v", w.TierLog)
	}
	st := w.Tiers()[1]
	if !st.Eligible || st.CouncilDueTick != -1 {
		t.Errorf("tier 1 = %+v, want eligible with no council clock", st)
	}
}

func TestCouncilWarnsOnceWhenAQuarterOfGraceRemains(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{}, 40, 0.5)})
	for range 45 {
		w.AdvanceNoPause()
	}
	warnings := 0
	for _, e := range w.Events {
		if e.Type == EventTierWarning {
			warnings++
			if e.Tick != 30 {
				t.Errorf("warning at tick %d, want 30 (10 ticks before the due tick 40)", e.Tick)
			}
		}
	}
	if warnings != 1 {
		t.Fatalf("warnings = %d, want exactly 1", warnings)
	}
	st := w.Tiers()
	if !st[1].Applied || !st[1].Forced {
		t.Errorf("tier 1 = %+v, want forced by tick 40", st[1])
	}
}

func TestCouncilDueTickIsReportedWhileClockRuns(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(100, TierRequires{MinTick: 3}, 20, 0.5)})
	for range 5 {
		w.AdvanceNoPause()
	}
	if got := w.Tiers()[1].CouncilDueTick; got != 23 {
		t.Fatalf("council due tick = %d, want 3 + 20", got)
	}
}

func TestFailedTierIsSkippedAtomicallyAndLadderMovesOn(t *testing.T) {
	bad := TierConfig{
		ID: "bad", Title: "Bad", CouncilGraceTicks: 1,
		Effects: []TierEffect{
			{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 0, Y: 0, Terrain: "road"}}},
			{Type: "mystery"},
		},
	}
	grant := TierConfig{ID: "grant", Title: "Grant", CouncilGraceTicks: 1,
		Effects: []TierEffect{{Type: EffectGrantCarClass, Class: "van"}}}
	w, _ := tierWorld(t, []TierConfig{tierZero(), grant})
	// The authoring validator would reject "bad", so splice it in afterwards to
	// reach the runtime guard.
	w.tiers = []TierConfig{tierZero(), bad, grant}
	for range 5 {
		w.AdvanceNoPause()
	}
	if got, _ := w.City.At(Position{0, 0}); got != WaterTile {
		t.Errorf("the failed tier half-applied: (0,0) = %q", got)
	}
	if len(w.TierLog) != 3 || !w.TierLog[1].Skipped {
		t.Fatalf("tier log = %+v, want a skipped tier 1 and an applied tier 2", w.TierLog)
	}
	if err := w.BuyCarClass("van"); err != nil {
		t.Errorf("the tier after the failure did not apply: %v", err)
	}
}

func TestTierThatWouldStrandIsRejectedWithoutTouchingTheCity(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero()})
	var walls []TileWrite
	for _, d := range AllDirections {
		if n, ok := (Position{2, 1}).Neighbour(d); ok {
			walls = append(walls, TileWrite{X: n.X, Y: n.Y, Terrain: "water"})
		}
	}
	w.tiers = append(w.tiers, TierConfig{ID: "wall", Title: "Wall",
		Effects: []TierEffect{{Type: EffectBuildBridge, Tiles: walls}}})
	before, _ := w.City.At(Position{walls[0].X, walls[0].Y})
	w.Ledger.Money = 100
	err := w.BuyTier()
	if err == nil || !strings.Contains(err.Error(), "would strand") {
		t.Fatalf("BuyTier error = %v, want a would-strand refusal", err)
	}
	if after, _ := w.City.At(Position{walls[0].X, walls[0].Y}); after != before {
		t.Errorf("a stranding tier changed the city: %q -> %q", before, after)
	}
	if w.Ledger.Money != 100 || len(w.TierLog) != 1 {
		t.Errorf("a refused tier charged or applied: money %d log %+v", w.Ledger.Money, w.TierLog)
	}
}

func TestValidateTierScheduleRejectsBadLadders(t *testing.T) {
	bad := func(m func(*TierConfig)) []TierConfig {
		t1 := paveTier(10, TierRequires{}, 0, 0)
		m(&t1)
		return []TierConfig{tierZero(), t1}
	}
	cases := []struct {
		name  string
		tiers []TierConfig
		want  string
	}{
		{"missing id", bad(func(c *TierConfig) { c.ID = "" }), "has no id"},
		{"duplicate id", bad(func(c *TierConfig) { c.ID = "t0" }), "duplicate tier id"},
		{"negative price", bad(func(c *TierConfig) { c.LicensePrice = -1 }), "license_price"},
		{"fee share above 1", bad(func(c *TierConfig) { c.ForcedFeeShare = 1.5 }), "forced_fee_share"},
		{"negative grace", bad(func(c *TierConfig) { c.CouncilGraceTicks = -1 }), "council_grace_ticks"},
		{"unknown mechanic", bad(func(c *TierConfig) { c.Unlocks = []string{"teleport"} }), "unknown mechanic"},
		{"unknown effect", bad(func(c *TierConfig) { c.Effects = []TierEffect{{Type: "mystery"}} }), "tier"},
		{"priced tier 0", []TierConfig{{ID: "t0", LicensePrice: 5}}, "tier 0"},
		{"tier 0 with requirements", []TierConfig{{ID: "t0", Requires: TierRequires{MinTick: 1}}}, "tier 0"},
	}
	for _, tc := range cases {
		cfg := tierCityConfig(tc.tiers)
		city, err := NewCity(cfg)
		if err != nil {
			t.Fatalf("%s: city: %v", tc.name, err)
		}
		_, err = NewWorld(city, cfg)
		if err == nil {
			t.Errorf("%s: expected an error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestUnlockedFollowsAppliedTiers(t *testing.T) {
	unlocker := paveTier(0, TierRequires{}, 0, 0)
	unlocker.Unlocks = []string{string(MechChargingPurchase)}
	tier0 := TierConfig{ID: "t0", Title: "Start"} // unlocks nothing
	w, _ := tierWorld(t, []TierConfig{tier0, unlocker})

	if w.Unlocked(MechChargingPurchase) {
		t.Fatal("mechanic unlocked before the tier that lists it")
	}
	w.Ledger.Money = 1000
	if _, err := w.Build(Position{3, 4}, BuildCharger); err == nil || !strings.Contains(err.Error(), "not unlocked") {
		t.Fatalf("Build charger error = %v, want a locked refusal", err)
	}
	if err := w.BuyTier(); err != nil {
		t.Fatal(err)
	}
	if !w.Unlocked(MechChargingPurchase) {
		t.Fatal("mechanic still locked after its tier applied")
	}
	if _, err := w.Build(Position{3, 4}, BuildCharger); err != nil {
		t.Fatalf("Build charger after unlock: %v", err)
	}
}

func TestLegacyCityWithoutTiersUsesLegacyEnabled(t *testing.T) {
	w, _ := tierWorld(t, nil)
	if !w.Unlocked(MechChargingPurchase) {
		t.Error("a tierless city must keep charger purchases")
	}
	if w.Unlocked(Mechanic("brand_new")) {
		t.Error("an unknown mechanic must default to locked")
	}
	if w.Tier() != 0 || len(w.Tiers()) != 0 {
		t.Errorf("tierless city reports tier %d with %d tiers", w.Tier(), len(w.Tiers()))
	}
}

func TestTierLogSurvivesSaveRoundTrip(t *testing.T) {
	tiers := []TierConfig{tierZero(), paveTier(100, TierRequires{}, 0, 0)}
	w, cfg := tierWorld(t, tiers)
	w.Ledger.Money = 500
	if err := w.BuyTier(); err != nil {
		t.Fatal(err)
	}
	w.Tick = 77
	state := w.ExportState()
	if len(state.TierLog) != 2 || state.Version != SavedStateVersion {
		t.Fatalf("saved log = %+v version %d", state.TierLog, state.Version)
	}

	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	re, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := re.ImportState(state); err != nil {
		t.Fatalf("ImportState: %v", err)
	}
	if len(re.TierLog) != 2 || re.TierLog[1] != w.TierLog[1] {
		t.Fatalf("restored log = %+v, want %+v", re.TierLog, w.TierLog)
	}
	if got, _ := re.City.At(Position{0, 0}); got != RoadTile {
		t.Errorf("restored (0,0) = %q, want the tier's road", got)
	}
	if err := re.BuyCarClass("van"); err != nil {
		t.Errorf("van licence lost on reload: %v", err)
	}
	if re.Ledger.Money != 400 {
		t.Errorf("money = %d, want 400: the replay must not charge the licence again", re.Ledger.Money)
	}
	if re.Tier() != 1 || !re.Unlocked(MechChargingPurchase) {
		t.Errorf("restored tier %d unlocked %v", re.Tier(), re.Unlocked(MechChargingPurchase))
	}
}

func TestCouncilClockSurvivesSaveRoundTrip(t *testing.T) {
	tiers := []TierConfig{tierZero(), paveTier(100, TierRequires{MinTick: 4}, 30, 0.5)}
	w, cfg := tierWorld(t, tiers)
	for range 10 {
		w.AdvanceNoPause()
	}
	state := w.ExportState()
	if state.TierEligibleSince == nil || *state.TierEligibleSince != 4 {
		t.Fatalf("saved eligible-since = %v, want 4", state.TierEligibleSince)
	}
	city, _ := NewCity(cfg)
	re, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := re.ImportState(state); err != nil {
		t.Fatal(err)
	}
	if got := re.Tiers()[1].CouncilDueTick; got != 34 {
		t.Fatalf("restored council due tick = %d, want 34", got)
	}
}

func TestLegacySaveSynthesizesTierLog(t *testing.T) {
	// Migrated-style ladder: each tier applies at min_tick + grace.
	a := paveTier(0, TierRequires{MinTick: 99}, 1, 0)
	b := TierConfig{ID: "t2", Title: "Later", Requires: TierRequires{MinTick: 499}, CouncilGraceTicks: 1}
	w, cfg := tierWorld(t, []TierConfig{tierZero(), a, b})
	w.Tick = 150
	state := w.ExportState()
	state.Version = 2
	state.TierLog = nil
	state.TierEligibleSince = nil

	city, _ := NewCity(cfg)
	re, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := re.ImportState(state); err != nil {
		t.Fatal(err)
	}
	if len(re.TierLog) != 2 || re.TierLog[1].Index != 1 || re.TierLog[1].Forced || re.TierLog[1].Fee != 0 {
		t.Fatalf("synthesized log = %+v, want tiers 0 and 1 (tier 2 is not due at tick 150)", re.TierLog)
	}
	if got, _ := re.City.At(Position{0, 0}); got != RoadTile {
		t.Error("tier 1 effects missing after legacy import")
	}
}

func TestImportStateRejectsCorruptTierLog(t *testing.T) {
	w, cfg := tierWorld(t, []TierConfig{tierZero()})
	state := w.ExportState()
	state.TierLog = []TierApplied{{Index: 0}, {Index: 5}}
	city, _ := NewCity(cfg)
	re, _ := NewWorld(city, cfg)
	if err := re.ImportState(state); err == nil {
		t.Fatal("a tier log naming a tier that does not exist was accepted")
	}
}

func TestEligibleChecksOrderAndRequirements(t *testing.T) {
	t2 := TierConfig{ID: "t2", Title: "Two"}
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(0, TierRequires{MinDeliveries: 2}, 0, 0), t2})
	if ok, unmet := w.Eligible(2); ok || !strings.Contains(strings.Join(unmet, ";"), "must be applied first") {
		t.Errorf("tier 2 eligible = %v %v, want blocked behind tier 1", ok, unmet)
	}
	if ok, _ := w.Eligible(1); ok {
		t.Error("tier 1 eligible with 0 deliveries")
	}
	w.Ledger.Deliveries = 2
	if ok, unmet := w.Eligible(1); !ok {
		t.Errorf("tier 1 not eligible with 2 deliveries: %v", unmet)
	}
	if ok, _ := w.Eligible(0); ok {
		t.Error("an applied tier reported eligible")
	}
	if ok, _ := w.Eligible(9); ok {
		t.Error("a tier that does not exist reported eligible")
	}
}

func TestCanSpend(t *testing.T) {
	w, _ := tierWorld(t, nil)
	w.Ledger.Money = 10
	if !w.canSpend(10) || w.canSpend(11) {
		t.Error("canSpend must be Money >= amount")
	}
}
