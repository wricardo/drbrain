package engine

import (
	"testing"
)

const canarySeed uint64 = 6

// runSim drives the world for n ticks with simple play: buy what is affordable,
// tow stranded cars, assign pending orders, drive each car one step toward its
// goal. It deliberately mirrors cmd/drbrain rather than importing it (that is
// package main), so the engine suite covers the same shape of play.
func runSim(t *testing.T, w *World, ticks int) {
	t.Helper()
	for range ticks {
		// Unstick first: a stranded car is a permanent dead end.
		for _, c := range w.Cars {
			if c.State(w.City) == CarStranded {
				_ = w.Tow(c.ID)
			}
		}
		// Assign pending work to an idle car with room, one order per car.
		// Without the "already busy" check the harness hands several orders to
		// the same car and they expire unclaimed, which is not something a
		// player can do. cmd/drbrain's nearestFreeCar applies the same rule.
		for _, o := range w.OpenOrders() {
			if o.State != OrderPending {
				continue
			}
			for _, c := range w.Cars {
				if c.State(w.City) == CarStranded || busy(w, c) {
					continue
				}
				if c.Class.Capacity >= o.Boxes() {
					_ = w.AssignOrder(o.ID, c.ID)
					break
				}
			}
		}
		// Give up work this car can never finish. A full battery that still
		// cannot cover the next leg means waiting on the charger forever; the
		// honest move is to release the order so a nearer one can be claimed.
		// Longer deadlines make this reachable: the order no longer expires out
		// from under a car parked on a charger 40 tiles from the kitchen.
		for _, c := range w.Cars {
			if c.State(w.City) == CarStranded || len(c.Cargo) > 0 {
				continue
			}
			if c.Battery < c.Class.MaxBattery {
				continue
			}
			o, ok := assignedOrder(w, c)
			if !ok {
				continue
			}
			goal, ok := simGoal(w, c)
			if !ok {
				continue
			}
			if d := w.RouteDistance(c.Pos, goal); d < 0 || d+1 > c.Battery {
				_ = w.UnassignOrder(o.ID)
			}
		}
		// Drive each car one step toward its goal, diverting to charge when the
		// next leg is longer than the battery can cover.
		for _, c := range w.Cars {
			if c.State(w.City) == CarStranded {
				continue
			}
			goal, ok := simGoal(w, c)
			if !ok {
				continue
			}
			if stop, needs := simNeedsCharge(w, c, goal); needs {
				goal = stop
			}
			if dir := w.StepToward(c.Pos, goal); dir != "" {
				_ = w.QueueMove(c.ID, dir)
			}
		}
		w.AdvanceNoPause()
	}
}

// assignedOrder returns the order currently claimed by the car, if any.
func assignedOrder(w *World, c *Car) (*Order, bool) {
	for _, o := range w.Orders {
		if o.AssignedCar == c.ID && o.State == OrderAssigned {
			return o, true
		}
	}
	return nil, false
}

// busy reports whether a car already carries cargo or has an order assigned.
// The harness treats such a car as unavailable, matching a player who finishes
// one delivery before claiming the next.
func busy(w *World, c *Car) bool {
	if len(c.Cargo) > 0 {
		return true
	}
	for _, o := range w.Orders {
		if o.AssignedCar == c.ID && o.State == OrderAssigned {
			return true
		}
	}
	return false
}

// simGoal is the tile a car is trying to reach: its order's customer once it is
// carrying, otherwise the kitchen.
func simGoal(w *World, c *Car) (Position, bool) {
	if len(c.Cargo) == 0 {
		for _, o := range w.Orders {
			if o.AssignedCar == c.ID && o.State == OrderAssigned {
				for _, k := range w.City.Kitchens {
					if k.ID == o.KitchenID {
						return k.Pos, true
					}
				}
			}
		}
		return Position{}, false
	}
	o, ok := w.Order(c.Cargo[0])
	if !ok {
		return Position{}, false
	}
	for _, cu := range w.City.Customers {
		if cu.ID == o.CustomerID {
			return cu.Pos, true
		}
	}
	return Position{}, false
}

// simNeedsCharge reports whether the car should divert to a charger before
// continuing. Without this a naive driver strands constantly and the resulting
// tow storm looks like an upkeep problem rather than a harness problem — which
// is exactly the trap this whole investigation fell into once already.
func simNeedsCharge(w *World, c *Car, goal Position) (Position, bool) {
	toGoal := w.RouteDistance(c.Pos, goal)
	// Standing on a charger is only "recovering" once it can actually make the
	// next leg. Returning early whenever ChargingAt was true made the car drive
	// off the tile the moment a goal existed, so with a long deadline it
	// bounced between the charger and its neighbour and never refilled.
	if w.City.ChargingAt(c.Pos) {
		if toGoal >= 0 && toGoal+1 > c.Battery {
			return c.Pos, true // hold still until the battery covers the leg
		}
		return Position{}, false
	}
	if toGoal < 0 {
		return Position{}, false
	}
	if toGoal+1 <= c.Battery {
		return Position{}, false // enough for this leg
	}
	// Not enough charge: divert to the nearest charger or depot.
	best := Position{}
	found := false
	for _, p := range w.NearestChargers(c.Pos, 0) {
		if p == c.Pos {
			continue
		}
		if !found || w.City.Distance(c.Pos, p) < w.City.Distance(c.Pos, best) {
			best, found = p, true
		}
	}
	if !found {
		return Position{}, false
	}
	return best, true
}

// Preserve the shipped canary workload while the operating-cost model changes.
func TestEconomyStableCanaryWorkload(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	if cfg.Economy == nil {
		t.Fatal("shipped map has no economy configured")
	}
	cfg.Pressure.AlphaPerMonth = 0
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 0.5, Min: 0.5, Max: 0.5}
	cfg.Pressure.Curves.CooldownScale = Curve{Base: 1, Min: 1, Max: 1}
	cfg.OrderKinds = map[OrderKind]OrderKindConfig{
		KindStandard: {Weight: Curve{Base: 1, Min: 1, Max: 1}, MinSize: 1, MaxSize: 3, DeadlineMult: 1, PayMult: 1},
	}
	cfg.Tiers = []TierConfig{FreeStartTier(cfg)}
	w, err := NewWorldSeeded(city, cfg, canarySeed)
	if err != nil {
		t.Fatal(err)
	}
	runSim(t, w, 3000)
	if w.Ledger.Reputation < 2 || w.Ledger.Deliveries < 80 {
		t.Fatalf("canary collapsed: reputation %.2f, deliveries %d, expired %d, operations $%d",
			w.Ledger.Reputation, w.Ledger.Deliveries, w.Ledger.ExpiredOrders, w.Ledger.OperationsPaid)
	}
}
