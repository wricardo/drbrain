package engine

import (
	"fmt"
	"math"
	"slices"
)

// License is a purchased automation capability, separate from its tier unlock.
type License string

const (
	// LicenseRoutePlanner sells deliveryDriveTo: one engine-planned destination.
	LicenseRoutePlanner License = "route_planner"
	// LicenseAutopilot sells auto-run: assigned pickups, dropoffs and charging
	// are driven by the engine. It requires LicenseRoutePlanner: auto-run is
	// drive-to applied to assigned work, so the cheaper licence comes first.
	LicenseAutopilot License = "autopilot"
)

// knownLicense reports whether a saved licence map entry still names a
// capability this build sells.
func knownLicense(l License) bool { return l == LicenseRoutePlanner || l == LicenseAutopilot }

// licensePrice is the one-off price of an automation licence.
func (w *World) licensePrice(l License) int {
	if l == LicenseAutopilot {
		return w.automationCfg.AutopilotPrice
	}
	return w.automationCfg.RoutePlannerPrice
}

// licensePerDay is the daily fee of an automation licence.
func (w *World) licensePerDay(l License) int {
	if l == LicenseAutopilot {
		return w.automationCfg.AutopilotPerDay
	}
	return w.automationCfg.RoutePlannerPerDay
}

// hasLicense reports whether the capability is usable: its mechanic is unlocked
// and the licence is owned. Auto-run builds on drive-to, so owning the autopilot
// also requires the route planner licence.
func (w *World) hasLicense(l License) bool {
	if w.automationCfg == nil || !w.Unlocked(MechRoutePlanner) || !w.Licenses[string(l)] {
		return false
	}
	if l == LicenseAutopilot {
		return w.Licenses[string(LicenseRoutePlanner)]
	}
	return true
}

// ownsAnyLicense reports whether any automation licence is owned, which is
// what keeps daily fees billing.
func (w *World) ownsAnyLicense() bool {
	return w.Licenses[string(LicenseRoutePlanner)] || w.Licenses[string(LicenseAutopilot)]
}

// LicenseOffer is one licence's authored terms: what BuyLicense charges now,
// what it bills per day once owned, and its prerequisite.
type LicenseOffer struct {
	License License
	Price   int
	// PerDay is the authored fee before the pressure cost multiplier;
	// AutomationDailyCost is the total actually billed for owned licences.
	PerDay int
	Owned  bool
	// Requires is the licence that must be bought first, "" for none.
	Requires License
}

// LicenseOffers lists every licence this city prices, in purchase order: the
// route planner before the autopilot that builds on it. Nil when the city has
// no automation block, because then nothing is for sale.
func (w *World) LicenseOffers() []LicenseOffer {
	if w.automationCfg == nil {
		return nil
	}
	offers := make([]LicenseOffer, 0, 2)
	for _, l := range []License{LicenseRoutePlanner, LicenseAutopilot} {
		offer := LicenseOffer{License: l, Price: w.licensePrice(l), PerDay: w.licensePerDay(l), Owned: w.Licenses[string(l)]}
		if l == LicenseAutopilot {
			offer.Requires = LicenseRoutePlanner
		}
		offers = append(offers, offer)
	}
	return offers
}

// BuyLicense purchases an automation capability once for the whole fleet.
func (w *World) BuyLicense(license License) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !knownLicense(license) {
		return fmt.Errorf("unknown licence %q", license)
	}
	if err := w.requireMechanic(MechRoutePlanner, "route planner"); err != nil {
		return err
	}
	if w.automationCfg == nil {
		return errLocked(string(license))
	}
	if w.Licenses[string(license)] {
		return fmt.Errorf("licence %q is already owned", license)
	}
	// Auto-run drives cars that drive-to positions, so the cheaper capability
	// is the prerequisite: buying the autopilot first would be buying the
	// larger half of a licence you cannot use yet.
	if license == LicenseAutopilot && !w.Licenses[string(LicenseRoutePlanner)] {
		return fmt.Errorf("the %s licence requires the %s licence", LicenseAutopilot, LicenseRoutePlanner)
	}
	price := w.licensePrice(license)
	if !w.canSpend(price) {
		return fmt.Errorf("%s licence costs $%d, balance $%d", license, price, w.Ledger.Money)
	}
	if w.Licenses == nil {
		w.Licenses = make(map[string]bool)
	}
	w.recordCash(CashLicense, -price, nil, "", "licence: "+string(license))
	w.Licenses[string(license)] = true
	w.emit(EventLicenseBought, nil, fmt.Sprintf("bought %s licence for $%d", license, price))
	return nil
}

// requireLicense is the guard shared by every automation mutation.
func (w *World) requireLicense(l License, name string) error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.requireMechanic(MechRoutePlanner, "route planner"); err != nil {
		return err
	}
	if !w.hasLicense(l) {
		return errLocked(name + " licence")
	}
	return nil
}

// DriveTo replaces automation and manual inputs with one explicit destination.
func (w *World) DriveTo(carID string, target Position) error {
	if err := w.requireLicense(LicenseRoutePlanner, "route planner"); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if !w.City.Walkable(target) {
		return fmt.Errorf("destination %s is not walkable", target)
	}
	cancelAutomation(car)
	if target != car.Pos {
		car.Stops = []Position{target}
		w.planAutopilot(car, w.autopilotRoutes(car.Pos, car.Class))
	}
	return nil
}

// SetAutoRun follows assigned work; it never assigns orders or tows a car.
func (w *World) SetAutoRun(carID string, enabled bool) error {
	if err := w.requireLicense(LicenseAutopilot, "autopilot"); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	cancelAutomation(car)
	car.AutoRun = enabled
	if enabled {
		w.replanAutoRun(car)
	}
	return nil
}

// CancelDrive stops both a destination and automatic work without unassigning it.
func (w *World) CancelDrive(carID string) error {
	// Either licence can start the intent this cancels.
	if err := w.requireLicense(LicenseRoutePlanner, "route planner"); err != nil {
		if errAuto := w.requireLicense(LicenseAutopilot, "autopilot"); errAuto != nil {
			return err
		}
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	cancelAutomation(car)
	return nil
}

// cancelAutomation discards every driving intent, including the player's
// auto-run instruction. Explicit commands use it: QueueMove overrides
// automation, ClearMoves clears a manual backlog, SetAutoRun(false) and
// CancelDrive switch it off, and DriveTo replaces it with one destination.
func cancelAutomation(car *Car) {
	stopAutopilotLeg(car)
	car.AutoRun = false
}

// stopAutopilotLeg abandons the planned route but keeps auto-run switched on. A
// tow or an unplannable leg interrupts the leg, not the instruction: the car
// keeps driving itself as soon as it can, instead of quietly falling back to
// manual control the player never asked for and may not notice.
func stopAutopilotLeg(car *Car) {
	car.clearMoves()
	car.Stops = nil
	car.AutoCharging = false
	car.clearStandoff()
}

// noteStandoff records one more consecutive refusal on a tile another car holds.
func (c *Car) noteStandoff(tile Position) {
	if c.StuckTile == nil || *c.StuckTile != tile {
		c.StuckTile, c.StuckTicks = &tile, 0
	}
	c.StuckTicks++
}

func (c *Car) clearStandoff() { c.StuckTile, c.StuckTicks = nil, 0 }

// standoffYieldTicks is how many consecutive refusals on one tile make a
// standoff rather than a queue. The car with the higher id then goes around;
// the other keeps its route, so a head-on pair opens up instead of both
// detouring into each other. A blocker with a lower id that is simply parked
// never moves, so after twice as long the car goes around it whatever the ids.
const standoffYieldTicks = 3

// standoffDetour prices a route from the car's tile that avoids the tile it is
// stuck on. It reports false when the car is not in a standoff it should break,
// when no other route reaches the target, or when the detour would spend the
// battery the planned route was cleared for. In every such case the car keeps
// its original route and waits, since the blocker may still leave.
func (w *World) standoffDetour(car *Car, target Position) (autopilotMap, bool) {
	if car.StuckTile == nil || car.StuckTicks < standoffYieldTicks {
		return autopilotMap{}, false
	}
	blocked := false
	lowerBlocker := false
	for _, other := range w.Cars {
		if other != car && other.Pos == *car.StuckTile {
			blocked = true
			lowerBlocker = lowerBlocker || other.ID < car.ID
		}
	}
	if !blocked || (!lowerBlocker && car.StuckTicks < 2*standoffYieldTicks) {
		return autopilotMap{}, false
	}
	routes := w.detourRoutes(car.Pos, car.Class, *car.StuckTile)
	node, ok := routes.get(target)
	if !ok || node.energy+w.chargeReserve(car.Class) > car.Battery {
		return autopilotMap{}, false
	}
	return routes, true
}

// standoffRetreat steps a car aside when it has waited a long time on a tile
// held by a car that is itself stuck and no detour exists. This is the pocket
// case: the occupant of a dead-end tile cannot leave while the cars queueing
// for it fill its exits, and a detour cannot help a car whose destination is
// the occupied tile. The waiting car backs onto any free neighbouring tile; the
// car that has waited longest then takes the gap it leaves.
func (w *World) standoffRetreat(car *Car) (Direction, bool) {
	if car.StuckTile == nil || car.StuckTicks < 2*standoffYieldTicks {
		return "", false
	}
	held := false
	for _, other := range w.Cars {
		if other != car && other.Pos == *car.StuckTile && other.StuckTile != nil {
			held = true
		}
	}
	if !held {
		return "", false
	}
	m := w.prepareRoutes()
	allowed := m.profiles[w.routeProfile(m, &car.Class)].allowed
	for _, dir := range AllDirections {
		next, ok := car.Pos.Neighbour(dir)
		if !ok || next == *car.StuckTile || !w.City.Walkable(next) || !allowed[next.Y*w.City.Width+next.X] {
			continue
		}
		if w.CarsAt(next) < w.City.CarCapacity(next) {
			return dir, true
		}
	}
	return "", false
}

// detourRoutes floods from a tile with one tile removed. It is deliberately
// uncached: the cache is keyed by origin and class, and a standoff is rare.
func (w *World) detourRoutes(from Position, class CarClassConfig, avoid Position) autopilotMap {
	m := w.prepareRoutes()
	allowed := slices.Clone(m.profiles[w.routeProfile(m, &class)].allowed)
	allowed[avoid.Y*w.City.Width+avoid.X] = false
	n := len(m.ground)
	table := &routeTable{
		width: w.City.Width, height: w.City.Height, charging: m.charging,
		distance: make([]int32, n), parent: make([]int32, n), ground: make([]int32, n),
	}
	floodRoutes(w.City, from, allowed, m.ground, table, m.queue)
	routes := autopilotMap{table: table, stepCost: class.StepCost, groundCost: w.classGroundExtra(class)}
	if m.hasStorm {
		routes.stormWorld = w
	}
	return routes
}

// AutomationDailyCost is the fleet-wide licence fee, including pressure costs.
func (w *World) AutomationDailyCost() int {
	if w.automationCfg == nil {
		return 0
	}
	daily := 0
	for _, l := range []License{LicenseRoutePlanner, LicenseAutopilot} {
		if w.hasLicense(l) {
			daily += w.licensePerDay(l)
		}
	}
	return int(math.Ceil(float64(daily) * w.CostMultiplier()))
}

// stepAutopilot runs before movement. Routes deliberately ignore traffic and
// forecasts: a rejected step is spent, then repaired from the actual position.
func (w *World) stepAutopilot() {
	if w.RunOver {
		return
	}
	planner, autopilot := w.hasLicense(LicenseRoutePlanner), w.hasLicense(LicenseAutopilot)
	for _, car := range w.Cars {
		// A car resting after a tow cannot move, so planning a route for it
		// would only fill its queue with steps it cannot take.
		if car.TowCooldownUntil > w.Tick {
			continue
		}
		// Auto-run needs the autopilot; a bare destination needs the planner.
		// A car whose licence is gone drops its intent rather than driving on.
		if (car.AutoRun && !autopilot) || (!car.AutoRun && (car.AutoCharging || len(car.Stops) > 0) && !planner) {
			cancelAutomation(car)
			continue
		}
		reached := false
		for len(car.Stops) > 0 && car.Stops[0] == car.Pos {
			car.Stops = car.Stops[1:]
			reached = true
		}
		if !car.AutoRun && len(car.Stops) == 0 {
			continue
		}
		if !reached && car.pendingMoveCount() > 0 && car.LastReject == RejectNone {
			continue
		}
		if car.AutoRun {
			w.replanAutoRun(car)
		} else {
			w.planAutopilot(car, w.autopilotRoutes(car.Pos, car.Class))
		}
	}
}

type autopilotNode struct {
	parent Position
	dir    Direction
	steps  int
	energy int
}

type autopilotMap struct {
	table      *routeTable
	stepCost   int
	groundCost int
	stormWorld *World
}

func (routes autopilotMap) step(p Position) (autopilotNode, bool) {
	i, ok := routes.table.index(p)
	if !ok || routes.table.distance[i] < 0 {
		return autopilotNode{}, false
	}
	parent := int(routes.table.parent[i])
	node := autopilotNode{
		parent: Position{parent % routes.table.width, parent / routes.table.width},
		steps:  int(routes.table.distance[i]),
		energy: int(routes.table.distance[i])*routes.stepCost + int(routes.table.ground[i])*routes.groundCost,
	}
	switch {
	case p.Y < node.parent.Y:
		node.dir = North
	case p.Y > node.parent.Y:
		node.dir = South
	case p.X > node.parent.X:
		node.dir = East
	case p.X < node.parent.X:
		node.dir = West
	}
	return node, true
}

func (routes autopilotMap) get(p Position) (autopilotNode, bool) {
	node, ok := routes.step(p)
	if !ok || routes.stormWorld == nil || node.steps == 0 {
		return node, ok
	}
	// Follow the cached route without allocating a path or pricing its origin.
	// The cheap step/ground aggregate remains the common no-storm path.
	node.energy = 0
	index, _ := routes.table.index(p)
	for routes.table.distance[index] > 0 {
		tile := Position{index % routes.table.width, index / routes.table.width}
		node.energy += routes.stormWorld.disruptionStepCostFor(tile, routes.stepCost, routes.groundCost)
		index = int(routes.table.parent[index])
	}
	return node, true
}

// A single flood supplies nearest-goal selection, exact tile energy estimates,
// and path reconstruction. The origin is exempt from entry-only closures.
func (w *World) autopilotRoutes(from Position, class CarClassConfig) autopilotMap {
	routes := autopilotMap{
		table: w.cachedRoutes(from, &class), stepCost: class.StepCost,
		groundCost: w.classGroundExtra(class),
	}
	if w.routeCache.hasStorm {
		routes.stormWorld = w
	}
	return routes
}

func (w *World) planAutopilot(car *Car, nodes autopilotMap) {
	car.clearMoves()
	if len(car.Stops) == 0 {
		return
	}
	target := car.Stops[0]
	if detour, ok := w.standoffDetour(car, target); ok {
		nodes = detour
	} else if dir, ok := w.standoffRetreat(car); ok {
		car.QueuedMove = dir
		car.autoStuckAnnounced = ""
		return
	}
	node, ok := nodes.get(target)
	if !ok {
		w.autopilotStuck(car, "destination is unreachable")
		return
	}
	count := min(node.steps, MaxQueuedMoves)
	if count == 0 {
		car.autoStuckAnnounced = ""
		return
	}
	// Walk the far end without storing it: only the first queue-sized prefix
	// belongs in a save, even when a procedural city needs a much longer route.
	pos := target
	for remaining := node.steps; remaining > count; remaining-- {
		node, _ := nodes.step(pos)
		pos = node.parent
	}
	path := make([]Direction, count)
	for i := count - 1; i >= 0; i-- {
		n, _ := nodes.step(pos)
		path[i] = n.dir
		pos = n.parent
	}
	car.QueuedMove = path[0]
	car.MoveQueue = path[1:]
	car.autoStuckAnnounced = ""
}

// autopilotStuck abandons the current leg but keeps auto-run switched on: the
// player asked for a self-driving fleet, so a car that cannot plan this tick
// retries from the next one instead of reverting to manual control nobody
// requested. The first stop of an episode is reported and the repeats it would
// emit every tick are not; planning a route again clears the marker.
func (w *World) autopilotStuck(car *Car, why string) {
	stopAutopilotLeg(car)
	if car.autoStuckAnnounced == why {
		return
	}
	car.autoStuckAnnounced = why
	w.emit(EventAutopilotStuck, car, fmt.Sprintf("%s autopilot waiting: %s", car.Name, why))
}

func nearerAutopilot(a Position, an autopilotNode, b Position, bn autopilotNode) bool {
	if an.steps != bn.steps {
		return an.steps < bn.steps
	}
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	return a.X < b.X
}

func (w *World) nearestAutoCharger(car *Car, nodes autopilotMap, battery int) (Position, bool) {
	var best Position
	var bestNode autopilotNode
	found := false
	for _, pos := range nodes.table.charging {
		node, reachable := nodes.get(pos)
		if !reachable || w.carChargeRate(car, pos) <= 0 || node.energy > battery {
			continue
		}
		if !found || nearerAutopilot(pos, node, best, bestNode) {
			best, bestNode, found = pos, node, true
		}
	}
	return best, found
}

// autoChargeTarget picks where the autopilot recharges. With
// automation.charge_tick_value set it minimises the refill bill (to the
// recharge_to threshold the car leaves at) plus the drive and charging ticks
// valued at that rate, so a cheap fast depot a few tiles farther can beat a
// dear slow charger next door, and a nearby charger beats a long trip home.
// Without it the nearest charging tile wins, as before. Feasibility reserves
// (canCompleteAutoLeg) keep using the nearest tile: that is a safety margin,
// not a destination.
func (w *World) autoChargeTarget(car *Car, nodes autopilotMap) (Position, bool) {
	tickValue := w.automationCfg.ChargeTickValue
	if tickValue <= 0 {
		return w.nearestAutoCharger(car, nodes, car.Battery)
	}
	target := int(math.Ceil(float64(car.Class.MaxBattery) * w.automationCfg.RechargeTo))
	var best Position
	var bestNode autopilotNode
	bestScore := 0.0
	found := false
	for _, pos := range nodes.table.charging {
		node, reachable := nodes.get(pos)
		rate := w.carChargeRate(car, pos)
		if !reachable || rate <= 0 || node.energy > car.Battery {
			continue
		}
		units := max(0, target-(car.Battery-node.energy))
		ticks := node.steps + (units+rate-1)/rate
		score := float64(w.carRefillCost(car, pos, units)) + float64(ticks)*tickValue
		if !found || score < bestScore || (score == bestScore && nearerAutopilot(pos, node, best, bestNode)) {
			best, bestNode, bestScore, found = pos, node, score, true
		}
	}
	return best, found
}

// chargeReserve is the battery a car must still hold once a leg ends, so it can
// always reach a charger afterwards.
//
// charge_margin is counted in STEPS, not battery units. A scooter spends one
// unit per step, but a van spends two and a truck three, so a flat margin of 3
// units was one van step: the autopilot planned to the last drop, then had no
// charge to reach any charger and sat there.
func (w *World) chargeReserve(class CarClassConfig) int {
	margin := w.automationCfg.ChargeMargin
	if margin < 1 {
		margin = 1
	}
	return margin * max(1, class.StepCost)
}

// canCompleteAutoLeg reports whether the car can drive to goal and still reach a
// charger, which is what keeps the autopilot out of the stranded state.
func (w *World) canCompleteAutoLeg(car *Car, goal Position, nodes autopilotMap) bool {
	node, ok := nodes.get(goal)
	if !ok {
		return false
	}
	need := node.energy
	if goal == car.Pos && !w.waitingAt(car, goal) {
		// A parked assignment still needs a real arrival. Budget its short
		// departure and return too, or a nearly empty car can strand itself
		// despite the ordinary goal-to-charger reserve.
		neighbor, found := w.autoRevisitNeighbor(car, nodes)
		if !found {
			return false
		}
		need += w.disruptionMoveCost(neighbor, car.Class) + w.disruptionMoveCost(goal, car.Class)
	}
	if w.carChargeRate(car, goal) <= 0 {
		returnRoutes := nodes
		if goal != car.Pos {
			returnRoutes = w.autopilotRoutes(goal, car.Class)
		}
		charger, found := w.nearestAutoCharger(car, returnRoutes, car.Class.MaxBattery)
		if !found {
			return false
		}
		chargerNode, _ := returnRoutes.get(charger)
		need += chargerNode.energy
	}
	return need+w.chargeReserve(car.Class) <= car.Battery
}

func (w *World) replanAutoRun(car *Car) {
	if !car.AutoCharging && !w.automationCfg.IdleReturnDepot {
		hasWork := false
		for _, order := range w.Orders {
			if order.AssignedCar == car.ID && (order.State == OrderAssigned || order.State == OrderPickedUp) {
				hasWork = true
				break
			}
		}
		if !hasWork {
			car.Stops = nil
			car.clearMoves()
			return
		}
	}
	threshold := int(math.Ceil(float64(car.Class.MaxBattery) * w.automationCfg.RechargeTo))
	if car.AutoCharging && w.City.ChargingAt(car.Pos) && w.carChargeRate(car, car.Pos) > 0 {
		if car.Battery < threshold {
			car.Stops = nil
			car.clearMoves()
			return
		}
		car.AutoCharging = false
	}
	nodes := w.autopilotRoutes(car.Pos, car.Class)
	if car.AutoCharging {
		w.planAutoCharge(car, nodes)
		return
	}
	goal, hasWork, ok := w.autoWorkGoal(car, nodes)
	if !ok {
		// Nothing this car claims can be routed at all. Hand the work back so
		// another vehicle can serve it, and let this one keep auto-run and pick
		// up different work rather than sitting wedged on an impossible order.
		w.autopilotStuck(car, "assigned work is unreachable")
		w.releaseAssignedOrders(car)
		return
	}
	if !hasWork {
		car.Stops = nil
		car.clearMoves()
		return
	}
	if !w.canCompleteAutoLeg(car, goal, nodes) {
		if w.carChargeRate(car, car.Pos) > 0 && car.Full() {
			w.autopilotStuck(car, "route exceeds battery capacity")
			return
		}
		w.planAutoCharge(car, nodes)
		return
	}
	car.Stops = []Position{goal}
	if goal == car.Pos {
		// Kitchen pickup is an arrival interaction. An assignment made while
		// already parked must leave and return, unless a prior arrival granted
		// permission to wait for preparation.
		if w.waitingAt(car, goal) {
			car.clearMoves()
			return
		}
		if next, found := w.autoRevisitNeighbor(car, nodes); found {
			car.Stops = []Position{next, goal}
		}
		if len(car.Stops) == 1 {
			w.autopilotStuck(car, "cannot leave and revisit the pickup or dropoff")
			return
		}
	}
	w.planAutopilot(car, nodes)
}

func (w *World) planAutoCharge(car *Car, nodes autopilotMap) {
	charger, ok := w.autoChargeTarget(car, nodes)
	if !ok {
		// Nothing within reach: the car cannot recover by driving, so bring it
		// in instead of leaving it parked. An idle car that will never move looks
		// exactly like one waiting for work, and the fleet quietly loses it.
		w.autopilotStuck(car, "no charging tile within battery range")
		if err := w.Tow(car.ID); err != nil {
			return
		}
		return
	}
	car.AutoCharging = true
	car.Stops = []Position{charger}
	w.planAutopilot(car, nodes)
}

// autoWorkGoal chooses one task at a time, so a pickup, expiry, or new assignment
// is reflected at the next stop. ReadyTick does not exclude a kitchen: arrival
// establishes the engine's preparation wait instead of wandering until ready.
func (w *World) autoWorkGoal(car *Car, nodes autopilotMap) (Position, bool, bool) {
	var pickup, cargo *Order
	var pickupPos, cargoPos Position
	unreachable := false
	for _, order := range w.Orders {
		if order.AssignedCar != car.ID || (order.State != OrderAssigned && order.State != OrderPickedUp) {
			continue
		}
		if order.State == OrderPickedUp {
			customer, found := w.customerByID(order.CustomerID)
			if !found {
				unreachable = true
				continue
			}
			if cargo == nil || autoDeliveryBefore(order, cargo) {
				cargo, cargoPos = order, customer.Pos
			}
			continue
		}
		kitchen, found := w.kitchenByID(order.KitchenID)
		if !found {
			unreachable = true
			continue
		}
		node, reachable := nodes.get(kitchen.Pos)
		if !reachable {
			unreachable = true
			continue
		}
		pickupNode, _ := nodes.get(pickupPos)
		if pickup == nil || (string(order.Kind) == "cold" && string(pickup.Kind) != "cold") ||
			((string(order.Kind) == "cold") == (string(pickup.Kind) == "cold") &&
				(node.steps < pickupNode.steps || (node.steps == pickupNode.steps && order.ID < pickup.ID))) {
			pickup, pickupPos = order, kitchen.Pos
		}
	}
	if cargo != nil && (string(cargo.Kind) == "cold" || pickup == nil) {
		_, reachable := nodes.get(cargoPos)
		return cargoPos, true, reachable
	}
	if pickup != nil {
		return pickupPos, true, true
	}
	if unreachable {
		return Position{}, true, false
	}
	if w.automationCfg.IdleReturnDepot {
		var best Position
		found := false
		var bestNode autopilotNode
		for _, depot := range w.City.Depots {
			if node, reachable := nodes.get(depot.Pos); reachable && (!found || nearerAutopilot(depot.Pos, node, best, bestNode)) {
				best, bestNode, found = depot.Pos, node, true
			}
		}
		return best, found && best != car.Pos, found
	}
	return Position{}, false, true
}

func autoDeliveryBefore(a, b *Order) bool {
	if (string(a.Kind) == "cold") != (string(b.Kind) == "cold") {
		return string(a.Kind) == "cold"
	}
	if a.DeadlineTick != b.DeadlineTick {
		return a.DeadlineTick < b.DeadlineTick
	}
	return a.ID < b.ID
}

func (w *World) autoRevisitNeighbor(car *Car, nodes autopilotMap) (Position, bool) {
	for _, dir := range AllDirections {
		next, _ := car.Pos.Neighbour(dir)
		if _, exists := nodes.get(next); exists && w.RouteWalkable(next) {
			return next, true
		}
	}
	return Position{}, false
}
