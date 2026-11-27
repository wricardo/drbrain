package engine

import (
	"bytes"
	"encoding/json"
	"strings"
)

// decodeRequiredConfig distinguishes an authored zero from a missing knob.
// Go literals have no missing fields; only JSON documents need presence checks.
func decodeRequiredConfig(raw []byte, dst any, required ...string) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	var missing []string
	for _, path := range required {
		parts := strings.Split(path, ".")
		current := fields
		for i, key := range parts {
			value, exists := current[key]
			if !exists || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				missing = append(missing, path)
				break
			}
			if i < len(parts)-1 {
				var nested map[string]json.RawMessage
				if err := json.Unmarshal(value, &nested); err != nil {
					return nil, err
				}
				current = nested
			}
		}
	}
	return missing, nil
}

// UnmarshalJSON records which required knobs are absent. The decode itself is
// still strict (unknown fields refuse the document); the field list is what
// lets the loader report "credit.interest_rate is required" instead of
// silently accepting a zero that would break pacing. Required: weight.*,
// min_size, max_size, deadline_mult, pay_mult, plus the knobs the chosen
// Mechanic uses (express/vip/cold/scheduled/batch).
func (c *OrderKindConfig) UnmarshalJSON(raw []byte) error {
	type plain OrderKindConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "weight.base", "weight.per_p", "weight.min", "weight.max", "min_size", "max_size", "deadline_mult", "pay_mult")
	if err != nil {
		return err
	}
	if value.SizeByP != nil {
		more, err := decodeRequiredConfig(raw, &value, "size_by_p.base", "size_by_p.per_p", "size_by_p.min", "size_by_p.max")
		if err != nil {
			return err
		}
		missing = append(missing, more...)
	}
	var kindFields []string
	switch value.Mechanic {
	case MechExpress:
		kindFields = []string{"late_penalty_extra", "min_district_rate"}
	case MechVIP:
		kindFields = []string{"on_time_bonus", "expire_penalty", "max_open", "min_district_rate", "min_satisfaction"}
	case MechColdChain:
		kindFields = []string{"max_cargo_ticks"}
	case MechScheduled:
		kindFields = []string{"lead_min", "lead_max", "window_ticks"}
	case MechBatch:
		kindFields = []string{"drops_min", "drops_max", "bonus_share"}
	}
	if len(kindFields) > 0 {
		extra, err := decodeRequiredConfig(raw, &value, kindFields...)
		if err != nil {
			return err
		}
		missing = append(missing, extra...)
	}
	*c = OrderKindConfig(value)
	c.missing = missing
	return nil
}

// UnmarshalJSON records missing knobs for the loader. Required: credit_base,
// credit_per_tier, interest_rate (all three, even when zero is legal).
func (c *CreditConfig) UnmarshalJSON(raw []byte) error {
	type plain CreditConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "credit_base", "credit_per_tier", "interest_rate")
	*c = CreditConfig(value)
	c.missing = missing
	return err
}

// UnmarshalJSON records missing knobs for the loader. Required:
// route_planner_price, route_planner_per_day, recharge_to, idle_return_depot,
// charge_margin. An explicit false is a valid authored value for
// idle_return_depot, so it too must be present rather than omitted.
func (c *AutomationConfig) UnmarshalJSON(raw []byte) error {
	type plain AutomationConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "route_planner_price", "route_planner_per_day", "recharge_to", "idle_return_depot", "charge_margin")
	if err == nil && value.MaxRules > 0 {
		var more []string
		more, err = decodeRequiredConfig(raw, &value, "dispatcher_price", "dispatcher_per_day", "max_rules")
		missing = append(missing, more...)
	}
	*c = AutomationConfig(value)
	c.missing = missing
	return err
}

// UnmarshalJSON records missing knobs for the loader. Required: chunk_size,
// chunks_per_tier, license_base, license_growth, min_ticks_in_tier,
// council_grace_ticks, forced_fee_share, water_from_tier, max_attempts and the
// three nested blocks (customers, kitchens, chargers), which are then decoded
// with their own presence checks.
func (c *ProceduralConfig) UnmarshalJSON(raw []byte) error {
	type plain ProceduralConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "chunk_size", "chunks_per_tier", "license_base", "license_growth", "min_ticks_in_tier", "council_grace_ticks", "forced_fee_share", "customers", "kitchens", "chargers", "water_from_tier", "max_attempts")
	*c = ProceduralConfig(value)
	c.missing = missing
	return err
}

// UnmarshalJSON records missing knobs for the loader. Required: min, max,
// interval_min, interval_max, jitter.
func (c *ProceduralCustomersConfig) UnmarshalJSON(raw []byte) error {
	type plain ProceduralCustomersConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "min", "max", "interval_min", "interval_max", "jitter")
	*c = ProceduralCustomersConfig(value)
	c.missing = missing
	return err
}

// UnmarshalJSON records missing knobs for the loader. Required: min, max,
// menu_min, menu_max.
func (c *ProceduralKitchensConfig) UnmarshalJSON(raw []byte) error {
	type plain ProceduralKitchensConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "min", "max", "menu_min", "menu_max")
	*c = ProceduralKitchensConfig(value)
	c.missing = missing
	return err
}

// UnmarshalJSON records missing knobs for the loader. Required: min, max.
func (c *ProceduralChargersConfig) UnmarshalJSON(raw []byte) error {
	type plain ProceduralChargersConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value, "min", "max")
	*c = ProceduralChargersConfig(value)
	c.missing = missing
	return err
}

func missingConfigSuggestion(prefix, field string) string {
	switch field {
	case "credit_base", "route_planner_price":
		return "500"
	case "credit_per_tier":
		return "250"
	case "interest_rate":
		return "0.05"
	case "recharge_to":
		return "0.9"
	case "idle_return_depot":
		return "false"
	case "charge_margin":
		return "3"
	case "chunk_size":
		return "11"
	case "license_base":
		return "4000"
	case "license_growth":
		return "1.35"
	case "min_ticks_in_tier":
		return "2400"
	case "council_grace_ticks":
		return "4800"
	case "forced_fee_share":
		return "0.5"
	case "customers":
		return `{"min":3,"max":6,"interval_min":45,"interval_max":80,"jitter":15}`
	case "kitchens":
		return `{"min":1,"max":1,"menu_min":1,"menu_max":1}`
	case "chargers":
		return `{"min":0,"max":1}`
	case "water_from_tier":
		return "15"
	case "max_attempts":
		return "8"
	case "interval_min":
		return "45"
	case "interval_max":
		return "80"
	case "jitter":
		return "15"
	case "max_size":
		return "3"
	case "size_by_p.base", "size_by_p.min":
		return "8"
	case "size_by_p.per_p":
		return "4"
	case "size_by_p.max":
		return "40"
	case "min":
		if prefix == "procedural.customers" {
			return "3"
		}
		if prefix == "procedural.chargers" {
			return "0"
		}
		return "1"
	case "max":
		if prefix == "procedural.customers" {
			return "6"
		}
		return "1"
	case "route_planner_per_day", "weight.per_p":
		return "0"
	default:
		return "1"
	}
}
