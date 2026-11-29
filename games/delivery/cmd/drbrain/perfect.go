package main

import (
	"container/heap"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// cmdPerfect is the best-effort planner (`drbrain perfect`): the same engine and
// the same public API as the pacing harness in sim.go, but a driver that plans
// instead of reacting. It exists to answer "how good can a run get?", so the
// pacing numbers can be read against a ceiling rather than against themselves.
//
// What makes it different from the pacing bot, which keeps no state between
// ticks and therefore cannot commit to anything:
//
//   - Every car owns an ordered list of stops (pickups, dropoffs, charges) and a
//     committed route of future positions. Cars are not asked "where now?" every
//     tick; they follow a plan until it is done or the world rejects it.
//   - Routes are planned in space and time against every other car's committed
//     route, so two cars never want the same one-car tile at the same tick and a
//     head-on swap (which the engine refuses) is never planned. A car that must
//     wait is given a real wait, and a car in someone's way is given a way out.
//   - Orders are inserted into the cheapest position of the cheapest car's stop
//     list after simulating the whole tour: legs in ticks, battery in cost units
//     (a ground tile costs more than a road tile, which the step count does not
//     show), charge detours where the battery would otherwise strand the car,
//     hold space, and every order's deadline. An order no tour can serve in time
//     is left alone rather than assigned and abandoned.
//   - Idle cars park on the depot, which holds the whole fleet, instead of
//     sleeping in a one-lane street.
//
// It is still an online player: it sees an order when the engine raises it. So
// it is a ceiling for planning, not an oracle, and orders the world cannot be
// served by any affordable fleet in their window will still expire; the summary
// says which expiries those are.
func cmdPerfect(args []string) int {
	handBack := false
	opts := &simOptions{path: "maps/city.json", ticks: 3000, every: 200, seed: 0x5eed5eed}
	verbose := false
	fs := flag.NewFlagSet("perfect", flag.ContinueOnError)
	fs.StringVar(&opts.path, "f", opts.path, "path to city file")
	fs.IntVar(&opts.ticks, "ticks", opts.ticks, "number of ticks to simulate (must be > 0)")
	fs.IntVar(&opts.every, "every", opts.every, "print a stats row every N ticks (must be > 0)")
	fs.Uint64Var(&opts.seed, "seed", opts.seed, "RNG seed")
	opts.report.bind(fs)
	fs.BoolVar(&verbose, "v", false, "log purchases and assignments")
	fs.BoolVar(&handBack, "handback", false, "let cars hand back uncollected orders that would arrive late")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "perfect: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if err := opts.validate(); err != nil {
		fmt.Fprintf(os.Stderr, "perfect: %v\n", err)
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

	pl := newPilot(world, cfg, false)
	pl.tune.handBack = handBack
	table := opts.report.table()
	if table {
		fmt.Printf("perfect: %s, seed %#x, %d ticks, stats every %d\n\n", cfg.Name, opts.seed, opts.ticks, opts.every)
		fmt.Printf("%6s %5s %5s %6s %5s %7s %7s %7s %6s %4s %7s\n",
			"tick", "open", "tgt", "deliv", "late", "expired", "strand", "money", "rep", "cars", "blocked")
	}
	rep := newReporter(world)
	for range opts.ticks {
		pl.step()
		pl.after(world.Advance())
		rep.observe()
		if table && world.Tick%int64(opts.every) == 0 {
			pl.row()
		}
	}
	if table {
		fmt.Println()
		pl.row()
		fmt.Println()
		pl.summary()
	}
	if opts.report.wantsJSON() {
		run := rep.run("perfect", cfg.Name, opts.seed, opts.ticks)
		if err := opts.report.emit(escalationReport{Runs: []runReport{run}}); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}

// --- plan data ---------------------------------------------------------------

type P = engine.Position

const (
	// horizon is how many ticks ahead a route is planned. A leg that cannot be
	// planned inside it is retried next tick rather than planned loosely.
	horizon = 90
	// legSlack is the ticks added to every leg in tour estimates, for the
	// traffic the estimate does not see.
	legSlack = 2
	// hopelessTicks is how close to its deadline an unplaced pending order is
	// declined without waiting to age.
	hopelessTicks = 12
	// battMargin is the battery units kept beyond the route's own cost: the
	// shortest-time path is not always the cheapest in battery.
	battMargin = 2
	// evadeReserve is the battery a car keeps back when stepping out of the way.
	evadeReserve = 4
	// noCharger is the reserve demanded of a stop no charger can be reached from.
	noCharger = 1 << 20
	// fleetSlack is how many cars above the demand target the fleet may grow.
	fleetSlack = 3
	// surplusCash is the balance above which spare money buys a surplusClass car.
	surplusCash  = 3000
	surplusClass = "van"
	// slackCap is the deadline slack, in ticks, past which a tour is not
	// preferred any further for having more.
	slackCap = 6
	// handBackMargin is the ticks of slack below which a car hands back an
	// order it has not collected yet.
	handBackMargin = 2
	// needSlack is how far past fleetSlack a car bought for a specific order may go.
	needSlack = 3
	// cashReserve is held back from every purchase.
	cashReserve = 50
	// chargerEvery is how often (ticks) a charger purchase is considered, and
	// chargerCash the balance that must remain after it.
	chargerEvery = 20
	chargerCash  = 1500
	// chargerMinGain is the least total distance cut that justifies a charger.
	chargerMinGain = 40
)

type stopKind int

const (
	skPickup stopKind = iota
	skDropoff
	skCharge
	skPark
)

type stop struct {
	kind  stopKind
	pos   P
	order string
	// chargeTo is the battery a charge stop waits for.
	chargeTo int
	// reserve is the battery that must remain after arriving, so the car can
	// still reach a charger afterwards.
	reserve int
}

type driver struct {
	car *engine.Car
	// base is the work, in service order: pickups and dropoffs only. Everything
	// else (charges, parking) is derived from it and the car's present state.
	base []stop
	// route is the committed future: route[0] is where the car is next tick.
	// A wait repeats the current position.
	route []P
	// stayUntil is the last tick a charging car is expected to hold its tile.
	stayUntil int64
	// commit is a charge the car has decided on and is driving to or sitting on.
	// Deciding afresh every tick from the battery flickers: one unit gained on
	// the charger said "enough", the step off it cost the unit back and said
	// "charge", and the car shuttled between two tiles forever.
	lastWork int64
	commit   *stop
}

type spawnInfo struct {
	tick     int64
	boxes    int
	bestCap  int
	assigned bool
	// assignTick, predicted and car record the last assignment, so an expiry can
	// be compared with the arrival the planner promised.
	assignTick, predicted int64
	car                   string
}

type pilot struct {
	w       *engine.World
	cfg     *engine.CityConfig
	verbose bool
	// handBack lets a car return an order it has not collected to the queue (see
	// rebalance). Off by default: the engine re-quotes an order's deadline, and
	// only ever extends it, every time it is assigned, so handing back and
	// reassigning buys extra time and flatters the expiry count.
	handBack bool

	drivers []*driver
	byCar   map[string]*driver
	dmCache map[dmKey]*dmap
	// dmCells is the grid size the cached distance maps were built for. A tier
	// with a grow_grid effect enlarges City mid-run, and pl.idx() then addresses
	// the wider grid while the cached arrays still hold the old cell count: the
	// index runs past the end and the planner panics. Clearing the cache when the
	// dimensions change is what keeps the two in step.
	dmCells int

	// live is every order not yet terminal when track last ran, in creation
	// order. The world's order list only ever grows, so scanning it (or looking
	// an id up in it) made each tick cost proportional to the whole run so far
	// and long runs quadratic. registered is how much of that list live has
	// already ingested.
	live       []*engine.Order
	liveByID   map[string]*engine.Order
	registered int

	// tune is the searchable policy. It carries legSlack, which the oracle sets
	// to zero: the oracle removes contention from the model, so charging for it
	// would make its ceiling pessimistically low instead of optimistically high.
	tune tuning

	kitchens      map[string]P
	customers     map[string]P
	economy       *engine.EconomyStatus
	shocks        []engine.Disruption
	contractMonth int

	blocked  int
	replans  int
	bought   int
	seen     map[string]*spawnInfo
	expiries map[string]int
	counted  map[string]bool
}

func newPilot(w *engine.World, cfg *engine.CityConfig, verbose bool) *pilot {
	return newPilotWith(w, cfg, verbose, defaultTuning())
}

func newPilotWith(w *engine.World, cfg *engine.CityConfig, verbose bool, t tuning) *pilot {
	return &pilot{
		w: w, cfg: cfg, verbose: verbose, tune: t,
		byCar:    map[string]*driver{},
		seen:     map[string]*spawnInfo{},
		expiries: map[string]int{},
		counted:  map[string]bool{},
		liveByID: map[string]*engine.Order{},
	}
}

// cols and rows are the live grid size: growth can enlarge the city between
// steps, and every per-tile array is rebuilt each step from these.
func (pl *pilot) cols() int { return pl.w.City.Width }
func (pl *pilot) rows() int { return pl.w.City.Height }

func (pl *pilot) idx(p P) int { return p.Y*pl.cols() + p.X }

func (pl *pilot) inGrid(p P) bool { return pl.w.City.InBounds(p) }

func (pl *pilot) logf(format string, args ...any) {
	if pl.verbose {
		fmt.Printf("  t%-5d %s\n", pl.w.Tick, fmt.Sprintf(format, args...))
	}
}

// --- distances ---------------------------------------------------------------

type dmKey struct {
	target                 P
	step                   int
	lane, ignoresClosures  bool
	terrain, peakDistricts string
}

// dmap holds, for every tile, the distance to one target: steps is the fewest
// ticks, batt the fewest battery units (the two paths can differ, because a
// ground tile costs extra battery but no extra time). -1 is unreachable.
type dmap struct{ steps, batt []int }

type dist struct{ c, i int }
type distHeap []dist

func (h distHeap) Len() int           { return len(h) }
func (h distHeap) Less(i, j int) bool { return h[i].c < h[j].c }
func (h distHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *distHeap) Push(x any)        { *h = append(*h, x.(dist)) }
func (h *distHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

func (pl *pilot) dm(target P, class engine.CarClassConfig) *dmap {
	// A grid that grew since the cache was filled invalidates every entry: the
	// maps are indexed by a row-major offset computed from the CURRENT width, so
	// the old arrays are both the wrong stride and too short.
	if cells := pl.cols() * pl.rows(); cells != pl.dmCells {
		clear(pl.dmCache)
		pl.dmCells = cells
	}
	key := dmKey{target: target, step: class.StepCost, lane: class.LaneAccess,
		ignoresClosures: class.IgnoresClosures, terrain: strings.Join(class.RestrictedTerrain, "\x00"),
		peakDistricts: strings.Join(class.PeakBannedDistricts, "\x00")}
	if m, ok := pl.dmCache[key]; ok {
		return m
	}
	if pl.dmCache == nil {
		pl.dmCache = map[dmKey]*dmap{}
	}
	cells := pl.cols() * pl.rows()
	m := &dmap{steps: make([]int, cells), batt: make([]int, cells)}
	for i := range m.steps {
		m.steps[i], m.batt[i] = -1, -1
	}
	pl.dmCache[key] = m
	if !pl.inGrid(target) {
		return m
	}
	// Reverse edges charge entry into the settled tile, not into its
	// predecessor. An inaccessible tile can be a starting point (a closure or
	// peak restriction may begin under a car), but can never be traversed.
	probe := &engine.Car{Class: class}
	queue := []P{target}
	m.steps[pl.idx(target)] = 0
	for head := 0; head < len(queue); head++ {
		v := queue[head]
		if _, open := pl.w.RouteStepCost(probe, v); !open {
			continue
		}
		for _, dir := range engine.AllDirections {
			nb, ok := v.Neighbour(dir)
			if !ok || !pl.inGrid(nb) || !pl.w.City.Walkable(nb) || m.steps[pl.idx(nb)] >= 0 {
				continue
			}
			m.steps[pl.idx(nb)] = m.steps[pl.idx(v)] + 1
			queue = append(queue, nb)
		}
	}
	m.batt[pl.idx(target)] = 0
	h := &distHeap{{0, pl.idx(target)}}
	for h.Len() > 0 {
		it := heap.Pop(h).(dist)
		if it.c != m.batt[it.i] {
			continue
		}
		v := P{X: it.i % pl.cols(), Y: it.i / pl.cols()}
		enter, open := pl.w.RouteStepCost(probe, v)
		if !open {
			continue
		}
		for _, dir := range engine.AllDirections {
			nb, ok := v.Neighbour(dir)
			if !ok || !pl.inGrid(nb) || !pl.w.City.Walkable(nb) {
				continue
			}
			at, cost := pl.idx(nb), it.c+enter
			if m.batt[at] < 0 || cost < m.batt[at] {
				m.batt[at] = cost
				heap.Push(h, dist{cost, at})
			}
		}
	}
	return m
}

// chargeTiles are the depots and chargers a car can recharge on.
func (pl *pilot) chargeTiles() []P {
	var out []P
	for _, d := range pl.w.City.Depots {
		out = append(out, d.Pos)
	}
	for _, c := range pl.w.City.Chargers {
		out = append(out, c.Pos)
	}
	return out
}

func (pl *pilot) rateAt(p P) int {
	if rate := pl.w.ChargingRateAt(p); rate > 0 {
		return rate
	}
	for _, d := range pl.w.City.Depots {
		if d.Pos == p {
			return max(pl.w.City.Charging.DepotRate, 1)
		}
	}
	for _, c := range pl.w.City.Chargers {
		if c.Pos == p {
			return max(c.Rate, 1)
		}
	}
	return 1
}

// Preparation and announced strikes are fixed promises, not travel slack.
func (pl *pilot) pickupReady(o *engine.Order, arrival int64) int64 {
	ready := max(arrival, o.ReadyTick)
	for {
		next := ready
		for _, d := range pl.shocks {
			if d.Kind == engine.DisruptionStrike && d.KitchenID == o.KitchenID && d.ActiveAt(ready) {
				next = max(next, d.EndTick)
			}
		}
		if next == ready {
			return ready
		}
		ready = next
	}
}

func (pl *pilot) chargeDelay(p P, arrival int64, ticks int) int {
	if ticks == 0 {
		return 0
	}
	start := arrival
	for {
		next := start
		for _, d := range pl.shocks {
			if d.Kind != engine.DisruptionOutage || start+int64(ticks) < d.StartTick || start >= d.EndTick {
				continue
			}
			for _, tile := range d.Tiles {
				if tile == p {
					next = max(next, d.EndTick)
					break
				}
			}
		}
		if next == start {
			return int(start - arrival)
		}
		start = next
	}
}

func (pl *pilot) isDepot(p P) bool {
	for _, d := range pl.w.City.Depots {
		if d.Pos == p {
			return true
		}
	}
	return false
}

// reserveAt is the battery a car needs left on arrival at p to still reach a
// charger: nothing on a charging tile, noCharger when none can be reached.
func (pl *pilot) reserveAt(class engine.CarClassConfig, p P) int {
	if pl.w.City.ChargingAt(p) {
		return 0
	}
	// A tile outside the grid has no reserve to quote, and indexing the distance
	// map with it panics. A tier that grows the grid can hand the planner a stop
	// built against the old bounds within the same tick, so this is a guard, not
	// a defensive habit: without it a grow_grid tier crashes the perfect driver.
	if !pl.inGrid(p) {
		return noCharger
	}
	best := noCharger
	for _, ch := range pl.chargeTiles() {
		if !pl.inGrid(ch) {
			continue
		}
		if b := pl.dm(ch, class).batt[pl.idx(p)]; b >= 0 && b+pl.tune.battMargin < best {
			best = b + pl.tune.battMargin
		}
	}
	return best
}

// --- tour simulation ---------------------------------------------------------

type simStart struct {
	pos     P
	t       int64
	batt    int
	maxBatt int
	class   engine.CarClassConfig
}

func ceilDiv(a, b int) int {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// expand turns the work list into a runnable list by inserting a charge before
// any leg the battery cannot cover with its reserve, and returns each work stop's
// arrival tick. strict refuses a tour that needs more than one full battery for a
// leg; the runtime caller is not strict, because the order is already committed
// and the best it can do is charge as far as the battery allows.
func (pl *pilot) expand(st simStart, base []stop, strict bool) (out []stop, eta []int64, ok bool) {
	out, _, _, eta, ok = pl.expandTimed(st, base, strict)
	return out, eta, ok
}

// expandTimed is expand plus the scheduling detail the teleport driver needs:
// the arrival tick of EVERY stop in out (charge and park stops included, which
// eta deliberately omits) and how many ticks each charge stop was planned to
// spend charging.
//
// It is one function rather than two so a tour is never simulated by two
// slightly different pieces of arithmetic: the oracle's arrival times and the
// planner's feasibility test must be the same numbers, or comparing them
// measures the difference between two models instead of two policies.
func (pl *pilot) expandTimed(st simStart, base []stop, strict bool) (out []stop, arrive, chargeTicks []int64, eta []int64, ok bool) {
	cur, t, batt := st.pos, st.t, st.batt
	eta = make([]int64, len(base))
	for i, s := range base {
		// A stop outside the grid cannot be planned to: its distance row does not
		// exist. This happens when a grow_grid tier changes the map between the
		// stop list being built and the tour being simulated.
		if !pl.inGrid(s.pos) || !pl.inGrid(cur) {
			return nil, nil, nil, nil, false
		}
		res := pl.reserveAt(st.class, s.pos)
		d := pl.dm(s.pos, st.class)
		steps, need := d.steps[pl.idx(cur)], d.batt[pl.idx(cur)]
		if steps < 0 {
			return nil, nil, nil, nil, false
		}
		if s.kind == skPickup && cur == s.pos {
			// Pickups fire on entering the tile, so a car already standing on the
			// kitchen steps off and back: two ticks and two steps of battery. The
			// zero-distance estimate left such a car stuck with a route its
			// reserve budget could not pay for.
			steps = max(steps, 2)
			probe := &engine.Car{Class: st.class}
			for _, dir := range engine.AllDirections {
				nb, valid := cur.Neighbour(dir)
				if !valid {
					continue
				}
				a, outOK := pl.w.RouteStepCost(probe, nb)
				b, inOK := pl.w.RouteStepCost(probe, cur)
				if outOK && inOK {
					need = max(need, a+b)
					break
				}
			}
		}
		if need+res > batt {
			bestTotal := -1
			var bestStop stop
			var bestSteps, bestTicks, bestScore int
			bestCapped := false
			for _, ch := range pl.chargeTiles() {
				dc := pl.dm(ch, st.class)
				a, sa := dc.batt[pl.idx(cur)], dc.steps[pl.idx(cur)]
				if a < 0 || sa < 0 || a > batt {
					continue
				}
				need2, steps2 := d.batt[pl.idx(ch)], d.steps[pl.idx(ch)]
				if need2 < 0 || steps2 < 0 {
					continue
				}
				target := need2 + res
				// capped: even a full battery on this charger cannot cover the rest
				// (with its reserve), so the car would only be charging to full to
				// set off short. Such a charger is a fallback, never a first choice:
				// charging to full at a charger already 55 steps from the address
				// froze a car whose route the reserve budget could not pay for.
				capped := target > st.maxBatt
				if capped {
					if strict {
						continue
					}
					target = st.maxBatt
				}
				have := batt - a
				ticks := 0
				if target > have {
					ticks = ceilDiv(target-have, pl.rateAt(ch))
				} else {
					target = have
				}
				ticks += pl.chargeDelay(ch, t+int64(sa), ticks)
				total := sa + ticks + steps2
				score := total
				if capped {
					// Among the unable, get as near the address as one battery allows.
					score = need2*1000 + total
				}
				if bestTotal < 0 || (bestCapped && !capped) ||
					(capped == bestCapped && (score < bestScore || (score == bestScore && pl.isDepot(ch)))) {
					bestTotal, bestScore, bestCapped = total, score, capped
					bestStop = stop{kind: skCharge, pos: ch, chargeTo: target}
					bestSteps, bestTicks = sa, ticks
				}
			}
			if bestTotal < 0 {
				return nil, nil, nil, nil, false
			}
			// The charger is reached after bestSteps ticks; the charging itself
			// happens on top of that and belongs to no destination of its own.
			out = append(out, bestStop)
			arrive = append(arrive, t+int64(bestSteps))
			chargeTicks = append(chargeTicks, int64(bestTicks))
			t += int64(bestSteps + bestTicks)
			batt = bestStop.chargeTo
			cur = bestStop.pos
			steps, need = d.steps[pl.idx(cur)], d.batt[pl.idx(cur)]
		}
		t += int64(steps) + pl.tune.legSlack
		if s.kind == skPickup {
			if o, found := pl.order(s.order); found {
				t = pl.pickupReady(o, t)
			}
		}
		batt -= need
		cur = s.pos
		eta[i] = t
		s.reserve = res
		out = append(out, s)
		arrive = append(arrive, t)
		chargeTicks = append(chargeTicks, 0)
	}
	return out, arrive, chargeTicks, eta, true
}

func (pl *pilot) deadlineAfterAssign(o *engine.Order, carPos P) int64 {
	deadline, _ := pl.w.AssignmentDeadline(o, carPos)
	return deadline
}

func (pl *pilot) startOf(car *engine.Car) simStart {
	return simStart{pos: car.Pos, t: pl.w.Tick, batt: car.Battery, maxBatt: car.Class.MaxBattery, class: car.Class}
}

// tourOK simulates base from the car's present state and reports whether every
// dropoff lands by its deadline and the hold never overflows. extra supplies the
// deadline of an order whose assignment would extend it.
func (pl *pilot) tourOK(car *engine.Car, base []stop, extra map[string]int64) (score, newETA, slack int64, ok bool) {
	load := car.Load()
	cold := ""
	for _, id := range car.Cargo {
		if o, found := pl.order(id); found && o.EffectiveKind() == engine.KindCold {
			cold = id
		}
	}
	for _, s := range base {
		o, found := pl.order(s.order)
		if !found {
			return 0, 0, 0, false
		}
		if cold != "" && (s.kind != skDropoff || s.order != cold) {
			return 0, 0, 0, false
		}
		switch s.kind {
		case skPickup:
			if o.EffectiveKind() == engine.KindCold {
				if load > 0 {
					return 0, 0, 0, false
				}
				cold = o.ID
			}
			load += o.Boxes()
			if load > car.Class.Capacity {
				return 0, 0, 0, false
			}
		case skDropoff:
			load -= o.Boxes()
			if cold == o.ID {
				cold = ""
			}
		}
	}
	_, eta, ok := pl.expand(pl.startOf(car), base, true)
	if !ok {
		return 0, 0, 0, false
	}
	slack = 1 << 40
	picked := make(map[string]int64)
	for i, s := range base {
		if s.kind == skPickup {
			picked[s.order] = eta[i]
			continue
		}
		if s.kind != skDropoff {
			continue
		}
		o, _ := pl.order(s.order)
		dl := o.DeadlineTick
		if v, has := extra[s.order]; has {
			dl = v
		}
		if o.EffectiveKind() == engine.KindCold {
			spoil := o.SpoilTick
			if pickup, found := picked[o.ID]; found {
				spoil = pickup + int64(pl.cfg.OrderKinds[engine.KindCold].MaxCargoTicks)
			}
			dl = min(dl, spoil)
		}
		if eta[i] > dl {
			return 0, 0, 0, false
		}
		score += eta[i]
		slack = min(slack, dl-eta[i])
		if _, has := extra[s.order]; has {
			newETA = eta[i]
		}
	}
	return score, newETA, slack, true
}

// --- assignment --------------------------------------------------------------

func (pl *pilot) reservedBoxes(car *engine.Car) int {
	pl.ingest()
	n := 0
	for _, o := range pl.live {
		if o.State == engine.OrderAssigned && o.AssignedCar == car.ID {
			n += o.Boxes()
		}
	}
	return n
}

// ingest adds orders raised since the last call to live.
func (pl *pilot) ingest() {
	all := pl.w.Orders
	for _, o := range all[pl.registered:] {
		pl.live = append(pl.live, o)
		pl.liveByID[o.ID] = o
	}
	pl.registered = len(all)
}

// order is World.Order without the scan: open orders come from the index, and
// only a finished one falls back to the full list.
func (pl *pilot) order(id string) (*engine.Order, bool) {
	pl.ingest()
	if o, ok := pl.liveByID[id]; ok {
		return o, true
	}
	return pl.w.Order(id)
}

// openOrders is World.OpenOrders over live.
func (pl *pilot) openOrders() []*engine.Order {
	pl.ingest()
	var out []*engine.Order
	for _, o := range pl.live {
		if !o.State.Terminal() {
			out = append(out, o)
		}
	}
	return out
}

// insertion finds the cheapest valid position for o's pickup and dropoff in d's
// work list.
func (pl *pilot) insertion(d *driver, o *engine.Order, deadline int64) (base []stop, score, eta, slack int64, ok bool) {
	if o.BatchID != "" {
		return pl.batchInsertion(d, o)
	}
	k, kok := pl.kitchens[o.KitchenID]
	c, cok := pl.customers[o.CustomerID]
	// A kitchen or address closed for street works cannot be entered, so the
	// order cannot be served until the works end, far past its deadline.
	_, kitchenOpen := pl.w.RouteStepCost(d.car, k)
	_, customerOpen := pl.w.RouteStepCost(d.car, c)
	if !kok || !cok || !kitchenOpen || !customerOpen {
		return nil, 0, 0, 0, false
	}
	pk := stop{kind: skPickup, pos: k, order: o.ID}
	dr := stop{kind: skDropoff, pos: c, order: o.ID}
	extra := map[string]int64{o.ID: deadline}
	n := len(d.base)
	best := int64(-1)
	for i := 0; i <= n; i++ {
		for j := i; j <= n; j++ {
			if o.EffectiveKind() == engine.KindCold && i != j {
				continue
			}
			cand := make([]stop, 0, n+2)
			cand = append(cand, d.base[:i]...)
			cand = append(cand, pk)
			cand = append(cand, d.base[i:j]...)
			cand = append(cand, dr)
			cand = append(cand, d.base[j:]...)
			sc, e, sl, good := pl.tourOK(d.car, cand, extra)
			if !good {
				continue
			}
			// Prefer the tour that leaves the least-slack order the most room (up
			// to slackCap, past which more room buys nothing), then the one that
			// finishes soonest.
			sl = min(sl, pl.tune.slackCap)
			if best < 0 || sl > slack || (sl == slack && sc < best) {
				best, base, score, eta, slack = sc, cand, sc, e, sl
			}
		}
	}
	return base, score, eta, slack, best >= 0
}

// assignPending gives every pending order to the car whose tour finishes it
// soonest, when some tour can meet its deadline.
func (pl *pilot) assignPending() {
	var pending []*engine.Order
	for _, o := range pl.openOrders() {
		if o.State == engine.OrderPending {
			pending = append(pending, o)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		a, b := pl.orderPriority(pending[i]), pl.orderPriority(pending[j])
		if a != b {
			return a < b
		}
		return pending[i].ID < pending[j].ID
	})
	for _, o := range pending {
		if o.State == engine.OrderPending && pl.worthServing(o) {
			pl.tryAssign(o)
		}
	}
}

func (pl *pilot) tryAssign(o *engine.Order) bool {
	if o.State != engine.OrderPending || !pl.worthServing(o) {
		return false
	}
	var bestD *driver
	var bestBase []stop
	var bestETA, bestScore, bestSlack int64 = -1, 0, 0
	for _, d := range pl.drivers {
		car := d.car
		if car.State(pl.w.City) == engine.CarStranded {
			continue
		}
		if car.FreeBoxes() < pl.reservedBoxes(car)+pl.groupBoxes(o) {
			continue
		}
		dl := pl.deadlineAfterAssign(o, car.Pos)
		if s := pl.seen[o.ID]; s != nil && s.assigned {
			// A handed-back order keeps the deadline it has. The engine re-quotes
			// a deadline on every assignment and only ever extends it, so counting
			// that would let an order be handed back and taken again, each lap
			// buying more time, until it never expires. Reassignment must be
			// justified by a car that meets the deadline the order already has.
			dl = o.DeadlineTick
		}
		base, score, eta, slack, ok := pl.insertion(d, o, dl)
		if !ok {
			continue
		}
		if bestETA < 0 || slack > bestSlack || (slack == bestSlack && (eta < bestETA || (eta == bestETA && score < bestScore))) {
			bestD, bestBase, bestETA, bestScore, bestSlack = d, base, eta, score, slack
		}
	}
	if bestD == nil {
		return false
	}
	if err := pl.w.AssignOrder(o.ID, bestD.car.ID); err != nil {
		pl.logf("assign %s -> %s refused: %v", o.ID, bestD.car.ID, err)
		return false
	}
	bestD.base = bestBase
	bestD.route = nil
	bestD.stayUntil = 0
	// A charge decided for the old tour no longer fits the new one: the tour was
	// simulated from where the car is now, and a car driving 25 tiles west to
	// charge before a pickup 13 tiles east of it would promise 27 ticks and take
	// 60. A car already standing on its charger keeps it; the new tour decides.
	if c := bestD.commit; c != nil && bestD.car.Pos != c.pos {
		bestD.commit = nil
	}
	if s := pl.seen[o.ID]; s != nil {
		s.assigned = true
		s.assignTick, s.predicted, s.car = pl.w.Tick, bestETA, bestD.car.ID
	}
	if o.BatchID != "" {
		_, arrivals, expanded := pl.expand(pl.startOf(bestD.car), bestBase, true)
		if expanded {
			for i, s := range bestBase {
				member, found := pl.order(s.order)
				if !found || s.kind != skDropoff || member.BatchID != o.BatchID {
					continue
				}
				if info := pl.seen[member.ID]; info != nil {
					info.assigned = true
					info.assignTick, info.predicted, info.car = pl.w.Tick, arrivals[i], bestD.car.ID
				}
			}
		}
	}
	pl.logf("assign %s (%d boxes, dl %d) -> %s eta %d", o.ID, o.Boxes(), o.DeadlineTick, bestD.car.ID, bestETA)
	return true
}

// --- purchasing --------------------------------------------------------------

// maybeBuy buys the cheapest car that fits an order no existing car can serve
// in time, when a fresh car from the depot could. One purchase per tick.
func (pl *pilot) maybeBuy() bool {
	if len(pl.w.Cars) >= pl.w.TargetActive()+pl.tune.fleetSlack+pl.tune.needSlack || len(pl.w.City.Depots) == 0 {
		return false
	}
	var pending []*engine.Order
	for _, o := range pl.openOrders() {
		if o.State == engine.OrderPending {
			pending = append(pending, o)
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].DeadlineTick < pending[j].DeadlineTick })
	depot := pl.w.City.Depots[0]
	for _, o := range pending {
		// A fresh car starts at the depot with a full battery. Try the order on
		// one before paying for it: the purchase must be what makes it servable.
		for _, cc := range pl.w.CarClassCatalog() {
			if !cc.Unlocked || cc.Capacity < pl.groupBoxes(o) || !pl.affordCar(cc.Class, cc.Price) || !pl.worthServing(o) {
				continue
			}
			class := pl.cfg.CarClasses[cc.Class]
			probe, err := engine.NewCar("probe", "probe", cc.Class, depot.Pos, map[string]engine.CarClassConfig{cc.Class: class})
			if err != nil {
				continue
			}
			if _, _, _, _, ok := pl.insertion(&driver{car: probe}, o, pl.deadlineAfterAssign(o, depot.Pos)); !ok {
				continue
			}
			// A lease is the fallback only when the cash genuinely cannot buy
			// the car: the deposit buys the capacity now, at a monthly cost and
			// with nothing to sell. It must not fire merely because buying would
			// eat into the reserve — a leased car cannot be liquidated later, so
			// leasing on a thin margin left the planner with a fleet it could
			// never shed, competing for one-car tiles and missing deadlines.
			if pl.w.Ledger.Money < cc.Price && pl.leaseInsteadOfBuy(cc.Class, cc.Price, depot) {
				return true
			}
			if _, err := pl.w.BuyCar(cc.Class, depot.ID); err != nil {
				continue
			}
			pl.bought++
			pl.logf("buy %s ($%d) for %s (%d boxes), money now $%d", cc.Class, cc.Price, o.ID, o.Boxes(), pl.w.Ledger.Money)
			return true
		}
	}
	return pl.buySurplus(depot)
}

// buySurplus spends idle money on capacity. Cash piles up past anything the
// planner can use ($100k by the end of a run), and a car that is free when an
// order lands is the one thing that beats a tight deadline.
func (pl *pilot) buySurplus(depot engine.Depot) bool {
	if pl.w.Economy() != nil {
		busy := 0
		for _, d := range pl.drivers {
			if len(d.base) > 0 {
				busy++
			}
		}
		if busy < len(pl.drivers) {
			return false
		}
	}
	if pl.w.Ledger.Money < pl.tune.surplusCash || len(pl.w.Cars) >= pl.w.TargetActive()+pl.tune.fleetSlack {
		return false
	}
	for _, cc := range pl.w.CarClassCatalog() {
		if cc.Class != pl.tune.surplusClass || !cc.Unlocked || !pl.affordCar(cc.Class, cc.Price) {
			continue
		}
		if _, err := pl.w.BuyCar(cc.Class, depot.ID); err != nil {
			return false
		}
		pl.bought++
		pl.logf("buy %s ($%d) with spare cash, money now $%d", cc.Class, cc.Price, pl.w.Ledger.Money)
		return true
	}
	return false
}

// --- the tick ----------------------------------------------------------------

func (pl *pilot) sync() {
	pl.economy = pl.w.Economy()
	pl.shocks = append(pl.w.ActiveDisruptions(), pl.w.Forecast()...)
	alive := pl.drivers[:0]
	for _, d := range pl.drivers {
		if _, found := pl.w.Car(d.car.ID); found {
			alive = append(alive, d)
		} else {
			delete(pl.byCar, d.car.ID)
		}
	}
	pl.drivers = alive
	for _, c := range pl.w.Cars {
		if pl.byCar[c.ID] == nil {
			d := &driver{car: c}
			pl.byCar[c.ID] = d
			pl.drivers = append(pl.drivers, d)
		}
	}
	// Kitchens and customers can be added by growth, so refresh every tick.
	pl.kitchens = map[string]P{}
	for _, k := range pl.w.City.Kitchens {
		pl.kitchens[k.ID] = k.Pos
	}
	pl.customers = map[string]P{}
	for _, cu := range pl.w.City.Customers {
		pl.customers[cu.ID] = cu.Pos
	}
}

// prune drops work whose order is no longer this car's to do.
func (pl *pilot) prune(d *driver) {
	kept := d.base[:0]
	for _, s := range d.base {
		o, ok := pl.order(s.order)
		if !ok || o.State.Terminal() || o.AssignedCar != d.car.ID {
			continue
		}
		if s.kind == skPickup && o.State != engine.OrderAssigned {
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) != len(d.base) {
		d.route = nil
		d.stayUntil = 0
	}
	d.base = kept
}

func (pl *pilot) step() {
	// Reset per tick, and re-size the maps for the current grid: a tier may have
	// grown it since the last tick.
	pl.dmCache = map[dmKey]*dmap{}
	pl.dmCells = pl.cols() * pl.rows()
	pl.sync()
	pl.track()
	pl.maybeBuyCharger()

	for _, d := range pl.drivers {
		// A car that cannot reach any charger on what it has left is already
		// lost, and a car waiting forever for a charger it cannot reach blocks
		// the lane it sits in. The tow fee is small next to a stranded fleet.
		if d.car.State(pl.w.City) == engine.CarStranded ||
			(!pl.w.City.ChargingAt(d.car.Pos) && !pl.canReachCharger(d.car)) {
			at, bat := d.car.Pos, d.car.Battery
			if err := pl.w.Tow(d.car.ID); err == nil {
				pl.logf("tow %s from %v with battery %d (stranded %v, closures %d)", d.car.ID, at, bat,
					bat <= 0, len(pl.w.ActiveClosures()))
			}
			d.route, d.stayUntil, d.commit = nil, 0, nil
		}
		pl.prune(d)
	}
	pl.manageEconomy()
	pl.manageDecisions()
	pl.fitMods()
	pl.gigTheIdle()

	pl.rebalance()
	pl.assignPending()
	for pl.maybeBuy() {
		pl.sync()
		pl.assignPending()
	}
	pl.declinePending()
	pl.acceptContracts()

	// Plan in priority order: the car with the nearest deadline first, so a
	// later planner has to work around it and not the other way round.
	order := append([]*driver(nil), pl.drivers...)
	sort.SliceStable(order, func(i, j int) bool { return pl.urgency(order[i]) < pl.urgency(order[j]) })
	settled := map[*driver]bool{}
	for _, d := range order {
		if len(d.route) > 0 {
			next := d.route[0]
			cost, open := pl.w.RouteStepCost(d.car, next)
			if next != d.car.Pos && (!open || cost > d.car.Battery) {
				d.route = nil
			}
		}
		if len(d.route) > 0 || pl.charging(d) {
			settled[d] = true
		}
	}
	for _, d := range order {
		if len(d.route) == 0 && !pl.charging(d) {
			pl.plan(d, settled)
			settled[d] = true
		}
	}
	pl.resolveConflicts(order, settled)
	pl.unstick(order, settled)
	// Unsticking can change intents too; reconcile the final proposals, not
	// just the routes that existed before the blocker was asked to move.
	pl.resolveConflicts(order, settled)

	for _, d := range pl.drivers {
		if len(d.route) == 0 {
			continue
		}
		next := d.route[0]
		if next == d.car.Pos {
			continue
		}
		for _, dir := range engine.AllDirections {
			if nb, ok := d.car.Pos.Neighbour(dir); ok && nb == next {
				_ = pl.w.QueueMove(d.car.ID, dir)
				break
			}
		}
	}
}

func (pl *pilot) urgency(d *driver) int64 {
	best := int64(1 << 40)
	for _, s := range d.base {
		if o, ok := pl.order(s.order); ok {
			best = min(best, pl.orderPriority(o))
		}
	}
	return best
}

// after checks the planned moves against what the engine did.
//
// Refusals are read from the cars rather than from the feed: a blocked event is
// reported once per streak, so counting rows would undercount a car refused for
// many consecutive ticks.
func (pl *pilot) after(_ []engine.Event) {
	blocked := 0
	for _, d := range pl.drivers {
		blocked += d.car.RejectedSteps
	}
	pl.blocked = blocked
	for _, d := range pl.drivers {
		if len(d.route) == 0 {
			continue
		}
		want := d.route[0]
		d.route = d.route[1:]
		if d.car.Pos != want {
			pl.replans++
			d.route = nil
		}
	}
}

// plan gives a car whose route ran out its next leg.
func (pl *pilot) plan(d *driver, settled map[*driver]bool) {
	car := d.car
	pl.precharge(d)
	if c := d.commit; c != nil {
		reach := pl.dm(c.pos, car.Class).batt[pl.idx(car.Pos)]
		switch {
		case car.Pos == c.pos && (car.Battery >= c.chargeTo || car.Full()):
			d.commit = nil
		case car.Pos != c.pos && (reach < 0 || reach > car.Battery):
			// The charger it chose is out of reach on what is left (the route
			// cost more than the estimate): choose again.
			d.commit = nil
		}
	}
	var stops []stop
	if d.commit != nil {
		stops = []stop{*d.commit}
	} else {
		var ok bool
		stops, _, ok = pl.expand(pl.startOf(car), d.base, false)
		if !ok {
			// A leg no charger can serve: charge fully, then try again.
			stops = nil
			if len(d.base) > 0 {
				if ch, found := pl.nearestCharger(car); found {
					stops = []stop{{kind: skCharge, pos: ch, chargeTo: car.Class.MaxBattery}}
				}
			}
		}
		if len(stops) > 0 && stops[0].kind == skCharge {
			c := stops[0]
			d.commit = &c
		}
	}
	if len(stops) == 0 {
		stops = pl.idleStops(d)
		if len(stops) == 0 {
			d.stayUntil = 0
			return
		}
	}
	head := stops[0]
	// Work behind a closed tile waits; the work that can be done goes first. A
	// carried order used to sit behind a pickup at a kitchen under repair for
	// its whole deadline.
	if head.kind == skPickup || head.kind == skDropoff {
		for _, s := range stops {
			_, open := pl.w.RouteStepCost(car, s.pos)
			if (s.kind == skPickup || s.kind == skDropoff) && open {
				head = s
				break
			}
		}
	}

	if head.kind == skCharge && car.Pos == head.pos {
		if car.Battery >= head.chargeTo || car.Full() {
			// Done charging, but expand said a charge is still due: the
			// target was rounded up. Move on to the work.
			if len(d.base) > 0 {
				head = pl.firstWork(stops)
			} else {
				return
			}
		} else {
			d.stayUntil = pl.w.Tick + int64(ceilDiv(head.chargeTo-car.Battery, pl.rateAt(head.pos)))
			return
		}
	}
	d.stayUntil = 0

	budget := car.Battery - head.reserve
	if head.kind == skCharge || head.kind == skPark {
		budget = car.Battery
	}
	mustMove := head.kind == skPickup || head.kind == skDropoff || car.Pos == head.pos
	route := pl.search(d, head.pos, budget, mustMove, settled)
	if route == nil {
		route = pl.evade(d, head.pos, settled)
		if route != nil {
			pl.logf("%s yields from %v", car.ID, car.Pos)
		}
	}
	d.route = route
}

// resolveConflicts reconciles actual move proposals with the engine's occupancy
// rules. A route beginning with a wait does not vacate its current tile, and
// even distinct destinations can form a movement cycle that the engine refuses.
// Replan blocked cars against the other commitments; if a replan is invalidated
// again, leave that car stationary and propagate its occupancy to its followers.
func (pl *pilot) resolveConflicts(order []*driver, settled map[*driver]bool) {
	moves := append([]*driver(nil), order...)
	sort.Slice(moves, func(i, j int) bool { return moves[i].car.ID < moves[j].car.ID })
	counts := make(map[P]int, len(order))
	pending := make([]*driver, 0, len(order))
	replanned := make(map[*driver]bool, len(order))
	for {
		clear(counts)
		pending = pending[:0]
		for _, d := range moves {
			counts[d.car.Pos]++
			if len(d.route) > 0 && d.route[0] != d.car.Pos {
				pending = append(pending, d)
			}
		}
		// Like World.resolveMoves, admit leaders before their followers and
		// retry until no occupied destination can be freed. ID order matters
		// when several cars compete for the same kitchen or charger bay.
		for len(pending) > 0 {
			still := pending[:0]
			for _, d := range pending {
				next := d.route[0]
				if counts[next] < pl.w.City.CarCapacity(next) {
					counts[d.car.Pos]--
					counts[next]++
				} else {
					still = append(still, d)
				}
			}
			if len(still) == len(pending) {
				break
			}
			pending = still
		}
		if len(pending) == 0 {
			return
		}
		for _, d := range pending {
			d.route = nil
			delete(settled, d)
		}
		for _, d := range order {
			if settled[d] {
				continue
			}
			if !replanned[d] {
				pl.plan(d, settled)
				replanned[d] = true
			}
			settled[d] = true
		}
	}
}

// idleStops is what a car with no work does: charge if it stands on a charger and
// is not full, go home if the battery reaches the depot, else go to the nearest
// charger it can reach. Parking on the depot, which holds the whole fleet, keeps
// one-lane streets clear.
func (pl *pilot) idleStops(d *driver) []stop {
	car := d.car
	if len(pl.w.City.Depots) == 0 {
		return nil
	}
	depot := pl.w.City.Depots[0].Pos
	if car.Pos == depot {
		return nil
	}
	b := pl.dm(depot, car.Class).batt[pl.idx(car.Pos)]
	canHome := b >= 0 && b+pl.tune.battMargin <= car.Battery
	if pl.w.City.ChargingAt(car.Pos) && !car.Full() {
		c := stop{kind: skCharge, pos: car.Pos, chargeTo: car.Class.MaxBattery}
		d.commit = &c
		return []stop{c}
	}
	if canHome {
		return []stop{{kind: skPark, pos: depot}}
	}
	if ch, ok := pl.hopToward(car, depot); ok {
		c := stop{kind: skCharge, pos: ch, chargeTo: car.Class.MaxBattery}
		d.commit = &c
		return []stop{c}
	}
	if ch, ok := pl.nearestCharger(car); ok && ch != car.Pos {
		c := stop{kind: skCharge, pos: ch, chargeTo: car.Class.MaxBattery}
		d.commit = &c
		return []stop{c}
	}
	return nil
}

// hopToward picks the charger the car can reach that is nearest the target and
// nearer than the car is, so a car too far from the depot to drive home on one
// battery works its way back charger by charger instead of parking on a
// one-car charger others need.
func (pl *pilot) hopToward(car *engine.Car, target P) (P, bool) {
	home := pl.dm(target, car.Class)
	here := home.batt[pl.idx(car.Pos)]
	if here < 0 {
		return P{}, false
	}
	best, bestB, found := P{}, 0, false
	for _, ch := range pl.chargeTiles() {
		if ch == car.Pos {
			continue
		}
		reach := pl.dm(ch, car.Class).batt[pl.idx(car.Pos)]
		left := home.batt[pl.idx(ch)]
		if reach < 0 || reach+pl.tune.battMargin > car.Battery || left < 0 || left >= here {
			continue
		}
		if !found || left < bestB {
			best, bestB, found = ch, left, true
		}
	}
	return best, found
}

func (pl *pilot) canReachCharger(car *engine.Car) bool {
	for _, ch := range pl.chargeTiles() {
		if b := pl.dm(ch, car.Class).batt[pl.idx(car.Pos)]; b >= 0 && b <= car.Battery {
			return true
		}
	}
	return false
}

// charging reports a car that is sitting on its committed charger, waiting for
// the battery: it will not move, so every other planner must treat its tile as
// taken whether or not it has been planned yet this tick.
func (pl *pilot) charging(d *driver) bool {
	c := d.commit
	if c == nil || d.car.Pos != c.pos || d.car.Battery >= c.chargeTo || d.car.Full() {
		return false
	}
	d.stayUntil = pl.w.Tick + int64(ceilDiv(c.chargeTo-d.car.Battery, pl.rateAt(c.pos)))
	return true
}

func (pl *pilot) firstWork(stops []stop) stop {
	for _, s := range stops {
		if s.kind == skPickup || s.kind == skDropoff {
			return s
		}
	}
	return stops[0]
}

func (pl *pilot) nearestCharger(car *engine.Car) (P, bool) {
	best, found := P{}, false
	bd := 0
	for _, ch := range pl.chargeTiles() {
		d := pl.dm(ch, car.Class)
		s, b := d.steps[pl.idx(car.Pos)], d.batt[pl.idx(car.Pos)]
		if s < 0 || b < 0 || b > car.Battery {
			continue
		}
		if !found || s < bd {
			best, bd, found = ch, s, true
		}
	}
	return best, found
}

// --- space-time search -------------------------------------------------------

type occKey struct{ tile, t int }

// posAt is where d is expected at tick offset k from now. ok is false once a
// charging car is expected to have left.
func (pl *pilot) posAt(d *driver, k int) (P, bool) {
	if k == 0 {
		return d.car.Pos, true
	}
	if k <= len(d.route) {
		return d.route[k-1], true
	}
	p := d.car.Pos
	if len(d.route) > 0 {
		p = d.route[len(d.route)-1]
		// A car that reaches the end of its route is on a pickup, a dropoff or
		// the way home, and drives on the next tick. Holding its tile forever
		// made every kitchen look permanently taken the moment one car was
		// about to collect there, and cars boxed in a dead-end pocket sat out
		// their orders. Only a car about to charge stays put.
		if d.commit == nil {
			return P{}, false
		}
	}
	if d.stayUntil > 0 && pl.w.Tick+int64(k) > d.stayUntil && !pl.isDepot(p) {
		return P{}, false
	}
	return p, true
}

func (pl *pilot) occupancy(skip *driver, settled map[*driver]bool) map[occKey][]*driver {
	occ := map[occKey][]*driver{}
	for _, d := range pl.drivers {
		if d == skip || !settled[d] {
			continue
		}
		for k := 0; k <= horizon+1; k++ {
			if p, ok := pl.posAt(d, k); ok {
				key := occKey{pl.idx(p), k}
				occ[key] = append(occ[key], d)
			}
		}
	}
	return occ
}

type stNode struct{ f, h, id int }
type stHeap []stNode

func (h stHeap) Len() int { return len(h) }
func (h stHeap) Less(i, j int) bool {
	if h[i].f != h[j].f {
		return h[i].f < h[j].f
	}
	return h[i].h < h[j].h
}
func (h stHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *stHeap) Push(x any)   { *h = append(*h, x.(stNode)) }
func (h *stHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// search plans a route for d to goal, avoiding every settled car's committed
// positions. mustMove demands the car arrive by a move (pickups and dropoffs
// fire on entering the tile, not on standing there). It returns nil when no route
// fits inside the horizon and the battery budget.
func (pl *pilot) search(d *driver, goal P, budget int, mustMove bool, settled map[*driver]bool) []P {
	dmGoal := pl.dm(goal, d.car.Class)
	var pickup *engine.Order
	for _, s := range d.base {
		if s.pos != goal {
			continue
		}
		if s.kind == skPickup {
			pickup, _ = pl.order(s.order)
		}
		break
	}
	return pl.astar(d, budget, settled, func(p P, t int, byMove bool) bool {
		arrival := pl.w.Tick + int64(t)
		ready := pickup == nil || pl.pickupReady(pickup, arrival) == arrival
		return p == goal && t >= 1 && ready && (byMove || !mustMove)
	}, func(p P) int { return dmGoal.steps[pl.idx(p)] }, func(p P) int { return dmGoal.batt[pl.idx(p)] })
}

// evade finds the nearest tile nobody else is planned to use and goes there, so a
// car boxed in a one-lane street backs out instead of waiting on the car that is
// waiting on it.
func (pl *pilot) evade(d *driver, goal P, settled map[*driver]bool) []P {
	occ := pl.occupancy(d, settled)
	busy := map[int]bool{}
	for key := range occ {
		if key.t >= 1 {
			busy[key.tile] = true
		}
	}
	if !busy[pl.idx(d.car.Pos)] {
		return nil // nobody needs this tile: waiting is free
	}
	return pl.astar(d, max(d.car.Battery-evadeReserve, 0), settled, func(p P, t int, byMove bool) bool {
		return t >= 1 && byMove && !busy[pl.idx(p)] && p != goal
	}, func(P) int { return 0 }, func(P) int { return 0 })
}

func (pl *pilot) astar(d *driver, budget int, settled map[*driver]bool, isGoal func(P, int, bool) bool, h, hBatt func(P) int) []P {
	car := d.car
	cells := pl.cols() * pl.rows()
	occ := pl.occupancy(d, settled)
	total := cells * (horizon + 1)
	parent := make([]int32, total)
	used := make([]int16, total)
	seen := make([]bool, total)
	byMove := make([]bool, total)

	id := func(tile, t int) int { return t*cells + tile }
	start := pl.idx(car.Pos)
	seen[id(start, 0)] = true
	open := &stHeap{{h: max(h(car.Pos), 0), f: max(h(car.Pos), 0), id: id(start, 0)}}

	for open.Len() > 0 {
		cur := heap.Pop(open).(stNode)
		tile, t := cur.id%cells, cur.id/cells
		p := P{X: tile % pl.cols(), Y: tile / pl.cols()}
		if isGoal(p, t, byMove[cur.id]) {
			var rev []P
			for at := cur.id; at != id(start, 0); at = int(parent[at]) {
				tl := at % cells
				rev = append(rev, P{X: tl % pl.cols(), Y: tl / pl.cols()})
			}
			route := make([]P, len(rev))
			for i := range rev {
				route[len(rev)-1-i] = rev[i]
			}
			return route
		}
		if t >= horizon {
			continue
		}
		// Wait, then each direction.
		cands := []P{p}
		for _, dir := range engine.AllDirections {
			if nb, ok := p.Neighbour(dir); ok && pl.inGrid(nb) {
				cands = append(cands, nb)
			}
		}
		for ci, nb := range cands {
			move := ci > 0
			nt := t + 1
			ni := pl.idx(nb)
			cost := 0
			if move {
				var open bool
				cost, open = pl.w.RouteStepCost(car, nb)
				if !open {
					continue
				}
			}
			if len(occ[occKey{ni, nt}]) >= pl.w.City.CarCapacity(nb) {
				continue
			}
			if move {
				// A swap with a car going the other way is refused by the engine.
				swap := false
				for _, o := range occ[occKey{ni, t}] {
					if q, ok := pl.posAt(o, nt); ok && q == p {
						swap = true
						break
					}
				}
				if swap {
					continue
				}
			}
			u := int(used[cur.id])
			if move {
				u += cost
				if u > budget {
					continue
				}
				if hb := hBatt(nb); hb >= 0 && u+hb > budget {
					continue
				}
			}
			nid := id(ni, nt)
			if seen[nid] && u >= int(used[nid]) {
				// Re-entry can satisfy a pickup even where waiting cannot.
				if move && !byMove[nid] && isGoal(nb, nt, true) {
					byMove[nid] = true
					parent[nid] = int32(cur.id)
					used[nid] = int16(u)
					heap.Push(open, stNode{f: nt, id: nid})
				}
				continue
			}
			seen[nid] = true
			parent[nid] = int32(cur.id)
			used[nid] = int16(u)
			byMove[nid] = move
			hv := h(nb)
			if hv < 0 {
				hv = 0
			}
			heap.Push(open, stNode{f: nt + hv, h: hv, id: nid})
		}
	}
	return nil
}

// --- reporting ---------------------------------------------------------------

// track records new orders and classifies expiries.
func (pl *pilot) track() {
	bestCap := 0
	for _, cc := range pl.w.CarClassCatalog() {
		if cc.Unlocked && cc.Capacity > bestCap {
			bestCap = cc.Capacity
		}
	}
	pl.ingest()
	kept := pl.live[:0]
	for _, o := range pl.live {
		s := pl.seen[o.ID]
		if s == nil {
			s = &spawnInfo{tick: pl.w.Tick, boxes: o.Boxes(), bestCap: bestCap}
			pl.seen[o.ID] = s
		}
		if o.State == engine.OrderExpired && !pl.counted[o.ID] {
			pl.expiries[pl.classify(o, s)]++
			if s.assigned {
				pl.logf("EXPIRED %s %d boxes: created %d, deadline %d, assigned at %d to %s promising %d",
					o.ID, o.Boxes(), o.CreatedTick, o.DeadlineTick, s.assignTick, s.car, s.predicted)
			} else {
				pl.logf("EXPIRED %s %d boxes: created %d, deadline %d, never assigned", o.ID, o.Boxes(), o.CreatedTick, o.DeadlineTick)
			}
			pl.counted[o.ID] = true
		}
		// Terminal orders were just classified; they never matter again.
		if o.State.Terminal() {
			delete(pl.liveByID, o.ID)
			continue
		}
		kept = append(kept, o)
	}
	clear(pl.live[len(kept):])
	pl.live = kept
}

// unavoidable prefixes the causes no driver could have prevented.
const unavoidable = "unavoidable: "

func (pl *pilot) classify(o *engine.Order, s *spawnInfo) string {
	if s.assigned || o.AssignedCar != "" {
		return "assigned, then missed"
	}
	ownCap := 0
	for _, c := range pl.w.Cars {
		ownCap = max(ownCap, c.Class.Capacity)
	}
	if s.boxes <= ownCap {
		return "no tour met its deadline"
	}
	// Nothing in the fleet can carry it. It was only avoidable if a class that
	// fits could have been bought in time.
	cheapest := -1
	for _, cc := range pl.w.CarClassCatalog() {
		if cc.Unlocked && cc.Capacity >= s.boxes && (cheapest < 0 || cc.Price < cheapest) {
			cheapest = cc.Price
		}
	}
	if cheapest < 0 || pl.w.Ledger.Money < cheapest+pl.tune.cashReserve {
		return unavoidable + "no car could carry it and none was affordable"
	}
	return "affordable car bought too late"
}

func (pl *pilot) row() {
	w := pl.w
	stranded := 0
	for _, c := range w.Cars {
		if c.State(w.City) == engine.CarStranded {
			stranded++
		}
	}
	fmt.Printf("%6d %5d %5d %6d %5d %7d %7d %7d %6.2f %4d %7d\n",
		w.Tick, w.ActiveOrderCount(), w.TargetActive(), w.Ledger.Deliveries, w.Ledger.LateDeliveries,
		w.Ledger.ExpiredOrders, stranded, w.Ledger.Money, w.Ledger.Reputation, len(w.Cars), pl.blocked)
}

func (pl *pilot) summary() {
	w := pl.w
	l := w.Ledger
	fmt.Println("summary")
	fmt.Printf("  deliveries        %d (%d late)\n", l.Deliveries, l.LateDeliveries)
	fmt.Printf("  expired orders    %d (unclaimed %d, assigned %d, in transit %d)\n",
		l.ExpiredOrders, l.ExpiredUnclaimed, l.ExpiredAssigned, l.ExpiredInTransit)
	fmt.Printf("  orders spawned    %d\n", l.OrdersSpawned)
	fmt.Printf("  money earned      $%d (balance $%d)\n", l.MoneyEarned, l.Money)
	fmt.Printf("  reputation        %.2f\n", l.Reputation)
	fmt.Printf("  tows              %d\n", l.Tows)
	fmt.Printf("  blocked moves     %d (replans after a refused move: %d)\n", pl.blocked, pl.replans)
	fmt.Printf("  cars owned        %d %v\n", len(w.Cars), fleetBreakdown(w))
	fmt.Printf("  score             %d (fleet sale value $%d, net worth $%d)\n", w.Score(), w.FleetSaleValue(), w.NetWorth())
	// The decisions the run actually made, so a balance result can be read
	// against what was exercised rather than only against the city config.
	fmt.Printf("  decisions         %s\n", pl.decisionSummary())
	if len(pl.expiries) > 0 {
		fmt.Println("  expiries by cause:")
		keys := make([]string, 0, len(pl.expiries))
		for k := range pl.expiries {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("    %3d  %s\n", pl.expiries[k], k)
		}
		fmt.Printf("  avoidable expiries %d of %d\n", pl.avoidable(), l.ExpiredOrders)
	}
}

// maybeBuyCharger spends spare money on a charger where it shortens the trip to
// charge the most. A charger costs $150 and the balance ends in six figures; the
// far corners of the map (a customer 12 tiles from the nearest charger) are where
// cars run low, wait for the one slot, and miss deadlines. It places one at a time
// on the open road tile that cuts the most distance, summed over every kitchen
// and customer, to its nearest charging tile.
func (pl *pilot) maybeBuyCharger() {
	w := pl.w
	if w.Tick%int64(pl.tune.chargerEvery) != 0 || len(pl.drivers) == 0 {
		return
	}
	if pl.cfg.Infrastructure == nil {
		return
	}
	price := int(math.Ceil(float64(pl.cfg.Infrastructure.Prices.Charger) * w.CostMultiplier()))
	extraRent := 0
	if pl.cfg.Economy != nil && w.Economy() != nil {
		extraRent = int(math.Ceil(float64(pl.cfg.Economy.ChargerRentPerMonth) * w.CostMultiplier()))
	}
	if w.Ledger.Money-price < pl.reserveCash(extraRent) {
		return
	}
	if w.Ledger.Money < price+pl.tune.chargerCash {
		return
	}
	class := pl.drivers[0].car.Class
	var sites []P
	for _, k := range w.City.Kitchens {
		sites = append(sites, k.Pos)
	}
	for _, c := range w.City.Customers {
		sites = append(sites, c.Pos)
	}
	cur := make([]int, len(sites))
	for i, s := range sites {
		cur[i] = -1
		for _, ch := range pl.chargeTiles() {
			if d := pl.dm(ch, class).steps[pl.idx(s)]; d >= 0 && (cur[i] < 0 || d < cur[i]) {
				cur[i] = d
			}
		}
	}
	taken := map[P]bool{}
	for _, s := range sites {
		taken[s] = true
	}
	for _, ch := range pl.chargeTiles() {
		taken[ch] = true
	}
	best, bestGain := P{}, 0
	for y := range pl.rows() {
		for x := range pl.cols() {
			t := P{X: x, Y: y}
			cell, ok := w.City.At(t)
			if !ok || taken[t] || (cell != engine.RoadTile && cell != engine.GroundTile) ||
				!w.RouteWalkable(t) || w.CarsAt(t) > 0 {
				continue
			}
			m := pl.dm(t, class)
			gain := 0
			for i, s := range sites {
				if d := m.steps[pl.idx(s)]; d >= 0 && cur[i] >= 0 && d < cur[i] {
					// Squared, so a site far from every charger outweighs several
					// near ones: the far corner is where cars run dry.
					gain += cur[i]*cur[i] - d*d
				}
			}
			if gain > bestGain {
				best, bestGain = t, gain
			}
		}
	}
	if bestGain < pl.tune.chargerMinGain {
		return
	}
	if _, err := w.Build(best, engine.BuildCharger); err != nil {
		return
	}
	pl.logf("buy charger at %v (cuts %d tiles of site-to-charger distance), money now $%d", best, bestGain, w.Ledger.Money)
}

// avoidable is the number of expiries that are not unavoidable.
func (pl *pilot) avoidable() int {
	n := 0
	for cause, k := range pl.expiries {
		if !strings.HasPrefix(cause, unavoidable) {
			n += k
		}
	}
	return n
}

// rebalance takes an order back from a car that, on its present state, will reach
// the customer after the deadline, so the next assignment pass can give it to a
// car that will not. Only orders still waiting to be collected can move; a
// carried order is that car's to deliver. Traffic, a longer charge than planned
// or an order inserted ahead of it can all turn a tour that was on time at
// assignment into a late one.
func (pl *pilot) rebalance() {
	if !pl.tune.handBack {
		return
	}
	for _, d := range pl.drivers {
		if len(d.base) == 0 {
			continue
		}
		_, eta, ok := pl.expand(pl.startOf(d.car), d.base, false)
		if !ok {
			continue
		}
		var late []string
		for i, s := range d.base {
			if s.kind != skDropoff {
				continue
			}
			o, found := pl.order(s.order)
			if found && o.State == engine.OrderAssigned && eta[i]+handBackMargin > o.DeadlineTick {
				late = append(late, o.ID)
			}
		}
		for _, id := range late {
			if err := pl.w.UnassignOrder(id); err != nil {
				continue
			}
			kept := d.base[:0]
			for _, s := range d.base {
				if s.order != id {
					kept = append(kept, s)
				}
			}
			d.base = kept
			d.route, d.stayUntil = nil, 0
			pl.logf("%s hands back %s (would arrive late)", d.car.ID, id)
		}
	}
}

// unstick breaks a standoff that priority order cannot: a car with work that found
// no route because a car standing in its way was not planned yet when it looked,
// and that car then found no route either because the first one had already
// reserved the way out. In a kitchen with a single access tile the car inside has
// to leave before the one outside can enter, whichever has the nearer deadline.
// The blocker plans first, then the stuck car, against the blocker's new route.
func (pl *pilot) unstick(order []*driver, settled map[*driver]bool) {
	for _, x := range order {
		if len(x.route) > 0 || len(x.base) == 0 || pl.charging(x) {
			continue
		}
		for _, s := range order {
			if s == x || len(s.route) > 0 || pl.charging(s) || pl.w.City.CarCapacity(s.car.Pos) > 1 {
				continue
			}
			delete(settled, x)
			delete(settled, s)
			pl.plan(s, settled)
			settled[s] = true
			pl.plan(x, settled)
			settled[x] = true
			if len(x.route) > 0 {
				pl.logf("%s steps clear so %s can reach its stop", s.car.ID, x.car.ID)
				break
			}
		}
	}
}

func (pl *pilot) groupBoxes(o *engine.Order) int {
	if o.BatchID == "" {
		return o.Boxes()
	}
	total := 0
	pl.ingest()
	for _, member := range pl.live {
		if member.BatchID == o.BatchID && !member.State.Terminal() {
			total += member.Boxes()
		}
	}
	return total
}

// Batch assignment is atomic in the engine; commit a complete tour for every
// member before making that single API call.
func (pl *pilot) batchInsertion(d *driver, o *engine.Order) (base []stop, score, eta, slack int64, ok bool) {
	var members []*engine.Order
	pl.ingest()
	for _, member := range pl.live {
		if member.BatchID == o.BatchID && member.State == engine.OrderPending {
			members = append(members, member)
		}
	}
	if len(members) == 0 {
		return
	}
	extra := make(map[string]int64, len(members))
	var pickups []stop
	for _, member := range members {
		k, kok := pl.kitchens[member.KitchenID]
		c, cok := pl.customers[member.CustomerID]
		_, kopen := pl.w.RouteStepCost(d.car, k)
		_, copen := pl.w.RouteStepCost(d.car, c)
		if !kok || !cok || !kopen || !copen {
			return
		}
		extra[member.ID] = pl.deadlineAfterAssign(member, d.car.Pos)
		pickups = append(pickups, stop{kind: skPickup, pos: k, order: member.ID})
	}
	// Each possible first drop seeds a nearest-neighbour tour. This avoids
	// factorial work while considering both directions through a batch.
	for first := range members {
		left := append([]*engine.Order(nil), members...)
		left[0], left[first] = left[first], left[0]
		work := append([]stop(nil), pickups...)
		at := pickups[len(pickups)-1].pos
		for len(left) > 0 {
			best := 0
			if len(left) != len(members) {
				for i := range left {
					a := pl.dm(pl.customers[left[i].CustomerID], d.car.Class).steps[pl.idx(at)]
					b := pl.dm(pl.customers[left[best].CustomerID], d.car.Class).steps[pl.idx(at)]
					if a >= 0 && (b < 0 || a < b) {
						best = i
					}
				}
			}
			member := left[best]
			at = pl.customers[member.CustomerID]
			work = append(work, stop{kind: skDropoff, pos: at, order: member.ID})
			left = append(left[:best], left[best+1:]...)
		}
		for gap := range len(d.base) + 1 {
			cand := make([]stop, 0, len(d.base)+len(work))
			cand = append(cand, d.base[:gap]...)
			cand = append(cand, work...)
			cand = append(cand, d.base[gap:]...)
			sc, e, sl, good := pl.tourOK(d.car, cand, extra)
			if good && (!ok || sl > slack || (sl == slack && sc < score)) {
				base, score, eta, slack, ok = cand, sc, e, sl, true
			}
		}
	}
	return
}

func (pl *pilot) orderPriority(o *engine.Order) int64 {
	priority := o.DeadlineTick
	if o.EffectiveKind() == engine.KindExpress || o.EffectiveKind() == engine.KindVIP {
		priority -= int64(horizon)
	}
	return priority
}

func (pl *pilot) worthServing(o *engine.Order) bool {
	e := pl.economy
	if e == nil || e.MonthlyCostEstimate == 0 {
		return true
	}
	k, kok := pl.kitchens[o.KitchenID]
	c, cok := pl.customers[o.CustomerID]
	if !kok || !cok {
		return false
	}
	best := -1
	for _, d := range pl.drivers {
		if d.car.Class.Capacity < pl.groupBoxes(o) {
			continue
		}
		steps := pl.dm(c, d.car.Class).steps[pl.idx(k)]
		if steps >= 0 && (best < 0 || steps < best) {
			best = steps
		}
	}
	// Missing capacity is a purchasing decision, not evidence of low pay.
	if best < 0 {
		return true
	}
	cost := ceilDiv(e.MonthlyCostEstimate*max(1, best), max(1, len(pl.drivers)*pl.w.TicksPerMonth()))
	return o.Reward+o.Penalty >= cost
}

func (pl *pilot) reserveCash(extraMonthly int) int {
	reserve := pl.tune.cashReserve
	if e := pl.economy; e != nil {
		reserve = max(reserve, int(math.Ceil(1.5*float64(e.MonthlyCostEstimate+extraMonthly))))
	}
	for _, contract := range pl.w.Contracts {
		if !contract.Settled {
			reserve += contract.Penalty
		}
	}
	return reserve
}

func (pl *pilot) affordCar(class string, price int) bool {
	extra, valid := pl.w.NewCarMonthlyCost(class)
	if !valid {
		return false
	}
	return pl.w.Ledger.Money-price >= pl.reserveCash(extra)
}

// Cash, not the credit limit, funds expansion. Keep one and a half months of
// bills after every voluntary purchase, and liquidate genuinely idle capital
// before the next bill can turn a temporary demand dip into bankruptcy.
func (pl *pilot) manageEconomy() {
	for _, d := range pl.drivers {
		if len(d.base) > 0 || d.car.Load() > 0 {
			d.lastWork = pl.w.Tick
		}
	}
	if e := pl.economy; e != nil && e.MonthlyCostEstimate > 0 {
		for _, d := range append([]*driver(nil), pl.drivers...) {
			if len(pl.w.Cars) <= 1 || len(d.base) > 0 || d.car.Load() > 0 {
				continue
			}
			excess := len(pl.w.Cars) > pl.w.TargetActive()+pl.tune.fleetSlack &&
				pl.w.Tick-d.lastWork >= int64(max(1, pl.w.TicksPerMonth()/4))
			if !excess && pl.w.Ledger.Money >= pl.reserveCash(0) {
				continue
			}
			if _, _, err := pl.w.SellCar(d.car.ID); err == nil {
				pl.sync()
			} else if d.car.Lease != nil {
				// A leased car cannot be sold, so the equivalent of liquidating
				// idle capacity is handing it back. Without this the planner kept
				// every leased car for the whole run: the fleet outgrew demand,
				// wages and monthly payments piled up, and the extra cars
				// competed for the same one-car tiles (measured as avoidable
				// expiries on the São Paulo runs).
				if _, _, err := pl.w.EndLease(d.car.ID); err == nil {
					pl.sync()
				}
			}
		}
	}
}

func (pl *pilot) declinePending() {
	if !pl.w.Unlocked(engine.MechDecline) {
		return
	}
	pending := 0
	for _, o := range pl.openOrders() {
		if o.State == engine.OrderPending {
			pending++
		}
	}
	for _, o := range pl.openOrders() {
		if o.State != engine.OrderPending {
			continue
		}
		// Preserve room for orders a currently charging/busy fleet can still
		// serve. Capacity pressure is a reason to decline only after the buy
		// and insertion passes have both failed.
		old := pl.w.Tick-o.CreatedTick >= int64(max(2, horizon/4))
		// An order the assignment pass just failed to place and that is a dozen
		// ticks from its deadline cannot be saved by waiting. Declining it now keeps
		// the outcome in the window (rush hour or not) that raised it, instead of
		// whenever the old-order rule happens to notice.
		hopeless := o.DeadlineTick-pl.w.Tick <= hopelessTicks
		if !pl.worthServing(o) || pl.infeasible(o) || o.Expired(pl.w.Tick) || hopeless ||
			(old && (pending > max(1, len(pl.drivers)) || o.DeadlineTick-pl.w.Tick <= int64(legSlack+2))) {
			_ = pl.w.DeclineOrder(o.ID)
		}
	}
}

func (pl *pilot) acceptContracts() {
	month := int64(pl.w.TicksPerMonth())
	if month <= 0 || pl.w.Tick < month {
		return
	}
	currentMonth := pl.w.MonthForTick(pl.w.Tick)
	if pl.contractMonth == currentMonth {
		return
	}
	pl.contractMonth = currentMonth
	for _, offer := range pl.w.ContractOffers() {
		accepted := false
		for _, c := range pl.w.Contracts {
			if c.ID == offer.ID || (!c.Settled && c.EndTick > pl.w.Tick) {
				accepted = true
				break
			}
		}
		if accepted || pl.w.Ledger.Money-offer.Penalty < pl.reserveCash(0) {
			continue
		}
		observed, delivered, onTime, failures := 0, 0, 0, 0
		for _, o := range pl.w.Orders {
			if o.CreatedTick < pl.w.Tick-month || !o.State.Terminal() {
				continue
			}
			if offer.Kind == engine.ContractDistrictVolume && pl.w.CustomerDistrict(o.CustomerID) != offer.District {
				continue
			}
			if offer.Kind == engine.ContractKitchenExclusive && o.KitchenID != offer.KitchenID {
				continue
			}
			observed++
			if o.State == engine.OrderDone {
				delivered++
				if !o.Late {
					onTime++
				}
			} else if o.State != engine.OrderDeclined || offer.Kind == engine.ContractKitchenExclusive {
				failures++
			}
		}
		if observed < 3 {
			continue
		}
		feasible := false
		switch offer.Kind {
		case engine.ContractDistrictVolume:
			estimate := int64(delivered) * (offer.EndTick - pl.w.Tick) * 3 / (month * 4)
			feasible = estimate >= int64(offer.Target)
		case engine.ContractKitchenExclusive:
			feasible = failures == 0 && float64(onTime)/float64(observed) >= min(1.0, offer.MinOnTimeRate+0.05)
		case engine.ContractZeroExpiry:
			feasible = failures == 0 && onTime == delivered && offer.Target <= int(month/2)
		}
		if !feasible {
			continue
		}
		// Do not sign through a known interruption or an already infeasible
		// promise, even when the trailing service record looks excellent.
		for _, d := range pl.drivers {
			if _, _, _, good := pl.tourOK(d.car, d.base, nil); !good {
				feasible = false
			}
		}
		for _, o := range pl.openOrders() {
			if o.State != engine.OrderPending {
				continue
			}
			servable := false
			for _, d := range pl.drivers {
				if _, _, _, _, good := pl.insertion(d, o, pl.deadlineAfterAssign(o, d.car.Pos)); good {
					servable = true
					break
				}
			}
			if !servable {
				feasible = false
				break
			}
		}
		for _, shock := range pl.shocks {
			if shock.StartTick < offer.EndTick && shock.EndTick > pl.w.Tick &&
				(shock.Kind == engine.DisruptionStrike || shock.Kind == engine.DisruptionOutage) {
				feasible = false
			}
		}
		if feasible {
			_ = pl.w.AcceptContract(offer.ID)
		}
	}
}

// Finish a charge before an announced outage instead of leaving with the bare
// minimum and discovering the next recharge opportunity has disappeared.
func (pl *pilot) precharge(d *driver) {
	car := d.car
	if d.commit != nil || car.Full() || !pl.w.City.ChargingAt(car.Pos) ||
		pl.w.ChargingRateAt(car.Pos) <= 0 ||
		!pl.w.ForecastDisruptionAt(engine.DisruptionOutage, car.Pos, pl.w.Tick+horizon) {
		return
	}
	ticks := ceilDiv(car.Class.MaxBattery-car.Battery, pl.rateAt(car.Pos))
	if pl.chargeDelay(car.Pos, pl.w.Tick, ticks) > 0 {
		return
	}
	st := pl.startOf(car)
	st.t += int64(ticks)
	st.batt = st.maxBatt
	_, eta, ok := pl.expand(st, d.base, true)
	if !ok {
		return
	}
	for i, s := range d.base {
		if s.kind == skDropoff {
			if o, found := pl.order(s.order); found && eta[i] > o.DeadlineTick {
				return
			}
		}
	}
	d.commit = &stop{kind: skCharge, pos: car.Pos, chargeTo: car.Class.MaxBattery}
}

func (pl *pilot) infeasible(o *engine.Order) bool {
	boxes := pl.groupBoxes(o)
	for _, d := range pl.drivers {
		if d.car.Class.Capacity >= boxes {
			// A road closure or peak ban can clear before the promise, so
			// insufficient current routing is handled by the deadline guard.
			return false
		}
	}
	for _, class := range pl.w.CarClassCatalog() {
		if class.Unlocked && class.Capacity >= boxes && pl.affordCar(class.Class, class.Price) {
			return false
		}
	}
	return true
}
