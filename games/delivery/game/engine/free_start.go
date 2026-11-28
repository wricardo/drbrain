package engine

import "sort"

// FreeStartTier returns a tier 0 that unlocks every mechanic cfg actually
// configures. It is the ladder a city gets when its document carries none,
// which the v11→v12 migration and every synthetic fixture rely on.
//
// The rule mirrors what a city enabled while tierless cities were legal:
// charger purchases and decline always, transfer never (it needs an explicit
// unlock), and each optional mechanic only when its block exists. Nothing a
// document did not author becomes available.
func FreeStartTier(cfg *CityConfig) TierConfig {
	unlocks := []string{string(MechChargingPurchase), string(MechDecline)}
	add := func(m Mechanic) { unlocks = append(unlocks, string(m)) }
	if cfg.Satisfaction != nil {
		add(MechSatisfaction)
	}
	if cfg.Reputation != nil {
		add(MechDistrictRep)
	}
	if cfg.Calendar != nil {
		add(MechCalendar)
	}
	if cfg.Economy != nil {
		add(MechEconomy)
	}
	if cfg.Credit != nil {
		add(MechCredit)
	}
	if cfg.Automation != nil {
		add(MechRoutePlanner)
	}
	if cfg.Procedural != nil {
		add(MechProcedural)
	}
	if cfg.Contracts != nil {
		add(MechContracts)
	}
	if cfg.Disruptions != nil {
		add(MechDisruptions)
	}
	if cfg.Infrastructure != nil && cfg.Infrastructure.Enabled {
		add(MechInfrastructure)
	}
	for _, class := range cfg.CarClasses {
		if class.LaneAccess || class.IgnoresClosures || len(class.RestrictedTerrain) > 0 || len(class.PeakBannedDistricts) > 0 {
			add(MechVehicleAccess)
			break
		}
	}
	// Map iteration order is random, so the kinds are sorted by mechanic name:
	// the migration produces bytes, and equal input must give equal output.
	var kinds []string
	seen := map[Mechanic]bool{}
	for _, rule := range cfg.OrderKinds {
		if rule.Mechanic == "" || seen[rule.Mechanic] || !knownMechanics[rule.Mechanic] {
			continue
		}
		seen[rule.Mechanic] = true
		kinds = append(kinds, string(rule.Mechanic))
	}
	sort.Strings(kinds)
	unlocks = append(unlocks, kinds...)
	for _, kitchen := range cfg.Kitchens {
		if len(kitchen.PrepTicks) > 0 {
			add(MechKitchenPrep)
			break
		}
	}
	return TierConfig{ID: "t00_start", Title: "Start", Unlocks: unlocks}
}
