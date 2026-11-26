package model

import "time"

type BuildQuote struct {
	Price int
	Valid bool
	Reason string
}

type Position struct {
	X int
	Y int
}

type Build struct {
	Kind string
	X int
	Y int
	Tick int
	ID string
	Capacity int
	Rate int
	PricePerTick *int
}

type Disruption struct {
	ID string
	Kind string
	AnnounceTick int
	StartTick int
	EndTick int
	Tiles []*Position
	District string
	KitchenID string
}

type ContractOffer struct {
	ID string
	Kind string
	Month int
	StartTick int
	EndTick int
	OfferUntilTick int
	District string
	KitchenID string
	Target int
	MinOnTimeRate float64
	Bonus int
	Penalty int
	PenaltyEach int
}

type Contract struct {
	ID string
	Kind string
	Month int
	StartTick int
	EndTick int
	OfferUntilTick int
	District string
	KitchenID string
	Target int
	MinOnTimeRate float64
	Bonus int
	Penalty int
	PenaltyEach int
	AcceptedTick int
	Delivered int
	OnTime int
	Outcomes int
	Failures int
	Settled bool
	Succeeded bool
	SettledTick int
}

// Snapshot is one session's full client view at a tick.
//
// Hand-written rather than generated because orders and openOrders carry
// filter arguments: gqlgen binds those to resolvers instead of struct fields
// (see fields: in games/delivery/gqlgen.yml), and a bound type is never emitted
// into models_gen.go. Everything else stays a plain struct field.
//
// Keep the exported fields in sync with schema.graphqls: gqlgen binds them by
// name, so a schema field without a matching field here fails generation.
type Snapshot struct {
	Forecast []*Disruption
	ActiveDisruptions []*Disruption
	ContractOffers []*ContractOffer
	ActiveContracts []*Contract
	ContractHistory []*Contract
	Builds []*Build
	ID        string
	CreatedAt time.Time
	// DisplayName is the player's name for this save; empty falls back to the
	// city name.
	DisplayName   string
	Seed          string
	StartingMoney int

	Tick int
	// Clock multiplier: 0 paused, 1/2/4 running.
	Speed  int
	Paused bool
	// Wall-clock length of one tick at 1x, from the city config.
	TickMs int
	// Wall-clock seconds from the first completed tick to the latest one.
	DurationSeconds int

	// Mode is the run mode; RunOver is true once the run has ended, with
	// EndReason ("bankrupt", "retired") and EndTick set only then.
	Mode                Mode
	RunOver             bool
	EndReason           *string
	EndTick             *int
	Score               int
	FinalScore          *int
	CreditLimit         int
	InterestDueEstimate int
	BankruptcyRisk      bool
	Licenses            []License
	Rules               []*DispatchRule

	City *CityView
	// Customers includes every revealed relationship, even idle or churned.
	Customers []*PointView
	Districts []*DistrictView
	Calendar  *CalendarView
	Economy   *EconomyView
	Cars      []*CarView
	// Orders is the full history, newest created first. The orders resolver
	// filters it; see schema.graphqls for the arguments.
	Orders []*OrderView
	// OpenOrders is the unfinished subset, prebuilt so the common read costs
	// no per-field scan.
	OpenOrders []*OrderView
	Batches    []*BatchView
	Modifiers  []*ModifierView
	Ledger     *LedgerView

	// CarClasses is the full catalogue with per-session unlock/affordability
	// flags, cheapest first.
	CarClasses []*CarClassView
	// Tier is the index of the last applied tier; Tiers is the whole ladder.
	Tier     int
	Pressure float64
	Tiers    []*TierView

	// Events is the retained feed, oldest first.
	Events []*EventView
	// EventCapacity is how many events the feed can retain.
	EventCapacity int

	// Closures are the street works live right now.
	Closures []*ClosureView
}
