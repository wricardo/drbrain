package engine

import "sort"

// KitchenSlots reports concurrent preparations, or zero when prep is disabled.
func (w *World) KitchenSlots(kitchenID string) int {
	if !w.Unlocked(MechKitchenPrep) {
		return 0
	}
	k, ok := w.kitchenByID(kitchenID)
	if !ok || len(k.PrepTicks) == 0 {
		return 0
	}
	return k.Slots
}

// KitchenQueue counts orders still preparing or waiting for a preparation slot.
// Ready food waiting for its courier no longer occupies the kitchen queue.
func (w *World) KitchenQueue(kitchenID string) int {
	if w.KitchenSlots(kitchenID) <= 0 {
		return 0
	}
	n := 0
	for _, o := range w.Orders {
		if o.KitchenID == kitchenID && (o.State == OrderPending || o.State == OrderAssigned) && o.ReadyTick > w.Tick {
			n++
		}
	}
	return n
}

// scheduleKitchen reserves preparation slots at spawn, not at assignment.
// Older reservations keep their completion times when food is collected or an
// order is cancelled; future spawns must not rewrite quoted promises.
func (w *World) scheduleKitchen(spawned *Order) {
	slots := w.KitchenSlots(spawned.KitchenID)
	if slots <= 0 {
		return
	}
	k, _ := w.kitchenByID(spawned.KitchenID)
	count := 0
	for _, o := range w.Orders {
		if o.KitchenID == k.ID && (o.State == OrderPending || o.State == OrderAssigned) &&
			(o.ReadyTick > w.Tick || o.CreatedTick == w.Tick) {
			count++
		}
	}
	queue := make([]*Order, 0, count)
	for _, o := range w.Orders {
		if o.KitchenID == k.ID && (o.State == OrderPending || o.State == OrderAssigned) &&
			(o.ReadyTick > w.Tick || o.CreatedTick == w.Tick) {
			queue = append(queue, o)
		}
	}
	sort.Slice(queue, func(i, j int) bool {
		if queue[i].CreatedTick != queue[j].CreatedTick {
			return queue[i].CreatedTick < queue[j].CreatedTick
		}
		return queue[i].ID < queue[j].ID
	})
	slots = min(slots, len(queue))
	available := make([]int64, slots)
	for i := range available {
		available[i] = w.Tick
	}
	for _, o := range queue {
		slot := 0
		for i := 1; i < slots; i++ {
			if available[i] < available[slot] {
				slot = i
			}
		}
		if o.CreatedTick == w.Tick {
			// Same-tick spawns are one FIFO cohort. Recompute it so ID ties
			// do not depend on append order (notably ord_10 versus ord_9).
			ready := available[slot] + w.ascensionKitchenPrep(int64(k.PrepTicks[o.Item]))
			if o.EffectiveKind() == KindScheduled {
				ready = max(ready, o.ReadyTick, o.CreatedTick+o.ScheduledLeadTicks)
			}
			if o != spawned && ready > o.ReadyTick {
				o.DeadlineTick += ready - o.ReadyTick
			}
			o.ReadyTick = ready
		}
		available[slot] = max(available[slot], o.ReadyTick)
	}
}

// markKitchenArrival records eligibility to wait only when work was assigned
// before arrival. Merely assigning a car that was already parked is not a
// visit, so the orders this arrival covers are captured here, once: an order
// assigned later still needs an arrival of its own.
func (w *World) markKitchenArrival(car *Car) {
	car.WaitingAt = nil
	car.WaitingOrders = nil
	k, ok := w.City.KitchenAt(car.Pos)
	if !ok {
		return
	}
	for _, o := range w.Orders {
		if o.State == OrderAssigned && o.AssignedCar == car.ID && o.KitchenID == k.ID && w.pickupWaitEnabled(o) {
			pos := car.Pos
			car.WaitingAt = &pos
			car.WaitingOrders = append(car.WaitingOrders, o.ID)
		}
	}
}

// waitingFor reports whether the registered arrival covers this order at the
// car's current tile, so only that work may be released without moving.
func (w *World) waitingFor(car *Car, o *Order) bool {
	return car.WaitingAt != nil && *car.WaitingAt == car.Pos && car.WaitingFor(o.ID)
}

// waitingAt reports whether standing still at p still collects covered work.
// The autopilot uses it as the "no detour needed" test, so it asks the same set
// the kitchen will release rather than any assignment at the tile.
func (w *World) waitingAt(car *Car, p Position) bool {
	if car.WaitingAt == nil || *car.WaitingAt != p || car.Pos != p {
		return false
	}
	for _, id := range car.WaitingOrders {
		o, ok := w.Order(id)
		if !ok || o.State != OrderAssigned || o.AssignedCar != car.ID {
			continue
		}
		if k, ok := w.kitchenByID(o.KitchenID); ok && k.Pos == p {
			return true
		}
	}
	return false
}

// waitReady reports whether any covered order has left preparation.
func (w *World) waitReady(car *Car, kitchen Kitchen) bool {
	for _, id := range car.WaitingOrders {
		o, ok := w.Order(id)
		if !ok || o.State != OrderAssigned || o.AssignedCar != car.ID || o.KitchenID != kitchen.ID {
			continue
		}
		if o.ReadyTick <= w.Tick {
			return true
		}
	}
	return false
}

// pruneWait drops entries the car can no longer collect and clears the arrival
// when none remain, so a wait never outlives the work it was granted for.
func (w *World) pruneWait(car *Car, kitchen Kitchen) {
	kept := car.WaitingOrders[:0]
	for _, id := range car.WaitingOrders {
		o, ok := w.Order(id)
		if ok && o.State == OrderAssigned && o.AssignedCar == car.ID && o.KitchenID == kitchen.ID && w.pickupWaitEnabled(o) {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		car.WaitingAt, car.WaitingOrders = nil, nil
		return
	}
	car.WaitingOrders = kept
}

// stepKitchenStrikes freezes unfinished preparation without changing its
// deadline promise. Ready food remains ready, but pickups wait for the strike
// to end. Overlapping strikes freeze a kitchen once, not once per event.
func (w *World) stepKitchenStrikes() {
	for _, o := range w.Orders {
		if (o.State == OrderPending || o.State == OrderAssigned) && o.ReadyTick > w.Tick && w.KitchenOnStrike(o.KitchenID) {
			o.ReadyTick++
		}
	}
}

// resolveWaitingKitchens runs after moved-car interactions, before expiry.
// Only the orders the arrival covered are released: a car parked while work is
// assigned to it later must still leave and come back for that work.
func (w *World) resolveWaitingKitchens() {
	for _, car := range w.Cars {
		if car.WaitingAt == nil {
			continue
		}
		if *car.WaitingAt != car.Pos {
			car.WaitingAt, car.WaitingOrders = nil, nil
			continue
		}
		k, ok := w.City.KitchenAt(car.Pos)
		if !ok {
			car.WaitingAt, car.WaitingOrders = nil, nil
			continue
		}
		if w.KitchenOnStrike(k.ID) {
			// A strike pauses the wait instead of voiding it: the arrival
			// stands, and the kitchen releases the food when work resumes.
			continue
		}
		if w.waitReady(car, k) {
			w.pickupAtKitchen(car, k, car.WaitingOrders)
		}
		w.pruneWait(car, k)
	}
}
