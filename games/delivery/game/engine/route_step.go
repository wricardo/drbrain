package engine

// RouteStepCost quotes entry without spending battery or mutating a car's queue.
// Planners must use the same class access, current closures and storm costs as
// the mover; a customer's deadline distance deliberately stays class-agnostic.
func (w *World) RouteStepCost(car *Car, p Position) (int, bool) {
	if car == nil || !w.City.Walkable(p) || (w.ClosedAt(p) && !w.carIgnoresClosures(car)) {
		return 0, false
	}
	terrain, _ := w.City.At(p)
	if w.vehicleAccessRestricted(car, p, terrain) {
		return 0, false
	}
	return w.disruptionMoveCost(p, car.Class), true
}
