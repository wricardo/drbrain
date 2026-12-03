package engine

import (
	"fmt"
	"slices"
	"sort"
)

// World is one playthrough: the city, the cars on it, and the clock.
//
// It owns the tick loop. Every state change the player can observe happens in
// exactly one of two places: a command (queuing a move, buying a car) or a
// tick (resolving queued moves, charging). Nothing else mutates the world,
// which keeps simulation reproducible.
//
// Disruptions are derived from the seed, historical tier/build decisions and
// window clock. Their transient caches are rebuilt on load; accepted contracts
// and player builds are saved decisions. A replay must not consult today's
// mutable topology to redraw an already-announced disruption.
type World struct {
	// City is the session's terrain and static entities. Applying a tier
	// mutates it (revealing districts, rewriting tiles); the source CityConfig
	// is never changed.
	City *City
	// Cars is the fleet in creation order. Commands address cars by ID, and
	// order-sensitive tick phases sort by ID, so append order never changes a
	// rule.
	Cars []*Car

	// carClasses is the catalogue this world was built from, so buying a car
	// does not need the original config.
	carClasses   map[string]CarClassConfig
	routeCache   routeMemo
	topoVersion  uint64
	ascensionCfg *AscensionConfig
	ascension    ascensionState

	// Tick is the number of ticks advanced so far. It starts at 0.
	Tick int64

	// Mode is how this run treats failure; see Mode. Set at tick 0 only.
	Mode Mode

	// RunOver is true once the run has ended; EndReason is one of the End*
	// constants and EndTick the tick it ended on. A finished world never
	// advances and rejects every mutation with ErrRunOver.
	RunOver   bool
	EndReason string
	EndTick   int64

	// FinalScore is the score frozen when the run ended. It is saved, because
	// the score reads the fleet and the ledger as they stood at EndRun and a
	// later recompute after any change to those rules would silently rewrite
	// history. Score() returns it once RunOver.
	FinalScore int

	// startMoney is the map's opening balance. The score's cash term is a
	// delta from it, not the absolute balance: starting money is capital, not
	// something the player earned.
	startMoney int

	// Paused stops Advance from doing anything. Commands are still accepted
	// while paused so a player can set up a move before resuming.
	Paused bool

	// NextCarSeq is the counter behind generated car ids.
	NextCarSeq int

	// Builds are saved player decisions, replayed after tier effects on restore.
	Builds []Build

	// Orders holds every order ever raised this session, in creation order.
	Orders []*Order

	// orderSeq is the counter behind generated order ids.
	orderSeq int

	// Ledger is money, reputation and the service/score counters.
	Ledger *Ledger

	// Seed makes every random decision reproducible. Spawning, jitter and
	// reward rounding all derive from (Seed, Tick, a label) rather than from a
	// stateful stream, so replay is exact.
	Seed uint64

	// spawn is the order-spawner's per-customer memory.
	spawn spawnState

	// ordersCfg is the pacing/economy table this world was built with.
	ordersCfg OrdersConfig

	// pressureCfg drives all intensity curves from tier and time in tier.
	pressureCfg       PressureConfig
	reputationCfg     *ReputationConfig
	calendarCfg       *CalendarConfig
	economyCfg        *EconomyConfig
	creditCfg         *CreditConfig
	automationCfg     *AutomationConfig
	proceduralCfg     *ProceduralConfig
	orderKindsCfg     map[OrderKind]OrderKindConfig
	authoredTierCount int
	proceduralWidth   int
	proceduralHeight  int
	proceduralBase    *City
	infrastructureCfg *InfrastructureConfig
	contractsCfg      *ContractsConfig
	contractsBaseCity *City
	// mods is the vehicle_mods catalogue this world was built with.
	mods modCatalogue
	// leaseCfg and gigCfg price fleet financing; nil means the city offers none.
	leaseCfg *LeaseConfig
	gigCfg   *GigConfig
	// kitchenEconCfg gives kitchens a P&L; nil means they have none.
	kitchenEconCfg *KitchenEconomicsConfig
	// businessCfg prices owning a kitchen; nil means ownership is not sold.
	businessCfg *BusinessConfig
	// marketCfg runs the valuation cycles; nil means a single fair price.
	marketCfg *MarketConfig
	// riskCfg prices the risk levers; nil means the city sells none.
	riskCfg *RiskConfig
	// Insured is the live policy, and surged the districts under surge pricing.
	// Both are saved decisions.
	Insured bool
	surged  map[string]bool

	// Businesses are the kitchens the player owns, keyed by kitchen id. Saved
	// decisions, replayed on load like builds.
	Businesses map[string]OwnedBusiness
	// Contracts are accepted monthly commitments, newest last. Each row keeps
	// the quote it was accepted at, so a later tier or reload cannot rewrite
	// terms; settlement is recorded on the row and is idempotent.
	Contracts            []Contract
	contractOffers       []ContractOffer
	contractOfferMonth   int64
	disruptionsCfg       *DisruptionsConfig
	disruptionBase       *City
	disruptions          []Disruption
	disruptionWindow     int64
	disruptionCacheValid bool
	disruptionBuildCount int
	disruptionTierCount  int
	disruptionCaps       disruptionCapState
	// Licenses records one-time automation purchases.
	Licenses          map[string]bool
	customerDistricts map[string]string
	districtNames     []string
	districtCustomers map[string][]string
	districtWindows   map[string]OutcomeWindow
	globalWindow      OutcomeWindow

	satisfactionCfg *SatisfactionConfig
	// Missing entries use the starting satisfaction, including customers
	// introduced by later tiers. Both maps are saved relationship history.
	satisfaction map[string]float64
	churnedUntil map[string]int64

	// closures holds the closures that have started and not yet expired.
	// They are re-derived from (seed, tick, tier) rather than read from a
	// save, so this slice is a cache of what has already been announced, not
	// authoritative game state.
	closures []Closure

	// fleet is the vehicle running-cost table, copied from the config.
	fleet FleetConfig

	// ticksPerMonth is the accounting month length for the monthly report.
	ticksPerMonth int64

	// maxEvents bounds the retained event feed.
	maxEvents int

	// maxReputation is the top of the reputation scale.
	maxReputation float64

	// autosaveTicks is how many ticks may pass between background saves.
	autosaveTicks int64

	// tiers is the progression ladder, copied from the config at construction
	// so a running world never reads back from the CityConfig.
	tiers []TierConfig

	// TierLog is the tiers applied so far, in order. It is SAVED (C3): when a
	// tier applied cannot be derived from the tick, because it depends on
	// history (deliveries, reputation) as well as the clock.
	TierLog []TierApplied

	// unlocked is the mechanics unlocked by applied tiers; derived from the
	// tier log on import.
	unlocked map[Mechanic]bool

	// buyableClasses is the car classes licensed by tiers so far. Also
	// derived from the replayed tier log; it gates requires_grant classes only.
	buyableClasses map[string]bool

	// Events accumulates what happened, newest last, for the player's feed.
	Events []Event

	// currentTickEvents collects the events of the tick in progress, so Advance
	// can return exactly what this tick produced. Slicing the retained event log
	// instead was wrong once the log trimmed: the tail of the log and the tail
	// of the tick are different things.
	currentTickEvents []Event

	// tickHook, when set, runs once after every completed tick. The session
	// installs it to record a per-tick snapshot without teaching the engine
	// about storage; production sessions leave it nil.
	tickHook    func()
	outcomeHook func(Outcome)
}

// Event is one thing that happened in the world, for the client feed.
type Event struct {
	// Tick is the world tick that produced the event.
	Tick int64
	// Type is one of the Event* constants; clients key filters and icons off it.
	Type string
	// Message is display text for the feed.
	Message string
	// CarID is the id of the car the event is about, or "" for a fleet-wide
	// event (tiers, contracts, grants, bankruptcy).
	CarID string
	// Pos is CarID's tile at emit time. It is only meaningful when CarID is
	// set: an event with no car leaves it at (0,0), which is why the GraphQL
	// field documents that (0,0) is ambiguous.
	Pos Position
}

// Event type names.
const (
	EventBlocked             = "car_blocked"
	EventTowed               = "car_towed"
	EventStranded            = "car_stranded"
	EventBoughtCar           = "car_bought"
	EventBoughtCharger       = "charger_bought"
	EventSoldCar             = "car_sold"
	EventPickedUp            = "order_picked_up"
	EventDelivered           = "order_delivered"
	EventExpired             = "order_expired"
	EventSpoiled             = "order_spoiled"
	EventBatchBonus          = "batch_bonus"
	EventTransfer            = "order_transferred"
	EventDeclined            = "order_declined"
	EventTier                = "tier_applied"
	EventRunOver             = "run_over"
	EventCustomerChurned     = "customer_churned"
	EventCustomerReturned    = "customer_returned"
	EventCustomerWonBack     = "customer_won_back"
	EventOperatingBill       = "operating_bill"
	EventInterest            = "interest_charged"
	EventBankruptcyWarning   = "bankruptcy_warning"
	EventAutopilotStuck      = "autopilot_stuck"
	EventLicenseBought       = "license_bought"
	EventBuiltInfrastructure = "infrastructure_built"
	EventContractAccepted    = "contract_accepted"
	EventContractSettled     = "contract_settled"
	EventContractOffered     = "contract_offered"
	EventContractPenalty     = "contract_penalty"
	EventDisruptionAnnounced = "disruption_announced"
	EventDisruptionStarted   = "disruption_started"
	EventDisruptionEnded     = "disruption_ended"
	EventModFitted           = "vehicle_mod_fitted"
	EventModRemoved          = "vehicle_mod_removed"
	EventLeasedCar           = "car_leased"
	EventLeaseEnded          = "car_lease_ended"
	EventGigHired            = "gig_driver_hired"
	EventGigEnded            = "gig_driver_ended"
	EventBusinessBought      = "business_bought"
	EventBusinessSold        = "business_sold"
	EventBusinessCapex       = "business_capex"
	EventBusinessLiquidated  = "business_liquidated"
	EventInsuranceEnrolled   = "insurance_enrolled"
	EventInsuranceCancelled  = "insurance_cancelled"
	EventOvertimeStarted     = "overtime_started"
)

// NewWorld builds a world with the fixed default seed, for tests and tooling
// where runs must be comparable. It validates the config and installs the
// InitialCars exactly as NewWorldSeeded does; real sessions use NewWorldSeeded
// with RandomSeed instead.
func NewWorld(city *City, cfg *CityConfig) (*World, error) {
	return NewWorldSeeded(city, cfg, defaultSeed)
}

// defaultSeed is the fixed seed used when a caller does not care. Sessions in
// the real game pass a random one; tests and the harness rely on this being
// stable so runs are comparable.
const defaultSeed uint64 = 0x5eed5eed

// NewWorldSeeded builds a world with an explicit seed. Order spawning, jitter,
// rewards and closures all derive from (seed, tick, label), so the same seed and
// commands replay exactly. It validates cfg even when it was built in code,
// places InitialCars in authored order, and returns an error for an unwalkable
// or over-capacity start tile.
func NewWorldSeeded(city *City, cfg *CityConfig, seed uint64) (*World, error) {
	// Validate here as well as in the loader, so a config built in code
	// (tests, the harness, an API caller) fails loudly on a missing knob
	// instead of silently running with a zeroed multiplier.
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if err := cfg.validateRewardCoverage(); err != nil {
		return nil, err
	}
	if err := cfg.validatePlayability(); err != nil {
		return nil, err
	}
	return newWorld(city, cfg, seed, true)
}

// NewWorldRestore builds a world for an already-validated city config, e.g.
// replaying a recorded frame or loading a save. It skips the tier-schedule
// reachability proof, which clones and floods the whole city once per tier and
// dominates the cost of rebuilding a world; that proof already ran when the
// session was created and cannot change for an immutable config.
//
// Callers must not use it for untrusted configs: NewWorldSeeded is the
// validation gate.
func NewWorldRestore(city *City, cfg *CityConfig, seed uint64) (*World, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return newWorld(city, cfg, seed, false)
}

func newWorld(city *City, cfg *CityConfig, seed uint64, validateSchedule bool) (*World, error) {
	w := &World{
		City:           city,
		Mode:           ModeStandard,
		carClasses:     make(map[string]CarClassConfig, len(cfg.CarClasses)),
		Ledger:         newStartLedger(cfg),
		startMoney:     cfg.StartMoney,
		Seed:           seed,
		ordersCfg:      cfg.Orders,
		pressureCfg:    cfg.Pressure,
		fleet:          *cfg.Fleet,
		ticksPerMonth:  int64(cfg.TicksPerMonth),
		maxEvents:      cfg.MaxEvents,
		maxReputation:  cfg.MaxReputation,
		autosaveTicks:  int64(cfg.AutosaveTicks),
		tiers:          append([]TierConfig(nil), cfg.Tiers...),
		buyableClasses: map[string]bool{},
		unlocked:       map[Mechanic]bool{},
	}
	for name, class := range cfg.CarClasses {
		class.RestrictedTerrain = append([]string(nil), class.RestrictedTerrain...)
		class.PeakBannedDistricts = append([]string(nil), class.PeakBannedDistricts...)
		w.carClasses[name] = class
	}
	w.ascensionCfg = cloneAscensionConfig(cfg.Ascension)
	w.infrastructureCfg = cloneInfrastructureConfig(cfg.Infrastructure)
	if cfg.FleetFinancing != nil {
		settings := *cfg.FleetFinancing
		w.leaseCfg = &settings
	}
	if cfg.GigDriver != nil {
		settings := *cfg.GigDriver
		w.gigCfg = &settings
	}
	if cfg.Risk != nil {
		settings := *cfg.Risk
		w.riskCfg = &settings
	}
	if cfg.Market != nil {
		settings := *cfg.Market
		w.marketCfg = &settings
	}
	if cfg.Business != nil {
		settings := *cfg.Business
		w.businessCfg = &settings
	}
	if cfg.KitchenEconomics != nil {
		settings := *cfg.KitchenEconomics
		settings.ItemPrice = make(map[string]int, len(cfg.KitchenEconomics.ItemPrice))
		for item, price := range cfg.KitchenEconomics.ItemPrice {
			settings.ItemPrice[item] = price
		}
		w.kitchenEconCfg = &settings
	}
	if cfg.VehicleMods != nil {
		w.mods.mods = make(map[string]VehicleModConfig, len(cfg.VehicleMods.Mods))
		for id, mod := range cfg.VehicleMods.Mods {
			mod.Classes = append([]string(nil), mod.Classes...)
			mod.Excludes = append([]string(nil), mod.Excludes...)
			w.mods.mods[id] = mod
		}
	}
	w.disruptionsCfg = cloneDisruptionsConfig(cfg.Disruptions)
	w.contractOfferMonth = -1
	if cfg.Contracts != nil {
		settings := *cfg.Contracts
		w.contractsCfg = &settings
	}
	if cfg.Contracts != nil || cfg.Disruptions != nil || cfg.Procedural != nil {
		// Historical schedules and district recipes share an immutable baseline.
		baseline := city.Clone()
		w.contractsBaseCity, w.disruptionBase, w.proceduralBase = baseline, baseline, baseline
	}
	if cfg.Satisfaction != nil {
		settings := *cfg.Satisfaction
		w.satisfactionCfg = &settings
	}
	if cfg.Reputation != nil {
		settings := *cfg.Reputation
		w.reputationCfg = &settings
	}
	if cfg.Calendar != nil {
		settings := *cfg.Calendar
		settings.DemandCurve = append([][2]float64(nil), cfg.Calendar.DemandCurve...)
		w.calendarCfg = &settings
	}
	if cfg.Economy != nil {
		settings := *cfg.Economy
		w.economyCfg = &settings
	}
	if cfg.Credit != nil {
		settings := *cfg.Credit
		w.creditCfg = &settings
	}
	if cfg.Automation != nil {
		settings := *cfg.Automation
		w.automationCfg = &settings
	}
	if cfg.Procedural != nil {
		settings := *cfg.Procedural
		w.proceduralCfg = &settings
	}
	w.authoredTierCount = len(cfg.Tiers)
	w.proceduralWidth, w.proceduralHeight = cfg.Width, cfg.Height
	for _, tier := range cfg.Tiers {
		for _, effect := range tier.Effects {
			if effect.Type == EffectGrowGrid {
				w.proceduralWidth = max(w.proceduralWidth, effect.Width)
				w.proceduralHeight = max(w.proceduralHeight, effect.Height)
			}
		}
	}
	w.Licenses = map[string]bool{}
	w.Businesses = map[string]OwnedBusiness{}
	w.orderKindsCfg = make(map[OrderKind]OrderKindConfig, len(cfg.OrderKinds))
	for kind, rule := range cfg.OrderKinds {
		if rule.SizeByP != nil {
			curve := *rule.SizeByP
			rule.SizeByP = &curve
		}
		w.orderKindsCfg[kind] = rule
	}
	w.spawn.NextEligibleTick = map[string]int64{}

	// Deterministic car ordering: the sim and every replay depend on it.
	for i, ic := range cfg.InitialCars {
		pos := ic.Pos
		if !city.Walkable(pos) {
			return nil, fmt.Errorf("initial car %d at %s is not on walkable terrain", i, pos)
		}
		// Authored positions must respect the same occupancy limit the mover
		// enforces, or a map could start in a state the engine would never
		// allow a car to drive into: two cars sharing a road tile, both stuck
		// reporting `occupied` the moment either tries to leave and come back.
		if w.tileFull(pos) {
			return nil, fmt.Errorf("initial car %d at %s overlaps %d other car(s); %s holds at most %d",
				i, pos, w.carsAt(pos), pos, city.CarCapacity(pos))
		}
		name := ic.Name
		if name == "" {
			name = fmt.Sprintf("Car %d", i+1)
		}
		car, err := NewCar(fmt.Sprintf("car_%d", i+1), name, ic.Class, pos, cfg.CarClasses)
		if err != nil {
			return nil, err
		}
		w.Cars = append(w.Cars, car)
	}
	w.NextCarSeq = len(cfg.InitialCars) + 1
	if validateSchedule {
		if err := w.validateTierSchedule(); err != nil {
			return nil, err
		}
	}
	// Tier 0 is the free starting rung: it applies at tick 0, before anyone
	// can act, and is part of the log like every other tier.
	if err := w.applyTier(0, tierApplyOpts{quiet: true}); err != nil {
		return nil, err
	}
	w.rebuildCustomerDistricts()
	w.Ledger.Reputation = w.maxReputation * w.reputationSettings().InitialRate
	w.Ledger.ReputationEntries[0].Delta = w.Ledger.Reputation
	w.Ledger.ReputationEntries[0].Balance = w.Ledger.Reputation
	if err := w.ensureNextProceduralTier(); err != nil {
		return nil, err
	}
	w.rebuildDisruptions()
	return w, nil
}

// newStartLedger creates the opening cash and service aggregate.
func newStartLedger(cfg *CityConfig) *Ledger {
	l := NewLedger(cfg.StartMoney)
	l.Reputation = cfg.MaxReputation * 0.9
	l.ReputationEntries = append(l.ReputationEntries, ReputationEntry{
		Seq:     0,
		Tick:    0,
		Delta:   l.Reputation,
		Balance: l.Reputation,
		Reason:  ReputationOpening,
		Memo:    "opening standing",
	})
	return l
}

// TicksPerMonth returns the accounting month length from the map config.
func (w *World) TicksPerMonth() int { return int(w.ticksPerMonth) }

// MaxEvents is how many feed entries the world retains before it drops the
// oldest. Clients use it to tell a gap from a quiet stretch.
func (w *World) MaxEvents() int { return w.maxEvents }

// SetTickHook installs a callback that runs after every completed tick.
//
// It exists so a session can record a per-tick snapshot without the engine
// knowing about storage. The hook runs synchronously at the end of Advance,
// before Advance returns, so it observes the tick that just completed and is
// subject to the same lock the caller holds. It must be quick and must not
// mutate the world; nil removes it.
func (w *World) SetTickHook(fn func()) { w.tickHook = fn }

// SetOutcomeHook observes terminal transitions at their actual tick. Tooling
// may classify service by calendar phase without retaining or rescanning orders.
// The callback must not mutate the world; nil removes it.
func (w *World) SetOutcomeHook(fn func(Outcome)) { w.outcomeHook = fn }

// AutosaveTicks returns how many world ticks may pass between background saves.
func (w *World) AutosaveTicks() int64 { return w.autosaveTicks }

// MonthForTick returns the 1-based accounting month containing tick using this
// world's configured month length. Month 1 is ticks 0..TicksPerMonth()-1;
// negative ticks report month 1. There is no wall calendar: months exist only
// to bucket the cash statement.
func (w *World) MonthForTick(tick int64) int {
	return monthForTick(tick, w.ticksPerMonth)
}

// Car returns the live car with the given id, not a copy. Mutating it changes
// the world; on a running session, do it inside Session.Do so the ticker sees a
// consistent state.
func (w *World) Car(id string) (*Car, bool) {
	for _, c := range w.Cars {
		if c.ID == id {
			return c, true
		}
	}
	return nil, false
}

// MaxQueuedMoves bounds a car's movement backlog. A queued route is a plan,
// not a lease: the cap keeps a runaway client from parking an unbounded slice
// in every save while still allowing a full cross-map route.
const MaxQueuedMoves = 64

// QueueMove appends one step to a car's movement queue. One-direction form of
// QueueMoves, kept because a single step is the common case in bots and tests.
func (w *World) QueueMove(carID string, dir Direction) error {
	return w.QueueMoves(carID, []Direction{dir})
}

// QueueMoves appends a whole route to a car's movement queue. This is the
// manual driving command: it does not move the car, it schedules one step per
// queued direction. Queued steps execute one per tick in order, so a client can
// preload a route and then advance the clock, which is what lets an agent drive
// at 2x/4x without missing a tick to a round trip — and, because the route
// lands in one call, without a round trip (or a batch of aliased mutations) per
// tile.
//
// Queueing is all-or-nothing: a route that would overflow the cap queues
// nothing, so a rejected batch can never leave half a plan behind. It is
// deliberately not an error when a step would be illegal; that rejection
// happens at tick time so the player sees the world's answer (and so a wall
// does not silently swallow a command before the tick it applies to). The
// early exits are caller bugs or contract limits: an unknown car or direction,
// an empty route, and a route that does not fit the queue.
func (w *World) QueueMoves(carID string, dirs []Direction) error {
	if err := w.guard(); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if len(dirs) == 0 {
		return fmt.Errorf("no directions to queue")
	}
	for _, dir := range dirs {
		if !dir.Valid() {
			return fmt.Errorf("bad direction %q", dir)
		}
	}
	// Automation plans its own steps, so a manual command replaces them rather
	// than competing for the same cap. Count what would be queued after that.
	pending := car.pendingMoveCount()
	if car.AutoRun || len(car.Stops) > 0 {
		pending = 0
	}
	if total := pending + len(dirs); total > MaxQueuedMoves {
		return fmt.Errorf("%w: %d steps would be queued, cap %d", ErrMoveQueueFull, total, MaxQueuedMoves)
	}
	if car.AutoRun || len(car.Stops) > 0 {
		cancelAutomation(car)
	}
	for _, dir := range dirs {
		if car.QueuedMove == "" {
			car.QueuedMove = dir
			continue
		}
		car.MoveQueue = append(car.MoveQueue, dir)
	}
	return nil
}

// ClearMoves drops a car's entire movement plan, including the step queued for
// the next tick. It is the replanning primitive: without it a client that
// preloaded a route could not cancel it as traffic or closures change.
func (w *World) ClearMoves(carID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	cancelAutomation(car)
	return nil
}

// Advance runs exactly one tick and returns the events it produced. A paused
// or finished world does nothing and returns nil.
//
// The order is fixed so a replay of (seed, commands) reproduces the world.
// The numbers are the ones used by the phase comments in the body:
//  1. replan automatic routes (stepAutopilot)
//  2. plan and resolve moves together in car id order
//  3. arrival work for the cars that moved (kitchen strikes,
//     markKitchenArrival, resolveTileInteractions), then waiting kitchens and
//     order-kind ticks
//  4. charge cars, assigning depot charge slots in car id order
//  5. apply council tiers before spawning
//  6. spawn due orders
//  7. expire overdue orders
//  8. maintain customer relationships after every outcome, including expiry
//  9. announce/start/end disruptions after this tick's movement
//  10. bill daily operations, then monthly interest
//  11. settle contracts before the bankruptcy decision
//  12. check bankruptcy at month boundaries, then increment Tick
func (w *World) Advance() []Event {
	if w.RunOver || w.Paused {
		return nil
	}
	// Events are captured as they are emitted rather than sliced off the log at
	// the end: the log is trimmed to max_events, and a slice of the trimmed log
	// silently returned nothing once the trim point passed the tick's first
	// event.
	w.currentTickEvents = w.currentTickEvents[:0]
	// 1. Automation proposes moves before the shared movement resolver.
	// Order assignment is always the client's decision; auto-run only drives
	// whatever is already assigned to the car.
	w.stepAutopilot()

	// 2. Moves. Sorting by id (not slice order) makes the result independent
	// of how cars were appended, so buying a car never changes how existing
	// cars behave on the same tick.
	ordered := make([]*Car, len(w.Cars))
	copy(ordered, w.Cars)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })

	// Plan first, resolve second. Planning consumes each queued move and applies
	// the checks that do not depend on the rest of the fleet; resolving then
	// decides between blocked moves together, so a follower is admitted and a
	// head-on swap is not. Resolving per car, one at a time, made the answer
	// depend on id order rather than on whether there was room.
	plans := make([]plannedMove, 0, len(ordered))
	for _, car := range ordered {
		if plan, ok := w.planMove(car); ok {
			plans = append(plans, plan)
		}
	}
	moved := w.resolveMoves(plans)

	// 3. Arrival work runs only for cars that actually moved. A car parked
	// on a kitchen with a freshly assigned order collects on its next step,
	// not by standing still — otherwise assignment alone would complete work.
	w.stepKitchenStrikes()
	for _, car := range moved {
		w.markKitchenArrival(car)
		w.resolveTileInteractions(car)
	}
	w.resolveWaitingKitchens()
	w.stepOrderKinds()

	// 4. Charging. A car on a charging tile regains charge over ticks rather
	// than instantly, which is what forces planning instead of teleporting
	// home for free. A depot with fewer charge slots than parking spaces serves
	// only the first slots drivers in car id order; the rest stay put and gain
	// nothing this tick, so a crowded yard drains in id order instead of all at
	// once. Cars already full take no slot, so they never block a charge.
	charged := make(map[Position]int)
	for _, car := range ordered {
		w.chargeCar(car, charged)
	}

	// 5. Tier progression precedes spawning: a tier that applies this tick
	// changes the city before new orders are raised in it.
	w.stepTiers()

	// 6. Spawn due orders.
	w.spawnOrders()

	// 7. Expire overdue orders.
	w.expireOrders()

	// 8. Relationship maintenance follows every outcome, including expiry.
	w.stepSatisfaction()

	// 9. Announce/start/end disruptions after this tick's movement.
	w.stepDisruptions()

	// 10. Operating bills follow the player's movement and parking decisions.
	w.billEconomy()
	w.billInterest()

	// 11. Contract settlements precede the bankruptcy decision.
	w.stepContracts()

	// 12. Recurring expenses and interest can put a run beyond its credit line.
	w.checkBankruptcy()

	w.Tick++
	if w.tickHook != nil {
		w.tickHook()
	}
	return append([]Event(nil), w.currentTickEvents...)
}

// advanceCar runs the movement half of a tick for one car. It is used by tests
// that want to check a single movement rule without advancing the clock, and
// deliberately shares stepCar's validation rather than duplicating it.
func (w *World) advanceCar(car *Car) bool {
	return w.stepCar(car)
}

// AdvanceNoPause runs one tick regardless of the Paused flag.
//
// Paused is a session-level convenience (sessions start paused because driving
// is manual), not a game rule, so simulation tests and the harness need a way
// to step the world without first unpausing. It shares the body of Advance.
func (w *World) AdvanceNoPause() []Event {
	wasPaused := w.Paused
	w.Paused = false
	evs := w.Advance()
	w.Paused = wasPaused
	return evs
}

// stepCar attempts the car's queued move for this tick. It reports whether the
// car actually changed position, which is what decides if tile interactions
// run.
//
// It is a one-car tick: the car is planned, then resolved as the only mover.
// The occupancy fixpoint in resolveMoves therefore sees every other car as
// stationary, which is exactly the right answer for a single step. Advance goes
// through the same two phases with the whole fleet, so the rules cannot drift
// between the tested single-car path and the real one.
func (w *World) stepCar(car *Car) bool {
	plan, ok := w.planMove(car)
	if !ok {
		return false
	}
	return len(w.resolveMoves([]plannedMove{plan})) > 0
}

// plannedMove is a move that has passed every check that does not depend on the
// other cars this tick: direction, street works, terrain and battery.
type plannedMove struct {
	car  *Car
	dir  Direction
	next Position
	cost int
}

// planMove validates the car's queued move and consumes the queue. The
// rejections it can emit are all static — none of them depend on what the other
// cars did this tick — which is what lets Advance decide the whole fleet's moves
// before applying any of them.
func (w *World) planMove(car *Car) (plannedMove, bool) {
	// A towed car rests at the depot before it may drive again. The check runs
	// before the queue is consumed: the rest is not the player's plan failing,
	// and draining their route while the car cannot move would lose it. The
	// message names the end tick rather than the remaining count so the feed
	// announces the rest period once instead of every tick.
	if car.TowCooldownUntil > w.Tick {
		w.blocked(car, RejectTowed,
			fmt.Sprintf("%s is resting at the depot until tick %d after a tow", car.Name, car.TowCooldownUntil))
		return plannedMove{}, false
	}
	dir := car.popMove()
	if dir == "" {
		return plannedMove{}, false
	}

	if car.Battery <= 0 {
		w.blocked(car, RejectNoBattery, fmt.Sprintf("%s has no battery left", car.Name))
		return plannedMove{}, false
	}
	// A gig driver who has not turned up today leaves the car parked where it
	// is. The step is spent, like any other refusal, so a preloaded route does
	// not fire in a burst the moment the driver returns: the absence is a fact
	// about the day, and the plan stays the player's to rebuild.
	if w.gigNoShow(car) {
		w.blocked(car, RejectNoDriver, fmt.Sprintf("%s's gig driver did not turn up today", car.Name))
		return plannedMove{}, false
	}

	next, ok := car.Pos.Neighbour(dir)
	if !ok {
		car.LastReject = RejectBadDirection
		return plannedMove{}, false
	}
	// Street works close a tile to ENTRY. Leaving one is always allowed: the
	// check is on the destination, so a car standing on a tile that closes
	// under it can still drive off. Sealing a car in with a scheduled event
	// the player did not choose would be a bug with a timer, not a decision.
	if w.ClosedAt(next) && !w.carIgnoresClosures(car) {
		w.blocked(car, RejectClosed,
			fmt.Sprintf("%s cannot go %s: street closed for works", car.Name, dir))
		return plannedMove{}, false
	}
	if !w.City.Walkable(next) {
		t, onGrid := w.City.At(next)
		if !onGrid {
			// The grid edge is a different answer from fog or terrain, and
			// reporting it as "unexplored" made a map boundary look like a
			// district the player had not bought yet.
			w.blocked(car, RejectOffGrid,
				fmt.Sprintf("%s cannot go %s: that is the edge of the map", car.Name, dir))
			return plannedMove{}, false
		}
		w.blocked(car, RejectBlocked,
			fmt.Sprintf("%s cannot go %s: %s", car.Name, dir, w.blockReason(next, t)))
		return plannedMove{}, false
	}
	terrain, _ := w.City.At(next)
	if w.vehicleAccessRestricted(car, next, terrain) {
		w.blocked(car, RejectRestricted,
			fmt.Sprintf("%s cannot go %s: %s", car.Name, dir, w.blockReasonForCar(next, terrain, car)))
		return plannedMove{}, false
	}

	cost := w.disruptionMoveCost(next, car.Class)
	if car.Battery < cost {
		// Not enough charge to enter this tile. The car stays put; it is not
		// stranded yet unless it has no charge at all.
		w.blocked(car, RejectNoBattery,
			fmt.Sprintf("%s needs %d battery for %s, has %d", car.Name, cost, dir, car.Battery))
		return plannedMove{}, false
	}

	return plannedMove{car: car, dir: dir, next: next, cost: cost}, true
}

// resolveMoves decides which of this tick's planned moves actually happen, then
// applies them. plans must be in car-id order; the result is deterministic
// regardless of how the fleet slice was built.
//
// The decision is a fixpoint rather than a single pass, and that is the whole
// point:
//
//   - A single pass that reads live positions lets a car follow another into the
//     tile it just left only if the leader happens to be resolved first. With
//     one shared rule the order would decide the outcome, so the rule would be
//     "lower id wins", not "there is room".
//   - A single pass that ignores other moving cars cannot tell a follower from a
//     head-on swap, and would let two cars pass through each other.
//
// So each round retries the moves that were blocked, against the positions every
// car would hold if the moves decided so far all went through. A follower's
// destination empties as its leader commits and it goes on a later round; a
// head-on pair each occupies the other's destination in every round, so neither
// ever commits. Rounds stop when a full pass commits nothing, which is at most
// len(plans) rounds.
//
// Committing is a separate final pass in id order so the event log stays in car
// id order — the fixpoint may commit a follower before its leader, and a feed
// that reported the follower first would read as if it had overtaken.
func (w *World) resolveMoves(plans []plannedMove) []*Car {
	if len(plans) == 0 {
		return nil
	}

	// Where each car would stand given the moves decided so far. Stationary cars
	// are in here at their current position, which is what makes a car's tile
	// count as occupied until that car actually moves.
	pos := make(map[string]Position, len(w.Cars))
	for _, c := range w.Cars {
		pos[c.ID] = c.Pos
	}
	countAt := func(p Position) int {
		n := 0
		for _, q := range pos {
			if q == p {
				n++
			}
		}
		return n
	}

	// Contested empty tiles go to the car that has been refused longest, then to
	// the lower id. Plain id order let a car that had just stepped aside to free
	// a tile walk straight back into it ahead of the car that was waiting for it.
	// Only the order of the fixpoint changes; the commit pass below still reports
	// in car id order.
	decided := make(map[string]bool, len(plans))
	pending := slices.Clone(plans)
	slices.SortStableFunc(pending, func(a, b plannedMove) int { return b.car.StuckTicks - a.car.StuckTicks })
	for len(pending) > 0 {
		var still []plannedMove
		for _, mv := range pending {
			if countAt(mv.next) < w.City.CarCapacity(mv.next) {
				pos[mv.car.ID] = mv.next
				decided[mv.car.ID] = true
				continue
			}
			still = append(still, mv)
		}
		if len(still) == len(pending) {
			// No progress: every remaining move is blocked by a car that is
			// itself staying put. Retrying is pointless.
			break
		}
		pending = still
	}

	moved := make([]*Car, 0, len(plans))
	for _, mv := range plans {
		car := mv.car
		if !decided[mv.car.ID] {
			w.blocked(mv.car, RejectOccupied,
				fmt.Sprintf("%s cannot go %s: another car is already there", mv.car.Name, mv.dir))
			mv.car.noteStandoff(mv.next)
			continue
		}

		car.Pos = mv.next
		car.Battery -= mv.cost
		car.StepsTaken++
		car.LastReject = RejectNone
		car.rejectAnnounced = ""
		car.clearStandoff()

		if car.Battery <= 0 && !w.City.ChargingAt(car.Pos) {
			w.emit(EventStranded, car, fmt.Sprintf("%s is out of battery at %s", car.Name, car.Pos))
		}
		moved = append(moved, car)
	}
	return moved
}

// CarsAt counts the cars currently standing on p.
//
// Exported because contention is a player-facing fact now that a tile has a car
// capacity: a tool, a UI badge or the simulation harness all need to ask "is
// this charger taken" without re-deriving it from the fleet and getting a
// different answer from the mover.
func (w *World) CarsAt(p Position) int {
	n := 0
	for _, c := range w.Cars {
		if c.Pos == p {
			n++
		}
	}
	return n
}

// carsAt is the internal spelling used by the mover.
func (w *World) carsAt(p Position) int { return w.CarsAt(p) }

// HasRoom reports whether p holds one more car right now: it compares the live
// car count with City.CarCapacity. Depots, kitchens and customer addresses are
// unlimited; a standalone charger holds its authored capacity (default 1);
// every other on-grid tile holds one, and off-grid holds none. This checks
// occupancy only, not whether a car could drive there.
func (w *World) HasRoom(p Position) bool {
	return w.carsAt(p) < w.City.CarCapacity(p)
}

// tileFull reports whether p already holds as many cars as the terrain allows.
//
// It is a live scan of car positions rather than a cached occupancy grid on
// purpose: positions are the only truth, every mutation site already updates
// car.Pos, and a cache is one more thing a reload or a Tow could get wrong. The
// fleet is a handful of cars, so the scan costs nothing.
//
// It answers "is this tile full right now", which is the question BuyCar and Tow
// ask. Movement does NOT call it: a mover needs to know what the tile will hold
// after this tick's other moves, which is what resolveMoves computes.
func (w *World) tileFull(p Position) bool {
	limit := w.City.CarCapacity(p)
	if limit <= 0 {
		return true
	}
	return w.carsAt(p) >= limit
}

// blockReason explains why a walkable-looking tile is not enterable.
//
// Hidden is checked before terrain because a hidden tile's terrain is a
// secret: reporting "water" for a fogged tile would leak the map.
func (w *World) blockReason(p Position, t CellType) string {
	if w.City.IsHidden(p) {
		return "unexplored"
	}
	if !t.Passable() {
		return string(t)
	}
	return "unreachable"
}

// chargeCar tops a car up by the tile's charge rate when it sits on a charging
// tile, subject to the tile's simultaneous-charging limit.
//
// Every charging tile bills by the energy it delivers: a depot at
// charging.depot_price_per_tick (zero keeps it free), a standalone charger at
// its own price. The bill accrues on the car and is written to the checking
// account once, when the car fills or leaves the bay. A ledger row per tick
// would bury deliveries under a dozen identical lines for one top-up.
//
// charged counts, per position, how many cars have already taken a charge this
// tick. The caller iterates cars in id order, which is what makes the answer
// deterministic when a depot has more cars than slots. A car that is already
// full returns before touching that count, so parking a charged car does not
// consume a bay.
func (w *World) chargeCar(car *Car, charged map[Position]int) {
	if !w.City.ChargingAt(car.Pos) || car.Full() {
		w.settleCharging(car)
		return
	}
	rate := w.carChargeRate(car, car.Pos)
	price := w.carChargePrice(car, car.Pos)
	source := w.chargeSource(car.Pos)
	// Moving from one paid charger to another (or onto a free source) ends the
	// previous session before a new one starts, so the memo names the right
	// charger and two sessions cannot merge into one line.
	if car.ChargeDue > 0 && (price <= 0 || car.ChargeSource != source) {
		w.settleCharging(car)
	}
	if slots := w.City.ChargeSlotsAt(car.Pos); slots > 0 && charged[car.Pos] >= slots {
		return
	}
	before := car.Battery
	car.Battery = min(car.Battery+rate, car.Class.MaxBattery)
	gained := car.Battery - before
	if gained <= 0 {
		return
	}
	charged[car.Pos]++
	cost := 0
	if price > 0 {
		cost = chargeCost(price, rate, gained)
		car.ChargeDue += cost
		car.ChargeUnits += gained
		car.ChargeSource = source
	}
	if car.Full() {
		w.settleCharging(car)
	}
}

// chargeCost prices one tick of charging from the energy it actually
// delivered. PricePerTick is the price of a full tick at rate units, so a
// partial tick costs proportionally less; rounding up keeps a one-unit top-up
// from being free. With price $1 and rate 2, one unit costs $1 and a full tick
// also costs $1; with price $4 and rate 6, one unit costs $1 and a full tick
// costs $4. This is the fair-by-energy model without fractional dollars.
func chargeCost(price, rate, gained int) int {
	if price <= 0 || rate <= 0 || gained <= 0 {
		return 0
	}
	cost := (price*gained + rate - 1) / rate
	if cost < 1 {
		cost = 1
	}
	return cost
}

// settleCharging writes the car's open charging session to the cash ledger and
// clears it. It is a no-op when the car owes nothing, so callers can call it on
// every tile change.
func (w *World) settleCharging(car *Car) {
	due := car.ChargeDue
	units := car.ChargeUnits
	source := car.ChargeSource
	car.ChargeDue = 0
	car.ChargeUnits = 0
	car.ChargeSource = ""
	if due <= 0 {
		return
	}
	if source == "" {
		source = "charger"
	}
	unitWord := "units"
	if units == 1 {
		unitWord = "unit"
	}
	w.recordCash(CashCharging, -due, car, "", fmt.Sprintf("%d %s at %s", units, unitWord, source))
}

// chargeRate is how much battery a tile restores per tick. Depots use the
// city's depot rate; a standalone charger uses its own rate, which the city
// normalises to charging.charger_rate at load. Any other tile returns zero:
// unlike the old implementation, this no longer reports a charger rate for
// plain road.
func (w *World) chargeRate(p Position) int {
	if w.ChargingOutageAt(p) {
		return 0
	}
	t, ok := w.City.At(p)
	if !ok {
		return 0
	}
	switch t {
	case DepotTile:
		return w.City.Charging.DepotRate
	case ChargerTile:
		if ch, ok := w.City.ChargerAt(p); ok {
			return ch.Rate
		}
		return w.City.Charging.ChargerRate
	}
	return 0
}

// chargePrice is the dollars charged for one full tick on p. A depot uses the
// city's depot price; a standalone charger uses its own price or the city
// default. Non-charging tiles are free.
func (w *World) chargePrice(p Position) int {
	t, ok := w.City.At(p)
	if !ok {
		return 0
	}
	switch t {
	case DepotTile:
		return w.City.Charging.DepotPricePerTick
	case ChargerTile:
		if ch, ok := w.City.ChargerAt(p); ok {
			return ch.PricePerTick
		}
		return w.City.Charging.ChargerPricePerTick
	}
	return 0
}

// carChargeRate is the battery a car takes from tile p per tick, after its
// fitted charge-rate mod (a fast-charge port). The tile still decides whether
// there is any charge to take at all.
func (w *World) carChargeRate(car *Car, p Position) int {
	rate := w.chargeRate(p)
	if rate <= 0 || car == nil || car.Class.ChargeRatePct == 0 {
		return rate
	}
	return max(1, pctAdjust(rate, car.Class.ChargeRatePct))
}

// carChargePrice is the dollar price of one full tick on p for this car, after
// its fitted charge-price mod. A fast-charge port raises the unit price, which
// is the drawback that pairs with its rate.
func (w *World) carChargePrice(car *Car, p Position) int {
	price := w.chargePrice(p)
	if price <= 0 || car == nil || car.Class.ChargePricePct == 0 {
		return price
	}
	return max(1, pctAdjust(price, car.Class.ChargePricePct))
}

// chargeSource names the paid depot or charger in the ledger memo.
func (w *World) chargeSource(p Position) string {
	for _, d := range w.City.Depots {
		if d.Pos == p && d.ID != "" {
			return d.ID
		}
	}
	if ch, ok := w.City.ChargerAt(p); ok && ch.ID != "" {
		return ch.ID
	}
	return "charger"
}

// unitPrice is the dollars one battery unit costs at p for a car with no
// modifications: the tick price spread over the tick's rate. Zero for free or
// non-charging tiles.
func (w *World) unitPrice(p Position) float64 {
	return chargeUnitPrice(w.chargePrice(p), w.chargeRate(p))
}

// carUnitPrice is unitPrice for a specific car, so a modded rate and price are
// priced as that car will actually be billed.
func (w *World) carUnitPrice(car *Car, p Position) float64 {
	return chargeUnitPrice(w.carChargePrice(car, p), w.carChargeRate(car, p))
}

func chargeUnitPrice(price, rate int) float64 {
	if price <= 0 || rate <= 0 {
		return 0
	}
	return float64(price) / float64(rate)
}

// refillCost is what charging `units` at p bills for an unmodified car: whole
// ticks at the tick price and the final partial tick by energy, exactly as
// chargeCar accrues it.
func (w *World) refillCost(p Position, units int) int {
	return chargeRefillCost(w.chargePrice(p), w.chargeRate(p), units)
}

// carRefillCost is refillCost for a specific car, including its charge mods.
func (w *World) carRefillCost(car *Car, p Position, units int) int {
	return chargeRefillCost(w.carChargePrice(car, p), w.carChargeRate(car, p), units)
}

func chargeRefillCost(price, rate, units int) int {
	if price <= 0 || rate <= 0 || units <= 0 {
		return 0
	}
	return units/rate*price + chargeCost(price, rate, units%rate)
}

// BuyCar purchases a car of the named class at the named depot, spending its
// price. Multi-car is gated by money alone: the engine has always supported N
// cars, so buying is the only thing standing between a new player and a fleet.
func (w *World) BuyCar(class, depotID string) (*Car, error) {
	if err := w.guard(); err != nil {
		return nil, err
	}
	cc, ok := w.carClasses[class]
	if !ok {
		return nil, fmt.Errorf("unknown car class %q", class)
	}
	if err := w.BuyCarClass(class); err != nil {
		return nil, err
	}
	depot, ok := w.depot(depotID)
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrNoDepot, depotID)
	}
	if !w.canSpend(cc.Price) {
		return nil, fmt.Errorf("%s costs $%d, you have $%d", class, cc.Price, w.Ledger.Money)
	}

	id := fmt.Sprintf("car_%d", w.NextCarSeq)
	name := fmt.Sprintf("%s %d", titleWord(class), w.NextCarSeq)
	car, err := NewCar(id, name, class, depot.Pos, map[string]CarClassConfig{class: cc})
	if err != nil {
		return nil, err
	}
	car.PurchasePrice = cc.Price
	w.recordCash(CashCarPurchase, -cc.Price, car, "", "bought "+car.Name)
	w.Cars = append(w.Cars, car)
	w.NextCarSeq++
	w.emit(EventBoughtCar, car, fmt.Sprintf("bought %s at %s for $%d", car.Name, depotID, cc.Price))
	return car, nil
}

// SellCar removes a car from the fleet and banks its mileage-adjusted resale
// value. Any open charging bill is settled first, so selling cannot erase it.
//
// A car that still owes a delivery is refused: selling it would either drop
// carried cargo or leave an order assigned to a car that no longer exists.
// Unassign the order (or deliver it) and try again.
func (w *World) SellCar(carID string) (*Car, int, error) {
	if err := w.guard(); err != nil {
		return nil, 0, err
	}
	idx := -1
	var car *Car
	for i, c := range w.Cars {
		if c.ID == carID {
			idx, car = i, c
			break
		}
	}
	if car == nil {
		return nil, 0, fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	// Keep at least one car: a fleet-less save has no way to earn, and the UI
	// does not offer the free starter class for repurchase.
	if len(w.Cars) == 1 {
		return nil, 0, fmt.Errorf("cannot sell the last vehicle")
	}
	// A leased car belongs to the lessor, so it is handed back rather than sold;
	// otherwise a sale would pay nothing and quietly destroy a live commitment.
	if car.Lease != nil {
		return nil, 0, fmt.Errorf("%s is leased; end the lease instead of selling it", car.Name)
	}
	if len(car.Cargo) > 0 {
		return nil, 0, fmt.Errorf("%s is carrying %d order(s); deliver them before selling", car.Name, len(car.Cargo))
	}
	for _, o := range w.Orders {
		// Terminal orders keep AssignedCar as history. Only a live
		// order blocks a sale, otherwise a car that ever delivered could never
		// be sold again.
		if o.AssignedCar == carID && !o.State.Terminal() {
			return nil, 0, fmt.Errorf("%s has order %s assigned; unassign it before selling", car.Name, o.ID)
		}
	}

	w.settleCharging(car)
	refund := w.CarSaleValue(car)
	w.Cars = append(w.Cars[:idx], w.Cars[idx+1:]...)
	w.recordCash(CashCarSale, refund, car, "", "sold "+car.Name)
	w.emit(EventSoldCar, car, fmt.Sprintf("sold %s for $%d", car.Name, refund))
	return car, refund, nil
}

// depot looks up a depot by id.
func (w *World) depot(id string) (Depot, bool) {
	for _, d := range w.City.Depots {
		if d.ID == id {
			return d, true
		}
	}
	return Depot{}, false
}

// Tow returns a car to its nearest depot for a distance-priced fee.
//
// The tow stays available to a healthy car, not just a stranded one: a recall is
// a legitimate convenience, and refusing it would make a mis-parked car a
// problem with no solution. What the fee removes is the version that shipped
// before this, where an unconditional free teleport made every running-cost rule
// in the game optional.
//
// The fee is CLAMPED to the available balance rather than refusing the tow, and
// deliberately so: a player who is broke AND stranded must still be able to get
// their car back, or the only escape from an empty battery at $0 is abandoning
// the save. A tow therefore can never deadlock.
//
// The clamp is exactly recordCash's incidental-expense rule: it applies only
// while credit is disabled. Once the credit mechanic is unlocked CashTow is
// charged in full and may take the balance negative, down to the credit line —
// from there bankruptcy, not the tow, is what stops the run. With credit off a
// tow can never make money negative.
// TestTowChargesInFullUnderCredit pins that split, so adding CashTow to the
// clamp exemptions cannot pass unnoticed.
func (w *World) Tow(carID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if len(w.City.Depots) == 0 {
		return fmt.Errorf("no depot to tow to")
	}
	// Nearest depot by walking distance, falling back to the first depot if
	// the car cannot reach any (which is exactly the stranded case). Depots
	// have unlimited parking, so there is no yard-capacity choice any more.
	dest := w.City.Depots[0]
	best := -1
	fallback := w.City.Depots[0]
	fallbackBest := -1
	for _, d := range w.City.Depots {
		dist := w.towDistance(car.Pos, d.Pos)
		if dist >= 0 && (fallbackBest < 0 || dist < fallbackBest) {
			fallbackBest = dist
			fallback = d
		}
		if w.tileFull(d.Pos) {
			continue
		}
		if dist >= 0 && (best < 0 || dist < best) {
			best = dist
			dest = d
		}
	}
	if best < 0 {
		dest = fallback
	}

	// A car towed off a paid charger still owes for the energy it already
	// received; settle that session before the tow fee so the statement shows
	// both movements in the order they happened.
	w.settleCharging(car)

	fee := w.TowFee(car, dest.Pos)
	fee = -w.recordCash(CashTow, -fee, car, "", "tow to "+dest.ID)
	w.Ledger.TowFees += fee

	car.Pos = dest.Pos
	car.Battery = 1 // towed in, not repaired: it must charge up properly
	// The tow interrupts the leg, not the player's instruction: a self-driving
	// car stays self-driving and resumes once its cooldown ends.
	stopAutopilotLeg(car)
	released := w.releaseAssignedOrders(car)
	car.LastReject = RejectNone
	car.rejectAnnounced = ""
	car.Tows++
	w.Ledger.Tows++
	cooldown := w.TowCooldownAfter(car)
	if cooldown > 0 {
		car.TowCooldownUntil = w.Tick + cooldown
	} else {
		car.TowCooldownUntil = 0
	}
	notes := ""
	if cooldown > 0 {
		notes = fmt.Sprintf(", resting %d ticks", cooldown)
	}
	if released > 0 {
		word := "orders"
		if released == 1 {
			word = "order"
		}
		notes += fmt.Sprintf(", %d assigned %s released", released, word)
	}
	if fee > 0 {
		w.emit(EventTowed, car, fmt.Sprintf("%s towed to %s (-$%d%s)", car.Name, dest.ID, fee, notes))
	} else {
		w.emit(EventTowed, car, fmt.Sprintf("%s towed to %s%s", car.Name, dest.ID, notes))
	}
	return nil
}

// blocked records a refused step and announces it at most once per streak.
//
// A car told to drive into a wall is refused every tick it keeps the order, so
// one row per tick filled the capped feed with a single stuck car and hid the
// deliveries and expiries behind it. The row still appears the first time the
// car is refused, and again whenever the reason it is refused changes, so a
// feed reader sees the state change without seeing the state repeated.
func (w *World) blocked(car *Car, reason RejectReason, msg string) {
	car.LastReject = reason
	car.RejectedSteps++
	if car.rejectAnnounced == msg {
		return
	}
	car.rejectAnnounced = msg
	w.emit(EventBlocked, car, msg)
}

// emit appends an event at the current tick.
//
// Events are kept for client feeds, but a session can run for hundreds of
// thousands of ticks, so the log is trimmed to the most recent max_events. Only
// the tail is ever useful: an agent polls for what changed since its last read.
func (w *World) emit(kind string, car *Car, msg string) {
	ev := Event{Tick: w.Tick, Type: kind, Message: msg}
	if car != nil {
		ev.CarID = car.ID
		ev.Pos = car.Pos
	}
	w.Events = append(w.Events, ev)
	w.currentTickEvents = append(w.currentTickEvents, ev)
	if len(w.Events) > w.maxEvents {
		// Copy down rather than reslice, so the backing array does not grow
		// without bound across a long session.
		keep := len(w.Events) - w.maxEvents
		copy(w.Events, w.Events[keep:])
		w.Events = w.Events[:w.maxEvents]
	}
}

// RenderCars adapts the fleet for the ASCII renderer.
func (w *World) RenderCars() []RenderCar {
	out := make([]RenderCar, len(w.Cars))
	for i, c := range w.Cars {
		out[i] = RenderCar{Pos: c.Pos}
	}
	return out
}

// titleWord upper-cases the first letter of a class name for display.
func titleWord(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'a' && b[0] <= 'z' {
		b[0] -= 'a' - 'A'
	}
	return string(b)
}
