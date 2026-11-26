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
// before arrival. Merely assigning a car that was already parked is not a visit.
func (w *World) markKitchenArrival(car *Car) {
	car.WaitingAt = nil
	k, ok := w.City.KitchenAt(car.Pos)
	if !ok {
		return
	}
	for _, o := range w.Orders {
		if o.State == OrderAssigned && o.AssignedCar == car.ID && o.KitchenID == k.ID && w.pickupWaitEnabled(o) {
			pos := car.Pos
			car.WaitingAt = &pos
			return
		}
	}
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
func (w *World) resolveWaitingKitchens() {
	for _, car := range w.Cars {
		if car.WaitingAt == nil {
			continue
		}
		if *car.WaitingAt != car.Pos {
			car.WaitingAt = nil
			continue
		}
		k, ok := w.City.KitchenAt(car.Pos)
		if !ok {
			car.WaitingAt = nil
			continue
		}
		if w.KitchenOnStrike(k.ID) {
			continue
		}
		ready, waiting := false, false
		for _, o := range w.Orders {
			if o.State == OrderAssigned && o.AssignedCar == car.ID && o.KitchenID == k.ID && w.pickupWaitEnabled(o) {
				waiting = true
				if o.ReadyTick <= w.Tick {
					ready = true
					break
				}
			}
		}
		if !waiting {
			car.WaitingAt = nil
			continue
		}
		if !ready {
			continue
		}
		w.resolveTileInteractions(car)
		waiting = false
		for _, o := range w.Orders {
			if o.State == OrderAssigned && o.AssignedCar == car.ID && o.KitchenID == k.ID && w.pickupWaitEnabled(o) {
				waiting = true
				break
			}
		}
		if !waiting {
			car.WaitingAt = nil
		}
	}
}
