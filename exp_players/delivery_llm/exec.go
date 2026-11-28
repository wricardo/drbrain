package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// exec.go carries out the LLM's plan and keeps the fleet moving. Two kinds of
// work live here, and only two:
//   - Execute: the plan's actions, in a fixed order, each sent to the engine as
//     asked. The engine is the judge of legality; its refusal is reported back
//     to the LLM verbatim.
//   - drive: mechanics with no strategic content — queue each car's route for
//     the orders the LLM gave it, park idle cars on a depot, tow a car that is
//     out of battery with no charger in reach.

// maxQueuedSteps is the prefix of a route queued in one go. The engine refuses
// the 65th queued step with "move queue full: 64 steps already queued";
// queueing a prefix and re-planning from the real position later cannot
// overflow.
const maxQueuedSteps = 60

// orderLicences buys the route planner first when both are asked for: the
// autopilot licence requires it, so AUTOPILOT before ROUTE_PLANNER is refused
// by the engine even though both end up owned.
func orderLicences(licenses []string) []string {
	out := slices.Clone(licenses)
	slices.SortStableFunc(out, func(a, b string) int {
		if a == b {
			return 0
		}
		if a == "ROUTE_PLANNER" {
			return -1
		}
		if b == "ROUTE_PLANNER" {
			return 1
		}
		return 0
	})
	return out
}

// Result is the outcome of one action, as the LLM will read it next turn.
type Result struct {
	Action string
	OK     bool
	Detail string
}

func (r Result) String() string {
	if r.OK {
		if r.Detail != "" {
			return r.Action + ": ok, " + r.Detail
		}
		return r.Action + ": ok"
	}
	return r.Action + ": refused: " + r.Detail
}

func refresh(ctx context.Context, c *Client, s *Snapshot) *Snapshot {
	if fresh, err := c.Session(ctx); err == nil {
		return fresh
	}
	return s
}

// engineReason strips the transport prefix from a refused mutation so the LLM
// reads the engine's own words.
func engineReason(err error) string {
	return strings.TrimPrefix(err.Error(), "graphql: ")
}

// Execute applies the plan: sell, tier, buy, build, unassign, assign. It
// returns the results, the refreshed snapshot and the cars whose orders
// changed (their routes must be rebuilt).
func Execute(ctx context.Context, c *Client, s *Snapshot, p Plan, spots []BuildOption) ([]Result, *Snapshot, map[string]bool) {
	var out []Result
	changed := map[string]bool{}
	do := func(action string, err error, detail string) bool {
		if err != nil {
			out = append(out, Result{Action: action, Detail: engineReason(err)})
			return false
		}
		out = append(out, Result{Action: action, OK: true, Detail: detail})
		return true
	}

	for _, id := range p.Sell {
		car := s.CarByID(id)
		refund := 0
		if car != nil {
			refund = car.ResaleValue
		}
		if do("sell "+id, c.SellCar(ctx, id), fmt.Sprintf("banked about $%d", refund)) {
			s = refresh(ctx, c, s)
		}
	}

	// The autopilot licence requires the route planner, so a plan that asks for
	// both must buy them in that order whatever order the model listed them in.
	for _, license := range orderLicences(p.BuyLicense) {
		if do("buy licence "+license, c.BuyLicense(ctx, license), "") {
			s = refresh(ctx, c, s)
		}
	}

	// Each purchase's car is found by diffing the fleet, so "new_<class>" in an
	// assignment can name it.
	bought := map[string][]string{}
	for _, cls := range p.Buy {
		before := s
		if !do("buy "+cls, c.BuyCar(ctx, cls), "") {
			continue
		}
		s = refresh(ctx, c, s)
		for _, car := range newCars(before, s) {
			bought[car.ClassName] = append(bought[car.ClassName], car.ID)
			out[len(out)-1].Detail = "new car " + car.ID
		}
	}

	for _, v := range p.Build {
		action := fmt.Sprintf("build %s at %d,%d", v.Kind, v.X, v.Y)
		quote, err := c.QuoteBuild(ctx, v.Kind, v.X, v.Y)
		if err != nil {
			do(action, err, "")
			continue
		}
		if !quote.Valid {
			out = append(out, Result{Action: action, Detail: quote.Reason})
			continue
		}
		if do(action, c.Build(ctx, v.Kind, v.X, v.Y), fmt.Sprintf("quoted price $%d", quote.Price)) {
			s = refresh(ctx, c, s)
		}
	}

	// Declines precede releases and assignments: a declined order is terminal,
	// so its car is free for this turn's work. One call settles a batch's whole
	// uncollected group, so siblings are collapsed like unassign below.
	declined := map[string]bool{}
	for _, id := range p.Decline {
		o := s.OrderByID(id)
		key := id
		owner := ""
		if o != nil {
			owner = o.AssignedCar
			if o.BatchID != nil {
				key = "batch:" + *o.BatchID
			}
		}
		if declined[key] {
			continue
		}
		declined[key] = true
		action := "decline " + id
		if o == nil {
			out = append(out, Result{Action: action, Detail: "the order is no longer open"})
			continue
		}
		if o.State == "PICKED_UP" {
			out = append(out, Result{Action: action, Detail: "boxes are already in " + o.AssignedCar + "'s hold"})
			continue
		}
		detail := "no fine, satisfaction penalty, releases its car"
		if owner != "" {
			detail = fmt.Sprintf("%s, releases %s", detail, owner)
		}
		if do(action, c.DeclineOrder(ctx, id), detail) {
			changed[owner] = true
			s = refresh(ctx, c, s)
		}
	}

	released := map[string]bool{}
	for _, id := range p.Unassign {
		o := s.OrderByID(id)
		key := id
		if o != nil && o.BatchID != nil {
			key = "batch:" + *o.BatchID
		}
		if released[key] {
			continue
		}
		released[key] = true
		from := ""
		if o := s.OrderByID(id); o != nil {
			from = o.AssignedCar
		}
		if do("unassign "+id, c.UnassignOrder(ctx, id), "") {
			changed[from] = true
		}
	}
	if len(p.Unassign) > 0 {
		s = refresh(ctx, c, s)
	}

	assigned := map[string]bool{}
	for _, a := range p.Assign {
		action := fmt.Sprintf("assign %s -> %s", a.Order, a.Car)
		carID := a.Car
		if cls, ok := strings.CutPrefix(a.Car, "new_"); ok {
			ids := bought[cls]
			if len(ids) == 0 {
				out = append(out, Result{Action: action, Detail: "no " + cls + " was bought this turn"})
				continue
			}
			carID, bought[cls] = ids[0], ids[1:]
			action = fmt.Sprintf("assign %s -> %s (%s)", a.Order, a.Car, carID)
		}
		o := s.OrderByID(a.Order)
		if o != nil {
			key := o.ID
			if o.BatchID != nil {
				key = "batch:" + *o.BatchID
			}
			if assigned[key] {
				out = append(out, Result{Action: action, Detail: "atomic action was already requested this turn"})
				continue
			}
			assigned[key] = true
			if o.BatchID != nil {
				locked, owner := false, ""
				for _, member := range s.OpenOrders {
					if member.BatchID == nil || *member.BatchID != *o.BatchID {
						continue
					}
					if member.AssignedCar != "" {
						owner = member.AssignedCar
					}
					locked = locked || member.State == "PICKED_UP"
				}
				for _, batch := range s.Batches {
					if batch.ID == *o.BatchID && batch.Delivered > 0 {
						locked = true
					}
				}
				if locked && owner != "" && owner != carID {
					out = append(out, Result{Action: action, Detail: "batch has collected/completed members; cannot move it to another car"})
					continue
				}
			}
		}
		switch {
		case o == nil:
			out = append(out, Result{Action: action, Detail: "the order is no longer open"})
			continue
		case o.AssignedCar == carID && o.State != "PENDING":
			out = append(out, Result{Action: action, OK: true, Detail: "already on that car"})
			continue
		case o.State == "PICKED_UP":
			out = append(out, Result{Action: action, Detail: "boxes are already in " + o.AssignedCar + "'s hold"})
			continue
		case o.State == "ASSIGNED":
			// Moving an order is releasing it and handing it over.
			if err := c.UnassignOrder(ctx, a.Order); err != nil {
				out = append(out, Result{Action: action, Detail: "could not release it from " + o.AssignedCar + ": " + engineReason(err)})
				continue
			}
			changed[o.AssignedCar] = true
		}
		detail := ""
		if o.BatchID != nil {
			members := s.ActionOrders(*o)
			boxes := 0
			for _, member := range members {
				boxes += max(1, member.Quantity)
			}
			detail = fmt.Sprintf("atomic batch %s: %d uncollected members, %d total boxes", *o.BatchID, len(members), boxes)
		}
		if do(action, c.AssignOrder(ctx, a.Order, carID), detail) {
			changed[carID] = true
		}
		s = refresh(ctx, c, s)
	}

	for _, a := range p.Transfer {
		action := "transfer " + a.Order + " -> " + a.Car
		o := s.OrderByID(a.Order)
		switch {
		case o == nil:
			out = append(out, Result{Action: action, Detail: "the order is no longer open"})
			continue
		case o.State != "PICKED_UP":
			out = append(out, Result{Action: action, Detail: "only carried cargo can be transferred; this order is not picked up"})
			continue
		}
		if do(action, c.TransferOrder(ctx, a.Order, a.Car), "both cars must stand on the same depot") {
			changed[a.Car] = true
			s = refresh(ctx, c, s)
		}
	}

	for _, a := range p.AutoRun {
		verb := "manual control"
		if a.Enabled {
			verb = "engine auto-run"
		}
		if do("auto_run "+a.Car+" "+verb, c.SetAutoRun(ctx, a.Car, a.Enabled), "") {
			s = refresh(ctx, c, s)
		}
	}
	for _, a := range p.DriveTo {
		action := fmt.Sprintf("drive %s to %d,%d", a.Car, a.X, a.Y)
		if do(action, c.DriveTo(ctx, a.Car, a.X, a.Y), "engine route, closures respected") {
			s = refresh(ctx, c, s)
		}
	}

	for _, id := range p.WinBack {
		name := id
		if c := s.CustomerByID(id); c != nil {
			name = c.Name
		}
		if do("win back "+name, c.WinBackCustomer(ctx, id), "") {
			s = refresh(ctx, c, s)
		}
	}

	for _, id := range p.AcceptContract {
		label := id
		if o := s.OfferByID(id); o != nil {
			label = fmt.Sprintf("%s %s %q target %d", o.Kind, o.ID, o.District, o.Target)
		}
		if do("accept contract "+label, c.AcceptContract(ctx, id), "") {
			s = refresh(ctx, c, s)
		}
	}

	return out, s, changed
}

// newCars returns the cars present in after but not in before, which is how a
// purchase is identified: buyCar returns no id, only the refreshed snapshot.
func newCars(before, after *Snapshot) []Car {
	var out []Car
	for _, c := range after.Cars {
		if before.CarByID(c.ID) == nil {
			out = append(out, c)
		}
	}
	return out
}

// drive is the mechanics pass: tow stranded cars, then queue routes. It returns
// the ids of cars it towed, which always wake the LLM.
func drive(ctx context.Context, c *Client, s *Snapshot, changed map[string]bool) (*Snapshot, []string) {
	g := newGrid(s)
	var towed []string
	for _, car := range s.Cars {
		// A car on a charge tile recovers where it stands, whatever its battery.
		if g.charges(Point{X: car.X, Y: car.Y}) {
			continue
		}
		// Otherwise it is towed the moment no charge tile is within its battery.
		// The old test was "battery <= 1", which missed the real trap: a car with
		// 3 battery beside a charger another car occupies can reach nothing and
		// idles there for the rest of the run, and it cannot be assigned work
		// either because no tour starts without the battery to drive it.
		if g.canReachCharge(car) {
			continue
		}
		if err := c.TowCar(ctx, car.ID); err != nil {
			errorf("  tow %s failed: %v", car.ID, err)
			continue
		}
		debugf("  tow %s (battery %d, no charger in reach)", car.ID, car.Battery)
		towed = append(towed, car.ID)
	}
	if len(towed) > 0 {
		s = refresh(ctx, c, s)
	}
	moves := planMoves(ctx, c, s, newGrid(s), changed)
	if len(moves) > 0 {
		if err := c.MoveCars(ctx, moves); err != nil {
			errorf("  queue moves: %v", err)
		}
		s = refresh(ctx, c, s)
	}
	return s, towed
}

// planMoves queues each car's next steps toward the tour of the orders the LLM
// gave it, or to a depot when it has none.
func planMoves(ctx context.Context, c *Client, s *Snapshot, g *grid, changed map[string]bool) []Move {
	r := newRouter(g)
	var moves []Move
	for _, car := range s.Cars {
		// Engine-driven cars keep their own routes. Manual control is a decision:
		// the plan sets auto_run false (or drive_to) before this pass, and the
		// engine clears the stops when its automation is cancelled.
		if car.AutoRun || len(car.Stops) > 0 {
			continue
		}
		// A car already executing a healthy route needs no new steps; a
		// rejection clears the queue server-side, so replan then. A car whose
		// orders changed is replanned regardless: its queue was built for the
		// old tour.
		if car.LastReject == "" && len(car.QueuedMoves) >= 3 && !changed[car.ID] {
			continue
		}

		var path []string
		label := ""
		ok := false
		hold := false

		if live := s.LiveOrdersFor(car.ID); len(live) > 0 {
			t := Tour{}
			if strings.Contains(strings.ToLower(car.LastReject), "occupied") {
				// Another car sits on the refused path: route around parked cars.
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
			case t.OK:
				path, label, ok = t.Moves, t.Label, len(t.Moves) > 0
			default:
				debugf("  route %s: %s", car.ID, t.Reason)
				// A tour that cannot proceed is usually a battery problem.
				if p, cpath, cost, found := g.bestCharge(car); found && cost <= car.Battery && len(cpath) > 0 {
					path, label, ok = cpath, fmt.Sprintf("charger (%d,%d)", p.X, p.Y), true
				}
			}
		} else {
			// Idle: park at a depot for its cheaper, faster charging and the
			// configured parked wage share; otherwise use the nearest charge tile.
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
		// Re-queue only when the plan differs from what is queued.
		if !hold && slices.Equal(car.QueuedMoves, path[:min(len(path), maxQueuedSteps)]) {
			continue
		}
		if err := c.ClearMoves(ctx, car.ID); err != nil {
			errorf("  clear %s failed: %v", car.ID, err)
			continue
		}
		if hold {
			debugf("  route %s: %s", car.ID, label)
			continue
		}
		if len(path) > maxQueuedSteps {
			path = path[:maxQueuedSteps]
		}
		for _, d := range path {
			moves = append(moves, Move{CarID: car.ID, Dir: d})
		}
		debugf("  route %s -> %s, %d steps", car.ID, label, len(path))
	}
	return moves
}
