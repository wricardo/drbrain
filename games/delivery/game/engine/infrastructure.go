package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// BuildKind identifies the permanent change bought by a build command.
type BuildKind string

const (
	BuildCharger     BuildKind = "charger"
	BuildRoad        BuildKind = "road"
	BuildBridge      BuildKind = "bridge"
	BuildDepot       BuildKind = "depot"
	BuildChargingHub BuildKind = "charging_hub"
)

// Build is a player decision, replayed after the authored tier log. Charger
// overrides preserve the exact entity in saves written before unified builds.
type Build struct {
	Kind         BuildKind `json:"kind"`
	Pos          Position  `json:"pos"`
	Tick         int64     `json:"tick"`
	ID           string    `json:"id,omitempty"`
	Capacity     int       `json:"capacity,omitempty"`
	Rate         int       `json:"rate,omitempty"`
	PricePerTick *int      `json:"price_per_tick,omitempty"`
}

func cloneBuilds(builds []Build) []Build {
	if builds == nil {
		return nil
	}
	out := append([]Build(nil), builds...)
	for i := range out {
		if out[i].PricePerTick != nil {
			price := *out[i].PricePerTick
			out[i].PricePerTick = &price
		}
	}
	return out
}

// Build buys a permanent infrastructure change. Validation completes before
// terrain, entities, cash or the saved command log can change.
func (w *World) Build(pos Position, kind BuildKind) (Build, error) {
	price, err := w.checkBuild(pos, kind)
	if err != nil {
		return Build{}, err
	}
	build := Build{Kind: kind, Pos: pos, Tick: w.Tick}
	switch kind {
	case BuildCharger:
		build.ID, err = w.nextPlacedChargerID()
		build.Capacity = 1
	case BuildDepot:
		build.ID, err = w.nextBuiltDepotID()
	}
	if err != nil {
		return Build{}, err
	}
	if err := w.applyBuild(build); err != nil {
		return Build{}, err
	}
	w.Builds = append(w.Builds, build)
	w.recordCash(CashBuild, -price, nil, "", fmt.Sprintf("built %s at %s", kind, pos))
	w.emit(EventBuiltInfrastructure, nil, fmt.Sprintf("built %s at %s for $%d", kind, pos, price))
	return build, nil
}

// BuildPreview is a quote and the exact refusal a build command would return.
type BuildPreview struct {
	Price  int
	Valid  bool
	Reason string
}

// BuildPreview changes no gameplay state. Like other route queries it may warm
// derived route scratch space, so session callers must hold an exclusive lock.
func (w *World) BuildPreview(pos Position, kind BuildKind) BuildPreview {
	price, err := w.checkBuild(pos, kind)
	preview := BuildPreview{Price: price, Valid: err == nil}
	if err != nil {
		preview.Reason = err.Error()
	}
	return preview
}

func (w *World) checkBuild(pos Position, kind BuildKind) (int, error) {
	price, priceErr := w.buildPrice(pos, kind)
	if err := w.guard(); err != nil {
		return price, err
	}
	if priceErr != nil {
		return price, priceErr
	}
	if kind == BuildCharger {
		if !w.Unlocked(MechChargingPurchase) && !(w.infrastructureCfg != nil && w.infrastructureCfg.Enabled && w.Unlocked(MechInfrastructure)) {
			return price, errLocked("building chargers")
		}
	} else {
		if err := w.requireMechanic(MechInfrastructure, "building infrastructure"); err != nil {
			return price, err
		}
		if !w.infrastructureCfg.Enabled {
			return price, fmt.Errorf("infrastructure building is disabled in this city")
		}
	}
	if err := w.validateBuild(pos, kind); err != nil {
		return price, err
	}
	if !w.canSpend(price) {
		return price, fmt.Errorf("%s costs $%d, you have $%d", kind, price, w.Ledger.Money)
	}
	return price, nil
}

func (w *World) buildPrice(pos Position, kind BuildKind) (int, error) {
	if w.infrastructureCfg == nil {
		return 0, fmt.Errorf("this city does not sell infrastructure")
	}
	prices := w.infrastructureCfg.Prices
	var base int
	switch kind {
	case BuildCharger:
		base = prices.Charger
	case BuildRoad:
		base = prices.RoadGround
		if terrain, _ := w.City.At(pos); terrain == BuildingTile {
			base = prices.RoadDemolish
		}
	case BuildBridge:
		base = prices.Bridge
	case BuildDepot:
		base = prices.Depot
	case BuildChargingHub:
		base = prices.ChargingHub
	default:
		return 0, fmt.Errorf("unknown build kind %q", kind)
	}
	return int(math.Ceil(float64(base) * w.CostMultiplier())), nil
}

func (w *World) validateBuild(pos Position, kind BuildKind) error {
	terrain, ok := w.City.At(pos)
	if !ok {
		return fmt.Errorf("%s is off the %dx%d grid", pos, w.City.Width, w.City.Height)
	}
	if w.City.IsHidden(pos) {
		return fmt.Errorf("%s is unexplored; builds require revealed tiles", pos)
	}
	if w.ClosedAt(pos) {
		return fmt.Errorf("%s is closed right now", pos)
	}
	w.ensureDisruptions()
	for _, disruption := range w.disruptions {
		if disruption.Kind != DisruptionClosure || !disruption.ForecastAt(w.Tick) {
			continue
		}
		for _, tile := range disruption.Tiles {
			if tile == pos {
				return fmt.Errorf("%s is reserved for announced street closure %s", pos, disruption.ID)
			}
		}
	}
	if kind != BuildChargingHub && w.City.hasEntityAt(pos) {
		return fmt.Errorf("%s is already occupied by an entity", pos)
	}
	if kind != BuildChargingHub && w.carsAt(pos) > 0 {
		return fmt.Errorf("a car is standing on %s", pos)
	}
	if site, err := w.futureBuildSite(pos, ""); err != nil {
		return err
	} else if site != "" {
		return fmt.Errorf("%s is reserved for future city site %s", pos, site)
	}
	switch kind {
	case BuildCharger:
		if terrain != RoadTile && terrain != GroundTile {
			return fmt.Errorf("%s is %s; a charger needs an open road or ground tile", pos, terrain)
		}
		limit := w.infrastructureCfg.Limits.Chargers
		if limit <= 0 || w.buildCount(BuildCharger) >= limit {
			return fmt.Errorf("at most %d chargers can be built in this city", limit)
		}
	case BuildRoad:
		if terrain != GroundTile && terrain != BuildingTile {
			return fmt.Errorf("%s is %s; a road requires ground or a building tile", pos, terrain)
		}
	case BuildBridge:
		if terrain != WaterTile {
			return fmt.Errorf("%s is %s; a bridge requires water", pos, terrain)
		}
		horizontal := w.RouteWalkable(Position{pos.X - 1, pos.Y}) && w.RouteWalkable(Position{pos.X + 1, pos.Y})
		vertical := w.RouteWalkable(Position{pos.X, pos.Y - 1}) && w.RouteWalkable(Position{pos.X, pos.Y + 1})
		if !horizontal && !vertical {
			return fmt.Errorf("%s needs passable tiles on two opposite sides for a bridge", pos)
		}
	case BuildDepot:
		if terrain != RoadTile {
			return fmt.Errorf("%s is %s; a depot requires a road tile", pos, terrain)
		}
	case BuildChargingHub:
		found := false
		for _, depot := range w.City.Depots {
			if depot.Pos != pos {
				continue
			}
			found = true
			if depot.ChargeSlots <= 0 {
				return fmt.Errorf("depot %s already has unlimited charge slots", depot.ID)
			}
		}
		if !found || terrain != DepotTile {
			return fmt.Errorf("%s needs an existing depot for a charging hub", pos)
		}
		levels := 0
		for _, build := range w.Builds {
			if build.Kind == BuildChargingHub && build.Pos == pos {
				levels++
			}
		}
		if levels >= w.infrastructureCfg.Limits.HubLevels {
			return fmt.Errorf("at most %d charging hub levels per depot", w.infrastructureCfg.Limits.HubLevels)
		}
	default:
		return fmt.Errorf("unknown build kind %q", kind)
	}
	if !w.reachableFromDepot(pos) {
		return fmt.Errorf("%s cannot be reached from the main depot after building", pos)
	}
	return nil
}

func (w *World) buildCount(kind BuildKind) int {
	count := 0
	for _, build := range w.Builds {
		if build.Kind == kind {
			count++
		}
	}
	return count
}

func (w *World) nextBuiltDepotID() (string, error) {
	for n := 1; ; n++ {
		id := fmt.Sprintf("d_p%d", n)
		taken := false
		for _, depot := range w.City.Depots {
			if strings.EqualFold(id, depot.ID) {
				taken = true
				break
			}
		}
		site, err := w.futureBuildSite(Position{-1, -1}, id)
		if err != nil {
			return "", err
		}
		if !taken && site == "" {
			return id, nil
		}
	}
}

// applyBuild deliberately does not re-run purchase-time gates. Later tiers may
// rewrite terrain beneath a saved build; replay must restore the paid decision.
func (w *World) applyBuild(build Build) error {
	if build.Kind != BuildChargingHub && w.City.hasEntityAt(build.Pos) {
		return fmt.Errorf("paid %s at %s conflicts with an existing entity", build.Kind, build.Pos)
	}
	switch build.Kind {
	case BuildCharger:
		for _, charger := range w.City.Chargers {
			if strings.EqualFold(charger.ID, build.ID) {
				return fmt.Errorf("paid charger ID %q conflicts with an existing charger", build.ID)
			}
		}
		_, err := w.installCharger(ChargerConfig{
			ID: build.ID, Pos: build.Pos, Capacity: build.Capacity,
			Rate: build.Rate, PricePerTick: build.PricePerTick,
		})
		return err
	case BuildRoad, BuildBridge:
		return w.City.SetTerrain(build.Pos, RoadTile)
	case BuildDepot:
		for _, depot := range w.City.Depots {
			if strings.EqualFold(depot.ID, build.ID) {
				return fmt.Errorf("paid depot ID %q conflicts with an existing depot", build.ID)
			}
		}
		if err := w.City.SetTerrain(build.Pos, DepotTile); err != nil {
			return err
		}
		w.City.Depots = append(w.City.Depots, Depot{ID: build.ID, Pos: build.Pos, ChargeSlots: 2})
		return nil
	case BuildChargingHub:
		for i := range w.City.Depots {
			if w.City.Depots[i].Pos == build.Pos {
				w.City.Depots[i].ChargeSlots += 2
				return nil
			}
		}
		return fmt.Errorf("charging hub has no depot at %s", build.Pos)
	default:
		return fmt.Errorf("unknown build kind %q", build.Kind)
	}
}

// restoreBuilds converts the retired placed_chargers representation once, then
// replays only the unified log. It never charges money or emits duplicate events.
func (w *World) restoreBuilds(builds []Build, legacy []ChargerConfig) error {
	w.Builds = cloneBuilds(builds)
	if len(legacy) > 0 {
		if len(builds) > 0 {
			return fmt.Errorf("save contains both builds and retired placed_chargers")
		}
		w.Builds = make([]Build, 0, len(legacy))
		for _, charger := range legacy {
			build := Build{Kind: BuildCharger, Pos: charger.Pos, ID: charger.ID, Capacity: charger.Capacity, Rate: charger.Rate}
			if charger.PricePerTick != nil {
				price := *charger.PricePerTick
				build.PricePerTick = &price
			}
			w.Builds = append(w.Builds, build)
		}
	}
	for i, build := range w.Builds {
		if err := w.applyBuild(build); err != nil {
			return fmt.Errorf("restore build %d (%s): %w", i, build.Kind, err)
		}
	}
	return nil
}

// applyTierEffectsWithBuilds peels the paid overlay before authored effects and
// restores it afterward. In particular, upgrade_depot sets an absolute base slot
// count, so subtracting hub levels after the effect would erase paid capacity.
// The caller owns the throwaway city: any collision leaves the live city intact.
func (w *World) applyTierEffectsWithBuilds(city *City, effects []TierEffect) error {
	for _, build := range w.Builds {
		if build.Kind != BuildChargingHub {
			continue
		}
		for i := range city.Depots {
			if city.Depots[i].Pos == build.Pos {
				city.Depots[i].ChargeSlots -= 2
				break
			}
		}
	}
	for _, build := range w.Builds {
		switch build.Kind {
		case BuildCharger:
			for i, charger := range city.Chargers {
				if charger.ID == build.ID && charger.Pos == build.Pos {
					city.Chargers = append(city.Chargers[:i], city.Chargers[i+1:]...)
					break
				}
			}
		case BuildDepot:
			for i, depot := range city.Depots {
				if depot.ID == build.ID && depot.Pos == build.Pos {
					city.Depots = append(city.Depots[:i], city.Depots[i+1:]...)
					break
				}
			}
		}
	}
	if err := city.applyEffects(effects); err != nil {
		return err
	}
	probe := World{City: city}
	for i, build := range w.Builds {
		if err := probe.applyBuild(build); err != nil {
			return fmt.Errorf("paid build %d overlay: %w", i, err)
		}
	}
	return nil
}

// Future entity sites are reserved, not their surrounding terrain. Otherwise a
// permanent paid depot could make a mandatory authored expansion unrecoverable.
func (w *World) futureBuildSite(pos Position, id string) (string, error) {
	for i := len(w.TierLog); i < min(w.authoredTierCount, len(w.tiers)); i++ {
		tier := w.tiers[i]
		for _, effect := range tier.Effects {
			switch effect.Type {
			case EffectAddKitchen, EffectAddCustomer, EffectAddDepot, EffectAddCharger:
			default:
				continue
			}
			for _, raw := range effect.Entities {
				var site struct {
					ID  string   `json:"id"`
					Pos Position `json:"pos"`
				}
				if err := json.Unmarshal(raw, &site); err != nil {
					return "", fmt.Errorf("future city site in tier %q: %w", tier.Title, err)
				}
				if site.Pos == pos || id != "" && strings.EqualFold(site.ID, id) {
					return fmt.Sprintf("%q in tier %q", site.ID, tier.Title), nil
				}
			}
		}
	}
	return "", nil
}
