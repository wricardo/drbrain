package main

import (
	"fmt"
	"slices"
	"strings"
)

// wake.go decides when the LLM's sleep ends: after the ticks it asked for, or
// at the first event it subscribed to. A stranded or towed car always ends it.

type waker struct {
	on        map[string]bool
	lateKnown map[string]bool // assigned orders already estimated late at decision time
}

func newWaker(on []string, s *Snapshot) *waker {
	w := &waker{on: map[string]bool{}, lateKnown: lateOrders(s)}
	for _, e := range on {
		w.on[e] = true
	}
	return w
}

// lateOrders returns the live orders whose car's tour delivers them late.
func lateOrders(s *Snapshot) map[string]bool {
	r := newRouter(newGrid(s))
	out := map[string]bool{}
	for _, car := range s.Cars {
		live := s.LiveOrdersFor(car.ID)
		if len(live) == 0 {
			continue
		}
		t := r.planTour(car, live)
		for _, o := range live {
			if !t.OK || t.Arrive[o.ID]+legSlack > o.TicksLeft || t.Spoiled[o.ID] {
				out[o.ID] = true
			}
		}
	}
	return out
}

// eventWake maps engine feed types to wake events. Order spawns are not here:
// the feed reports outcomes, not every order raised, so new work is detected by
// diffing the snapshot's order list (see newOrderIDs in check).
var eventWake = map[string]string{
	"order_delivered":      evDelivery,
	"order_expired":        evExpiry,
	"order_spoiled":        evExpiry,
	"disruption_announced": evClosure,
	"disruption_started":   evClosure,
	"disruption_ended":     evClosure,
	"tier_warning":         evTier,
	"tier_forced":          evTier,
	"tier_applied":         evTier,
	"contract_offered":     evContract,
	"contract_accepted":    evContract,
	"contract_settled":     evContract,
	"contract_penalty":     evContract,
	"customer_churned":     evChurn,
	"customer_returned":    evChurn,
	"customer_won_back":    evChurn,
	"bankruptcy_warning":   evBankruptcy,
	"car_stranded":         evStranded,
	"car_towed":            evStranded,
	"autopilot_stuck":      evStranded,
}

// newOrderIDs returns the ids present in cur but absent from prev.
func newOrderIDs(prev, cur *Snapshot) []string {
	known := make(map[string]bool, len(prev.OpenOrders))
	for _, o := range prev.OpenOrders {
		known[o.ID] = true
	}
	var out []string
	for _, o := range cur.OpenOrders {
		if !known[o.ID] {
			out = append(out, o.ID)
		}
	}
	slices.Sort(out)
	return out
}

// check returns why the wait should end after this slice, or "".
func (w *waker) check(prev, cur *Snapshot, events []Event, towed []string) string {
	var why []string
	add := func(ev, detail string) {
		if ev == evStranded || w.on[ev] {
			why = append(why, ev+" ("+detail+")")
		}
	}
	if len(towed) > 0 {
		add(evStranded, "towed "+strings.Join(towed, ","))
	}
	for _, e := range events {
		if ev, ok := eventWake[e.Type]; ok {
			add(ev, fmt.Sprintf("tick %d: %s", e.Tick, e.Message))
		}
	}
	// New work is a snapshot fact, not a feed row: the feed carries outcomes
	// (delivered, expired) rather than every order raised, and an order list
	// that grew is exactly what a new_order subscriber cares about.
	for _, id := range newOrderIDs(prev, cur) {
		add(evNewOrder, id+" was raised")
	}
	for _, c := range cur.Cars {
		p := prev.CarByID(c.ID)
		if p == nil {
			continue
		}
		if len(prev.LiveOrdersFor(c.ID)) > 0 && len(cur.LiveOrdersFor(c.ID)) == 0 {
			add(evCarFree, c.ID+" has no orders")
		}
		if c.MaxBattery > 0 && 4*c.Battery < c.MaxBattery && 4*p.Battery >= p.MaxBattery {
			add(evLowBattery, fmt.Sprintf("%s at %d/%d", c.ID, c.Battery, c.MaxBattery))
		}
	}
	if w.on[evLateRisk] {
		for id := range lateOrders(cur) {
			if !w.lateKnown[id] {
				w.lateKnown[id] = true
				add(evLateRisk, id+" is now estimated late")
			}
		}
	}
	if pn, cn := prev.NextTier(), cur.NextTier(); cn != nil && cn.Eligible && (pn == nil || !pn.Eligible || pn.ID != cn.ID) {
		add(evTier, fmt.Sprintf("%q is eligible", cn.Title))
	}
	slices.Sort(why)
	why = slices.Compact(why)
	if len(why) > 4 {
		why = append(why[:4], fmt.Sprintf("and %d more", len(why)-4))
	}
	return strings.Join(why, "; ")
}
