package engine

import (
	"fmt"
	"sort"
	"strconv"
)

// Demand follows visible customers and pressure, never fleet size. The first
// order and anti-dead-air keep the opening playable; ordinary ticks can raise
// several orders, each for a distinct eligible customer.

// spawnState is the per-customer memory the spawner needs. It lives on the
// World so it survives across ticks and is saved with the session.
type spawnState struct {
	NextEligibleTick map[string]int64
	LastSpawnTick    int64
	HasSpawned       bool
}

// targetActive sizes demand by population rather than rewarding fleet purchases
// with more work.
func (w *World) targetActive() int {
	visible := 0.0
	for _, cu := range w.City.Customers {
		if !w.City.IsHidden(cu.Pos) {
			visible += w.festivalDemandMult(cu.Pos)
		}
	}
	return max(1, int(visible*w.targetPerCustomer()*w.DemandMultiplier()+0.5))
}

// TargetActive exposes the governor's current queue target for the simulation
// harness and tests. Gameplay reads targetActive; this is the same number, not
// a second derivation.
func (w *World) TargetActive() int { return w.targetActive() }

// spawnOrders runs after tier changes, so newly revealed customers can order.
func (w *World) spawnOrders() {
	if !w.spawn.HasSpawned && w.Tick >= int64(w.ordersCfg.ForceFirstOrderAtTick) {
		w.spawnForced()
		return
	}
	active := w.targetOrderCount()
	if active == 0 && w.noCarCarrying() && w.canSpawnAgain() {
		w.spawnOne()
		return
	}
	count := min(w.targetActive()-active, w.pressureCfg.MaxSpawnsPerTick)
	if count <= 0 {
		return
	}
	eligible := w.eligibleCustomers()
	for k := 0; k < count && len(eligible) > 0; k++ {
		i := w.pickFestivalCustomer(eligible, "customer:"+strconv.Itoa(k))
		w.spawnOneFor(eligible[i])
		// A batch consumes several customers and target slots atomically.
		eligible = w.eligibleCustomers()
		if w.targetOrderCount() >= w.targetActive() {
			break
		}
	}
}

// spawnForced emits the first order of a session, ignoring gates.
//
// Among the eligible sites it still picks the one nearest the depot, so a new
// player's first delivery is short enough to teach the loop; the randomness of
// ordinary spawns starts after it.
func (w *World) spawnForced() {
	eligible := w.eligibleCustomers()
	if len(eligible) == 0 {
		// Nothing can be served yet: every site is hidden, cut off, or there is
		// no depot to measure from. Stop retrying the forced branch every tick;
		// the anti-dead-air branch raises the first order once a reveal makes a
		// site eligible.
		w.spawn.HasSpawned = true
		return
	}

	best := eligible[0]
	if len(w.City.Depots) > 0 {
		depotPos := w.City.Depots[0].Pos
		bestDist := -1
		for _, cu := range eligible {
			d := w.routeDistance(depotPos, cu.Pos)
			if d < 0 {
				continue
			}
			if bestDist < 0 || d < bestDist || (d == bestDist && cu.ID < best.ID) {
				best, bestDist = cu, d
			}
		}
	}
	w.spawnOneFor(best)
	w.spawn.HasSpawned = true
}

// spawnOne raises a single order for a randomly chosen eligible site.
func (w *World) spawnOne() bool {
	cu, ok := w.pickSpawnCustomer()
	if !ok {
		return false
	}
	return w.spawnOneFor(cu)
}

// pickSpawnCustomer draws the site that raises the next order.
//
// Eligibility is decided by eligibleCustomers. Festivals weight only their
// district's sites; outside a festival the original uniform draw is preserved.
func (w *World) pickSpawnCustomer() (Customer, bool) {
	eligible := w.eligibleCustomers()
	if len(eligible) == 0 {
		return Customer{}, false
	}
	return eligible[w.pickFestivalCustomer(eligible, "customer:0")], true
}

// eligibleCustomers returns the sites that may raise an order right now.
//
// A site is eligible when it is not present (no live order — see
// customerPresent), its cooldown has elapsed, and it is servable: revealed, not
// inside a closure, and with a reachable kitchen for some demand. The hidden
// check inside customerIsServable is what keeps customers of a locked district
// off the board until a tier reveals it.
//
// The result is sorted by id, not left in city-file order, because growth
// stages append customers to the city as they apply. The draw indexes this
// slice, so an unsorted list would make order spawning depend on append order
// rather than on stable content.
func (w *World) eligibleCustomers() []Customer {
	out := make([]Customer, 0, len(w.City.Customers))
	for _, cu := range w.City.Customers {
		if _, churned := w.CustomerChurnedUntil(cu.ID); churned {
			continue
		}
		if w.customerPresent(cu.ID) {
			continue
		}
		if w.Tick < w.spawn.NextEligibleTick[cu.ID] {
			continue
		}
		if !w.customerIsServable(cu) {
			continue
		}
		out = append(out, cu)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// customerPresent reports whether a site currently has a live order.
//
// Presence is derived from the order list rather than stored: a customer is on
// the map exactly while it is waiting for a delivery, so delivering or expiring
// its order removes it with no second piece of state to keep in sync (and no
// extra field in the save format).
func (w *World) customerPresent(id string) bool {
	for _, o := range w.Orders {
		if !o.State.Terminal() && o.CustomerID == id {
			return true
		}
	}
	return false
}

// PresentCustomers returns the sites that are waiting for a delivery right now,
// in city order. This is what the client should draw as customers; the house
// tiles themselves are permanent map features.
func (w *World) PresentCustomers() []Customer {
	out := make([]Customer, 0, len(w.City.Customers))
	if len(w.City.Customers) == 0 {
		return out
	}
	present := make(map[string]bool)
	for _, o := range w.Orders {
		if !o.State.Terminal() {
			present[o.CustomerID] = true
		}
	}
	for _, cu := range w.City.Customers {
		if present[cu.ID] {
			out = append(out, cu)
		}
	}
	return out
}

// canSpawnAgain enforces the anti-dead-air gap.
func (w *World) canSpawnAgain() bool {
	gap := int64(w.ordersCfg.MinSpawnGapTicks)
	if gap <= 0 {
		gap = 60
	}
	return w.Tick >= w.spawn.LastSpawnTick+gap
}

// noCarCarrying reports whether every car has an empty cargo hold.
func (w *World) noCarCarrying() bool {
	for _, c := range w.Cars {
		if len(c.Cargo) > 0 {
			return false
		}
	}
	return true
}

// spawnOneFor tries to raise one order for a customer. It returns false when
// the customer cannot be served right now (no reachable kitchen, no demand
// satisfiable), which is a content or geography fact rather than an error.
func (w *World) spawnOneFor(cu Customer) bool {
	// A customer cut off from the fleet must not raise work: a closure, a
	// fogged district or a stranded fleet would otherwise sell orders that
	// expire unsold. This is the check whose absence produced 72 impossible
	// orders out of 175 with the bridge shut.
	if !w.customerIsServable(cu) {
		w.advanceCooldown(cu, "")
		return false
	}

	item := w.pickDemand(cu)
	if item == "" {
		return false
	}
	kitchen, ok := w.nearestKitchenFor(cu.Pos, item)
	if !ok {
		// Unreachable in practice, and that is worth stating rather than
		// pretending this is a live diagnostic. Reaching it needs
		// customerIsServable(cu) == true together with nearestKitchenFor failing
		// for the picked item. For a single-demand customer pickDemand returns
		// that demand with NO supply check, while customerIsServable asked the
		// same question about the same item — so both agree and one of them
		// already returned. For a multi-demand customer pickDemand has already
		// filtered out every item no kitchen can supply, so the lookup cannot
		// fail either. Measured: clearing all menus gives
		// single-demand {"pizza"} -> servable=false, pickDemand="pizza"
		// multi-demand {pizza,sushi} -> servable=false, pickDemand="".
		//
		// The upshot is that an unsupplied customer is SILENT: no order, no
		// event. TestEveryCustomerHasASupplyingKitchen is what actually catches
		// a bad menu, at authoring time.
		w.advanceCooldown(cu, item)
		return false
	}

	kind, quantity, ok := w.rollOrderKind(cu)
	if !ok {
		w.advanceCooldown(cu, item)
		return false
	}
	if kind == KindBatch {
		return w.spawnBatchFor(cu, kitchen, item, quantity)
	}

	w.orderSeq++
	o := &Order{
		ID:          fmt.Sprintf("ord_%d", w.orderSeq),
		Item:        item,
		KitchenID:   kitchen.ID,
		CustomerID:  cu.ID,
		Kind:        kind,
		Quantity:    quantity,
		CreatedTick: w.Tick,
		Penalty:     w.penaltyFor(item),
		State:       OrderPending,
	}
	w.Orders = append(w.Orders, o)
	rulesForKind(kind).onSpawn(w, o, kitchen, cu)

	w.Ledger.OrdersSpawned++
	w.spawn.LastSpawnTick = w.Tick
	w.spawn.HasSpawned = true
	w.advanceCooldown(cu, item)
	return true
}

// Cooldowns and jitter share the pressure scale; no customer retries faster
// than once per tick.
func (w *World) advanceCooldown(cu Customer, item string) {
	interval := cu.OrderIntervalTicks
	if interval <= 0 {
		interval = 40
	}
	scale := w.cooldownScale() * w.customerFrequency(cu.ID) / (w.DemandMultiplier() * w.festivalDemandMult(cu.Pos))
	// A surged district raises fewer orders: that is the cost of its bonus.
	scale *= w.surgeCooldownScale(cu.ID)
	interval = int(float64(interval)*scale + 0.5)
	if interval < 1 {
		interval = 1
	}
	jitter := 0
	if cu.JitterTicks > 0 {
		jitter = int(float64(RollRange(w.Seed, w.Tick, "jitter:"+cu.ID+":"+item, 0, cu.JitterTicks))*scale + 0.5)
	}
	w.spawn.NextEligibleTick[cu.ID] = w.Tick + int64(interval+jitter)
}

// pickDemand chooses which of a customer's demands to order, deterministically.
func (w *World) pickDemand(cu Customer) string {
	if len(cu.Demands) == 0 {
		return ""
	}
	if len(cu.Demands) == 1 {
		return cu.Demands[0]
	}
	// Only consider items some kitchen can actually supply right now.
	var viable []string
	for _, item := range cu.Demands {
		if _, ok := w.nearestKitchenFor(cu.Pos, item); ok {
			viable = append(viable, item)
		}
	}
	if len(viable) == 0 {
		return ""
	}
	return Pick(w.Seed, w.Tick, "demand:"+cu.ID, viable)
}

// customerIsServable reports whether the fleet could actually complete a job
// for this customer right now.
//
// "Servable" is deliberately about geography, not battery or spare capacity:
// a customer on the far side of the map with a car parked at the depot is a
// legitimate job, while a customer behind a road closure is not. Hidden
// districts are excluded because they are not yet in play.
func (w *World) customerIsServable(cu Customer) bool {
	if w.City.IsHidden(cu.Pos) {
		return false
	}
	if w.ClosedAt(cu.Pos) {
		return false
	}
	// A customer needs one reachable kitchen and a depot/charger that can
	// reach both, which is exactly what routeDistance answers once closures
	// are part of the routing.
	for _, item := range cu.Demands {
		if _, ok := w.nearestKitchenFor(cu.Pos, item); ok {
			return true
		}
	}
	return false
}

// nearestKitchenFor finds the kitchen serving item that a customer would choose:
// the one with the lowest routing cost, which is the route plus the kitchen's
// price penalty.
//
// With no ownership and no menu pricing every penalty is zero, so this is
// exactly the shortest-route rule it was before — the owned-pricing test pins
// that so a city without businesses cannot drift. Ties break by kitchen id so
// the choice stays reproducible.
func (w *World) nearestKitchenFor(dest Position, item string) (Kitchen, bool) {
	var best Kitchen
	bestCost := -1
	for _, k := range w.City.Kitchens {
		if !k.Serves(item) || !w.City.Walkable(k.Pos) || w.KitchenOnStrike(k.ID) {
			continue
		}
		cost, ok := w.kitchenRoutingCost(k, dest)
		if !ok {
			continue
		}
		if bestCost < 0 || cost < bestCost || (cost == bestCost && k.ID < best.ID) {
			best, bestCost = k, cost
		}
	}
	return best, bestCost >= 0
}

// estimateTicks is how long a competent driver needs, used to derive a
// deadline. It is the route length times the deadline slack.
func (w *World) estimateTicks(kitchenPos, customerPos Position, readyTick int64) int64 {
	var fromPos Position
	if len(w.City.Depots) > 0 {
		fromPos = w.City.Depots[0].Pos
	}
	return w.estimateFrom(fromPos, kitchenPos, customerPos, readyTick, 0)
}

// estimateFrom is the tick window a job from `from` would need: drive to the
// kitchen, then to the customer, with slack applied, plus remaining kitchen prep.
// The approach leg uses orders.deadhead_slack and the delivery leg the pressure
// deadline_slack curve, so a farther car is quoted roughly the ticks it drives
// rather than slack × those ticks; with deadhead_slack unset both legs use the
// curve, as before.
//
// Each leg is routed (closure-aware). A leg of 0 is legitimate -- the car may
// already be standing on the kitchen -- so it must be added, not skipped. A leg
// of -1 means no route exists, and both legs answer that with the same
// unreachable_leg_ticks long-haul assumption. detour is extra approach tiles
// the route does not contain, such as the out-and-back a car parked on the
// kitchen owes before pickup fires; it is charged to the deadhead leg.
//
// Neither leg can be -1 merely because the car stands on a closed tile: a
// closure blocks ENTRY, so DistanceAvoiding treats the origin as passable.
// That is what keeps this window identical either side of a closure closing
// under the car (measured 16 ticks both ways on the shipped map).
//
// The older shape skipped a negative first leg instead of substituting the
// long-haul value, which quoted a SHORTER deadline for exactly that case — the
// opposite of what a closure should do. Keep the two legs symmetric: any
// special case applied to one must be applied to the other.
//
// Slack is evaluated at the current pressure.
func (w *World) estimateFrom(from, kitchenPos, customerPos Position, readyTick int64, detour int) int64 {
	slack := w.deadlineSlack()

	// The detour only rides on a real approach: an unreachable leg keeps its -1
	// so the long-haul substitution below still fires.
	ahead := w.routeDistance(from, kitchenPos)
	if ahead >= 0 {
		ahead += detour
	}
	legs := [2]int{
		ahead,
		w.routeDistance(kitchenPos, customerPos),
	}
	for i, leg := range legs {
		if leg < 0 {
			legs[i] = int(w.ordersCfg.UnreachableLegTicks)
		}
	}
	// The route floor pads the delivery leg, so short jobs keep the full
	// deadline slack on their minimum.
	if short := w.ordersCfg.MinRouteTicks - int64(legs[0]+legs[1]); short > 0 {
		legs[1] += int(short)
	}
	// Unset deadhead_slack keeps the legacy single product, so existing
	// cities and replays quote bit-identical deadlines.
	est := float64(legs[0]+legs[1]) * slack
	if ds := w.ordersCfg.DeadheadSlack; ds > 0 {
		est = float64(legs[0])*ds + float64(legs[1])*slack
	}
	if est < float64(w.ordersCfg.MinDeadlineTicks) {
		est = float64(w.ordersCfg.MinDeadlineTicks)
	}
	prep := int64(0)
	if w.Unlocked(MechKitchenPrep) {
		prep = max(0, readyTick-w.Tick)
	}
	return int64(est+0.5) + prep
}

func (w *World) deadlineSlack() float64 {
	return w.ascensionCurve("deadline_slack", w.pressureCfg.Curves.DeadlineSlack.At(w.Pressure()))
}

// rewardFor computes pay: base by item, scaled by tier, plus a distance
// bonus so long hauls are worth the battery.
//
// Quantity scales pay sublinearly on purpose: RewardBulkBase +
// RewardBulkPerBox*qty is affine, not linear and not exponential, so the
// per-box rate falls as the order grows. Linear pay per box would make bulk
// strictly better -- forty boxes at the single-box rate would out-earn any
// number of small runs and make order choice a non-decision. The shape is what
// keeps a full truck a good job while a small van job is still worth taking.
//
// Measured on the shipped map for pizza (base 40, 6-tile haul, tier 0,
// bulk base 0.6, per box 0.4):
//
//	qty  1 ->  58   (58.0 per box)
//	qty 10 -> 202   (20.2 per box)
//	qty 40 -> 682   (17.1 per box)
//
// The distance bonus is flat, so on short hauls the per-box rate is dominated by
// the base multiplier; it is only on the long ones that distance shows.
func (w *World) rewardFor(item string, kitchenPos, customerPos Position, quantity int) int {
	base := w.ordersCfg.RewardBase[item]
	if quantity <= 0 {
		quantity = 1
	}
	mult := w.ascensionCurve("reward_multiplier", w.pressureCfg.Curves.RewardMultiplier.At(w.Pressure()))
	bulk := w.ordersCfg.RewardBulkBase + w.ordersCfg.RewardBulkPerBox*float64(quantity)
	reward := float64(base) * mult * bulk
	if dist := w.routeDistance(kitchenPos, customerPos); dist > 0 {
		reward += float64(dist * w.ordersCfg.DistanceBonusPerTile)
	}
	return int(reward + 0.5)
}

// penaltyFor is what an expired order costs. Small: expiry should sting, not
// bankrupt. The divisor is required map config; there is no fallback.
func (w *World) penaltyFor(item string) int {
	return w.ordersCfg.RewardBase[item] / w.ordersCfg.ExpireFineDivisor
}

// Tier is the index of the last applied tier. Tier 0 always applies at tick 0.
func (w *World) Tier() int {
	if n := len(w.TierLog); n > 0 {
		return n - 1
	}
	return 0
}
