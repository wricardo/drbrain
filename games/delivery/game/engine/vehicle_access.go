package engine

// Access restrictions apply to entry, never to the tile a car is leaving. Peak
// bans therefore cannot trap a vehicle merely because the rush hour started.
func (w *World) vehicleAccessRestricted(car *Car, p Position, terrain CellType) bool {
	return w.vehicleAccessBlockReason(car, p, terrain) != ""
}

func (w *World) vehicleAccessBlockReason(car *Car, p Position, terrain CellType) string {
	if car == nil || !w.Unlocked(MechVehicleAccess) {
		return ""
	}
	if terrain == LaneTile && !car.Class.LaneAccess {
		return "lane requires lane_access"
	}
	for _, restricted := range car.Class.RestrictedTerrain {
		if terrain == CellType(restricted) {
			return "terrain restricted for this class"
		}
	}
	if len(car.Class.PeakBannedDistricts) == 0 || !w.IsPeak() {
		return ""
	}
	// A ban covers all of its district's rectangles, including overlaps with
	// other districts. No map iteration or per-move district slice is needed.
	for _, name := range car.Class.PeakBannedDistricts {
		for _, rect := range w.City.Districts[name].Rects {
			if p.X >= rect[0] && p.X <= rect[2] && p.Y >= rect[1] && p.Y <= rect[3] {
				return "district banned during peak"
			}
		}
	}
	return ""
}

func (w *World) carIgnoresClosures(car *Car) bool {
	return car != nil && car.Class.IgnoresClosures && w.Unlocked(MechVehicleAccess)
}
