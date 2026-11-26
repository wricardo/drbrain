package engine

import (
	"fmt"
	"math"
)

// License is a purchased automation capability, separate from its tier unlock.
type License string

const (
	LicenseRoutePlanner License = "route_planner"
	LicenseDispatcher   License = "dispatcher"
)

// BuyLicense purchases an automation capability once for the whole fleet.
func (w *World) BuyLicense(license License) error {
	if err := w.guard(); err != nil {
		return err
	}
	switch license {
	case LicenseRoutePlanner:
		if err := w.requireMechanic(MechRoutePlanner, "route planner"); err != nil {
			return err
		}
	case LicenseDispatcher:
		if err := w.requireMechanic(MechDispatcher, "dispatcher"); err != nil {
			return err
		}
		if w.automationCfg == nil || w.automationCfg.MaxRules <= 0 {
			return errLocked("dispatcher")
		}
	default:
		return fmt.Errorf("unknown licence %q", license)
	}
	if w.automationCfg == nil {
		return errLocked(string(license))
	}
	if w.Licenses[string(license)] {
		return fmt.Errorf("licence %q is already owned", license)
	}
	price := w.automationCfg.RoutePlannerPrice
	if license == LicenseDispatcher {
		price = w.automationCfg.DispatcherPrice
	}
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

func (w *World) requireRoutePlanner() error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.requireMechanic(MechRoutePlanner, "route planner"); err != nil {
		return err
	}
	if w.automationCfg == nil || !w.Licenses[string(LicenseRoutePlanner)] {
		return errLocked("route planner licence")
	}
	return nil
}

// DriveTo replaces automation and manual inputs with one explicit destination.
func (w *World) DriveTo(carID string, target Position) error {
	if err := w.requireRoutePlanner(); err != nil {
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
	if err := w.requireRoutePlanner(); err != nil {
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
	if err := w.requireRoutePlanner(); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	cancelAutomation(car)
	return nil
}

// cancelAutomation discards every driving intent. QueueMove calls it only when
// overriding automation; ClearMoves and Tow also use it for manual backlogs.
func cancelAutomation(car *Car) {
	car.clearMoves()
	car.Stops = nil
	car.AutoRun = false
	car.AutoCharging = false
}

// AutomationDailyCost is the fleet-wide licence fee, including pressure costs.
func (w *World) AutomationDailyCost() int {
	if w.automationCfg == nil {
		return 0
	}
	daily := 0
	if w.Unlocked(MechRoutePlanner) && w.Licenses[string(LicenseRoutePlanner)] {
		daily += w.automationCfg.RoutePlannerPerDay
	}
	if w.Unlocked(MechDispatcher) && w.automationCfg.MaxRules > 0 && w.Licenses[string(LicenseDispatcher)] {
		daily += w.automationCfg.DispatcherPerDay
	}
	return int(math.Ceil(float64(daily) * w.CostMultiplier()))
}

// stepAutopilot runs before movement. Routes deliberately ignore traffic and
// forecasts: a rejected step is spent, then repaired from the actual position.
func (w *World) stepAutopilot() {
	if w.RunOver {
		return
	}
	if w.automationCfg == nil || !w.Unlocked(MechRoutePlanner) || !w.Licenses[string(LicenseRoutePlanner)] {
		for _, car := range w.Cars {
			if car.AutoRun || car.AutoCharging || len(car.Stops) > 0 {
				cancelAutomation(car)
			}
		}
		return
	}
	for _, car := range w.Cars {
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
		node.energy += routes.stormWorld.disruptionStepCost(tile, routes.stepCost)
		index = int(routes.table.parent[index])
	}
	return node, true
}

// A single flood supplies nearest-goal selection, exact tile energy estimates,
// and path reconstruction. The origin is exempt from entry-only closures.
func (w *World) autopilotRoutes(from Position, class CarClassConfig) autopilotMap {
	routes := autopilotMap{
		table: w.cachedRoutes(from, &class), stepCost: class.StepCost,
		groundCost: w.City.GroundExtraStepCost,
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
	node, ok := nodes.get(target)
	if !ok {
		w.autopilotStuck(car, "destination is unreachable")
		return
	}
	count := min(node.steps, MaxQueuedMoves)
	if count == 0 {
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
}

func (w *World) autopilotStuck(car *Car, why string) {
	cancelAutomation(car)
	w.emit(EventAutopilotStuck, car, fmt.Sprintf("%s autopilot stopped: %s", car.Name, why))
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

func (w *World) nearestAutoCharger(nodes autopilotMap, battery int) (Position, bool) {
	var best Position
	var bestNode autopilotNode
	found := false
	for _, pos := range nodes.table.charging {
		node, reachable := nodes.get(pos)
		if !reachable || w.chargeRate(pos) <= 0 || node.energy > battery {
			continue
		}
		if !found || nearerAutopilot(pos, node, best, bestNode) {
			best, bestNode, found = pos, node, true
		}
	}
	return best, found
}

// canCompleteAutoLeg reserves enough battery to reach a charging tile after
// the next task, rather than just enough to strand the car at its customer.
func (w *World) canCompleteAutoLeg(car *Car, goal Position, nodes autopilotMap) bool {
	node, ok := nodes.get(goal)
	if !ok {
		return false
	}
	need := node.energy
	if goal == car.Pos && (car.WaitingAt == nil || *car.WaitingAt != car.Pos) {
		// A parked assignment still needs a real arrival. Budget its short
		// departure and return too, or a nearly empty car can strand itself
		// despite the ordinary goal-to-charger reserve.
		neighbor, found := w.autoRevisitNeighbor(car, nodes)
		if !found {
			return false
		}
		need += w.disruptionMoveCost(neighbor, car.Class) + w.disruptionMoveCost(goal, car.Class)
	}
	if w.chargeRate(goal) <= 0 {
		returnRoutes := nodes
		if goal != car.Pos {
			returnRoutes = w.autopilotRoutes(goal, car.Class)
		}
		charger, found := w.nearestAutoCharger(returnRoutes, car.Class.MaxBattery)
		if !found {
			return false
		}
		chargerNode, _ := returnRoutes.get(charger)
		need += chargerNode.energy
	}
	return need+w.automationCfg.ChargeMargin <= car.Battery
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
	if car.AutoCharging && w.City.ChargingAt(car.Pos) && w.chargeRate(car.Pos) > 0 {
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
		w.autopilotStuck(car, "assigned work is unreachable")
		return
	}
	if !hasWork {
		car.Stops = nil
		car.clearMoves()
		return
	}
	if !w.canCompleteAutoLeg(car, goal, nodes) {
		if w.chargeRate(car.Pos) > 0 && car.Full() {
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
		if car.WaitingAt != nil && *car.WaitingAt == car.Pos {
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
	charger, ok := w.nearestAutoCharger(nodes, car.Battery)
	if !ok {
		w.autopilotStuck(car, "no charging tile within battery range")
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
