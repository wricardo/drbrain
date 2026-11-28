package model

// PointView is one named location on the grid: kitchen, depot, charger or
// customer.
//
// Hand-written rather than generated because `district` is resolver-driven (see
// fields: in games/delivery/gqlgen.yml): a bound type is never emitted into
// models_gen.go, and the district a site belongs to is a property of the
// relationship rather than of the place, so it travels with the shared instance
// instead of a struct tag.
//
// Keep the exported fields in sync with schema.graphqls: gqlgen binds them by
// name, so a schema field without a matching field here fails generation.
type PointView struct {
	// Stable id used by orders, builds and assignments.
	ID string
	// Display name.
	Name string
	// Column on the grid (right is +x).
	X int
	// Row on the grid (down is +y).
	Y int
	// How many cars may recharge on this tile at the same time. A depot lists its
	// bays (`charge_slots`, raised by an `upgrade_depot` tier effect); a standalone
	// charger, kitchen or house reports 0, meaning no separate slot limit — a
	// charger is bounded by how many cars its tile can hold instead. A fleet larger
	// than the bays has to wait its turn, so a planner should compare this with the
	// cars standing on the tile.
	ChargeSlots int
	// Orders still preparing at this kitchen, including queued work. Null for
	// non-kitchens and static city views.
	QueueLength *int
	// Concurrent preparation slots at this kitchen. Null for non-kitchens and
	// static city views.
	Slots *int
	// Customer relationship score in [0,100]. Null for non-customers, static city
	// views, or while satisfaction is disabled or locked.
	Satisfaction *float64
	// True while this customer is churned and cannot raise new orders. False for
	// non-customers and when satisfaction is disabled or locked.
	Churned bool
	// Automatic return tick while churned; null otherwise. Reads never advance
	// returns.
	ChurnedUntil *int

	// district is the customer's district, or "core" outside authored
	// rectangles. Empty for non-customers, which belong to no district and must
	// not claim "core" — the resolver turns that into null.
	district string
}

// District returns the customer's district name, or "" for a place that is not
// a customer.
func (p *PointView) District() string { return p.district }

// SetDistrict binds the customer's district. Conversions set it once per
// customer site; the resolver only reads it.
func (p *PointView) SetDistrict(name string) { p.district = name }
