package engine

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// OrderState is where an order is in its lifecycle.
//
// PENDING     raised by a customer, nobody has taken it
// ASSIGNED    a car is expected to collect it
// PICKED_UP   the assigned car holds it and is heading for the customer
// DONE        delivered
// EXPIRED     the deadline passed before delivery
// DECLINED    refused before pickup
type OrderState string

const (
	OrderPending  OrderState = "pending"
	OrderAssigned OrderState = "assigned"
	OrderPickedUp OrderState = "picked_up"
	OrderDone     OrderState = "done"
	OrderExpired  OrderState = "expired"
	OrderDeclined OrderState = "declined"
	OrderSpoiled  OrderState = "spoiled"
)

// Terminal reports whether an order has finished.
func (s OrderState) Terminal() bool {
	return s == OrderDone || s == OrderExpired || s == OrderDeclined || s == OrderSpoiled
}

// Order is one delivery job.
//
// The assignment is advisory in the sense that the player chooses which car,
// but once assigned only that car may collect it. That keeps "who is carrying
// what" unambiguous with several cars on the road.
type Order struct {
	// ID is stable for the session and is what commands, cargo and ledger rows
	// reference.
	ID string
	// Item is an item id from CityConfig.Items; the display label is separate.
	Item string
	// Kind selects lifecycle rules; missing kinds in old saves are standard.
	Kind OrderKind `json:"kind,omitempty"`
	// KitchenID is the authored pickup site; CustomerID is the authored
	// dropoff site.
	KitchenID  string
	CustomerID string

	// Quantity is how many boxes the customer asked for, and it is what makes
	// vehicle class a routing decision rather than a cosmetic upgrade: a
	// forty-box catering order simply does not fit in a scooter. Demand may
	// exceed the current fleet on purpose; the order stays pending until a
	// capable car exists, which is the pressure to upgrade.
	Quantity int

	// CreatedTick is when the customer raised the order. DeadlineTick is the
	// on-time cutoff; the first assignment can extend it but never shortens it.
	CreatedTick  int64
	DeadlineTick int64
	// ReadyTick is the kitchen's committed preparation completion time.
	ReadyTick int64 `json:"ready_tick,omitempty"`
	// ScheduledLeadTicks is the announced lead, independent of kitchen delays.
	ScheduledLeadTicks int64 `json:"scheduled_lead_ticks,omitempty"`
	// SpoilTick is the last safe cargo tick; spoil occurs strictly after it.
	PickedUpTick int64  `json:"picked_up_tick,omitempty"`
	SpoilTick    int64  `json:"spoil_tick,omitempty"`
	BatchID      string `json:"batch_id,omitempty"`
	// BatchBonusShare pins the all-on-time quote for historical snapshots.
	BatchBonusShare float64 `json:"batch_bonus_share,omitempty"`

	// DeadlineQuoted records that an assignment has already re-quoted
	// DeadlineTick from a car's position. Only the first commitment gets that
	// fresh window: re-quoting on every assignment let a client re-assign each
	// tick and walk the deadline forward with the clock, keeping an order alive
	// forever without driving.
	DeadlineQuoted bool `json:"deadline_quoted,omitempty"`

	// Guaranteed marks an order promised under the guarantee lever: more pay on
	// time, a doubled fine and satisfaction loss if it slips.
	Guaranteed bool `json:"guaranteed,omitempty"`

	// Reward is the full on-time payment; a late delivery pays
	// OrdersConfig.LatePayMultiplier of it. Penalty is the cash fine charged on
	// expiry (recorded as CashOrderFine), not the reputation loss.
	Reward  int
	Penalty int
	// StandardReward retains the spawn-time quote before kind premiums.
	StandardReward int `json:"standard_reward,omitempty"`

	// AssignedCar is the one car allowed to collect the order ("" while
	// pending). State is the lifecycle position.
	AssignedCar string
	State       OrderState

	// DeliveredTick is when the dropoff happened; Paid is what was actually
	// paid (late deliveries pay less than Reward). Late is set when the
	// delivery landed after DeadlineTick.
	DeliveredTick int64
	Paid          int
	Late          bool

	// DeclinedTick is when the player refused the order. State disambiguates
	// a decline at tick zero from an order that has never been declined.
	DeclinedTick int64 `json:"declined_tick,omitempty"`
}

// Boxes is the hold space this order occupies.
//
// It normalises a missing quantity to one box. That is not defensive
// padding: saves written before quantities existed store orders with no size,
// and a zero would let a car carry an unbounded number of them.
func (o *Order) Boxes() int {
	if o.Quantity <= 0 {
		return 1
	}
	return o.Quantity
}

// TicksLeft is the remaining time before the deadline.
//
// It is signed: an overdue order that has not been swept yet reports a
// negative number rather than clamping to zero, so a client can tell "due
// this tick" from "already missed".
func (o *Order) TicksLeft(now int64) int64 { return o.DeadlineTick - now }

// Expired reports whether the deadline has passed at tick now.
//
// Strictly greater: an order is NOT expired during the tick its deadline names,
// so a delivery landing exactly on deadlineTick still counts as on time. Off by
// one here silently turns the last-chance tick into a failure.
func (o *Order) Expired(now int64) bool { return now > o.DeadlineTick }

// OpenOrders returns orders whose state is still live.
//
// Note the distinction: this is state-based, NOT deadline-based. An order whose
// deadline has already passed but which the tick loop has not swept yet is
// still included, even though Order.Expired(now) reports true for it. Verified:
// forcing DeadlineTick to now-50 leaves the order in OpenOrders while Expired
// returns true.
//
// That window is one tick wide in normal play (spawnOrders then expireOrders in
// the same Advance), so callers gating on "how much work is outstanding" get the
// value the spawner sees. A caller asking "is this order still deliverable"
// must check Expired as well — an overdue-but-unswept order is not.
func (w *World) OpenOrders() []*Order {
	var out []*Order
	for _, o := range w.Orders {
		if !o.State.Terminal() {
			out = append(out, o)
		}
	}
	return out
}

// OrdersList returns every order, newest first, in a stable order.
//
// It copies rather than aliasing w.Orders because the tick loop appends to that
// slice: handing the live slice to a caller would let a read race with a spawn.
// Ties on CreatedTick break by id, so two orders raised on the same tick always
// list in the same order.
func (w *World) OrdersList() []*Order {
	out := make([]*Order, len(w.Orders))
	copy(out, w.Orders)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedTick != out[j].CreatedTick {
			return out[i].CreatedTick > out[j].CreatedTick
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// ActiveOrderCount is the number of orders whose state is still live.
// See OpenOrders for why this is not "orders before their deadline".
func (w *World) ActiveOrderCount() int { return len(w.OpenOrders()) }

// Order returns the live order with the given id, not a copy. Mutating it
// changes the world; on a running session, do it inside Session.Do.
func (w *World) Order(id string) (*Order, bool) {
	for _, o := range w.Orders {
		if o.ID == id {
			return o, true
		}
	}
	return nil, false
}

// reservedBoxes sums the hold space promised to orders assigned to carID but
// not yet picked up. exceptOrderID lets AssignOrder re-check a car without
// counting the order it is assigning.
func (w *World) reservedBoxes(carID, exceptOrderID string) int {
	total := 0
	for _, o := range w.Orders {
		if o.State == OrderAssigned && o.AssignedCar == carID && o.ID != exceptOrderID {
			total += o.Boxes()
		}
	}
	return total
}

// AssignOrder points an order at a car. Only PENDING orders can be assigned,
// and only before their deadline: the tick loop sweeps overdue orders one tick
// after they pass, so a state-only check would let a client claim an already
// late order in that window and, worse, refresh its deadline into the future.
//
// The FIRST assignment refreshes the deadline. The spawn-time deadline assumes
// a free courier, but with one car an order often appears while the fleet is
// busy, so judging it against the moment it was raised punishes the player for
// the spawner's timing rather than for their driving. Once a courier commits,
// the clock restarts from a fresh route estimate. Orders still have a spawn
// deadline, so they age out if nobody ever claims them.
//
// Later assignments keep the deadline they have. Re-quoting on every call let a
// client re-assign each tick and walk the deadline forward with the clock — an
// order kept alive forever without a car moving. UnassignOrder does not reset
// the deadline either, so unassign/assign cannot rebuild that loop.
//
// Capacity is enforced here as well as at pickup: the order must fit beside the
// boxes the car already carries and the boxes promised to its other assigned
// orders, so a car can be given several orders only while their total fits.
func (w *World) AssignOrder(orderID, carID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	o, car, err := w.orderAndCar(orderID, carID)
	if err != nil {
		return err
	}
	if err := w.checkAssign(o, car); err != nil {
		return err
	}
	if o.BatchID != "" {
		w.assignBatch(o, car)
		return nil
	}
	o.AssignedCar = carID
	o.State = OrderAssigned

	// Re-quote the deadline from this car's actual position, so the window
	// measures the drive rather than the queue — but only on the order's first
	// commitment. `DeadlineQuoted` is persisted, so the one quote also survives
	// a save/load and cannot be farmed by rehydrating.
	//
	// This only ever EXTENDS. `fresh` is applied when it is later than the
	// current deadline, so assigning a car that already sits next to the
	// kitchen cannot pull in a deadline the player was already shown. Verified:
	// an order forced to +999 ticks still reads +999 after assignment. Do not
	// "fix" this into an unconditional assignment — shortening a quoted
	// deadline retroactively is the kind of thing players read as a bug.
	if !o.DeadlineQuoted {
		if deadline, ok := w.AssignmentDeadline(o, car.Pos); ok {
			o.DeadlineTick = deadline
			o.DeadlineQuoted = true
		}
	}
	// Assignment turns on auto-run, so "assign" and "go collect it" are one
	// action instead of two mutations that callers forget to pair.
	//
	// Only when the car does not already have it: `SetAutoRun` cancels the
	// automation first, which would throw away a plan the car is mid-way
	// through. Assigning the same order twice, or adding a second order to a
	// busy auto-run car, must not interrupt the drive.
	//
	// Gated exactly like SetAutoRun, so a session without the licence keeps the
	// manual behaviour it had: ErrLocked here is silence, not an error, because
	// the assignment itself succeeded.
	if !car.AutoRun && w.autoRunAvailable() {
		car.AutoRun = true
		w.replanAutoRun(car)
	}
	return nil
}

func (w *World) orderAndCar(orderID, carID string) (*Order, *Car, error) {
	o, ok := w.Order(orderID)
	if !ok {
		return nil, nil, fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	car, ok := w.Car(carID)
	if !ok {
		return nil, nil, fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	return o, car, nil
}

// checkAssign is every refusal AssignOrder can give, without changing
// anything. AssignQuote uses it too, so a quote cannot call an assignment
// valid that the assignment would refuse.
func (w *World) checkAssign(o *Order, car *Car) error {
	// A stranded car cannot drive, so promising it work only hides the refusals
	// until pickup. Tow it first; a flat car standing on a charger is CHARGING,
	// not stranded, and may still be assigned because it can recover by itself.
	if car.State(w.City) == CarStranded {
		return fmt.Errorf("%s is stranded: tow it to a depot before assigning work", car.Name)
	}
	if o.BatchID != "" {
		return w.checkBatchAssign(o, car)
	}
	switch o.State {
	case OrderDone, OrderExpired, OrderDeclined, OrderSpoiled:
		return fmt.Errorf("order %q is already %s", o.ID, o.State)
	case OrderPickedUp:
		return fmt.Errorf("order %q is already in %s", o.ID, o.AssignedCar)
	}
	// Deadline, not just state: expireOrders runs inside Advance, so between
	// ticks there is a one-tick window where Expired(now) is true while the
	// state is still PENDING. Assigning there would extend the deadline below
	// and hand the player a fresh window for an order they already missed.
	if o.Expired(w.Tick) {
		return fmt.Errorf("order %q has passed its deadline", o.ID)
	}
	// An order belongs to one car at a time; reassigning back to PENDING is
	// done with UnassignOrder.
	if o.State == OrderAssigned && o.AssignedCar != car.ID {
		return fmt.Errorf("order %q is assigned to %s", o.ID, o.AssignedCar)
	}
	// Capacity is reserved by assignment: boxes promised to orders already
	// assigned to this car but not yet collected count against the hold, so a
	// player cannot stack more work on a car than it could ever pick up and
	// only find out at the kitchen. Re-assigning the same order to the same
	// car is a no-op that must still succeed, hence the skip.
	rules := rulesForKind(o.EffectiveKind())
	if rules == nil {
		return fmt.Errorf("unsupported order kind %q", o.EffectiveKind())
	}
	return rules.canAssign(w, o, car)
}

// autoRunAvailable reports whether the autopilot is unlocked and licensed.
// It is the guard shared by SetAutoRun and the implicit enable done on
// assignment, so the two can never disagree about when driving is allowed.
func (w *World) autoRunAvailable() bool { return w.hasLicense(LicenseAutopilot) }

// AssignmentDeadline quotes the first commitment without changing the order.
// Planners use the same preparation and kind rules as the eventual assignment.
//
// A car already standing on the pickup tile still owes the out-and-back the
// arrival rule forces, so its approach is pickupDetourSteps rather than zero.
// The order is uncommitted here, so no registered wait can cover it yet.
func (w *World) AssignmentDeadline(o *Order, from Position) (int64, bool) {
	if o.DeadlineQuoted {
		return o.DeadlineTick, true
	}
	kitchen, ok := w.kitchenByID(o.KitchenID)
	if !ok {
		return o.DeadlineTick, false
	}
	customer, ok := w.customerByID(o.CustomerID)
	if !ok {
		return o.DeadlineTick, false
	}
	detour := 0
	if from == kitchen.Pos {
		detour = pickupDetourSteps
	}
	window := w.kindDeadlineWindow(o, w.estimateFrom(from, kitchen.Pos, customer.Pos, o.ReadyTick, detour))
	return max(o.DeadlineTick, w.Tick+window), true
}

// UnassignOrder releases an ASSIGNED order back to PENDING and clears its car.
// Only ASSIGNED is accepted: a PICKED_UP order is already in a car's hold, and
// a pending or terminal order returns an error. The deadline and penalty are
// not reset, so the order keeps ageing from its original clock.
func (w *World) UnassignOrder(orderID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	o, ok := w.Order(orderID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	if o.BatchID != "" {
		return w.unassignBatch(o)
	}
	if o.State != OrderAssigned {
		return fmt.Errorf("order %q is %s, not assigned", orderID, o.State)
	}
	o.AssignedCar = ""
	o.State = OrderPending
	return nil
}

// ReassignOrder moves an ASSIGNED order to another car in one step. If the new
// car cannot take it, the original assignment is restored, unlike
// UnassignOrder followed by AssignOrder, which can leave the work in the
// pending pool when the second call fails. The deadline never moves:
// reassignment is not a fresh commitment. A batch's uncollected members move
// together, because they share one car.
func (w *World) ReassignOrder(orderID, carID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	o, ok := w.Order(orderID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	switch o.State {
	case OrderAssigned:
	case OrderPickedUp:
		return fmt.Errorf("order %q has cargo on board: deliver it or let it expire", orderID)
	default:
		return fmt.Errorf("order %q is %s, not assigned", orderID, o.State)
	}
	if o.AssignedCar == carID {
		return nil
	}
	if o.BatchID != "" {
		return w.reassignBatch(o, carID)
	}
	priorCar, priorState := o.AssignedCar, o.State
	priorDeadline, priorQuoted := o.DeadlineTick, o.DeadlineQuoted
	o.AssignedCar, o.State = "", OrderPending
	if err := w.AssignOrder(orderID, carID); err != nil {
		o.AssignedCar, o.State = priorCar, priorState
		o.DeadlineTick, o.DeadlineQuoted = priorDeadline, priorQuoted
		return err
	}
	return nil
}

// reassignBatch moves every uncollected member of a batch to carID, restoring
// each member's assignment and deadline quote if the new car refuses it.
func (w *World) reassignBatch(selected *Order, carID string) error {
	type member struct {
		order          *Order
		car            string
		state          OrderState
		deadline       int64
		deadlineQuoted bool
	}
	var before []member
	for _, o := range w.Orders {
		if o.BatchID != selected.BatchID || o.State.Terminal() || o.State == OrderPickedUp {
			continue
		}
		before = append(before, member{o, o.AssignedCar, o.State, o.DeadlineTick, o.DeadlineQuoted})
	}
	if err := w.UnassignOrder(selected.ID); err != nil {
		return err
	}
	if err := w.AssignOrder(selected.ID, carID); err != nil {
		for _, m := range before {
			m.order.AssignedCar, m.order.State = m.car, m.state
			m.order.DeadlineTick, m.order.DeadlineQuoted = m.deadline, m.deadlineQuoted
		}
		return err
	}
	return nil
}

// DeclineOrder refuses work before pickup unless its kitchen is exclusive.
// AssignedCar remains as history; terminal orders reserve no capacity.
func (w *World) DeclineOrder(orderID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.requireMechanic(MechDecline, "decline"); err != nil {
		return err
	}
	o, ok := w.Order(orderID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	if w.exclusiveKitchen(o.KitchenID) {
		return fmt.Errorf("kitchen %q is under an exclusive contract: its orders cannot be declined", o.KitchenID)
	}
	if o.BatchID != "" {
		return w.declineBatch(o)
	}
	switch o.State {
	case OrderPending, OrderAssigned:
	case OrderPickedUp:
		return fmt.Errorf("order %q has cargo on board: deliver it or let it expire", orderID)
	default:
		return fmt.Errorf("order %q is already %s", orderID, o.State)
	}
	w.declineSingleOrder(o)
	return nil
}

func (w *World) declineSingleOrder(o *Order) {
	o.State = OrderDeclined
	o.DeclinedTick = w.Tick
	w.recordOutcome(o, OutcomeDeclined)
	if cu, ok := w.customerByID(o.CustomerID); ok {
		w.advanceCooldown(cu, o.Item)
	}
	var car *Car
	if o.AssignedCar != "" {
		car, _ = w.Car(o.AssignedCar)
	}
	w.emit(EventDeclined, car, fmt.Sprintf("Declined %s for %s", w.itemLabel(o.Item), o.CustomerID))
}

// resolveTileInteractions runs pickups and dropoffs for a car that has just
// stepped onto a tile. Called from the tick, after the move landed.
//
// Pickup is automatic: stepping onto the kitchen with the order assigned to
// you and space in the car collects it. Requiring a separate pickup call would
// double the API traffic for every delivery without adding a decision.
func (w *World) resolveTileInteractions(car *Car) {
	// Pickup.
	if k, ok := w.City.KitchenAt(car.Pos); ok && !w.KitchenOnStrike(k.ID) {
		w.pickupAtKitchen(car, k, nil)
	}

	// Dropoff.
	//
	// Every order for this customer is delivered in one pass: standing at the
	// address with three orders is one arrival, not three. The loop rebuilds
	// the cargo slice rather than mutating it in place, because removing while
	// ranging would skip the next order.
	if cu, ok := w.City.CustomerAt(car.Pos); ok {
		kept := car.Cargo[:0]
		for _, orderID := range car.Cargo {
			o, found := w.Order(orderID)
			if !found || o.CustomerID != cu.ID || o.State != OrderPickedUp {
				kept = append(kept, orderID)
				continue
			}
			// Spoil is swept after dropoffs, but cargo beyond its safe tick
			// cannot turn into a successful delivery during that sweep.
			if o.EffectiveKind() == KindCold && w.Unlocked(MechColdChain) && w.Tick > o.SpoilTick {
				kept = append(kept, orderID)
				continue
			}
			car.cargoBoxes -= o.Boxes()
			w.completeOrder(car, o, cu)
		}
		car.Cargo = kept
		if car.cargoBoxes < 0 {
			car.cargoBoxes = 0
		}
	}
}

// pickupAtKitchen collects the orders assigned to car at k. A nil only means
// the car has just stepped onto the tile, so every assigned order is fair game.
// A non-nil only names the orders a registered arrival covers: a car waiting
// for preparation releases just those, so work assigned to it after it parked
// still needs an arrival of its own.
func (w *World) pickupAtKitchen(car *Car, k Kitchen, only []string) {
	for _, o := range w.OpenOrders() {
		if o.State != OrderAssigned || o.AssignedCar != car.ID || o.KitchenID != k.ID {
			continue
		}
		if only != nil && !slices.Contains(only, o.ID) {
			continue
		}
		rules := rulesForKind(o.EffectiveKind())
		if rules == nil || !rules.onPickup(w, o, car) {
			continue
		}
		w.emit(EventPickedUp, car,
			fmt.Sprintf("%s picked up %d× %s from %s", car.Name, o.Boxes(), w.itemLabel(o.Item), k.Name))
	}
}

// completeOrder settles payment and counters for a delivered order.
//
// Pay is quoted reward times the customer's district service factor. Global
// reputation is only a display aggregate; late dropoffs still pay less.
func (w *World) completeOrder(car *Car, o *Order, cu Customer) {
	rules := rulesForKind(o.EffectiveKind())
	if rules != nil {
		rules.onComplete(w, o, car, cu)
	}
}

func (w *World) settleOrder(car *Car, o *Order, cu Customer) {
	o.State = OrderDone
	o.DeliveredTick = w.Tick

	late := o.Expired(w.Tick)
	pay := o.Reward
	kind := CashDelivery
	if late {
		pay = int(math.Round(float64(w.kindLateReward(o)) * w.ordersCfg.LatePayMultiplier))
		o.Late = true
		kind = CashLateDelivery
	}
	pay = w.adjustPay(o, pay)
	// Tips use the relationship before this delivery's outcome, not the bonus
	// satisfaction it earns. A first delivery at Start cannot tip itself.
	tip := 0
	if !late {
		tip = w.customerTip(cu.ID, o.Reward)
	}
	o.Paid = pay

	w.recordCash(kind, pay, car, o.ID,
		fmt.Sprintf("%s to %s", w.itemLabel(o.Item), cu.Name))
	// A guarantee pays extra only when it was honoured: a late delivery keeps
	// its reduced pay and earns no bonus, which is what makes the promise a bet.
	if !late && o.Guaranteed {
		if bonus := w.guaranteeBonus(pay); bonus > 0 {
			w.recordCash(CashGuaranteeBonus, bonus, car, o.ID, "guarantee honoured")
			pay += bonus
		}
	}
	// A surged district pays more per order out of it, on the same terms.
	if bonus := w.surgeBonus(o, pay); bonus > 0 {
		w.recordCash(CashSurgeBonus, bonus, car, o.ID, "surge bonus")
		pay += bonus
	}
	if tip > 0 {
		w.recordCash(CashTip, tip, car, o.ID, "tip from "+cu.Name)
		pay += tip
		o.Paid = pay
	}
	// A gig driver takes a share of the delivery pay, deducted as its own row so
	// the fleet's per-car P&L shows what the gig actually cost. The share is of
	// the pay the order earned, not of a tip: a tip is the customer's thanks for
	// the service, and the driver already earned the fare.
	if share := w.gigPayShare(car, pay-tip); share > 0 {
		w.recordCash(CashGigShare, -share, car, o.ID, "gig driver share")
	}
	w.Ledger.MoneyEarned += pay
	if late {
		w.recordOutcome(o, OutcomeLate)
	} else {
		w.recordOutcome(o, OutcomeOnTime)
	}

	// The cooldown starts again when the customer leaves, not only when the
	// order was raised. A slow delivery would otherwise leave the site eligible
	// the moment its order completes, so the same address could pop back on the
	// very next tick; now it always rests for its interval first.
	w.advanceCooldown(cu, o.Item)

	note := ""
	if late {
		note = " (late)"
	}
	w.emit(EventDelivered, car, fmt.Sprintf("%s delivered %s to %s +$%d%s",
		car.Name, w.itemLabel(o.Item), cu.Name, pay, note))
}

// clampReputation keeps reputation inside [0, max_reputation]. Without this a
// long winning streak pushes it past the scale's top, which then makes
// reputation-gated unlocks trivially satisfied and hides the real difficulty
// curve.
func (w *World) clampReputation() {
	if w.Ledger.Reputation > w.maxReputation {
		w.Ledger.Reputation = w.maxReputation
	}
	if w.Ledger.Reputation < 0 {
		w.Ledger.Reputation = 0
	}
}

// expireOrders marks overdue open orders EXPIRED and applies the penalty.
// Orders already picked up still expire: a customer does not wait forever
// because a courier is holding the box.
func (w *World) expireOrders() {
	for _, o := range w.Orders {
		if o.State.Terminal() {
			continue
		}
		if !o.Expired(w.Tick) {
			continue
		}
		// Diagnostics for the pacing harness: an order that expires while
		// still PENDING was never claimed (a spawn-rate problem); one that
		// expires ASSIGNED or PICKED_UP was too slow (a drive-time problem).
		switch o.State {
		case OrderPending:
			w.Ledger.ExpiredUnclaimed++
		case OrderAssigned:
			w.Ledger.ExpiredAssigned++
		case OrderPickedUp:
			w.Ledger.ExpiredInTransit++
		}
		// Still held by a car? Drop it from the cargo, and free its boxes.
		if o.State == OrderPickedUp {
			if car, ok := w.Car(o.AssignedCar); ok {
				car.removeCargo(o.ID, o.Boxes())
			}
		}
		o.State = OrderExpired
		var car *Car
		if o.AssignedCar != "" {
			car, _ = w.Car(o.AssignedCar)
		}
		fine := w.guaranteeFine(o, o.Penalty)
		if fine > 0 {
			w.recordCash(CashOrderFine, -fine, car, o.ID,
				fmt.Sprintf("%s expired", w.itemLabel(o.Item)))
			// Insurance pays a covered fine back as its own row, so the statement
			// shows both the charge and what the policy actually saved.
			if w.insuredCovers(CashOrderFine) {
				w.recordCash(CashInsuranceCovered, fine, car, o.ID, "insurance covered the fine")
			}
		}
		before := w.Ledger.Reputation
		w.recordOutcome(o, OutcomeExpired)
		rep := w.Ledger.Reputation - before
		// An expired order also makes the customer leave, so it rests for its
		// interval before it can be seen again — the same rule as a delivery.
		cu, hasCustomer := w.customerByID(o.CustomerID)
		if hasCustomer {
			w.advanceCooldown(cu, o.Item)
		}
		w.emit(EventExpired, car, w.expiredMessage(o, cu, hasCustomer, rep))
	}
}

// expiredMessage is the feed row for a missed order: whose it was, how much of
// what, and what the miss cost in cash and standing. The row is the only place
// a player learns an expiry happened, so it names the customer rather than
// leaving them to cross-reference the order list — by the time it is read the
// order is terminal and its customer has gone back to resting.
func (w *World) expiredMessage(o *Order, cu Customer, hasCustomer bool, rep float64) string {
	who := o.CustomerID
	if hasCustomer && cu.Name != "" {
		who = cu.Name
	}
	msg := fmt.Sprintf("%s's %d× %s expired (-$%d", who, o.Boxes(), w.itemLabel(o.Item), o.Penalty)
	if rep != 0 {
		msg += fmt.Sprintf(", rep %+.2f", rep)
	}
	return msg + ")"
}

// itemLabel returns the display name of an item, falling back to its id.
func (w *World) itemLabel(item string) string {
	if name, ok := w.City.Items[item]; ok && name != "" {
		return name
	}
	return item
}
