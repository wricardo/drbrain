package main

import (
	"fmt"
	"math"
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
// (charging) and the harness re-plans it between clock slices.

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

// unitPrice is the cheapest dollars per battery unit the city sells: what a
// unit burned on the road costs to buy back (the server's assignQuote prices
// energy the same way).
func (c chargeRates) unitPrice() float64 {
	best := -1.0
	for _, p := range [][2]int{{c.DepotPrice, c.Depot}, {c.Price, c.Charger}} {
		if p[1] <= 0 {
			continue
		}
		if u := float64(max(p[0], 0)) / float64(p[1]); best < 0 || u < best {
			best = u
		}
	}
	return max(best, 0)
}

// classStepCost is each car class's battery per step from the city config.
// Bigger vehicles burn more per tile; a missing class burns 1.
var classStepCost = map[string]int{}

func stepCostOf(class string) int {
	if k := classStepCost[class]; k > 0 {
		return k
	}
	return 1
}

// A missing city config leaves uncollected cold cargo safety unknown.
var coldCargoTicks int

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
	Energy int // battery burned driving the leg
}

type legKey struct{ ax, ay, bx, by int }

// router memoises battery cost between two points for one planning pass.
type router struct {
	g         *grid
	memo      map[legKey]int
	coldTicks int
	step      int // battery per step of the car being planned
}

func newRouter(g *grid) *router {
	return &router{g: g, memo: map[legKey]int{}, coldTicks: coldCargoTicks, step: 1}
}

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
	wait := make([]int, n)  // charge ticks spent at prev before driving to this node
	spent := make([]int, n) // battery burned driving to this node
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
				dist[v], prev[v], wait[v], bat[v], spent[v] = d, u, wt, have-r.energy(c), spent[u]+r.energy(c)
			}
		}
	}
	if dist[stop] >= unreachable {
		return leg{}, false
	}
	out := leg{Ticks: dist[stop], Arrive: bat[stop], Energy: spent[stop]}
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
	P       Point
	Label   string
	Order   string
	Drop    bool
	after   int // index of the pickup this dropoff follows, or -1
	ReadyIn int
}

// orderStops lists and orders the stops of a car's live orders. Pickups come
// before their dropoffs but may interleave with other orders' dropoffs; the
// order is the one that makes the fewest deliveries late, then drives least.
func (r *router) orderStops(car Car, live []Order) ([]stop, bool) {
	g := r.g
	var st []stop
	left := map[string]int{}
	for _, o := range live {
		left[o.ID] = o.TicksLeft
		after := -1
		if o.State == "ASSIGNED" {
			k, ok := g.kitchens[o.Kitchen.ID]
			if !ok {
				return nil, false
			}
			after = len(st)
			st = append(st, stop{P: k, Label: "kitchen (" + k.ID + ")", Order: o.ID, after: -1, ReadyIn: max(0, o.ReadyTick-g.tick)})
		}
		c, ok := g.customers[o.Customer.ID]
		if !ok {
			return nil, false
		}
		st = append(st, stop{P: c, Label: "customer (" + c.ID + ")", Order: o.ID, Drop: true, after: after})
	}
	start := Point{X: car.X, Y: car.Y}
	// Cold pickup requires an empty hold and prevents all other pickups until
	// delivery. Keep its pickup/dropoff contiguous, even in the greedy fallback.
	drops := make(map[string]int, len(live))
	pickups := make(map[string]int, len(live))
	for i, s := range st {
		if s.Drop {
			drops[s.Order] = i
		} else {
			pickups[s.Order] = i
		}
	}
	available := func(i int, used []bool) bool {
		if used[i] || (st[i].after >= 0 && !used[st[i].after]) {
			return false
		}
		for _, o := range live {
			pick, hasPick := pickups[o.ID]
			carried := !used[drops[o.ID]] && (!hasPick || used[pick])
			if carried && o.Kind == "COLD" && (st[i].Order != o.ID || !st[i].Drop) {
				return false
			}
			if !st[i].Drop && carried {
				for _, target := range live {
					if target.ID == st[i].Order && target.Kind == "COLD" {
						return false
					}
				}
			}
		}
		return true
	}

	// eval returns (late deliveries, battery cost) of visiting in `seq` order.
	eval := func(seq []int) (int, int) {
		cur, total, late := start, 0, 0
		for _, i := range seq {
			c := r.cost(cur, st[i].P)
			if c >= unreachable {
				return len(seq) + 1, unreachable
			}
			total += c
			total = max(total, st[i].ReadyIn)
			cur = st[i].P
			if st[i].Drop && total+legSlack > left[st[i].Order] {
				late++
			}
		}
		return late, total
	}
	// Greedy fallback: nearest available stop first.
	var best []int
	used := make([]bool, len(st))
	cur := start
	for len(best) < len(st) {
		bi, bc := -1, 0
		for i := range st {
			if !available(i, used) {
				continue
			}
			if c := r.cost(cur, st[i].P); c < unreachable && (bi < 0 || c < bc) {
				bi, bc = i, c
			}
		}
		if bi < 0 {
			return nil, false
		}
		used[bi] = true
		best = append(best, bi)
		cur = st[bi].P
	}
	if len(st) <= 8 {
		for i := range used {
			used[i] = false
		}
		bestLate, bestCost := eval(best)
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
				c = max(total+c, st[i].ReadyIn) - total
				l := late
				if st[i].Drop && total+c+legSlack > left[st[i].Order] {
					l++
				}
				seq = append(seq, i)
				used[i] = true
				rec(st[i].P, total+c, l)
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
	Energy      int // battery burned driving every leg
	ChargeStops int
	Label       string
	Moves       []string        // moves to queue this cycle (up to the first charge stop)
	Hold        bool            // the first step is to wait on the current charge tile
	WaitTicks   int             // ticks until the first hop/hold completes
	Arrive      map[string]int  // order id -> estimated tick of its delivery
	Spoiled     map[string]bool // arrival strictly after the inclusive safe tick
	ColdUnknown bool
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
	for _, cold := range live {
		if cold.Kind != "COLD" || cold.State != "ASSIGNED" {
			continue
		}
		for _, other := range live {
			if other.ID != cold.ID && other.State == "ASSIGNED" && other.Kitchen.ID == cold.Kitchen.ID {
				return Tour{Reason: "cold pickup shares a kitchen with another assignment; release it before routing cold cargo"}
			}
		}
	}
	r.step = stepCostOf(car.ClassName)
	stops, ok := r.orderStops(car, live)
	if !ok {
		return Tour{Reason: "a stop is not on the map or unreachable"}
	}
	t := Tour{OK: true, Arrive: map[string]int{}, Spoiled: map[string]bool{}}
	safe := map[string]int{}
	for _, o := range live {
		if o.Kind == "COLD" && o.State == "PICKED_UP" {
			if o.SpoilTick == nil {
				t.ColdUnknown = true
			} else {
				safe[o.ID] = *o.SpoilTick - r.g.tick
			}
		}
	}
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
		t.Energy += lp.Energy
		wait := max(0, st.ReadyIn-t.Ticks)
		t.Ticks += wait
		t.ChargeStops += len(lp.Hops)
		if st.Drop {
			t.Arrive[st.Order] = t.Ticks
			if last, known := safe[st.Order]; known && t.Ticks > last {
				t.Spoiled[st.Order] = true
			}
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
			for _, o := range live {
				if o.ID == st.Order && o.Kind == "COLD" {
					if r.coldTicks > 0 {
						safe[o.ID] = t.Ticks + r.coldTicks
					} else {
						t.ColdUnknown = true
					}
				}
			}
			if wait > 0 && !frozen {
				frozen = true // queue only to the kitchen, then wait for readyTick
				if len(t.Moves) == 0 {
					t.Hold, t.WaitTicks = true, wait
				}
				t.Label = fmt.Sprintf("wait until ready tick %d at %s", r.g.tick+st.ReadyIn, st.Label)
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

// CarOption is what one car would do with one more order: the delivery
// estimate, whether that beats the deadline, and which of the car's current
// orders it would push past theirs. It is a fact for the LLM, not a verdict:
// a late option is still an option.
type CarOption struct {
	CarID       string
	Fits        bool // the boxes fit beside what the car carries and is promised
	Plannable   bool // a tour with charge stops exists
	ETA         int  // ticks to deliver this order on that tour
	Left        int  // ticks to the deadline if this car takes it (after any re-quote)
	ChargeStops int
	OnTime      bool   // ETA + slack beats Left
	Hurts       string // an order on the car that this would make late, if any
	Reason      string // why it does not fit or cannot be planned
	Spoils      bool
	ColdUnknown bool
	Members     string // per-member arrivals/deadlines for an atomic batch
	// Energy is the extra battery this car burns to add the order to its tour,
	// and EnergyCost what buying it back costs at the cheapest unit price.
	// Charging is never free, so a far car is a dearer car.
	Energy     int
	EnergyCost int
}

// Good reports whether the option delivers on time without hurting the car's
// other orders.
func (o CarOption) Good() bool {
	return o.Fits && o.Plannable && o.OnTime && o.Hurts == "" && !o.Spoils && !o.ColdUnknown
}

// assessCar plans `order` onto car's live orders and reports the outcome
// against a deadline `left` ticks away.
func (r *router) assessCar(s *Snapshot, order Order, car Car, left int) CarOption {
	members := s.ActionOrders(order)
	for i := range members {
		if members[i].ID == order.ID {
			members[i].TicksLeft = left
		}
	}
	return r.assessGroup(s, members, car)
}

// assessGroup prices every uncollected batch member together, never as
// independently selectable work. Each member retains its own deadline.
func (r *router) assessGroup(s *Snapshot, members []Order, car Car) CarOption {
	opt := CarOption{CarID: car.ID}
	if len(members) == 0 {
		opt.Reason = "no uncollected members"
		return opt
	}
	opt.Left = members[0].TicksLeft
	selected := make(map[string]bool, len(members))
	boxes := 0
	cold := false
	for _, o := range members {
		selected[o.ID] = true
		boxes += max(1, o.Quantity)
		cold = cold || o.Kind == "COLD"
		if o.BatchID != nil {
			completed := false
			for _, b := range s.Batches {
				if b.ID == *o.BatchID && b.Delivered > 0 {
					completed = true
				}
			}
			for _, other := range s.OpenOrders {
				if other.BatchID != nil && *other.BatchID == *o.BatchID && other.AssignedCar != "" && other.AssignedCar != car.ID && (completed || other.State == "PICKED_UP") {
					opt.Reason = "batch has collected/completed members and is bound to " + other.AssignedCar
					return opt
				}
			}
		}
	}
	live := s.LiveOrdersFor(car.ID)
	var rest []Order
	held := 0
	for _, o := range live {
		if selected[o.ID] {
			continue
		}
		if o.State == "PICKED_UP" && (cold || o.Kind == "COLD") {
			opt.Reason = "cold chain: deliver first"
			return opt
		}
		held += max(1, o.Quantity)
		rest = append(rest, o)
	}
	if cold && car.Load > 0 {
		opt.Reason = "cold chain: deliver first"
		return opt
	}
	if car.Capacity < held+boxes {
		opt.Reason = fmt.Sprintf("atomic action needs %d boxes beside %d promised/carried; capacity %d", boxes, held, car.Capacity)
		return opt
	}
	opt.Fits = true
	var base Tour
	if len(rest) > 0 {
		base = r.planTour(car, rest)
	}
	combined := make([]Order, 0, len(rest)+len(members))
	combined = append(combined, rest...)
	for _, o := range members {
		o.State, o.AssignedCar = "ASSIGNED", car.ID
		combined = append(combined, o)
	}
	t := r.planTour(car, combined)
	if !t.OK {
		opt.Reason = t.Reason
		return opt
	}
	opt.Plannable, opt.OnTime = true, true
	opt.ColdUnknown = t.ColdUnknown
	opt.ETA = t.Arrive[members[0].ID]
	opt.ChargeStops = t.ChargeStops
	opt.Energy = t.Energy
	if base.OK {
		opt.Energy = max(0, t.Energy-base.Energy)
	}
	opt.EnergyCost = int(math.Ceil(float64(opt.Energy) * rates.unitPrice()))
	var arrivals []string
	for _, o := range members {
		opt.ETA = max(opt.ETA, t.Arrive[o.ID])
		if len(members) > 1 {
			arrivals = append(arrivals, fmt.Sprintf("%s ETA %d/deadline %d", o.ID, t.Arrive[o.ID], o.TicksLeft))
		}
		if t.Arrive[o.ID]+legSlack > o.TicksLeft {
			opt.OnTime = false
		}
		opt.Spoils = opt.Spoils || t.Spoiled[o.ID]
	}
	opt.Members = strings.Join(arrivals, ", ")
	if base.OK {
		for _, o := range rest {
			if (!base.Spoiled[o.ID] && t.Spoiled[o.ID]) || (base.Arrive[o.ID]+legSlack <= o.TicksLeft && t.Arrive[o.ID]+legSlack > o.TicksLeft) {
				opt.Hurts = o.ID
				break
			}
		}
	}
	return opt
}

func (r *router) assess(s *Snapshot, order Order) Assessment {
	return r.assessCars(s, order, s.Cars)
}

// assessCars finds the car that could add `order` to its live orders and
// deliver it with the earliest arrival, without making any order already on
// that car late that was on time before.
func (r *router) assessCars(s *Snapshot, order Order, cars []Car) Assessment {
	best := Assessment{Ticks: unreachable}
	reason := "no car"
	rangeFail := false
	for _, car := range cars {
		opt := r.assessCar(s, order, car, order.TicksLeft)
		switch {
		case !opt.Fits:
			reason, rangeFail = fmt.Sprintf("%s: %s", car.ID, opt.Reason), false
		case !opt.Plannable:
			reason, rangeFail = opt.Reason, true
		case !opt.OnTime:
			reason, rangeFail = fmt.Sprintf("needs about %d ticks, only %d left", opt.ETA, order.TicksLeft), true
		case opt.Hurts != "":
			reason, rangeFail = fmt.Sprintf("%s would make %s late", car.ID, opt.Hurts), true
		case opt.ETA < best.Ticks:
			best = Assessment{OK: true, CarID: car.ID, Ticks: opt.ETA, ChargeStops: opt.ChargeStops}
		}
	}
	if best.OK {
		return best
	}
	return Assessment{Reason: reason, Range: rangeFail}
}
