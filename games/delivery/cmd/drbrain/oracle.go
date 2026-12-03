package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// cmdOracle is the teleport driver: the same engine, the same spawner, the same
// pay and reputation rules, the same charging rules, but no driving.
//
// It exists to answer a different question from `perfect`. perfect asks "how
// well does this policy drive?", and pays for the answer with traffic: every leg
// carries legSlack, a car that must wait waits, and a tile holds one car. oracle
// asks "how good could any policy be if route lengths were the only cost?", so
// it plans exactly as perfect does and then moves cars instantly along the plan.
//
// What it therefore bounds: anything whose route lengths are the real ones.
// What it deliberately drops: contention, head-on waits and charger queues. The
// answer is an upper bound, not an optimum — the order stream is coupled to play
// (eligibleCustomers filters on which sites currently have a live order and the
// draw indexes that list), so no offline exact solution exists.
//
// The teleport is not a state override. Travel is skipped, but the last step of
// every pickup and dropoff is a real move through the engine's own mover, so
// resolveTileInteractions fires the pickup/dropoff and completeOrder runs the
// real reward, reputation and cooldown code. Battery spent on skipped travel is
// deducted here, so charge stops still happen for the reason they happen in a
// real run, and charging itself is the engine's: a car parked on a charger is
// charged by the tick, at the tile's real rate, with its real bill.
func cmdOracle(args []string) int {
	opts := &simOptions{path: "maps/city.json", ticks: 3000, every: 200, seed: 0x5eed5eed}
	verbose := false
	fs := flag.NewFlagSet("oracle", flag.ContinueOnError)
	fs.StringVar(&opts.path, "f", opts.path, "path to city file")
	fs.IntVar(&opts.ticks, "ticks", opts.ticks, "number of ticks to simulate (must be > 0)")
	fs.IntVar(&opts.every, "every", opts.every, "print a stats row every N ticks (must be > 0)")
	fs.Uint64Var(&opts.seed, "seed", opts.seed, "RNG seed")
	opts.report.bind(fs)
	fs.BoolVar(&verbose, "v", false, "log assignments and purchases")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "oracle: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if err := opts.validate(); err != nil {
		fmt.Fprintf(os.Stderr, "oracle: %v\n", err)
		return 2
	}

	city, cfg, err := engine.CityFromFile(opts.path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	world, err := engine.NewWorldSeeded(city, cfg, opts.seed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	pl := newPilot(world, cfg, verbose)
	// The oracle removes contention, so charging for it would make the ceiling
	// pessimistically low rather than optimistically high.
	pl.tune.legSlack = 0
	ox := &oracle{pilot: pl, pending: map[string]engine.Position{}}

	table := opts.report.table()
	if table {
		fmt.Printf("oracle: %s, seed %#x, %d ticks, stats every %d\n\n", cfg.Name, opts.seed, opts.ticks, opts.every)
		fmt.Printf("%6s %5s %5s %6s %5s %7s %7s %7s %6s %4s %7s\n",
			"tick", "open", "tgt", "deliv", "late", "expired", "strand", "money", "rep", "cars", "slips")
	}
	rep := newReporter(world)
	for range opts.ticks {
		ox.step()
		ox.after(world.Advance())
		rep.observe()
		if table && world.Tick%int64(opts.every) == 0 {
			ox.row()
		}
	}
	if table {
		fmt.Println()
		ox.row()
		fmt.Println()
		ox.summary()
	}
	if opts.report.wantsJSON() {
		run := rep.run("oracle", cfg.Name, opts.seed, opts.ticks)
		if err := opts.report.emit(escalationReport{Runs: []runReport{run}}); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}

// oracle is the planning pilot plus the teleport clock. Embedding the pilot is
// deliberate: assignment, insertion, tour simulation, purchases and the expiry
// classifier are the same code as `perfect`, so a difference in the numbers is a
// difference in the model and not two implementations drifting apart.
type oracle struct {
	*pilot

	// pending is the first stop each car was moved next to this tick, so
	// after() can tell a step the engine accepted from one it refused.
	pending map[string]engine.Position

	// slips counts final steps the engine refused. In a contention-free model
	// this should be rare; a large number means the oracle is not modelling
	// something it thinks it is.
	slips int
}

// step is one oracle tick: plan from the true engine state, then skip travel.
func (ox *oracle) step() {
	pl := ox.pilot
	pl.dmCache = map[dmKey]*dmap{}
	pl.sync()
	pl.track()
	pl.maybeBuyCharger()

	for _, d := range pl.drivers {
		// Skipped travel still spends battery. A capped charge or a new
		// closure can leave no charger in reach; recover through the same
		// paid tow as perfect rather than abandoning the car and its work.
		car := d.car
		if car.State(pl.w.City) == engine.CarStranded ||
			(!pl.w.City.ChargingAt(car.Pos) && !pl.canReachCharger(car)) {
			if err := pl.w.Tow(car.ID); err == nil {
				d.route, d.stayUntil, d.commit = nil, 0, nil
			}
		}
		pl.prune(d)
	}
	// Tiers are bought with cash now (the council only forces them late), so a
	// ceiling that never buys one is stuck at tier 0 and bounds nothing.
	pl.manageEconomy()
	pl.rebalance()
	pl.assignPending()
	for pl.maybeBuy() {
		pl.sync()
		pl.assignPending()
	}
	pl.declinePending()
	pl.acceptContracts()

	ox.pending = map[string]engine.Position{}
	// The planner's conflict machinery is deliberately NOT used here: there is
	// no contention to resolve. A car that needs a charger keeps it across
	// ticks through d.commit, which is the only cross-tick plan state that
	// still matters without traffic.
	for _, d := range pl.drivers {
		ox.teleport(d)
	}
}

// teleport executes the first stop of the car's plan by moving it there.
//
// Only the first stop is executed per tick: the plan is re-expanded from the
// car's real state every tick, so a multi-stop route would be recomputed before
// it was reached. Executing one stop per tick is also what makes the battery
// deduction below exactly the plan's own cost.
func (ox *oracle) teleport(d *driver) {
	pl := ox.pilot
	car := d.car

	if c := d.commit; c != nil {
		reach := pl.dm(c.pos, car.Class).batt[pl.idx(car.Pos)]
		if car.Pos == c.pos && (car.Battery >= c.chargeTo || car.Full()) ||
			car.Pos != c.pos && (reach < 0 || reach > car.Battery) {
			d.commit = nil
		}
	}
	var stops []stop
	if d.commit != nil {
		stops = []stop{*d.commit}
	} else {
		var ok bool
		stops, _, ok = pl.expand(pl.startOf(car), d.base, false)
		if !ok && len(d.base) > 0 {
			if ch, found := pl.nearestCharger(car); found {
				stops = []stop{{kind: skCharge, pos: ch, chargeTo: car.Class.MaxBattery}}
			}
		}
	}
	if len(stops) == 0 {
		stops = pl.idleStops(d)
	}
	if len(stops) == 0 {
		return
	}
	head := stops[0]
	// Work behind a closed tile waits, as in perfect: the work that can be done
	// goes first.
	if head.kind == skPickup || head.kind == skDropoff {
		for _, s := range stops {
			if (s.kind == skPickup || s.kind == skDropoff) && pl.w.RouteWalkable(s.pos) {
				head = s
				break
			}
		}
	}
	// A capped charge may still be the first expanded stop at full battery.
	// Like the driving pilot, leave for the work instead of charging forever
	// for a reserve that this vehicle cannot hold.
	if head.kind == skCharge && car.Pos == head.pos &&
		(car.Battery >= head.chargeTo || car.Full()) {
		if len(d.base) == 0 {
			return
		}
		head = pl.firstWork(stops)
	}
	// Once a real arrival made a car eligible to collect preparing food, let
	// the engine finish that wait. Re-entering every tick burns battery and can
	// strand the courier before the kitchen releases its order.
	if head.kind == skPickup && car.Pos == head.pos &&
		car.WaitingAt != nil && *car.WaitingAt == head.pos && car.WaitingFor(head.order) {
		return
	}

	switch head.kind {
	case skCharge, skPark:
		ox.arrive(d, head.pos)
		if head.kind == skCharge {
			c := head
			d.commit = &c
		}
	case skPickup, skDropoff:
		ox.stepOnto(d, head.pos)
	}
}

// arrive puts the car on p, paying the battery of the leg it would have driven.
// The leg is priced with the same dmap the planner used, which is what makes a
// charge stop happen in the oracle for the same reason it happens in a real run.
func (ox *oracle) arrive(d *driver, p engine.Position) {
	car := d.car
	if car.Pos == p {
		return
	}
	dm := ox.dm(p, car.Class)
	cost := dm.batt[ox.idx(car.Pos)]
	if cost < 0 || cost > car.Battery {
		return
	}
	_ = ox.w.ClearMoves(car.ID)
	car.Battery -= cost
	car.Pos = p
}

// stepOnto performs the one real move that ends a leg: the car is placed on a
// neighbour of p and the step into p is queued, so the engine's own mover
// admits it and resolveTileInteractions fires the pickup or dropoff.
//
// The battery of the skipped route is deducted here, less the cost of the step
// the engine is about to charge, so a leg costs exactly what the plan said.
func (ox *oracle) stepOnto(d *driver, target engine.Position) {
	pl := ox.pilot
	car := d.car

	dm := pl.dm(target, car.Class)
	leg := dm.batt[pl.idx(car.Pos)]
	if leg < 0 {
		return
	}
	step := pl.w.City.WalkCost(target, car.Class)
	var nb engine.Position
	skipped := 0
	found := false
	for _, dir := range engine.AllDirections {
		n, ok := target.Neighbour(dir)
		if !ok || !pl.w.RouteWalkable(n) {
			continue
		}
		cost := leg - step
		if car.Pos == target {
			// Entry still needs a real final move. Pay for the skipped
			// departure too; standing on a kitchen is not a free pickup.
			cost = pl.w.City.WalkCost(n, car.Class)
		} else if cost < 0 || dm.batt[pl.idx(n)] != step {
			continue
		}
		if cost+step > car.Battery {
			continue
		}
		if !found || pl.w.HasRoom(n) {
			nb, skipped, found = n, cost, true
		}
		if pl.w.HasRoom(n) {
			break
		}
	}
	if !found {
		return
	}
	_ = ox.w.ClearMoves(car.ID)
	car.Battery -= skipped
	car.Pos = nb
	ox.pending[car.ID] = target
	ox.queueStep(car, nb, target)
}

// queueStep queues the single move from nb into target.
func (ox *oracle) queueStep(car *engine.Car, nb, target engine.Position) {
	for _, dir := range engine.AllDirections {
		if n, ok := nb.Neighbour(dir); ok && n == target {
			_ = ox.w.QueueMove(car.ID, dir)
			return
		}
	}
}

// after counts the steps the engine refused and drops a charge the car has
// finished, so the next tick plans fresh work.
//
// Refusals come from the cars, not the feed: a blocked event is reported once
// per streak, so counting rows would undercount a car refused for many
// consecutive ticks.
func (ox *oracle) after(_ []engine.Event) {
	blocked := 0
	for _, d := range ox.pilot.drivers {
		blocked += d.car.RejectedSteps
	}
	ox.pilot.blocked = blocked
	for id, want := range ox.pending {
		if car, ok := ox.w.Car(id); ok && car.Pos != want {
			ox.slips++
		}
	}
	for _, d := range ox.pilot.drivers {
		if c := d.commit; c != nil && d.car.Pos == c.pos && (d.car.Battery >= c.chargeTo || d.car.Full()) {
			d.commit = nil
		}
	}
}

// row and summary reuse the pilot's, with slips in place of the blocked count,
// so the two drivers print comparable tables.
func (ox *oracle) row() {
	w := ox.w
	stranded := 0
	for _, c := range w.Cars {
		if c.State(w.City) == engine.CarStranded {
			stranded++
		}
	}
	fmt.Printf("%6d %5d %5d %6d %5d %7d %7d %7d %6.2f %4d %7d\n",
		w.Tick, w.ActiveOrderCount(), w.TargetActive(), w.Ledger.Deliveries, w.Ledger.LateDeliveries,
		w.Ledger.ExpiredOrders, stranded, w.Ledger.Money, w.Ledger.Reputation, len(w.Cars), ox.slips)
}

func (ox *oracle) summary() {
	ox.pilot.summary()
	fmt.Printf("  slips             %d (final steps the engine refused)\n", ox.slips)
}
