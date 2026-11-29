package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

// DisruptionKind identifies a forecast shock and its temporary effect.
type DisruptionKind string

const (
	DisruptionClosure  DisruptionKind = "closure"
	DisruptionStorm    DisruptionKind = "storm"
	DisruptionOutage   DisruptionKind = "outage"
	DisruptionFestival DisruptionKind = "festival"
	DisruptionStrike   DisruptionKind = "strike"
)

var disruptionKinds = [...]DisruptionKind{DisruptionClosure, DisruptionStorm, DisruptionOutage, DisruptionFestival, DisruptionStrike}

// Disruption is derived from the seed and the tier history at its window's
// opening. Neither forecasts nor active effects belong in SavedState.
type Disruption struct {
	ID           string
	Kind         DisruptionKind
	AnnounceTick int64
	StartTick    int64
	EndTick      int64
	Tiles        []Position
	District     string
	KitchenID    string
}

// ActiveAt reports whether the disruption is in effect at tick: the window is
// half-open, StartTick <= tick < EndTick, so the shock is live on its start
// tick and already over on its end tick. Same convention as Closure.ActiveAt.
func (d Disruption) ActiveAt(tick int64) bool { return d.StartTick <= tick && tick < d.EndTick }

// ForecastAt reports whether the disruption has been announced but not started
// at tick: AnnounceLeadTicks early, the window is AnnounceTick <= tick <
// StartTick. At tick == StartTick the shock is active, not merely forecast, so
// a client shows one banner, not two.
func (d Disruption) ForecastAt(tick int64) bool { return d.AnnounceTick <= tick && tick < d.StartTick }

// A window sees completed ticks only. A tier purchased during its opening tick
// must not rewrite a forecast already shown before the purchase. Tier zero is
// the sole exception because it exists before the first command.
func (w *World) disruptionHistory(tick int64) []TierApplied {
	n := 0
	for _, entry := range w.TierLog {
		if entry.Tick >= tick && !(entry.Tick == 0 && entry.Index == 0) {
			break
		}
		n++
	}
	return w.TierLog[:n]
}

func (w *World) disruptionWindowContext(tick int64) (int, float64, bool) {
	log := w.disruptionHistory(tick)
	tier, start := 0, int64(0)
	if len(log) > 0 {
		tier, start = len(log)-1, log[len(log)-1].Tick
	}
	unlocked := false
	for _, entry := range log {
		if entry.Skipped || entry.Index >= len(w.tiers) {
			continue
		}
		for _, mechanic := range w.tiers[entry.Index].Unlocks {
			if Mechanic(mechanic) == MechDisruptions {
				unlocked = true
			}
		}
	}
	pressure := float64(tier)
	if w.ticksPerMonth > 0 {
		pressure += w.pressureCfg.AlphaPerMonth * float64(tick-start) / float64(w.ticksPerMonth)
	}
	rate := w.pressureCfg.Curves.DisruptionRate.At(pressure)
	// The current ascension aggregate may include later tiers. Rebuild only
	// this historical aggregate; never let a new modifier reroll old events.
	if w.ascensionCfg != nil && len(log) != len(w.TierLog) {
		probe := *w
		probe.TierLog = log
		probe.rebuildAscension()
		rate = probe.ascensionCurve("disruption_rate", rate)
	} else {
		rate = w.ascensionCurve("disruption_rate", rate)
	}
	return tier, max(0, rate), unlocked
}

func (w *World) disruptionCityAt(tick int64) *City {
	if w.disruptionBase == nil {
		return w.City.Clone()
	}
	city := w.disruptionBase.Clone()
	for _, entry := range w.disruptionHistory(tick) {
		if entry.Skipped || entry.Index >= len(w.tiers) {
			continue
		}
		// Applied tiers have already passed validation. Replay into an owned
		// clone, never the immutable baseline shared with contracts.
		if err := city.applyEffects(w.tiers[entry.Index].Effects); err != nil {
			return nil
		}
	}
	n := 0
	for _, build := range w.Builds {
		if build.Tick >= tick {
			break
		}
		n++
	}
	if n > 0 {
		probe := World{City: city}
		if err := probe.restoreBuilds(w.Builds[:n], nil); err != nil {
			return nil
		}
	}
	return city
}

func (w *World) rawDisruptionTiming(window int64) []Disruption {
	cfg := w.disruptionsCfg
	at := window * int64(cfg.WindowTicks)
	tier, rate, unlocked := w.disruptionWindowContext(at)
	if !unlocked || rate <= 0 {
		return nil
	}
	const resolution = 1 << 53
	count := int(math.Floor(rate))
	if float64(Roll(w.Seed, at, "disruption:count", resolution))/resolution < rate-float64(count) {
		count++
	}
	if count == 0 {
		return nil
	}
	var weights [len(disruptionKinds)]float64
	total := 0.0
	for i, kind := range disruptionKinds {
		if settings := cfg.kind(kind); settings != nil && tier >= settings.FromTier {
			weights[i] = settings.Weight
			total += settings.Weight
		}
	}
	if total <= 0 {
		return nil
	}
	var out []Disruption
	for i := range count {
		id := fmt.Sprintf("dis_%d_%d", window, i)
		roll := float64(Roll(w.Seed, at, id+":kind", resolution)) / resolution * total
		kind := DisruptionKind("")
		for j, weight := range weights {
			if weight > 0 && roll < weight {
				kind = disruptionKinds[j]
				break
			}
			roll -= weight
		}
		settings := cfg.kind(kind)
		if settings == nil {
			continue
		}
		announce := at + int64(Roll(w.Seed, at, id+":announce", cfg.WindowTicks))
		start := announce + int64(cfg.AnnounceLeadTicks)
		d := Disruption{ID: id, Kind: kind, AnnounceTick: announce, StartTick: start,
			EndTick: start + int64(RollRange(w.Seed, at, id+":duration", settings.DurationMin, settings.DurationMax))}
		out = append(out, d)
	}
	return out
}

func (w *World) rawDisruptionWindow(window int64) []Disruption {
	return w.disruptionTargets(w.rawDisruptionTiming(window))
}

func (w *World) disruptionTargets(timing []Disruption) []Disruption {
	cfg := w.disruptionsCfg
	var out []Disruption
	var city *City
	var previousWindow int64 = -1
	for _, scheduled := range timing {
		d := scheduled
		window := d.AnnounceTick / int64(cfg.WindowTicks)
		at := window * int64(cfg.WindowTicks)
		targetAt := at
		// Count, kind and timing use window-opening history. Only closure
		// geometry sees completed decisions up to its announcement.
		if d.Kind == DisruptionClosure {
			targetAt = d.AnnounceTick
		}
		if d.Kind == DisruptionClosure {
			city = w.disruptionCityAt(targetAt)
			previousWindow = -1
		} else if previousWindow != window {
			city = w.disruptionCityAt(targetAt)
			previousWindow = window
		}
		if city == nil {
			continue
		}
		probe := World{City: city, Seed: w.Seed, tiers: w.tiers,
			authoredTierCount: w.authoredTierCount, TierLog: w.disruptionHistory(targetAt)}
		if !probe.disruptionTarget(&d, cfg, at) {
			continue
		}
		out = append(out, d)
	}
	return out
}

// Chronological reservations are derived scratch, never saved. Geometry safety
// may leave a reservation empty; it cannot let a later event exceed the cap.
// Retaining the timing frontier avoids replaying the whole run every window.
type disruptionCapState struct {
	valid   bool
	window  int64
	ends    []int64
	entries []Disruption
}

func (w *World) disruptionCandidates(first, window int64) []Disruption {
	maxConcurrent := 0
	if w.disruptionsCfg.Closure != nil {
		maxConcurrent = w.disruptionsCfg.Closure.MaxConcurrent
	}
	if maxConcurrent <= 0 {
		var timing []Disruption
		for index := first; index <= window; index++ {
			timing = append(timing, w.rawDisruptionTiming(index)...)
		}
		return timing
	}
	state := &w.disruptionCaps
	if !state.valid || state.window > window {
		state.valid, state.window = true, -1
		state.ends, state.entries = state.ends[:0], state.entries[:0]
	}
	kept := state.entries[:0]
	for _, d := range state.entries {
		if d.AnnounceTick/int64(w.disruptionsCfg.WindowTicks) >= first {
			kept = append(kept, d)
		}
	}
	state.entries = kept
	for index := state.window + 1; index <= window; index++ {
		timing := w.rawDisruptionTiming(index)
		if len(timing) > 1 {
			sort.Slice(timing, func(i, j int) bool { return disruptionLess(timing[i], timing[j]) })
		}
		for _, d := range timing {
			if d.Kind == DisruptionClosure {
				ends := state.ends[:0]
				for _, end := range state.ends {
					if end > d.StartTick {
						ends = append(ends, end)
					}
				}
				state.ends = ends
				if len(ends) >= maxConcurrent {
					continue
				}
				state.ends = append(state.ends, d.EndTick)
			}
			if index >= first {
				state.entries = append(state.entries, d)
			}
		}
	}
	state.window = window
	return state.entries
}

func (w *World) disruptionTarget(d *Disruption, cfg *DisruptionsConfig, at int64) bool {
	switch d.Kind {
	case DisruptionClosure:
		candidates := w.closureCandidates(cfg.Closure.SegmentTiles)
		// Mandatory authored expansion must not put a new kitchen/depot on
		// a forecast closure. Reserve only future entity sites, not districts.
		var reserved map[Position]bool
		for i := len(w.TierLog); i < min(w.authoredTierCount, len(w.tiers)); i++ {
			for _, effect := range w.tiers[i].Effects {
				switch effect.Type {
				case EffectAddKitchen, EffectAddCustomer, EffectAddDepot, EffectAddCharger:
				default:
					continue
				}
				for _, raw := range effect.Entities {
					var site struct {
						Pos Position `json:"pos"`
					}
					if err := json.Unmarshal(raw, &site); err != nil {
						return false
					}
					if reserved == nil {
						reserved = make(map[Position]bool)
					}
					reserved[site.Pos] = true
				}
			}
		}
		if len(candidates) == 0 {
			return false
		}
		first := Roll(w.Seed, at, d.ID+":tiles", len(candidates))
		for i := range candidates {
			tiles := candidates[(first+i)%len(candidates)]
			blockedSite := false
			for _, tile := range tiles {
				if reserved[tile] {
					blockedSite = true
					break
				}
			}
			if blockedSite {
				continue
			}
			if w.closureIsSafe(tiles) {
				d.Tiles = tiles
				return true
			}
		}
		return false
	case DisruptionStrike:
		var ids []string
		for _, kitchen := range w.City.Kitchens {
			if w.City.Walkable(kitchen.Pos) {
				ids = append(ids, kitchen.ID)
			}
		}
		sort.Strings(ids)
		if len(ids) == 0 {
			return false
		}
		d.KitchenID = ids[Roll(w.Seed, at, d.ID+":kitchen", len(ids))]
		return true
	case DisruptionStorm:
		if cfg.Storm.WholeMap {
			return true
		}
	}
	var names []string
	for name, district := range w.City.Districts {
		eligible := false
		switch d.Kind {
		case DisruptionFestival:
			for _, customer := range w.City.Customers {
				if w.City.Walkable(customer.Pos) && disruptionInDistrict(district, customer.Pos) {
					eligible = true
					break
				}
			}
		case DisruptionOutage:
			for _, depot := range w.City.Depots {
				if w.City.Walkable(depot.Pos) && disruptionInDistrict(district, depot.Pos) {
					eligible = true
					break
				}
			}
			if !eligible {
				for _, charger := range w.City.Chargers {
					if w.City.Walkable(charger.Pos) && disruptionInDistrict(district, charger.Pos) {
						eligible = true
						break
					}
				}
			}
		default:
			for _, rect := range district.Rects {
				for y := max(0, rect[1]); y <= min(w.City.Height-1, rect[3]) && !eligible; y++ {
					for x := max(0, rect[0]); x <= min(w.City.Width-1, rect[2]); x++ {
						if w.City.Walkable(Position{x, y}) {
							eligible = true
							break
						}
					}
				}
				if eligible {
					break
				}
			}
		}
		if eligible {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return false
	}
	d.District = names[Roll(w.Seed, at, d.ID+":district", len(names))]
	return true
}

func disruptionInDistrict(district District, p Position) bool {
	for _, rect := range district.Rects {
		if p.X >= rect[0] && p.X <= rect[2] && p.Y >= rect[1] && p.Y <= rect[3] {
			return true
		}
	}
	return false
}

func disruptionLess(a, b Disruption) bool {
	if a.StartTick != b.StartTick {
		return a.StartTick < b.StartTick
	}
	return a.ID < b.ID
}

func (w *World) ensureDisruptions() {
	if w.disruptionsCfg == nil || w.disruptionsCfg.WindowTicks <= 0 {
		return
	}
	if !w.disruptionCacheValid || w.disruptionWindow != w.Tick/int64(w.disruptionsCfg.WindowTicks) ||
		w.disruptionBuildCount != len(w.Builds) || w.disruptionTierCount != len(w.TierLog) {
		w.rebuildDisruptionCache()
	}
}

// rebuildDisruptions scans only windows that can still have a forecast or an
// effect. Extra earlier raw candidates make overlapping-closure safety local:
// a later closure is checked against ALL earlier overlapping candidates, even
// rejected ones, so reconstructing a suffix never depends on forgotten choices.
func (w *World) rebuildDisruptions() {
	w.disruptionCaps.valid = false
	w.rebuildDisruptionCache()
}

func (w *World) rebuildDisruptionCache() {
	cfg := w.disruptionsCfg
	w.disruptions = nil
	w.closures = nil
	w.invalidateRoutes()
	if cfg == nil || cfg.WindowTicks <= 0 {
		return
	}
	window := w.Tick / int64(cfg.WindowTicks)
	w.disruptionWindow, w.disruptionCacheValid = window, true
	w.disruptionBuildCount, w.disruptionTierCount = len(w.Builds), len(w.TierLog)
	maxDuration := 0
	for _, kind := range disruptionKinds {
		if settings := cfg.kind(kind); settings != nil {
			maxDuration = max(maxDuration, settings.DurationMax)
		}
	}
	first := max(int64(0), (w.Tick-int64(cfg.AnnounceLeadTicks+maxDuration))/int64(cfg.WindowTicks)-1)
	warm := max(int64(0), first-int64(maxDuration/cfg.WindowTicks)-2)
	raw := w.disruptionTargets(w.disruptionCandidates(warm, window))
	if len(raw) > 1 {
		sort.Slice(raw, func(i, j int) bool { return disruptionLess(raw[i], raw[j]) })
	}
	for i, d := range raw {
		if d.AnnounceTick/int64(cfg.WindowTicks) < first || d.EndTick < w.Tick {
			continue
		}
		if d.Kind == DisruptionClosure {
			var union []Position
			for j := 0; j < i; j++ {
				other := raw[j]
				if other.Kind == DisruptionClosure && other.EndTick > d.StartTick {
					union = append(union, other.Tiles...)
				}
			}
			if len(union) > 0 {
				union = append(union, d.Tiles...)
				city := w.disruptionCityAt(d.AnnounceTick)
				if city == nil {
					continue
				}
				probe := World{City: city}
				if !probe.closureIsSafe(union) {
					continue
				}
			}
			w.closures = append(w.closures, Closure{ID: d.ID, Tiles: d.Tiles, StartTick: d.StartTick, EndTick: d.EndTick, Reason: "street works"})
		}
		w.disruptions = append(w.disruptions, d)
	}
}

func (w *World) stepDisruptions() {
	if w.disruptionsCfg == nil {
		return
	}
	w.ensureDisruptions()
	for _, d := range w.disruptions {
		if d.AnnounceTick == w.Tick {
			w.emit(EventDisruptionAnnounced, nil, fmt.Sprintf("%s %s forecast: ticks %d–%d", d.Kind, d.ID, d.StartTick, d.EndTick))
		}
		if d.StartTick == w.Tick {
			w.emit(EventDisruptionStarted, nil, fmt.Sprintf("%s %s started until tick %d", d.Kind, d.ID, d.EndTick))
			if d.Kind == DisruptionClosure {
				w.invalidateRoutes()
			}
		}
		if d.EndTick == w.Tick {
			w.emit(EventDisruptionEnded, nil, fmt.Sprintf("%s %s ended", d.Kind, d.ID))
			if d.Kind == DisruptionClosure {
				w.invalidateRoutes()
			}
		}
	}
}

// Forecast returns announced disruptions which have not started yet.
func (w *World) Forecast() []Disruption {
	w.ensureDisruptions()
	var out []Disruption
	for _, d := range w.disruptions {
		if d.ForecastAt(w.Tick) {
			out = append(out, w.disruptionView(d))
		}
	}
	return out
}

// ActiveDisruptions returns the disruptions live at the current tick, with
// their affected-tile footprints materialised for display. It is a snapshot
// view: the tiles are recomputed from today's topology, so it is not a
// replay-safe record. Reading it lazily rebuilds the disruption cache from
// (seed, tier log, builds) if that is stale.
func (w *World) ActiveDisruptions() []Disruption {
	w.ensureDisruptions()
	var out []Disruption
	for _, d := range w.disruptions {
		if d.ActiveAt(w.Tick) {
			out = append(out, w.disruptionView(d))
		}
	}
	return out
}

// Materialize map footprints only for snapshots, never for movement or demand.
// District scopes also include chargers and roads the player built after an
// announcement; the shock applies to the district, not a stale tile census.
func (w *World) disruptionView(d Disruption) Disruption {
	if d.Kind == DisruptionClosure {
		d.Tiles = append([]Position(nil), d.Tiles...)
		return d
	}
	if d.Kind == DisruptionStrike {
		return d
	}
	for y := range w.City.Height {
		for x := range w.City.Width {
			p := Position{x, y}
			if !w.City.Walkable(p) || !w.disruptionCovers(d, p) {
				continue
			}
			if d.Kind == DisruptionOutage && !w.City.ChargingAt(p) {
				continue
			}
			d.Tiles = append(d.Tiles, p)
		}
	}
	return d
}

func (w *World) disruptionCovers(d Disruption, p Position) bool {
	if d.District == "" {
		return true
	}
	return disruptionInDistrict(w.City.Districts[d.District], p)
}

// disruptionMoveCost applies the same single rounding to the total drain on
// each move. Storm step additions affect ground only; drain multipliers affect
// every tile in the storm. Overlapping storms stack deterministically.
//
// The ground surcharge is the class's, not the city's: a car with off-road
// tyres pays none, and the planner's energy estimate has to agree with what the
// mover will charge or a full-battery car can still be refused.
func (w *World) disruptionMoveCost(p Position, class CarClassConfig) int {
	return w.disruptionStepCostFor(p, class.StepCost, w.classGroundExtra(class))
}

func (w *World) disruptionStepCost(p Position, stepCost int) int {
	return w.disruptionStepCostFor(p, stepCost, w.City.GroundExtraStepCost)
}

func (w *World) disruptionStepCostFor(p Position, stepCost, groundExtra int) int {
	terrain, _ := w.City.At(p)
	cost := stepCost
	if terrain == GroundTile {
		cost += groundExtra
	}
	w.ensureDisruptions()
	if w.disruptionsCfg == nil || w.disruptionsCfg.Storm == nil {
		return cost
	}
	mult := 1.0
	for _, d := range w.disruptions {
		if d.Kind == DisruptionStorm && d.ActiveAt(w.Tick) && w.disruptionCovers(d, p) {
			if terrain == GroundTile {
				cost += w.disruptionsCfg.Storm.StormStepAdd
			}
			mult *= w.disruptionsCfg.Storm.StormDrainMult
		}
	}
	return int(math.Ceil(float64(cost) * mult))
}

// ChargingOutageAt reports whether an active outage disruption covers p, i.e.
// no battery may be bought there this tick. It is consulted by chargeRate, so
// every caller that quotes a charge rate (movement planning, RouteStepCost,
// the harness) sees the outage without asking separately.
func (w *World) ChargingOutageAt(p Position) bool {
	w.ensureDisruptions()
	for _, d := range w.disruptions {
		if d.Kind == DisruptionOutage && d.ActiveAt(w.Tick) && w.disruptionCovers(d, p) {
			return true
		}
	}
	return false
}

// KitchenOnStrike reports whether an active strike disruption names this
// kitchen. Callers gate kitchen preparation, order spawning and pickup on it,
// so a struck kitchen queues nothing new and hands over nothing already
// preparing.
func (w *World) KitchenOnStrike(id string) bool {
	w.ensureDisruptions()
	for _, d := range w.disruptions {
		if d.Kind == DisruptionStrike && d.ActiveAt(w.Tick) && d.KitchenID == id {
			return true
		}
	}
	return false
}

func (w *World) festivalDemandMult(p Position) float64 {
	w.ensureDisruptions()
	if w.disruptionsCfg == nil || w.disruptionsCfg.Festival == nil {
		return 1
	}
	mult := 1.0
	for _, d := range w.disruptions {
		if d.Kind == DisruptionFestival && d.ActiveAt(w.Tick) && w.disruptionCovers(d, p) {
			mult *= w.disruptionsCfg.Festival.FestivalMult
		}
	}
	return mult
}

func (w *World) festivalExpressAdd(p Position) float64 {
	w.ensureDisruptions()
	if w.disruptionsCfg == nil || w.disruptionsCfg.Festival == nil {
		return 0
	}
	add := 0.0
	for _, d := range w.disruptions {
		if d.Kind == DisruptionFestival && d.ActiveAt(w.Tick) && w.disruptionCovers(d, p) {
			add += w.disruptionsCfg.Festival.FestivalExpressAdd
		}
	}
	return add
}

// Preserve legacy seed sequences when every site has the same weight.
func (w *World) pickFestivalCustomer(customers []Customer, label string) int {
	if w.disruptionsCfg == nil || w.disruptionsCfg.Festival == nil {
		return Roll(w.Seed, w.Tick, label, len(customers))
	}
	total := 0.0
	for _, customer := range customers {
		total += w.festivalDemandMult(customer.Pos)
	}
	if total == float64(len(customers)) {
		return Roll(w.Seed, w.Tick, label, len(customers))
	}
	const resolution = 1 << 53
	roll := float64(Roll(w.Seed, w.Tick, label, resolution)) / resolution * total
	for i, customer := range customers {
		weight := w.festivalDemandMult(customer.Pos)
		if roll < weight {
			return i
		}
		roll -= weight
	}
	return len(customers) - 1
}
