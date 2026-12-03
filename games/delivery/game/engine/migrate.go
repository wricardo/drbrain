package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// CitySchemaVersion is the city document shape this build reads and writes.
// A document without schema_version is version 1.
//
// City documents live in files and in PostgreSQL (platform_maps rows for
// custom cities) and are decoded strictly, so removing, renaming or
// requiring a key would orphan every stored document. To change the shape:
// bump this constant, append one step to cityMigrations that edits the raw
// document, add a test that decodes a minimal document of the previous
// version, and update the shipped maps. Never add a silent runtime default
// in place of a migration.
const CitySchemaVersion = 23

// cityMigration upgrades a raw city document by exactly one version.
// cityMigrations[i] upgrades version i+1 to i+2.
type cityMigration func(doc map[string]any) error

var cityMigrations = []cityMigration{
	// v1 -> v2: nothing changes shape; the step only proves the chain.
	func(map[string]any) error { return nil },
	// v2 -> v3: the square `grid_size` becomes `width` and `height`.
	migrateGridSizeToWidthHeight,
	// v3 -> v4: tiers become tiers and "chapter" becomes "tier".
	migrateGrowthToTiers,
	// v4 -> v5: replace independent order pacing knobs with pressure curves.
	migrateOrdersToPressure,
	// v5 -> v6: reputation is a rolling service aggregate, not additive knobs.
	func(doc map[string]any) error {
		orders, _ := doc["orders"].(map[string]any)
		delete(orders, "reputation_per_delivery")
		delete(orders, "reputation_per_late")
		delete(orders, "expire_penalty_reputation")
		// Standing is derived from order outcomes; old grants cannot alter it.
		tiers, _ := doc["tiers"].([]any)
		for _, raw := range tiers {
			tier, _ := raw.(map[string]any)
			effects, ok := tier["effects"].([]any)
			if !ok {
				continue
			}
			kept := effects[:0]
			for _, rawEffect := range effects {
				effect, _ := rawEffect.(map[string]any)
				if effect["type"] != "grant_reputation" {
					kept = append(kept, rawEffect)
				}
			}
			tier["effects"] = kept
		}
		return nil
	},
	// v6 -> v7: replace fleet interval charges with explicit operating costs.
	migrateFleetToEconomy,
	// v7 -> v8: order kinds replace quantity bands and their pressure span.
	migrateQuantityBandsToKinds,
	// v8 -> v9: specialized kinds gain explicit lifecycle knobs.
	migrateSpecializedKinds,
	// v9 -> v10: one infrastructure price/limit catalogue replaces charger-only knobs.
	migrateChargingToInfrastructure,
	// v10 -> v11: street works use the single disruption scheduler.
	migrateClosuresToDisruptions,
	// v11 -> v12: every city has a ladder; a tierless document gains a tier 0
	// that unlocks exactly the mechanics it used to enable implicitly.
	migrateTierlessCityToLadder,
	// v12 -> v13: assignment is always manual, so the dispatcher mechanic and
	// its rule knobs are gone.
	migrateRemoveDispatcher,
	// v13 -> v14: auto-run is sold as its own autopilot licence, priced apart
	// from the route planner (drive-to).
	migrateAddAutopilotLicence,
	// v14 -> v15: the number of chargers a player may build is no longer
	// capped, so limits.chargers is gone.
	migrateRemoveChargerLimit,
	// v15 -> v16: tiers apply themselves for free, so licence prices, council
	// grace and the forced-fee share are gone from every tier and from the
	// procedural block.
	migrateRemoveTierPricing,
	// v16 -> v17: the optional vehicle_mods catalogue exists; a document
	// without it simply sells no modifications.
	func(map[string]any) error { return nil },
	// v17 -> v18: optional fleet_financing and gig_driver blocks exist; a
	// document without them sells neither.
	func(map[string]any) error { return nil },
	// v18 -> v19: optional kitchen_economics; a document without it gives
	// kitchens no P&L.
	func(map[string]any) error { return nil },
	// v19 -> v20: optional business block; a document without it does not sell
	// businesses.
	func(map[string]any) error { return nil },
	// v20 -> v21: optional market block; a document without it has one fair
	// price that never moves.
	func(map[string]any) error { return nil },
	// v21 -> v22: optional risk block; a document without it sells no levers.
	func(map[string]any) error { return nil },
	// v22 -> v23: kitchens and customer addresses hold any number of cars, so
	// the authored kitchen parking limit is gone.
	migrateKitchenBays,
}

// migrateRemoveTierPricing drops the paid-tier knobs: license_price,
// council_grace_ticks and forced_fee_share per tier, and license_base,
// license_growth, council_grace_ticks and forced_fee_share from the procedural
// block. Both structs are decoded strictly, so a document still carrying them
// would fail to load.
//
// The dropped values have no replacement: progression is now gated by the
// tier's requirements alone.
func migrateRemoveTierPricing(doc map[string]any) error {
	dropKeys := func(m map[string]any, keys ...string) {
		for _, key := range keys {
			delete(m, key)
		}
	}
	tiers, _ := doc["tiers"].([]any)
	for _, raw := range tiers {
		if tier, ok := raw.(map[string]any); ok {
			dropKeys(tier, "license_price", "council_grace_ticks", "forced_fee_share")
		}
	}
	if procedural, ok := doc["procedural"].(map[string]any); ok {
		dropKeys(procedural, "license_base", "license_growth", "council_grace_ticks", "forced_fee_share")
	}
	return nil
}

// migrateAddAutopilotLicence prices the autopilot licence for a city that
// already sells automation. Automation is decoded strictly, so the keys must be
// present. The defaults sit above the route planner price: an old city's
// auto-run was part of that licence, and the autopilot is the larger half.
func migrateAddAutopilotLicence(doc map[string]any) error {
	automation, ok := doc["automation"].(map[string]any)
	if !ok {
		return nil
	}
	if _, has := automation["autopilot_price"]; !has {
		automation["autopilot_price"] = json.Number("1200")
	}
	if _, has := automation["autopilot_per_day"]; !has {
		automation["autopilot_per_day"] = json.Number("12")
	}
	return nil
}

// migrateRemoveChargerLimit drops infrastructure.limits.chargers, which strict
// decoding would otherwise reject. A cap of 0 used to switch charger purchases
// off, so such a city loses the charging_purchase unlock to stay switched off.
func migrateRemoveChargerLimit(doc map[string]any) error {
	infra, _ := doc["infrastructure"].(map[string]any)
	limits, _ := infra["limits"].(map[string]any)
	limit, has := limits["chargers"]
	if !has {
		return nil
	}
	delete(limits, "chargers")
	if n, ok := limit.(json.Number); !ok || n.String() != "0" {
		return nil
	}
	tiers, _ := doc["tiers"].([]any)
	for _, raw := range tiers {
		tier, _ := raw.(map[string]any)
		unlocks, ok := tier["unlocks"].([]any)
		if !ok {
			continue
		}
		kept := unlocks[:0]
		for _, u := range unlocks {
			if u != string(MechChargingPurchase) {
				kept = append(kept, u)
			}
		}
		tier["unlocks"] = kept
	}
	return nil
}

// migrateRemoveDispatcher drops the retired dispatcher automation: its three
// automation knobs and its mechanic from every tier's unlocks. Deleting the
// knobs is required, not cosmetic: automation is decoded strictly, so a
// document that still carries max_rules/dispatcher_price/dispatcher_per_day
// would fail to load.
func migrateRemoveDispatcher(doc map[string]any) error {
	if automation, ok := doc["automation"].(map[string]any); ok {
		delete(automation, "max_rules")
		delete(automation, "dispatcher_price")
		delete(automation, "dispatcher_per_day")
	}
	tiers, _ := doc["tiers"].([]any)
	for _, raw := range tiers {
		tier, _ := raw.(map[string]any)
		unlocks, ok := tier["unlocks"].([]any)
		if !ok {
			continue
		}
		kept := unlocks[:0]
		for _, rawUnlock := range unlocks {
			if name, _ := rawUnlock.(string); name != "dispatcher" {
				kept = append(kept, rawUnlock)
			}
		}
		// Assigning the reslice keeps an emptied list as a present [] rather
		// than dropping the key, which the tier validator reads as authored.
		tier["unlocks"] = kept
	}
	return nil
}

// migrateTierlessCityToLadder gives a city without a tiers list the free
// starting rung it would have had while tierless cities were legal.
//
// The unlock list comes from FreeStartTier on the document decoded as a
// CityConfig, so there is one definition of "what this city opens with" and the
// migration cannot drift from the fixtures that use the same helper. Blocks the
// document authored keep working; nothing it did not author appears.
func migrateTierlessCityToLadder(doc map[string]any) error {
	if tiers, authored := doc["tiers"].([]any); authored && len(tiers) > 0 {
		return nil
	}
	// The config decoder no longer knows limits.chargers, which a document older
	// than v15 still carries until migrateRemoveChargerLimit runs, so decode a
	// copy without it. The document itself keeps the key for that later step.
	var lenient map[string]any
	{
		first, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		dec := json.NewDecoder(bytes.NewReader(first))
		dec.UseNumber()
		if err := dec.Decode(&lenient); err != nil {
			return err
		}
		infra, _ := lenient["infrastructure"].(map[string]any)
		limits, _ := infra["limits"].(map[string]any)
		delete(limits, "chargers")
	}
	raw, err := json.Marshal(lenient)
	if err != nil {
		return err
	}
	// Lenient decode: this document is already at the target schema shape, and
	// only its config blocks matter here. Strictness lives in DecodeCityConfig,
	// which runs after the migration.
	var cfg CityConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	tier := FreeStartTier(&cfg)
	unlocks := make([]any, 0, len(tier.Unlocks))
	for _, mechanic := range tier.Unlocks {
		unlocks = append(unlocks, mechanic)
	}
	doc["tiers"] = []any{map[string]any{
		"id":                  tier.ID,
		"title":               tier.Title,
		"description":         "The city as it opens.",
		"license_price":       json.Number("0"),
		"requires":            map[string]any{},
		"council_grace_ticks": json.Number("0"),
		"forced_fee_share":    json.Number("0"),
		"effects":             []any{},
		"unlocks":             unlocks,
	}}
	return nil
}

func migrateClosuresToDisruptions(doc map[string]any) error {
	legacy, _ := doc["closures"].(map[string]any)
	delete(doc, "closures")
	if legacy == nil {
		return nil
	}
	if _, authored := doc["disruptions"]; authored {
		return nil
	}
	enabled, ok := legacy["enabled"].(bool)
	if !ok && legacy["enabled"] != nil {
		return fmt.Errorf("closures.enabled must be a boolean")
	}
	if !enabled {
		return nil
	}
	positive := func(key string) (int, error) {
		raw, err := json.Marshal(legacy[key])
		if err != nil {
			return 0, err
		}
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || n <= 0 {
			return 0, fmt.Errorf("closures.%s must be a positive integer", key)
		}
		return n, nil
	}
	every, err := positive("every_ticks")
	if err != nil {
		return err
	}
	duration, err := positive("duration_ticks")
	if err != nil {
		return err
	}
	capacity, err := positive("max_concurrent")
	if err != nil {
		return err
	}
	segment, err := positive("segment_tiles")
	if err != nil {
		return err
	}
	from := legacy["from_tier"]
	if from == nil {
		from = 0
	}
	doc["disruptions"] = map[string]any{
		"announce_lead_ticks": 0, "window_ticks": every,
		"closure": map[string]any{
			"weight": 1, "duration_min": duration, "duration_max": duration,
			"from_tier": from, "segment_tiles": segment, "max_concurrent": capacity,
		},
	}
	pressure, _ := doc["pressure"].(map[string]any)
	if pressure == nil {
		pressure = map[string]any{}
		doc["pressure"] = pressure
	}
	// An earlier step in this same migration run stores typed curves; a
	// stored document carries a plain map. Both must keep their other curves.
	switch curves := pressure["curves"].(type) {
	case CurvesConfig:
		curves.DisruptionRate = Curve{Base: 1, Min: 1, Max: 1}
		pressure["curves"] = curves
	case map[string]any:
		curves["disruption_rate"] = Curve{Base: 1, Min: 1, Max: 1}
	default:
		pressure["curves"] = map[string]any{"disruption_rate": Curve{Base: 1, Min: 1, Max: 1}}
	}
	tiers, _ := doc["tiers"].([]any)
	if len(tiers) > 0 {
		tier, _ := tiers[0].(map[string]any)
		if tier != nil {
			unlocks, _ := tier["unlocks"].([]any)
			for _, raw := range unlocks {
				if raw == "disruptions" {
					return nil
				}
			}
			tier["unlocks"] = append(unlocks, "disruptions")
		}
	}
	return nil
}

func migrateChargingToInfrastructure(doc map[string]any) error {
	charging, _ := doc["charging"].(map[string]any)
	if charging == nil {
		return nil
	}
	if _, authored := doc["infrastructure"]; !authored {
		price, limit := charging["charger_purchase_price"], charging["max_purchased_chargers"]
		if price == nil {
			price = 0
		}
		if limit == nil {
			limit = 0
		}
		doc["infrastructure"] = map[string]any{
			"enabled": false,
			"prices": map[string]any{
				"charger": price, "road_ground": 30, "road_demolish": 150,
				"bridge": 250, "depot": 1200, "charging_hub": 400,
			},
			"limits": map[string]any{"chargers": limit, "hub_levels": 3},
		}
	}
	delete(charging, "charger_purchase_price")
	delete(charging, "max_purchased_chargers")
	return nil
}

func migrateSpecializedKinds(doc map[string]any) error {
	raw, err := json.Marshal(doc["order_kinds"])
	if err != nil {
		return err
	}
	var kinds map[string]map[string]any
	if err := json.Unmarshal(raw, &kinds); err != nil {
		return err
	}
	defaults := map[string]map[string]any{
		"express":   {"late_penalty_extra": 4, "min_district_rate": 0.7},
		"vip":       {"on_time_bonus": 6, "expire_penalty": 25, "max_open": 1, "min_district_rate": 0.9, "min_satisfaction": 80},
		"cold":      {"max_cargo_ticks": 25},
		"scheduled": {"lead_min": 60, "lead_max": 180, "window_ticks": 60},
		"batch":     {"drops_min": 3, "drops_max": 5, "bonus_share": 0.3},
	}
	for kind, fields := range defaults {
		if rule, exists := kinds[kind]; exists {
			for field, value := range fields {
				if _, authored := rule[field]; !authored {
					rule[field] = value
				}
			}
		}
	}
	doc["order_kinds"] = kinds
	return nil
}

// migrateQuantityBandsToKinds keeps the small-order distribution and fits the
// bulk population's opening and mature weights and mean sizes. A single uniform
// kind cannot retain gaps between the old bands; matching their mean preserves
// expected per-box pay without keeping a second size-distribution mechanism.
func migrateQuantityBandsToKinds(doc map[string]any) error {
	orders, _ := doc["orders"].(map[string]any)
	pressure, _ := doc["pressure"].(map[string]any)
	defer func() {
		delete(orders, "quantity_bands")
		delete(pressure, "bands_full_p")
	}()
	if _, authored := doc["order_kinds"]; authored {
		return nil
	}
	standard := OrderKindConfig{
		Weight:  Curve{Base: 1, Min: 1, Max: 1},
		MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1,
	}
	kinds := map[OrderKind]OrderKindConfig{"standard": standard}
	doc["order_kinds"] = kinds
	rawBands, exists := orders["quantity_bands"]
	if !exists || rawBands == nil {
		return nil
	}
	type legacyBand struct {
		MinSize      int     `json:"min_size"`
		MaxSize      int     `json:"max_size"`
		FromProgress float64 `json:"from_progress"`
		EarlyWeight  int     `json:"early_weight"`
		Weight       int     `json:"weight"`
	}
	raw, err := json.Marshal(rawBands)
	if err != nil {
		return err
	}
	var bands []legacyBand
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bands); err != nil {
		return fmt.Errorf("orders.quantity_bands: %w", err)
	}
	if len(bands) == 0 {
		return nil
	}
	span := 6.0
	if value, exists := pressure["bands_full_p"]; exists {
		raw, err := json.Marshal(value)
		if value == nil || err != nil || json.Unmarshal(raw, &span) != nil || math.IsNaN(span) || math.IsInf(span, 0) || span <= 0 {
			return fmt.Errorf("pressure.bands_full_p must be finite and > 0 (suggested 6)")
		}
	}
	var small, bulk []legacyBand
	for i, b := range bands {
		if b.MinSize <= 0 || b.MaxSize < b.MinSize || b.Weight <= 0 || b.EarlyWeight < 0 ||
			math.IsNaN(b.FromProgress) || math.IsInf(b.FromProgress, 0) || b.FromProgress < 0 || b.FromProgress > 1 {
			return fmt.Errorf("orders.quantity_bands[%d] must have positive ordered sizes and weight, non-negative early_weight and from_progress in [0,1] (suggested size 1..3, weight 40, from_progress 0)", i)
		}
		if b.MinSize < 5 {
			small = append(small, b)
		} else {
			bulk = append(bulk, b)
		}
	}
	// Cities that only asked for large jobs still need an ungated baseline.
	if len(small) == 0 {
		small, bulk = bulk[:1], bulk[1:]
	}
	standard.MinSize, standard.MaxSize = small[0].MinSize, small[0].MaxSize
	smallWeight := 0.0
	for _, b := range small {
		standard.MinSize = min(standard.MinSize, b.MinSize)
		standard.MaxSize = max(standard.MaxSize, b.MaxSize)
		smallWeight += float64(b.Weight)
	}
	standard.Weight = Curve{Base: smallWeight, Min: smallWeight, Max: smallWeight}
	kinds["standard"] = standard
	if len(bulk) == 0 {
		return nil
	}
	firstP, endP := math.Inf(1), 0.0
	minSize, maxSize := bulk[0].MinSize, bulk[0].MaxSize
	finalWeight, finalSizeSum := 0.0, 0.0
	for _, b := range bulk {
		gate := b.FromProgress * span
		if b.EarlyWeight > 0 {
			gate = 0
		}
		firstP, endP = min(firstP, gate), max(endP, b.FromProgress*span)
		minSize, maxSize = min(minSize, b.MinSize), max(maxSize, b.MaxSize)
		finalWeight += float64(b.Weight)
		finalSizeSum += float64(b.Weight) * (float64(b.MinSize) + float64(b.MaxSize)) / 2
	}
	firstWeight, firstSizeSum := 0.0, 0.0
	for _, b := range bulk {
		weight := b.EarlyWeight
		if b.FromProgress*span <= firstP {
			weight = b.Weight
		}
		firstWeight += float64(weight)
		firstSizeSum += float64(weight) * (float64(b.MinSize) + float64(b.MaxSize)) / 2
	}
	firstUpper := min(float64(maxSize), max(float64(minSize), 2*firstSizeSum/firstWeight-float64(minSize)))
	finalUpper := min(float64(maxSize), max(float64(minSize), 2*finalSizeSum/finalWeight-float64(minSize)))
	fit := func(start, end float64) Curve {
		slope := 0.0
		if endP > firstP {
			slope = (end - start) / (endP - firstP)
		}
		return Curve{Base: start - slope*firstP, PerP: slope, Min: min(start, end), Max: max(start, end)}
	}
	size := fit(firstUpper, finalUpper)
	weight := fit(firstWeight, finalWeight)
	if firstP > 0 {
		// A mechanic unlock can precede the old pressure gate. Preserve the
		// opening small-order runway instead of clamping bulk to a positive
		// minimum as soon as that tier applies.
		weight = fit(0, finalWeight)
	}
	kinds["bulk"] = OrderKindConfig{
		Mechanic: "bulk", Weight: weight,
		MinSize: minSize, MaxSize: maxSize, SizeByP: &size,
		DeadlineMult: 1, PayMult: 1,
	}
	tiers, _ := doc["tiers"].([]any)
	if len(tiers) == 0 {
		return nil
	}
	number := func(value any) float64 {
		raw, _ := json.Marshal(value)
		var n float64
		_ = json.Unmarshal(raw, &n)
		return n
	}
	alpha := number(pressure["alpha_per_month"])
	month := max(1.0, number(doc["ticks_per_month"]))
	unlockTier := len(tiers) - 1
	for i := range tiers {
		peak := float64(i)
		if i+1 < len(tiers) {
			current, _ := tiers[i].(map[string]any)
			next, _ := tiers[i+1].(map[string]any)
			currentReq, _ := current["requires"].(map[string]any)
			nextReq, _ := next["requires"].(map[string]any)
			start := number(currentReq["min_tick"]) + number(current["council_grace_ticks"])
			end := number(nextReq["min_tick"]) + number(next["council_grace_ticks"])
			peak += alpha * max(0, end-start-1) / month
		} else if alpha > 0 {
			peak = math.Inf(1)
		}
		if peak >= firstP {
			unlockTier = i
			break
		}
	}
	tier, _ := tiers[unlockTier].(map[string]any)
	if tier != nil {
		unlocks, _ := tier["unlocks"].([]any)
		for _, unlocked := range unlocks {
			if unlocked == "bulk" {
				return nil
			}
		}
		tier["unlocks"] = append(unlocks, "bulk")
	}
	return nil
}

// migrateFleetToEconomy is the only source of legacy operating-cost defaults.
// Disabled legacy costs stay disabled; authored economy blocks are not retuned.
func migrateFleetToEconomy(doc map[string]any) error {
	fleet, _ := doc["fleet"].(map[string]any)
	classes, _ := doc["car_classes"].(map[string]any)
	defer func() {
		for _, key := range []string{"upkeep_interval_ticks", "default_upkeep_per_interval", "upkeep_box_divisor", "upkeep_per_box_per_interval"} {
			delete(fleet, key)
		}
		for _, raw := range classes {
			class, _ := raw.(map[string]any)
			delete(class, "upkeep_per_interval")
		}
	}()
	unlockEconomy := func() {
		tiers, _ := doc["tiers"].([]any)
		if len(tiers) == 0 {
			return
		}
		tier, ok := tiers[0].(map[string]any)
		if !ok {
			return
		}
		unlocks, _ := tier["unlocks"].([]any)
		for _, mechanic := range unlocks {
			if mechanic == "economy" {
				return
			}
		}
		tier["unlocks"] = append(unlocks, "economy")
	}
	if economy, exists := doc["economy"]; exists {
		if economy != nil {
			unlockEconomy()
		}
		return nil
	}
	integer := func(object map[string]any, key, path string, fallback int64) (int64, error) {
		raw, exists := object[key]
		if !exists {
			return fallback, nil
		}
		n, ok := raw.(json.Number)
		if !ok {
			return 0, fmt.Errorf("%s must be an integer", path)
		}
		value, err := n.Int64()
		if err != nil || value < 0 {
			return 0, fmt.Errorf("%s must be a non-negative integer", path)
		}
		return value, nil
	}
	interval, err := integer(fleet, "upkeep_interval_ticks", "fleet.upkeep_interval_ticks", 0)
	if err != nil {
		return err
	}
	if interval == 0 {
		return nil
	}
	divisor, err := integer(fleet, "upkeep_box_divisor", "fleet.upkeep_box_divisor", 4)
	if err != nil {
		return err
	}
	if divisor == 0 {
		return fmt.Errorf("fleet.upkeep_box_divisor must be positive (suggested 4)")
	}
	perBox, err := integer(fleet, "upkeep_per_box_per_interval", "fleet.upkeep_per_box_per_interval", 1)
	if err != nil {
		return err
	}
	defaultRate, err := integer(fleet, "default_upkeep_per_interval", "fleet.default_upkeep_per_interval", 1)
	if err != nil {
		return err
	}
	for id, raw := range classes {
		class, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("car_classes.%s must be an object", id)
		}
		rate, err := integer(class, "upkeep_per_interval", "car_classes."+id+".upkeep_per_interval", 0)
		if err != nil {
			return err
		}
		if rate == 0 {
			capacity, err := integer(class, "capacity", "car_classes."+id+".capacity", 0)
			if err != nil {
				return err
			}
			rate = defaultRate
			if capacity > 0 {
				rate = max(1, capacity*perBox/divisor)
			}
		}
		class["wage_per_day"] = rate
		class["maintenance_per_day"] = max(int64(1), rate/4)
		class["aging_steps"] = 5000
	}
	doc["economy"] = map[string]any{
		"parked_wage_share":      0.25,
		"depot_rent_per_month":   10,
		"charger_rent_per_month": 5,
		"resale_share":           0.7,
		"resale_floor":           0.2,
		"resale_life_factor":     4,
		"billing_day_ticks":      interval,
	}
	unlockEconomy()
	return nil
}

// migrateOrdersToPressure preserves the old opening values and fits the end of
// the old ramp/table to one pressure span. A linear curve cannot reproduce an
// arbitrary tier table exactly. Shipped maps are calibrated separately; this
// conversion keeps stored custom cities playable without retaining old knobs.
func migrateOrdersToPressure(doc map[string]any) error {
	orders, _ := doc["orders"].(map[string]any)
	defer func() {
		for _, key := range []string{
			"ramp_ticks", "customer_cooldown_min_scale", "target_orders_per_customer",
			"target_growth_per_1000_ticks", "cooldown_decay_per_1000_ticks",
			"max_active_orders", "deadline_slack", "deadline_slack_by_tier",
			"tier_reward_multiplier",
		} {
			delete(orders, key)
		}
	}()
	// Some old-version documents already carry the new block, for example
	// when a client writes a Go config without stamping schema_version.
	if _, exists := doc["pressure"]; exists {
		return nil
	}
	number := func(key string, fallback float64) (float64, error) {
		raw, exists := orders[key]
		if !exists {
			return fallback, nil
		}
		n, ok := raw.(json.Number)
		if !ok {
			return 0, fmt.Errorf("orders.%s must be a number", key)
		}
		v, err := n.Float64()
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("orders.%s must be finite", key)
		}
		return v, nil
	}
	values := []struct {
		key      string
		fallback float64
	}{
		{"ramp_ticks", 2400},
		{"customer_cooldown_min_scale", 0.5},
		{"target_orders_per_customer", 0.75},
		{"target_growth_per_1000_ticks", 0},
		{"cooldown_decay_per_1000_ticks", 0},
		{"deadline_slack", 2},
	}
	var nums [6]float64
	for i, value := range values {
		n, err := number(value.key, value.fallback)
		if err != nil {
			return err
		}
		nums[i] = n
	}
	ramp, scale, target, growth, decay, slack := nums[0], nums[1], nums[2], nums[3], nums[4], nums[5]
	if ramp <= 0 || scale <= 0 || scale > 1 || target <= 0 || growth < 0 || decay < 0 || slack <= 0 {
		return fmt.Errorf("orders pacing must use positive ramp, target and slack, cooldown scale in (0,1], and non-negative growth/decay")
	}
	tiers, _ := doc["tiers"].([]any)
	span := float64(max(1, len(tiers)-1))
	alpha := 0.15
	if len(tiers) <= 1 {
		span = 6
		month := 600.0
		if n, ok := doc["ticks_per_month"].(json.Number); ok {
			if v, err := n.Float64(); err == nil && v > 0 && !math.IsInf(v, 0) {
				month = v
			}
		}
		// With no tier jumps, match the old time at which bands filled.
		alpha = span * month / ramp
	}
	// Include authored additions when estimating the post-ramp population and
	// average base interval used to translate absolute cooldown decay.
	population, intervals := 0, 0
	intervalSum := 0.0
	addCustomers := func(customers []any) {
		population += len(customers)
		for _, raw := range customers {
			customer, _ := raw.(map[string]any)
			if n, ok := customer["order_interval_ticks"].(json.Number); ok {
				if v, err := n.Float64(); err == nil && v > 0 && !math.IsInf(v, 0) {
					intervalSum += v
					intervals++
				}
			}
		}
	}
	customers, _ := doc["customers"].([]any)
	addCustomers(customers)
	for _, raw := range tiers {
		tier, _ := raw.(map[string]any)
		effects, _ := tier["effects"].([]any)
		for _, raw := range effects {
			effect, _ := raw.(map[string]any)
			if effect["type"] == "add_customer" {
				entities, _ := effect["entities"].([]any)
				addCustomers(entities)
			}
		}
	}
	interval := 120.0
	if intervals > 0 {
		interval = intervalSum / float64(intervals)
	}
	endScale := max(1/interval, scale-decay*ramp/(1000*interval))
	minScale := endScale
	if decay > 0 {
		minScale = min(endScale, 1/interval)
	}
	targetPerP := growth * ramp / (1000 * float64(max(1, population)) * span)
	tableCurve := func(key string, fallback float64) (Curve, error) {
		raw, exists := orders[key]
		if !exists || raw == nil {
			return Curve{Base: fallback, Min: fallback, Max: fallback}, nil
		}
		table, ok := raw.([]any)
		if !ok {
			return Curve{}, fmt.Errorf("orders.%s must be an array", key)
		}
		if len(table) == 0 {
			return Curve{Base: fallback, Min: fallback, Max: fallback}, nil
		}
		c := Curve{Min: math.Inf(1)}
		last := fallback
		for i, raw := range table {
			n, ok := raw.(json.Number)
			if !ok {
				return Curve{}, fmt.Errorf("orders.%s[%d] must be a number", key, i)
			}
			v, err := n.Float64()
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
				return Curve{}, fmt.Errorf("orders.%s[%d] must be finite and > 0", key, i)
			}
			if i == 0 {
				c.Base = v
			}
			c.Min, c.Max, last = min(c.Min, v), max(c.Max, v), v
		}
		if len(table) > 1 {
			c.PerP = (last - c.Base) / float64(len(table)-1)
		}
		return c, nil
	}
	deadline, err := tableCurve("deadline_slack_by_tier", slack)
	if err != nil {
		return err
	}
	reward, err := tableCurve("tier_reward_multiplier", 1)
	if err != nil {
		return err
	}
	doc["pressure"] = map[string]any{
		"alpha_per_month":     alpha,
		"bands_full_p":        span,
		"max_spawns_per_tick": 3,
		"curves": CurvesConfig{
			TargetPerCustomer: Curve{Base: target, PerP: targetPerP, Min: target, Max: max(1.5, target+10*targetPerP*span)},
			CooldownScale:     Curve{Base: 1, PerP: (endScale - 1) / span, Min: minScale, Max: max(1, endScale)},
			DeadlineSlack:     deadline,
			RewardMultiplier:  reward,
			CostMultiplier:    Curve{Base: 1, Min: 1, Max: 1},
			DisruptionRate:    Curve{},
		},
	}
	return nil
}

// migrateGrowthToTiers converts the scheduled growth timeline into the tier
// ladder without changing pacing: every old stage becomes a free tier whose
// requirement is the tick before the stage and whose council grace is one
// tick, so the council applies it on exactly the old tick. A free tier 0 is
// inserted at the front and unlocks every mechanic that existed without a
// tier, so nothing a player could do before becomes locked. max_chapter is
// dropped and the chapter-keyed tables take their tier names.
func migrateGrowthToTiers(doc map[string]any) error {
	delete(doc, "max_chapter")
	if orders, ok := doc["orders"].(map[string]any); ok {
		renameKey(orders, "deadline_slack_by_chapter", "deadline_slack_by_tier")
		renameKey(orders, "chapter_reward_multiplier", "tier_reward_multiplier")
	}
	if closures, ok := doc["closures"].(map[string]any); ok {
		renameKey(closures, "from_chapter", "from_tier")
	}
	growth, has := doc["growth"]
	delete(doc, "growth")
	if _, already := doc["tiers"]; already {
		return nil
	}
	stages, _ := growth.([]any)
	if !has || len(stages) == 0 {
		// No growth stages to convert. The document stays tierless here; the
		// v11→v12 step gives it the free tier 0 it needs.
		return nil
	}
	tiers := []any{map[string]any{
		"id":                  "t00_start",
		"title":               "Start",
		"description":         "The city as it opens.",
		"license_price":       json.Number("0"),
		"requires":            map[string]any{},
		"council_grace_ticks": json.Number("0"),
		"forced_fee_share":    json.Number("0"),
		"effects":             []any{},
		"unlocks":             []any{string(MechChargingPurchase)},
	}}
	for i, raw := range stages {
		st, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("tier %d is not an object", i)
		}
		minTick := int64(0)
		if n, ok := st["tick"].(json.Number); ok {
			t, err := n.Int64()
			if err != nil {
				return fmt.Errorf("tier %d: tick %s is not an integer", i, n)
			}
			minTick = max(t-1, 0)
		}
		effects := st["effects"]
		if effects == nil {
			effects = []any{}
		}
		tiers = append(tiers, map[string]any{
			"id":                  st["id"],
			"title":               st["title"],
			"description":         st["description"],
			"license_price":       json.Number("0"),
			"requires":            map[string]any{"min_tick": json.Number(fmt.Sprint(minTick))},
			"council_grace_ticks": json.Number("1"),
			"forced_fee_share":    json.Number("0"),
			"effects":             effects,
			"unlocks":             []any{},
		})
	}
	doc["tiers"] = tiers
	return nil
}

func renameKey(m map[string]any, from, to string) {
	if v, ok := m[from]; ok {
		delete(m, from)
		if _, exists := m[to]; !exists {
			m[to] = v
		}
	}
}

// migrateGridSizeToWidthHeight replaces grid_size N with width N and height N.
// A document that already carries width or height is left alone, so a current
// document stamped with an old version still decodes.
func migrateGridSizeToWidthHeight(doc map[string]any) error {
	size, ok := doc["grid_size"]
	if !ok {
		return nil
	}
	delete(doc, "grid_size")
	if _, has := doc["width"]; !has {
		doc["width"] = size
	}
	if _, has := doc["height"]; !has {
		doc["height"] = size
	}
	return nil
}

// migrateKitchenBays drops the authored kitchen parking limit. Kitchens and
// customer addresses hold any number of cars now, so `bays` is not just unused
// but rejected by strict decoding. Tier `add_kitchen` entities live as raw JSON
// and are rewritten too, so a stored city migrated once has no stale copy.
func migrateKitchenBays(doc map[string]any) error {
	strip := func(entity map[string]any) {
		delete(entity, "bays")
	}
	if kitchens, ok := doc["kitchens"].([]any); ok {
		for _, raw := range kitchens {
			if kitchen, ok := raw.(map[string]any); ok {
				strip(kitchen)
			}
		}
	}
	tiers, _ := doc["tiers"].([]any)
	for _, rawTier := range tiers {
		tier, _ := rawTier.(map[string]any)
		effects, _ := tier["effects"].([]any)
		for _, rawEffect := range effects {
			effect, _ := rawEffect.(map[string]any)
			if effect["type"] != "add_kitchen" {
				continue
			}
			entities, _ := effect["entities"].([]any)
			for _, rawEntity := range entities {
				if entity, ok := rawEntity.(map[string]any); ok {
					strip(entity)
				}
			}
		}
	}
	return nil
}

// MigrateCityJSON upgrades a city document to CitySchemaVersion and returns
// the upgraded bytes with the document's original version. A document already
// current is returned untouched. Input that is not a JSON object is returned
// as is with version 0: the strict decode that follows reports the real error.
func MigrateCityJSON(raw []byte) ([]byte, int, error) {
	var head struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return raw, 0, nil
	}
	from := head.SchemaVersion
	if from == 0 {
		from = 1
	}
	if from < 1 {
		return nil, from, fmt.Errorf("schema_version %d is invalid", head.SchemaVersion)
	}
	if from > CitySchemaVersion {
		return nil, from, fmt.Errorf("schema_version %d is newer than this server supports (%d)", from, CitySchemaVersion)
	}
	if from == CitySchemaVersion {
		return raw, from, nil
	}

	// UseNumber keeps integers and floats byte-exact through the round trip.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, from, err
	}
	for v := from; v < CitySchemaVersion; v++ {
		if err := cityMigrations[v-1](doc); err != nil {
			return nil, from, fmt.Errorf("migrate city schema v%d -> v%d: %w", v, v+1, err)
		}
	}
	doc["schema_version"] = json.Number(fmt.Sprint(CitySchemaVersion))
	out, err := json.Marshal(doc)
	if err != nil {
		return nil, from, err
	}
	return out, from, nil
}
