package engine

// Reachable computes the set of coordinates a car could reach from start by
// walking, ignoring battery. Hidden and impassable tiles are excluded. This is
// the primitive behind the "a tier must not strand anything" guard.
func (c *City) Reachable(start Position) map[Position]bool {
	table := c.flatDistances(start, nil, false)
	seen := make(map[Position]bool)
	for i, distance := range table.distance {
		if distance >= 0 {
			seen[Position{i % c.Width, i / c.Width}] = true
		}
	}
	return seen
}

// Distances returns the BFS step distance from start to every reachable tile.
// Unreachable tiles are absent from the map. Roads and ground cost the same
// here: this is a routing/estimation metric, not a battery budget. Use
// WalkCost when battery matters.
func (c *City) Distances(start Position) map[Position]int {
	return c.flatDistances(start, nil, false).asMap()
}

// The public map-returning helpers are for validation and tooling. Live routing
// keeps this representation flat and reuses its buffers through World.routeCache.
func (c *City) flatDistances(start Position, blocked func(Position) bool, leaveBlockedOrigin bool) *routeTable {
	n := c.Width * c.Height
	table := &routeTable{width: c.Width, height: c.Height, distance: make([]int32, n)}
	allowed := make([]bool, n)
	for y, row := range c.Grid {
		for x, terrain := range row {
			p := Position{x, y}
			allowed[y*c.Width+x] = !c.Hidden[y][x] && terrain.Passable() && (blocked == nil || !blocked(p))
			if terrain.Charges() {
				table.charging = append(table.charging, p)
			}
		}
	}
	if blocked != nil && !leaveBlockedOrigin && blocked(start) {
		for i := range table.distance {
			table.distance[i] = -1
		}
		return table
	}
	floodRoutes(c, start, allowed, nil, table, make([]int32, n))
	return table
}

func (r *routeTable) asMap() map[Position]int {
	out := make(map[Position]int)
	for i, distance := range r.distance {
		if distance >= 0 {
			out[Position{i % r.width, i / r.width}] = int(distance)
		}
	}
	return out
}

// Distance returns the BFS step distance between two tiles, or -1 when there
// is no walking route.
func (c *City) Distance(from, to Position) int {
	if from == to {
		return 0
	}
	return c.flatDistances(from, nil, false).steps(to)
}

// DistanceAvoiding is Distance with extra tiles treated as impassable.
//
// Closures need this: once a street is shut, the honest route estimate and the
// honest reachability question both have to go around it, or the game quotes a
// deadline for a drive nobody can make. It takes a predicate rather than a set
// so the caller decides what "impassable" means without this package knowing
// about closures.
//
// The ORIGIN is always passable, even when blocked reports it as impassable.
// That asymmetry is the whole rule for street works: a closure blocks ENTRY, so
// a car standing on a tile that closes under it can still drive off. Treating a
// blocked origin as unreachable made four queries disagree about the same tile
// -- movement said the car could leave, this returned -1, StepToward returned a
// real direction, and estimateFrom quoted a SHORTER deadline because it skips a
// negative leg.
//
// Note DistancesAvoiding and ReachAvoiding below keep the strict form (a blocked
// start yields nothing). They answer "what can be reached FROM this seed", which
// is a guard's question about a hypothetical grid, not a car's route. Do not
// copy this rule into them.
func (c *City) DistanceAvoiding(from, to Position, blocked func(Position) bool) int {
	if from == to {
		return 0
	}
	return c.flatDistances(from, blocked, true).steps(to)
}

// DistanceAvoidingSet is an unimplemented compatibility stub: it always reports
// (0, false), whatever the inputs. Use DistanceAvoiding for one destination or
// DistancesAvoiding for a whole grid.
func (c *City) DistanceAvoidingSet(from Position, blocked map[Position]bool) (int, bool) {
	return 0, false
}

// DistancesAvoiding returns the BFS distance from start to every reachable
// tile when the blocked set is impassable. It is the map form of
// DistanceAvoiding, used by the closure guard to reason about a whole grid at
// once rather than one destination at a time.
func (c *City) DistancesAvoiding(start Position, blocked map[Position]bool) map[Position]int {
	return c.flatDistances(start, func(p Position) bool { return blocked[p] }, false).asMap()
}

// ReachAvoiding is the set of tiles reachable from start when the blocked set
// is impassable. It is the primitive behind both the closure safety check and
// the tests that pin it.
func (c *City) ReachAvoiding(start Position, blocked map[Position]bool) map[Position]bool {
	table := c.flatDistances(start, func(p Position) bool { return blocked[p] }, false)
	seen := make(map[Position]bool)
	for i, distance := range table.distance {
		if distance >= 0 {
			seen[Position{i % c.Width, i / c.Width}] = true
		}
	}
	return seen
}

// BridgeTilesForTest returns the terrain writes of a named tier in a
// city file. It exists so tests can assert on the tiles the schedule actually
// declares instead of hardcoding coordinates that move when the map is
// regenerated.
func BridgeTilesForTest(cityFile, stageID string) []TileWrite {
	cfg, err := LoadCityConfig(cityFile)
	if err != nil {
		return nil
	}
	for _, stage := range cfg.Tiers {
		if stage.ID != stageID {
			continue
		}
		var out []TileWrite
		for _, e := range stage.Effects {
			if e.Type == EffectBuildBridge || e.Type == EffectPaveRoad {
				out = append(out, e.Tiles...)
			}
		}
		return out
	}
	return nil
}

// NearestChargingTiles returns charging tiles reachable from start, nearest
// first. It is used for battery-risk estimates and for suggesting where a
// player should head when low.
func (c *City) NearestChargingTiles(start Position, limit int) []Position {
	return c.nearestChargingTiles(c.flatDistances(start, nil, false), limit)
}

// StrandedEntities lists entity ids that would become unreachable from every
// depot and charger if the city were in its current state. An empty result
// means the map is coherent: every kitchen and customer can be served.
//
// This is the guard run against a candidate grid after applying a tier,
// so a bridge or a reveal can never wall a restaurant off from the fleet.
func (c *City) StrandedEntities() []string {
	// Union of everything reachable from any depot or charger, treating those
	// tiles themselves as passable entry points.
	reach := map[Position]bool{}
	for _, d := range c.Depots {
		for p := range c.Reachable(d.Pos) {
			reach[p] = true
		}
	}
	for _, ch := range c.Chargers {
		for p := range c.Reachable(ch.Pos) {
			reach[p] = true
		}
	}

	// Only entities on KNOWN terrain can be stranded. An entity inside a hidden
	// district is not stranded: it is not yet in play, and counting it would make
	// every build fail the moment a map authors content for a district it has not
	// revealed yet. Revealing the district is what puts it in play.
	var stranded []string
	for _, k := range c.Kitchens {
		if c.IsHidden(k.Pos) {
			continue
		}
		if !reach[k.Pos] {
			stranded = append(stranded, "kitchen:"+k.ID)
		}
	}
	for _, cu := range c.Customers {
		if c.IsHidden(cu.Pos) {
			continue
		}
		if !reach[cu.Pos] {
			stranded = append(stranded, "customer:"+cu.ID)
		}
	}
	return stranded
}

// StrandedEntities is used by growth validation (World.validateTierSchedule)
// to reject a stage that would cut a kitchen or customer off from the fleet.
