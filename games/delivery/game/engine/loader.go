package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// LoadCityConfig reads and decodes a city JSON file. Unknown fields are an
// error: a typo in a knob name must not silently fall back to a zero value,
// because most of these knobs are pacing multipliers where zero is harmful.
//
// The cost of that strictness is that a map file cannot carry prose. JSON has no
// comments, and a "_comment" key is an unknown field like any other, so adding
// one to maps/city.json makes the whole file unloadable with
//
//	parse city.json: json: unknown field "_comment"
//
// which is a startup failure, not a warning. Document knobs in the README or in
// the config struct's field comments instead, and if a per-field note is truly
// needed, add a real field to CityConfig for it rather than a pseudo-key.
// (Observed for real: a "_comment" inside a new balance block broke six tests
// and the server's startup until it was removed.)
//
// Keep the strictness. A silently-zeroed `every_ticks` or `duration_ticks` is a
// far worse failure than a map that refuses to load.
func LoadCityConfig(path string) (*CityConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read city file: %w", err)
	}
	cfg, err := DecodeCityConfig(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filepath.Base(path), err)
	}
	return cfg, nil
}

// DecodeCityConfig decodes one city document. It applies the same strictness as
// LoadCityConfig: unknown fields refuse the whole document, and every required
// knob is validated. It takes bytes so stores can decode a PostgreSQL payload
// without inventing a temporary file. The error never names a path: the caller
// knows what it read.
func DecodeCityConfig(raw []byte) (*CityConfig, error) {
	raw, _, err := MigrateCityJSON(raw)
	if err != nil {
		return nil, err
	}
	cfg := CityConfig{Pressure: PressureConfig{Curves: CurvesConfig{missing: allPressureCurves}}}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// tierZeroUnlocks reports whether tier 0 unlocks mechanic m. It tolerates a
// config with no tiers so validation reports the missing ladder as a problem
// instead of panicking on the index.
func tierZeroUnlocks(cfg *CityConfig, m Mechanic) bool {
	return len(cfg.Tiers) > 0 && slices.Contains(cfg.Tiers[0].Unlocks, string(m))
}

// validate reports every missing or out-of-range knob in one error. It applies
// no fallbacks: the map file is the only source of truth, and a missing value
// must fail the load rather than silently run with zero. Fields whose zero is
// a meaningful choice (for example force_first_order_at_tick and
// charger_price_per_tick) document that and pass at zero.
func (cfg *CityConfig) validate() error {
	var problems []string
	problems = append(problems, validateAscensionConfig(cfg)...)
	problems = append(problems, validateDisruptionsConfig(cfg)...)
	problems = append(problems, validateContractsConfig(cfg)...)
	problems = append(problems, validateInfrastructureConfig(cfg)...)
	problems = append(problems, validateVehicleModsConfig(cfg)...)
	problems = append(problems, validateFleetFinancingConfig(cfg)...)
	problems = append(problems, validateKitchenEconomicsConfig(cfg)...)
	problems = append(problems, validateBusinessConfig(cfg)...)
	problems = append(problems, validateMarketConfig(cfg)...)
	problems = append(problems, validateRiskConfig(cfg)...)

	positiveInt := func(v int, field string, suggested int) {
		if v <= 0 {
			problems = append(problems, fmt.Sprintf("%s must be > 0 (suggested %d)", field, suggested))
		}
	}
	nonNegativeInt := func(v int, field string, suggested int) {
		if v < 0 {
			problems = append(problems, fmt.Sprintf("%s must be >= 0 (suggested %d)", field, suggested))
		}
	}
	positiveInt64 := func(v int64, field string, suggested int64) {
		if v <= 0 {
			problems = append(problems, fmt.Sprintf("%s must be > 0 (suggested %d)", field, suggested))
		}
	}
	positiveFloat := func(v float64, field string, suggested float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			problems = append(problems, fmt.Sprintf("%s must be > 0 (suggested %g)", field, suggested))
		}
	}
	fraction := func(v float64, field string, suggested float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1 {
			problems = append(problems, fmt.Sprintf("%s must be in (0, 1] (suggested %g)", field, suggested))
		}
	}

	positiveInt(cfg.TickMS, "tick_ms", 600)
	nonNegativeInt(cfg.GroundExtraStepCost, "ground_extra_step_cost", 1)
	positiveInt(cfg.TicksPerMonth, "ticks_per_month", 600)
	positiveInt(cfg.MaxEvents, "max_events", 500)
	positiveFloat(cfg.MaxReputation, "max_reputation", 5)
	positiveInt(cfg.AutosaveTicks, "autosave_ticks", 60)
	nonNegativeInt(cfg.StartMoney, "starting_money", 0)
	if len(cfg.Tiers) == 0 {
		problems = append(problems, "tiers must contain at least tier 0 (suggested: a free tier 0 with no requirements)")
	}

	o := &cfg.Orders
	positiveInt(o.MinSpawnGapTicks, "orders.min_spawn_gap_ticks", 12)
	positiveFloat(o.RewardBulkBase, "orders.reward_bulk_base", 0.6)
	positiveFloat(o.RewardBulkPerBox, "orders.reward_bulk_per_box", 0.4)
	positiveInt(o.ExpireFineDivisor, "orders.expire_fine_divisor", 4)
	positiveInt64(o.MinRouteTicks, "orders.min_route_ticks", 5)
	positiveInt64(o.MinDeadlineTicks, "orders.min_deadline_ticks", 10)
	positiveInt64(o.UnreachableLegTicks, "orders.unreachable_leg_ticks", 20)
	nonNegativeInt(o.DistanceBonusPerTile, "orders.distance_bonus_per_tile", 3)
	fraction(o.LatePayMultiplier, "orders.late_pay_multiplier", 0.6)
	nonNegativeInt(o.ForceFirstOrderAtTick, "orders.force_first_order_at_tick", 0)
	if math.IsNaN(o.DeadheadSlack) || math.IsInf(o.DeadheadSlack, 0) || (o.DeadheadSlack != 0 && o.DeadheadSlack < 1) {
		problems = append(problems, "orders.deadhead_slack must be omitted (0) or finite and >= 1 (suggested 1.2)")
	}
	requiredFields := func(prefix string, fields []string) {
		for _, field := range fields {
			problems = append(problems, fmt.Sprintf("%s.%s is required (suggested %s)", prefix, field, missingConfigSuggestion(prefix, field)))
		}
	}
	finiteRange := func(v, low, high float64, field string, suggested float64) {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < low || v > high {
			problems = append(problems, fmt.Sprintf("%s must be finite and in [%g, %g] (suggested %g)", field, low, high, suggested))
		}
	}
	validateCurve := func(c Curve, prefix string) {
		for _, field := range []struct {
			name  string
			value float64
		}{{"base", c.Base}, {"per_p", c.PerP}, {"min", c.Min}, {"max", c.Max}} {
			if math.IsNaN(field.value) || math.IsInf(field.value, 0) {
				problems = append(problems, prefix+"."+field.name+" must be finite (suggested 1)")
			}
		}
		if c.Min < 0 || c.Min > c.Max {
			problems = append(problems, prefix+".min must be >= 0 and <= max (suggested 0)")
		}
	}
	if _, exists := cfg.OrderKinds[OrderKind("standard")]; !exists {
		problems = append(problems, "order_kinds.standard is required (suggested: weight 1, size 1, deadline_mult 1, pay_mult 1)")
	}
	kindMechanics := map[OrderKind]Mechanic{
		"standard": "", "bulk": "bulk", "express": "express", "cold": "cold_chain",
		"scheduled": "scheduled", "batch": "batch", "vip": "vip",
	}
	for kind, k := range cfg.OrderKinds {
		prefix := "order_kinds." + string(kind)
		requiredFields(prefix, k.missing)
		mechanic, known := kindMechanics[kind]
		if !known {
			problems = append(problems, prefix+" must name a known order kind (suggested standard)")
		} else if k.Mechanic != mechanic {
			problems = append(problems, fmt.Sprintf("%s.mechanic must be %q (suggested %q)", prefix, mechanic, mechanic))
		}
		validateCurve(k.Weight, prefix+".weight")
		positiveInt(k.MinSize, prefix+".min_size", 1)
		positiveInt(k.MaxSize, prefix+".max_size", max(1, k.MinSize))
		if k.MaxSize < k.MinSize {
			problems = append(problems, prefix+".max_size must be >= min_size (suggested 3)")
		}
		if k.SizeByP != nil {
			validateCurve(*k.SizeByP, prefix+".size_by_p")
			if k.SizeByP.Min < float64(k.MinSize) || k.SizeByP.Max > float64(k.MaxSize) {
				problems = append(problems, prefix+".size_by_p bounds must fit [min_size, max_size] (suggested: use those size bounds)")
			}
		}
		positiveFloat(k.DeadlineMult, prefix+".deadline_mult", 1)
		positiveFloat(k.PayMult, prefix+".pay_mult", 1)
		finiteRange(k.MinDistrictRate, 0, 1, prefix+".min_district_rate", 0)
		finiteRange(k.MinSatisfaction, 0, 100, prefix+".min_satisfaction", 0)
		switch kind {
		case KindExpress:
			finiteRange(k.LatePenaltyExtra, 0, 100, prefix+".late_penalty_extra", 4)
		case KindVIP:
			positiveInt(k.MaxOpen, prefix+".max_open", 1)
			finiteRange(k.OnTimeBonus, 0, 100, prefix+".on_time_bonus", 6)
			finiteRange(k.ExpirePenalty, 0, 100, prefix+".expire_penalty", 25)
		case KindCold:
			positiveInt(k.MaxCargoTicks, prefix+".max_cargo_ticks", 25)
		case KindScheduled:
			positiveInt(k.LeadMin, prefix+".lead_min", 60)
			positiveInt(k.LeadMax, prefix+".lead_max", 180)
			positiveInt(k.WindowTicks, prefix+".window_ticks", 60)
			if k.LeadMax < k.LeadMin {
				problems = append(problems, prefix+".lead_max must be >= lead_min")
			}
		case KindBatch:
			positiveInt(k.DropsMin, prefix+".drops_min", 3)
			positiveInt(k.DropsMax, prefix+".drops_max", 5)
			if k.DropsMax < k.DropsMin {
				problems = append(problems, prefix+".drops_max must be >= drops_min")
			}
			finiteRange(k.BonusShare, 0, 1, prefix+".bonus_share", 0.3)
		}
	}
	if c := cfg.Credit; c != nil {
		requiredFields("credit", c.missing)
		nonNegativeInt(c.CreditBase, "credit.credit_base", 500)
		nonNegativeInt(c.CreditPerTier, "credit.credit_per_tier", 250)
		finiteRange(c.InterestRate, 0, 1, "credit.interest_rate", 0.05)
	}
	calendarInitiallyUnlocked := cfg.Calendar != nil && tierZeroUnlocks(cfg, "calendar")
	if a := cfg.Automation; a != nil {
		requiredFields("automation", a.missing)
		nonNegativeInt(a.RoutePlannerPrice, "automation.route_planner_price", 500)
		nonNegativeInt(a.RoutePlannerPerDay, "automation.route_planner_per_day", 10)
		nonNegativeInt(a.AutopilotPrice, "automation.autopilot_price", 1200)
		nonNegativeInt(a.AutopilotPerDay, "automation.autopilot_per_day", 12)
		fraction(a.RechargeTo, "automation.recharge_to", 0.9)
		nonNegativeInt(a.ChargeMargin, "automation.charge_margin", 3)
		if math.IsNaN(a.ChargeTickValue) || math.IsInf(a.ChargeTickValue, 0) || a.ChargeTickValue < 0 {
			problems = append(problems, "automation.charge_tick_value must be finite and >= 0 (suggested 1)")
		}
		if a.AutopilotPerDay > 0 && !calendarInitiallyUnlocked && (cfg.Economy == nil || cfg.Economy.BillingDayTicks <= 0) {
			problems = append(problems, "automation.autopilot_per_day requires an always-unlocked calendar or economy.billing_day_ticks > 0 (suggested economy.billing_day_ticks 120)")
		}
		if a.RoutePlannerPerDay > 0 && !calendarInitiallyUnlocked && (cfg.Economy == nil || cfg.Economy.BillingDayTicks <= 0) {
			problems = append(problems, "automation.route_planner_per_day requires an always-unlocked calendar or economy.billing_day_ticks > 0 (suggested economy.billing_day_ticks 120)")
		}
	}
	if p := cfg.Procedural; p != nil {
		requiredFields("procedural", p.missing)
		requiredFields("procedural.customers", p.Customers.missing)
		requiredFields("procedural.kitchens", p.Kitchens.missing)
		requiredFields("procedural.chargers", p.Chargers.missing)
		if p.ChunkSize < 4 || p.ChunkSize > MaxDimension {
			problems = append(problems, fmt.Sprintf("procedural.chunk_size must be in [4, %d] (suggested 11)", MaxDimension))
		}
		positiveInt(p.ChunksPerTier, "procedural.chunks_per_tier", 1)
		positiveInt64(p.MinTicksInTier, "procedural.min_ticks_in_tier", 2400)
		nonNegativeInt(p.Customers.Min, "procedural.customers.min", 3)
		nonNegativeInt(p.Customers.Max, "procedural.customers.max", 6)
		if p.Customers.Max < p.Customers.Min {
			problems = append(problems, "procedural.customers.max must be >= min (suggested 6)")
		}
		positiveInt64(p.Customers.IntervalMin, "procedural.customers.interval_min", 45)
		positiveInt64(p.Customers.IntervalMax, "procedural.customers.interval_max", 80)
		if p.Customers.IntervalMax < p.Customers.IntervalMin {
			problems = append(problems, "procedural.customers.interval_max must be >= interval_min (suggested 80)")
		}
		if p.Customers.Jitter < 0 || p.Customers.Jitter >= p.Customers.IntervalMin {
			problems = append(problems, "procedural.customers.jitter must be >= 0 and < interval_min (suggested 15)")
		}
		positiveInt(p.Kitchens.Min, "procedural.kitchens.min", 1)
		positiveInt(p.Kitchens.Max, "procedural.kitchens.max", 2)
		if p.Kitchens.Max < p.Kitchens.Min {
			problems = append(problems, "procedural.kitchens.max must be >= min (suggested 2)")
		}
		positiveInt(p.Kitchens.MenuMin, "procedural.kitchens.menu_min", 1)
		positiveInt(p.Kitchens.MenuMax, "procedural.kitchens.menu_max", 2)
		if p.Kitchens.MenuMax < p.Kitchens.MenuMin || p.Kitchens.MenuMax > len(cfg.Items) {
			problems = append(problems, "procedural.kitchens.menu_max must be >= menu_min and <= number of items (suggested 1)")
		}
		nonNegativeInt(p.Chargers.Min, "procedural.chargers.min", 0)
		nonNegativeInt(p.Chargers.Max, "procedural.chargers.max", 1)
		if p.Chargers.Max < p.Chargers.Min {
			problems = append(problems, "procedural.chargers.max must be >= min (suggested 1)")
		}
		if p.ChunkSize >= 4 && p.ChunkSize <= MaxDimension {
			buildingSide := p.ChunkSize - 2 - (p.ChunkSize-2)/3
			buildingCapacity := buildingSide * buildingSide
			if p.Customers.Max > buildingCapacity || p.Kitchens.Max > buildingCapacity-p.Customers.Max {
				problems = append(problems, "procedural.customers.max + procedural.kitchens.max must fit interior lattice buildings (suggested chunk_size 11, customers.max 6, kitchens.max 2)")
			}
			if p.Chargers.Max > p.ChunkSize {
				problems = append(problems, "procedural.chargers.max must be <= chunk_size to fit every generated road layout (suggested 1)")
			}
		}
		nonNegativeInt(p.WaterFromTier, "procedural.water_from_tier", 15)
		nonNegativeInt(p.MaxAttempts, "procedural.max_attempts", 8)
	}

	p := &cfg.Pressure
	if math.IsNaN(p.AlphaPerMonth) || math.IsInf(p.AlphaPerMonth, 0) || p.AlphaPerMonth < 0 {
		problems = append(problems, "pressure.alpha_per_month must be finite and >= 0 (suggested 0.15)")
	}
	positiveInt(p.MaxSpawnsPerTick, "pressure.max_spawns_per_tick", 3)
	for i, entry := range []struct {
		name  string
		curve Curve
	}{
		{"target_per_customer", p.Curves.TargetPerCustomer},
		{"cooldown_scale", p.Curves.CooldownScale},
		{"deadline_slack", p.Curves.DeadlineSlack},
		{"reward_multiplier", p.Curves.RewardMultiplier},
		{"cost_multiplier", p.Curves.CostMultiplier},
		{"disruption_rate", p.Curves.DisruptionRate},
	} {
		prefix := "pressure.curves." + entry.name
		if p.Curves.missing&(1<<i) != 0 {
			problems = append(problems, prefix+" is required (suggested {\"base\":1,\"per_p\":0,\"min\":1,\"max\":1})")
			continue
		}
		c := entry.curve
		for _, field := range []struct {
			name  string
			value float64
		}{
			{"base", c.Base}, {"per_p", c.PerP}, {"min", c.Min}, {"max", c.Max},
		} {
			if math.IsNaN(field.value) || math.IsInf(field.value, 0) {
				problems = append(problems, prefix+"."+field.name+" must be finite (suggested 1)")
			}
		}
		if c.Min > c.Max {
			problems = append(problems, fmt.Sprintf("%s.min must be <= max (suggested %g)", prefix, c.Max))
		}
	}

	if r := cfg.Reputation; r != nil {
		positiveInt(r.Window, "reputation.window", 50)
		positiveInt(r.GlobalWindow, "reputation.global_window", 100)
		for _, field := range []struct {
			name  string
			value float64
		}{
			{"initial_rate", r.InitialRate}, {"pay_floor", r.PayFloor},
			{"scores.on_time", r.Scores.OnTime}, {"scores.late", r.Scores.Late},
			{"scores.declined", r.Scores.Declined}, {"scores.expired", r.Scores.Expired},
			{"scores.spoiled", r.Scores.Spoiled},
		} {
			if math.IsNaN(field.value) || math.IsInf(field.value, 0) || field.value < 0 || field.value > 1 {
				problems = append(problems, "reputation."+field.name+" must be finite and in [0, 1] (suggested 0.5)")
			}
		}
	}
	if c := cfg.Calendar; c != nil {
		positiveInt64(c.DayTicks, "calendar.day_ticks", 240)
		if c.DayTicks > 0 && int64(cfg.TicksPerMonth)%c.DayTicks != 0 {
			problems = append(problems, "ticks_per_month must be divisible by calendar.day_ticks (suggested 1200)")
		}
		if math.IsNaN(c.PeakThreshold) || math.IsInf(c.PeakThreshold, 0) || c.PeakThreshold < 0 {
			problems = append(problems, "calendar.peak_threshold must be finite and > 0, or 0 for default 2")
		}
		if len(c.DemandCurve) < 2 || c.DemandCurve[0][0] != 0 || c.DemandCurve[len(c.DemandCurve)-1][0] != 1 {
			problems = append(problems, "calendar.demand_curve must have at least two points with endpoints 0 and 1 (suggested [[0,0.4],[1,0.4]])")
		}
		for i, point := range c.DemandCurve {
			prefix := fmt.Sprintf("calendar.demand_curve[%d]", i)
			if math.IsNaN(point[0]) || math.IsInf(point[0], 0) || point[0] < 0 || point[0] > 1 || (i > 0 && point[0] <= c.DemandCurve[i-1][0]) {
				problems = append(problems, prefix+"[0] must be finite, in [0, 1], and strictly increasing (suggested 0.5)")
			}
			if math.IsNaN(point[1]) || math.IsInf(point[1], 0) || point[1] <= 0 {
				problems = append(problems, prefix+"[1] must be finite and > 0 (suggested 1)")
			}
		}
	}

	if e := cfg.Economy; e != nil {
		for _, field := range []struct {
			name  string
			value float64
		}{
			{"parked_wage_share", e.ParkedWageShare},
			{"resale_share", e.ResaleShare},
			{"resale_floor", e.ResaleFloor},
		} {
			if math.IsNaN(field.value) || math.IsInf(field.value, 0) || field.value < 0 || field.value > 1 {
				problems = append(problems, "economy."+field.name+" must be finite and in [0, 1] (suggested 0.25)")
			}
		}
		nonNegativeInt(e.DepotRentPerMonth, "economy.depot_rent_per_month", 10)
		nonNegativeInt(e.ChargerRentPerMonth, "economy.charger_rent_per_month", 5)
		if math.IsNaN(e.ResaleLifeFactor) || math.IsInf(e.ResaleLifeFactor, 0) || e.ResaleLifeFactor <= 0 {
			problems = append(problems, "economy.resale_life_factor must be finite and > 0 (suggested 4)")
		}
		calendarInitiallyUnlocked := tierZeroUnlocks(cfg, "calendar")
		if cfg.Calendar == nil || !calendarInitiallyUnlocked || e.BillingDayTicks != 0 {
			positiveInt64(e.BillingDayTicks, "economy.billing_day_ticks", 120)
		}
		if e.BillingDayTicks > 0 && int64(cfg.TicksPerMonth)%e.BillingDayTicks != 0 {
			problems = append(problems, "ticks_per_month must be divisible by economy.billing_day_ticks (suggested 1200)")
		}
	}

	prepUnlocked := false
	for _, tier := range cfg.Tiers {
		for _, mechanic := range tier.Unlocks {
			if mechanic == "kitchen_prep" {
				prepUnlocked = true
			}
		}
	}
	validateKitchen := func(k KitchenConfig, prefix string) {
		if !prepUnlocked && k.PrepTicks == nil && k.Slots == 0 {
			return
		}
		positiveInt(k.Slots, prefix+".slots", 2)
		for _, item := range k.Menu {
			positiveInt(k.PrepTicks[item], prefix+".prep_ticks."+item, 8)
		}
		for item, ticks := range k.PrepTicks {
			inMenu := false
			for _, menuItem := range k.Menu {
				if item == menuItem {
					inMenu = true
					break
				}
			}
			if !inMenu {
				problems = append(problems, prefix+".prep_ticks."+item+" must name a menu item (suggested: add the item to menu)")
				positiveInt(ticks, prefix+".prep_ticks."+item, 8)
			}
		}
	}
	for i, kitchen := range cfg.Kitchens {
		validateKitchen(kitchen, fmt.Sprintf("kitchens[%d]", i))
	}
	for ti, tier := range cfg.Tiers {
		for ei, effect := range tier.Effects {
			if effect.Type == EffectGrowGrid {
				prefix := fmt.Sprintf("tiers[%d].effects[%d]", ti, ei)
				if effect.Width < MinDimension || effect.Width > MaxDimension {
					problems = append(problems, fmt.Sprintf("%s.width must be in [%d, %d] (suggested 22)", prefix, MinDimension, MaxDimension))
				}
				if effect.Height < MinDimension || effect.Height > MaxDimension {
					problems = append(problems, fmt.Sprintf("%s.height must be in [%d, %d] (suggested 22)", prefix, MinDimension, MaxDimension))
				}
			}
			if effect.Type != EffectAddKitchen {
				continue
			}
			for ki, raw := range effect.Entities {
				prefix := fmt.Sprintf("tiers[%d].effects[%d].entities[%d]", ti, ei, ki)
				var kitchen KitchenConfig
				if err := json.Unmarshal(raw, &kitchen); err != nil {
					problems = append(problems, prefix+" must be a kitchen object: "+err.Error())
					continue
				}
				validateKitchen(kitchen, prefix)
			}
		}
	}

	if s := cfg.Satisfaction; s != nil {
		if math.IsNaN(s.Start) || math.IsInf(s.Start, 0) || s.Start <= 0 || s.Start >= 100 {
			problems = append(problems, "satisfaction.start must be finite and in (0, 100) (suggested 60)")
		}
		if math.IsNaN(s.OnTime) || math.IsInf(s.OnTime, 0) || s.OnTime < 0 {
			problems = append(problems, "satisfaction.on_time must be finite and >= 0 (suggested 4)")
		}
		for _, delta := range []struct {
			name      string
			value     float64
			suggested float64
		}{
			{"late", s.Late, -6},
			{"expired", s.Expired, -15},
			{"declined", s.Declined, -5},
			{"spoiled", s.Spoiled, -15},
		} {
			if math.IsNaN(delta.value) || math.IsInf(delta.value, 0) || delta.value > 0 {
				problems = append(problems, fmt.Sprintf("satisfaction.%s must be finite and <= 0 (suggested %g)", delta.name, delta.suggested))
			}
		}
		positiveInt64(s.DriftEveryTicks, "satisfaction.drift_every_ticks", 120)
		if math.IsNaN(s.FrequencyAtZero) || math.IsInf(s.FrequencyAtZero, 0) || s.FrequencyAtZero <= 0 {
			problems = append(problems, "satisfaction.frequency_at_zero must be finite and > 0 (suggested 1.6)")
		}
		if math.IsNaN(s.FrequencyAt100) || math.IsInf(s.FrequencyAt100, 0) || s.FrequencyAt100 <= 0 {
			problems = append(problems, "satisfaction.frequency_at_100 must be finite and > 0 (suggested 0.7)")
		}
		if s.FrequencyAtZero > 0 && s.FrequencyAt100 > 0 && s.FrequencyAtZero < s.FrequencyAt100 {
			problems = append(problems, "satisfaction.frequency_at_zero must be >= satisfaction.frequency_at_100: the curve would make unhappy customers order more often than happy ones")
		}
		if math.IsNaN(s.TipMax) || math.IsInf(s.TipMax, 0) || s.TipMax < 0 || s.TipMax > 1 {
			problems = append(problems, "satisfaction.tip_max must be finite and in [0, 1] (suggested 0.25)")
		}
		if math.IsNaN(s.ChurnBelow) || math.IsInf(s.ChurnBelow, 0) || s.ChurnBelow < 0 || s.ChurnBelow >= s.Start {
			problems = append(problems, "satisfaction.churn_below must be finite and in [0, satisfaction.start) (suggested 15)")
		}
		positiveInt64(s.ChurnTicks, "satisfaction.churn_ticks", 1200)
		if math.IsNaN(s.ReturnSatisfaction) || math.IsInf(s.ReturnSatisfaction, 0) || s.ReturnSatisfaction < 0 || s.ReturnSatisfaction > 100 || s.ReturnSatisfaction < s.ChurnBelow {
			problems = append(problems, "satisfaction.return_satisfaction must be finite and in [satisfaction.churn_below, 100] (suggested 40)")
		}
		nonNegativeInt(s.WinBackPrice, "satisfaction.win_back_price", 150)
	}

	positiveInt(cfg.Charging.DepotRate, "charging.depot_rate", 6)
	positiveInt(cfg.Charging.ChargerRate, "charging.charger_rate", 2)
	nonNegativeInt(cfg.Charging.ChargerPricePerTick, "charging.charger_price_per_tick", 1)
	nonNegativeInt(cfg.Charging.DepotPricePerTick, "charging.depot_price_per_tick", 2)
	for i, ch := range cfg.Chargers {
		prefix := fmt.Sprintf("chargers[%d]", i)
		positiveInt(ch.Capacity, prefix+".capacity", 1)
		nonNegativeInt(ch.Rate, prefix+".rate", 0)
		if ch.PricePerTick != nil {
			nonNegativeInt(*ch.PricePerTick, prefix+".price_per_tick", 0)
		}
	}
	for i, d := range cfg.Depots {
		prefix := fmt.Sprintf("depots[%d]", i)
		nonNegativeInt(d.ChargeSlots, prefix+".charge_slots", 4)
	}
	for class, cc := range cfg.CarClasses {
		prefix := "car_classes." + class
		positiveInt(cc.Capacity, prefix+".capacity", 4)
		positiveInt(cc.MaxBattery, prefix+".max_battery", 24)
		positiveInt(cc.StepCost, prefix+".step_cost", 1)
		nonNegativeInt(cc.Price, prefix+".price", 0)
		if cfg.Economy != nil {
			nonNegativeInt(cc.WagePerDay, prefix+".wage_per_day", 1)
			nonNegativeInt(cc.MaintenancePerDay, prefix+".maintenance_per_day", 1)
			positiveInt(cc.AgingSteps, prefix+".aging_steps", 5000)
		}
		terrains := make(map[string]bool, len(cc.RestrictedTerrain))
		for _, terrain := range cc.RestrictedTerrain {
			if !CellType(terrain).known() || terrains[terrain] {
				problems = append(problems, prefix+".restricted_terrain must contain distinct known terrain names")
			}
			terrains[terrain] = true
		}
		districts := make(map[string]bool, len(cc.PeakBannedDistricts))
		for _, district := range cc.PeakBannedDistricts {
			_, known := cfg.Districts[district]
			if !known || districts[district] {
				problems = append(problems, prefix+".peak_banned_districts must contain distinct known district IDs")
			}
			districts[district] = true
		}
	}

	if cfg.Width > 0 && cfg.Height > 0 && len(cfg.Layout) > 0 && len(cfg.Legend) == 0 {
		problems = append(problems, "legend is empty; every layout char needs a terrain")
	}
	if cfg.Fleet == nil {
		problems = append(problems, "fleet block is required (suggested {\"tow_fee_per_tile\":2,\"tow_fee_min\":25})")
	} else {
		nonNegativeInt(cfg.Fleet.TowFeePerTile, "fleet.tow_fee_per_tile", 2)
		nonNegativeInt(cfg.Fleet.TowFeeMin, "fleet.tow_fee_min", 25)
		nonNegativeInt(cfg.Fleet.TowCooldownTicks, "fleet.tow_cooldown_ticks", 20)
		nonNegativeInt(cfg.Fleet.TowCooldownGrowth, "fleet.tow_cooldown_growth", 10)
	}

	if len(problems) > 0 {
		return fmt.Errorf("invalid city config:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// depotAccessProblems catches a depot that a configured car class can never
// leave under its entry restrictions. Shipping a truck that cannot step off the
// purchase depot makes the purchase useless and only shows up as an autopilot
// "assigned work is unreachable" event, so it is a load-time error instead.
// Peak bans are temporal and skipped; only permanent terrain restrictions and
// lane access can trap a class on a depot forever.
func (cfg *CityConfig) depotAccessProblems() []string {
	if len(cfg.Legend) == 0 || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil
	}
	if len(cfg.Layout) != cfg.Height {
		return nil
	}
	grid := make([][]CellType, cfg.Height)
	for y, row := range cfg.Layout {
		if len(row) != cfg.Width {
			return nil
		}
		grid[y] = make([]CellType, cfg.Width)
		for x := range cfg.Width {
			terrain, ok := cfg.Legend[string(row[x])]
			if !ok {
				return nil // parseCity reports the unknown glyph
			}
			grid[y][x] = CellType(terrain)
		}
	}

	// Restrictions only exist while vehicle_access is unlocked. A city that
	// never grants it has unrestricted classes, so its depots need no check.
	accessOn := false
	for _, tier := range cfg.Tiers {
		for _, unlock := range tier.Unlocks {
			if unlock == string(MechVehicleAccess) {
				accessOn = true
			}
		}
	}
	if !accessOn {
		return nil
	}

	classes := make([]string, 0, len(cfg.CarClasses))
	for class := range cfg.CarClasses {
		classes = append(classes, class)
	}
	sort.Strings(classes) // map order must not change which error is reported

	var problems []string
	for _, depot := range cfg.Depots {
		for _, class := range classes {
			vehicle := cfg.CarClasses[class]
			if len(vehicle.RestrictedTerrain) == 0 {
				continue // lanes and peak bans still allow roads, and peaks end
			}
			if slices.Contains(vehicle.RestrictedTerrain, string(RoadTile)) {
				// A class banned from roads cannot use the road network at all;
				// that is a deliberate (if unusable) class, not a depot trap.
				continue
			}
			blocked := make(map[CellType]bool, len(vehicle.RestrictedTerrain))
			for _, terrain := range vehicle.RestrictedTerrain {
				blocked[CellType(terrain)] = true
			}
			if !reachesRoad(grid, depot.Pos, vehicle.LaneAccess, blocked) {
				problems = append(problems, fmt.Sprintf(
					"depots.%s at %s is a dead end for car class %q: no road is reachable while %v is restricted (suggested: pave one exit tile next to the depot)",
					depot.ID, depot.Pos, class, vehicle.RestrictedTerrain))
			}
		}
	}
	return problems
}

// reachesRoad is a breadth-first search from a depot over the tiles a class may
// enter. It reports whether any road tile can be reached.
func reachesRoad(grid [][]CellType, start Position, laneAccess bool, blocked map[CellType]bool) bool {
	type point struct{ x, y int }
	seen := map[point]bool{{start.X, start.Y}: true}
	queue := []point{{start.X, start.Y}}
	dirs := [4][2]int{{0, -1}, {0, 1}, {1, 0}, {-1, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range dirs {
			x, y := cur.x+d[0], cur.y+d[1]
			if x < 0 || y < 0 || y >= len(grid) || x >= len(grid[y]) || seen[point{x, y}] {
				continue
			}
			terrain := grid[y][x]
			if !terrain.Passable() || blocked[terrain] || (terrain == LaneTile && !laneAccess) {
				continue
			}
			if terrain == RoadTile {
				return true
			}
			seen[point{x, y}] = true
			queue = append(queue, point{x, y})
		}
	}
	return false
}

// validateRewardCoverage is the publish/startup half of validation: every item
// declared in Items needs a positive reward_base, and every reward_base entry
// must name a real item. Drafts skip this so an author can add an item before
// pricing it; a map that reaches NewWorld or publish must cover it because the
// engine has no fallback price.
func (cfg *CityConfig) validateRewardCoverage() error {
	var problems []string
	for id := range cfg.Items {
		if cfg.Orders.RewardBase[id] <= 0 {
			problems = append(problems, fmt.Sprintf("orders.reward_base.%s must be > 0 (suggested 40)", id))
		}
	}
	for id := range cfg.Orders.RewardBase {
		if _, ok := cfg.Items[id]; !ok {
			problems = append(problems, fmt.Sprintf("orders.reward_base.%s has no matching items entry", id))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("invalid city rewards:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// CityFromFile loads a builtin city file, validates its required knobs, builds
// the City (including its initial fog), and runs the full startup validation.
// It returns the decoded config as well because NewWorld needs the pacing,
// fleet and growth rules that the City itself does not carry.
//
// Community payloads do not come from disk: decode them with DecodeCityConfig
// and build with CityFromConfig. Errors from this function name the file or
// city so a broken builtin fails startup with its identity attached.
func CityFromFile(path string) (*City, *CityConfig, error) {
	cfg, err := LoadCityConfig(path)
	if err != nil {
		return nil, nil, err
	}
	if err := cfg.validateRewardCoverage(); err != nil {
		return nil, nil, fmt.Errorf("city %q: %w", cfg.Name, err)
	}
	if err := cfg.validatePlayability(); err != nil {
		return nil, nil, fmt.Errorf("city %q: %w", cfg.Name, err)
	}
	city, err := CityFromConfig(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("city %q: %w", cfg.Name, err)
	}
	return city, cfg, nil
}

// CityFromConfig builds the runtime City for a decoded config, including the
// fog-of-war districts the session starts with. It is the config-only half of
// CityFromFile, for a catalog that has already decoded a city from PostgreSQL
// or from an in-memory builtin.
func CityFromConfig(cfg *CityConfig) (*City, error) {
	city, err := NewCity(cfg)
	if err != nil {
		return nil, err
	}
	applyInitialHiding(city, cfg)
	return city, nil
}

// CityFromConfigStructural builds a City from grid and entity tables only. It
// is the authoring view of a DRAFT: a city may be structurally valid while
// City.Validate would still refuse it (a missing depot, an unserved demand),
// and its owner must be able to see and edit it. Published/startup paths keep
// using CityFromConfig's full validation.
func CityFromConfigStructural(cfg *CityConfig) (*City, error) {
	city, err := parseCity(cfg)
	if err != nil {
		return nil, err
	}
	applyInitialHiding(city, cfg)
	return city, nil
}

// ValidateCityConfigStructural is the DRAFT-save validator: it builds the grid
// and entity tables (parseCity) but deliberately skips City.Validate's content
// and reachability checks. A city that is structurally sound may still be
// unwinnable or reference an unserved item; that is exactly what a draft is
// allowed to be. Malformed JSON and unknown fields are already refused by
// DecodeCityConfig, before this runs.
func ValidateCityConfigStructural(cfg *CityConfig) error {
	if cfg == nil {
		return fmt.Errorf("nil city config")
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	_, err := parseCity(cfg)
	return err
}

// ValidateCityConfig is the full startup/publish validator: the same
// NewCity(cfg) plus initial-hiding path CityFromFile uses. A city that passes
// this can be simulated.
func ValidateCityConfig(cfg *CityConfig) error {
	if cfg == nil {
		return fmt.Errorf("nil city config")
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	if err := cfg.validateRewardCoverage(); err != nil {
		return err
	}
	if err := cfg.validatePlayability(); err != nil {
		return err
	}
	_, err := CityFromConfig(cfg)
	return err
}

// validatePlayability is the startup/publish half of acceptance: a city that
// decodes, validates and prices its rewards may still be unwinnable. Drafts
// skip this so an author can save a half-built map; publishing or simulating it
// must pass. Kept separate from cfg.validate because DecodeCityConfig and the
// draft validator both call that.
func (cfg *CityConfig) validatePlayability() error {
	if problems := cfg.depotAccessProblems(); len(problems) > 0 {
		return fmt.Errorf("city cannot be played:\n  - %s", strings.Join(problems, "\n  - "))
	}
	return nil
}

// applyInitialHiding hides every tile that belongs to a hidden district.
//
// District membership is a set of inclusive rectangles in the map file, so the
// layout stays a plain grid of legend chars and districts are described
// declaratively rather than by overloading terrain characters.
func applyInitialHiding(city *City, cfg *CityConfig) {
	for _, d := range cfg.Districts {
		if !d.Hidden {
			continue
		}
		for _, r := range d.Rects {
			city.HideRect(r[0], r[1], r[2], r[3])
		}
	}
}
