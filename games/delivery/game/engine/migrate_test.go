package engine

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMigrateCityJSONStampsOldDocumentsAndKeepsNumbers(t *testing.T) {
	in := []byte(`{"name":"x","starting_money":9007199254740993,"max_reputation":5.0,"nested":{"a":[1,2.50]}}`)
	out, from, err := MigrateCityJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	if from != 1 {
		t.Fatalf("original version = %d, want 1", from)
	}
	s := string(out)
	for _, want := range []string{`"schema_version":23`, `9007199254740993`, `5.0`, `2.50`} {
		if !strings.Contains(s, want) {
			t.Errorf("migrated document lost %s: %s", want, s)
		}
	}
}

func TestMigrateCityJSONLeavesCurrentDocumentUntouched(t *testing.T) {
	in := []byte(`{"schema_version": 23,  "name":"x"}`)
	out, from, err := MigrateCityJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	if from != CitySchemaVersion || string(out) != string(in) {
		t.Fatalf("current document changed: version %d, %s", from, out)
	}
}

func TestMigrateV22RemovesKitchenBays(t *testing.T) {
	in := []byte(`{"schema_version":22,"kitchens":[{"id":"k","bays":2}],"tiers":[{"effects":[{"type":"add_kitchen","entities":[{"id":"k2","bays":3}]}]}]}`)
	out, from, err := MigrateCityJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	if from != 22 {
		t.Fatalf("original version = %d, want 22", from)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if _, has := doc["schema_version"]; !has {
		t.Fatal("migration did not stamp the version")
	}
	kitchen := doc["kitchens"].([]any)[0].(map[string]any)
	if _, has := kitchen["bays"]; has {
		t.Fatalf("top-level kitchen kept bays: %+v", kitchen)
	}
	tier := doc["tiers"].([]any)[0].(map[string]any)
	entity := tier["effects"].([]any)[0].(map[string]any)["entities"].([]any)[0].(map[string]any)
	if _, has := entity["bays"]; has {
		t.Fatalf("tier kitchen kept bays: %+v", entity)
	}
}

func TestMigrateCityJSONRejectsNewerAndInvalidVersions(t *testing.T) {
	for _, doc := range []string{`{"schema_version": 24}`, `{"schema_version": -1}`} {
		if _, _, err := MigrateCityJSON([]byte(doc)); err == nil {
			t.Errorf("%s was accepted", doc)
		}
	}
}

// A document written before schema_version existed (square grid_size) must
// decode through the whole path and report the current version and size.
func TestDecodeCityConfigMigratesUnversionedDocument(t *testing.T) {
	raw, err := os.ReadFile(fixtureMapPath(t, "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc, "schema_version")
	doc["grid_size"] = doc["width"]
	delete(doc, "width")
	delete(doc, "height")
	old, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(old)
	if err != nil {
		t.Fatalf("unversioned city failed to decode: %v", err)
	}
	if cfg.SchemaVersion != CitySchemaVersion || cfg.Width != cfg.Height || cfg.Width < MinDimension {
		t.Fatalf("migrated config: version %d, %dx%d", cfg.SchemaVersion, cfg.Width, cfg.Height)
	}
	if _, err := DecodeCityConfig([]byte(`{"schema_version": 99}`)); err == nil {
		t.Fatal("future schema_version was accepted")
	}
}

func TestMigrateGridSizeKeepsExplicitWidthHeight(t *testing.T) {
	out, _, err := MigrateCityJSON([]byte(`{"schema_version":2,"grid_size":7,"height":9}`))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["width"] != float64(7) || got["height"] != float64(9) || got["grid_size"] != nil {
		t.Fatalf("migrated = %v", got)
	}
}

// The v3 -> v4 step must turn a growth timeline into the equivalent tier
// ladder. Rebuild the old growth timeline from the shipped ladder, while
// supplying historical chapter tables explicitly to exercise both migrations.
func TestMigrateV3GrowthDocumentToTiers(t *testing.T) {
	raw, err := os.ReadFile(fixtureMapPath(t, "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var growth []any
	for _, tr := range want.Tiers[1:] {
		var effects any
		b, _ := json.Marshal(tr.Effects)
		_ = json.Unmarshal(b, &effects)
		growth = append(growth, map[string]any{
			"id": tr.ID, "tick": tr.Requires.MinTick + 1, "title": tr.Title,
			"description": tr.Description, "effects": effects,
		})
	}
	delete(doc, "tiers")
	doc["schema_version"] = 3
	doc["growth"] = growth
	doc["max_chapter"] = 5
	delete(doc, "pressure")
	orders := doc["orders"].(map[string]any)
	delete(doc, "order_kinds")
	orders["quantity_bands"] = legacyShippedQuantityBands(0.175, 0.3, 0.7)
	orders["deadline_slack_by_chapter"] = []float64{3, 2}
	orders["chapter_reward_multiplier"] = []float64{1, 1.5}
	closure := want.Disruptions.Closure
	delete(doc, "disruptions")
	doc["closures"] = map[string]any{
		"enabled": true, "from_chapter": closure.FromTier,
		"every_ticks": want.Disruptions.WindowTicks, "duration_ticks": closure.DurationMin,
		"max_concurrent": closure.MaxConcurrent, "segment_tiles": closure.SegmentTiles,
	}
	old, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}

	got, err := DecodeCityConfig(old)
	if err != nil {
		t.Fatalf("v3 growth document failed to decode: %v", err)
	}
	if got.SchemaVersion != CitySchemaVersion {
		t.Errorf("schema version = %d, want %d", got.SchemaVersion, CitySchemaVersion)
	}
	// Compare as generic JSON: embedded entity documents keep their own key
	// order, which is not part of the contract.
	var gv, wv any
	gb, _ := json.Marshal(got.Tiers)
	wb, _ := json.Marshal(want.Tiers)
	_ = json.Unmarshal(gb, &gv)
	_ = json.Unmarshal(wb, &wv)
	if !reflect.DeepEqual(gv, wv) {
		t.Errorf("migrated tiers differ from the shipped ladder:\n got %s\nwant %s", gb, wb)
	}
	if got.Disruptions == nil || got.Disruptions.Closure == nil ||
		got.Disruptions.Closure.FromTier != want.Disruptions.Closure.FromTier ||
		got.Pressure.Curves.DeadlineSlack.At(1) != 2 ||
		got.Pressure.Curves.RewardMultiplier.At(1) != 1.5 {
		t.Error("chapter tables were not migrated through tier tables into pressure curves")
	}
}

func TestMigrateV3WithoutGrowthIsAnEmptyLadder(t *testing.T) {
	out, _, err := MigrateCityJSON([]byte(`{"schema_version":3,"max_chapter":5,"growth":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	// v3→v4 leaves a document with no growth stages tierless; the later
	// v11→v12 step gives it the free tier 0 every city now needs.
	tiers, _ := got["tiers"].([]any)
	if len(tiers) != 1 {
		t.Fatalf("tiers = %v, want the injected free tier 0", got["tiers"])
	}
	tier, _ := tiers[0].(map[string]any)
	if tier["id"] != "t00_start" || tier["requires"] == nil {
		t.Fatalf("injected tier = %v", tier)
	}
	if _, has := got["growth"]; has || got["max_chapter"] != nil {
		t.Errorf("old keys survived: %v", got)
	}
}

func TestDecodeV4CityMigratesOrderPacing(t *testing.T) {
	cfg := minimalCityConfig()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["schema_version"] = 4
	delete(doc, "pressure")
	doc["customers"] = []any{
		map[string]any{"id": "c1", "order_interval_ticks": 100},
		map[string]any{"id": "c2", "order_interval_ticks": 100},
	}
	orders := doc["orders"].(map[string]any)
	legacy := map[string]any{
		"ramp_ticks":                    2400,
		"customer_cooldown_min_scale":   0.5,
		"target_orders_per_customer":    0.75,
		"target_growth_per_1000_ticks":  0.5,
		"cooldown_decay_per_1000_ticks": 1,
		"max_active_orders":             6,
		"deadline_slack":                2,
		"deadline_slack_by_tier":        []float64{3, 2.5, 2},
		"tier_reward_multiplier":        []float64{1, 1.5, 2},
	}
	for key, value := range legacy {
		orders[key] = value
	}
	old, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCityConfig(old)
	if err != nil {
		t.Fatalf("v4 stored custom city failed to decode: %v", err)
	}
	p := got.Pressure
	if got.SchemaVersion != CitySchemaVersion || p.AlphaPerMonth != 1.5 || p.MaxSpawnsPerTick != 3 {
		t.Fatalf("migrated pressure = %+v (schema %d)", p, got.SchemaVersion)
	}
	for _, tc := range []struct {
		name      string
		got, want float64
	}{
		{"target start", p.Curves.TargetPerCustomer.At(0), 0.75},
		{"target at old ramp", p.Curves.TargetPerCustomer.At(6), 1.35},
		{"cooldown start", p.Curves.CooldownScale.At(0), 1},
		{"cooldown at old ramp", p.Curves.CooldownScale.At(6), 0.476},
		{"cooldown floor", p.Curves.CooldownScale.At(1000), 0.01},
		{"deadline tier 0", p.Curves.DeadlineSlack.At(0), 3},
		{"deadline tier 2", p.Curves.DeadlineSlack.At(2), 2},
		{"reward tier 2", p.Curves.RewardMultiplier.At(2), 2},
		{"neutral costs", p.Curves.CostMultiplier.At(100), 1},
		{"no disruptions", p.Curves.DisruptionRate.At(100), 0},
	} {
		if math.Abs(tc.got-tc.want) > 1e-12 {
			t.Errorf("%s = %g, want %g", tc.name, tc.got, tc.want)
		}
	}
	migrated, from, err := MigrateCityJSON(old)
	if err != nil || from != 4 {
		t.Fatalf("migration source = %d, error %v", from, err)
	}
	// Inspect just orders: no legacy key may survive the strict cutover.
	var envelope struct {
		Orders map[string]json.RawMessage `json:"orders"`
	}
	if err := json.Unmarshal(migrated, &envelope); err != nil {
		t.Fatal(err)
	}
	for key := range legacy {
		if _, exists := envelope.Orders[key]; exists {
			t.Errorf("legacy order key %s survived migration", key)
		}
	}
	again, from, err := MigrateCityJSON(migrated)
	if err != nil || from != CitySchemaVersion || string(again) != string(migrated) {
		t.Fatal("current migration output is not stable")
	}
}

func TestMigratePressureKeepsAuthoredBlock(t *testing.T) {
	raw := []byte(`{"schema_version":4,"pressure":{"authored":true},"orders":{"ramp_ticks":2400,"deadline_slack":2}}`)
	out, _, err := MigrateCityJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Pressure map[string]bool `json:"pressure"`
		Orders   map[string]any  `json:"orders"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.Pressure["authored"] || len(doc.Orders) != 0 {
		t.Fatalf("authored pressure was replaced or obsolete keys survived: %s", out)
	}
}

func TestMigratePressureRejectsMalformedHistoricalKnobs(t *testing.T) {
	for _, orders := range []string{
		`{"ramp_ticks":"2400"}`,
		`{"customer_cooldown_min_scale":0}`,
		`{"target_orders_per_customer":-1}`,
		`{"deadline_slack_by_tier":[3,"two"]}`,
		`{"tier_reward_multiplier":[1,0]}`,
	} {
		raw := []byte(`{"schema_version":4,"orders":` + orders + `}`)
		if _, _, err := MigrateCityJSON(raw); err == nil {
			t.Errorf("malformed historical knobs accepted: %s", raw)
		}
	}
}

func TestMigrateTieredPressureFitsPopulationAndIntervals(t *testing.T) {
	raw := []byte(`{
		"schema_version":4,
		"orders":{
			"ramp_ticks":2400,
			"target_growth_per_1000_ticks":0.5,
			"cooldown_decay_per_1000_ticks":1
		},
		"customers":[{"order_interval_ticks":100}],
		"tiers":[
			{},
			{"effects":[{"type":"add_customer","entities":[{"order_interval_ticks":200}]}]},
			{}
		]
	}`)
	out, _, err := MigrateCityJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Pressure PressureConfig `json:"pressure"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	p := doc.Pressure
	if p.AlphaPerMonth != 0.15 {
		t.Fatalf("tiered pressure drift = %g, want 0.15", p.AlphaPerMonth)
	}
	if got := p.Curves.TargetPerCustomer.At(2); math.Abs(got-1.35) > 1e-12 {
		t.Errorf("target at old ramp = %g, want 1.35 using both customers", got)
	}
	if got := p.Curves.CooldownScale.At(2); math.Abs(got-0.484) > 1e-12 {
		t.Errorf("cooldown at old ramp = %g, want 0.484 using mean interval 150", got)
	}
}

// PostgreSQL custom-city payloads use this same raw migration before strict decode.
func TestDecodeCityConfigMigratesV5ReputationKnobs(t *testing.T) {
	doc := currentCityDocument(t)
	doc["schema_version"] = 5
	orders := doc["orders"].(map[string]any)
	orders["reputation_per_delivery"] = 0.02
	orders["reputation_per_late"] = 0.05
	orders["expire_penalty_reputation"] = 0.1
	doc["tiers"] = []any{map[string]any{
		"id": "opening", "title": "Opening", "effects": []any{
			map[string]any{"type": "grant_reputation", "reputation": 1},
			map[string]any{"type": "grant_money", "amount": 10},
		},
	}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SchemaVersion != CitySchemaVersion || cfg.Reputation != nil {
		t.Fatalf("unexpected migration: %+v", cfg)
	}
	if len(cfg.Tiers) != 1 || len(cfg.Tiers[0].Effects) != 1 || cfg.Tiers[0].Effects[0].Type != EffectGrantMoney {
		t.Fatalf("migration must remove obsolete grants but retain money: %+v", cfg.Tiers)
	}
	migrated, from, err := MigrateCityJSON(raw)
	if err != nil || from != 5 {
		t.Fatalf("version %d: %v", from, err)
	}
	for _, key := range []string{"reputation_per_delivery", "reputation_per_late", "expire_penalty_reputation", "grant_reputation"} {
		if strings.Contains(string(migrated), key) {
			t.Errorf("obsolete key %s survived", key)
		}
	}
}

func TestDecodeV6FleetMigratesToEconomy(t *testing.T) {
	doc := currentCityDocument(t)
	doc["schema_version"] = 6
	doc["fleet"] = map[string]any{
		"upkeep_interval_ticks": 120, "default_upkeep_per_interval": 3,
		"upkeep_box_divisor": 4, "upkeep_per_box_per_interval": 2,
		"tow_fee_per_tile": 7, "tow_fee_min": 30,
	}
	doc["car_classes"] = map[string]any{
		"scooter": map[string]any{"capacity": 4, "max_battery": 24, "step_cost": 1, "upkeep_per_interval": 9},
		"van":     map[string]any{"capacity": 24, "max_battery": 36, "step_cost": 1, "upkeep_per_interval": 0},
	}
	doc["tiers"] = []any{map[string]any{"id": "start", "unlocks": []any{"charging_purchase"}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatalf("stored v6 city did not decode: %v", err)
	}
	if cfg.SchemaVersion != CitySchemaVersion || cfg.Economy == nil {
		t.Fatalf("migration did not enable explicit economy: %+v", cfg)
	}
	if *cfg.Economy != *defaultEconomyConfig() {
		t.Errorf("economy = %+v, want migration defaults %+v", cfg.Economy, defaultEconomyConfig())
	}
	for id, want := range map[string][2]int{"scooter": {9, 2}, "van": {12, 3}} {
		class := cfg.CarClasses[id]
		if class.WagePerDay != want[0] || class.MaintenancePerDay != want[1] || class.AgingSteps != 5000 {
			t.Errorf("%s cost conversion = %+v", id, class)
		}
	}
	if cfg.Fleet.TowFeePerTile != 7 || cfg.Fleet.TowFeeMin != 30 {
		t.Fatalf("tow settings changed: %+v", cfg.Fleet)
	}
	if !reflect.DeepEqual(cfg.Tiers[0].Unlocks, []string{"charging_purchase", "economy"}) {
		t.Fatalf("legacy costs must stay unlocked: %v", cfg.Tiers[0].Unlocks)
	}
	migrated, from, err := MigrateCityJSON(raw)
	if err != nil || from != 6 {
		t.Fatalf("migration source %d: %v", from, err)
	}
	for _, key := range []string{"upkeep_interval_ticks", "default_upkeep_per_interval", "upkeep_box_divisor", "upkeep_per_box_per_interval", "upkeep_per_interval"} {
		if strings.Contains(string(migrated), `"`+key+`"`) {
			t.Errorf("legacy key %s survived migration", key)
		}
	}
	again, from, err := MigrateCityJSON(migrated)
	if err != nil || from != CitySchemaVersion || string(again) != string(migrated) {
		t.Fatal("economy migration output is not stable")
	}
}

func TestMigrateV6DisabledFleetKeepsEconomyAbsent(t *testing.T) {
	doc := currentCityDocument(t)
	doc["schema_version"] = 6
	doc["fleet"] = map[string]any{
		"upkeep_interval_ticks": 0, "default_upkeep_per_interval": 1,
		"upkeep_box_divisor": 4, "upkeep_per_box_per_interval": 1,
		"tow_fee_per_tile": 2, "tow_fee_min": 25,
	}
	doc["car_classes"] = map[string]any{
		"scooter": map[string]any{"capacity": 4, "max_battery": 24, "step_cost": 1, "upkeep_per_interval": 7},
	}
	doc["tiers"] = []any{map[string]any{"id": "start", "unlocks": []any{"charging_purchase"}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Economy != nil || !reflect.DeepEqual(cfg.Tiers[0].Unlocks, []string{"charging_purchase"}) {
		t.Fatalf("disabled costs became enabled: economy %+v, unlocks %v", cfg.Economy, cfg.Tiers[0].Unlocks)
	}
	class := cfg.CarClasses["scooter"]
	if class.WagePerDay != 0 || class.MaintenancePerDay != 0 || class.AgingSteps != 0 {
		t.Fatalf("disabled legacy costs acquired class defaults: %+v", class)
	}
}

func TestMigrateV6PreservesAuthoredEconomy(t *testing.T) {
	doc := currentCityDocument(t)
	doc["schema_version"] = 6
	doc["fleet"] = map[string]any{"upkeep_interval_ticks": 120, "tow_fee_per_tile": 2, "tow_fee_min": 25}
	authored := &EconomyConfig{
		ParkedWageShare: 0, DepotRentPerMonth: 83, ChargerRentPerMonth: 17,
		ResaleShare: 0.6, ResaleFloor: 0.3, ResaleLifeFactor: 8, BillingDayTicks: 60,
	}
	doc["economy"] = authored
	doc["car_classes"] = map[string]any{
		"van": map[string]any{
			"capacity": 24, "max_battery": 36, "step_cost": 1,
			"wage_per_day": 0, "maintenance_per_day": 7, "aging_steps": 9000,
			"upkeep_per_interval": 99,
		},
	}
	doc["tiers"] = []any{map[string]any{"id": "start", "unlocks": []any{"economy"}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Economy == nil || *cfg.Economy != *authored {
		t.Fatalf("authored economy was retuned: %+v", cfg.Economy)
	}
	class := cfg.CarClasses["van"]
	if class.WagePerDay != 0 || class.MaintenancePerDay != 7 || class.AgingSteps != 9000 {
		t.Fatalf("authored class was retuned: %+v", class)
	}
	if !reflect.DeepEqual(cfg.Tiers[0].Unlocks, []string{"economy"}) {
		t.Fatalf("migration duplicated an unlock: %v", cfg.Tiers[0].Unlocks)
	}
}

func TestMigrateV6RejectsInvalidLegacyCostNumbers(t *testing.T) {
	for _, field := range []string{"upkeep_interval_ticks", "upkeep_box_divisor", "upkeep_per_box_per_interval"} {
		doc := map[string]any{
			"schema_version": 6,
			"fleet": map[string]any{
				"upkeep_interval_ticks": 120, "upkeep_box_divisor": 4,
				"upkeep_per_box_per_interval": 1,
			},
		}
		doc["fleet"].(map[string]any)[field] = "invalid"
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := MigrateCityJSON(raw); err == nil || !strings.Contains(err.Error(), "fleet."+field) {
			t.Errorf("want fleet.%s error, got %v", field, err)
		}
	}
}

func legacyShippedQuantityBands(first, middle, last float64) []map[string]any {
	return []map[string]any{
		{"min_size": 1, "max_size": 3, "from_progress": 0, "weight": 40},
		{"min_size": 5, "max_size": 10, "from_progress": first, "weight": 35},
		{"min_size": 13, "max_size": 24, "from_progress": middle, "weight": 25},
		{"min_size": 30, "max_size": 40, "from_progress": last, "weight": 30},
	}
}

func TestDecodeV7QuantityBandsMigratesKindsAndPreservesEconomy(t *testing.T) {
	for _, name := range []string{"city", "saopaulo", "saopaulo2"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(fixtureMapPath(t, name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			want, err := DecodeCityConfig(raw)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			doc["schema_version"] = 7
			delete(doc, "order_kinds")
			first, middle, last, span := 0.18, 0.35, 0.72, 6.0
			if name == "city" {
				first, middle, last = 0.175, 0.3, 0.7
			}
			if name == "saopaulo2" {
				span = 2
			}
			doc["orders"].(map[string]any)["quantity_bands"] = legacyShippedQuantityBands(first, middle, last)
			doc["pressure"].(map[string]any)["bands_full_p"] = span
			tiers := doc["tiers"].([]any)
			tiers[1].(map[string]any)["unlocks"] = []any{}
			old, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			got, err := DecodeCityConfig(old)
			if err != nil {
				t.Fatalf("stored v7 city: %v", err)
			}
			standard, bulk := got.OrderKinds["standard"], got.OrderKinds["bulk"]
			if standard.MinSize != 1 || standard.MaxSize != 3 || standard.Weight.At(0) != 40 ||
				bulk.Mechanic != "bulk" || bulk.MinSize != 5 || bulk.MaxSize != 40 || bulk.SizeByP == nil {
				t.Fatalf("migrated mix = %+v", got.OrderKinds)
			}
			for _, point := range []struct{ p, weight, upper float64 }{
				{0, 0, 10}, {first * span, 0, 10}, {last * span, 90, 34.44444444444444},
			} {
				if math.Abs(bulk.Weight.At(point.p)-point.weight) > 1e-9 || math.Abs(bulk.SizeByP.At(point.p)-point.upper) > 1e-9 {
					t.Errorf("mix at P=%g: weight=%g upper=%g", point.p, bulk.Weight.At(point.p), bulk.SizeByP.At(point.p))
				}
			}
			if !reflect.DeepEqual(got.Economy, want.Economy) || !reflect.DeepEqual(got.Tiers[0], want.Tiers[0]) ||
				!reflect.DeepEqual(got.Tiers[1].Unlocks, []string{"bulk"}) || got.Credit != nil || got.Automation != nil || got.Procedural != nil {
				t.Fatal("migration changed opening economy, bulk tier, or enabled an unrelated mechanic")
			}
			migrated, _, err := MigrateCityJSON(old)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(migrated), "quantity_bands") || strings.Contains(string(migrated), "bands_full_p") {
				t.Fatal("retired distribution knobs survived")
			}
		})
	}
}

func TestDecodeV7MissingKindBaselineAndAuthoredKinds(t *testing.T) {
	doc := currentCityDocument(t)
	doc["schema_version"] = 7
	delete(doc, "order_kinds")
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	standard := cfg.OrderKinds["standard"]
	if len(cfg.OrderKinds) != 1 || standard.MinSize != 1 || standard.MaxSize != 1 ||
		standard.Weight.At(100) != 1 || standard.PayMult != 1 || standard.DeadlineMult != 1 {
		t.Fatalf("legacy single-box baseline = %+v", cfg.OrderKinds)
	}
	doc = currentCityDocument(t)
	doc["schema_version"] = 7
	before, _ := json.Marshal(doc["order_kinds"])
	doc["orders"].(map[string]any)["quantity_bands"] = "superseded"
	doc["pressure"].(map[string]any)["bands_full_p"] = "superseded"
	raw, _ = json.Marshal(doc)
	out, _, err := MigrateCityJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	var migrated map[string]json.RawMessage
	if err := json.Unmarshal(out, &migrated); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, migrated["order_kinds"]) {
		t.Fatalf("authored kinds replaced: %s", migrated["order_kinds"])
	}
}

func TestMigrateV7RejectsMalformedQuantityBands(t *testing.T) {
	for _, bands := range []string{
		`"bad"`, `[{"min_size":0,"max_size":3,"weight":40}]`,
		`[{"min_size":5,"max_size":3,"weight":40}]`,
		`[{"min_size":1,"max_size":3,"weight":0}]`,
		`[{"min_size":1,"max_size":3,"weight":40,"from_progress":2}]`,
		`[{"min_size":1,"max_size":3,"weight":40,"early_weight":-1}]`,
		`[{"min_size":1,"max_size":3,"weight":40,"typo":1}]`,
	} {
		raw := []byte(`{"schema_version":7,"orders":{"quantity_bands":` + bands + `}}`)
		if _, _, err := MigrateCityJSON(raw); err == nil || !strings.Contains(err.Error(), "orders.quantity_bands") {
			t.Errorf("accepted %s: %v", bands, err)
		}
	}
}

func TestMigrateV8SpecializedKindKnobs(t *testing.T) {
	raw := []byte(`{"schema_version":8,"order_kinds":{"express":{"late_penalty_extra":7},"vip":{},"cold":{},"scheduled":{},"batch":{},"standard":{}}}`)
	migrated, from, err := MigrateCityJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OrderKinds map[OrderKind]OrderKindConfig `json:"order_kinds"`
	}
	if err := json.Unmarshal(migrated, &doc); err != nil {
		t.Fatal(err)
	}
	if from != 8 || doc.OrderKinds[KindExpress].LatePenaltyExtra != 7 ||
		doc.OrderKinds[KindVIP].MaxOpen != 1 || doc.OrderKinds[KindVIP].MinSatisfaction != 80 ||
		doc.OrderKinds[KindCold].MaxCargoTicks != 25 || doc.OrderKinds[KindScheduled].LeadMax != 180 ||
		doc.OrderKinds[KindBatch].DropsMin != 3 || doc.OrderKinds[KindBatch].BonusShare != 0.3 {
		t.Fatalf("migrated specialized rules = %+v", doc.OrderKinds)
	}
	if _, invented := doc.OrderKinds[KindBulk]; invented {
		t.Fatal("migration enabled an absent kind")
	}
}

func TestDecodeV9MigratesChargerCatalogueWithoutEnablingInfrastructure(t *testing.T) {
	for _, price := range []int{0, 275} {
		doc := featureDocument(t)
		doc["schema_version"] = 9
		delete(doc, "infrastructure")
		charging := doc["charging"].(map[string]any)
		charging["charger_purchase_price"] = price
		charging["max_purchased_chargers"] = 3
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := DecodeCityConfig(raw)
		if err != nil {
			t.Fatalf("legacy charger city: %v", err)
		}
		if cfg.Infrastructure == nil || cfg.Infrastructure.Enabled ||
			cfg.Infrastructure.Prices.Charger != price {
			t.Fatalf("legacy charger purchase changed: %+v", cfg.Infrastructure)
		}
		migrated, _, err := MigrateCityJSON(raw)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(migrated, []byte("charger_purchase_price")) || bytes.Contains(migrated, []byte("max_purchased_chargers")) {
			t.Fatal("retired charging purchase knobs survived migration")
		}
		if cfg.Contracts != nil || cfg.Disruptions != nil {
			t.Fatal("migration enabled an unrelated mechanic")
		}
	}
}

func TestDecodeV10MigratesOnlyEnabledStreetWorks(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		doc := featureDocument(t)
		doc["schema_version"] = 10
		doc["closures"] = map[string]any{
			"enabled": enabled, "from_tier": 2, "every_ticks": 40,
			"duration_ticks": 12, "max_concurrent": 2, "segment_tiles": 3,
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := DecodeCityConfig(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !enabled {
			if cfg.Disruptions != nil {
				t.Fatal("quiet legacy city acquired disruptions")
			}
			continue
		}
		d := cfg.Disruptions
		if d == nil || d.Closure == nil || d.WindowTicks != 40 || d.AnnounceLeadTicks != 0 ||
			d.Closure.FromTier != 2 || d.Closure.DurationMin != 12 || d.Closure.DurationMax != 12 ||
			d.Closure.MaxConcurrent != 2 || d.Closure.SegmentTiles != 3 ||
			d.Storm != nil || d.Outage != nil || d.Festival != nil || d.Strike != nil {
			t.Fatalf("legacy street works changed: %+v", d)
		}
		unlocked := false
		for _, mechanic := range cfg.Tiers[0].Unlocks {
			unlocked = unlocked || mechanic == string(MechDisruptions)
		}
		if !unlocked || cfg.Pressure.Curves.DisruptionRate.At(0) != 1 || cfg.Pressure.Curves.DisruptionRate.At(100) != 1 {
			t.Fatal("legacy closure cadence or tier gate was lost")
		}
	}
}

// A v12 city still carries the retired dispatcher knobs and mechanic. The
// automation block is decoded strictly, so the migration must remove them or
// every stored custom city stops loading.
func TestDecodeV12DropsRetiredDispatcherKnobs(t *testing.T) {
	doc := featureDocument(t)
	doc["schema_version"] = 12
	automation := doc["automation"].(map[string]any)
	automation["max_rules"], automation["dispatcher_price"], automation["dispatcher_per_day"] = 12, 2500, 25
	doc["tiers"] = []any{
		map[string]any{"id": "t0", "unlocks": []any{"dispatcher", "route_planner"}},
		map[string]any{"id": "t1", "unlocks": []any{"dispatcher"}},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatalf("v12 city with dispatcher knobs failed to decode: %v", err)
	}
	if cfg.Automation == nil {
		t.Fatal("automation block lost")
	}
	for _, tier := range cfg.Tiers {
		for _, mechanic := range tier.Unlocks {
			if Mechanic(mechanic) == "dispatcher" {
				t.Errorf("tier %q still unlocks the retired dispatcher", tier.ID)
			}
		}
		if tier.ID == "t0" && !slices.Contains(tier.Unlocks, string(MechRoutePlanner)) {
			t.Errorf("tier 0 lost its route planner: %v", tier.Unlocks)
		}
	}
	// Removing an emptied unlock list would break the ladder validator, so an
	// emptied tier must still carry a present (possibly empty) list.
	if cfg.Tiers[1].Unlocks == nil {
		t.Error("emptied unlock list was dropped instead of kept as []")
	}
	migrated, from, err := MigrateCityJSON(raw)
	if err != nil || from != 12 {
		t.Fatalf("migrate from v%d: %v", from, err)
	}
	if bytes.Contains(migrated, []byte("max_rules")) || bytes.Contains(migrated, []byte("dispatcher")) {
		t.Fatalf("migrated document still carries dispatcher keys: %s", migrated)
	}
}

// A city stored before the ladder was mandatory gains a tier 0 that unlocks
// exactly what its config blocks enabled, so an old custom city keeps every
// capability it had and gains none it did not author.
func TestDecodeV11GivesTierlessCityItsLadder(t *testing.T) {
	doc := featureDocument(t)
	doc["schema_version"] = 11
	delete(doc, "tiers")
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatalf("tierless city failed to decode: %v", err)
	}
	if len(cfg.Tiers) != 1 {
		t.Fatalf("tiers = %+v, want a single injected tier 0", cfg.Tiers)
	}
	tier := cfg.Tiers[0]
	if tier.ID != "t00_start" || tier.Requires != (TierRequires{}) {
		t.Fatalf("injected tier = %+v, want an unconditional tier 0", tier)
	}
	got := map[Mechanic]bool{}
	for _, mechanic := range tier.Unlocks {
		got[Mechanic(mechanic)] = true
	}
	// featureConfig authors credit, automation, procedural and a bulk kind, so
	// those and the always-on pair unlock; the blocks it omits do not.
	for _, want := range []Mechanic{MechChargingPurchase, MechDecline, MechCredit, MechRoutePlanner, MechProcedural, MechBulk} {
		if !got[want] {
			t.Errorf("tier 0 does not unlock %q: %v", want, tier.Unlocks)
		}
	}
	for _, unwanted := range []Mechanic{MechInfrastructure, MechContracts, MechDisruptions, MechTransfer, MechSatisfaction} {
		if got[unwanted] {
			t.Errorf("tier 0 invented the %q unlock: %v", unwanted, tier.Unlocks)
		}
	}
	// Re-encoding stamps the new version, so the upgrade happens once.
	migrated, from, err := MigrateCityJSON(raw)
	if err != nil || from != 11 {
		t.Fatalf("migrate from v%d: %v", from, err)
	}
	again, _, err := MigrateCityJSON(migrated)
	if err != nil || !bytes.Equal(again, migrated) {
		t.Fatalf("migrated city is not stable: %v", err)
	}
}

// v13 -> v14 prices the autopilot licence, because automation is decoded
// strictly and the document would otherwise stop loading.
func TestMigrateAddsAutopilotLicencePrice(t *testing.T) {
	in := []byte(`{"schema_version":13,"automation":{"route_planner_price":800,"route_planner_per_day":8,"recharge_to":0.9,"idle_return_depot":true,"charge_margin":3}}`)
	out, from, err := MigrateCityJSON(in)
	if err != nil || from != 13 {
		t.Fatalf("migrate: from=%d err=%v", from, err)
	}
	var doc struct {
		Automation AutomationConfig `json:"automation"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	a := doc.Automation
	if a.AutopilotPrice != 1200 || a.AutopilotPerDay != 12 || a.RoutePlannerPrice != 800 || len(a.missing) != 0 {
		t.Fatalf("automation = %+v", a)
	}
}

// v14 -> v15 removes the charger cap: infrastructure is decoded strictly, so a
// document that still carries limits.chargers would stop loading. A city that
// set the cap to 0 had disabled charger purchases, which the mechanic unlock
// now has to express.
func TestMigrateDropsChargerLimit(t *testing.T) {
	capped := []byte(`{"schema_version":14,"infrastructure":{"enabled":true,"limits":{"chargers":6,"hub_levels":3}}}`)
	out, from, err := MigrateCityJSON(capped)
	if err != nil || from != 14 {
		t.Fatalf("migrate: from=%d err=%v", from, err)
	}
	if strings.Contains(string(out), `"chargers"`) || !strings.Contains(string(out), `"hub_levels":3`) {
		t.Fatalf("limits after migration: %s", out)
	}
	disabled := []byte(`{"schema_version":14,"infrastructure":{"limits":{"chargers":0,"hub_levels":3}},"tiers":[{"id":"t0","unlocks":["economy","charging_purchase","bulk"]}]}`)
	out, _, err = MigrateCityJSON(disabled)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "charging_purchase") || !strings.Contains(string(out), `"bulk"`) {
		t.Fatalf("a city that disabled charger purchases still unlocks them: %s", out)
	}
}

// v15 -> v16 removes paid tiers: tiers apply themselves for free, so the
// licence price, council grace and forced-fee share are gone from every tier
// and from the procedural block. Both structs decode strictly, so a document
// still carrying them would stop loading.
func TestMigrateDropsTierPricing(t *testing.T) {
	doc := []byte(`{"schema_version":15,"tiers":[
		{"id":"t0","license_price":0,"council_grace_ticks":0,"forced_fee_share":0.5,"unlocks":["economy"]},
		{"id":"t1","license_price":15000,"council_grace_ticks":2400,"forced_fee_share":0.5,"requires":{"min_tick":1900}}
	],"procedural":{"chunk_size":11,"chunks_per_tier":1,"license_base":1200,"license_growth":2.5,
		"min_ticks_in_tier":1500,"council_grace_ticks":1500,"forced_fee_share":0.5,
		"customers":{"min":1,"max":2,"interval_min":45,"interval_max":80,"jitter":15},
		"kitchens":{"min":1,"max":2,"menu_min":1,"menu_max":2},
		"chargers":{"min":1,"max":1},"water_from_tier":15,"max_attempts":8}}`)
	out, from, err := MigrateCityJSON(doc)
	if err != nil || from != 15 {
		t.Fatalf("migrate: from=%d err=%v", from, err)
	}
	for _, gone := range []string{"license_price", "council_grace_ticks", "forced_fee_share", "license_base", "license_growth"} {
		if strings.Contains(string(out), gone) {
			t.Errorf("%q survived the migration:\n%s", gone, out)
		}
	}
	if !strings.Contains(string(out), `"min_tick":1900`) || !strings.Contains(string(out), `"min_ticks_in_tier":1500`) {
		t.Errorf("the retained requirements were dropped:\n%s", out)
	}
}

// A v15 city document is decoded by the strict decoder after migration: the
// whole point of dropping the keys is that their absence is now the shape.
// The document is a shipped map rewound to v15 with the old pricing keys put
// back, so it exercises the real config surface rather than a toy subset.
func TestDecodeV15CityWithPricesLoads(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "maps", "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["schema_version"] = json.Number("15")
	tiers, _ := doc["tiers"].([]any)
	for _, raw := range tiers {
		tier, _ := raw.(map[string]any)
		tier["license_price"] = json.Number("1500")
		tier["council_grace_ticks"] = json.Number("2400")
		tier["forced_fee_share"] = json.Number("0.5")
	}
	procedural, _ := doc["procedural"].(map[string]any)
	if procedural != nil {
		procedural["license_base"] = json.Number("1200")
		procedural["license_growth"] = json.Number("2.5")
		procedural["council_grace_ticks"] = json.Number("1500")
		procedural["forced_fee_share"] = json.Number("0.5")
	}
	v15, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(v15)
	if err != nil {
		t.Fatalf("a v15 document must migrate and load: %v", err)
	}
	if len(cfg.Tiers) < 2 || cfg.Tiers[1].ID == "" {
		t.Fatalf("tiers = %+v", cfg.Tiers)
	}
}
