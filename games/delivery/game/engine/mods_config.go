package engine

import (
	"fmt"
	"slices"
)

// validateVehicleModsConfig checks the optional vehicle_mods block: prices,
// class names, exclusion references and effect magnitudes. A typo in a class or
// an exclusion must fail the load, not produce a mod that silently fits nothing
// or excludes nothing.
func validateVehicleModsConfig(cfg *CityConfig) []string {
	if cfg.VehicleMods == nil {
		return nil
	}
	var problems []string
	if len(cfg.VehicleMods.Mods) == 0 {
		problems = append(problems, "vehicle_mods.mods must contain at least one mod (suggested: extended_battery)")
	}
	for id, mod := range cfg.VehicleMods.Mods {
		prefix := "vehicle_mods.mods." + id
		if mod.Name == "" {
			problems = append(problems, prefix+".name is required")
		}
		if mod.Price < 0 {
			problems = append(problems, prefix+".price must be >= 0 (suggested 150)")
		}
		if mod.RemovalPrice < 0 {
			problems = append(problems, prefix+".removal_price must be >= 0 (suggested 50)")
		}
		if mod.ResalePenaltyShare < 0 || mod.ResalePenaltyShare > 0.9 {
			problems = append(problems, prefix+".resale_penalty_share must be in [0, 0.9] (suggested 0.1)")
		}
		for _, class := range mod.Classes {
			if _, ok := cfg.CarClasses[class]; !ok {
				problems = append(problems, fmt.Sprintf("%s.classes names unknown car class %q", prefix, class))
			}
		}
		for _, other := range mod.Excludes {
			if _, ok := cfg.VehicleMods.Mods[other]; !ok {
				problems = append(problems, fmt.Sprintf("%s.excludes names unknown mod %q", prefix, other))
			}
			if other == id {
				problems = append(problems, prefix+".excludes must not name itself")
			}
		}
		problems = append(problems, validateModEffects(prefix+".effects", mod.Effects)...)
	}
	// A mod nobody can exclude and that excludes nothing is fine; what is not
	// fine is a pair that excludes one another only on one side, because the
	// fit order would then decide which one is allowed.
	for id, mod := range cfg.VehicleMods.Mods {
		for _, other := range mod.Excludes {
			if peer, ok := cfg.VehicleMods.Mods[other]; ok && !slices.Contains(peer.Excludes, id) {
				problems = append(problems, fmt.Sprintf(
					"vehicle_mods.mods.%s excludes %q but %q does not exclude it (exclusions must be mutual)",
					id, other, other))
			}
		}
	}
	return problems
}

// validateModEffects keeps every percentage in a range where it cannot erase a
// stat or invert it, and keeps the terrain lists to known terrain names.
func validateModEffects(prefix string, e VehicleModEffects) []string {
	var problems []string
	for _, knob := range []struct {
		name  string
		value int
	}{
		{"capacity_pct", e.CapacityPct},
		{"max_battery_pct", e.MaxBatteryPct},
		{"wage_pct", e.WagePct},
		{"maintenance_pct", e.MaintenancePct},
		{"aging_steps_pct", e.AgingStepsPct},
		{"charge_rate_pct", e.ChargeRatePct},
		{"charge_price_pct", e.ChargePricePct},
	} {
		if knob.value < -90 || knob.value > 200 {
			problems = append(problems, fmt.Sprintf("%s.%s must be in [-90, 200] (suggested 50)", prefix, knob.name))
		}
	}
	if e.StepCostDelta < -10 || e.StepCostDelta > 10 {
		problems = append(problems, prefix+".step_cost_delta must be in [-10, 10] (suggested 1)")
	}
	for _, terrain := range append(append([]string(nil), e.RestrictedTerrainAdd...), e.RestrictedTerrainRemove...) {
		if !terrainBlocked(terrain) {
			problems = append(problems, fmt.Sprintf("%s names unknown terrain %q", prefix, terrain))
		}
	}
	return problems
}

// terrainBlocked reports whether name is a terrain a class restriction can
// name. It mirrors the loader's own check so a mod cannot restrict a class by a
// name the base class validation would reject.
func terrainBlocked(name string) bool {
	switch CellType(name) {
	case WaterTile, BuildingTile, RoadTile, LaneTile, GroundTile, DepotTile, ChargerTile, KitchenTile, HouseTile:
		return true
	}
	return false
}
