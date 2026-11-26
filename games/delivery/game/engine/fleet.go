package engine

// Parked reports whether a car is standing on a depot tile.
func (w *World) Parked(car *Car) bool {
	t, ok := w.City.At(car.Pos)
	return ok && t == DepotTile
}

// TowFee is what towing this car would cost, given the depot it would go to.
//
// The fee is priced by route distance so a cross-city recovery is not the same
// deal as a nudge from the next block, and floored so the free-teleport exploit
// (move a car one tile per tow) is never cheaper than just driving.
func (w *World) TowFee(car *Car, dest Position) int {
	if w.fleet.TowFeePerTile <= 0 && w.fleet.TowFeeMin <= 0 {
		return 0
	}
	fee := w.towDistance(car.Pos, dest) * w.fleet.TowFeePerTile
	if fee < w.fleet.TowFeeMin {
		fee = w.fleet.TowFeeMin
	}
	return fee
}

// towDistance is the distance a tow is priced on, and the distance used to pick
// which depot is nearest.
//
// It is the ROUTE the car would have had to drive, not City.Distance, because
// the fee is meant to price the recovery the player is buying. Every other
// player-facing distance in the engine (deadlines, rewards, nearest-kitchen, the
// harness bot) already goes through routeDistance; using the closure-blind
// primitive here undercharged a tow that had to be routed around street works.
// Measured case on the shipped map with a closure at [(7,3)(8,3)(9,3)]: a car at
// (3,16) is 13 tiles away as the crow flies but 23 by road, so the old fee was
// $26 against a fair $46.
//
// The fallback matters and is deliberate: routeDistance returns -1 when no route
// exists at all — a car sealed in by works, which is exactly when a player tows.
// Charging $0 for that would make the worst case the cheapest, so an unreachable
// car is priced on the straight-line distance instead. A tow is a teleport and
// does not need a route; the fee is a fairness heuristic, not a pathfinding
// proof, and it must never be zero just because the map is temporarily broken.
func (w *World) towDistance(from, to Position) int {
	if d := w.routeDistance(from, to); d > 0 {
		return d
	}
	if d := w.City.Distance(from, to); d > 0 {
		return d
	}
	return 0
}
