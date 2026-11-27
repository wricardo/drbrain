package engine

import "fmt"

// InfrastructureConfig keeps charger purchases independent of the optional
// network-building mechanic. Migrated cities leave Enabled false.
type InfrastructureConfig struct {
	Enabled bool                 `json:"enabled"`
	Prices  InfrastructurePrices `json:"prices"`
	Limits  InfrastructureLimits `json:"limits"`

	missing []string
}

// InfrastructurePrices are base dollars before the pressure cost multiplier.
type InfrastructurePrices struct {
	Charger      int `json:"charger"`
	RoadGround   int `json:"road_ground"`
	RoadDemolish int `json:"road_demolish"`
	Bridge       int `json:"bridge"`
	Depot        int `json:"depot"`
	ChargingHub  int `json:"charging_hub"`
}

// InfrastructureLimits bounds standalone charger count and hub levels per depot.
type InfrastructureLimits struct {
	Chargers  int `json:"chargers"`
	HubLevels int `json:"hub_levels"`
}

func cloneInfrastructureConfig(cfg *InfrastructureConfig) *InfrastructureConfig {
	if cfg == nil {
		return nil
	}
	copy := *cfg
	copy.missing = append([]string(nil), cfg.missing...)
	return &copy
}

// UnmarshalJSON records missing knobs for the loader. Required: enabled,
// prices.charger, prices.road_ground, prices.road_demolish, prices.bridge,
// prices.depot, prices.charging_hub, limits.chargers, limits.hub_levels. The
// prices are base dollars before the pressure cost multiplier is applied;
// omitted them rather than zeroing a price the player would be charged.
func (cfg *InfrastructureConfig) UnmarshalJSON(raw []byte) error {
	type plain InfrastructureConfig
	var value plain
	missing, err := decodeRequiredConfig(raw, &value,
		"enabled", "prices.charger", "prices.road_ground", "prices.road_demolish",
		"prices.bridge", "prices.depot", "prices.charging_hub", "limits.chargers", "limits.hub_levels")
	*cfg = InfrastructureConfig(value)
	cfg.missing = missing
	return err
}

func validateInfrastructureConfig(cfg *CityConfig) []string {
	if cfg.Infrastructure == nil {
		return nil
	}
	settings := cfg.Infrastructure
	var problems []string
	for _, field := range settings.missing {
		suggested := "0"
		if field == "enabled" {
			suggested = "false"
		}
		problems = append(problems, fmt.Sprintf("infrastructure.%s is required (suggested %s)", field, suggested))
	}
	for _, knob := range []struct {
		name      string
		value     int
		suggested int
	}{
		{"prices.charger", settings.Prices.Charger, 150},
		{"prices.road_ground", settings.Prices.RoadGround, 50},
		{"prices.road_demolish", settings.Prices.RoadDemolish, 150},
		{"prices.bridge", settings.Prices.Bridge, 300},
		{"prices.depot", settings.Prices.Depot, 500},
		{"prices.charging_hub", settings.Prices.ChargingHub, 250},
		{"limits.chargers", settings.Limits.Chargers, 6},
		{"limits.hub_levels", settings.Limits.HubLevels, 3},
	} {
		if knob.value < 0 {
			problems = append(problems, fmt.Sprintf("infrastructure.%s must be >= 0 (suggested %d)", knob.name, knob.suggested))
		}
	}
	return problems
}
