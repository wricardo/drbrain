package main

// fleetLedger remembers when this player bought each car and when each car
// last held a live order.
//
// The GraphQL snapshot has no acquisition field, so "this van is two ticks old"
// and "this car has been idle eighty ticks" are facts only the player can
// supply. They are printed in the sell question so Jev can judge a sale, and
// they are never used to refuse one: the decision is Jev's.
type fleetLedger struct {
	bought   map[string]int // car id -> tick it was bought at
	lastBusy map[string]int // car id -> last tick it held a live order
	// target is Jev's own fleet-size answer from the previous cycle, and the
	// gate on the sell question: a sale is only offered while the fleet is above
	// it. Asking for one otherwise produced 170 answers in run 5 that execution
	// dropped for contradicting the same cycle's "keep".
	target int
}

func newFleetLedger() *fleetLedger {
	return &fleetLedger{bought: map[string]int{}, lastBusy: map[string]int{}}
}

// observe records which cars are currently working. A car that is idle now but
// held an order moments ago is not dead weight: it just finished a delivery and
// its next job has not been raised yet, which is what the idle figure shows.
func (f *fleetLedger) observe(s *Snapshot) {
	for _, car := range s.Cars {
		if len(s.LiveOrdersFor(car.ID)) > 0 {
			f.lastBusy[car.ID] = s.Tick
		}
	}
}

// idleFor returns how many ticks a car has been without a live order, or -1
// when it has never been seen busy in this run.
func (f *fleetLedger) idleFor(id string, tick int) int {
	at, ok := f.lastBusy[id]
	if !ok {
		return -1
	}
	return tick - at
}

// record notes a purchase at the tick it was made.
func (f *fleetLedger) record(id string, tick int) {
	f.bought[id] = tick
}

// forget drops a car this player sold.
func (f *fleetLedger) forget(id string) {
	delete(f.bought, id)
}

// setTarget remembers Jev's fleet-size answer for the next cycle.
func (f *fleetLedger) setTarget(n int) { f.target = n }

// wantsFewer reports whether the last target was below the current fleet size,
// which is the only case where offering a sale is not a contradiction.
func (f *fleetLedger) wantsFewer(current int) bool {
	return f.target > 0 && f.target < current
}

// newCars returns the ids present in after but not in before, which is how a
// purchase is identified: buyCar returns no id, only the refreshed snapshot.
func newCars(before, after *Snapshot) []Car {
	had := make(map[string]bool, len(before.Cars))
	for _, c := range before.Cars {
		had[c.ID] = true
	}
	var out []Car
	for _, c := range after.Cars {
		if !had[c.ID] {
			out = append(out, c)
		}
	}
	return out
}
