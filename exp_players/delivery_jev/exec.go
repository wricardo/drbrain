package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// exec.go turns Jev's typed answers into legal GraphQL mutations. Jev decides
// the stance, which orders to take, what to buy, whether to buy the next tier and
// which infrastructure to build; the functions here own feasibility and routing
// so a bad answer cannot wedge the fleet.

// ExecResult is what one execution pass did and when to look again.
type ExecResult struct {
	Logs []ExecLog
	// WakeIn, when > 0, is the number of ticks after which a car will be
	// waiting at a charge tile and the plan should be re-evaluated, even if the
	// normal chunk is longer.
	WakeIn int
}

// ExecLog is one action line. The level is per line because a pass mixes the
// plan it carried out (debug) with the mutations that failed (error).
type ExecLog struct {
	Level level
	Text  string
}

func (r *ExecResult) debugf(format string, args ...any) {
	r.Logs = append(r.Logs, ExecLog{levelDebug, fmt.Sprintf(format, args...)})
}

func (r *ExecResult) errorf(format string, args ...any) {
	r.Logs = append(r.Logs, ExecLog{levelError, fmt.Sprintf(format, args...)})
}

// maxQueuedSteps is the prefix of a route queued in one go. The engine refuses
// the 65th queued step with "move queue full: 64 steps already queued", and a
// long tour (kitchen, customer, two charging stops) can exceed that; every move
// after the refusal is lost, including the moves of cars later in the batch.
// Queueing a prefix and replanning from the real position next cycle cannot
// overflow.
const maxQueuedSteps = 60

// OrderFact is one pending order with the planner's verdict on serving it.
type OrderFact struct {
	Order Order
	A     Assessment
}

// ChargerSpot is a safe place to buy a charger and what it would be worth.
type ChargerSpot struct {
	P       Point
	Near    string
	Unlocks int // currently unservable orders this charger would make servable
	// Steps is the driving saved across every kitchen and customer whose nearest
	// charge tile this spot improves, in steps (one step is one tick and one unit
	// of battery). Steps, not squared distance, because that is the unit a tour
	// is planned in: a charger that saves 20 steps is worth about 20 ticks of
	// detour per round of charging.
	Steps int
}

// chargerMinSteps is the smallest saving worth a permanent charger when it
// unlocks no pending order. A delivery round trip on this map is 40-80 steps, so
// anything under this is noise next to the drive it would shorten.
const chargerMinSteps = 12

// Analysis is the planner's read of the snapshot, shown to Jev as facts and
// reused to validate whatever Jev answers.
type Analysis struct {
	G     *grid
	R     *router
	Facts []OrderFact
	Spots []ChargerSpot
	// ClassUnlocks maps an unlocked car class to how many currently unservable
	// pending orders a new car of that class, at the depot, could serve *within
	// their deadlines*. An order that no purchase can rescue in time is not
	// counted, which is what stops the player buying capacity for a job that
	// will expire regardless.
	ClassUnlocks map[string]int
	// IdleBoxes is the free space on cars that could take work right now: no
	// live order and no queued moves. A car en route is committed, so its space
	// is not counted even when its hold is empty.
	IdleBoxes int
	// IdleCars and CommittedCars split the fleet by whether it can accept work
	// this tick; they make "is capacity the constraint?" answerable from facts
	// instead of from a guess about the order list.
	IdleCars      int
	CommittedCars int
	// BlockedBoxes is the total quantity of pending orders no car can serve.
	BlockedBoxes int
}

func (a *Analysis) Fact(id string) *OrderFact {
	for i := range a.Facts {
		if a.Facts[i].Order.ID == id {
			return &a.Facts[i]
		}
	}
	return nil
}

// sellHarms reports whether removing carID would leave a pending order that
// some car can serve right now with no possible server, plus the reason.
//
// This is the mirror of buyAllowed's capacity check. Without it the player sold
// cars while a pending order depended on them and only discovered the shortage
// on the next cycle, when the rebuy was already blocked by the trade cooldown:
// capacity removed, then unavailable to replace. Only orders servable today
// count; an order nobody can serve is not a reason to keep a car idle.
func (a *Analysis) sellHarms(s *Snapshot, carID string) (string, bool) {
	rest := make([]Car, 0, len(s.Cars))
	for _, c := range s.Cars {
		if c.ID != carID {
			rest = append(rest, c)
		}
	}
	if len(rest) == 0 {
		return "the last car is never sold", true
	}
	for _, f := range a.Facts {
		if !f.A.OK {
			continue
		}
		if res := a.R.assessCars(s, f.Order, rest); !res.OK {
			return fmt.Sprintf("removing %s would leave %s unserved", carID, f.Order.ID), true
		}
	}
	return "", false
}

// Takeable returns the facts Jev may be asked to accept, tightest deadline
// first (ticks left minus the planner's estimate), then best reward, capped
// at max. A servable order Jev is never asked about is an order that expires.
func (a *Analysis) Takeable(max int) []OrderFact {
	var out []OrderFact
	for _, f := range a.Facts {
		if f.A.OK {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		si := out[i].Order.TicksLeft - out[i].A.Ticks
		sj := out[j].Order.TicksLeft - out[j].A.Ticks
		if si != sj {
			return si < sj
		}
		return out[i].Order.Reward > out[j].Order.Reward
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func analyze(s *Snapshot) *Analysis {
	g := newGrid(s)
	a := &Analysis{G: g, R: newRouter(g)}
	seenBatch := map[string]bool{}
	for _, o := range s.PendingOrders() {
		if o.BatchID != nil && *o.BatchID != "" {
			if seenBatch[*o.BatchID] {
				continue
			}
			seenBatch[*o.BatchID] = true
		}
		a.Facts = append(a.Facts, OrderFact{Order: o, A: a.R.assess(s, o)})
	}
	for _, f := range a.Facts {
		if !f.A.OK {
			for _, member := range s.assignmentOrders(f.Order) {
				a.BlockedBoxes += member.Quantity
			}
		}
	}
	// Committed means the car cannot take a new order without changing a plan
	// it is mid-way through: live orders or queued steps. Counting a car that
	// is still driving to its first pickup as idle is what let the player buy
	// capacity it had already ordered.
	for _, car := range s.Cars {
		if len(s.LiveOrdersFor(car.ID)) == 0 && len(car.QueuedMoves) == 0 {
			a.IdleCars++
			a.IdleBoxes += car.FreeBoxes
		} else {
			a.CommittedCars++
		}
	}
	a.ClassUnlocks = classUnlocks(s, a)
	a.Spots = chargerSpots(s, a)
	return a
}

// classUnlocks counts, per unlocked class, the pending orders no current car
// can serve that a fresh car of that class at the depot could serve in time.
//
// The deadline check is the point: a truck bought for a 40-box order with 20
// ticks left unlocks nothing, because the drive alone takes longer. Counting it
// made every blocked order look like an argument for buying a bigger vehicle,
// so the fleet grew while the same order expired anyway.
func classUnlocks(s *Snapshot, a *Analysis) map[string]int {
	out := map[string]int{}
	depot := s.Depot()
	for _, cls := range s.CarClasses {
		if !cls.Unlocked {
			continue
		}
		virt := Car{ID: "_new_" + cls.ClassName, ClassName: cls.ClassName, X: depot.X, Y: depot.Y,
			Battery: cls.MaxBattery, MaxBattery: cls.MaxBattery, Capacity: cls.Capacity, FreeBoxes: cls.Capacity}
		for _, f := range a.Facts {
			if f.A.OK {
				continue
			}
			if res := a.R.assessCars(s, f.Order, []Car{virt}); res.OK {
				out[cls.ClassName]++
			}
		}
	}
	return out
}

// chargerSpots proposes road tiles for a purchased charger, best first. Two
// sources: tiles beside the kitchens and customers of orders blocked by range
// (ranked by how many such orders each unlocks), and tiles beside the stops
// farthest from any charge tile (ranked by squared distance saved). The second
// matters because an order blocked by range has usually expired by the time a
// charger is bought for it.
func chargerSpots(s *Snapshot, a *Analysis) []ChargerSpot {
	if !infrastructureAllows(s, "CHARGER") {
		return nil
	}
	free := func(x, y int) bool {
		return a.G.at(x, y) == '.' && !a.G.occupied[key(x, y)]
	}
	type site struct {
		pt   Point
		name string
	}
	cand := map[string]ChargerSpot{}
	var blockedOrders []Order
	for _, f := range a.Facts {
		if f.A.OK || !f.A.Range {
			continue
		}
		blockedOrders = append(blockedOrders, f.Order)
		for _, p := range []site{{a.G.kitchens[f.Order.KitchenID], f.Order.KitchenName}, {a.G.customers[f.Order.CustomerID], f.Order.CustomerName}} {
			for _, d := range dirs {
				if x, y := p.pt.X+d.dx, p.pt.Y+d.dy; free(x, y) {
					cand[key(x, y)] = ChargerSpot{P: Point{X: x, Y: y}, Near: p.name}
				}
			}
		}
	}

	// Demand coverage: how far is every kitchen and customer from a charge tile?
	var sites []site
	for _, k := range a.G.kitchens {
		sites = append(sites, site{k, k.Name})
	}
	for _, c := range a.G.customers {
		sites = append(sites, site{c, c.Name})
	}
	nearest := func(p Point) int {
		best := unreachable
		for _, c := range a.G.chargeSpots() {
			if d := a.R.cost(p, c); d < best {
				best = d
			}
		}
		return best
	}
	d0 := make([]int, len(sites))
	order := make([]int, len(sites))
	for i, st := range sites {
		d0[i], order[i] = nearest(st.pt), i
	}
	sort.SliceStable(order, func(i, j int) bool {
		if d0[order[i]] != d0[order[j]] {
			return d0[order[i]] > d0[order[j]]
		}
		return sites[order[i]].name < sites[order[j]].name
	})
	for _, i := range order[:min(5, len(order))] {
		if d0[i] >= unreachable {
			continue
		}
		for _, d := range dirs {
			x, y := sites[i].pt.X+d.dx, sites[i].pt.Y+d.dy
			if _, ok := cand[key(x, y)]; !ok && free(x, y) {
				cand[key(x, y)] = ChargerSpot{P: Point{X: x, Y: y}, Near: sites[i].name}
			}
		}
	}

	var out []ChargerSpot
	bestUnlocks, bestSteps := 0, 0
	for _, sp := range cand {
		if len(blockedOrders) > 0 {
			g2 := *a.G
			g2.chargers = append(append([]Point(nil), a.G.chargers...), sp.P)
			r2 := newRouter(&g2)
			for _, o := range blockedOrders {
				if r2.assess(s, o).OK {
					sp.Unlocks++
				}
			}
		}
		for i, st := range sites {
			if d0[i] >= unreachable {
				continue
			}
			if d := a.R.cost(st.pt, sp.P); d < d0[i] {
				sp.Steps += d0[i] - d
			}
		}
		if sp.Unlocks > bestUnlocks {
			bestUnlocks = sp.Unlocks
		}
		if sp.Steps > bestSteps {
			bestSteps = sp.Steps
		}
		if sp.Unlocks > 0 || sp.Steps >= chargerMinSteps {
			out = append(out, sp)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Unlocks != out[j].Unlocks {
			return out[i].Unlocks > out[j].Unlocks
		}
		if out[i].Steps != out[j].Steps {
			return out[i].Steps > out[j].Steps
		}
		if out[i].P.Y != out[j].P.Y {
			return out[i].P.Y < out[j].P.Y
		}
		return out[i].P.X < out[j].P.X
	})
	if len(out) > 3 {
		out = out[:3]
	}
	debugf("charger offer: %d candidates from %d range-blocked orders, %d offered; best would unlock %d orders and save %d driving steps (bar: unlock > 0 or steps >= %d)",
		len(cand), len(blockedOrders), len(out), bestUnlocks, bestSteps, chargerMinSteps)
	return out
}

func refresh(ctx context.Context, c *Client, s *Snapshot) *Snapshot {
	if fresh, err := c.Session(ctx); err == nil {
		return fresh
	}
	return s
}

// Execute applies the decision, then re-reads the session and routes the fleet.
func Execute(ctx context.Context, c *Client, s *Snapshot, d *Decision, fleet *fleetLedger) (ExecResult, error) {
	var res ExecResult
	debugf := func(format string, args ...any) { res.debugf(format, args...) }

	// The fleet target is Jev's own answer to "how many cars should this fleet
	// hold", read in the same request as the buy and sell answers. Enforcing it
	// here is self-consistency, not a veto: a trade that does not move the fleet
	// toward the size Jev set is dropped, which is what stops the buy/sell
	// oscillation that pays 30% twice.
	target := d.FleetTarget
	if target <= 0 {
		target = len(s.Cars)
	}

	if d.SellCar != "" {
		if car := s.CarByID(d.SellCar); car != nil {
			switch {
			case len(s.Cars) <= 1:
				debugf("sell %s refused: last car", car.ID)
			case car.Load > 0:
				debugf("sell %s refused: carrying %d boxes", car.ID, car.Load)
			case len(s.LiveOrdersFor(car.ID)) > 0:
				debugf("sell %s refused: live assignment", car.ID)
			default:
				if allowed, why := tradeAgainstTarget("sell", len(s.Cars), target); !allowed {
					debugf("sell %s dropped: %s", car.ID, why)
					break
				}
				if err := c.SellCar(ctx, car.ID); err != nil {
					res.errorf("sell %s failed: %v", car.ID, err)
				} else {
					debugf("sell %s %s (freed cash)", car.ID, car.ClassName)
					fleet.forget(car.ID)
					s = refresh(ctx, c, s)
				}
			}
		}
	}

	// A tier first: it can reveal districts and license vehicle classes, so
	// everything after it works from the refreshed city.
	if d.BuyTier {
		if reason, ok := tierAllowed(s, d.Stance); !ok {
			debugf("buy tier refused: %s", reason)
		} else if t := s.NextTier(); t == nil {
			debugf("buy tier refused: no further tier")
		} else if err := c.BuyTier(ctx); err != nil {
			res.errorf("buy tier %q failed: %v", t.Title, err)
		} else {
			debugf("buy tier %q for $%d", t.Title, t.LicensePrice)
			s = refresh(ctx, c, s)
		}
	}

	if d.BuyClass != "" {
		if allowed, why := tradeAgainstTarget("buy", len(s.Cars), target); !allowed {
			debugf("buy %s dropped: %s", d.BuyClass, why)
		} else if reason, ok := buyAllowed(s, d); !ok {
			debugf("buy %s refused: %s", d.BuyClass, reason)
		} else if err := c.BuyCar(ctx, d.BuyClass); err != nil {
			res.errorf("buy %s failed: %v", d.BuyClass, err)
		} else {
			debugf("buy %s at %s", d.BuyClass, depotID)
			before := s
			s = refresh(ctx, c, s)
			for _, added := range newCars(before, s) {
				fleet.record(added.ID, s.Tick)
				debugf("  %s (%s) bought at tick %d", added.ID, added.ClassName, s.Tick)
			}
		}
	}

	if d.BuildOption != nil {
		sp := *d.BuildOption
		quote, err := c.quoteBuild(ctx, sp.Kind, sp.P)
		if err != nil {
			res.errorf("quote build %s failed: %v", sp.Kind, err)
		} else if !quote.Valid {
			debugf("build %s refused: %s", sp.Kind, quote.Reason)
		} else if err := c.Build(ctx, sp.Kind, sp.P.X, sp.P.Y); err != nil {
			res.errorf("build %s at (%d,%d) failed: %v", sp.Kind, sp.P.X, sp.P.Y, err)
		} else {
			debugf("build %s at (%d,%d), quoted $%d", sp.Kind, sp.P.X, sp.P.Y, quote.Price)
			s = refresh(ctx, c, s)
		}
	}

	// Triage: an order no car can serve now is better declined than left to
	// expire. Declining pays no fine, frees the queue for new demand and costs
	// less district/goodwill than an expiry. A batch settles once, and a batch
	// with collected cargo is left alone because the engine refuses that.
	if len(s.Cars) > 0 {
		r := newRouter(newGrid(s))
		seen := map[string]bool{}
		declined := false
		for _, o := range s.PendingOrders() {
			key := o.ID
			if o.BatchID != nil && *o.BatchID != "" {
				key = "batch:" + *o.BatchID
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			a := r.assess(s, o)
			if a.OK {
				continue
			}
			if o.BatchID != nil {
				locked := false
				for _, m := range s.OpenOrders {
					if m.BatchID != nil && *m.BatchID == *o.BatchID && (m.State == "PICKED_UP" || m.State == "DONE") {
						locked = true
						break
					}
				}
				if locked {
					continue
				}
			}
			if err := c.DeclineOrder(ctx, o.ID); err != nil {
				res.errorf("decline %s failed: %v", o.ID, err)
				continue
			}
			debugf("decline %s: no car can serve it (%s)", o.ID, a.Reason)
			declined = true
		}
		if declined {
			s = refresh(ctx, c, s)
		}
	}

	if d.AcceptContract != "" {
		found := false
		for _, o := range s.Offers {
			if o.ID == d.AcceptContract && o.OfferUntilTick > s.Tick {
				found = true
				break
			}
		}
		switch {
		case !found:
			debugf("accept contract %s dropped: offer is gone", d.AcceptContract)
		default:
			if err := c.AcceptContract(ctx, d.AcceptContract); err != nil {
				res.errorf("accept contract %s failed: %v", d.AcceptContract, err)
			} else {
				debugf("accept contract %s", d.AcceptContract)
				s = refresh(ctx, c, s)
			}
		}
	}

	if d.WinBackCustomer != "" {
		cust := s.CustomerByID(d.WinBackCustomer)
		switch {
		case cust == nil || !cust.Churned:
			debugf("win back %s dropped: not a churned customer", d.WinBackCustomer)
		case winBackPrice > 0 && s.Ledger.Money < float64(winBackPrice):
			debugf("win back %s dropped: $%d price exceeds cash $%.0f", d.WinBackCustomer, winBackPrice, s.Ledger.Money)
		default:
			if err := c.WinBackCustomer(ctx, d.WinBackCustomer); err != nil {
				res.errorf("win back %s failed: %v", d.WinBackCustomer, err)
			} else {
				debugf("win back %s (%s)", cust.ID, cust.Name)
				s = refresh(ctx, c, s)
			}
		}
	}

	changed := map[string]bool{}

	// Orders that went late on their car while another car could still make
	// the deadline: release and hand them over before taking new work.
	moved := false
	for _, m := range lateReassignments(s) {
		if err := c.UnassignOrder(ctx, m.Order); err != nil {
			res.errorf("reassign %s: unassign from %s failed: %v", m.Order, m.From, err)
			continue
		}
		if err := c.AssignOrder(ctx, m.Order, m.To); err != nil {
			res.errorf("reassign %s -> %s failed: %v", m.Order, m.To, err)
			// Put it back; failing that it is PENDING and the next cycle takes it.
			if rerr := c.AssignOrder(ctx, m.Order, m.From); rerr != nil {
				res.errorf("reassign %s: could not restore to %s, left pending: %v", m.Order, m.From, rerr)
			}
			moved = true
			continue
		}
		changed[m.From], changed[m.To] = true, true
		moved = true
		debugf("reassign %s: late on %s, moved to %s", m.Order, m.From, m.To)
	}
	if moved {
		s = refresh(ctx, c, s)
	}

	// Orders Jev accepted, most confident first. Each is re-checked against
	// the fleet as it is now, because an earlier assignment changes a car's
	// tour.
	take := append([]string(nil), d.TakeOrders...)
	auto := false
	if len(take) == 0 && d.Urgent {
		// Safety reflex: Jev says an order is about to expire but accepted
		// none. Do not idle the fleet; take the most urgent servable order.
		if id := mostUrgentFeasible(s); id != "" {
			take, auto = []string{id}, true
		}
	}
	for _, id := range take {
		order := s.OrderByID(id)
		if order == nil || order.State != "PENDING" {
			continue
		}
		a := newRouter(newGrid(s)).assess(s, *order)
		if !a.OK {
			debugf("assign %s skipped: %s", id, a.Reason)
			continue
		}
		if err := c.AssignOrder(ctx, id, a.CarID); err != nil {
			res.errorf("assign %s -> %s failed: %v", id, a.CarID, err)
			continue
		}
		changed[a.CarID] = true
		prefix := "assign"
		if auto {
			prefix = "auto-assign (jev accepted none)"
		}
		debugf("%s %s (%d boxes, %d ticks left) -> %s (est %d ticks, %d charge stops)",
			prefix, id, order.Quantity, order.TicksLeft, a.CarID, a.Ticks, a.ChargeStops)
		// Native assignment commits the entire reservation atomically.
		// Preserve that fact even if the following read is unavailable.
		for _, member := range s.assignmentOrders(*order) {
			if local := s.OrderByID(member.ID); local != nil {
				local.State, local.AssignedCar = "ASSIGNED", a.CarID
			}
		}
		s = refresh(ctx, c, s)
	}

	// Towing is a safety reflex, not a Jev decision.
	g := newGrid(s)
	towed := false
	for _, car := range s.Cars {
		if car.Battery > 1 {
			continue
		}
		if _, _, cost, ok := g.bestCharge(car); ok && cost <= car.Battery {
			continue
		}
		if err := c.TowCar(ctx, car.ID); err != nil {
			res.errorf("tow %s failed: %v", car.ID, err)
		} else {
			debugf("tow %s (stranded)", car.ID)
			towed = true
		}
	}
	if towed {
		s = refresh(ctx, c, s)
	}

	moves, wake := planMoves(ctx, c, s, newGrid(s), changed, &res)
	res.WakeIn = wake
	if len(moves) > 0 {
		if err := c.MoveCars(ctx, moves); err != nil {
			return res, fmt.Errorf("queue moves: %w", err)
		}
	}
	return res, nil
}

// tradeAgainstTarget reports whether a trade moves the fleet toward the size
// Jev set for the next ~150 ticks. "keep" (target == current) refuses both
// directions, which is the point: the buy and sell questions are answered on
// snapshots a few ticks apart, and a car that just delivered reads as surplus
// on one and as a shortage on the next.
func tradeAgainstTarget(kind string, current, target int) (bool, string) {
	switch {
	case target <= 0:
		return false, "no fleet target was set"
	case kind == "buy" && current >= target:
		return false, fmt.Sprintf("fleet %d is at Jev's target %d", current, target)
	case kind == "sell" && current <= target:
		return false, fmt.Sprintf("fleet %d is at Jev's target %d", current, target)
	}
	return true, ""
}

// buyAllowed rejects an unknown or locked class, or an unaffordable purchase
// using the server's credit-aware affordability quote.
// Capacity, reserve and cooldown arithmetic are Jev's call, and the purchase
// question carries the facts that make that call possible.
func buyAllowed(s *Snapshot, d *Decision) (string, bool) {
	cls := s.ClassByName(d.BuyClass)
	if cls == nil {
		return "unknown class", false
	}
	if !cls.Unlocked {
		return "class locked", false
	}
	if !cls.Affordable && s.Ledger.Money < cls.Price {
		return fmt.Sprintf("cash %.0f < price %.0f", s.Ledger.Money, cls.Price), false
	}
	return "", true
}

// mostUrgentFeasible returns the pending order with the fewest ticks left that
// some car can still serve.
func mostUrgentFeasible(s *Snapshot) string {
	r := newRouter(newGrid(s))
	for _, o := range s.PendingOrders() {
		if o.TicksLeft > 0 && r.assess(s, o).OK {
			return o.ID
		}
	}
	return ""
}

// planMoves queues each car's next steps and returns how soon (in ticks) a car
// will be sitting on a charge tile waiting for the plan to continue; 0 means
// no early wake-up is needed.
func planMoves(ctx context.Context, c *Client, s *Snapshot, g *grid, changed map[string]bool, res *ExecResult) ([]Move, int) {
	r := newRouter(g)
	var moves []Move
	wake := 0
	noteWake := func(t int) {
		if t < 1 {
			t = 1
		}
		if wake == 0 || t < wake {
			wake = t
		}
	}
	if s.Calendar != nil && s.Calendar.NextPeakTick > s.Tick {
		noteWake(s.Calendar.NextPeakTick - s.Tick)
	}
	for _, car := range s.Cars {
		// A car already executing a healthy route does not need new steps; a
		// rejection clears the queue server-side, so replan immediately then.
		// A car whose orders changed this cycle is replanned regardless: its
		// queue was built for the old tour (a charger it no longer needs, a
		// kitchen it no longer visits first).
		if !car.AutoRun && car.LastReject == "" && len(car.QueuedMoves) >= 3 && !changed[car.ID] {
			continue
		}

		// Manual planning takes ownership before waiting, parking or reusing
		// a queue, so the server's auto-run cannot replace this tour.
		if car.AutoRun {
			if err := c.ClearMoves(ctx, car.ID); err != nil {
				res.errorf("clear %s failed: %v", car.ID, err)
				continue
			}
			car.QueuedMoves = nil
		}

		var path []string
		label := ""
		ok := false
		hold := false

		if live := s.LiveOrdersFor(car.ID); len(live) > 0 {
			t := Tour{}
			if strings.Contains(strings.ToLower(car.LastReject), "occupied") {
				// Another car sits on the path that was just refused: route
				// around every parked car, or fall back to the usual plan.
				g2 := *g
				g2.hardOcc = true
				t = newRouter(&g2).planTour(car, live)
			}
			if !t.OK {
				t = r.planTour(car, live)
			}
			switch {
			case t.OK && t.Hold:
				hold, ok, label = true, true, t.Label
				noteWake(t.WaitTicks)
			case t.OK:
				path, label, ok = t.Moves, t.Label, len(t.Moves) > 0
				if t.WaitTicks > 0 {
					noteWake(len(t.Moves) + t.WaitTicks)
				}
			default:
				res.debugf("route %s: %s", car.ID, t.Reason)
				// Fall back to charging: a tour that cannot proceed is
				// usually a battery problem.
				if p, cpath, cost, found := g.bestCharge(car); found && cost <= car.Battery && len(cpath) > 0 {
					path, label, ok = cpath, fmt.Sprintf("charger (%d,%d)", p.X, p.Y), true
				}
			}
		} else {
			// Idle: park at a depot for free charging and the configured
			// parked wage share. If unreachable, use the nearest charge tile.
			here := Point{X: car.X, Y: car.Y}
			if !g.isDepot(here) {
				if p, dpath, cost, found := g.bestDepot(car); found && cost <= car.Battery && len(dpath) > 0 {
					path, label, ok = dpath, fmt.Sprintf("depot (%d,%d)", p.X, p.Y), true
				} else if !g.charges(here) {
					if p, cpath, cost, found := g.bestCharge(car); found && cost <= car.Battery && len(cpath) > 0 {
						path, label, ok = cpath, fmt.Sprintf("charger (%d,%d)", p.X, p.Y), true
					}
				}
			}
		}
		if !ok {
			continue
		}
		if !car.AutoRun {
			if err := c.ClearMoves(ctx, car.ID); err != nil {
				res.errorf("clear %s failed: %v", car.ID, err)
				continue
			}
		}
		if hold {
			res.debugf("route %s: %s", car.ID, label)
			continue
		}
		if len(path) > maxQueuedSteps {
			path = path[:maxQueuedSteps]
		}
		for _, d := range path {
			moves = append(moves, Move{CarID: car.ID, Dir: d})
		}
		res.debugf("route %s -> %s, %d steps", car.ID, label, len(path))
	}
	return moves, wake
}
