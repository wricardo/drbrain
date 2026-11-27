package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"slices"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// cmdSim is the pacing harness (IDEA.txt §15/S2).
//
// It drives a scripted bot through N ticks and prints a stats table every
// `-every` ticks, so pacing questions get answered with numbers instead of
// opinions. The bot is deliberately simple — it is a measuring instrument,
// not an AI: for the oldest open order, walk the assigned car toward the
// kitchen, then toward the customer, charging when the battery cannot cover
// the next step plus a safety margin.
//
// Everything is driven through the same public engine API the real game will
// expose (QueueMove, AssignOrder, Advance), so a bug in the harness is a bug
// in the game.
func cmdSim(args []string) int {
	// Parsed with a FlagSet, matching cmdMap. Hand-rolling this loop was how
	// three bad invocations reached the player instead of a usage error:
	//
	//	drbrain sim -ticks            -> panic: index out of range
	//	drbrain sim -every 0 -ticks 5 -> panic: integer divide by zero
	//	drbrain sim -ticks abc        -> ran 0 ticks and printed a normal table
	//
	// The third was the dangerous one: an Atoi error was discarded into 0, so a
	// typo in a recorded command produced a plausible-looking header and row.
	// The README's pacing table is cited as evidence, so a silent zero-tick run
	// is a documentation hazard, not just a rough edge.
	opts := &simOptions{path: "maps/city.json", ticks: 3000, every: 200, seed: 0x5eed5eed}
	fs := newSimFlagSet(opts)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "sim: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if err := opts.validate(); err != nil {
		fmt.Fprintf(os.Stderr, "sim: %v\n", err)
		return 2
	}
	path, ticks, every, seed := opts.path, opts.ticks, opts.every, opts.seed

	city, cfg, err := engine.CityFromFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	world, err := engine.NewWorldSeeded(city, cfg, seed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	table := opts.report.table()
	if table {
		fmt.Printf("sim: %s, seed %#x, %d ticks, stats every %d\n\n", cfg.Name, seed, ticks, every)
		fmt.Printf("%6s %5s %5s %6s %5s %7s %7s %7s %6s %4s %4s\n",
			"tick", "open", "tgt", "deliv", "late", "expired", "strand", "money", "rep", "box", "cls")
	}

	rep := newReporter(world)
	for range ticks {
		if world.RunOver {
			break
		}
		botStep(world)
		world.Advance()
		rep.observe()

		if table && world.Tick%int64(every) == 0 {
			printRow(world)
		}
	}

	if table {
		fmt.Println()
		printRow(world)
		fmt.Println()
		printSimSummary(world)
	}

	// Sanity: the harness is only useful if it actually moved cars.
	moved := world.Ledger.Deliveries > 0
	for _, car := range world.Cars {
		moved = moved || car.StepsTaken > 0
	}
	if !moved && !world.RunOver {
		fmt.Fprintln(os.Stderr, "\nWARNING: no car moved during the run; the bot is stuck")
		return 1
	}
	if opts.report.wantsJSON() {
		run := rep.run("sim", cfg.Name, seed, ticks)
		if err := opts.report.emit(escalationReport{Runs: []runReport{run}}); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}

// printSimSummary is the end-of-run block of the text report.
func printSimSummary(world *engine.World) {
	l := world.Ledger
	fmt.Println("summary")
	fmt.Printf("  deliveries        %d (%d late)\n", l.Deliveries, l.LateDeliveries)
	fmt.Printf("  expired orders    %d (unclaimed %d, assigned %d, in transit %d)\n",
		l.ExpiredOrders, l.ExpiredUnclaimed, l.ExpiredAssigned, l.ExpiredInTransit)
	fmt.Printf("  orders spawned    %d\n", l.OrdersSpawned)
	fmt.Printf("  money earned      $%d (balance $%d)\n", l.MoneyEarned, l.Money)
	fmt.Printf("  reputation        %.2f\n", l.Reputation)
	fmt.Printf("  tows              %d\n", l.Tows)
	fmt.Printf("  cars owned        %d %v\n", len(world.Cars), fleetBreakdown(world))
	fmt.Printf("  score             %d (fleet sale value $%d)\n", world.Score(), world.FleetSaleValue())
	fmt.Println()
	fmt.Println("  tiers:")
	for _, t := range world.Tiers() {
		mark := " "
		if t.Applied {
			mark = "x"
			if t.Forced {
				mark = "f"
			}
		}
		fmt.Printf("    [%s] %-22s $%-5d %s\n", mark, t.Title, t.LicensePrice, t.Description)
	}
	fmt.Printf("  tier              %d\n", world.Tier())
}

func printRow(w *engine.World) {
	stranded := 0
	for _, c := range w.Cars {
		if c.State(w.City) == engine.CarStranded {
			stranded++
		}
	}
	// Biggest order on the board, so the table shows whether quantities are
	// actually appearing or the bands are being filtered out by the fleet.
	biggest := 0
	for _, o := range w.OpenOrders() {
		if o.Boxes() > biggest {
			biggest = o.Boxes()
		}
	}
	fmt.Printf("%6d %5d %5d %6d %5d %7d %7d %7d %6.2f %4d %4d\n",
		w.Tick, w.ActiveOrderCount(), targetOf(w),
		w.Ledger.Deliveries, w.Ledger.LateDeliveries, w.Ledger.ExpiredOrders,
		stranded, w.Ledger.Money, w.Ledger.Reputation,
		biggest, len(w.ActiveClosures()))
}

// targetOf exposes the pacing target for the table. It calls the engine's own
// governor rather than re-deriving it, so a change to the ratio or customer
// count cannot leave the measurement column lying.
func targetOf(w *engine.World) int {
	return w.TargetActive()
}

// botStep is the harness driver: one decision per tick.
//
// Strategy, in priority order:
//  1. if any car is stranded, tow it (money is not the metric here, liveness is)
//  2. if a car is low on battery and not carrying anything, head for a charger
//  3. for the oldest open order, assign and drive the nearest idle car
func botStep(w *engine.World) {
	if w.RunOver {
		return
	}
	// 0. Spend money. The harness must exercise progression, not just the
	// delivery loop: without this it reported "builds completed: 0" while
	// sitting on $7000, which is exactly the signal that the content had no
	// reachable upgrades. Building and buying are part of the game being tested.
	botSpend(w)

	// 1. Unstick.
	for _, c := range w.Cars {
		if c.State(w.City) == engine.CarStranded {
			_ = w.Tow(c.ID)
		}
	}

	// Premium work goes first, without letting an unserviceable head block
	// smaller jobs. A stable priority order keeps legacy FIFO ties intact.
	orders := w.OpenOrders()
	premium := func(o *engine.Order) int {
		switch o.EffectiveKind() {
		case engine.KindVIP:
			return 2
		case engine.KindExpress:
			return 1
		default:
			return 0
		}
	}
	slices.SortStableFunc(orders, func(a, b *engine.Order) int { return premium(b) - premium(a) })
	for _, o := range orders {
		if o.State == engine.OrderAssigned {
			if w.Unlocked(engine.MechDecline) && simCanDecline(w, o) && !simPotentialService(w, o) {
				_ = w.DeclineOrder(o.ID)
			}
			continue
		}
		if o.State != engine.OrderPending || !simBatchHead(w, o) {
			continue
		}
		car := nearestFreeCar(w, o)
		if car != nil {
			_ = w.AssignOrder(o.ID, car.ID)
		} else if w.Unlocked(engine.MechDecline) && simCanDecline(w, o) && !simPotentialService(w, o) {
			_ = w.DeclineOrder(o.ID)
		}
	}

	// 3. Drive each car toward its current goal. A head-on pair (each wants the
	// tile the other stands on) can never resolve by waiting: the engine refuses
	// a swap, so both re-queue the same refused step forever. Measured on seed
	// 1: a scooter and a van locked head-on in a one-lane street for 2000+
	// ticks, the fleet never grew past two cars and 155 of 184 expiries were
	// unclaimed. One of the pair steps aside.
	for _, c := range w.Cars {
		if c.State(w.City) == engine.CarStranded {
			continue
		}
		step := driveStep(w, c)
		if step == "" {
			continue
		}
		if side, ok := headOnSidestep(w, c, step); ok {
			step = side
		}
		_ = w.QueueMove(c.ID, step)
	}
}

// driveStep is the direction the car would queue this tick, or "" for none.
func driveStep(w *engine.World, c *engine.Car) engine.Direction {
	goal, ok := carGoal(w, c)
	if !ok {
		return ""
	}
	// Battery planning over the WHOLE remaining route, not just the next
	// leg. The failure this fixes: a car reaches the kitchen on fumes,
	// picks up automatically, then cannot possibly reach the customer, so
	// it strands holding cargo and the order expires in transit. Charging
	// up first is what a competent player would do.
	chargeEarly := false
	if !c.Full() {
		if steps, _, reachable := w.RouteQuote(c, c.Pos, goal); reachable {
			stop, _, available := simChargeFrom(w, c, goal)
			chargeEarly = available && simOutageBefore(w, stop, w.Tick+int64(steps)+1)
		}
	}
	if chargeEarly || !canCompleteRoute(w, c, goal) {
		if stop := bestChargeStop(w, c); stop != nil {
			goal = *stop
		}
	}
	return simRouteDirection(w, c, goal)
}

// headOnSidestep returns a step aside when c's step runs into a car that wants
// c's tile, and it is c's turn to yield. The car carrying less yields (ties:
// the later id), so a loaded car keeps its route; if the preferred yielder has
// nowhere to go the other one steps aside instead. A pair with no free
// neighbour tile on either side stays locked; a tow is the engine's escape for
// that and is not spent here.
func headOnSidestep(w *engine.World, c *engine.Car, step engine.Direction) (engine.Direction, bool) {
	next, ok := c.Pos.Neighbour(step)
	if !ok {
		return "", false
	}
	var other *engine.Car
	for _, o := range w.Cars {
		if o != c && o.Pos == next {
			other = o
			break
		}
	}
	if other == nil {
		return "", false
	}
	back := driveStep(w, other)
	if back == "" {
		return "", false
	}
	if p, ok := other.Pos.Neighbour(back); !ok || p != c.Pos {
		return "", false
	}
	mine, hasMine := sidestep(w, c, next)
	if !hasMine {
		return "", false
	}
	if _, hasTheirs := sidestep(w, other, c.Pos); hasTheirs {
		lc, lo := len(c.Cargo), len(other.Cargo)
		if lc > lo || (lc == lo && c.ID < other.ID) {
			return "", false
		}
	}
	return mine, true
}

// sidestep picks a neighbour of c with room that is not avoid.
func sidestep(w *engine.World, c *engine.Car, avoid engine.Position) (engine.Direction, bool) {
	for _, d := range engine.AllDirections {
		n, ok := c.Pos.Neighbour(d)
		cost, allowed := w.RouteStepCost(c, n)
		if !ok || n == avoid || !allowed || cost > c.Battery || !w.HasRoom(n) {
			continue
		}
		return d, true
	}
	return "", false
}

// canCompleteRoute reports whether the car can reach goal and then still get
// to a charger or depot afterwards. Standing on a charger needs no reserve.
func canCompleteRoute(w *engine.World, c *engine.Car, goal engine.Position) bool {
	_, energy, ok := w.RouteQuote(c, c.Pos, goal)
	if !ok {
		return false
	}
	if w.City.ChargingAt(goal) && !w.ChargingOutageAt(goal) {
		return energy <= c.Battery
	}
	_, back, ok := simChargeFrom(w, c, goal)
	return ok && energy+back < c.Battery
}

// bestChargeStop picks the nearest charging tile the car can actually reach AND
// that has room for it.
//
// Skipping full tiles matters more than it looks. Chargers author capacity 1 and
// the depot authors 4, so the nearest charging tile is usually the one with no
// room: measured on seed 99, six of eight cars queued on the same 1-slot charger
// while the depot stood empty, and throughput halved (115 delivered against 226
// with collision off). A driver joins the short queue, not the nearest one.
//
// Returning nil means "nowhere to charge" and the caller keeps its goal, so the
// bot degrades rather than freezing.
func bestChargeStop(w *engine.World, c *engine.Car) *engine.Position {
	var best engine.Position
	bestSteps := -1
	consider := func(p engine.Position) {
		if w.ChargingOutageAt(p) || p != c.Pos && !w.HasRoom(p) {
			return
		}
		steps, energy, ok := w.RouteQuote(c, c.Pos, p)
		if !ok || energy > c.Battery || simOutageBefore(w, p, w.Tick+int64(steps)+1) {
			return
		}
		if bestSteps < 0 || steps < bestSteps || steps == bestSteps && (p.Y < best.Y || p.Y == best.Y && p.X < best.X) {
			best, bestSteps = p, steps
		}
	}
	for _, depot := range w.City.Depots {
		consider(depot.Pos)
	}
	for _, charger := range w.City.Chargers {
		consider(charger.Pos)
	}
	if bestSteps < 0 {
		return nil
	}
	return &best
}

// carGoal is where the car should be heading right now.
func carGoal(w *engine.World, c *engine.Car) (engine.Position, bool) {
	// Batch preparation may finish one member before another. Keep the
	// registered kitchen visit until the whole assigned pickup is ready.
	if c.WaitingAt != nil && *c.WaitingAt == c.Pos {
		for _, o := range w.Orders {
			if o.State == engine.OrderAssigned && o.AssignedCar == c.ID {
				if k, ok := findKitchen(w, o.KitchenID); ok && k.Pos == c.Pos {
					return engine.Position{}, false
				}
			}
		}
	}
	// Carrying something? Deliver it.
	for _, id := range c.Cargo {
		if o, ok := w.Order(id); ok {
			if cu, ok := findCustomer(w, o.CustomerID); ok {
				return cu.Pos, true
			}
		}
	}
	// Assigned to pick something up? Go to the kitchen.
	for _, o := range w.OpenOrders() {
		if o.State == engine.OrderAssigned && o.AssignedCar == c.ID {
			if k, ok := findKitchen(w, o.KitchenID); ok {
				if w.KitchenOnStrike(k.ID) {
					if c.BatteryPct() < 99 {
						if stop := bestChargeStop(w, c); stop != nil {
							return *stop, true
						}
					}
					return engine.Position{}, false
				}
				// Prep/scheduled pickups already registered as arrivals are
				// retried by the engine when ready; stepping off resets that wait.
				if k.Pos == c.Pos && c.WaitingAt != nil && *c.WaitingAt == c.Pos {
					return engine.Position{}, false
				}
				// Pickup fires when a car steps ONTO the kitchen tile, not when
				// an order is assigned to a car already standing there (the
				// engine's rule: assignment alone must not complete work). The
				// bot used to assign to the nearest car, often the one parked
				// on the kitchen, and then sat still until the order expired.
				// Step off; the next tick the goal is the kitchen again.
				if k.Pos == c.Pos {
					if p, ok := vacateStep(w, c); ok {
						return p, true
					}
				}
				return k.Pos, true
			}
		}
	}
	// Idle and full, standing on a charging tile someone else needs: get out of
	// the way.
	//
	// This is not a politeness heuristic, it is required for the fleet to stay
	// alive once a tile has a car capacity. Chargers author capacity 1, so a
	// full car parked on one blocks it for the whole session: measured before
	// this rule, a 3000-tick run ended with 0 of 8 cars moving for the last 500
	// ticks, 166 expired orders, and 9993 blocked moves, because two full cars
	// sat on the map's only two 1-slot chargers with no goal to leave. A player
	// would drive off; the bot has to as well.
	if c.Full() && w.City.ChargingAt(c.Pos) {
		if p, ok := vacateStep(w, c); ok {
			return p, true
		}
	}
	// Idle with nothing to do: top up if the battery is low. Without this an
	// idle car is never given a goal, so it sits wherever it stopped and dies
	// there — the harness spent thousands of ticks with a car frozen on 3
	// battery at the kitchen, which looked like a pacing collapse but was the
	// driver never asking it to charge.
	if c.BatteryPct() < 99 {
		// Already standing on a charging tile: stay and charge. Looking for
		// another charger here used to skip the car's own tile and send it to a
		// different one, so an idle car never finished charging where it stood
		// (measured: 1136 of 1136 idle-on-charger car-ticks over 3000 ticks
		// pointed the car away).
		if w.City.ChargingAt(c.Pos) && !w.ChargingOutageAt(c.Pos) {
			return engine.Position{}, false
		}
		// A charger another car has already taken is not a valid goal: queueing
		// at it would burn the tick driving into a tile that is full. Nor is one
		// the battery cannot reach: the old pick took the first free charger
		// whatever its distance, and idle cars ran dry on the way (stranded at 0
		// battery 2 to 6 tiles short, the main source of tows). With no free
		// charger in range, aim at the nearest reachable one and wait beside it.
		if stop := bestChargeStop(w, c); stop != nil {
			return *stop, true
		}
		if stop, energy, ok := simChargeFrom(w, c, c.Pos); ok && energy <= c.Battery {
			return stop, true
		}
		// Nothing to charge on and nothing to do. Head back to the depot rather
		// than sleeping in the road: with a car capacity per tile, an idle car in
		// a one-wide street is a roadblock for every car behind it, and the depot
		// is the tile that holds a fleet. This is what a competent player does,
		// and the sim's throughput depends on it (measured: without it the fleet
		// parks in the street and every lane it sleeps in is closed).
		for _, d := range w.City.Depots {
			if w.HasRoom(d.Pos) || d.Pos == c.Pos {
				return d.Pos, true
			}
		}
	}
	return engine.Position{}, false
}

// vacateStep picks a reachable neighbour to park on so a full car frees the
// charger it is standing on.
//
// It prefers a plaza with real throughput (a kitchen or customer tile) and
// otherwise any walkable neighbour, because the point is to clear the charging
// tile rather than to find an ideal spot. It refuses to move onto a tile that
// already holds its capacity, so the car cannot shuffle onto an occupied street
// and make the jam worse.
func vacateStep(w *engine.World, c *engine.Car) (engine.Position, bool) {
	var fallback engine.Position
	haveFallback := false
	for _, d := range engine.AllDirections {
		n, ok := c.Pos.Neighbour(d)
		cost, allowed := w.RouteStepCost(c, n)
		if !ok || !allowed || cost > c.Battery || !w.HasRoom(n) {
			continue
		}
		if _, ok := w.City.KitchenAt(n); ok {
			return n, true
		}
		if _, ok := w.City.CustomerAt(n); ok {
			return n, true
		}
		if !haveFallback {
			fallback, haveFallback = n, true
		}
	}
	return fallback, haveFallback
}

// nearestFreeCar picks the closest car with space that is not already tied to
// another open order.
func nearestFreeCar(w *engine.World, o *engine.Order) *engine.Car {
	k, ok := findKitchen(w, o.KitchenID)
	if !ok || o.Expired(w.Tick) || w.KitchenOnStrike(o.KitchenID) {
		return nil
	}
	var best *engine.Car
	bestDist := -1
	for _, c := range w.Cars {
		if !c.SpaceFor(simOrderBoxes(w, o)) || c.State(w.City) == engine.CarStranded || carBusy(w, c) {
			continue
		}
		if !canServe(w, c, k.Pos, o) || !simOrderViable(w, c, o) {
			continue
		}
		d, _, ok := w.RouteQuote(c, c.Pos, k.Pos)
		if ok && (bestDist < 0 || d < bestDist) {
			best, bestDist = c, d
		}
	}
	return best
}

// canServe reports whether the car can take the order on its present charge:
// car -> kitchen -> customer -> a charger, with the same one-unit reserve as
// canCompleteRoute. Assigning regardless used to send half-charged cars after
// orders they could not finish, so they detoured to charge with the order
// already assigned and it expired there (73 of 111 expiries were
// assigned-not-picked-up). A car at full charge is always accepted, so an order
// whose route exceeds the battery range is not starved forever; carGoal's
// route-completion check then charges it en route.
//
// Deadline, preparation and kind-specific checks use the assignment's public
// quote rather than assuming the original spawn deadline is immutable.
func canServe(w *engine.World, c *engine.Car, kitchen engine.Position, selected *engine.Order) bool {
	_, need, ok := w.RouteQuote(c, c.Pos, kitchen)
	if !ok {
		return false
	}
	at := kitchen
	members := w.Orders
	if selected.BatchID == "" {
		members = []*engine.Order{selected}
	}
	for _, o := range members {
		if o != selected && (selected.BatchID == "" || o.BatchID != selected.BatchID) ||
			o.State.Terminal() || o.State == engine.OrderPickedUp {
			continue
		}
		customer, ok := findCustomer(w, o.CustomerID)
		if !ok {
			return false
		}
		_, energy, ok := w.RouteQuote(c, at, customer.Pos)
		if !ok {
			return false
		}
		need += energy
		at = customer.Pos
	}
	_, back, ok := simChargeFrom(w, c, at)
	// A full vehicle may need an intermediate charge on a long route, just as
	// before; access and deadline feasibility are checked independently.
	return ok && (c.Full() || need+back < c.Battery)
}

// simChargeFrom prices the nearest usable charging tile for this vehicle, not
// the generic road graph (which may exclude a lane-capable or closure-proof car).
func simChargeFrom(w *engine.World, c *engine.Car, from engine.Position) (engine.Position, int, bool) {
	var best engine.Position
	bestSteps, bestEnergy := -1, 0
	consider := func(p engine.Position) {
		if w.ChargingOutageAt(p) {
			return
		}
		steps, energy, ok := w.RouteQuote(c, from, p)
		if !ok || simOutageBefore(w, p, w.Tick+int64(steps)+1) {
			return
		}
		if bestSteps < 0 || steps < bestSteps || steps == bestSteps && (p.Y < best.Y || p.Y == best.Y && p.X < best.X) {
			best, bestSteps, bestEnergy = p, steps, energy
		}
	}
	for _, depot := range w.City.Depots {
		consider(depot.Pos)
	}
	for _, charger := range w.City.Chargers {
		consider(charger.Pos)
	}
	return best, bestEnergy, bestSteps >= 0
}

func simPickupAfterStrikes(w *engine.World, kitchen engine.Kitchen, pickup int64) int64 {
	if !w.ForecastDisruptionAt(engine.DisruptionStrike, kitchen.Pos, pickup) {
		return pickup
	}
	intervals := [2][]engine.Disruption{w.ActiveDisruptions(), w.Forecast()}
	for {
		before := pickup
		for _, list := range intervals {
			for _, disruption := range list {
				if disruption.Kind == engine.DisruptionStrike && disruption.KitchenID == kitchen.ID &&
					disruption.StartTick <= pickup && disruption.EndTick > pickup {
					pickup = disruption.EndTick
				}
			}
		}
		if pickup == before {
			return pickup
		}
	}
}

func simOutageBefore(w *engine.World, p engine.Position, through int64) bool {
	return w.ForecastDisruptionAt(engine.DisruptionOutage, p, through)
}

// Forecast storms are a route preference, never a reason to drive through a
// class restriction. The ordinary cached path remains the no-forecast fast path.
func simRouteDirection(w *engine.World, c *engine.Car, goal engine.Position) engine.Direction {
	fallback, _ := w.RouteDirection(c, c.Pos, goal)
	steps, _, ok := w.RouteQuote(c, c.Pos, goal)
	if !ok || steps == 0 {
		return ""
	}
	forecasts := w.Forecast()
	storms := forecasts[:0]
	for _, d := range forecasts {
		if d.Kind == engine.DisruptionStorm && d.StartTick <= w.Tick+int64(steps) {
			storms = append(storms, d)
		}
	}
	if len(storms) == 0 {
		return fallback
	}
	// A dense queue and parent grid share one allocation, only when a known
	// storm may intersect this trip. Traffic is still handled by yielding.
	width, height := w.City.Width, w.City.Height
	n := width * height
	storage := make([]int, 3*n)
	parent, queue, energy := storage[:n], storage[n:2*n], storage[2*n:]
	for i := range parent {
		parent[i] = -1
	}
	for _, storm := range storms {
		for _, p := range storm.Tiles {
			parent[p.Y*width+p.X] = -2
		}
	}
	start, target := c.Pos.Y*width+c.Pos.X, goal.Y*width+goal.X
	parent[start], queue[0] = start, start
	tail := 1
	for head := 0; head < tail && parent[target] < 0; head++ {
		at := queue[head]
		p := engine.Position{X: at % width, Y: at / width}
		for _, d := range engine.AllDirections {
			next, ok := p.Neighbour(d)
			if !ok || !w.City.InBounds(next) {
				continue
			}
			i := next.Y*width + next.X
			if parent[i] != -1 {
				continue
			}
			cost, allowed := w.RouteStepCost(c, next)
			if !allowed {
				continue
			}
			parent[i], queue[tail] = at, i
			energy[i] = energy[at] + cost
			tail++
		}
	}
	if parent[target] < 0 {
		return fallback
	}
	if energy[target] > c.Battery {
		return fallback
	}
	first := target
	for parent[first] != start {
		first = parent[first]
	}
	next := engine.Position{X: first % width, Y: first / width}
	for _, d := range engine.AllDirections {
		if p, ok := c.Pos.Neighbour(d); ok && p == next {
			return d
		}
	}
	return fallback
}

func simBatchHead(w *engine.World, selected *engine.Order) bool {
	if selected.BatchID == "" {
		return true
	}
	for _, o := range w.Orders {
		if o.BatchID == selected.BatchID && o.State == engine.OrderPending {
			return o == selected
		}
	}
	return false
}

func simOrderBoxes(w *engine.World, selected *engine.Order) int {
	if selected.BatchID == "" {
		return selected.Boxes()
	}
	boxes := 0
	for _, o := range w.Orders {
		if o.BatchID == selected.BatchID && !o.State.Terminal() {
			boxes += o.Boxes()
		}
	}
	return boxes
}

func simCanDecline(w *engine.World, o *engine.Order) bool {
	for _, contract := range w.Contracts {
		if !contract.Settled && contract.Kind == engine.ContractKitchenExclusive && contract.KitchenID == o.KitchenID {
			return false
		}
	}
	return !o.Expired(w.Tick)
}

// simOrderViable estimates the complete commitment, including every batch
// drop in the same order the reactive driver will visit them.
func simOrderViable(w *engine.World, c *engine.Car, selected *engine.Order) bool {
	if selected.Expired(w.Tick) || simOrderBoxes(w, selected) > c.Class.Capacity {
		return false
	}
	kitchen, ok := findKitchen(w, selected.KitchenID)
	if !ok {
		return false
	}
	pickupSteps, energy, ok := w.RouteQuote(c, c.Pos, kitchen.Pos)
	if !ok {
		return false
	}
	// A fresh assignment at the kitchen is not an arrival; a registered
	// preparation wait, however, needs no extra exit-and-reentry.
	if pickupSteps == 0 && (c.WaitingAt == nil || *c.WaitingAt != c.Pos) {
		pickupSteps = 2
	}
	pickup := w.Tick + int64(pickupSteps)
	settings, configured := w.OrderKindSettings(selected.EffectiveKind())
	if configured && settings.Mechanic != "" && !w.Unlocked(settings.Mechanic) {
		return false
	}
	waitForReady := w.Unlocked(engine.MechKitchenPrep) ||
		selected.EffectiveKind() == engine.KindScheduled && w.Unlocked(engine.MechScheduled)
	if waitForReady {
		pickup = max(pickup, selected.ReadyTick)
		if selected.BatchID != "" {
			for _, member := range w.Orders {
				if member.BatchID == selected.BatchID && !member.State.Terminal() {
					pickup = max(pickup, member.ReadyTick)
				}
			}
		}
	}
	pickup = simPickupAfterStrikes(w, kitchen, pickup)
	at, arrival, pay := kitchen.Pos, pickup, 0
	members := w.Orders
	if selected.BatchID == "" {
		members = []*engine.Order{selected}
	}
	for _, o := range members {
		if o != selected && (selected.BatchID == "" || o.BatchID != selected.BatchID) {
			continue
		}
		if o.State.Terminal() || o.State == engine.OrderPickedUp {
			continue
		}
		if o.Expired(w.Tick) || o.AssignedCar != "" && o.AssignedCar != c.ID {
			return false
		}
		customer, ok := findCustomer(w, o.CustomerID)
		if !ok {
			return false
		}
		steps, legEnergy, ok := w.RouteQuote(c, at, customer.Pos)
		if !ok {
			return false
		}
		arrival += int64(steps)
		deadline, ok := w.AssignmentDeadline(o, c.Pos)
		if !ok || arrival > deadline {
			return false
		}
		if o.EffectiveKind() == engine.KindCold && w.Unlocked(engine.MechColdChain) &&
			arrival-pickup > int64(settings.MaxCargoTicks) {
			return false
		}
		energy += legEnergy
		pay += o.Reward
		at = customer.Pos
	}
	return !w.Unlocked(engine.MechDecline) || pay >= simMarginalCost(w, c, at, energy, arrival-w.Tick)
}

func simMarginalCost(w *engine.World, c *engine.Car, end engine.Position, energy int, ticks int64) int {
	cost := 0
	if monthly, ok := w.NewCarMonthlyCost(c.ClassName); ok && monthly > 0 {
		cost = int(math.Ceil(float64(monthly) * float64(ticks) / float64(w.TicksPerMonth())))
	}
	if stop, back, ok := simChargeFrom(w, c, end); ok {
		if charger, ok := w.City.ChargerAt(stop); ok {
			if rate := w.ChargingRateAt(stop); rate > 0 {
				cost += int(math.Ceil(float64((energy+back)*charger.PricePerTick) / float64(rate)))
			}
		}
	}
	return cost
}

// A temporarily busy/charging fleet is not evidence that an order is impossible.
// Also retain capability-upgrade work which an unlocked new vehicle can serve.
func simPotentialService(w *engine.World, o *engine.Order) bool {
	for _, c := range w.Cars {
		probe := *c
		probe.Battery = c.Class.MaxBattery
		if simOrderViable(w, &probe, o) {
			return true
		}
	}
	for _, info := range w.CarClassCatalog() {
		if !info.Unlocked || info.Capacity < simOrderBoxes(w, o) {
			continue
		}
		class, ok := w.CarClass(info.Class)
		if !ok {
			continue
		}
		for _, depot := range w.City.Depots {
			probe := engine.Car{ClassName: info.Class, Class: class, Battery: class.MaxBattery, Pos: depot.Pos}
			if simOrderViable(w, &probe, o) {
				return true
			}
		}
	}
	return false
}

// carBusy reports whether the car already holds or owes a delivery.
func carBusy(w *engine.World, c *engine.Car) bool {
	if len(c.Cargo) > 0 {
		return true
	}
	for _, o := range w.OpenOrders() {
		if o.AssignedCar == c.ID {
			return true
		}
	}
	return false
}

func findKitchen(w *engine.World, id string) (engine.Kitchen, bool) {
	for _, k := range w.City.Kitchens {
		if k.ID == id {
			return k, true
		}
	}
	return engine.Kitchen{}, false
}

func findCustomer(w *engine.World, id string) (engine.Customer, bool) {
	for _, c := range w.City.Customers {
		if c.ID == id {
			return c, true
		}
	}
	return engine.Customer{}, false
}

// botSpend buys upgrades and cars when affordable.
//
// Priority mirrors what a player does: open a new district (more work), then add
// a car (more throughput), then extend the depot. Keeping a reserve means the
// bot never bankrupts itself chasing an upgrade it cannot use.
//
// This exists because the harness previously reported "builds completed: 0"
// while holding $7000. That looked like a pacing result but was actually the
// bot never trying — a measurement bug masquerading as a design finding.
func botSpend(w *engine.World) {
	if w.RunOver || len(w.City.Depots) == 0 {
		return
	}
	economy := w.Economy()
	if economy != nil && simSellIdleCar(w) {
		return
	}
	reserve := 100 // Preserve the legacy, no-operating-cost harness reserve.
	tierReserve := 0
	if economy != nil {
		reserve = economy.MonthlyCostEstimate
		tierReserve = (3*reserve + 1) / 2
	}
	for _, tier := range w.Tiers() {
		if !tier.Applied && tier.Eligible && w.Ledger.Money-tier.LicensePrice >= tierReserve {
			_ = w.BuyTier()
			// The licence may change operating costs or the available classes.
			return
		}
	}
	depotID := w.City.Depots[0].ID
	canBuy := func(cc engine.CarClassInfo) bool {
		after := reserve
		if economy != nil {
			additional, ok := w.NewCarMonthlyCost(cc.Class)
			if !ok {
				return false
			}
			after += additional
		}
		return cc.Unlocked && w.Ledger.Money-cc.Price >= after
	}

	// Buy a car when the fleet is the bottleneck.
	//
	// The previous test was "open orders >= fleet capacity", which deadlocks:
	// the spawner caps the queue at a demand target, so a struggling fleet never
	// sees a queue big enough to justify growing, and orders expire forever. The
	// honest signals are different: orders are going unclaimed, or deliveries
	// that do happen are slow relative to the queue.
	// 2. Grow the fleet.
	//
	// Two separate decisions, in priority order:
	//
	//   a. CAPABILITY. If a class with a bigger hold is unlocked and the fleet
	//      does not own it yet, save for it. Expand to serve the smallest
	//      outstanding quantity the fleet cannot carry, rather than waiting
	//      for the largest job while affordable intermediate work expires.
	//
	//   b. THROUGHPUT. Otherwise buy the biggest affordable car. There is no
	//      yard-size cap: money is the only fleet limit.

	biggestOwned := 0
	for _, c := range w.Cars {
		if c.Class.Capacity > biggestOwned {
			biggestOwned = c.Class.Capacity
		}
	}

	// (a) Capability: the smallest unlocked class that can carry the work the
	// fleet currently cannot. Choosing the largest class instead makes the bot
	// save for a truck while 8-box jobs expire under a scooter; the smallest
	// sufficient step (van, then truck) is what a player does.
	needed := 0
	var neededOrder *engine.Order
	for _, o := range w.OpenOrders() {
		if o.State != engine.OrderPending || o.Expired(w.Tick) || !simBatchHead(w, o) {
			continue
		}
		carryable := false
		for _, c := range w.Cars {
			if c.Class.Capacity >= simOrderBoxes(w, o) &&
				(!w.Unlocked(engine.MechVehicleAccess) || simOrderViable(w, c, o)) {
				carryable = true
				break
			}
		}
		if !carryable && (needed == 0 || simOrderBoxes(w, o) < needed) {
			needed, neededOrder = simOrderBoxes(w, o), o
		}
	}
	var growth *engine.CarClassInfo
	catalog := w.CarClassCatalog()
	for i := range catalog {
		cc := catalog[i]
		if cc.Price <= 0 || !cc.Unlocked || economy != nil && needed == 0 {
			continue
		}
		if neededOrder == nil && cc.Capacity <= biggestOwned {
			continue
		}
		if needed > 0 && cc.Capacity < needed {
			continue
		}
		if neededOrder != nil && (economy != nil || w.Unlocked(engine.MechVehicleAccess)) && !simCatalogCanServe(w, cc, neededOrder) {
			continue
		}
		if growth == nil || cc.Capacity < growth.Capacity ||
			(cc.Capacity == growth.Capacity && cc.Price < growth.Price) {
			c := cc
			growth = &c
		}
	}
	if growth != nil {
		if !canBuy(*growth) {
			return // save for the smallest vehicle that can do the job
		}
		_, _ = w.BuyCar(growth.Class, depotID)
		return
	}

	// (b) Throughput: buy the biggest affordable car. Money is the only limit,
	// but there is no point owning more cars than the demand target can use.
	if len(w.Cars) >= w.TargetActive()+4 {
		return
	}
	// No point growing the fleet while the queue is quiet and nothing expires:
	// an idle car earns nothing.
	unclaimed := 0
	for _, o := range w.OpenOrders() {
		if o.State == engine.OrderPending {
			unclaimed++
		}
	}
	if economy != nil {
		if unclaimed == 0 {
			return
		}
		for _, c := range w.Cars {
			if !carBusy(w, c) {
				return // Charge/reposition an existing idle car before hiring.
			}
		}
	}
	strained := unclaimed > 0 || w.Ledger.ExpiredOrders > w.Ledger.Deliveries/3
	if !strained && w.ActiveOrderCount() < len(w.Cars) {
		return
	}

	best := -1
	bestCap := 0
	for i := range catalog {
		cc := catalog[i]
		if cc.Price <= 0 || !canBuy(cc) {
			continue
		}
		if cc.Capacity > bestCap {
			best, bestCap = i, cc.Capacity
		}
	}
	if best < 0 {
		return
	}
	_, _ = w.BuyCar(catalog[best].Class, depotID)
}

func simCatalogCanServe(w *engine.World, info engine.CarClassInfo, o *engine.Order) bool {
	class, ok := w.CarClass(info.Class)
	if !ok {
		return false
	}
	for _, depot := range w.City.Depots {
		probe := engine.Car{ClassName: info.Class, Class: class, Battery: class.MaxBattery, Pos: depot.Pos}
		if simOrderViable(w, &probe, o) {
			return true
		}
	}
	return false
}

func simSellIdleCar(w *engine.World) bool {
	day := w.BillingDayTicks()
	if day <= 0 || w.Tick < day || len(w.Cars) <= 1 {
		return false
	}
	for i := len(w.Cars) - 1; i >= 0; i-- {
		c := w.Cars[i]
		if carBusy(w, c) {
			continue
		}
		last := int64(0)
		for _, entry := range w.Ledger.Cash {
			if entry.CarID == c.ID && entry.Kind == engine.CashCarPurchase {
				last = max(last, entry.Tick)
			}
		}
		for _, o := range w.Orders {
			if o.AssignedCar != c.ID {
				continue
			}
			switch o.State {
			case engine.OrderDone:
				last = max(last, o.DeliveredTick)
			case engine.OrderDeclined:
				last = max(last, o.DeclinedTick)
			case engine.OrderExpired:
				last = max(last, o.DeadlineTick+1)
			case engine.OrderSpoiled:
				last = max(last, o.SpoilTick+1)
			}
		}
		if w.Tick-last < day {
			continue
		}
		if _, _, err := w.SellCar(c.ID); err == nil {
			return true
		}
	}
	return false
}

// fleetBreakdown reports the fleet by class, printed in the summary so a
// balance run shows whether the heavy quantity bands are even reachable.
func fleetBreakdown(w *engine.World) map[string]int {
	out := map[string]int{}
	for _, c := range w.Cars {
		out[c.ClassName]++
	}
	return out
}

// simOptions is the parsed form of the sim command line. It exists so the
// usage text and the validation are testable without running a simulation.
type simOptions struct {
	path  string
	ticks int
	every int
	seed  uint64

	report reportOptions
}

// newSimFlagSet binds opts to a FlagSet. Kept separate from cmdSim so a test can
// assert the usage text lists every flag that is actually parsed -- `-f` was
// silently undiscoverable while this was hand-rolled.
func newSimFlagSet(opts *simOptions) *flag.FlagSet {
	fs := flag.NewFlagSet("sim", flag.ContinueOnError)
	fs.StringVar(&opts.path, "f", opts.path, "path to city file")
	fs.IntVar(&opts.ticks, "ticks", opts.ticks, "number of ticks to simulate (must be > 0)")
	fs.IntVar(&opts.every, "every", opts.every, "print a stats row every N ticks (must be > 0)")
	fs.Uint64Var(&opts.seed, "seed", opts.seed, "RNG seed")
	opts.report.bind(fs)
	return fs
}

// validate rejects values that are not a harmless no-op.
//
// `-every 0` divided by zero in the tick loop, and `-ticks 0` printed a table
// without advancing anything. Both are rejected rather than clamped, so a
// recorded command that lost a digit fails loudly instead of producing
// evidence-shaped output.
func (o *simOptions) validate() error {
	if o.ticks <= 0 {
		return fmt.Errorf("-ticks must be > 0, got %d", o.ticks)
	}
	if o.every <= 0 {
		return fmt.Errorf("-every must be > 0, got %d", o.every)
	}
	return o.report.validate()
}
