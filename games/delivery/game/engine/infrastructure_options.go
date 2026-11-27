package engine

import "math"

// InfrastructureOption describes a build kind without choosing a tile. Preview
// remains authoritative for affordability, reachability and placement refusals.
type InfrastructureOption struct {
	Kind              BuildKind
	BasePrice         int
	Price             int
	BaseDemolishPrice int
	DemolishPrice     int
	Enabled           bool
	Unlocked          bool
	Limited           bool
	Limit             int
	Count             int
	LimitPerDepot     bool
	DepotLevels       []DepotHubLevel
}

// DepotHubLevel reports paid hub levels; authored charge slots are not levels.
type DepotHubLevel struct {
	DepotID string
	Pos     Position
	Levels  int
}

// InfrastructureOptions returns isolated catalogue values. Count is the total
// bought of each kind; a hub's Limit applies to each DepotLevels row separately.
// Enabled is configuration permission, independent of progression and cash.
func (w *World) InfrastructureOptions() []InfrastructureOption {
	cfg := w.infrastructureCfg
	if cfg == nil {
		return nil
	}
	levels := make([]DepotHubLevel, len(w.City.Depots))
	for i, depot := range w.City.Depots {
		levels[i] = DepotHubLevel{DepotID: depot.ID, Pos: depot.Pos}
	}
	var counts [5]int
	for _, build := range w.Builds {
		switch build.Kind {
		case BuildCharger:
			counts[0]++
		case BuildRoad:
			counts[1]++
		case BuildBridge:
			counts[2]++
		case BuildDepot:
			counts[3]++
		case BuildChargingHub:
			counts[4]++
			for i := range levels {
				if levels[i].Pos == build.Pos {
					levels[i].Levels++
					break
				}
			}
		}
	}
	unlocked := w.Unlocked(MechInfrastructure)
	options := []InfrastructureOption{
		{Kind: BuildCharger, BasePrice: cfg.Prices.Charger, Enabled: cfg.Limits.Chargers > 0,
			Unlocked: w.Unlocked(MechChargingPurchase) || cfg.Enabled && unlocked,
			Limited:  true, Limit: cfg.Limits.Chargers},
		{Kind: BuildRoad, BasePrice: cfg.Prices.RoadGround, BaseDemolishPrice: cfg.Prices.RoadDemolish, Enabled: cfg.Enabled, Unlocked: unlocked},
		{Kind: BuildBridge, BasePrice: cfg.Prices.Bridge, Enabled: cfg.Enabled, Unlocked: unlocked},
		{Kind: BuildDepot, BasePrice: cfg.Prices.Depot, Enabled: cfg.Enabled, Unlocked: unlocked},
		{Kind: BuildChargingHub, BasePrice: cfg.Prices.ChargingHub, Enabled: cfg.Enabled && cfg.Limits.HubLevels > 0,
			Unlocked: unlocked, Limited: true, Limit: cfg.Limits.HubLevels, LimitPerDepot: true, DepotLevels: levels},
	}
	multiplier := w.CostMultiplier()
	for i := range options {
		options[i].Price = int(math.Ceil(float64(options[i].BasePrice) * multiplier))
		options[i].DemolishPrice = int(math.Ceil(float64(options[i].BaseDemolishPrice) * multiplier))
		options[i].Count = counts[i]
	}
	return options
}
