package engine

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func featureConfig() *CityConfig {
	cfg := minimalCityConfig()
	cfg.SchemaVersion = CitySchemaVersion
	cfg.Items = map[string]string{"pizza": "Pizza", "sushi": "Sushi"}
	cfg.Credit = &CreditConfig{CreditBase: 500, CreditPerTier: 250, InterestRate: 0.05}
	cfg.Automation = &AutomationConfig{RoutePlannerPrice: 500, RechargeTo: 0.9, ChargeMargin: 3}
	cfg.Tiers = []TierConfig{{ID: "start"}}
	cfg.Procedural = &ProceduralConfig{
		ChunkSize: 11, ChunksPerTier: 1, LicenseBase: 4000, LicenseGrowth: 1.35,
		MinTicksInTier: 2400, CouncilGraceTicks: 4800, ForcedFeeShare: 0.5,
		Customers: ProceduralCustomersConfig{Min: 3, Max: 6, IntervalMin: 45, IntervalMax: 80, Jitter: 15},
		Kitchens:  ProceduralKitchensConfig{Min: 1, Max: 2, MenuMin: 1, MenuMax: 2},
		Chargers:  ProceduralChargersConfig{Min: 0, Max: 1}, WaterFromTier: 15, MaxAttempts: 8,
	}
	cfg.OrderKinds["bulk"] = OrderKindConfig{
		Mechanic: "bulk", Weight: Curve{PerP: 1, Max: 6}, MinSize: 5, MaxSize: 40,
		SizeByP: &Curve{Base: 8, PerP: 4, Min: 8, Max: 40}, DeadlineMult: 1.3, PayMult: 1,
	}
	return cfg
}

func featureDocument(t *testing.T) map[string]any {
	t.Helper()
	raw, err := json.Marshal(featureConfig())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func configFieldParent(doc map[string]any, path string) (map[string]any, string) {
	parts := strings.Split(path, ".")
	for _, part := range parts[:len(parts)-1] {
		doc = doc[part].(map[string]any)
	}
	return doc, parts[len(parts)-1]
}

func decodeFeatureDocument(t *testing.T, doc map[string]any) (*CityConfig, error) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return DecodeCityConfig(raw)
}

func TestDecodeFeatureConfigExplicitAndOptional(t *testing.T) {
	doc := featureDocument(t)
	cfg, err := decodeFeatureDocument(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Credit.CreditBase != 500 || cfg.Automation.RechargeTo != 0.9 || cfg.Procedural.Customers.IntervalMax != 80 || cfg.OrderKinds["bulk"].SizeByP.At(2) != 16 {
		t.Fatalf("authored config changed: %+v", cfg)
	}
	for _, block := range []string{"credit", "automation", "procedural"} {
		delete(doc, block)
	}
	cfg, err = decodeFeatureDocument(t, doc)
	if err != nil || cfg.Credit != nil || cfg.Automation != nil || cfg.Procedural != nil {
		t.Fatalf("optional blocks became enabled: %+v, %v", cfg, err)
	}
	zero := featureConfig()
	zero.Credit = &CreditConfig{}
	zero.Automation = &AutomationConfig{RechargeTo: 0.9}
	zero.Procedural.LicenseBase = 0
	zero.Procedural.CouncilGraceTicks = 0
	zero.Procedural.ForcedFeeShare = 0
	zero.Procedural.Customers.Min = 0
	zero.Procedural.Customers.Max = 0
	zero.Procedural.Customers.Jitter = 0
	zero.Procedural.Chargers = ProceduralChargersConfig{}
	zero.Procedural.WaterFromTier = 0
	zero.Procedural.MaxAttempts = 0
	raw, err := json.Marshal(zero)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Credit.CreditBase != 0 || cfg.Credit.InterestRate != 0 || cfg.Automation.RoutePlannerPrice != 0 || cfg.Automation.IdleReturnDepot || cfg.Procedural.MaxAttempts != 0 {
		t.Fatal("explicit zero knobs acquired defaults")
	}
}

func TestDecodeFeatureConfigRequiresEveryAuthoredKnob(t *testing.T) {
	for _, path := range []string{
		"credit.credit_base", "credit.credit_per_tier", "credit.interest_rate",
		"automation.route_planner_price", "automation.route_planner_per_day", "automation.recharge_to", "automation.idle_return_depot", "automation.charge_margin",
		"procedural.chunk_size", "procedural.chunks_per_tier", "procedural.license_base", "procedural.license_growth", "procedural.min_ticks_in_tier", "procedural.council_grace_ticks", "procedural.forced_fee_share",
		"procedural.customers", "procedural.kitchens", "procedural.chargers", "procedural.water_from_tier", "procedural.max_attempts",
		"procedural.customers.min", "procedural.customers.max", "procedural.customers.interval_min", "procedural.customers.interval_max", "procedural.customers.jitter",
		"procedural.kitchens.min", "procedural.kitchens.max", "procedural.kitchens.menu_min", "procedural.kitchens.menu_max", "procedural.chargers.min", "procedural.chargers.max",
		"order_kinds.standard", "order_kinds.standard.weight", "order_kinds.standard.weight.base", "order_kinds.standard.weight.per_p", "order_kinds.standard.weight.min", "order_kinds.standard.weight.max",
		"order_kinds.standard.min_size", "order_kinds.standard.max_size", "order_kinds.standard.deadline_mult", "order_kinds.standard.pay_mult",
		"order_kinds.bulk.mechanic", "order_kinds.bulk.size_by_p.base", "order_kinds.bulk.size_by_p.per_p", "order_kinds.bulk.size_by_p.min", "order_kinds.bulk.size_by_p.max",
	} {
		t.Run(path, func(t *testing.T) {
			for _, null := range []bool{false, true} {
				doc := featureDocument(t)
				parent, key := configFieldParent(doc, path)
				if null {
					parent[key] = nil
				} else {
					delete(parent, key)
				}
				if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "suggested") {
					t.Errorf("missing/null %s accepted or poorly diagnosed: %v", path, err)
				}
			}
		})
	}
}

func TestDecodeFeatureConfigStrictNestedKeys(t *testing.T) {
	for _, path := range []string{"credit", "automation", "procedural", "procedural.customers", "procedural.kitchens", "procedural.chargers", "order_kinds.standard", "order_kinds.bulk.weight", "order_kinds.bulk.size_by_p"} {
		doc := featureDocument(t)
		parent, key := configFieldParent(doc, path)
		parent[key].(map[string]any)["typo"] = 1
		if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), "typo") {
			t.Errorf("%s accepted unknown key: %v", path, err)
		}
	}
	for _, path := range []string{"orders.quantity_bands", "pressure.bands_full_p"} {
		doc := featureDocument(t)
		parent, key := configFieldParent(doc, path)
		parent[key] = 1
		if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("current city accepted retired %s: %v", path, err)
		}
	}
}

func TestValidateFeatureConfigRanges(t *testing.T) {
	for _, tc := range []struct {
		path   string
		change func(*CityConfig)
	}{
		{"credit.credit_base", func(c *CityConfig) { c.Credit.CreditBase = -1 }},
		{"credit.credit_per_tier", func(c *CityConfig) { c.Credit.CreditPerTier = -1 }},
		{"credit.interest_rate", func(c *CityConfig) { c.Credit.InterestRate = 1.1 }},
		{"automation.route_planner_price", func(c *CityConfig) { c.Automation.RoutePlannerPrice = -1 }},
		{"automation.route_planner_per_day", func(c *CityConfig) { c.Automation.RoutePlannerPerDay = -1 }},
		{"automation.recharge_to", func(c *CityConfig) { c.Automation.RechargeTo = 0 }},
		{"automation.recharge_to", func(c *CityConfig) { c.Automation.RechargeTo = 1.1 }},
		{"automation.charge_margin", func(c *CityConfig) { c.Automation.ChargeMargin = -1 }},
		{"procedural", func(c *CityConfig) { c.Tiers = nil }},
		{"procedural.chunk_size", func(c *CityConfig) { c.Procedural.ChunkSize = 3 }},
		{"procedural.chunk_size", func(c *CityConfig) { c.Procedural.ChunkSize = MaxDimension + 1 }},
		{"procedural.chunks_per_tier", func(c *CityConfig) { c.Procedural.ChunksPerTier = 0 }},
		{"procedural.license_base", func(c *CityConfig) { c.Procedural.LicenseBase = -1 }},
		{"procedural.license_growth", func(c *CityConfig) { c.Procedural.LicenseGrowth = 0.9 }},
		{"procedural.min_ticks_in_tier", func(c *CityConfig) { c.Procedural.MinTicksInTier = 0 }},
		{"procedural.council_grace_ticks", func(c *CityConfig) { c.Procedural.CouncilGraceTicks = -1 }},
		{"procedural.forced_fee_share", func(c *CityConfig) { c.Procedural.ForcedFeeShare = 1.1 }},
		{"procedural.customers.min", func(c *CityConfig) { c.Procedural.Customers.Min = -1 }},
		{"procedural.customers.max", func(c *CityConfig) { c.Procedural.Customers.Max = 2 }},
		{"procedural.customers.interval_min", func(c *CityConfig) { c.Procedural.Customers.IntervalMin = 0 }},
		{"procedural.customers.interval_max", func(c *CityConfig) { c.Procedural.Customers.IntervalMax = 44 }},
		{"procedural.customers.jitter", func(c *CityConfig) { c.Procedural.Customers.Jitter = 45 }},
		{"procedural.kitchens.min", func(c *CityConfig) { c.Procedural.Kitchens.Min = 0 }},
		{"procedural.kitchens.max", func(c *CityConfig) { c.Procedural.Kitchens.Max = 0 }},
		{"procedural.kitchens.menu_min", func(c *CityConfig) { c.Procedural.Kitchens.MenuMin = 0 }},
		{"procedural.kitchens.menu_max", func(c *CityConfig) { c.Procedural.Kitchens.MenuMax = 3 }},
		{"procedural.chargers.min", func(c *CityConfig) { c.Procedural.Chargers.Min = -1 }},
		{"procedural.chargers.max", func(c *CityConfig) { c.Procedural.Chargers.Min = 2 }},
		{"procedural.chargers.max", func(c *CityConfig) { c.Procedural.Chargers.Max = 1000 }},
		{"procedural.customers.max", func(c *CityConfig) { c.Procedural.Customers.Max = 1000 }},
		{"procedural.water_from_tier", func(c *CityConfig) { c.Procedural.WaterFromTier = -1 }},
		{"procedural.max_attempts", func(c *CityConfig) { c.Procedural.MaxAttempts = -1 }},
	} {
		cfg := featureConfig()
		tc.change(cfg)
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.path) || !strings.Contains(err.Error(), "suggested") {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
}

func TestValidateFeatureConfigFiniteFloats(t *testing.T) {
	for _, tc := range []struct {
		path string
		set  func(*CityConfig, float64)
	}{
		{"credit.interest_rate", func(c *CityConfig, v float64) { c.Credit.InterestRate = v }},
		{"automation.recharge_to", func(c *CityConfig, v float64) { c.Automation.RechargeTo = v }},
		{"procedural.license_growth", func(c *CityConfig, v float64) { c.Procedural.LicenseGrowth = v }},
		{"procedural.forced_fee_share", func(c *CityConfig, v float64) { c.Procedural.ForcedFeeShare = v }},
	} {
		for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			cfg := featureConfig()
			tc.set(cfg, v)
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.path) {
				t.Errorf("%s=%g: %v", tc.path, v, err)
			}
		}
	}
}

func TestAutomationFeeRequiresAnUnlockedBillingClock(t *testing.T) {
	cfg := featureConfig()
	cfg.Automation.RoutePlannerPerDay = 10
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "automation.route_planner_per_day") {
		t.Fatalf("fee without billing clock accepted: %v", err)
	}
	cfg.Calendar = &CalendarConfig{DayTicks: 120, DemandCurve: [][2]float64{{0, 1}, {1, 1}}}
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "economy.billing_day_ticks") {
		t.Fatalf("locked calendar accepted as billing clock: %v", err)
	}
	cfg.Tiers[0].Unlocks = []string{"calendar"}
	if err := cfg.validate(); err != nil {
		t.Fatalf("unlocked calendar not usable: %v", err)
	}
	cfg.Tiers[0].Unlocks = nil
	cfg.Economy = defaultEconomyConfig()
	if err := cfg.validate(); err != nil {
		t.Fatalf("authored economy billing fallback not usable: %v", err)
	}
}

func TestValidateOrderKindConfig(t *testing.T) {
	for _, tc := range []struct {
		path   string
		change func(*OrderKindConfig)
	}{
		{"mechanic", func(k *OrderKindConfig) { k.Mechanic = "express" }},
		{"weight.min", func(k *OrderKindConfig) { k.Weight.Min = -1 }},
		{"weight.min", func(k *OrderKindConfig) { k.Weight.Min = k.Weight.Max + 1 }},
		{"min_size", func(k *OrderKindConfig) { k.MinSize = 0 }},
		{"max_size", func(k *OrderKindConfig) { k.MaxSize = 4 }},
		{"size_by_p", func(k *OrderKindConfig) { k.SizeByP.Min = 4 }},
		{"size_by_p", func(k *OrderKindConfig) { k.SizeByP.Max = 41 }},
		{"deadline_mult", func(k *OrderKindConfig) { k.DeadlineMult = 0 }},
		{"pay_mult", func(k *OrderKindConfig) { k.PayMult = -1 }},
		{"min_district_rate", func(k *OrderKindConfig) { k.MinDistrictRate = 1.1 }},
		{"min_satisfaction", func(k *OrderKindConfig) { k.MinSatisfaction = 101 }},
	} {
		cfg := featureConfig()
		kind := cfg.OrderKinds["bulk"]
		tc.change(&kind)
		cfg.OrderKinds["bulk"] = kind
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "order_kinds.bulk."+tc.path) || !strings.Contains(err.Error(), "suggested") {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
	for _, path := range []string{"weight.base", "weight.per_p", "weight.min", "weight.max", "size_by_p.base", "size_by_p.per_p", "size_by_p.min", "size_by_p.max", "deadline_mult", "pay_mult", "min_district_rate", "min_satisfaction"} {
		for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			cfg := featureConfig()
			k := cfg.OrderKinds["bulk"]
			fields := map[string]*float64{
				"weight.base": &k.Weight.Base, "weight.per_p": &k.Weight.PerP, "weight.min": &k.Weight.Min, "weight.max": &k.Weight.Max,
				"size_by_p.base": &k.SizeByP.Base, "size_by_p.per_p": &k.SizeByP.PerP, "size_by_p.min": &k.SizeByP.Min, "size_by_p.max": &k.SizeByP.Max,
				"deadline_mult": &k.DeadlineMult, "pay_mult": &k.PayMult, "min_district_rate": &k.MinDistrictRate, "min_satisfaction": &k.MinSatisfaction,
			}
			*fields[path] = v
			cfg.OrderKinds["bulk"] = k
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "order_kinds.bulk."+path) {
				t.Errorf("%s=%g: %v", path, v, err)
			}
		}
	}
	cfg := featureConfig()
	cfg.OrderKinds["unknown"] = cfg.OrderKinds["standard"]
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "order_kinds.unknown") {
		t.Fatalf("unknown kind accepted: %v", err)
	}
	for kind, mechanic := range map[OrderKind]Mechanic{"express": "express", "cold": "cold_chain", "scheduled": "scheduled", "batch": "batch", "vip": "vip"} {
		cfg := featureConfig()
		k := cfg.OrderKinds["standard"]
		k.Mechanic = mechanic
		k.MaxCargoTicks = 25
		k.LeadMin, k.LeadMax, k.WindowTicks = 60, 180, 60
		k.DropsMin, k.DropsMax = 3, 5
		k.MaxOpen = 1
		cfg.OrderKinds[kind] = k
		if err := cfg.validate(); err != nil {
			t.Errorf("configured kind %s rejected: %v", kind, err)
		}
	}
}

func TestAuthoredGridGrowthBoundsValidateBeforeAllocation(t *testing.T) {
	for _, dimension := range []string{"width", "height"} {
		for _, value := range []int{0, MinDimension - 1, MaxDimension + 1, int(^uint(0) >> 1)} {
			cfg := minimalCityConfig()
			effect := TierEffect{Type: EffectGrowGrid, Width: 22, Height: 22}
			if dimension == "width" {
				effect.Width = value
			} else {
				effect.Height = value
			}
			cfg.Tiers = []TierConfig{{ID: "start"}, {ID: "grow", Effects: []TierEffect{effect}}}
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "tiers[1].effects[0]."+dimension) || !strings.Contains(err.Error(), "suggested") {
				t.Errorf("%s=%d: %v", dimension, value, err)
			}
		}
	}
}

func TestStandardKindAllowsAuthoredEligibilityAndZeroWeight(t *testing.T) {
	cfg := featureConfig()
	standard := cfg.OrderKinds["standard"]
	standard.Weight = Curve{}
	standard.MinDistrictRate = 0.8
	standard.MinSatisfaction = 75
	cfg.OrderKinds["standard"] = standard
	if err := cfg.validate(); err != nil {
		t.Fatalf("legal authored standard eligibility rejected: %v", err)
	}
	standard.Mechanic = "bulk"
	cfg.OrderKinds["standard"] = standard
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "order_kinds.standard.mechanic") {
		t.Fatalf("standard mechanic must remain empty: %v", err)
	}
}

func TestDispatcherConfigIsOptionalAndRequiresEnabledKnobs(t *testing.T) {
	for _, path := range []string{"automation.dispatcher_price", "automation.dispatcher_per_day"} {
		for _, null := range []bool{false, true} {
			doc := featureDocument(t)
			automation := doc["automation"].(map[string]any)
			automation["max_rules"], automation["dispatcher_price"], automation["dispatcher_per_day"] = 8, 1500, 0
			parent, key := configFieldParent(doc, path)
			if null {
				parent[key] = nil
			} else {
				delete(parent, key)
			}
			if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("enabled dispatcher missing %s: %v", path, err)
			}
		}
	}
	doc := featureDocument(t)
	automation := doc["automation"].(map[string]any)
	automation["max_rules"], automation["dispatcher_price"], automation["dispatcher_per_day"] = 8, 0, 0
	cfg, err := decodeFeatureDocument(t, doc)
	if err != nil || cfg.Automation.MaxRules != 8 || cfg.Automation.DispatcherPrice != 0 {
		t.Fatalf("explicit free dispatcher: %v", err)
	}
	delete(automation, "dispatcher_price")
	delete(automation, "dispatcher_per_day")
	delete(automation, "max_rules")
	if cfg, err = decodeFeatureDocument(t, doc); err != nil || cfg.Automation.MaxRules != 0 {
		t.Fatalf("old route-only config changed: %v", err)
	}
	for _, tc := range []struct {
		path   string
		change func(*AutomationConfig)
	}{
		{"automation.max_rules", func(a *AutomationConfig) { a.MaxRules = -1 }},
		{"automation.dispatcher_price", func(a *AutomationConfig) { a.DispatcherPrice = -1 }},
		{"automation.dispatcher_per_day", func(a *AutomationConfig) { a.DispatcherPerDay = -1 }},
		{"automation.dispatcher_per_day", func(a *AutomationConfig) { a.DispatcherPerDay = 4 }},
	} {
		cfg := featureConfig()
		cfg.Automation.MaxRules = 8
		tc.change(cfg.Automation)
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.path) || !strings.Contains(err.Error(), "suggested") {
			t.Errorf("%s: %v", tc.path, err)
		}
	}
	cfg = featureConfig()
	cfg.Automation.MaxRules, cfg.Automation.DispatcherPerDay = 8, 4
	cfg.Economy = defaultEconomyConfig()
	if err := cfg.validate(); err != nil {
		t.Fatalf("dispatcher fee with billing clock: %v", err)
	}
}

func TestVehicleAccessConfigRejectsUnknownAndRepeatedReferences(t *testing.T) {
	for _, tc := range []struct {
		name  string
		class CarClassConfig
	}{
		{"unknown terrain", CarClassConfig{RestrictedTerrain: []string{"lava"}}},
		{"duplicate terrain", CarClassConfig{RestrictedTerrain: []string{"ground", "ground"}}},
		{"unknown district", CarClassConfig{PeakBannedDistricts: []string{"missing"}}},
		{"duplicate district", CarClassConfig{PeakBannedDistricts: []string{"center", "center"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := featureConfig()
			cfg.Districts = map[string]DistrictConfig{"center": {Rects: [][4]int{{0, 0, 4, 4}}}}
			cfg.CarClasses = map[string]CarClassConfig{"scooter": {Capacity: 4, MaxBattery: 24, StepCost: 1}}
			class := cfg.CarClasses["scooter"]
			class.RestrictedTerrain = tc.class.RestrictedTerrain
			class.PeakBannedDistricts = tc.class.PeakBannedDistricts
			cfg.CarClasses["scooter"] = class
			if err := cfg.validate(); err == nil {
				t.Fatal("invalid vehicle access reference accepted")
			}
		})
	}
}

func TestSpecializedKindExplicitZeroSurvivesCityRoundTrip(t *testing.T) {
	cfg := featureConfig()
	cfg.OrderKinds[KindExpress] = OrderKindConfig{
		Mechanic: MechExpress, Weight: Curve{Base: 1, Min: 1, Max: 1},
		MinSize: 1, MaxSize: 2, DeadlineMult: 0.5, PayMult: 2,
		LatePenaltyExtra: 0, MinDistrictRate: 0,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatalf("serialized custom express city cannot reopen: %v", err)
	}
	if rule := decoded.OrderKinds[KindExpress]; rule.LatePenaltyExtra != 0 || rule.MinDistrictRate != 0 {
		t.Fatalf("authored zero was replaced: %+v", rule)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc["order_kinds"].(map[string]any)["express"].(map[string]any), "late_penalty_extra")
	if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), "late_penalty_extra") {
		t.Fatalf("missing lifecycle knob accepted: %v", err)
	}
}
