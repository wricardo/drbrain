package engine

import (
	"bytes"
	"encoding/json"
)

// CityConfig is the static definition of the city, loaded from city.json.
//
// It is read-only at runtime: a session starts from a CityConfig and then
// applies its own deltas (built upgrades, revealed districts, spawned orders)
// on top. Nothing in a running session mutates the CityConfig it came from,
// which is what makes two sessions on the same map independent.
type CityConfig struct {
	// SchemaVersion is the document shape version (see CitySchemaVersion).
	// DecodeCityConfig migrates older documents before decoding, so a decoded
	// config always reports the current version; zero only appears on configs
	// built in Go, and is omitted on write so the next read treats it as v1.
	SchemaVersion int `json:"schema_version,omitempty"`

	// Name is display text only; nothing keys off it.
	// Suggested: "DrBrain City".
	Name string `json:"name"`

	// Width and Height are the grid's columns and rows, in tiles. Each must be
	// in [MinDimension, MaxDimension]; a mismatch with Layout is a load error.
	// The grid need not be square. Suggested: 22 and 22.
	Width  int `json:"width"`
	Height int `json:"height"`

	// TickMS is the wall-clock length of one tick at 1x for live sessions.
	// Required: positive. Suggested: 600. The sim harness ignores it and
	// advances a fixed count of ticks.
	TickMS int `json:"tick_ms"`

	// GroundExtraStepCost is the extra battery spent entering a ground tile,
	// on top of the car class's step_cost. Required: non-negative.
	// Suggested: 1. Zero makes ground cost the same as road.
	GroundExtraStepCost int `json:"ground_extra_step_cost"`

	// TicksPerMonth is the accounting month length for the monthly
	// income/expense report. Required: positive. Suggested: 600.
	TicksPerMonth int `json:"ticks_per_month"`

	// MaxEvents bounds the retained event feed. Required: positive.
	// Suggested: 500.
	MaxEvents int `json:"max_events"`

	// MaxReputation is the top of the reputation scale. Required: positive.
	// Suggested: 5.0.
	MaxReputation float64 `json:"max_reputation"`

	// AutosaveTicks is how many world ticks may pass between background
	// saves. Required: positive. Suggested: 60.
	AutosaveTicks int `json:"autosave_ticks"`

	// StartMoney is the opening cash balance. Money is not a score: it is
	// spent on cars, charging, tows and operating costs, while MoneyEarned
	// (lifetime) never decreases. Suggested: 0.
	StartMoney int `json:"starting_money"`

	// Layout is Height rows of Width legend characters.
	Layout []string `json:"layout"`

	// Legend maps one layout character to a known terrain name: water,
	// building, road, lane, ground, depot, charger, kitchen or house.
	// Missing glyphs and unknown terrain names are load errors.
	Legend map[string]string `json:"legend"`

	// Items maps item id to display label. Kitchens, customers and
	// reward_base reference the id; the label is only used in event text and
	// the UI (a missing label falls back to the id). An id used in a menu or
	// demand but not declared here is a load error.
	Items map[string]string `json:"items"`

	// Kitchens are the pickup points. At least one must serve each item a
	// customer demands, checked at load time.
	Kitchens []KitchenConfig `json:"kitchens"`

	// Customers are the dropoff points that raise orders.
	Customers []CustomerConfig `json:"customers"`

	// Depots are the home bases. At least one is required: cars start and park
	// there, and a tow needs a destination.
	Depots []DepotConfig `json:"depots"`

	// Chargers are standalone charging points, separate from depots.
	Chargers []ChargerConfig `json:"chargers"`

	// InitialCars places cars at session start. Class must name a key in
	// CarClasses (unknown is an error); Name is optional and defaults to
	// "Car N"; Pos must be walkable and must not exceed the tile's capacity.
	InitialCars []InitialCarConfig `json:"initial_cars"`

	// CarClasses maps class id to the purchasable archetype. The ids are what
	// initial_cars and grant_car_class reference.
	CarClasses map[string]CarClassConfig `json:"car_classes"`

	// Districts maps district id to a named region. The id is what the
	// reveal_district growth effect targets.
	Districts map[string]DistrictConfig `json:"districts"`

	// Orders is the spawn pacing and economy table.
	Orders OrdersConfig `json:"orders"`

	// OrderKinds defines the weighted, pressure-driven order mix.
	// Standard is required and never needs a mechanic unlock.
	OrderKinds map[OrderKind]OrderKindConfig `json:"order_kinds"`

	// Pressure drives demand, deadlines, pay and later economy/disruption rules.
	// Every curve is required; old city documents acquire them in migration.
	Pressure PressureConfig `json:"pressure"`

	// Ascension adds deterministic stacking modifiers after authored tiers.
	Ascension *AscensionConfig `json:"ascension,omitempty"`

	// Satisfaction enables customer relationships when present in a legacy
	// city; tiered cities must also unlock the satisfaction mechanic.
	Satisfaction *SatisfactionConfig `json:"satisfaction,omitempty"`

	// Reputation enables district service-rate pay when unlocked.
	Reputation *ReputationConfig `json:"reputation,omitempty"`

	// Calendar enables daily demand variation when unlocked.
	Calendar *CalendarConfig `json:"calendar,omitempty"`

	// Economy enables wages, maintenance, property rent and mileage-based resale.
	// Tiered cities must also unlock the economy mechanic.
	Economy *EconomyConfig `json:"economy,omitempty"`

	// Credit enables borrowing, interest and standard-mode bankruptcy.
	Credit *CreditConfig `json:"credit,omitempty"`

	// Automation prices the optional route-planner (drive-to) and autopilot
	// (auto-run) licences and their operation.
	Automation *AutomationConfig `json:"automation,omitempty"`

	// Procedural extends the authored tier ladder with generated districts.
	Procedural *ProceduralConfig `json:"procedural,omitempty"`

	Disruptions    *DisruptionsConfig    `json:"disruptions,omitempty"`
	Contracts      *ContractsConfig      `json:"contracts,omitempty"`
	Infrastructure *InfrastructureConfig `json:"infrastructure,omitempty"`

	// Charging is the per-tick refill rate of each charge source.
	Charging ChargingConfig `json:"charging"`

	// Fleet holds the required towing fee settings.
	Fleet *FleetConfig `json:"fleet"`

	// VehicleMods prices per-car modifications. Absent means the city sells
	// none; the vehicle_mods mechanic then unlocks nothing.
	VehicleMods *VehicleModsConfig `json:"vehicle_mods,omitempty"`

	// FleetFinancing prices leasing a vehicle instead of buying it.
	FleetFinancing *LeaseConfig `json:"fleet_financing,omitempty"`
	// GigDriver prices hiring a gig driver instead of paying a salary.
	GigDriver *GigConfig `json:"gig_driver,omitempty"`

	// KitchenEconomics gives kitchens a P&L: item prices, food cost and monthly
	// operating cost. Absent means kitchens have no economics.
	KitchenEconomics *KitchenEconomicsConfig `json:"kitchen_economics,omitempty"`

	// Business prices owning a kitchen. Absent means businesses are not sold.
	Business *BusinessConfig `json:"business,omitempty"`

	// Market runs seeded valuation cycles and monthly listings. Absent means a
	// kitchen has one fair price that never moves.
	Market *MarketConfig `json:"market,omitempty"`

	// Risk prices the optional risk levers: insurance, guaranteed delivery,
	// district surge pricing and rush-hour overtime.
	Risk *RiskConfig `json:"risk,omitempty"`

	// Tiers is the city's progression ladder and is required: the loader
	// rejects a city without it. Tier 0 applies at tick 0 and unlocks the
	// mechanics the city opens with; each later tier is pulled by the player
	// (BuyTier, which charges its licence) or pushed by the council once its
	// requirements have been met for council_grace_ticks. A tier's effects
	// apply atomically: districts open, roads and bridges appear, chargers and
	// depots are added, car classes and mechanics are unlocked.
	Tiers []TierConfig `json:"tiers"`
}

// KitchenConfig is a restaurant: a pickup point serving a menu of items.
type KitchenConfig struct {
	// ID is a map-unique identifier used by orders and event text.
	ID string `json:"id"`

	// Name is display text only. Suggested: a readable place name.
	Name string `json:"name"`

	// Pos is the pickup tile. It must be on kitchen terrain (the legend
	// character the layout uses for it), checked at load time.
	Pos Position `json:"pos"`

	// Menu lists the item ids this kitchen supplies. Must be non-empty, every
	// entry must be declared in Items, and matching is exact and
	// case-sensitive. A typo is a load error, not a kitchen that silently
	// serves nothing.
	Menu []string `json:"menu"`

	// PrepTicks is the preparation duration per menu item. Declaring prep or
	// unlocking kitchen_prep requires every menu item and Slots.
	PrepTicks map[string]int `json:"prep_ticks,omitempty"`
	Slots     int            `json:"slots,omitempty"`
}

// CustomerConfig is a dropoff point that raises orders for the items it
// demands. OrderIntervalTicks is this customer's own cooldown (gate 1 of
// order spawning); JitterTicks is the +/- randomness applied to it so the
// world does not feel metronomic.
type CustomerConfig struct {
	// ID is a map-unique identifier used by orders, spawning and save deltas.
	ID string `json:"id"`

	// Name is display text only. Suggested: a readable place name.
	Name string `json:"name"`

	// Pos is the dropoff tile. It must be on house terrain, checked at load.
	Pos Position `json:"pos"`

	// Demands lists the item ids this customer orders. Must be non-empty,
	// every entry must be declared in Items, and at load time some authored
	// kitchen must already serve it: a demand added by a later tier
	// cannot satisfy that check, so the starting map must cover it.
	Demands []string `json:"demands"`

	// OrderIntervalTicks is the cooldown, in ticks, between this customer's
	// orders. Must be positive. This is gate 1 of spawning, evaluated per
	// customer in id order. Suggested: 40.
	OrderIntervalTicks int `json:"order_interval_ticks"`

	// JitterTicks is the maximum +/- randomness applied to the cooldown so
	// the world does not feel metronomic. The roll is derived from the
	// session seed and tick, so it is reproducible. Suggested: 10.
	JitterTicks int `json:"jitter_ticks"`
}

// DepotConfig is the home base: cars park and recharge here.
type DepotConfig struct {
	// ID names the depot for tows, buys and upgrade_depot.
	ID string `json:"id"`

	// Name is the depot's display label. Empty falls back to the id, so a map
	// that names its depots gets readable labels and one that does not still
	// renders. Chargers, kitchens and customers already work this way.
	Name string `json:"name,omitempty"`

	// Pos is the depot tile. It must be on depot terrain, checked at load.
	Pos Position `json:"pos"`

	// ChargeSlots is how many cars may recharge on this tile per tick. When
	// positive, the cars that charge are chosen in car id order,
	// deterministically; the others stay parked with no charge that tick.
	// Zero or negative means no slot limit (every car on the tile charges).
	// Suggested: 4.
	ChargeSlots int `json:"charge_slots"`
}

// ChargerConfig is a standalone charging point.
type ChargerConfig struct {
	// ID is the identifier used by growth effects (add_charger), ledger memos
	// and event text.
	ID string `json:"id"`

	// Pos is the charger tile. It must be on charger terrain, checked at load.
	Pos Position `json:"pos"`

	// Capacity is how many cars may occupy the tile at once. Required:
	// positive. Suggested: 1.
	Capacity int `json:"capacity"`

	// Rate is battery restored per tick, overriding charging.charger_rate.
	// Zero inherits the city's rate; a rate above the depot's makes this a
	// supercharger, so pair it with a higher price. Suggested: 0 (inherit).
	Rate int `json:"rate"`

	// PricePerTick is the default price in dollars for one full charging tick
	// at this charger, overriding charging.charger_price_per_tick. nil
	// inherits the city default; an explicit 0 makes this charger free. The
	// last tick of a session is prorated by the energy actually delivered, so
	// a partial tick costs no more than a full one. Suggested: nil (inherit).
	PricePerTick *int `json:"price_per_tick"`
}

// InitialCarConfig places a car at session start.
type InitialCarConfig struct {
	// Class names a key in CarClasses.
	Class string `json:"class"`

	// Name is display text; omitted means "Car N".
	// Suggested: a readable name such as "Scooter One".
	Name string `json:"name"`

	// Pos is the starting tile. It must be walkable and respect the tile's
	// capacity, so a map cannot start in a state the mover would forbid.
	Pos Position `json:"pos"`
}

// CarClassConfig is the purchasable archetype. StepCost is the battery spent
// per tile; ground costs more than road, see City.WalkCost.
//
// RequiresGrant makes the unlock rule explicit rather than inferring it from
// Price. Inferring was a trap: a priced class with no grant effect anywhere in
// the city is advertised in the UI and can never be bought. With this field a
// map author states the intent, and the content test can verify every gated
// class actually has a tier that grants it.
//
//	RequiresGrant=false  buyable with money alone (every shipped class)
//	RequiresGrant=true   locked until a tier grants it
type CarClassConfig struct {
	// Capacity is the cargo hold in boxes (not orders). Required: positive.
	// It gates both how much a single order may ask for and how much a car
	// can pick up: a car that cannot fit the whole order takes none of it.
	// Suggested: 4 (scooter), 24 (van), 40 (truck).
	Capacity int `json:"capacity"`

	// MaxBattery is the full-charge battery in battery units. Required:
	// positive. A new car starts full; the battery drains by StepCost per step
	// and refills per ChargingConfig on a depot or charger tile.
	// Suggested: 24 (scooter), 36 (van), 48 (truck).
	MaxBattery int `json:"max_battery"`

	// StepCost is the battery spent stepping onto a road tile. Ground costs
	// GroundExtraStepCost more (see City.WalkCost). Required: positive.
	// Suggested: 1.
	StepCost int `json:"step_cost"`

	// Price is the purchase price in dollars. Required: non-negative. Zero
	// means the class is free, but requires_grant can still lock it behind a
	// tier. Suggested: 0 (scooter), 600 (van), 2100 (truck).
	Price int `json:"price"`

	// RequiresGrant, when true, means money alone cannot buy this class: a
	// tier with a grant_car_class effect must unlock it first. When
	// false the class is buyable with money alone. Suggested: false.
	RequiresGrant bool `json:"requires_grant,omitempty"`

	// WagePerDay and MaintenancePerDay are non-negative operating costs.
	// AgingSteps is the positive mileage interval that increases maintenance.
	// All three are authored explicitly when Economy is present.
	WagePerDay        int `json:"wage_per_day,omitempty"`
	MaintenancePerDay int `json:"maintenance_per_day,omitempty"`
	AgingSteps        int `json:"aging_steps,omitempty"`

	LaneAccess          bool     `json:"lane_access,omitempty"`
	RestrictedTerrain   []string `json:"restricted_terrain,omitempty"`
	IgnoresClosures     bool     `json:"ignores_closures,omitempty"`
	PeakBannedDistricts []string `json:"peak_banned_districts,omitempty"`

	// The four fields below are the fitted-modification overlay, derived by
	// World.effectiveClass. They are not authored in city.json: the catalogue
	// states them per mod, and they are marked json:"-" so a hand-written
	// document cannot set them on a class by accident.
	//
	// ChargeRatePct and ChargePricePct scale what charging this car delivers and
	// bills per tick; NoGroundSurcharge waives the city's ground surcharge;
	// MixedCold lets cold cargo share the hold.
	ChargeRatePct     int  `json:"-"`
	ChargePricePct    int  `json:"-"`
	NoGroundSurcharge bool `json:"-"`
	MixedCold         bool `json:"-"`
}

// DistrictConfig marks a named region. Hidden districts render as unexplored
// and are impassable until a tier reveals them.
//
// A district is a set of rectangles, each written [x0,y0,x1,y1] inclusive.
// Rectangles are used rather than legend characters because terrain chars are
// already spoken for by the legend, and a district usually spans several kinds
// of terrain (road, ground, chargers) that must be revealed together.
type DistrictConfig struct {
	// Description is display text shown in the UI.
	Description string `json:"description"`

	// Hidden makes every tile in Rects start unexplored and impassable until
	// a tier reveals the district. The tiles still exist in Layout;
	// hiding is applied on top of the terrain.
	Hidden bool `json:"hidden"`

	// Rects are inclusive [x0,y0,x1,y1] rectangles. A district with no rects
	// has no tiles and reveals nothing.
	Rects [][4]int `json:"rects,omitempty"`
}

// OrdersConfig holds order-specific timing and economy knobs. Difficulty
// scaling lives in PressureConfig so these values do not introduce a second
// progression clock.
type OrdersConfig struct {
	// MinSpawnGapTicks is the anti-dead-air floor: when nothing is live and
	// no car is carrying anything, at least this many ticks must pass since
	// the last spawn. It is not a gap between ordinary spawns, which are
	// governed by the customers' own cooldowns. Required: positive.
	// Suggested: 12.
	MinSpawnGapTicks int `json:"min_spawn_gap_ticks"`

	// RewardBase is the base pay per item id. Every item declared in Items
	// must have a positive entry; there is no fallback. It doubles as the
	// expiry fine basis: an expired order costs base/ExpireFineDivisor in
	// cash, in addition to the reputation penalty. Suggested: 40 per item.
	RewardBase map[string]int `json:"reward_base"`

	// RewardBulkBase and RewardBulkPerBox shape the affine quantity
	// multiplier: pay = base × pressure multiplier × (RewardBulkBase +
	// RewardBulkPerBox × quantity). The affine shape keeps a full truck a good
	// job without making bulk strictly better than small runs.
	//
	// Both are required: positive. Suggested: 0.6 and 0.4.
	RewardBulkBase   float64 `json:"reward_bulk_base"`
	RewardBulkPerBox float64 `json:"reward_bulk_per_box"`

	// ExpireFineDivisor divides the item's RewardBase to get the cash fine
	// for an expired order. Required: positive. Suggested: 4.
	ExpireFineDivisor int `json:"expire_fine_divisor"`

	// MinRouteTicks and MinDeadlineTicks floor the route estimate and the
	// resulting deadline: the route estimate is raised to MinRouteTicks before
	// slack is applied, and the deadline is raised to MinDeadlineTicks.
	// Required: positive. Suggested: 5 and 10.
	MinRouteTicks    int64 `json:"min_route_ticks"`
	MinDeadlineTicks int64 `json:"min_deadline_ticks"`

	// UnreachableLegTicks is substituted for a leg with no route when
	// estimating a deadline. Required: positive. Suggested: 20.
	UnreachableLegTicks int64 `json:"unreachable_leg_ticks"`

	// DeadheadSlack multiplies the approach leg (car or depot to kitchen) of a
	// deadline quote; the pressure deadline_slack curve still multiplies the
	// kitchen-to-customer leg. Without it the approach earned the same slack as
	// the delivery, so a farther car bought several extra ticks of deadline for
	// every tile it had to drive. Optional: 0 (absent) keeps the legacy quote
	// that applies deadline_slack to both legs; otherwise >= 1. Suggested: 1.2.
	DeadheadSlack float64 `json:"deadhead_slack,omitempty"`

	// DistanceBonusPerTile is dollars added to the reward per tile of the
	// kitchen-to-customer route. It is flat per order, not per box, so it only
	// dominates on long hauls. Required: non-negative. Suggested: 3.
	DistanceBonusPerTile int `json:"distance_bonus_per_tile"`

	// LatePayMultiplier is the fraction of the reward paid for a delivery that
	// lands after the deadline but before the expiry sweep. On-time pay is the
	// full reward. Required: > 0 and <= 1. Suggested: 0.6.
	LatePayMultiplier float64 `json:"late_pay_multiplier"`

	// ForceFirstOrderAtTick is the tick at or after which one order is raised
	// regardless of every gate, so a player never starts in an empty world.
	// Zero raises it on the first tick; there is no fallback. Suggested: 0.
	ForceFirstOrderAtTick int `json:"force_first_order_at_tick"`
}

// ReputationConfig controls rolling district service scores and delivery pay.
type ReputationConfig struct {
	Window       int              `json:"window"`
	GlobalWindow int              `json:"global_window"`
	InitialRate  float64          `json:"initial_rate"`
	PayFloor     float64          `json:"pay_floor"`
	Scores       ReputationScores `json:"scores"`
}

// ReputationScores assigns a service score to every terminal order outcome.
type ReputationScores struct {
	OnTime   float64 `json:"on_time"`
	Late     float64 `json:"late"`
	Declined float64 `json:"declined"`
	Expired  float64 `json:"expired"`
	Spoiled  float64 `json:"spoiled"`
}

// CalendarConfig defines a repeating day with linearly interpolated demand.
type CalendarConfig struct {
	DayTicks    int64        `json:"day_ticks"`
	DemandCurve [][2]float64 `json:"demand_curve"`
	// Zero selects the default threshold of 2.
	PeakThreshold float64 `json:"peak_threshold,omitempty"`
}

// SatisfactionConfig governs customer relationships. Omitting the block means
// the mechanic is off; it still needs its tier unlock.
type SatisfactionConfig struct {
	// Start is the initial score and drift target, strictly between 0 and 100.
	// Suggested: 60.
	Start float64 `json:"start"`

	// Outcome deltas must be finite: OnTime is non-negative, all others
	// non-positive. Suggested: +4, -6, -15, -5 and -15.
	OnTime   float64 `json:"on_time"`
	Late     float64 `json:"late"`
	Expired  float64 `json:"expired"`
	Declined float64 `json:"declined"`
	Spoiled  float64 `json:"spoiled"`

	// DriftEveryTicks is the positive interval for moving one point toward
	// Start. Suggested: 120.
	DriftEveryTicks int64 `json:"drift_every_ticks"`

	// FrequencyAtZero and FrequencyAt100 multiply the customer cooldown at
	// scores 0 and 100, with multiplier 1 at Start. Both must be finite and
	// positive. Suggested: 1.6 and 0.7.
	FrequencyAtZero float64 `json:"frequency_at_zero"`
	FrequencyAt100  float64 `json:"frequency_at_100"`

	// TipMax is the maximum on-time tip as a reward fraction, in [0,1].
	// Suggested: 0.25.
	TipMax float64 `json:"tip_max"`

	// ChurnBelow is the score below which orders stop, in [0,Start).
	// ChurnTicks is the positive time before automatic return.
	// Suggested: 15 and 1200.
	ChurnBelow float64 `json:"churn_below"`
	ChurnTicks int64   `json:"churn_ticks"`

	// ReturnSatisfaction is the score after automatic return or win-back,
	// in [ChurnBelow,100]. Suggested: 40.
	ReturnSatisfaction float64 `json:"return_satisfaction"`

	// WinBackPrice is the non-negative cost of returning immediately.
	// Suggested: 150.
	WinBackPrice int `json:"win_back_price"`
}

// Curve is a linear pressure response bounded at both ends.
//
// It maps a pressure value p to a value in the caller's own unit (a pay
// multiplier, a tick count, an order count): Base is the value at p == 0, PerP
// is the slope per unit of pressure, and the result is clamped to [Min, Max].
// So Min/Max bound the OUTPUT, not the pressure. All four knobs are required
// in JSON even when zero is a legal value, because a missing multiplier is
// almost always an authoring mistake.
type Curve struct {
	// Base is the value at zero pressure.
	Base float64 `json:"base"`
	// PerP is added per unit of pressure above zero; a negative slope makes
	// the value fall as pressure rises.
	PerP float64 `json:"per_p"`
	// Min clamps the low end of the output.
	Min float64 `json:"min"`
	// Max clamps the high end of the output.
	Max float64 `json:"max"`
}

// At evaluates the curve at pressure p: Base + PerP*p clamped to [Min, Max].
// Every caller evaluates it at a fixed reference point (a month's opening
// pressure for contracts, the spawn tick for order kinds), never at the later
// tick where the money changes hands, so a quote cannot drift between offer
// and settlement.
func (c Curve) At(p float64) float64 {
	return min(max(c.Base+c.PerP*p, c.Min), c.Max)
}

// PressureConfig combines the tier's pull with the clock's push.
type PressureConfig struct {
	// AlphaPerMonth is the additional pressure per month spent in one tier.
	// Required: finite and non-negative. Suggested: 0.15.
	AlphaPerMonth float64 `json:"alpha_per_month"`
	// MaxSpawnsPerTick bounds the work raised in one tick, not the live queue.
	// Required: positive. Suggested: 3.
	MaxSpawnsPerTick int          `json:"max_spawns_per_tick"`
	Curves           CurvesConfig `json:"curves"`
}

// CurvesConfig uses named fields so hot paths need no string lookup.
// To add a curve, add its field, required decode entry, loader validation and
// testconfig default, then migrate documents to provide its authored value.
type CurvesConfig struct {
	TargetPerCustomer Curve `json:"target_per_customer"`
	CooldownScale     Curve `json:"cooldown_scale"`
	DeadlineSlack     Curve `json:"deadline_slack"`
	RewardMultiplier  Curve `json:"reward_multiplier"`
	CostMultiplier    Curve `json:"cost_multiplier"`
	DisruptionRate    Curve `json:"disruption_rate"`

	// Go struct literals already supply every field. JSON needs presence bits
	// because an explicitly authored all-zero curve is valid.
	missing uint8
}

const allPressureCurves uint8 = 1<<6 - 1

// UnmarshalJSON records which of the six pressure curves were absent. Go
// literals always supply every field, so presence can only be checked at the
// JSON boundary; the bits let the loader name the missing curve instead of
// letting a zero-sized multiplier quietly flatten the pacing.
func (c *CurvesConfig) UnmarshalJSON(raw []byte) error {
	var fields struct {
		TargetPerCustomer *Curve `json:"target_per_customer"`
		CooldownScale     *Curve `json:"cooldown_scale"`
		DeadlineSlack     *Curve `json:"deadline_slack"`
		RewardMultiplier  *Curve `json:"reward_multiplier"`
		CostMultiplier    *Curve `json:"cost_multiplier"`
		DisruptionRate    *Curve `json:"disruption_rate"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fields); err != nil {
		return err
	}
	*c = CurvesConfig{missing: allPressureCurves}
	for i, field := range []struct {
		src *Curve
		dst *Curve
	}{
		{fields.TargetPerCustomer, &c.TargetPerCustomer},
		{fields.CooldownScale, &c.CooldownScale},
		{fields.DeadlineSlack, &c.DeadlineSlack},
		{fields.RewardMultiplier, &c.RewardMultiplier},
		{fields.CostMultiplier, &c.CostMultiplier},
		{fields.DisruptionRate, &c.DisruptionRate},
	} {
		if field.src != nil {
			*field.dst = *field.src
			c.missing &^= 1 << i
		}
	}
	return nil
}

// OrderKindConfig defines one kind's eligibility, size and reward distribution.
type OrderKindConfig struct {
	Mechanic     Mechanic `json:"mechanic,omitempty"`
	Weight       Curve    `json:"weight"`
	MinSize      int      `json:"min_size"`
	MaxSize      int      `json:"max_size"`
	SizeByP      *Curve   `json:"size_by_p,omitempty"`
	DeadlineMult float64  `json:"deadline_mult"`
	PayMult      float64  `json:"pay_mult"`
	// Keep explicit zeroes when custom cities are serialized: active kinds
	// require their lifecycle knobs to be present on the next strict decode.
	MinDistrictRate  float64 `json:"min_district_rate"`
	MinSatisfaction  float64 `json:"min_satisfaction"`
	LatePenaltyExtra float64 `json:"late_penalty_extra"`
	OnTimeBonus      float64 `json:"on_time_bonus"`
	ExpirePenalty    float64 `json:"expire_penalty"`
	MaxOpen          int     `json:"max_open"`
	MaxCargoTicks    int     `json:"max_cargo_ticks"`
	LeadMin          int     `json:"lead_min"`
	LeadMax          int     `json:"lead_max"`
	WindowTicks      int     `json:"window_ticks"`
	DropsMin         int     `json:"drops_min"`
	DropsMax         int     `json:"drops_max"`
	BonusShare       float64 `json:"bonus_share"`

	missing []string
}

// CreditConfig sets the tier-scaled credit line and monthly interest rate.
type CreditConfig struct {
	CreditBase    int     `json:"credit_base"`
	CreditPerTier int     `json:"credit_per_tier"`
	InterestRate  float64 `json:"interest_rate"`

	missing []string
}

// AutomationConfig prices the two purchasable automation licences.
type AutomationConfig struct {
	RoutePlannerPrice  int     `json:"route_planner_price"`
	RoutePlannerPerDay int     `json:"route_planner_per_day"`
	AutopilotPrice     int     `json:"autopilot_price"`
	AutopilotPerDay    int     `json:"autopilot_per_day"`
	RechargeTo         float64 `json:"recharge_to"`
	IdleReturnDepot    bool    `json:"idle_return_depot"`
	// ChargeMargin is the reserve the autopilot keeps so a car can always reach
	// a charger after a leg, counted in STEPS of the car's class rather than
	// battery units: a van spends two units per step and a truck three, so a
	// unit margin of 3 (one van step) let those classes plan themselves dry.
	ChargeMargin int `json:"charge_margin"`
	// ChargeTickValue is the dollars one tick of a car's time is worth when
	// the autopilot chooses where to recharge: it minimises the refill bill
	// plus (drive + charge ticks) × this value. Optional: 0 (absent) keeps the
	// legacy rule of driving to the nearest charging tile. Suggested: 1.
	ChargeTickValue float64 `json:"charge_tick_value,omitempty"`

	missing []string
}

// ProceduralConfig defines deterministic districts beyond the authored ladder.
type ProceduralConfig struct {
	ChunkSize      int                       `json:"chunk_size"`
	ChunksPerTier  int                       `json:"chunks_per_tier"`
	MinTicksInTier int64                     `json:"min_ticks_in_tier"`
	Customers      ProceduralCustomersConfig `json:"customers"`
	Kitchens       ProceduralKitchensConfig  `json:"kitchens"`
	Chargers       ProceduralChargersConfig  `json:"chargers"`
	WaterFromTier  int                       `json:"water_from_tier"`
	MaxAttempts    int                       `json:"max_attempts"`

	missing []string
}

// ProceduralCustomersConfig is the per-district customer count and cooldown
// range for a generated district. All five fields are required.
type ProceduralCustomersConfig struct {
	Min         int   `json:"min"`
	Max         int   `json:"max"`
	IntervalMin int64 `json:"interval_min"`
	IntervalMax int64 `json:"interval_max"`
	Jitter      int64 `json:"jitter"`

	missing []string
}

// ProceduralKitchensConfig is the per-district kitchen count and menu-size
// range for a generated district. All four fields are required.
type ProceduralKitchensConfig struct {
	Min     int `json:"min"`
	Max     int `json:"max"`
	MenuMin int `json:"menu_min"`
	MenuMax int `json:"menu_max"`

	missing []string
}

// ProceduralChargersConfig is the per-district charger count range for a
// generated district. Both fields are required (min <= max).
type ProceduralChargersConfig struct {
	Min int `json:"min"`
	Max int `json:"max"`

	missing []string
}

// ChargingConfig is how fast batteries refill, per vehicle charge source.
//
// These are pacing knobs, not physics: at 1/tick a roadside charger is slower
// than a delivery deadline and becomes scenery, while at 10/tick the battery
// stops mattering at all. The sim harness is how the middle gets found.
type ChargingConfig struct {
	// DepotRate is battery restored per tick on a depot tile, up to the car's
	// max_battery. Required: positive. Suggested: 6. Must live in the config
	// because pacing at 1/tick makes a depot slower than a deadline.
	DepotRate int `json:"depot_rate"`

	// ChargerRate is battery restored per tick on a standalone charger tile.
	// Required: positive. Suggested: 2. It does not apply to road or kitchen
	// tiles: the tick loop gates recharging on the tile being a depot or
	// charger first.
	ChargerRate int `json:"charger_rate"`

	// ChargerPricePerTick is the default price in dollars for one full tick
	// at a standalone charger. Required: non-negative. Zero means free;
	// suggested: 1. A charger may override it with its own price_per_tick.
	ChargerPricePerTick int `json:"charger_price_per_tick"`

	// DepotPricePerTick is the price in dollars for one full tick at a depot,
	// billed by the energy delivered like a standalone charger. Optional:
	// zero (absent) keeps depots free. Suggested: 2 at depot_rate 6, so a depot
	// unit stays cheaper than a charger unit and driving is never free.
	DepotPricePerTick int `json:"depot_price_per_tick,omitempty"`
}

// EconomyConfig defines operating costs and mileage-based vehicle resale.
// Omitting the block keeps operating costs disabled; it still needs its tier
// unlock.
type EconomyConfig struct {
	// ParkedWageShare is the wage fraction paid at a depot, in [0, 1].
	ParkedWageShare float64 `json:"parked_wage_share"`

	// Rent is charged monthly for depots beyond the first and placed chargers.
	DepotRentPerMonth   int `json:"depot_rent_per_month"`
	ChargerRentPerMonth int `json:"charger_rent_per_month"`

	// ResaleShare scales paid price; ResaleFloor bounds the remaining mileage
	// factor. Both are fractions in [0, 1]. ResaleLifeFactor must be positive.
	ResaleShare      float64 `json:"resale_share"`
	ResaleFloor      float64 `json:"resale_floor"`
	ResaleLifeFactor float64 `json:"resale_life_factor"`

	// BillingDayTicks is required whenever calendar can be locked or absent.
	// The selected billing day must divide ticks_per_month exactly.
	BillingDayTicks int64 `json:"billing_day_ticks,omitempty"`
}

// FleetConfig holds towing fees independently of optional operating costs.
type FleetConfig struct {
	// TowFeePerTile is dollars per tile of route distance between the car and
	// the depot it is towed to. Required: non-negative. Suggested: 2. Zero
	// (with a zero minimum) makes towing free.
	TowFeePerTile int `json:"tow_fee_per_tile"`

	// TowFeeMin floors the tow fee, so a nudge from the next block is not free
	// and the move-one-tile-per-tow exploit is never cheaper than driving.
	// Required: non-negative. Suggested: 25.
	TowFeeMin int `json:"tow_fee_min"`

	// TowCooldownTicks is how many ticks a car sits at the depot after its
	// first tow before it may move again. Required: non-negative. Suggested:
	// 20 on a city with 120-tick days. Zero disables the rest period.
	TowCooldownTicks int `json:"tow_cooldown_ticks"`

	// TowCooldownGrowth is the extra cooldown added for every tow the car has
	// already had, so a repeat offender is parked longer each time:
	// TowCooldownTicks + (car.Tows-1) * TowCooldownGrowth after the tow.
	// Required: non-negative. Suggested: 10. Ignored when TowCooldownTicks is
	// zero.
	TowCooldownGrowth int `json:"tow_cooldown_growth"`
}

// TierConfig is one rung of the progression ladder.
//
// A tier applies itself, for free, the first tick its Requires are satisfied;
// nothing is bought. Tier 0 must have no requirements and applies at tick 0.
type TierConfig struct {
	// ID is a stable identifier used by saves, events and the API.
	ID string `json:"id"`

	// Title and Description are display text.
	Title       string `json:"title"`
	Description string `json:"description"`

	// Requires gates when the tier applies.
	Requires TierRequires `json:"requires"`

	// Effects are applied in order and atomically: if any effect fails, or
	// would strand a kitchen or customer, none of them land.
	Effects []TierEffect `json:"effects"`

	// Unlocks names the mechanics (World.Unlocked) this tier enables. Each
	// must be a known Mechanic.
	Unlocks []string `json:"unlocks"`
}

// TierRequires are the conditions that make a tier eligible. A zero field is
// not a condition.
type TierRequires struct {
	MinTick       int64   `json:"min_tick,omitempty"`
	MinDeliveries int     `json:"min_deliveries,omitempty"`
	MinReputation float64 `json:"min_reputation,omitempty"`
}

// TierEffect is one atomic change a tier makes to the world. The Type
// selects which fields are meaningful; see applyEffect for the vocabulary.
//
//	build_bridge, pave_road   Tiles
//	reveal_district           District
//	add_kitchen               Entities (KitchenConfig shape)
//	add_customer              Entities (CustomerConfig shape)
//	add_charger               Entities (ChargerConfig shape)
//	add_depot                 Entities (DepotConfig shape)
//	upgrade_depot             DepotID, Charge
//	grant_car_class           Class
//	grant_money               Amount
//	grow_grid                 Width, Height (only grows; new cells are hidden buildings)
//
// The geographic effects mutate the City. The two grant effects are no-ops
// there and are applied by World.applyTier after the city effects succeed.
type TierEffect struct {
	// Type is one of the effect names listed above. Unknown types fail the
	// whole stage.
	Type string `json:"type"`

	// Tiles is the list of terrain writes for build_bridge / pave_road. Each
	// written tile is also revealed.
	Tiles []TileWrite `json:"tiles,omitempty"`

	// District names the district revealed by reveal_district.
	District string `json:"district,omitempty"`

	// Entities is a list of entity definitions added by add_kitchen /
	// add_customer / add_charger / add_depot. They are decoded from the same
	// JSON shapes the map file uses.
	Entities []json.RawMessage `json:"entities,omitempty"`

	// DepotID names the depot an upgrade_depot targets.
	DepotID string `json:"depot,omitempty"`

	// Charge replaces the target depot's charge slots for upgrade_depot. Zero
	// or negative leaves them unchanged.
	Charge int `json:"charge_slots,omitempty"`

	// Class is the car class made buyable by grant_car_class. It must name a
	// key in CarClasses.
	Class string `json:"class,omitempty"`

	// Amount is dollars granted by grant_money. It adds to both cash and
	// lifetime MoneyEarned.
	Amount int `json:"amount,omitempty"`

	// Width and Height are the new grid size for grow_grid. The grid only
	// grows: a dimension smaller than the current one fails the stage, and
	// zero keeps the current value. New cells are hidden building tiles.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

// TileWrite is one terrain change: put Terrain at (X,Y).
type TileWrite struct {
	// X is the column, east positive.
	X int `json:"x"`

	// Y is the row, south positive.
	Y int `json:"y"`

	// Terrain is one of the eight terrain names (water, building, road,
	// ground, depot, charger, kitchen, house). An unknown name fails the
	// tier.
	Terrain string `json:"terrain"`
}

// Growth effect type names.
const (
	EffectBuildBridge    = "build_bridge"
	EffectPaveRoad       = "pave_road"
	EffectRevealDistrict = "reveal_district"
	EffectAddKitchen     = "add_kitchen"
	EffectAddCustomer    = "add_customer"
	EffectAddCharger     = "add_charger"
	EffectAddDepot       = "add_depot"
	EffectUpgradeDepot   = "upgrade_depot"
	EffectGrantCarClass  = "grant_car_class"
	EffectGrantMoney     = "grant_money"
	EffectGrowGrid       = "grow_grid"
)
