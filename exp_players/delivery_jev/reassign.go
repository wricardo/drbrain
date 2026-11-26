package main

// reassign.go rescues orders that were assigned to a car and have since become
// late for it. An assignment is only checked when it is made; a closure, a
// charging detour or another order added to the same tour can make it late
// afterwards, and nothing but unassigning lets a better-placed car take it.

// Reassignment moves one order, not yet picked up, from one car to another.
type Reassignment struct {
	Order string
	From  string
	To    string
}

// lateReassignments lists the moves that turn a late ASSIGNED order into an
// on-time one. An order is moved only when another car can deliver it within
// its deadline without making that car's own orders late; otherwise it stays,
// because releasing it would only trade a late delivery for an expiry.
// PICKED_UP orders never move: their boxes are already in the hold.
func lateReassignments(s *Snapshot) []Reassignment {
	r := newRouter(newGrid(s))
	cur := *s
	cur.OpenOrders = append([]Order(nil), s.OpenOrders...)

	var out []Reassignment
	for _, car := range cur.Cars {
		// Each move changes the car's tour, so look again after every one. The
		// order count bounds the loop: an order moves at most once.
		for range len(cur.OpenOrders) {
			m, ok := lateOrderMove(r, &cur, car)
			if !ok {
				break
			}
			out = append(out, m)
			selected := cur.OrderByID(m.Order)
			for _, member := range cur.assignmentOrders(*selected) {
				cur.OrderByID(member.ID).AssignedCar = m.To
			}
		}
	}
	return out
}

// lateOrderMove finds the first ASSIGNED order on car that is late on its tour
// and has an on-time alternative on another car.
func lateOrderMove(r *router, s *Snapshot, car Car) (Reassignment, bool) {
	live := s.LiveOrdersFor(car.ID)
	if len(live) == 0 {
		return Reassignment{}, false
	}
	tour := r.planTour(car, live)
	var others []Car
	for _, c := range s.Cars {
		if c.ID != car.ID {
			others = append(others, c)
		}
	}
	for _, o := range live {
		if o.State != "ASSIGNED" {
			continue
		}
		// A tour that cannot be driven at all makes every order on it late.
		if tour.OK && tour.Arrive[o.ID]+legSlack <= o.safeTicks(s.Tick) {
			continue
		}
		if a := r.assessCars(s, o, others); a.OK {
			return Reassignment{Order: o.ID, From: car.ID, To: a.CarID}, true
		}
	}
	return Reassignment{}, false
}
