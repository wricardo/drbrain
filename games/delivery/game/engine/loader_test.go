package engine

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The byte decoder is what the city catalogue uses for PostgreSQL rows and
// builtin files alike; it must behave exactly like the path loader.
func TestDecodeCityConfigMatchesFileLoad(t *testing.T) {
	path := fixtureCityPath(t)
	fromFile, err := LoadCityConfig(path)
	if err != nil {
		t.Fatalf("load file: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fromBytes, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatalf("decode bytes: %v", err)
	}
	if !reflect.DeepEqual(fromBytes, fromFile) {
		t.Fatal("byte decode and file load disagree")
	}
}

func TestDecodeCityConfigRejectsUnknownFields(t *testing.T) {
	raw := []byte(`{"name":"x","schema_version":3,"width":5,"height":5,"layout":["....."],"legend":{".":"road"},"bogus_knob":1}`)
	_, err := DecodeCityConfig(raw)
	if err == nil {
		t.Fatal("unknown field was accepted")
	}
	if !strings.Contains(err.Error(), "bogus_knob") {
		t.Fatalf("error %q does not name the offending field", err)
	}
}

func TestDecodeCityConfigRejectsMissingKnobs(t *testing.T) {
	// Geography alone must not silently acquire the required pacing settings.
	raw := []byte(`{
		"name":"tiny",
		"schema_version":5,"width":5,"height":5,
		"layout":[".....",".....",".....",".....","....."],
		"legend":{".":"road"}
	}`)
	_, err := DecodeCityConfig(raw)
	if err == nil {
		t.Fatal("missing required knobs were accepted")
	}
}

func TestValidateReportsEveryProblemAtOnce(t *testing.T) {
	cfg := completeConfig(minimalCityConfig())
	cfg.TickMS = 0
	cfg.Orders.LatePayMultiplier = 2
	cfg.Charging.DepotRate = 0
	cfg.CarClasses = map[string]CarClassConfig{
		"scooter": {StepCost: 0},
	}
	err := cfg.validate()
	if err == nil {
		t.Fatal("invalid config accepted")
	}
	for _, want := range []string{
		"tick_ms", "orders.late_pay_multiplier", "charging.depot_rate",
		"car_classes.scooter.capacity", "car_classes.scooter.max_battery",
		"car_classes.scooter.step_cost",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
}

func TestDraftMayOmitRewardPricing(t *testing.T) {
	cfg := completeConfig(minimalCityConfig())
	cfg.Items = map[string]string{"pizza": "Pizza"}
	cfg.Orders.RewardBase = nil

	if err := ValidateCityConfigStructural(cfg); err != nil {
		t.Fatalf("draft with an unpriced item was refused: %v", err)
	}
	err := ValidateCityConfig(cfg)
	if err == nil {
		t.Fatal("publish accepted an item with no reward_base")
	}
	if !strings.Contains(err.Error(), "reward_base.pizza") {
		t.Fatalf("error %q does not name the unpriced item", err)
	}
}

// A draft may be structurally sound while not yet playable: it is missing its
// depot. Structural validation is the save gate; the publish/startup validator
// must still refuse it.
func TestValidationSplitAcceptsNonWinnableDraft(t *testing.T) {
	cfg := minimalCityConfig()
	cfg.Depots = nil

	if err := ValidateCityConfigStructural(cfg); err != nil {
		t.Fatalf("structural validation refused a draft: %v", err)
	}
	if err := ValidateCityConfig(cfg); err == nil {
		t.Fatal("full validation accepted a city with no depot")
	}
}

func TestValidationSplitAcceptsPlayableCity(t *testing.T) {
	cfg := minimalCityConfig()
	if err := ValidateCityConfigStructural(cfg); err != nil {
		t.Fatalf("structural validation: %v", err)
	}
	if err := ValidateCityConfig(cfg); err != nil {
		t.Fatalf("full validation: %v", err)
	}
	city, err := CityFromConfig(cfg)
	if err != nil {
		t.Fatalf("build city: %v", err)
	}
	if city.Name != cfg.Name || len(city.Depots) != 1 {
		t.Fatalf("built city = %+v", city)
	}
}

// minimalCityConfig is a 5x5 city with one depot: the smallest config that
// passes the full validator. It is unrelated to the shipped map on purpose, so
// these tests do not move when the generated city changes.
func minimalCityConfig() *CityConfig {
	return completeConfig(&CityConfig{
		Name:  "Tiny",
		Width: 5, Height: 5,
		Layout: []string{
			".....",
			"#####",
			"##D##",
			"#####",
			".....",
		},
		Legend: map[string]string{
			".": "road",
			"#": "building",
			"D": "depot",
		},
		Depots: []DepotConfig{
			{ID: "home", Pos: Position{X: 2, Y: 2}},
		},
	})
}

// A class restricted from the terrain around its purchase depot would be
// trapped on day one; saopaulo shipped exactly that (truck, ground ring).
func TestDepotMustHaveARoadExitForRestrictedClasses(t *testing.T) {
	cfg := completeConfig(&CityConfig{
		Name:   "Trap",
		Width:  5,
		Height: 5,
		Layout: []string{".....", ".ggg.", ".gDg.", ".ggg.", "....."},
		Legend: map[string]string{".": "road", "g": "ground", "D": "depot"},
		Depots: []DepotConfig{{ID: "home", Pos: Position{X: 2, Y: 2}}},
		CarClasses: map[string]CarClassConfig{
			"truck": {Capacity: 40, MaxBattery: 96, StepCost: 1, Price: 2100, RestrictedTerrain: []string{"ground"}},
		},
	})
	err := ValidateCityConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), `dead end for car class "truck"`) {
		t.Fatalf("ground-ringed depot accepted for a truck: %v", err)
	}
	// A draft must stay saveable while the author reworks the layout.
	if err := ValidateCityConfigStructural(cfg); err != nil {
		t.Fatalf("draft with a trapped depot refused: %v", err)
	}

	// One paved exit tile is enough.
	cfg.Layout[1] = ".g.g."
	if err := ValidateCityConfig(cfg); err != nil {
		t.Fatalf("paved depot exit rejected: %v", err)
	}
}

func TestCurveAtClampsLinearResponse(t *testing.T) {
	for _, tc := range []struct {
		name    string
		curve   Curve
		p, want float64
	}{
		{"below minimum", Curve{Base: 1, PerP: 0.5, Min: 0.5, Max: 3}, -2, 0.5},
		{"linear", Curve{Base: 1, PerP: 0.5, Min: 0.5, Max: 3}, 2, 2},
		{"above maximum", Curve{Base: 1, PerP: 0.5, Min: 0.5, Max: 3}, 10, 3},
		{"negative slope", Curve{Base: 3, PerP: -0.5, Min: 1, Max: 3}, 2, 2},
		{"negative slope minimum", Curve{Base: 3, PerP: -0.5, Min: 1, Max: 3}, 10, 1},
		{"constant", Curve{Base: 1, Min: 1, Max: 1}, 100, 1},
		{"zero", Curve{}, 100, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.curve.At(tc.p); got != tc.want {
				t.Errorf("At(%g) = %g, want %g", tc.p, got, tc.want)
			}
		})
	}
}

func TestValidatePressureKnobs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*PressureConfig)
	}{
		{"alpha_per_month", func(p *PressureConfig) { p.AlphaPerMonth = -0.1 }},
		{"alpha_per_month", func(p *PressureConfig) { p.AlphaPerMonth = math.NaN() }},
		{"alpha_per_month", func(p *PressureConfig) { p.AlphaPerMonth = math.Inf(1) }},
		{"max_spawns_per_tick", func(p *PressureConfig) { p.MaxSpawnsPerTick = 0 }},
		{"max_spawns_per_tick", func(p *PressureConfig) { p.MaxSpawnsPerTick = -1 }},
	} {
		cfg := minimalCityConfig()
		tc.change(&cfg.Pressure)
		if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "pressure."+tc.name) {
			t.Errorf("%s: error = %v", tc.name, err)
		}
	}
	cfg := minimalCityConfig()
	cfg.Pressure.AlphaPerMonth = 0
	if err := cfg.validate(); err != nil {
		t.Fatalf("zero pressure drift must be an explicit valid choice: %v", err)
	}
}

func TestValidateAllPressureCurves(t *testing.T) {
	for _, name := range []string{
		"target_per_customer", "cooldown_scale", "deadline_slack",
		"reward_multiplier", "cost_multiplier", "disruption_rate",
	} {
		for _, field := range []string{"base", "per_p", "min", "max"} {
			for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
				cfg := minimalCityConfig()
				curves := map[string]*Curve{
					"target_per_customer": &cfg.Pressure.Curves.TargetPerCustomer,
					"cooldown_scale":      &cfg.Pressure.Curves.CooldownScale,
					"deadline_slack":      &cfg.Pressure.Curves.DeadlineSlack,
					"reward_multiplier":   &cfg.Pressure.Curves.RewardMultiplier,
					"cost_multiplier":     &cfg.Pressure.Curves.CostMultiplier,
					"disruption_rate":     &cfg.Pressure.Curves.DisruptionRate,
				}
				c := curves[name]
				fields := map[string]*float64{"base": &c.Base, "per_p": &c.PerP, "min": &c.Min, "max": &c.Max}
				*fields[field] = bad
				path := "pressure.curves." + name + "." + field
				if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), path) {
					t.Errorf("%s=%g: error = %v", path, bad, err)
				}
			}
		}
		doc := currentCityDocument(t)
		curves := doc["pressure"].(map[string]any)["curves"].(map[string]any)
		curve := curves[name].(map[string]any)
		curve["min"], curve["max"] = 2, 1
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeCityConfig(raw); err == nil || !strings.Contains(err.Error(), "pressure.curves."+name+".min") {
			t.Errorf("inverted %s bounds: error = %v", name, err)
		}
	}
}

func TestDecodeRequiresEveryPressureCurve(t *testing.T) {
	for _, name := range []string{
		"target_per_customer", "cooldown_scale", "deadline_slack",
		"reward_multiplier", "cost_multiplier", "disruption_rate",
	} {
		for _, null := range []bool{false, true} {
			doc := currentCityDocument(t)
			curves := doc["pressure"].(map[string]any)["curves"].(map[string]any)
			if null {
				curves[name] = nil
			} else {
				delete(curves, name)
			}
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodeCityConfig(raw); err == nil || !strings.Contains(err.Error(), "pressure.curves."+name+" is required") {
				t.Errorf("missing %s (null=%t): error = %v", name, null, err)
			}
		}
	}
}

func TestDecodePressureCurvesStrictAndZeroSafe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"missing block", func(p map[string]any) { delete(p, "curves") }, "pressure.curves.disruption_rate is required"},
		{"null block", func(p map[string]any) { p["curves"] = nil }, "pressure.curves.disruption_rate is required"},
		{"unknown curve", func(p map[string]any) { p["curves"].(map[string]any)["typo"] = map[string]any{} }, "typo"},
		{"unknown curve field", func(p map[string]any) {
			p["curves"].(map[string]any)["cost_multiplier"].(map[string]any)["slope"] = 1
		}, "slope"},
		{"explicit zero disruption", func(p map[string]any) {
			p["curves"].(map[string]any)["disruption_rate"] = map[string]any{"base": 0, "per_p": 0, "min": 0, "max": 0}
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := currentCityDocument(t)
			tc.change(doc["pressure"].(map[string]any))
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			_, err = DecodeCityConfig(raw)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %s", err, tc.want)
			}
		})
	}
}

func TestDecodeSatisfactionConfigExplicit(t *testing.T) {
	doc := currentCityDocument(t)
	doc["satisfaction"] = map[string]any{
		"start":               60,
		"on_time":             4,
		"late":                -6,
		"expired":             -15,
		"declined":            -5,
		"spoiled":             -15,
		"drift_every_ticks":   120,
		"frequency_at_zero":   1.6,
		"frequency_at_100":    0.7,
		"tip_max":             0.25,
		"churn_below":         15,
		"churn_ticks":         1200,
		"return_satisfaction": 40,
		"win_back_price":      150,
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Satisfaction, defaultSatisfactionConfig()) {
		t.Fatalf("satisfaction = %+v, want %+v", cfg.Satisfaction, defaultSatisfactionConfig())
	}
	if cfg.SchemaVersion != CitySchemaVersion {
		t.Fatalf("schema version = %d, want %d", cfg.SchemaVersion, CitySchemaVersion)
	}
}

func TestDecodeSatisfactionConfigOptionalAndStrict(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any)
		want   string
	}{
		{"omitted", func(doc map[string]any) { delete(doc, "satisfaction") }, ""},
		{"null", func(doc map[string]any) { doc["satisfaction"] = nil }, ""},
		{"empty", func(doc map[string]any) { doc["satisfaction"] = map[string]any{} }, "satisfaction.start"},
		{"unknown nested setting", func(doc map[string]any) {
			doc["satisfaction"] = map[string]any{"on_tiem": 4}
		}, `unknown field "on_tiem"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := currentCityDocument(t)
			tc.change(doc)
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := DecodeCityConfig(raw)
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %v, want %q", err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Satisfaction != nil {
				t.Fatalf("optional satisfaction was enabled: %+v", cfg.Satisfaction)
			}
			raw, err = json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), `"satisfaction"`) {
				t.Fatal("disabled satisfaction must remain omitted on write")
			}
		})
	}
}

func currentCityDocument(t *testing.T) map[string]any {
	t.Helper()
	cfg := minimalCityConfig()
	cfg.SchemaVersion = CitySchemaVersion
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestOptionalReputationAndCalendarValidation(t *testing.T) {
	cases := []struct {
		name, field string
		mutate      func(*CityConfig)
	}{
		{"district window", "reputation.window", func(c *CityConfig) { c.Reputation.Window = 0 }},
		{"global window", "reputation.global_window", func(c *CityConfig) { c.Reputation.GlobalWindow = -1 }},
		{"rate", "reputation.initial_rate", func(c *CityConfig) { c.Reputation.InitialRate = math.NaN() }},
		{"floor", "reputation.pay_floor", func(c *CityConfig) { c.Reputation.PayFloor = 1.1 }},
		{"score", "reputation.scores.spoiled", func(c *CityConfig) { c.Reputation.Scores.Spoiled = math.Inf(1) }},
		{"day", "calendar.day_ticks", func(c *CityConfig) { c.Calendar.DayTicks = 0 }},
		{"month", "ticks_per_month", func(c *CityConfig) { c.Calendar.DayTicks = 7 }},
		{"threshold", "calendar.peak_threshold", func(c *CityConfig) { c.Calendar.PeakThreshold = math.Inf(1) }},
		{"negative threshold", "calendar.peak_threshold", func(c *CityConfig) { c.Calendar.PeakThreshold = -1 }},
		{"empty curve", "calendar.demand_curve", func(c *CityConfig) { c.Calendar.DemandCurve = nil }},
		{"endpoint", "calendar.demand_curve", func(c *CityConfig) { c.Calendar.DemandCurve[0][0] = 0.1 }},
		{"unordered", "calendar.demand_curve[1][0]", func(c *CityConfig) { c.Calendar.DemandCurve[1][0] = 0 }},
		{"nonfinite time", "calendar.demand_curve[1][0]", func(c *CityConfig) { c.Calendar.DemandCurve[1][0] = math.NaN() }},
		{"zero demand", "calendar.demand_curve[1][1]", func(c *CityConfig) { c.Calendar.DemandCurve[1][1] = 0 }},
		{"nonfinite demand", "calendar.demand_curve[1][1]", func(c *CityConfig) { c.Calendar.DemandCurve[1][1] = math.Inf(1) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := minimalCityConfig()
			cfg.Reputation = &ReputationConfig{Window: 50, GlobalWindow: 100, InitialRate: 0.9, PayFloor: 0.4, Scores: ReputationScores{OnTime: 1, Late: 0.5, Declined: 0.5}}
			cfg.Calendar = &CalendarConfig{DayTicks: 120, DemandCurve: [][2]float64{{0, 0.4}, {0.5, 2.5}, {1, 0.4}}}
			if err := cfg.validate(); err != nil {
				t.Fatalf("valid config: %v", err)
			}
			tc.mutate(cfg)
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("want %s error, got %v", tc.field, err)
			}
		})
	}
}

func TestReputationCalendarRemainOptional(t *testing.T) {
	cfg := minimalCityConfig()
	cfg.SchemaVersion = CitySchemaVersion
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Reputation != nil || got.Calendar != nil {
		t.Fatal("optional mechanics enabled by decode")
	}
	if strings.Contains(string(raw), `"reputation":`) || strings.Contains(string(raw), `"calendar":`) {
		t.Fatal("disabled mechanics must be omitted")
	}
}

func TestValidateEconomyCosts(t *testing.T) {
	cases := []struct {
		name, field string
		mutate      func(*CityConfig)
	}{
		{"parked negative", "economy.parked_wage_share", func(c *CityConfig) { c.Economy.ParkedWageShare = -0.1 }},
		{"parked above one", "economy.parked_wage_share", func(c *CityConfig) { c.Economy.ParkedWageShare = 1.1 }},
		{"parked nonfinite", "economy.parked_wage_share", func(c *CityConfig) { c.Economy.ParkedWageShare = math.NaN() }},
		{"depot rent", "economy.depot_rent_per_month", func(c *CityConfig) { c.Economy.DepotRentPerMonth = -1 }},
		{"charger rent", "economy.charger_rent_per_month", func(c *CityConfig) { c.Economy.ChargerRentPerMonth = -1 }},
		{"resale share", "economy.resale_share", func(c *CityConfig) { c.Economy.ResaleShare = 1.1 }},
		{"resale nonfinite", "economy.resale_share", func(c *CityConfig) { c.Economy.ResaleShare = math.Inf(1) }},
		{"resale floor", "economy.resale_floor", func(c *CityConfig) { c.Economy.ResaleFloor = -0.1 }},
		{"floor nonfinite", "economy.resale_floor", func(c *CityConfig) { c.Economy.ResaleFloor = math.NaN() }},
		{"life factor zero", "economy.resale_life_factor", func(c *CityConfig) { c.Economy.ResaleLifeFactor = 0 }},
		{"life factor negative", "economy.resale_life_factor", func(c *CityConfig) { c.Economy.ResaleLifeFactor = -1 }},
		{"life factor nonfinite", "economy.resale_life_factor", func(c *CityConfig) { c.Economy.ResaleLifeFactor = math.Inf(-1) }},
		{"billing day required", "economy.billing_day_ticks", func(c *CityConfig) { c.Economy.BillingDayTicks = 0 }},
		{"billing day negative", "economy.billing_day_ticks", func(c *CityConfig) { c.Economy.BillingDayTicks = -1 }},
		{"billing day divides month", "ticks_per_month", func(c *CityConfig) { c.Economy.BillingDayTicks = 7 }},
		{"wage", "car_classes.scooter.wage_per_day", func(c *CityConfig) {
			cc := c.CarClasses["scooter"]
			cc.WagePerDay = -1
			c.CarClasses["scooter"] = cc
		}},
		{"maintenance", "car_classes.scooter.maintenance_per_day", func(c *CityConfig) {
			cc := c.CarClasses["scooter"]
			cc.MaintenancePerDay = -1
			c.CarClasses["scooter"] = cc
		}},
		{"aging", "car_classes.scooter.aging_steps", func(c *CityConfig) {
			cc := c.CarClasses["scooter"]
			cc.AgingSteps = 0
			c.CarClasses["scooter"] = cc
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := minimalCityConfig()
			cfg.Economy = defaultEconomyConfig()
			cfg.CarClasses = map[string]CarClassConfig{
				"scooter": {Capacity: 4, MaxBattery: 24, StepCost: 1, WagePerDay: 1, MaintenancePerDay: 1, AgingSteps: 5000},
			}
			if err := cfg.validate(); err != nil {
				t.Fatalf("valid config: %v", err)
			}
			tc.mutate(cfg)
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("want %s error, got %v", tc.field, err)
			}
		})
	}
}

func TestEconomyBillingCalendarFallback(t *testing.T) {
	for _, tc := range []struct {
		name     string
		calendar bool
		tiers    []TierConfig
		wantErr  string
	}{
		{"no calendar", false, nil, "tiers"},
		{"calendar at tier 0", true, []TierConfig{{Unlocks: []string{"calendar"}}}, ""},
		{"calendar stays locked", true, []TierConfig{{Unlocks: []string{"economy"}}}, "economy.billing_day_ticks"},
		{"calendar unlocks later", true, []TierConfig{{Unlocks: []string{"economy"}}, {Unlocks: []string{"calendar"}}}, "economy.billing_day_ticks"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := minimalCityConfig()
			cfg.Economy = defaultEconomyConfig()
			cfg.Economy.BillingDayTicks = 0
			cfg.Tiers = tc.tiers
			if tc.calendar {
				cfg.Calendar = &CalendarConfig{DayTicks: 120, DemandCurve: [][2]float64{{0, 1}, {1, 1}}}
			}
			err := cfg.validate()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("want %s error, got %v", tc.wantErr, err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if cfg.Economy.BillingDayTicks != 0 {
				t.Fatal("validation silently defaulted the billing day")
			}
		})
	}
}

func TestDecodeEconomyOptionalExplicitAndStrict(t *testing.T) {
	doc := currentCityDocument(t)
	doc["economy"] = &EconomyConfig{ResaleLifeFactor: 4, BillingDayTicks: 120}
	doc["car_classes"] = map[string]any{
		"scooter": map[string]any{"capacity": 4, "max_battery": 24, "step_cost": 1, "aging_steps": 5000},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := DecodeCityConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Economy == nil || cfg.Economy.ParkedWageShare != 0 || cfg.Economy.ResaleShare != 0 ||
		cfg.Economy.DepotRentPerMonth != 0 || cfg.CarClasses["scooter"].WagePerDay != 0 {
		t.Fatalf("valid zero costs/shares were defaulted: %+v", cfg.Economy)
	}
	delete(doc, "economy")
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = DecodeCityConfig(raw)
	if err != nil || cfg.Economy != nil {
		t.Fatalf("omitted economy became enabled: %+v, %v", cfg, err)
	}
	for _, field := range []string{"upkeep_interval_ticks", "default_upkeep_per_interval", "upkeep_box_divisor", "upkeep_per_box_per_interval", "upkeep_per_interval"} {
		current := currentCityDocument(t)
		if field == "upkeep_per_interval" {
			current["car_classes"] = map[string]any{"scooter": map[string]any{"upkeep_per_interval": 1}}
		} else {
			current["fleet"].(map[string]any)[field] = 1
		}
		raw, err := json.Marshal(current)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeCityConfig(raw); err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("current schema accepted retired key %s: %v", field, err)
		}
	}
}

func TestValidateKitchenPrepConfig(t *testing.T) {
	cases := []struct {
		name, field string
		mutate      func(*KitchenConfig)
	}{
		{"missing item", "prep_ticks.pizza", func(k *KitchenConfig) { delete(k.PrepTicks, "pizza") }},
		{"zero prep", "prep_ticks.pizza", func(k *KitchenConfig) { k.PrepTicks["pizza"] = 0 }},
		{"negative prep", "prep_ticks.pizza", func(k *KitchenConfig) { k.PrepTicks["pizza"] = -1 }},
		{"unknown menu item", "prep_ticks.piza", func(k *KitchenConfig) { k.PrepTicks["piza"] = 8 }},
		{"zero slots", ".slots", func(k *KitchenConfig) { k.Slots = 0 }},
		{"negative slots", ".slots", func(k *KitchenConfig) { k.Slots = -1 }},
		{"zero bays", ".bays", func(k *KitchenConfig) { k.Bays = 0 }},
		{"negative bays", ".bays", func(k *KitchenConfig) { k.Bays = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := minimalCityConfig()
			cfg.Kitchens = []KitchenConfig{{ID: "k", Menu: []string{"pizza"}, PrepTicks: map[string]int{"pizza": 8}, Slots: 2, Bays: 1}}
			if err := cfg.validate(); err != nil {
				t.Fatalf("valid prep: %v", err)
			}
			tc.mutate(&cfg.Kitchens[0])
			if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "kitchens[0]."+strings.TrimPrefix(tc.field, ".")) {
				t.Fatalf("want kitchen %s error, got %v", tc.field, err)
			}
		})
	}
}

func TestKitchenPrepUnlockValidatesInitialAndTierKitchens(t *testing.T) {
	for _, unlock := range []bool{false, true} {
		cfg := minimalCityConfig()
		cfg.Kitchens = []KitchenConfig{{ID: "initial", Menu: []string{"pizza"}}}
		cfg.Tiers = []TierConfig{{Effects: []TierEffect{{
			Type:     EffectAddKitchen,
			Entities: []json.RawMessage{json.RawMessage(`{"id":"later","menu":["pizza"]}`)},
		}}}}
		if unlock {
			cfg.Tiers[0].Unlocks = []string{"kitchen_prep"}
		}
		err := cfg.validate()
		if !unlock {
			if err != nil {
				t.Fatalf("legacy prep must remain off: %v", err)
			}
			if cfg.Kitchens[0].PrepTicks != nil || cfg.Kitchens[0].Slots != 0 || cfg.Kitchens[0].Bays != 0 {
				t.Fatal("legacy kitchen was silently defaulted")
			}
			continue
		}
		for _, field := range []string{"kitchens[0].prep_ticks.pizza", "kitchens[0].slots", "kitchens[0].bays", "tiers[0].effects[0].entities[0].prep_ticks.pizza", "tiers[0].effects[0].entities[0].slots", "tiers[0].effects[0].entities[0].bays"} {
			if err == nil || !strings.Contains(err.Error(), field) {
				t.Errorf("want %s error, got %v", field, err)
			}
		}
	}
}

func TestTierKitchenDeclaredPrepValidatedWithoutUnlock(t *testing.T) {
	cfg := minimalCityConfig()
	cfg.Tiers = []TierConfig{{Effects: []TierEffect{{
		Type:     EffectAddKitchen,
		Entities: []json.RawMessage{json.RawMessage(`{"id":"later","menu":["pizza"],"prep_ticks":{"pizza":8},"slots":2,"bays":1}`)},
	}}}}
	if err := cfg.validate(); err != nil {
		t.Fatalf("valid tier kitchen: %v", err)
	}
	cfg.Tiers[0].Effects[0].Entities[0] = json.RawMessage(`{"id":"later","menu":["pizza"],"prep_ticks":{"pizza":0},"slots":2,"bays":1}`)
	if err := cfg.validate(); err == nil || !strings.Contains(err.Error(), "tiers[0].effects[0].entities[0].prep_ticks.pizza") {
		t.Fatalf("invalid tier kitchen was accepted: %v", err)
	}
}
