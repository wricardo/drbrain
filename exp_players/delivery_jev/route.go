package main

import (
	"fmt"
	"strings"
)

// route.go plans a pickup-and-delivery tour that is allowed to stop at a charge
// tile. The old planner demanded that a whole tour (plus a trip to a charger at
// the end) fit in the battery the car held, so on a map where the depot is 30
// steps from a kitchen most orders were "infeasible" for a 48-battery scooter
// even though a charger sits on the way.
//
// Charging is modelled as: a car that reaches a charge tile may wait there until
// it is full. The queued moves cannot express a wait, so a plan only ever
// queues moves up to its FIRST charge stop; the car then idles on the tile
// (charging) and the next decision cycle re-plans from the new state.

// stopMargin is the battery kept in hand when arriving at a kitchen or customer.
const stopMargin = 2

// chargeRates holds the city's charging numbers, read from the city config at
// start. The defaults are the pessimistic shipped-map values.
type chargeRates struct {
	Depot      int // battery per tick at a depot
	Charger    int // battery per tick at a standalone charger
	Price      int // dollars per full tick at a standalone charger
	DepotPrice int // dollars per full tick at a depot; 0 is free
}

var rates = chargeRates{Depot: 6, Charger: 2}

// classStepCost is each car class's battery per step from the city config.
// Bigger vehicles burn more per tile; a missing class burns 1.
var classStepCost = map[string]int{}

func stepCostOf(class string) int {
	if k := classStepCost[class]; k > 0 {
		return k
	}
	return 1
}

func (g *grid) isDepot(p Point) bool {
	for _, d := range g.depots {
		if d.X == p.X && d.Y == p.Y {
			return true
		}
	}
	return false
}

func (g *grid) charges(p Point) bool { return g.isDepot(p) || g.isCharger(p) }

// rateAt is the battery a car gains per tick on this tile, sharing a depot's
// bays with the cars already standing there. The engine charges at most
// ChargeSlots cars per depot tick, in id order, so a fleet larger than the bay
// count recharges in turns: nine cars at eight bays fill at 8/9 of the rate for
// the last car, not at the full rate each.
func (g *grid) rateAt(p Point) int {
	r, slots := rates.Charger, 0
	for _, d := range g.depots {
		if d.X == p.X && d.Y == p.Y {
			r, slots = rates.Depot, d.ChargeSlots
			break
		}
	}
	if r < 1 {
		r = 1
	}
	if n := g.cars[key(p.X, p.Y)]; slots > 0 && n > slots {
		if share := r * slots / n; share >= 1 {
			return share
		}
		return 1
	}
	return r
}

func ceilDiv(a, b int) int {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// hop is a charge-tile waypoint inside a leg.
type hop struct {
	P    Point
	Hold bool // wait on the current tile instead of driving
	Wait int  // estimated ticks spent charging there
}

// leg is the cheapest way to get from one point to the next stop.
type leg struct {
	Hops   []hop
	Ticks  int // travel steps plus charging waits
	Arrive int // battery on arrival at the stop
}

type legKey struct{ ax, ay, bx, by int }

// router memoises battery cost between two points for one planning pass.
type router struct {
	g    *grid
	memo map[legKey]int
	step int // battery per step of the car being planned
}

func newRouter(g *grid) *router { return &router{g: g, memo: map[legKey]int{}, step: 1} }

// energy is the battery a drive of path cost c burns for the planned class.
// The path cost counts a step once plus the ground surcharge; scaling all of it
// overstates ground for bigger classes, which only keeps plans safer.
func (r *router) energy(c int) int { return c * max(r.step, 1) }

const unreachable = 1 << 20

// legSlack is the margin, in ticks, a delivery must beat its deadline by. The
// estimate ignores queueing at kitchens and chargers and the odd refused move.
const legSlack = 2

func (r *router) cost(a, b Point) int {
	k := legKey{a.X, a.Y, b.X, b.Y}
	if c, ok := r.memo[k]; ok {
		return c
	}
	_, c, ok := r.g.path(a.X, a.Y, b.X, b.Y)
	if !ok {
		c = unreachable
	}
	r.memo[k] = c
	return c
}

// legPlan finds the fastest way for a car at `from` holding `battery` (of
// `maxB`) to reach `to`, charging only as much as the next leg needs: a charge
// tile is a place to wait until the battery covers the drive that follows, not
// until the pack is full. `tail` is the battery wanted on arrival beyond
// stopMargin, so the car is not stranded at the next stop.
func (r *router) legPlan(from Point, battery, maxB int, to Point, tail int) (leg, bool) {
	nodes := []Point{from}
	for _, c := range r.g.chargeSpots() {
		if (c.X == from.X && c.Y == from.Y) || (c.X == to.X && c.Y == to.Y) {
			continue
		}
		nodes = append(nodes, c)
	}
	stop := len(nodes)
	nodes = append(nodes, to)

	n := len(nodes)
	dist := make([]int, n)
	bat := make([]int, n)
	prev := make([]int, n)
	wait := make([]int, n) // charge ticks spent at prev before driving to this node
	done := make([]bool, n)
	for i := range dist {
		dist[i], prev[i] = unreachable, -1
	}
	dist[0], bat[0] = 0, battery
	originCharges := r.g.charges(from)
	for {
		u := -1
		for i := range n {
			if !done[i] && dist[i] < unreachable && (u < 0 || dist[i] < dist[u]) {
				u = i
			}
		}
		if u < 0 || u == stop {
			break
		}
		done[u] = true
		canCharge := u != 0 || originCharges
		for v := range n {
			if done[v] || v == u || v == 0 {
				continue
			}
			c := r.cost(nodes[u], nodes[v])
			if c >= unreachable {
				continue
			}
			need := r.energy(c) + 1
			if v == stop {
				need = r.energy(c) + stopMargin + tail
			}
			have, wt := bat[u], 0
			if need > have {
				if !canCharge || need > maxB {
					continue
				}
				wt = ceilDiv(need-have, r.g.rateAt(nodes[u]))
				have = need
			}
			if d := dist[u] + wt + c; d < dist[v] {
				dist[v], prev[v], wait[v], bat[v] = d, u, wt, have-r.energy(c)
			}
		}
	}
	if dist[stop] >= unreachable {
		return leg{}, false
	}
	out := leg{Ticks: dist[stop], Arrive: bat[stop]}
	var rev []int
	for v := stop; v != 0; v = prev[v] {
		rev = append(rev, v)
	}
	// rev holds the nodes after the origin, last first; wait[v] is the charge
	// taken at the node before v.
	at := 0
	for i := len(rev) - 1; i >= 0; i-- {
		v := rev[i]
		if w := wait[v]; w > 0 {
			out.Hops = append(out.Hops, hop{P: nodes[at], Hold: at == 0, Wait: w})
		}
		at = v
	}
	return out, true
}

// stop is one place a car must visit for its live orders. Pickup and dropoff
// are automatic on arrival.
type stop struct {
	P     Point
	Label string
	Order string
	Drop  bool
	after int // index of the pickup this dropoff follows, or -1
	Ready int // earliest relative pickup tick
	Cold  bool
}

// orderStops lists and orders the stops of a car's live orders. Pickups come
// before their dropoffs but may interleave with other orders' dropoffs; the
// order is the one that makes the fewest deliveries late, then drives least.
func (r *router) orderStops(car Car, live []Order) ([]stop, bool) {
	g := r.g
	now := 0
	if g.snapshot != nil {
		now = g.snapshot.Tick
	}
	var st []stop
	left := map[string]int{}
	for _, o := range live {
		left[o.ID] = o.safeTicks(now)
		after := -1
		if o.State == "ASSIGNED" {
			k, ok := g.kitchens[o.Kitchen.ID]
			if !ok {
				return nil, false
			}
			after = len(st)
			ready := max(0, o.ReadyTick-now)
			if k.X == car.X && k.Y == car.Y {
				// Assignment does not pick up immediately; allow a tick
				// for the engine's automatic kitchen pass before leaving.
				ready = max(ready, 1)
			}
			st = append(st, stop{P: k, Label: "kitchen (" + k.ID + ")", Order: o.ID, after: -1, Ready: ready, Cold: o.Kind == "COLD"})
		}
		c, ok := g.customers[o.Customer.ID]
		if !ok {
			return nil, false
		}
		st = append(st, stop{P: c, Label: "customer (" + c.ID + ")", Order: o.ID, Drop: true, after: after, Cold: o.Kind == "COLD"})
	}
	start := Point{X: car.X, Y: car.Y}
	// Cold pickup requires an empty hold; while cold is aboard all other
	// pickups wait until its drop. Assigned reservations alone are not cargo.
	available := func(i int, used []bool) bool {
		if used[i] || (st[i].after >= 0 && !used[st[i].after]) {
			return false
		}
		if st[i].Drop {
			return true
		}
		carrying, cold := 0, false
		for j, drop := range st {
			if !drop.Drop || used[j] || (drop.after >= 0 && !used[drop.after]) {
				continue
			}
			carrying++
			cold = cold || drop.Cold
		}
		return !cold && (!st[i].Cold || carrying == 0)
	}
	advance := func(total, cost int, target stop) int {
		return max(total+cost, target.Ready)
	}
	eval := func(seq []int) (int, int) {
		cur, total, late := start, 0, 0
		for _, i := range seq {
			c := r.cost(cur, st[i].P)
			if c >= unreachable {
				return len(seq) + 1, unreachable
			}
			total = advance(total, c, st[i])
			cur = st[i].P
			if st[i].Drop && total+legSlack > left[st[i].Order] {
				late++
			}
		}
		return late, total
	}
	var best []int
	used := make([]bool, len(st))
	cur, total := start, 0
	for len(best) < len(st) {
		bi, bc := -1, unreachable
		for i := range st {
			if !available(i, used) {
				continue
			}
			c := r.cost(cur, st[i].P)
			if c < unreachable {
				if arrival := advance(total, c, st[i]); arrival < bc {
					bi, bc = i, arrival
				}
			}
		}
		if bi < 0 {
			return nil, false
		}
		used[bi] = true
		best = append(best, bi)
		cur, total = st[bi].P, bc
	}
	if len(st) <= 8 {
		bestLate, bestCost := eval(best)
		clear(used)
		seq := make([]int, 0, len(st))
		var rec func(cur Point, total, late int)
		rec = func(cur Point, total, late int) {
			if late > bestLate || (late == bestLate && total >= bestCost) {
				return
			}
			if len(seq) == len(st) {
				bestLate, bestCost = late, total
				best = append(best[:0], seq...)
				return
			}
			for i := range st {
				if !available(i, used) {
					continue
				}
				c := r.cost(cur, st[i].P)
				if c >= unreachable {
					continue
				}
				arrival := advance(total, c, st[i])
				l := late
				if st[i].Drop && arrival+legSlack > left[st[i].Order] {
					l++
				}
				used[i] = true
				seq = append(seq, i)
				rec(st[i].P, arrival, l)
				seq = seq[:len(seq)-1]
				used[i] = false
			}
		}
		rec(start, 0, 0)
	}
	out := make([]stop, len(best))
	for i, j := range best {
		out[i] = st[j]
	}
	return out, true
}

// Tour is the outcome of planning every live order on one car.
type Tour struct {
	OK          bool
	Reason      string
	Ticks       int // estimated ticks to finish every stop, charging included
	ChargeStops int
	Label       string
	Moves       []string       // moves to queue this cycle (up to the first charge stop)
	Hold        bool           // the first step is to wait on the current charge tile
	WaitTicks   int            // ticks until the first hop/hold completes
	Arrive      map[string]int // order id -> estimated tick of its delivery
	Pickup      map[string]int // relative pickup ticks, including readiness waits
}

// tailAfter is the battery a car should still hold on reaching stops[i]: enough
// to get to the next stop or to a charge tile, whichever is nearer.
func (r *router) tailAfter(stops []stop, i int) int {
	best := unreachable
	if i+1 < len(stops) {
		best = r.cost(stops[i].P, stops[i+1].P)
	}
	for _, p := range r.g.chargeSpots() {
		if c := r.cost(stops[i].P, p); c < best {
			best = c
		}
	}
	if best >= unreachable {
		return 0
	}
	return r.energy(best)
}

// planTour plans the car's live orders from where it stands now.
func (r *router) planTour(car Car, live []Order) Tour {
	if g := r.g.forCar(car); g != r.g {
		return newRouter(g).planTour(car, live)
	}
	r.step = stepCostOf(car.ClassName)
	stops, ok := r.orderStops(car, live)
	if !ok {
		return Tour{Reason: "a stop is not on the map or unreachable"}
	}
	t := Tour{OK: true, Arrive: map[string]int{}, Pickup: map[string]int{}}
	cur := Point{X: car.X, Y: car.Y}
	b := car.Battery
	frozen := false // moves are queued only up to the first charge stop
	var labelParts []string
	for i, st := range stops {
		lp, ok := r.legPlan(cur, b, car.MaxBattery, st.P, r.tailAfter(stops, i))
		if !ok {
			lp, ok = r.legPlan(cur, b, car.MaxBattery, st.P, 0)
		}
		if !ok {
			return Tour{Reason: fmt.Sprintf("cannot reach %s with battery %d/%d even using charge stops", st.Label, b, car.MaxBattery)}
		}
		t.Ticks += lp.Ticks
		t.ChargeStops += len(lp.Hops)
		if st.Drop {
			t.Arrive[st.Order] = t.Ticks
		}
		labelParts = append(labelParts, st.Label)
		if !frozen {
			if len(lp.Hops) == 0 {
				path, _, _ := r.g.path(cur.X, cur.Y, st.P.X, st.P.Y)
				t.Moves = append(t.Moves, path...)
			} else {
				h := lp.Hops[0]
				frozen = true
				t.WaitTicks = h.Wait
				if h.Hold {
					t.Hold = true
					t.Label = fmt.Sprintf("charge here (%d,%d) before %s", cur.X, cur.Y, st.Label)
				} else {
					path, _, _ := r.g.path(cur.X, cur.Y, h.P.X, h.P.Y)
					t.Moves = append(t.Moves, path...)
					t.Label = fmt.Sprintf("charger (%d,%d) on the way to %s", h.P.X, h.P.Y, st.Label)
				}
			}
		}
		if !st.Drop {
			t.Pickup[st.Order] = max(t.Ticks, st.Ready)
			if st.Ready > t.Ticks {
				// Queue the approach, never the departure before pickup.
				if !frozen {
					frozen = true
					t.WaitTicks = st.Ready - t.Ticks
					if len(t.Moves) == 0 {
						t.Hold = true
					}
					t.Label = fmt.Sprintf("wait at %s until ready in %d ticks", st.Label, st.Ready)
				}
				t.Ticks = st.Ready
			}
		}
		cur, b = st.P, lp.Arrive
	}
	if t.Label == "" {
		t.Label = strings.Join(labelParts, " -> ")
	}
	// Do not finish a tour stranded away from any charge tile.
	if spots := r.g.chargeSpots(); len(spots) > 0 {
		best := unreachable
		for _, p := range spots {
			if c := r.cost(cur, p); c < best {
				best = c
			}
		}
		if r.energy(best) > b {
			return Tour{Reason: fmt.Sprintf("would end with battery %d, %d from the nearest charge tile", b, r.energy(best))}
		}
	}
	return t
}

// Assessment says whether a pending order could be served and by which car.
type Assessment struct {
	OK          bool
	CarID       string
	Ticks       int // estimated tick of this order's delivery
	ChargeStops int
	Reason      string
	// Range is true when the order failed on battery/route/time rather than
	// on capacity, so a charger (not a bigger car) would help.
	Range bool
}

func (r *router) assess(s *Snapshot, order Order) Assessment {
	return r.assessCars(s, order, s.Cars)
}

// assessCars finds the car that could add `order` to its live orders and
// deliver it with the earliest arrival, without making any order already on
// that car late that was on time before.
func (r *router) assessCars(s *Snapshot, order Order, cars []Car) Assessment {
	group := s.assignmentOrders(order)
	groupIDs := make(map[string]bool, len(group))
	boxes := 0
	for _, o := range group {
		groupIDs[o.ID] = true
		boxes += o.Quantity
	}
	best := Assessment{Ticks: unreachable}
	reason := "no car"
	rangeFail := false
	onTime := func(o Order, t Tour) bool {
		if t.Arrive[o.ID]+legSlack > o.TicksLeft {
			return false
		}
		if o.SpoilTick != nil && t.Arrive[o.ID] > *o.SpoilTick-s.Tick {
			return false
		}
		if o.Kind == "COLD" && o.State != "PICKED_UP" && cityRules != nil {
			if limit := cityRules.OrderKinds["cold"].MaxCargoTicks; limit > 0 && t.Arrive[o.ID]-t.Pickup[o.ID] > limit {
				return false
			}
		}
		return true
	}
	for _, car := range cars {
		planner := r
		if g := r.g.forCar(car); g != r.g {
			planner = newRouter(g)
		}
		live := s.LiveOrdersFor(car.ID)
		held, cargo := 0, 0
		coldCargo := false
		for _, o := range live {
			if o.State == "PICKED_UP" {
				cargo += o.Quantity
				coldCargo = coldCargo || o.Kind == "COLD"
			} else if !groupIDs[o.ID] {
				held += o.Quantity
			}
		}
		cargo = max(cargo, car.Load)
		coldOrder := false
		foreignBatch := false
		for _, o := range group {
			coldOrder = coldOrder || o.Kind == "COLD"
			foreignBatch = foreignBatch || order.State == "PENDING" && o.AssignedCar != "" && o.AssignedCar != car.ID
		}
		if order.BatchID != nil {
			for _, o := range s.OpenOrders {
				if o.BatchID != nil && *o.BatchID == *order.BatchID && o.State == "PICKED_UP" && o.AssignedCar != car.ID {
					foreignBatch = true
				}
			}
		}
		if foreignBatch {
			reason, rangeFail = "batch is already committed to another car", false
			continue
		}
		if coldCargo || coldOrder && cargo > 0 {
			reason, rangeFail = fmt.Sprintf("%s must deliver its cargo before a cold-chain assignment", car.ID), false
			continue
		}
		if car.Capacity < cargo+held+boxes {
			reason, rangeFail = fmt.Sprintf("%s needs %d boxes for this reservation plus %d carrying/promised, capacity %d", car.ID, boxes, cargo+held, car.Capacity), false
			continue
		}
		var base Tour
		if len(live) > 0 {
			base = planner.planTour(car, live)
		}
		hypo := make([]Order, 0, len(live)+len(group))
		for _, o := range live {
			if !groupIDs[o.ID] {
				hypo = append(hypo, o)
			}
		}
		for _, o := range group {
			o.State = "ASSIGNED"
			hypo = append(hypo, o)
		}
		t := planner.planTour(car, hypo)
		if !t.OK {
			reason, rangeFail = t.Reason, true
			continue
		}
		arrival, missed := 0, ""
		for _, o := range group {
			arrival = max(arrival, t.Arrive[o.ID])
			if !onTime(o, t) {
				missed = o.ID
				break
			}
		}
		if missed != "" {
			reason, rangeFail = fmt.Sprintf("%s misses its delivery or cold cargo window", missed), true
			continue
		}
		hurt := ""
		if base.OK {
			for _, l := range live {
				if !groupIDs[l.ID] && onTime(l, base) && !onTime(l, t) {
					hurt = l.ID
					break
				}
			}
		}
		if hurt != "" {
			reason, rangeFail = fmt.Sprintf("%s would make %s late or spoiled", car.ID, hurt), true
			continue
		}
		if arrival < best.Ticks {
			best = Assessment{OK: true, CarID: car.ID, Ticks: arrival, ChargeStops: t.ChargeStops}
		}
	}
	if best.OK {
		return best
	}
	return Assessment{Reason: reason, Range: rangeFail}
}
