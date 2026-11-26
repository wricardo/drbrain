package engine

import (
	"sort"
)

// Closures are the blocked-street projection of scheduled disruptions. They
// never rewrite terrain, and a car already inside a closure can always leave.
// Scheduling, forecasts and expiry belong exclusively to disruptions.go.

// Closure is one stretch of closed street.
type Closure struct {
	// ID is stable for the session and appears in events; Tiles are the closed
	// coordinates.
	ID    string
	Tiles []Position

	// StartTick and EndTick bound the half-open active window: StartTick is
	// closed, EndTick is already reopened (see ActiveAt).
	StartTick int64
	EndTick   int64

	// Reason is flavour for the event feed. It has no mechanical effect.
	Reason string
}

// ActiveAt reports whether the closure is live at the given tick.
//
// The window is half-open, StartTick <= tick < EndTick: the street is closed ON
// its start tick and already REOPENED on its end tick. Verified on a 10..20
// closure — 9 false, 10 true, 19 true, 20 false.
//
// So EndTick is the first tick a car may drive through again, not the last tick
// it may not. A closure drawn on the map for exactly EndTick-StartTick ticks
// reports active on precisely that many, which is the arithmetic the renderer
// relies on when it prints a countdown.
func (c Closure) ActiveAt(tick int64) bool {
	return tick >= c.StartTick && tick < c.EndTick
}

// Contains reports whether p is one of the closure's tiles. It ignores the time
// window, so pair it with ActiveAt when asking whether the street is closed
// right now.
func (c Closure) Contains(p Position) bool {
	for _, t := range c.Tiles {
		if t == p {
			return true
		}
	}
	return false
}


// closureCandidates enumerates every straight run of span walkable tiles along
// a street, in a deterministic order.
//
// Straight runs only: an L-shaped closure is hard to read on the map and hard
// to explain in the feed. Horizontal runs come before vertical ones, and each
// kind is sorted by (y, x), so the enumeration does not depend on map order.
func (w *World) closureCandidates(span int) [][]Position {
	if span <= 0 || w.City == nil {
		return nil
	}
	city := w.City
	var out [][]Position

	addRun := func(tiles []Position) {
		for _, t := range tiles {
			if !city.Walkable(t) {
				return
			}
		}
		// Never close a tile that holds an entity: the pickup or dropoff
		// would become unusable and the closure would read as a broken map
		// rather than as traffic.
		for _, t := range tiles {
			if city.hasEntityAt(t) {
				return
			}
		}
		// Never close a charging tile: stranding a car is not a routing
		// decision the player can answer.
		for _, t := range tiles {
			if city.ChargingAt(t) {
				return
			}
		}
		cp := make([]Position, len(tiles))
		copy(cp, tiles)
		out = append(out, cp)
	}

	for y := range city.Height {
		for x := 0; x+span <= city.Width; x++ {
			run := make([]Position, 0, span)
			for i := range span {
				run = append(run, Position{x + i, y})
			}
			addRun(run)
		}
	}
	for x := range city.Width {
		for y := 0; y+span <= city.Height; y++ {
			run := make([]Position, 0, span)
			for i := range span {
				run = append(run, Position{x, y + i})
			}
			addRun(run)
		}
	}
	return out
}

// closureIsSafe reports whether closing these tiles leaves the city coherent.
//
// Two tests, both from the depot set:
//
//  1. Nothing that is reachable now may become unreachable. Stricter than
//     "nothing is stranded": a closure that shuts an empty cul-de-sac leaves a
//     car parked there with no way out, which the entity guard would never
//     notice.
//  2. No kitchen or customer may lose its route to the fleet.
//
// Scheduling validates overlapping candidates together before publishing them;
// this helper checks the supplied union against the depot-connected city.
func (w *World) closureIsSafe(tiles []Position) bool {
	city := w.City
	blocked := make(map[Position]bool, len(tiles))
	for _, t := range tiles {
		if !city.Walkable(t) {
			return false
		}
		blocked[t] = true
	}

	// Every tile that is reachable now must still be reachable after. This is
	// stricter than "nothing is stranded": a closure that cuts off an empty
	// cul-de-sac leaves a car parked there with no way out, which the entity
	// guard would never notice.
	reachBefore := w.reachFromSeeds(nil)
	reachAfter := w.reachFromSeeds(blocked)

	// Tiles inside the closure are exempt: they are the ones that may not be
	// entered, and a closed street is expected to be unreachable.
	for p := range reachBefore {
		if blocked[p] {
			continue
		}
		if !reachAfter[p] {
			return false
		}
	}

	// Entities on the far side of a closure must not lose their route.
	for _, k := range city.Kitchens {
		if city.IsHidden(k.Pos) || blocked[k.Pos] {
			continue
		}
		if reachBefore[k.Pos] && !reachAfter[k.Pos] {
			return false
		}
	}
	for _, cu := range city.Customers {
		if city.IsHidden(cu.Pos) || blocked[cu.Pos] {
			continue
		}
		if reachBefore[cu.Pos] && !reachAfter[cu.Pos] {
			return false
		}
	}
	return true
}

// reachFromSeeds is BFS from every DEPOT, optionally treating some tiles as
// impassable.
//
// Depots only, deliberately -- and this is the one place it must differ from
// City.StrandedEntities, which seeds from depots AND chargers because a tier
// stage may legitimately rely on a charger. A closure may not: the fleet
// starts at a depot and a car cannot teleport to a charger, so a charger is
// somewhere to drive TO, never a place a severed district can be served FROM.
//
// Seeding from chargers as well was a real defect, not a theory. Once
// b04_harbour_gate adds ch_harbour_gate, the harbour contains its own seed, so a
// closure across the harbour road passed the guard while leaving 59 tiles,
// k_sushi, c_docks, c_lighthouse and 5 of 8 cars unreachable from the only
// depot -- every run, at tick 5096 from the default seed, for 260 ticks.
//
// Chargers stay PASSABLE here: reaching one is still a valid route.
func (w *World) reachFromSeeds(blocked map[Position]bool) map[Position]bool {
	city := w.City
	reach := map[Position]bool{}
	var queue []Position

	push := func(p Position) {
		if reach[p] || blocked[p] || !city.Walkable(p) {
			return
		}
		reach[p] = true
		queue = append(queue, p)
	}
	for _, d := range city.Depots {
		push(d.Pos)
	}

	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, dir := range AllDirections {
			n, ok := p.Neighbour(dir)
			if !ok || reach[n] || blocked[n] || !city.Walkable(n) {
				continue
			}
			reach[n] = true
			queue = append(queue, n)
		}
	}
	return reach
}

// hasEntityAt reports whether a kitchen, customer, depot or charger sits on p.
func (c *City) hasEntityAt(p Position) bool {
	for _, k := range c.Kitchens {
		if k.Pos == p {
			return true
		}
	}
	for _, cu := range c.Customers {
		if cu.Pos == p {
			return true
		}
	}
	for _, d := range c.Depots {
		if d.Pos == p {
			return true
		}
	}
	for _, ch := range c.Chargers {
		if ch.Pos == p {
			return true
		}
	}
	return false
}

// ActiveClosures returns the closures live at the current tick, in a stable
// order. This is what the renderer, the movement rule and the snapshot all
// read, so there is exactly one definition of "closed right now".
func (w *World) ActiveClosures() []Closure {
	w.ensureDisruptions()
	var out []Closure
	for _, c := range w.closures {
		if c.ActiveAt(w.Tick) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ClosedAt reports whether a tile is closed by street works right now.
func (w *World) ClosedAt(p Position) bool {
	w.ensureDisruptions()
	for _, c := range w.closures {
		if c.ActiveAt(w.Tick) && c.Contains(p) {
			return true
		}
	}
	return false
}

// ClosedSet is the set of tiles closed right now, for renderers and for
// callers that need to test many tiles without a scan per tile.
//
// It returns NIL when nothing is closed (measured), not an empty map, and that
// is deliberate: it keeps the common case allocation-free, and a nil map is
// valid for reads, so `if closed[p]` works either way. What it is NOT safe for
// is writing — `closed[p] = true` on the no-closure path panics with
// "assignment to entry in nil map". A caller that builds on top of it must
// allocate its own map or use a read-only containment check.
func (w *World) ClosedSet() map[Position]bool {
	cl := w.ActiveClosures()
	if len(cl) == 0 {
		return nil
	}
	out := map[Position]bool{}
	for _, c := range cl {
		for _, p := range c.Tiles {
			out[p] = true
		}
	}
	return out
}

// blockReasonForCar explains why a car cannot enter a tile, including the
// closure rule. Hidden is checked before terrain because a hidden tile's
// terrain is a secret: reporting "water" for a fogged tile would leak the map.
func (w *World) blockReasonForCar(p Position, t CellType, car *Car) string {
	if w.City.IsHidden(p) {
		return "unexplored"
	}
	if w.ClosedAt(p) && !w.carIgnoresClosures(car) && !(car != nil && car.Pos == p) {
		return "closed for works"
	}
	if !t.Passable() {
		return string(t)
	}
	if reason := w.vehicleAccessBlockReason(car, p, t); reason != "" {
		return reason
	}
	return "unreachable"
}


// routeDistance is the class-agnostic distance over currently open streets.
// A deadline is a promise to the customer, not a per-vehicle quote: lane access,
// terrain restrictions, closure exemptions and peak bans do not alter it.
//
// Every deadline, nearest-kitchen query and reward distance goes through this
// rather than City.Distance, so a closure that lengthens a route lengthens the
// deadline with it. Quoting a deadline computed from the pre-closure route is
// how a player gets punished for traffic they did not create.
//
// It returns -1 only when no route exists over walkable terrain. A closed ORIGIN
// is NOT impossible: a closure blocks entry, and a car already standing on a
// closed tile may drive off, so DistanceAvoiding treats the origin as passable.
// Keeping those two rules aligned is what stops a closure that happens under a
// car from shortening the deadline it was already quoted (measured 16 ticks
// either side).
//
// Callers that sum legs should still handle -1 explicitly rather than adding it,
// because -1 means "no route", not "zero distance".
func (w *World) routeDistance(from, to Position) int {
	return w.cachedRouteDistance(from, to)
}

// RouteDistance is the walking distance a car would actually drive, taking
// street works into account. Callers outside the engine (the harness, an agent)
// need this rather than City.Distance, or they plan through closed streets.
//
// It ignores other cars, deliberately. A move into a full tile is refused but
// the queued direction is kept, so traffic costs a car ticks and never battery —
// the route is the same length either way. Pricing a detour around cars instead
// made every route look unaffordable and the fleet charged forever (measured
// 79 deliveries against 250, see the harness's nextStepToward).
//
// A car standing on a closed tile still gets a real distance, because the
// closure blocks entry rather than occupancy — verified: from a closed depot
// tile this returns 3 for a reachable customer, not -1. -1 means genuinely
// unreachable, so a planner may treat it as "no route".
//
// RouteWalkable is the odd one out and deliberately so: it answers "may a car
// ENTER here", which is still false for a closed tile even though the car on it
// can leave.
func (w *World) RouteDistance(from, to Position) int {
	return w.routeDistance(from, to)
}

// RouteWalkable reports whether a car may enter a tile, considering closures as
// well as terrain. Note this is about ENTRY, not occupancy: a car standing on a
// tile that closes under it can still leave.
func (w *World) RouteWalkable(p Position) bool {
	return w.City.Walkable(p) && !w.ClosedAt(p)
}

// StepToward returns the first single step on a shortest route from here to
// there, or "" when there is no route.
//
// It is closure-aware: it filters the neighbours it expands, so a closed tile is
// never entered, and it never tests the ORIGIN — a car standing on a tile that
// closed under it must still be able to drive off. RouteDistance now applies the
// same rule (a closure blocks entry, not occupancy), so the two agree on that
// case: measured from a closed depot tile, RouteDistance returns a real distance
// and StepToward a real direction, and the car moves.
//
// It exists for tooling and tests. It is NOT a player-facing autopilot: the
// game's rule is that the player queues every step (IDEA.txt D1), and nothing
// in the tick loop calls this.
//
// From == to returns "" rather than a direction, so "" is ambiguous between
// "already there" and "no route" — check the positions first if that matters.
//
// It plans through cars, deliberately. A move into a full tile is refused but the
// queued direction is kept, so a driver re-planning the same route every tick
// simply waits for the tile to clear — it does not stall forever, and detouring
// around traffic costs battery that traffic never costs. Measured three ways on
// the shipped map over 3000 ticks: waiting delivered 250, detouring while pricing
// the detour delivered 79, and detouring while pricing the straight route
// delivered 198 with 84 rescues. See cmd/drbrain's nextStepToward.
func (w *World) StepToward(from, to Position) Direction {
	if from == to {
		return ""
	}
	type node struct {
		p     Position
		first Direction
	}
	seen := map[Position]bool{from: true}
	queue := []node{{p: from}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range AllDirections {
			n, ok := cur.p.Neighbour(d)
			if !ok || seen[n] || !w.RouteWalkable(n) {
				continue
			}
			first := cur.first
			if cur.p == from {
				first = d
			}
			if n == to {
				return first
			}
			seen[n] = true
			queue = append(queue, node{p: n, first: first})
		}
	}
	return ""
}

// NearestChargers returns charging tiles reachable from start over open
// streets, nearest first.
//
// Two behaviours a caller will otherwise get wrong:
//
//   - The start tile is INCLUDED when it charges (distance 0). Measured from the
//     depot, which is a charging tile: [(3,3) (9,9)] — (3,3) is where we asked
//     from. So "nearest charger" answers "where should I go to charge", and a
//     caller that wants "somewhere else to charge" must skip results equal to
//     start.
//   - limit <= 0 means NO limit, not "none". Measured: limit 0 returns the full
//     list and limit 1 returns exactly one. A caller passing a computed budget of
//     zero silently gets everything.
//
// Ties break by Y then X, so the order is stable across calls and maps do not
// reshuffle the answer.
func (w *World) NearestChargers(start Position, limit int) []Position {
	return w.cachedNearestChargers(start, limit)
}

