package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

// proceduralChunkPosition reserves the entire chunk rectangle containing the
// authored map, including partial edge chunks. Coordinates never shift.
func proceduralChunkPosition(width, height, size, index int) Position {
	cols, rows := (width+size-1)/size, (height+size-1)/size
	for shell := 0; ; shell++ {
		for cy := 0; cy <= shell; cy++ {
			for cx := 0; cx <= shell; cx++ {
				if max(cx, cy) != shell || cx < cols && cy < rows {
					continue
				}
				if index == 0 {
					return Position{cx * size, cy * size}
				}
				index--
			}
		}
	}
}

// ensureNextProceduralTier is called only by mutation/construction paths. Views
// must remain read-only because session snapshots hold a read lock.
func (w *World) ensureNextProceduralTier() error {
	if w.proceduralCfg == nil || !w.Unlocked(MechProcedural) || w.authoredTierCount == 0 || len(w.TierLog) < w.authoredTierCount || len(w.tiers) > len(w.TierLog) {
		return nil
	}
	p := w.proceduralCfg
	ordinal := len(w.TierLog) - w.authoredTierCount
	price := math.Round(float64(p.LicenseBase) * math.Pow(p.LicenseGrowth, float64(ordinal)))
	// Saturation keeps an endless ladder's price positive after float/int
	// overflow, rather than eventually paying the player to expand.
	limit := int(^uint(0) >> 1)
	license := limit
	if price < float64(limit) {
		license = int(price)
	}
	t := TierConfig{
		ID: fmt.Sprintf("procedural_%d", ordinal), Title: fmt.Sprintf("District expansion %d", ordinal+1),
		Description: "Open new delivery districts", LicensePrice: license,
		Requires:          TierRequires{MinTick: w.TierLog[len(w.TierLog)-1].Tick + p.MinTicksInTier},
		CouncilGraceTicks: p.CouncilGraceTicks, ForcedFeeShare: p.ForcedFeeShare,
	}
	city, err := w.proceduralRecipeCity()
	if err != nil {
		return err
	}
	for j := range p.ChunksPerTier {
		k := ordinal*p.ChunksPerTier + j
		effects, err := generateProceduralChunk(city, p, w.Seed, k, len(w.TierLog), w.proceduralWidth, w.proceduralHeight)
		if err != nil {
			return fmt.Errorf("procedural chunk %d: %w", k, err)
		}
		if err := city.applyEffects(effects); err != nil {
			return err
		}
		t.Effects = append(t.Effects, effects...)
	}
	w.tiers = append(w.tiers, t)
	return nil
}

// Paid roads and depots must not change seeded district recipes. Reconstruct
// only the tier topology, exactly as restore does before replaying builds.
func (w *World) proceduralRecipeCity() (*City, error) {
	if w.proceduralBase == nil {
		return nil, fmt.Errorf("procedural city baseline is missing")
	}
	city := w.proceduralBase.Clone()
	for _, applied := range w.TierLog {
		if applied.Skipped {
			continue
		}
		if applied.Index < 0 || applied.Index >= len(w.tiers) {
			return nil, fmt.Errorf("procedural recipe is missing tier %d", applied.Index)
		}
		if err := city.applyEffects(w.tiers[applied.Index].Effects); err != nil {
			return nil, fmt.Errorf("procedural baseline tier %d: %w", applied.Index, err)
		}
	}
	return city, nil
}

func generateProceduralChunk(city *City, cfg *ProceduralConfig, seed uint64, index, tier, authoredWidth, authoredHeight int) ([]TierEffect, error) {
	origin := proceduralChunkPosition(authoredWidth, authoredHeight, cfg.ChunkSize, index)
	for attempt := 0; ; attempt++ {
		fallback := attempt == cfg.MaxAttempts
		effects, err := proceduralChunkEffects(city, cfg, seed, index, tier, origin, attempt, fallback, authoredWidth, authoredHeight)
		if err == nil {
			probe := city.Clone()
			if err = probe.applyEffects(effects); err == nil {
				err = validateProceduralCity(probe)
			}
		}
		if err == nil {
			return effects, nil
		}
		if fallback {
			return nil, fmt.Errorf("fallback failed: %w", err)
		}
	}
}

func validateProceduralCity(city *City) error {
	if err := city.Validate(); err != nil {
		return err
	}
	if stranded := city.StrandedEntities(); len(stranded) != 0 {
		return fmt.Errorf("stranded entities: %v", stranded)
	}
	reachable := city.Reachable(city.Depots[0].Pos)
	for _, k := range city.Kitchens {
		if !city.IsHidden(k.Pos) && !reachable[k.Pos] {
			return fmt.Errorf("kitchen %s cannot reach the main depot", k.ID)
		}
	}
	for _, c := range city.Customers {
		if !city.IsHidden(c.Pos) && !reachable[c.Pos] {
			return fmt.Errorf("customer %s cannot reach the main depot", c.ID)
		}
	}
	for _, c := range city.Chargers {
		if !city.IsHidden(c.Pos) && !reachable[c.Pos] {
			return fmt.Errorf("charger %s cannot reach the main depot", c.ID)
		}
	}
	return nil
}

func proceduralChunkEffects(city *City, cfg *ProceduralConfig, seed uint64, index, tier int, origin Position, attempt int, fallback bool, authoredWidth, authoredHeight int) ([]TierEffect, error) {
	size := cfg.ChunkSize
	label := fmt.Sprintf("procgen:attempt:%d:", attempt)
	roll := func(what string, lo, hi int) int { return RollRange(seed, int64(index), label+what, lo, hi) }
	probe := city.Clone()
	width, height := max(city.Width, origin.X+size), max(city.Height, origin.Y+size)
	var effects []TierEffect
	if width > city.Width || height > city.Height {
		effects = append(effects, TierEffect{Type: EffectGrowGrid, Width: width, Height: height})
		if err := probe.growGrid(width, height); err != nil {
			return nil, err
		}
	}
	tiles := make([]TileWrite, 0, size*size)
	for y := range size {
		for x := range size {
			terrain := BuildingTile
			if x%3 == 0 || y%3 == 0 {
				terrain = RoadTile
			}
			if !fallback && tier >= cfg.WaterFromTier && x == size/2 && y > 0 && y < size-1 {
				terrain = WaterTile
				if y == 3 {
					terrain = RoadTile
				}
			}
			pos := Position{origin.X + x, origin.Y + y}
			probe.Grid[pos.Y][pos.X], probe.Hidden[pos.Y][pos.X] = terrain, false
		}
	}
	// Every edge touching revealed terrain gets entrances at all passable
	// neighbours. A solid neighbour still gets a boundary road.
	for edge := range 4 {
		var boundary []Position
		touches, entrances := false, false
		for offset := range size {
			p, n := proceduralEdge(origin, size, edge, offset)
			boundary = append(boundary, p)
			if city.InBounds(n) && !city.IsHidden(n) {
				touches = true
				if city.Walkable(n) {
					probe.Grid[p.Y][p.X], entrances = RoadTile, true
				}
			}
		}
		if touches && !entrances {
			for _, p := range boundary {
				probe.Grid[p.Y][p.X] = RoadTile
			}
		}
	}
	// Padding in partial authored chunks and solid authored perimeter tiles
	// may separate the lattice from the depot. Carve one shortest entrance,
	// without revealing hidden authored districts or overwriting entities.
	connector, err := proceduralEntrance(probe, origin, size, authoredWidth, authoredHeight)
	if err != nil {
		return nil, err
	}
	for _, p := range connector {
		if city.Walkable(p) {
			continue
		}
		probe.Grid[p.Y][p.X], probe.Hidden[p.Y][p.X] = RoadTile, false
		if p.X < origin.X || p.X >= origin.X+size || p.Y < origin.Y || p.Y >= origin.Y+size {
			tiles = append(tiles, TileWrite{X: p.X, Y: p.Y, Terrain: string(RoadTile)})
		}
	}
	var buildings, roads []Position
	for y := range size {
		for x := range size {
			p := Position{origin.X + x, origin.Y + y}
			if probe.Grid[p.Y][p.X] == RoadTile {
				roads = append(roads, p)
			}
			if x == 0 || y == 0 || x == size-1 || y == size-1 || probe.Grid[p.Y][p.X] != BuildingTile {
				continue
			}
			for _, d := range AllDirections {
				n, _ := p.Neighbour(d)
				if probe.Grid[n.Y][n.X] == RoadTile {
					buildings = append(buildings, p)
					break
				}
			}
		}
	}
	shuffle := func(ps []Position, what string) {
		for i := len(ps) - 1; i > 0; i-- {
			j := roll(fmt.Sprintf("%s:%d", what, i), 0, i)
			ps[i], ps[j] = ps[j], ps[i]
		}
	}
	shuffle(buildings, "buildings")
	shuffle(roads, "roads")
	nk := roll("kitchens", cfg.Kitchens.Min, cfg.Kitchens.Max)
	nc := roll("customers", cfg.Customers.Min, cfg.Customers.Max)
	nch := roll("chargers", cfg.Chargers.Min, cfg.Chargers.Max)
	if nk+nc > len(buildings) || nch > len(roads) {
		return nil, fmt.Errorf("entities do not fit chunk lattice")
	}
	items := make([]string, 0, len(city.Items))
	for item := range city.Items {
		items = append(items, item)
	}
	sort.Strings(items)
	var kitchens, customers, chargers []json.RawMessage
	served := map[string]bool{}
	for _, k := range city.Kitchens {
		if !city.IsHidden(k.Pos) {
			for _, item := range k.Menu {
				served[item] = true
			}
		}
	}
	ids := make(map[string]bool, len(city.Kitchens)+len(city.Customers)+len(city.Chargers))
	for _, k := range city.Kitchens {
		ids[k.ID] = true
	}
	for _, c := range city.Customers {
		ids[c.ID] = true
	}
	for _, c := range city.Chargers {
		ids[c.ID] = true
	}
	entityID := func(stem string) string {
		id := stem
		for suffix := 1; ids[id]; suffix++ {
			id = fmt.Sprintf("%s_%d", stem, suffix)
		}
		ids[id] = true
		return id
	}
	for i := range nk {
		choices := append([]string(nil), items...)
		menuCount := roll(fmt.Sprintf("menu-count:%d", i), cfg.Kitchens.MenuMin, cfg.Kitchens.MenuMax)
		menu := make([]string, 0, menuCount)
		for j := range menuCount {
			pick := roll(fmt.Sprintf("menu:%d:%d", i, j), 0, len(choices)-1)
			menu = append(menu, choices[pick])
			choices = append(choices[:pick], choices[pick+1:]...)
		}
		k := proceduralKitchen(city, entityID(fmt.Sprintf("proc_%d_k%d", index, i)), buildings[i], menu)
		for _, item := range menu {
			served[item] = true
		}
		raw, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		kitchens = append(kitchens, raw)
		probe.Grid[k.Pos.Y][k.Pos.X] = KitchenTile
	}
	demands := make([]string, 0, len(served))
	for item := range served {
		demands = append(demands, item)
	}
	sort.Strings(demands)
	for i := range nc {
		c := CustomerConfig{
			ID:   entityID(fmt.Sprintf("proc_%d_c%d", index, i)),
			Name: fmt.Sprintf("District %d home %d", index+1, i+1), Pos: buildings[nk+i],
			Demands:            []string{demands[roll(fmt.Sprintf("demand:%d", i), 0, len(demands)-1)]},
			OrderIntervalTicks: roll(fmt.Sprintf("interval:%d", i), int(cfg.Customers.IntervalMin), int(cfg.Customers.IntervalMax)),
			JitterTicks:        int(cfg.Customers.Jitter),
		}
		raw, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		customers = append(customers, raw)
		probe.Grid[c.Pos.Y][c.Pos.X] = HouseTile
	}
	for i := range nch {
		c := ChargerConfig{ID: entityID(fmt.Sprintf("proc_%d_ch%d", index, i)), Pos: roads[i], Capacity: 1}
		raw, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		chargers = append(chargers, raw)
		probe.Grid[c.Pos.Y][c.Pos.X] = ChargerTile
	}
	for y := range size {
		for x := range size {
			p := Position{origin.X + x, origin.Y + y}
			tiles = append(tiles, TileWrite{X: p.X, Y: p.Y, Terrain: string(probe.Grid[p.Y][p.X])})
		}
	}
	effects = append(effects,
		TierEffect{Type: EffectPaveRoad, Tiles: tiles},
		TierEffect{Type: EffectAddKitchen, Entities: kitchens},
		TierEffect{Type: EffectAddCustomer, Entities: customers},
		TierEffect{Type: EffectAddCharger, Entities: chargers},
	)
	return effects, nil
}

func proceduralKitchen(city *City, id string, pos Position, menu []string) KitchenConfig {
	// A city may declare items no restaurant yet serves. Such an item gets an
	// explicit generated recipe (one tick, one slot/bay), not a runtime default.
	k := KitchenConfig{ID: id, Name: id, Pos: pos, Menu: menu, PrepTicks: make(map[string]int, len(menu)), Slots: 1, Bays: 1}
	for _, item := range menu {
		k.PrepTicks[item] = 1
		for _, template := range city.Kitchens {
			if prep, ok := template.PrepTicks[item]; template.Serves(item) && ok && prep > 0 && template.Slots > 0 && template.Bays > 0 {
				k.PrepTicks[item] = prep
				k.Slots = max(k.Slots, template.Slots)
				k.Bays = max(k.Bays, template.Bays)
				break
			}
		}
	}
	return k
}

func proceduralEdge(origin Position, size, edge, offset int) (Position, Position) {
	switch edge {
	case 0:
		return Position{origin.X + offset, origin.Y}, Position{origin.X + offset, origin.Y - 1}
	case 1:
		return Position{origin.X + size - 1, origin.Y + offset}, Position{origin.X + size, origin.Y + offset}
	case 2:
		return Position{origin.X + offset, origin.Y + size - 1}, Position{origin.X + offset, origin.Y + size}
	default:
		return Position{origin.X, origin.Y + offset}, Position{origin.X - 1, origin.Y + offset}
	}
}

func proceduralEntrance(city *City, origin Position, size, authoredWidth, authoredHeight int) ([]Position, error) {
	reachable := city.Reachable(city.Depots[0].Pos)
	inside := func(p Position) bool {
		return p.X >= origin.X && p.X < origin.X+size && p.Y >= origin.Y && p.Y < origin.Y+size
	}
	for p := range reachable {
		if inside(p) {
			return nil, nil
		}
	}
	parents := map[Position]Position{}
	var queue []Position
	for edge := range 4 {
		for offset := range size {
			p, n := proceduralEdge(origin, size, edge, offset)
			if !city.InBounds(n) {
				continue
			}
			if _, seen := parents[n]; seen {
				continue
			}
			parents[n] = p
			queue = append(queue, n)
		}
	}
	for head := 0; head < len(queue); head++ {
		p := queue[head]
		if reachable[p] {
			path := []Position{p}
			for !inside(p) {
				p = parents[p]
				path = append(path, p)
			}
			return path, nil
		}
		if city.IsHidden(p) && p.X < authoredWidth && p.Y < authoredHeight {
			continue
		}
		terrain, _ := city.At(p)
		if terrain == KitchenTile || terrain == HouseTile || terrain == DepotTile || terrain == ChargerTile {
			continue
		}
		for _, d := range AllDirections {
			n, _ := p.Neighbour(d)
			if !city.InBounds(n) || inside(n) {
				continue
			}
			if _, seen := parents[n]; seen {
				continue
			}
			parents[n] = p
			queue = append(queue, n)
		}
	}
	return nil, fmt.Errorf("no entrance to revealed depot network")
}
