package engine

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func infrastructureWorld(t *testing.T) (*World, *CityConfig) {
	t.Helper()
	cfg := tierCityConfig(nil)
	cfg.Infrastructure = &InfrastructureConfig{
		Enabled: true,
		Prices:  InfrastructurePrices{Charger: 10, RoadGround: 20, RoadDemolish: 50, Bridge: 60, Depot: 100, ChargingHub: 40},
		Limits:  InfrastructureLimits{HubLevels: 2},
	}
	cfg.Layout[2] = "WRRGBRW"
	cfg.Layout[4] = "WRRWRRW"
	cfg.Legend["G"], cfg.Legend["B"] = "ground", "building"
	cfg.Economy = defaultEconomyConfig()
	cfg.Pressure.Curves.CostMultiplier = Curve{Base: 1, Min: 1, Max: 1}
	cfg.Tiers = []TierConfig{FreeStartTier(cfg)}
	completeConfig(cfg)
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 10000
	return w, cfg
}

func TestInfrastructureBuildKindsAndRent(t *testing.T) {
	w, _ := infrastructureWorld(t)
	for _, tc := range []struct {
		kind    BuildKind
		pos     Position
		price   int
		terrain CellType
	}{
		{BuildCharger, Position{3, 3}, 10, ChargerTile},
		{BuildRoad, Position{3, 2}, 20, RoadTile},
		{BuildRoad, Position{4, 2}, 50, RoadTile},
		{BuildBridge, Position{3, 4}, 60, RoadTile},
		{BuildDepot, Position{4, 4}, 100, DepotTile},
		{BuildChargingHub, Position{4, 4}, 40, DepotTile},
	} {
		before := w.Ledger.Money
		build, err := w.Build(tc.pos, tc.kind)
		if err != nil {
			t.Fatalf("%s: %v", tc.kind, err)
		}
		if build.Kind != tc.kind || build.Pos != tc.pos || build.Tick != w.Tick {
			t.Fatalf("saved decision = %+v", build)
		}
		if terrain, _ := w.City.At(tc.pos); terrain != tc.terrain || before-w.Ledger.Money != tc.price {
			t.Fatalf("%s terrain=%s price=%d", tc.kind, terrain, before-w.Ledger.Money)
		}
		cash := w.Ledger.Cash[len(w.Ledger.Cash)-1]
		if cash.Kind != CashBuild || cash.Amount != -tc.price || w.Events[len(w.Events)-1].Type != EventBuiltInfrastructure {
			t.Fatalf("%s missing cash/event", tc.kind)
		}
	}
	if slots := w.City.ChargeSlotsAt(Position{4, 4}); slots != 4 {
		t.Fatalf("built depot hub slots=%d, want 4", slots)
	}
	if rent := w.monthlyRent(); rent != 15 {
		t.Fatalf("built depot and charger rent=%d, want 15", rent)
	}
}

func TestInfrastructureRejectsInvalidBuildsWithoutMutation(t *testing.T) {
	cases := []struct {
		name    string
		kind    BuildKind
		pos     Position
		prepare func(*World)
	}{
		{"unknown kind", BuildKind("mall"), Position{3, 3}, nil},
		{"off grid", BuildRoad, Position{-1, 2}, nil},
		{"hidden", BuildRoad, Position{3, 2}, func(w *World) { w.City.HideRect(3, 2, 3, 2) }},
		{"entity", BuildRoad, Position{2, 1}, nil},
		{"occupied", BuildDepot, Position{3, 3}, func(w *World) { w.Cars[0].Pos = Position{3, 3} }},
		{"closed", BuildRoad, Position{3, 2}, func(w *World) { w.closures = []Closure{{Tiles: []Position{{3, 2}}, EndTick: 10}} }},
		{"road on road", BuildRoad, Position{3, 3}, nil},
		{"bridge on road", BuildBridge, Position{3, 3}, nil},
		{"bridge lacks opposite banks", BuildBridge, Position{0, 0}, nil},
		{"depot on ground", BuildDepot, Position{3, 2}, nil},
		{"hub without depot", BuildChargingHub, Position{3, 3}, nil},
		{"charger on water", BuildCharger, Position{3, 4}, nil},
		{"insufficient cash", BuildRoad, Position{3, 2}, func(w *World) { w.Ledger.Money = 19 }},
		{"unreachable main depot", BuildDepot, Position{5, 5}, func(w *World) {
			if err := w.City.SetTerrain(Position{4, 5}, WaterTile); err != nil {
				t.Fatal(err)
			}
			if err := w.City.SetTerrain(Position{5, 4}, WaterTile); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, _ := infrastructureWorld(t)
			if tc.prepare != nil {
				tc.prepare(w)
			}
			beforeState, beforeCity := w.ExportState(), w.City.Clone()
			if _, err := w.Build(tc.pos, tc.kind); err == nil {
				t.Fatal("invalid build accepted")
			}
			if !reflect.DeepEqual(beforeState, w.ExportState()) || !reflect.DeepEqual(beforeCity, w.City) {
				t.Fatal("invalid build changed persistent state or city")
			}
		})
	}
}

func TestInfrastructureHubLimitAndUnlimitedDepot(t *testing.T) {
	w, _ := infrastructureWorld(t)
	for range 2 {
		if _, err := w.Build(Position{1, 1}, BuildChargingHub); err != nil {
			t.Fatal(err)
		}
	}
	if slots := w.City.ChargeSlotsAt(Position{1, 1}); slots != 6 {
		t.Fatalf("slots=%d", slots)
	}
	if _, err := w.Build(Position{1, 1}, BuildChargingHub); err == nil {
		t.Fatal("exceeded hub limit")
	}
	w.City.Depots[0].ChargeSlots = 0
	if _, err := w.Build(Position{1, 1}, BuildChargingHub); err == nil {
		t.Fatal("upgraded unlimited depot")
	}
}

func TestInfrastructureGatingPreservesLegacyChargerOnly(t *testing.T) {
	w, _ := infrastructureWorld(t)
	w.infrastructureCfg.Enabled = false
	w.unlocked[MechInfrastructure] = false
	if w.Unlocked(MechInfrastructure) {
		t.Fatal("migration config enabled infrastructure")
	}
	if _, err := w.Build(Position{3, 2}, BuildRoad); !errors.Is(err, ErrLocked) {
		t.Fatalf("disabled road=%v", err)
	}
	if _, err := w.Build(Position{3, 3}, BuildCharger); err != nil {
		t.Fatalf("legacy charger=%v", err)
	}
	w.tiers = []TierConfig{{ID: "t0", Title: "Start"}}
	clear(w.unlocked)
	if _, err := w.Build(Position{4, 3}, BuildCharger); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked charger=%v", err)
	}
	w.unlocked[MechInfrastructure] = true
	if _, err := w.Build(Position{4, 3}, BuildCharger); !errors.Is(err, ErrLocked) {
		t.Fatalf("disabled infrastructure unlocked charger=%v", err)
	}
	w.infrastructureCfg.Enabled = true
	if _, err := w.Build(Position{4, 3}, BuildCharger); err != nil {
		t.Fatalf("infrastructure charger=%v", err)
	}
}

func TestInfrastructurePricesUsePressureAndCredit(t *testing.T) {
	w, _ := infrastructureWorld(t)
	w.pressureCfg.Curves.CostMultiplier = Curve{Base: 1.25, Min: 1.25, Max: 1.25}
	w.creditCfg = &CreditConfig{CreditBase: 100}
	grant(w, MechCredit)
	w.Ledger.Money = 0
	if _, err := w.Build(Position{3, 2}, BuildRoad); err != nil {
		t.Fatalf("credit-funded road: %v", err)
	}
	if w.Ledger.Money != -25 {
		t.Fatalf("scaled road money=%d, want -25", w.Ledger.Money)
	}
}

func TestInfrastructureRoundTrip(t *testing.T) {
	w, cfg := infrastructureWorld(t)
	for _, build := range []Build{
		{Kind: BuildRoad, Pos: Position{3, 2}},
		{Kind: BuildRoad, Pos: Position{4, 2}},
		{Kind: BuildBridge, Pos: Position{3, 4}},
		{Kind: BuildCharger, Pos: Position{3, 3}},
		{Kind: BuildDepot, Pos: Position{4, 4}},
		{Kind: BuildChargingHub, Pos: Position{4, 4}},
	} {
		if _, err := w.Build(build.Pos, build.Kind); err != nil {
			t.Fatal(err)
		}
	}
	w.Tick = 10
	state := w.ExportState()
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var decoded SavedState
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.ImportState(decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(state, restored.ExportState()) {
		t.Fatal("build save changed after JSON/import/export")
	}
	if !reflect.DeepEqual(w.City.Grid, restored.City.Grid) || !reflect.DeepEqual(w.City.Depots, restored.City.Depots) || !reflect.DeepEqual(w.City.Chargers, restored.City.Chargers) {
		t.Fatal("build terrain/entities changed after reload")
	}
	if restored.monthlyRent() != w.monthlyRent() {
		t.Fatal("rent changed on reload")
	}
}

func TestInfrastructureMigratesLegacyChargersExactly(t *testing.T) {
	w, _ := infrastructureWorld(t)
	price := 7
	state := w.ExportState()
	state.Version = 9
	state.PlacedChargers = []ChargerConfig{{ID: "ch_p7", Pos: Position{3, 3}, Capacity: 2, Rate: 9, PricePerTick: &price}}
	if err := w.ImportState(state); err != nil {
		t.Fatal(err)
	}
	charger, ok := w.City.ChargerAt(Position{3, 3})
	if !ok || charger.ID != "ch_p7" || charger.Capacity != 2 || charger.Rate != 9 || charger.PricePerTick != 7 {
		t.Fatalf("legacy charger=%+v", charger)
	}
	exported := w.ExportState()
	if len(exported.PlacedChargers) != 0 || len(exported.Builds) != 1 || exported.Builds[0].ID != "ch_p7" {
		t.Fatalf("legacy representation was not cut over: %+v", exported.Builds)
	}
	*exported.Builds[0].PricePerTick = 99
	if *w.Builds[0].PricePerTick != 7 {
		t.Fatal("exported charger price aliases world state")
	}
	price = 88
	if *w.Builds[0].PricePerTick != 7 {
		t.Fatal("imported charger price aliases decoded save")
	}
	if w.monthlyRent() != 5 {
		t.Fatal("migrated charger no longer pays rent")
	}
}

func TestInfrastructureReplayFollowsTierTerrain(t *testing.T) {
	_, cfg := infrastructureWorld(t)
	cfg.StartMoney = 1000
	cfg.Tiers = []TierConfig{
		{ID: "t0", Title: "Start", Unlocks: []string{string(MechInfrastructure)}},
		{ID: "t1", Title: "Bridge", Effects: []TierEffect{{Type: EffectBuildBridge, Tiles: []TileWrite{{X: 3, Y: 4, Terrain: "road"}}}}},
	}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ApplyNextTierForTest(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Build(Position{3, 4}, BuildCharger); err != nil {
		t.Fatal(err)
	}
	city, err = NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatal(err)
	}
	if terrain, _ := restored.City.At(Position{3, 4}); terrain != ChargerTile {
		t.Fatalf("tier overwrote restored charger: %s", terrain)
	}
}

func TestInfrastructureSurvivesLaterTierWithoutDuplicateEntitiesOrHubs(t *testing.T) {
	_, cfg := infrastructureWorld(t)
	cfg.StartMoney = 10000
	cfg.Tiers = []TierConfig{
		{ID: "t0", Title: "Start", Unlocks: []string{string(MechInfrastructure), string(MechEconomy)}},
		{ID: "t1", Title: "Pave", Effects: []TierEffect{
			{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 3, Y: 3, Terrain: "road"}}},
			{Type: EffectUpgradeDepot, DepotID: "d1", Charge: 5},
		}},
		{ID: "t2", Title: "Pave again", Effects: []TierEffect{
			{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 3, Y: 3, Terrain: "road"}}},
		}},
	}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, build := range []Build{
		{Kind: BuildCharger, Pos: Position{3, 3}},
		{Kind: BuildDepot, Pos: Position{4, 4}},
		{Kind: BuildChargingHub, Pos: Position{4, 4}},
		{Kind: BuildChargingHub, Pos: Position{1, 1}},
	} {
		if _, err := w.Build(build.Pos, build.Kind); err != nil {
			t.Fatal(err)
		}
	}
	buildCash := 0
	for _, cash := range w.Ledger.Cash {
		if cash.Kind == CashBuild {
			buildCash++
		}
	}
	for range 2 {
		if err := w.ApplyNextTierForTest(); err != nil {
			t.Fatal(err)
		}
		if terrain, _ := w.City.At(Position{3, 3}); terrain != ChargerTile {
			t.Fatalf("paid charger overwritten: %s", terrain)
		}
		if len(w.City.Chargers) != 1 || len(w.City.Depots) != 2 {
			t.Fatal("tier overlay duplicated paid entities")
		}
		if w.City.ChargeSlotsAt(Position{1, 1}) != 7 || w.City.ChargeSlotsAt(Position{4, 4}) != 4 {
			t.Fatal("tier overlay changed hub levels")
		}
	}
	afterCash := 0
	for _, cash := range w.Ledger.Cash {
		if cash.Kind == CashBuild {
			afterCash++
		}
	}
	if afterCash != buildCash || len(w.Builds) != 4 {
		t.Fatal("tier overlay charged or recorded builds twice")
	}
	city, err = NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(w.ExportState(), restored.ExportState()) || !reflect.DeepEqual(w.City.Grid, restored.City.Grid) ||
		!reflect.DeepEqual(w.City.Chargers, restored.City.Chargers) || !reflect.DeepEqual(w.City.Depots, restored.City.Depots) {
		t.Fatal("live tier overlay differs from save replay")
	}
}

func TestInfrastructureRejectsFutureTierEntityCollisionAtomically(t *testing.T) {
	w, _ := infrastructureWorld(t)
	if _, err := w.Build(Position{3, 3}, BuildCharger); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(DepotConfig{ID: "authored", Pos: Position{3, 3}, ChargeSlots: 2})
	if err != nil {
		t.Fatal(err)
	}
	w.tiers = []TierConfig{{ID: "t0", Title: "Start"}, {ID: "t1", Title: "Collision", Effects: []TierEffect{
		{Type: EffectAddDepot, Entities: []json.RawMessage{raw}},
	}}}
	w.TierLog = []TierApplied{{Index: 0}}
	beforeState, beforeCity := w.ExportState(), w.City.Clone()
	if err := w.applyTier(1, tierApplyOpts{}); err == nil {
		t.Fatal("authored entity overwrote paid build")
	}
	if !reflect.DeepEqual(beforeState, w.ExportState()) || !reflect.DeepEqual(beforeCity, w.City) {
		t.Fatal("failed collision changed live state")
	}
}

func TestInfrastructureReservesFutureAuthoredEntitySites(t *testing.T) {
	for _, effect := range []TierEffect{
		{Type: EffectAddKitchen},
		{Type: EffectAddCustomer},
		{Type: EffectAddDepot},
		{Type: EffectAddCharger},
	} {
		t.Run(effect.Type, func(t *testing.T) {
			w, _ := infrastructureWorld(t)
			raw, err := json.Marshal(DepotConfig{ID: "future_site", Pos: Position{3, 3}, ChargeSlots: 2})
			if err != nil {
				t.Fatal(err)
			}
			effect.Entities = []json.RawMessage{raw}
			w.tiers = []TierConfig{{ID: "t0", Title: "Start"}, {ID: "t1", Title: "Future district", Effects: []TierEffect{effect}}}
			w.authoredTierCount = len(w.tiers)
			w.TierLog = []TierApplied{{Index: 0}}
			w.unlocked[MechInfrastructure] = true
			before := w.ExportState()
			_, err = w.Build(Position{3, 3}, BuildDepot)
			if err == nil || !strings.Contains(err.Error(), "reserved for future city site") ||
				!strings.Contains(err.Error(), "future_site") || !strings.Contains(err.Error(), "Future district") {
				t.Fatalf("reserved site refusal=%v", err)
			}
			if !reflect.DeepEqual(before, w.ExportState()) {
				t.Fatal("reserved site purchase changed state")
			}
			if _, err := w.Build(Position{4, 3}, BuildDepot); err != nil {
				t.Fatalf("adjacent unreserved tile: %v", err)
			}
		})
	}
}

func TestInfrastructureIDsAvoidFutureAuthoredEntities(t *testing.T) {
	w, _ := infrastructureWorld(t)
	charger, err := json.Marshal(ChargerConfig{ID: "ch_p1", Pos: Position{5, 5}, Capacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	depot, err := json.Marshal(DepotConfig{ID: "d_p1", Pos: Position{5, 4}, ChargeSlots: 2})
	if err != nil {
		t.Fatal(err)
	}
	w.tiers = []TierConfig{{ID: "t0", Title: "Start"}, {ID: "t1", Title: "Future district", Effects: []TierEffect{
		{Type: EffectAddCharger, Entities: []json.RawMessage{charger}},
		{Type: EffectAddDepot, Entities: []json.RawMessage{depot}},
	}}}
	w.authoredTierCount = len(w.tiers)
	w.TierLog = []TierApplied{{Index: 0}}
	w.unlocked[MechInfrastructure] = true
	first, err := w.Build(Position{3, 3}, BuildCharger)
	if err != nil {
		t.Fatal(err)
	}
	second, err := w.Build(Position{4, 4}, BuildDepot)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != "ch_p2" || second.ID != "d_p2" {
		t.Fatalf("reserved IDs used: %s, %s", first.ID, second.ID)
	}
}

func TestInfrastructurePreviewMatchesCommandWithoutGameplayMutation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    BuildKind
		pos     Position
		price   int
		valid   bool
		prepare func(*World)
	}{
		{"valid ground road", BuildRoad, Position{3, 2}, 25, true, nil},
		{"valid demolition", BuildRoad, Position{4, 2}, 63, true, nil},
		{"invalid terrain still quoted", BuildDepot, Position{3, 2}, 125, false, nil},
		{"unknown kind", BuildKind("mall"), Position{3, 3}, 0, false, nil},
		{"insufficient cash", BuildRoad, Position{3, 2}, 25, false, func(w *World) { w.Ledger.Money = 0 }},
		{"locked", BuildRoad, Position{3, 2}, 25, false, func(w *World) { w.infrastructureCfg.Enabled = false }},
		{"run over", BuildRoad, Position{3, 2}, 25, false, func(w *World) {
			if err := w.Retire(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _ := infrastructureWorld(t)
			w.pressureCfg.Curves.CostMultiplier = Curve{Base: 1.25, Min: 1.25, Max: 1.25}
			if tc.prepare != nil {
				tc.prepare(w)
			}
			beforeState, beforeCity := w.ExportState(), w.City.Clone()
			preview := w.BuildPreview(tc.pos, tc.kind)
			if preview.Price != tc.price || preview.Valid != tc.valid || (preview.Reason == "") != tc.valid {
				t.Fatalf("preview=%+v, want price=%d valid=%v", preview, tc.price, tc.valid)
			}
			if !reflect.DeepEqual(beforeState, w.ExportState()) || !reflect.DeepEqual(beforeCity, w.City) {
				t.Fatal("preview changed gameplay state")
			}
			_, err := w.Build(tc.pos, tc.kind)
			if tc.valid {
				if err != nil {
					t.Fatal(err)
				}
				if beforeState.Ledger.Money-w.Ledger.Money != preview.Price {
					t.Fatal("preview and charged price differ")
				}
			} else if err == nil || err.Error() != preview.Reason {
				t.Fatalf("command error=%v differs from preview=%q", err, preview.Reason)
			}
		})
	}
}

func TestInfrastructureReservesOnlyAnnouncedClosureSites(t *testing.T) {
	w, _ := infrastructureWorld(t)
	w.disruptionsCfg = &DisruptionsConfig{WindowTicks: 100}
	grant(w, MechDisruptions)
	closure := Disruption{ID: "planned_works", Kind: DisruptionClosure, AnnounceTick: 10, StartTick: 20, EndTick: 30, Tiles: []Position{{3, 3}}}
	for _, tc := range []struct {
		tick  int64
		valid bool
	}{{0, true}, {10, false}, {20, false}, {30, true}} {
		installTestDisruption(w, closure, tc.tick)
		preview := w.BuildPreview(Position{3, 3}, BuildDepot)
		if preview.Valid != tc.valid || preview.Price != 100 {
			t.Fatalf("tick%d preview=%+v", tc.tick, preview)
		}
		if tc.tick == 10 {
			if !strings.Contains(preview.Reason, "announced street closure planned_works") {
				t.Fatalf("forecast reason=%s", preview.Reason)
			}
			if _, err := w.Build(Position{3, 3}, BuildDepot); err == nil || err.Error() != preview.Reason {
				t.Fatalf("forecast build error=%v", err)
			}
		}
	}
}
