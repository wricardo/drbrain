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
		Infrastructure: &InfrastructureConfig{Prices: InfrastructurePrices{Charger: 10}},
		Tiers:          tiers,
	})
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 1, Min: 1, Max: 1}
	cfg.Pressure.Curves.DeadlineSlack = Curve{Base: 3, Min: 3, Max: 3}
	return cfg
}

func tierWorld(t *testing.T, tiers []TierConfig) (*World, *CityConfig) {
	t.Helper()
	cfg := tierCityConfig(tiers)
	if len(cfg.Tiers) == 0 {
		cfg.Tiers = []TierConfig{FreeStartTier(cfg)}
	}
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

// paveTier is a tier whose effect is visible: it paves the water tile at
// (0,0) and licenses the van.
func paveTier(req TierRequires) TierConfig {
	return TierConfig{
		ID: "t1", Title: "Corner", Description: "pave the corner",
		Requires: req,
		Effects: []TierEffect{
			{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 0, Y: 0, Terrain: "road"}}},
			{Type: EffectGrantCarClass, Class: "van"},
		},
	}
}

func TestTierZeroAppliesAtConstruction(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{})})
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
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{MinTick: 50})})
	got := w.Tiers()
	if len(got) != 2 {
		t.Fatalf("tiers = %d, want 2", len(got))
	}
	if !got[0].Applied || got[0].Eligible {
		t.Errorf("tier 0 = %+v, want applied and not eligible", got[0])
	}
	if got[1].Applied || got[1].Eligible {
		t.Errorf("tier 1 = %+v, want pending and not yet eligible", got[1])
	}
	if len(got[1].Unmet) != 1 || !strings.Contains(got[1].Unmet[0], "tick 50") {
		t.Errorf("unmet = %v, want the tick requirement", got[1].Unmet)
	}
}

// A tier applies itself, for free, on the first tick its requirements are met;
// nothing needs to be bought and the balance is never consulted.
func TestTierAppliesItselfForFreeWhenRequirementsAreMet(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{MinTick: 50})})
	if err := w.BuyCarClass("van"); err == nil {
		t.Fatal("van buyable before its tier")
	}
	w.Ledger.Money = 0 // deliberately broke: progression must not cost money
	// stepTiers reads the tick at the start of the step, and Advance bumps Tick
	// at the end, so the tier lands on the first step that begins at min_tick.
	for len(w.TierLog) == 1 {
		if w.Tick > 200 {
			t.Fatalf("tier never applied; tick %d, log %+v", w.Tick, w.TierLog)
		}
		w.AdvanceNoPause()
	}
	if w.TierLog[1].Tick != 50 {
		t.Errorf("applied at tick %d, want 50", w.TierLog[1].Tick)
	}
	if got, _ := w.City.At(Position{0, 0}); got != RoadTile {
		t.Errorf("(0,0) = %q, want the paved road", got)
	}
	if err := w.BuyCarClass("van"); err != nil {
		t.Errorf("van still locked after its tier: %v", err)
	}
	if w.Ledger.Money != 0 {
		t.Errorf("money = %d: applying a tier must not charge", w.Ledger.Money)
	}
	for _, e := range w.Ledger.Cash {
		if e.Kind == CashLicense {
			t.Fatalf("tier application wrote a licence charge: %+v", e)
		}
	}
	var applied bool
	for _, e := range w.Events {
		applied = applied || e.Type == EventTier
	}
	if !applied {
		t.Error("no tier_applied event")
	}
}

// Two tiers whose requirements are satisfied together apply in one tick, in
// order, so a ladder never stalls on a tick boundary.
func TestConsecutiveEligibleTiersApplyInTheSameTick(t *testing.T) {
	second := TierConfig{ID: "t2", Title: "Second", Effects: []TierEffect{
		{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 1, Y: 0, Terrain: "road"}}},
	}}
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{MinTick: 2}), second})
	for w.Tick < 3 {
		w.AdvanceNoPause()
	}
	if len(w.TierLog) != 3 {
		t.Fatalf("tier log = %+v, want all three tiers applied by tick 2", w.TierLog)
	}
	if w.Tier() != 2 {
		t.Errorf("Tier() = %d, want 2", w.Tier())
	}
}

// A finished run stops progressing: Advance returns early once RunOver is set.
func TestTierDoesNotApplyOnceRunIsOver(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{MinTick: 1})})
	w.RunOver = true
	for range 5 {
		w.AdvanceNoPause()
	}
	if len(w.TierLog) != 1 {
		t.Fatalf("a finished run applied a tier: %+v", w.TierLog)
	}
}

func TestFailedTierIsSkippedAtomicallyAndLadderMovesOn(t *testing.T) {
	bad := TierConfig{
		ID: "bad", Title: "Bad",
		Effects: []TierEffect{
			{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 0, Y: 0, Terrain: "road"}}},
			{Type: "mystery"},
		},
	}
	grant := TierConfig{ID: "grant", Title: "Grant",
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
	for range 3 {
		w.AdvanceNoPause()
	}
	if got := w.TierLog[len(w.TierLog)-1]; !got.Skipped {
		t.Fatalf("tier log = %+v, want the stranding tier skipped", w.TierLog)
	}
	if after, _ := w.City.At(Position{walls[0].X, walls[0].Y}); after != before {
		t.Errorf("a stranding tier changed the city: %q -> %q", before, after)
	}
	// The stranding tier is recorded as skipped so the ladder still moves on,
	// but it charged nothing and changed no terrain.
	if w.Ledger.Money != 100 || len(w.TierLog) != 2 {
		t.Errorf("a refused tier charged money or was not logged as skipped: money %d log %+v", w.Ledger.Money, w.TierLog)
	}
}

func TestValidateTierScheduleRejectsBadLadders(t *testing.T) {
	bad := func(m func(*TierConfig)) []TierConfig {
		t1 := paveTier(TierRequires{})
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
		{"unknown mechanic", bad(func(c *TierConfig) { c.Unlocks = []string{"teleport"} }), "unknown mechanic"},
		{"unknown effect", bad(func(c *TierConfig) { c.Effects = []TierEffect{{Type: "mystery"}} }), "tier"},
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
	unlocker := paveTier(TierRequires{})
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
	w.AdvanceNoPause()
	if len(w.TierLog) != 2 {
		t.Fatalf("tier log = %+v, want the unconditional tier applied", w.TierLog)
	}
	if !w.Unlocked(MechChargingPurchase) {
		t.Fatal("mechanic still locked after its tier applied")
	}
	if _, err := w.Build(Position{3, 4}, BuildCharger); err != nil {
		t.Fatalf("Build charger after unlock: %v", err)
	}
}

func TestTierWithoutUnlocksLeavesMechanicsLocked(t *testing.T) {
	w, _ := tierWorld(t, []TierConfig{{ID: "t0", Title: "Start"}})
	if w.Unlocked(MechChargingPurchase) || w.Unlocked(MechTransfer) {
		t.Error("a mechanic no tier unlocks must stay locked")
	}
	if w.Unlocked(Mechanic("brand_new")) {
		t.Error("an unknown mechanic must default to locked")
	}
	if w.Tier() != 0 || len(w.Tiers()) != 1 {
		t.Errorf("world reports tier %d with %d tiers", w.Tier(), len(w.Tiers()))
	}
}

func TestTierLogSurvivesSaveRoundTrip(t *testing.T) {
	tiers := []TierConfig{tierZero(), paveTier(TierRequires{})}
	w, cfg := tierWorld(t, tiers)
	w.AdvanceNoPause()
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
	if re.Ledger.Money != w.Ledger.Money {
		t.Errorf("money = %d, want %d: replay must not charge anything", re.Ledger.Money, w.Ledger.Money)
	}
	if re.Tier() != 1 || !re.Unlocked(MechChargingPurchase) {
		t.Errorf("restored tier %d unlocked %v", re.Tier(), re.Unlocked(MechChargingPurchase))
	}
}

// A tier that already applied stays applied across a reload, and a pending one
// still applies as soon as its requirements are met afterwards.
func TestTierProgressSurvivesSaveRoundTrip(t *testing.T) {
	tiers := []TierConfig{tierZero(), paveTier(TierRequires{MinTick: 4})}
	w, cfg := tierWorld(t, tiers)
	for range 3 {
		w.AdvanceNoPause()
	}
	if len(w.TierLog) != 1 {
		t.Fatalf("tier log = %+v, want tier 1 still pending before tick 4", w.TierLog)
	}
	state := w.ExportState()
	city, _ := NewCity(cfg)
	re, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := re.ImportState(state); err != nil {
		t.Fatal(err)
	}
	if len(re.TierLog) != 1 {
		t.Fatalf("restored log = %+v, want the pending tier still pending", re.TierLog)
	}
	for range 3 {
		re.AdvanceNoPause()
	}
	if len(re.TierLog) != 2 || re.Tier() != 1 {
		t.Fatalf("tier log = %+v, want tier 1 applied once tick 4 was reached", re.TierLog)
	}
}

func TestLegacySaveSynthesizesTierLog(t *testing.T) {
	// A tier applies the tick its min_tick is reached.
	a := paveTier(TierRequires{MinTick: 99})
	b := TierConfig{ID: "t2", Title: "Later", Requires: TierRequires{MinTick: 499}}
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
	if len(re.TierLog) != 2 || re.TierLog[1].Index != 1 {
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
	w, _ := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{MinDeliveries: 2}), t2})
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
