package engine

// CarClass returns an independent class quote. Planners can retain it rather
// than repeatedly copying restriction lists while exploring candidate routes.
func (w *World) CarClass(name string) (CarClassConfig, bool) {
	class, ok := w.carClasses[name]
	if !ok {
		return CarClassConfig{}, false
	}
	class.RestrictedTerrain = append([]string(nil), class.RestrictedTerrain...)
	class.PeakBannedDistricts = append([]string(nil), class.PeakBannedDistricts...)
	return class, true
}

// OrderKindSettings returns the configured rule without exposing its curve pointer.
func (w *World) OrderKindSettings(kind OrderKind) (OrderKindConfig, bool) {
	rule, ok := w.orderKindsCfg[kind]
	if rule.SizeByP != nil {
		curve := *rule.SizeByP
		rule.SizeByP = &curve
	}
	return rule, ok
}

// BillingDayTicks is zero when no operating-day clock is configured.
func (w *World) BillingDayTicks() int64 { return w.billingDayTicks() }

// ChargingRateAt includes the currently active outage, not unannounced future events.
func (w *World) ChargingRateAt(p Position) int { return w.chargeRate(p) }

// NewCarMonthlyCost estimates a fresh, working vehicle at current pressure.
// It excludes shared rents, licence fees and interest already in Economy().
func (w *World) NewCarMonthlyCost(name string) (int, bool) {
	class, ok := w.carClasses[name]
	if !ok || !w.economyEnabled() {
		return 0, ok
	}
	wage, maintenance := w.classDailyCosts(&class, false, 0, true)
	return (wage + maintenance) * int(w.ticksPerMonth/w.billingDayTicks()), true
}

// RouteQuote shares the current tick's class-aware route and energy memo.
func (w *World) RouteQuote(car *Car, from, to Position) (steps, energy int, ok bool) {
	if car == nil {
		return 0, 0, false
	}
	node, ok := w.autopilotRoutes(from, car.Class).get(to)
	return node.steps, node.energy, ok
}

// RouteDirection follows cached parents without allocating a path or rerunning BFS.
// An already-reached destination has no next direction.
func (w *World) RouteDirection(car *Car, from, to Position) (Direction, bool) {
	if car == nil || from == to {
		return "", false
	}
	routes := w.autopilotRoutes(from, car.Class)
	node, ok := routes.step(to)
	if !ok {
		return "", false
	}
	for node.steps > 1 {
		node, ok = routes.step(node.parent)
		if !ok {
			return "", false
		}
	}
	return node.dir, node.steps == 1
}

// ForecastDisruptionAt tests announced or active intervals intersecting
// [Tick, through] without materializing affected-tile snapshot lists.
func (w *World) ForecastDisruptionAt(kind DisruptionKind, p Position, through int64) bool {
	if through < w.Tick {
		return false
	}
	if _, onGrid := w.City.At(p); !onGrid {
		return false
	}
	w.ensureDisruptions()
	for _, d := range w.disruptions {
		if d.Kind != kind || d.AnnounceTick > w.Tick || d.StartTick > through || d.EndTick <= w.Tick {
			continue
		}
		switch kind {
		case DisruptionClosure:
			for _, tile := range d.Tiles {
				if tile == p {
					return true
				}
			}
		case DisruptionStrike:
			for _, kitchen := range w.City.Kitchens {
				if kitchen.ID == d.KitchenID && kitchen.Pos == p {
					return true
				}
			}
		default:
			if w.disruptionCovers(d, p) {
				return true
			}
		}
	}
	return false
}
