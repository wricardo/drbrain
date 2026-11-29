package model

// OrderView is the client view of one delivery job.
//
// Hand-written rather than generated because `customer` is resolver-driven
// (see fields: in games/delivery/gqlgen.yml): a bound type is never emitted
// into models_gen.go, and the field it resolves through needs no struct member.
// The site an order points at is held here so OrderViewResolver.customer can
// answer it without the resolver having to reach back into a session.
//
// Keep the exported fields in sync with schema.graphqls: gqlgen binds them by
// name, so a schema field without a matching field here fails generation.
type OrderView struct {
	// Guaranteed marks an order promised under the guarantee lever.
	Guaranteed bool

	// Order id used by assignOrder/unassignOrder/declineOrder.
	ID string
	// Delivery rule family, independently of the requested item and box count.
	// Orders saved before kinds existed are STANDARD.
	Kind OrderKind
	// Item code the customer ordered (e.g. "pizza").
	Item string
	// Item display name.
	ItemName string
	// How many boxes the customer asked for.
	Quantity int
	// Kitchen that supplies it. The site itself is shared across orders; see
	// Kitchen.
	KitchenID string
	// Customer's district name, or "core" outside authored rectangles.
	District string
	// Current reward share from the customer's district service rate, before lateness
	// and tips. This is a live quote, not the historical rate used for paid.
	// Always 1 while district reputation is absent or locked.
	PayMultiplier float64
	// Lifecycle state; DONE/EXPIRED/DECLINED/SPOILED are settled.
	State OrderState
	// The car holding or holding-to-be. Kept after DONE, so read it as history once state is terminal.
	AssignedCar *string
	// Tick the customer raised the order.
	CreatedTick int
	// Earliest pickup tick after kitchen preparation. Arriving early requires waiting.
	ReadyTick int
	// Last safe cargo tick for a picked-up cold order; spoil occurs after this tick.
	SpoilTick *int
	// Linked batch identifier, absent for standalone orders.
	BatchID *string
	// Tick by which the delivery must be completed.
	DeadlineTick int
	// Tick the order was declined. Zero if it has not been declined.
	DeclinedTick int
	// Ticks until the deadline. Signed: negative means already past it but not yet swept.
	TicksLeft int
	// Base quoted reward before the district pay share, lateness and tips.
	Reward int
	// What it actually paid. Zero until state is DONE.
	Paid int
	// Delivered past the deadline, therefore paid at the late multiplier.
	Late bool

	// customer is the dropoff site, shared with every other order on that
	// site. Nil would break the non-null schema field, so conversions always
	// set one, even for a site that has left the city.
	customer *PointView
	// kitchen is the pickup site, shared the same way and non-null for the same
	// reason.
	kitchen *PointView
	// car is the assigned vehicle as an object. Null while nothing is assigned,
	// and null once a finished order's car has left the fleet.
	car *CarView
}

// Customer returns the dropoff site the order resolves to.
func (o *OrderView) Customer() *PointView { return o.customer }

// SetCustomer binds the dropoff site. Conversions do this once per order from a
// snapshot's shared customer index; resolvers only read it.
func (o *OrderView) SetCustomer(p *PointView) { o.customer = p }

// Kitchen returns the pickup site the order resolves to.
func (o *OrderView) Kitchen() *PointView { return o.kitchen }

// SetKitchen binds the pickup site from the snapshot's shared kitchen index.
func (o *OrderView) SetKitchen(p *PointView) { o.kitchen = p }

// Car returns the assigned vehicle as an object, or nil.
func (o *OrderView) Car() *CarView { return o.car }

// SetCar binds the assigned vehicle from the snapshot's shared fleet index.
func (o *OrderView) SetCar(c *CarView) { o.car = c }
