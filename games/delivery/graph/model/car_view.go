package model

// CarView is one vehicle in the fleet: position, charge, hold and what it is
// doing.
//
// Hand-written rather than generated because `cargoOrders` is resolver-driven
// (see fields: in games/delivery/gqlgen.yml): the orders a car holds are built
// once per snapshot and attached to the same instance the snapshot's `cars` list
// and every order's `car` field share, so a client never re-joins `cargo` ids
// against the order list.
//
// Keep the exported fields in sync with schema.graphqls: gqlgen binds them by
// name, so a schema field without a matching field here fails generation.
type CarView struct {
	// Stable car id, used by every car mutation.
	ID string
	// Display name.
	Name string
	// Vehicle class: scooter, van or truck.
	ClassName string
	// Column on the grid (right is +x).
	X int
	// Row on the grid (down is +y).
	Y int
	// Current battery charge.
	Battery int
	// Charge capacity of this class.
	MaxBattery int
	// Charge as an integer percentage 0-100.
	BatteryPct int
	// Hold size in boxes.
	Capacity int
	// Boxes currently in the hold.
	Load int
	// Boxes still free.
	FreeBoxes int
	// Order ids whose boxes are in the hold.
	Cargo []string
	// Coarse status shown by the UI.
	State CarState
	// The move queued for the next tick, if any. This is the head of the car's
	// movement queue; steps after it are listed in `queuedMoves`.
	QueuedMove *Direction
	// The full movement plan in execution order: the step for the next tick
	// first, then the backlog. A car executes at most one step per tick, so a
	// long list unfolds over several ticks. Empty when nothing is queued.
	QueuedMoves []Direction
	// Planned route destinations in execution order; empty without an active goal.
	Stops []*Point
	// Automatically plan pickups, deliveries and charging for assigned work.
	// Manual moveCar or clearMoves disables this and clears stops.
	AutoRun bool
	// Why the most recent move was rejected, if it was.
	LastReject *RejectReason
	// Unpaid balance of a charging session in progress, in dollars. Zero when the
	// car is not charging or the session has already been billed.
	ChargeDue int
	// What the player actually paid for this car, in dollars. Zero for starter and
	// granted cars.
	PurchasePrice int
	// Cash a sale would bank now: 70% of the purchase price, rounded down. Zero
	// for a car that cost nothing.
	ResaleValue int
	// Battery spent per road step by this class, before the city's ground
	// surcharge.
	StepCost int
	// Fitted modification ids, in fitted order. Capacity, MaxBattery, StepCost
	// and ResaleValue above already include their effect.
	Mods []string
	// Lease is the live lease, or nil for an owned or free car.
	Lease *LeaseView
	// Gig is true while a gig driver runs this car.
	Gig bool
	// GigNoShow is true when that driver is absent on the current day.
	GigNoShow bool
	// Overtime is true while the car is being paid overtime for today.
	Overtime bool
	// Tows is how many times this car has been recalled to a depot. The rest
	// period after each tow grows with this count.
	Tows int
	// TowCooldownTicks is the remaining depot rest after a tow, zero when the
	// car may move.
	TowCooldownTicks int

	// cargoOrders is the resolved form of Cargo. Nil on a view built outside a
	// session snapshot (a carView window or a single-car mutation reply), which
	// carries no order list; the resolver answers an empty list there.
	cargoOrders []*OrderView
}

// CargoOrders returns the orders the car holds, or nil when the view was built
// without a session's order list.
func (c *CarView) CargoOrders() []*OrderView { return c.cargoOrders }

// SetCargoOrders binds the resolved cargo. Conversions do this once per car from
// the snapshot's shared order index; resolvers only read it.
func (c *CarView) SetCargoOrders(orders []*OrderView) { c.cargoOrders = orders }
