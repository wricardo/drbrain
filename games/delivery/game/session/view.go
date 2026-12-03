package session

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// FrameView rebuilds the world at one recorded frame and returns its snapshot.
//
// A frame carries the mutable state but not the city, because growth is
// replayed from the base config plus the frame's tier log. Rebuilding a fresh
// world is what makes a replay show the map the player actually saw: a bridge
// or charger added later does not exist at tick 1.
func (s *Session) FrameView(state engine.SavedState) (Snapshot, error) {
	if s.cfg == nil {
		return Snapshot{}, fmt.Errorf("session %s has no city config", s.ID)
	}
	city, err := engine.CityFromConfig(s.cfg)
	if err != nil {
		return Snapshot{}, fmt.Errorf("frame city: %w", err)
	}
	w, err := engine.NewWorldRestore(city, s.cfg, state.Seed)
	if err != nil {
		return Snapshot{}, fmt.Errorf("frame world: %w", err)
	}
	if err := w.ImportState(state); err != nil {
		return Snapshot{}, fmt.Errorf("frame state: %w", err)
	}
	return BuildSnapshot(w), nil
}

// durationSeconds is the wall-clock span from the first completed tick to the
// most recent one. Callers must hold mu.
func (s *Session) durationSeconds() int {
	if s.startedAt.IsZero() || s.tickedAt.IsZero() {
		return 0
	}
	d := s.tickedAt.Sub(s.startedAt)
	if d <= 0 {
		return 0
	}
	return int(d / time.Second)
}

// seedTiming restores a run's wall-clock bounds from the per-tick log after a
// rehydrate, so a loaded save reports the time it took to reach its latest tick
// instead of starting the measurement over. Frames are derived data: an empty
// log leaves the duration at zero until the next tick fills it in.
func (s *Session) seedTiming(first, last time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startedAt = first
	s.tickedAt = last
}

// Snapshot returns the full client view under the session lock.
func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := BuildSnapshot(s.world)
	snap.ID = s.ID
	snap.City.ID = s.cityID
	snap.CreatedAt = s.CreatedAt
	snap.Seq = s.seq
	// The world's Seed is derived; the label is what the player supplied and
	// what a replay must echo back.
	snap.Seed = s.seedLabel
	snap.Speed = s.speed
	snap.Paused = s.speed == SpeedPaused
	snap.DisplayName = s.displayName
	snap.DurationSeconds = s.durationSeconds()
	snap.Ledger.Statement = s
	return snap
}

// BuildQuote reads the authoritative quote without publishing or persisting a command.
func (s *Session) BuildQuote(pos engine.Position, kind engine.BuildKind) engine.BuildPreview {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.BuildPreview(pos, kind)
}

// KitchenEconomics reports one kitchen's derived trading history. It takes the
// write lock for the same reason the other read helpers do: it walks the world,
// and a tick must not be mutating the order list under it.
func (s *Session) KitchenEconomics(kitchenID string) (engine.KitchenEconomics, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.KitchenEconomicsFor(kitchenID)
}

// AssignQuote prices an assignment without publishing or persisting a command.
// It takes the write lock because route reads fill the world's route cache.
func (s *Session) AssignQuote(orderID, carID string) (engine.AssignQuote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.AssignQuote(orderID, carID)
}

// AssignQuotes prices one order on several cars (nil means the whole fleet).
// It takes the write lock for the same route-cache reason as AssignQuote.
func (s *Session) AssignQuotes(orderID string, carIDs []string) ([]engine.AssignQuote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.AssignQuotes(orderID, carIDs)
}

// CarQuotes prices the open orders one car could take, newest first.
func (s *Session) CarQuotes(carID string, limit int) ([]engine.AssignQuote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.CarQuotes(carID, limit)
}

// CarRouteQuote prices driving one car to a tile without moving it.
func (s *Session) CarRouteQuote(carID string, pos engine.Position) (engine.RouteQuote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.CarRouteQuote(carID, pos)
}

// ConfigJSON returns the city document this session was created from. The
// config is immutable for the session's life, so this needs no lock.
func (s *Session) ConfigJSON() (string, error) {
	if s.cfg == nil {
		return "", fmt.Errorf("session %s has no city config", s.ID)
	}
	raw, err := json.Marshal(s.cfg)
	if err != nil {
		return "", fmt.Errorf("encode session %s city config: %w", s.ID, err)
	}
	return string(raw), nil
}

// ModQuote prices fitting a modification on a car, read-only. It takes the
// write lock for the same reason AssignQuote does: pricing a route fills the
// world's route cache.
func (s *Session) ModQuote(carID, mod string) (engine.VehicleModPreview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.world.ModQuote(carID, mod)
}

// Summary
// without loading the world.
//
// Loaded separates a session that is in memory (and therefore ticking) from one
// that exists only as a file. This method always reports true, because it reads
// a live session; Manager.List reports false for the on-disk-only rows.
func (s *Session) Summary() Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Summary{
		ID:          s.ID,
		CreatedAt:   s.CreatedAt,
		Tick:        s.world.Tick,
		Speed:       s.speed,
		Money:       s.world.Ledger.Money,
		Reputation:  s.world.Ledger.Reputation,
		Deliveries:  s.world.Ledger.Deliveries,
		Tier:        s.world.Tier(),
		CarCount:    len(s.world.Cars),
		Loaded:      true,
		Mode:        s.world.Mode,
		RunOver:     s.world.RunOver,
		AccountID:   s.accountID,
		CityID:      s.cityID,
		DisplayName: s.displayName,
	}
}

// Snapshot is the full client-facing view of a session at one tick.
//
// It is a plain DTO with no engine types leaking through, so the JSON shape is
// a deliberate contract rather than an accident of struct tags. Every field a
// client needs to render the city or to decide a move is here.
type Snapshot struct {
	Infrastructure    []engine.InfrastructureOption `json:"infrastructure"`
	Forecast          []engine.Disruption           `json:"forecast"`
	ActiveDisruptions []engine.Disruption           `json:"active_disruptions"`
	ContractOffers    []engine.ContractOffer        `json:"contract_offers"`
	ActiveContracts   []engine.Contract             `json:"active_contracts"`
	ContractHistory   []engine.Contract             `json:"contract_history"`
	Builds            []engine.Build                `json:"builds"`
	ID                string                        `json:"id"`
	CreatedAt         time.Time                     `json:"created_at"`
	// DisplayName is the player's name for this save; "" means unnamed, which
	// every view renders as the city name.
	DisplayName string `json:"display_name,omitempty"`
	// Seed is the player's seed label, returned verbatim so the run can be
	// replayed. Numeric for a seed that was numeric; any text otherwise.
	Seed          string `json:"seed"`
	StartingMoney int    `json:"starting_money"`

	Tick int64 `json:"tick"`
	// Seq is the state-change counter, not the tick. It increments on every
	// change to the session, including the ones that leave the clock alone (a
	// queued move, a purchase, a rename), so a client can order or drop frames
	// with the same tick and recognise a stale one after a reconnect.
	Seq    uint64 `json:"seq"`
	Speed  int    `json:"speed"`
	Paused bool   `json:"paused"`
	TickMS int    `json:"tick_ms"`
	// DurationSeconds is the wall-clock time from the first completed tick to
	// the latest one. 0 before the first tick; it freezes while paused.
	DurationSeconds int `json:"duration_seconds"`

	// Mode is the run mode. RunOver is true once the run has ended, with
	// EndReason and EndTick describing how and when ("" and 0 while live).
	Mode                engine.Mode `json:"mode"`
	RunOver             bool        `json:"run_over"`
	EndReason           string      `json:"end_reason,omitempty"`
	EndTick             int64       `json:"end_tick,omitempty"`
	Score               int         `json:"score"`
	FinalScore          *int        `json:"final_score"`
	CreditLimit         int         `json:"credit_limit"`
	InterestDueEstimate int         `json:"interest_due_estimate"`
	BankruptcyRisk      bool        `json:"bankruptcy_risk"`
	Licenses            []string    `json:"licenses"`
	// LicenseOffers prices every automation licence this city sells, whether
	// owned or not, in purchase order. Empty when the city prices none.
	LicenseOffers []LicenseOfferView `json:"license_offers"`
	// VehicleModOffers prices every fitted-car modification this city sells.
	// Empty until the vehicle_mods mechanic is unlocked.
	VehicleModOffers []engine.VehicleModInfo `json:"vehicle_mod_offers"`
	// LeaseOffers prices leasing each class. Empty until the mechanic unlocks.
	LeaseOffers []engine.LeaseOffer `json:"lease_offers"`
	// GigTerms is the gig-driver contract, or nil when the city offers none.
	GigTerms *engine.GigTerms `json:"gig_terms"`
	// Kitchens is every revealed kitchen's trading history, ordered by id.
	Kitchens []engine.KitchenEconomics `json:"kitchens"`
	// Businesses is every revealed kitchen as a business, ordered by id.
	Businesses []engine.BusinessOffer `json:"businesses"`
	// MarketListings is this month's open listings, soonest to lapse first.
	MarketListings []engine.MarketListing `json:"market_listings"`
	// MarketHistory is each sector's recent multiples.
	MarketHistory []engine.SectorHistory `json:"market_history"`
	// Risk is the lever catalogue and live state, or nil when the city sells none.
	Risk *engine.RiskStatus `json:"risk"`

	City CityView `json:"city"`
	// Customers includes all revealed relationships, not just active map markers.
	Customers []PointView           `json:"customers"`
	Cars      []CarView             `json:"cars"`
	Orders    []OrderView           `json:"orders"`
	Batches   []engine.BatchStatus  `json:"batches"`
	Modifiers []engine.ModifierView `json:"modifiers"`
	Ledger    LedgerView            `json:"ledger"`
	Districts []DistrictView        `json:"districts"`
	Calendar  *CalendarView         `json:"calendar"`
	Economy   *EconomyView          `json:"economy"`

	// CarClasses is the full catalogue with per-session unlock/affordability
	// flags, so a client can offer exactly the purchases the server would allow.
	CarClasses []CarClassView `json:"car_classes"`

	// Tier is the index of the last applied tier; Tiers is the whole ladder
	// with eligibility, what is unmet, and the council's due tick for the
	// next one.
	Tier  int        `json:"tier"`
	Tiers []TierView `json:"tiers"`

	// Pressure is derived from the current tier and time spent in it.
	Pressure float64 `json:"pressure"`

	Events []EventView `json:"events"`
	// EventCapacity is how many events the retained feed can hold. Events
	// older than the oldest retained row are gone, and without this a poller
	// cannot tell a quiet stretch from a gap it missed.
	EventCapacity int `json:"event_capacity"`
}

// EconomyView quotes recurring costs and current fleet resale values.
type EconomyView struct {
	DailyCostEstimate   int           `json:"daily_cost_estimate"`
	MonthlyCostEstimate int           `json:"monthly_cost_estimate"`
	WagePerDay          int           `json:"wage_per_day"`
	MaintenancePerDay   int           `json:"maintenance_per_day"`
	RentPerMonth        int           `json:"rent_per_month"`
	AutomationPerDay    int           `json:"automation_per_day"`
	DaysPerMonth        int           `json:"days_per_month"`
	RunwayMonths        float64       `json:"runway_months"`
	NextBillingTick     int64         `json:"next_billing_tick"`
	CarCosts            []CarCostView `json:"car_costs"`
}

type CarCostView struct {
	CarID             string `json:"car_id"`
	Name              string `json:"name"`
	WagePerDay        int    `json:"wage_per_day"`
	MaintenancePerDay int    `json:"maintenance_per_day"`
	Odometer          int    `json:"odometer"`
	SaleValue         int    `json:"sale_value"`
}

// LicenseOfferView quotes one automation licence's authored terms so a client
// can show a price before buying rather than learning it from a cash entry.
type LicenseOfferView struct {
	License string `json:"license"`
	Price   int    `json:"price"`
	// PerDay is the authored daily fee, before the pressure cost multiplier.
	PerDay int  `json:"per_day"`
	Owned  bool `json:"owned"`
	// Requires is the licence that must be bought first; "" for none.
	Requires string `json:"requires,omitempty"`
}

// DistrictView is rolling service quality and the current pay share for one district.
type DistrictView struct {
	Name          string   `json:"name"`
	Rate          float64  `json:"rate"`
	Outcomes      int      `json:"outcomes"`
	PayMultiplier float64  `json:"pay_multiplier"`
	Customers     []string `json:"customers"`
}

// CalendarView is absent while daily demand is disabled or locked.
type CalendarView struct {
	Day          int         `json:"day"`
	TimeOfDay    float64     `json:"time_of_day"`
	Multiplier   float64     `json:"multiplier"`
	IsPeak       bool        `json:"is_peak"`
	NextPeakTick int64       `json:"next_peak_tick"`
	Curve        [][]float64 `json:"curve"`
}

// CityView is the terrain plus the entities on it. Kitchens, depots and
// chargers are fixed for the session; Customers is the live set of sites
// currently waiting for a delivery (World.PresentCustomers), so it changes tick
// to tick. Rows already render a waiting site as 'H' and an idle house as 'h'.
type CityView struct {
	// ID is the catalogue id when the view came from a running session.
	ID     string   `json:"id,omitempty"`
	Name   string   `json:"name"`
	Width  int      `json:"width"`
	Height int      `json:"height"`
	Rows   []string `json:"rows"`
	Hidden int      `json:"hidden_tiles"`

	Kitchens  []PointView `json:"kitchens"`
	Customers []PointView `json:"customers"`
	Depots    []PointView `json:"depots"`
	Chargers  []PointView `json:"chargers"`

	// Charging is the city's charge economy, so a client can price a top-up
	// and know the charger-buying cap without reading the map file.
	Charging ChargingView `json:"charging"`
}

// ChargingView is the city's charging table as a client sees it.
type ChargingView struct {
	// DepotRate is battery restored per tick on a depot tile.
	DepotRate int `json:"depot_rate"`
	// ChargerRate is battery restored per tick on a standalone charger.
	ChargerRate int `json:"charger_rate"`
	// ChargerPricePerTick is the default dollar price of one full charger tick.
	ChargerPricePerTick int `json:"charger_price_per_tick"`
	// DepotPricePerTick is the dollar price of one full depot tick; 0 is free.
	DepotPricePerTick int `json:"depot_price_per_tick"`
}

// PointView is a named entity at a coordinate.
type PointView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	// ChargeSlots is how many cars may recharge here at once; it is set for
	// depots only and 0 everywhere else, where zero means "no slot limit".
	ChargeSlots  int      `json:"charge_slots,omitempty"`
	Satisfaction *float64 `json:"satisfaction"`
	Churned      bool     `json:"churned"`
	ChurnedUntil *int64   `json:"churned_until"`
	// District is the customer's district name, or "" for a site that is not a
	// customer (kitchen, depot, charger). The GraphQL resolver turns "" into null.
	District string `json:"district,omitempty"`
	// Kitchen-only live preparation feedback; nil for other entity kinds.
	QueueLength *int `json:"queue_length"`
	Slots       *int `json:"slots"`
}

// CarView is one car in a snapshot. Capacity, Load and FreeBoxes are measured in
// boxes, not orders; BatteryPct truncates to an integer. State is the coarse
// rule status, Queued is the direction that will be attempted on the next tick,
// and LastReject is the last failed-move code ("" after a successful step).
type CarView struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Class      string   `json:"class"`
	X          int      `json:"x"`
	Y          int      `json:"y"`
	Battery    int      `json:"battery"`
	MaxBattery int      `json:"max_battery"`
	BatteryPct int      `json:"battery_pct"`
	Capacity   int      `json:"capacity"`
	Load       int      `json:"load"`
	FreeBoxes  int      `json:"free_boxes"`
	Cargo      []string `json:"cargo"`
	State      string   `json:"state"`
	Queued     string   `json:"queued_move,omitempty"`
	// QueuedMoves is the full movement plan in execution order: the step for
	// the next tick first. Omitted when nothing is queued.
	QueuedMoves []string       `json:"queued_moves,omitempty"`
	LastReject  string         `json:"last_reject,omitempty"`
	Stops       []PositionView `json:"stops"`
	AutoRun     bool           `json:"auto_run"`
	// PurchasePrice is what was paid for this car (0 for starter/granted cars).
	PurchasePrice int `json:"purchase_price,omitempty"`
	// ResaleValue is the cash a sale banks now, after the resale cut.
	ResaleValue int `json:"resale_value"`
	// StepCost is the battery this class spends per road step, before the city's
	// ground surcharge. Carried here so a client quotes routes from the car it is
	// holding instead of joining carClasses by class name.
	StepCost int `json:"step_cost"`

	// ChargeDue is the unpaid balance of a charging session in progress. It is
	// zero on an uncharged car and after the session settles, so a client can
	// show the running cost without inventing a per-tick estimate.
	ChargeDue int `json:"charge_due,omitempty"`

	// Mods are the fitted modification ids, in fitted order. The stats above
	// (capacity, maxBattery, stepCost) already include their effect; the ids are
	// what a client lists and offers to remove.
	Mods []string `json:"mods,omitempty"`

	// Lease is the live lease terms, or nil for an owned or free car.
	Lease *LeaseView `json:"lease,omitempty"`
	// Gig is true while the car is on a gig driver: no wage, a share of each
	// delivery, and a chance the driver does not turn up on a given day.
	Gig bool `json:"gig"`
	// GigNoShow is true when this car's gig driver is absent on the current
	// day, so a client can show why the car will not move.
	GigNoShow bool `json:"gig_no_show"`
	// Overtime is true while the car is being paid overtime for today.
	Overtime bool `json:"overtime"`

	// Tows is how many times this car has been recalled to a depot. It is
	// history that raises the rest period after the next tow.
	Tows int `json:"tows"`
	// TowCooldownTicks is the remaining depot rest after a tow; zero when the
	// car may move. It is a countdown, not the configured duration.
	TowCooldownTicks int `json:"tow_cooldown_ticks"`
}

// LeaseView is one car's live lease. Terms were fixed at signing, so a later
// city edit does not rewrite a running commitment.
type LeaseView struct {
	StartTick  int64 `json:"start_tick"`
	Monthly    int   `json:"monthly"`
	TermMonths int   `json:"term_months"`
	EndTick    int64 `json:"end_tick"`
	ExitFee    int   `json:"exit_fee"`
}

// PositionView is an unnamed route destination.
type PositionView struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// CarClassView is one purchasable vehicle archetype. Exposing the catalogue
// matters: the UI must never hardcode prices, or it will quote a cost the
// server does not charge.
type CarClassView struct {
	Class      string `json:"class"`
	Price      int    `json:"price"`
	Capacity   int    `json:"capacity"`
	MaxBattery int    `json:"max_battery"`
	StepCost   int    `json:"step_cost"`
	Unlocked   bool   `json:"unlocked"`
	Affordable bool   `json:"affordable"`
}

// OrderView is one delivery job. TicksLeft is signed: a negative value means the
// deadline has passed but the order has not been swept yet. Reward is the
// on-time pay, Paid is what was actually paid (the late rate after the
// deadline), and State is the lifecycle position.
type OrderView struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Item     string `json:"item"`
	ItemName string `json:"item_name"`
	Quantity int    `json:"quantity"`
	// Guaranteed marks an order promised under the guarantee lever.
	Guaranteed bool `json:"guaranteed,omitempty"`
	// KitchenID names the pickup site; like CustomerID the site itself is one
	// shared entry in City.Kitchens.
	KitchenID string `json:"kitchen_id"`
	// CustomerID names the dropoff site; the site itself (name, position,
	// relationship) is one shared entry in Snapshot.Customers.
	CustomerID    string  `json:"customer_id"`
	District      string  `json:"district"`
	PayMultiplier float64 `json:"pay_multiplier"`
	State         string  `json:"state"`
	AssignedCar   string  `json:"assigned_car,omitempty"`
	CreatedTick   int64   `json:"created_tick"`
	ReadyTick     int64   `json:"ready_tick"`
	SpoilTick     *int64  `json:"spoil_tick"`
	BatchID       string  `json:"batch_id,omitempty"`
	DeadlineTick  int64   `json:"deadline_tick"`
	DeclinedTick  int64   `json:"declined_tick"`
	TicksLeft     int64   `json:"ticks_left"`
	Reward        int     `json:"reward"`
	Paid          int     `json:"paid,omitempty"`
	Late          bool    `json:"late,omitempty"`
}

// LedgerView is money, reputation and the counters the economy reads.
//
// Deliveries excludes late ones: a late dropoff increments LateDeliveries
// instead, so a client computing "jobs failed" must not read Deliveries alone.
// MoneyEarned is lifetime and never decreases, which is why progression and
// reporting read it rather than Money — operating costs and tows must not undo it.
//
// DeliveriesByItem is keyed by item id and counts ORDERS, not boxes. It is
// incremented once per settled delivery, so a two-box order adds 1. Verified
// end to end: delivering a quantity-2 pizza order gave
// deliveriesByItem [{pizza, 1}] and deliveries 1. Do not multiply by quantity to
// recover volume; a box count has to be summed from the orders themselves.
type LedgerView struct {
	Money            int            `json:"money"`
	MoneyEarned      int            `json:"money_earned"`
	Reputation       float64        `json:"reputation"`
	Deliveries       int            `json:"deliveries"`
	LateDeliveries   int            `json:"late_deliveries"`
	ExpiredOrders    int            `json:"expired_orders"`
	DeclinedOrders   int            `json:"declined_orders"`
	OrdersSpoiled    int            `json:"orders_spoiled"`
	OrdersSpawned    int            `json:"orders_spawned"`
	OnTimeStreak     int            `json:"on_time_streak"`
	Tows             int            `json:"tows"`
	DeliveriesByItem map[string]int `json:"deliveries_by_item"`

	OperationsPaid int `json:"operations_paid"`
	TowFees        int `json:"tow_fees"`

	// CashEntries is the checking-account statement, newest first: the newest
	// DefaultStatementMonths window capped at maxCashRows. The query and live
	// stream carry the same rows (the stream trims order history, not the
	// statement). Non-nil so an empty statement marshals as [] rather than null.
	CashEntries []CashEntryView `json:"cash_entries"`

	// TicksPerMonth and Months are the monthly income/expense report. It is
	// newest first, bounded to DefaultStatementMonths; the engine keeps the
	// full derived history and the view fills quiet months with zero rows so
	// the player can see a gap rather than silently skipping a month number.
	TicksPerMonth int         `json:"ticks_per_month"`
	Months        []MonthView `json:"months"`

	// Statement serves filtered reads over the full history, so a client can
	// ask for an older month or a tick range without the frame carrying it.
	// Set on snapshots built from a live session; nil on a hand-built view,
	// which then exposes only the bounded window above.
	Statement StatementReader `json:"-"`
}

// CashEntryView is one movement through the balance.
//
// Amount is signed; Balance is the running balance after the movement. CarID
// and CarName are set when the movement belongs to one vehicle, so a statement
// row can be attributed without the client joining the fleet list.
type CashEntryView struct {
	Seq      int    `json:"seq"`
	Tick     int64  `json:"tick"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Amount   int    `json:"amount"`
	Balance  int    `json:"balance"`
	CarID    string `json:"car_id,omitempty"`
	CarName  string `json:"car_name,omitempty"`
	OrderID  string `json:"order_id,omitempty"`
	Memo     string `json:"memo,omitempty"`
}

// MonthView is one accounting month of income and expenses. Index is 1-based;
// StartTick and EndTick are inclusive.
type MonthView struct {
	Index      int                 `json:"index"`
	StartTick  int64               `json:"start_tick"`
	EndTick    int64               `json:"end_tick"`
	Income     int                 `json:"income"`
	Expenses   int                 `json:"expenses"`
	Net        int                 `json:"net"`
	Categories []MonthCategoryView `json:"categories"`
}

// MonthCategoryView is one category's contribution to a month. Income and
// Expenses are positive magnitudes; a normal category has one side set.
type MonthCategoryView struct {
	Category string `json:"category"`
	Income   int    `json:"income"`
	Expenses int    `json:"expenses"`
}

// TierView is one rung of the city's progression ladder.
type TierView struct {
	ID          string `json:"id"`
	Index       int    `json:"index"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Applied     bool   `json:"applied"`
	AppliedTick int64  `json:"applied_tick"`
	// Eligible is true for the next tier when its requirements are met; the
	// tier applies itself on the next tick.
	Eligible bool `json:"eligible"`
	// Unmet is the requirements still outstanding; never nil.
	Unmet   []string `json:"unmet"`
	Unlocks []string `json:"unlocks"`
}

// EventView is one entry of the feed.
type EventView struct {
	Tick    int64  `json:"tick"`
	Type    string `json:"type"`
	Message string `json:"message"`
	CarID   string `json:"car_id,omitempty"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
}

// chargingView flattens the city's charging config for the client.
func chargingView(c engine.ChargingConfig) ChargingView {
	return ChargingView{
		DepotRate:           c.DepotRate,
		ChargerRate:         c.ChargerRate,
		ChargerPricePerTick: c.ChargerPricePerTick,
		DepotPricePerTick:   c.DepotPricePerTick,
	}
}

// BuildCarView converts one car into the client view. Call inside Do.
func BuildCarView(c *engine.Car, w *engine.World) CarView {
	out := CarView{
		ID: c.ID, Name: c.Name, Class: c.ClassName,
		X: c.Pos.X, Y: c.Pos.Y,
		Battery: c.Battery, MaxBattery: c.Class.MaxBattery,
		BatteryPct:       c.BatteryPct(),
		Capacity:         c.Class.Capacity,
		Load:             c.Load(),
		FreeBoxes:        c.FreeBoxes(),
		Cargo:            nonNilStrings(c.Cargo),
		State:            string(c.State(w.City)),
		Queued:           string(c.QueuedMove),
		QueuedMoves:      queuedDirections(c),
		LastReject:       string(c.LastReject),
		ChargeDue:        c.ChargeDue,
		PurchasePrice:    c.PaidPrice(),
		ResaleValue:      w.CarSaleValue(c),
		StepCost:         c.Class.StepCost,
		Stops:            make([]PositionView, len(c.Stops)),
		AutoRun:          c.AutoRun,
		Mods:             nonNilStrings(c.Mods),
		Gig:              c.Gig,
		GigNoShow:        w.GigNoShow(c),
		Overtime:         w.CarOnOvertime(c),
		Tows:             c.Tows,
		TowCooldownTicks: int(w.TowCooldownRemaining(c)),
	}
	if c.Lease != nil {
		out.Lease = &LeaseView{
			StartTick: c.Lease.StartTick, Monthly: c.Lease.Monthly,
			TermMonths: c.Lease.TermMonths, EndTick: c.Lease.EndTick,
			ExitFee: c.Lease.ExitFee,
		}
	}
	for i, p := range c.Stops {
		out.Stops[i] = PositionView{X: p.X, Y: p.Y}
	}
	return out
}

// BuildSnapshot converts a world into the client view. Call inside Do so the
// read is consistent with the tick loop.
func BuildSnapshot(w *engine.World) Snapshot {
	city := w.City
	// Only customers with a live order are on the map: a site pops in when it
	// raises one and leaves when it is delivered or expires (see
	// engine.World.PresentCustomers). The house tiles stay as 'h' between visits.
	home := w.PresentCustomers()
	rows := city.RenderRowsAtHome(w.RenderCars(), w.ClosedSet(), home)

	activeContracts := []engine.Contract{}
	contractHistory := []engine.Contract{}
	for _, contract := range w.Contracts {
		if contract.Settled {
			contractHistory = append(contractHistory, contract)
		} else {
			activeContracts = append(activeContracts, contract)
		}
	}
	snap := Snapshot{
		Infrastructure:      w.InfrastructureOptions(),
		Forecast:            w.Forecast(),
		ActiveDisruptions:   w.ActiveDisruptions(),
		ContractOffers:      w.ContractOffers(),
		ActiveContracts:     activeContracts,
		ContractHistory:     contractHistory,
		Builds:              append([]engine.Build{}, w.Builds...),
		Seed:                strconv.FormatUint(w.Seed, 10),
		StartingMoney:       w.StartingMoney(),
		Tick:                w.Tick,
		TickMS:              city.TickMS,
		Mode:                w.Mode,
		RunOver:             w.RunOver,
		EndReason:           w.EndReason,
		EndTick:             w.EndTick,
		Score:               w.Score(),
		CreditLimit:         w.CreditLimit(),
		InterestDueEstimate: w.InterestDueEstimate(),
		BankruptcyRisk:      w.BankruptcyRisk(),
		Licenses:            make([]string, 0, len(w.Licenses)),
		// Non-nil slices: an empty game must marshal as [] not null, so client
		// code can iterate without a nil guard on every list.
		Cars:       []CarView{},
		Customers:  []PointView{},
		Districts:  []DistrictView{},
		Orders:     []OrderView{},
		CarClasses: []CarClassView{},
		Tiers:      []TierView{},
		Events:     []EventView{},
		// Empty when the city prices no automation.
		LicenseOffers: []LicenseOfferView{},
		// Non-nil so a client can iterate before the mechanic unlocks.
		VehicleModOffers: []engine.VehicleModInfo{},
		LeaseOffers:      []engine.LeaseOffer{},
		Kitchens:         []engine.KitchenEconomics{},
		Businesses:       []engine.BusinessOffer{},
		MarketListings:   []engine.MarketListing{},
		MarketHistory:    []engine.SectorHistory{},
		City: CityView{
			Name:      city.Name,
			Width:     city.Width,
			Height:    city.Height,
			Rows:      rows,
			Hidden:    city.HiddenCount(),
			Kitchens:  []PointView{},
			Customers: []PointView{},
			Depots:    []PointView{},
			Chargers:  []PointView{},
			Charging:  chargingView(city.Charging),
		},
	}
	if w.RunOver {
		score := w.FinalScore
		snap.FinalScore = &score
	}
	for license, owned := range w.Licenses {
		if owned {
			snap.Licenses = append(snap.Licenses, license)
		}
	}
	sort.Strings(snap.Licenses)
	for _, offer := range w.LicenseOffers() {
		view := LicenseOfferView{
			License: string(offer.License), Price: offer.Price,
			PerDay: offer.PerDay, Owned: offer.Owned,
		}
		if offer.Requires != "" {
			view.Requires = string(offer.Requires)
		}
		snap.LicenseOffers = append(snap.LicenseOffers, view)
	}
	for _, mod := range w.VehicleModCatalog() {
		snap.VehicleModOffers = append(snap.VehicleModOffers, mod)
	}
	snap.LeaseOffers = w.LeaseOffers()
	snap.GigTerms = w.GigTermsQuote()
	snap.Kitchens = w.KitchenEconomicsAll()
	snap.Businesses = w.BusinessOffers()
	snap.MarketListings = w.MarketListings()
	snap.MarketHistory = w.MarketHistory()
	snap.Risk = w.Risk()
	for _, d := range w.Districts() {
		snap.Districts = append(snap.Districts, DistrictView{
			Name: d.Name, Rate: d.Rate, Outcomes: d.Outcomes,
			PayMultiplier: d.PayMultiplier, Customers: nonNilStrings(d.Customers),
		})
	}
	if w.CalendarEnabled() {
		curve := w.CalendarCurve()
		points := make([][]float64, len(curve))
		for i, p := range curve {
			points[i] = []float64{p[0], p[1]}
		}
		snap.Calendar = &CalendarView{
			Day: w.Day(), TimeOfDay: w.TimeOfDay(), Multiplier: w.DemandMultiplier(),
			IsPeak: w.IsPeak(), NextPeakTick: w.NextPeakTick(), Curve: points,
		}
	}
	if e := w.Economy(); e != nil {
		snap.Economy = &EconomyView{
			DailyCostEstimate: e.DailyCostEstimate, MonthlyCostEstimate: e.MonthlyCostEstimate,
			WagePerDay: e.WagePerDay, MaintenancePerDay: e.MaintenancePerDay,
			RentPerMonth: e.RentPerMonth, AutomationPerDay: e.AutomationPerDay, DaysPerMonth: e.DaysPerMonth,
			RunwayMonths: e.RunwayMonths, NextBillingTick: e.NextBillingTick,
			CarCosts: make([]CarCostView, 0, len(e.CarCosts)),
		}
		for _, c := range e.CarCosts {
			snap.Economy.CarCosts = append(snap.Economy.CarCosts, CarCostView{
				CarID: c.CarID, Name: c.Name, WagePerDay: c.WagePerDay, MaintenancePerDay: c.MaintenancePerDay,
				Odometer: c.Odometer, SaleValue: c.SaleValue,
			})
		}
	}

	// The fog hides entities, not just terrain: a point inside an unexplored
	// district is not yet in play, and a car may not step onto it (Walkable
	// rejects hidden tiles), so listing one would hand the client a goal it can
	// never reach and leak the layout the fog withholds.
	for _, k := range city.Kitchens {
		if city.IsHidden(k.Pos) {
			continue
		}
		queue, slots := w.KitchenQueue(k.ID), w.KitchenSlots(k.ID)
		snap.City.Kitchens = append(snap.City.Kitchens, PointView{ID: k.ID, Name: k.Name, X: k.Pos.X, Y: k.Pos.Y, QueueLength: &queue, Slots: &slots})
	}
	for _, c := range home {
		snap.City.Customers = append(snap.City.Customers, PointView{ID: c.ID, Name: c.Name, X: c.Pos.X, Y: c.Pos.Y})
	}
	for _, c := range city.Customers {
		if city.IsHidden(c.Pos) {
			continue
		}
		p := PointView{ID: c.ID, Name: c.Name, X: c.Pos.X, Y: c.Pos.Y, District: w.CustomerDistrict(c.ID)}
		if score, enabled := w.CustomerSatisfaction(c.ID); enabled {
			p.Satisfaction = &score
		}
		if until, churned := w.CustomerChurnedUntil(c.ID); churned {
			p.Churned = true
			p.ChurnedUntil = &until
		}
		snap.Customers = append(snap.Customers, p)
	}
	for _, d := range city.Depots {
		if city.IsHidden(d.Pos) {
			continue
		}
		snap.City.Depots = append(snap.City.Depots, PointView{ID: d.ID, Name: d.Name, X: d.Pos.X, Y: d.Pos.Y, ChargeSlots: d.ChargeSlots})
	}
	for _, ch := range city.Chargers {
		if city.IsHidden(ch.Pos) {
			continue
		}
		snap.City.Chargers = append(snap.City.Chargers, PointView{ID: ch.ID, X: ch.Pos.X, Y: ch.Pos.Y})
	}

	for _, c := range w.Cars {
		snap.Cars = append(snap.Cars, BuildCarView(c, w))
	}

	for _, o := range w.OrdersList() {
		var spoilTick *int64
		if o.EffectiveKind() == engine.KindCold && o.SpoilTick > 0 {
			tick := o.SpoilTick
			spoilTick = &tick
		}
		snap.Orders = append(snap.Orders, OrderView{
			ID: o.ID, Item: o.Item,
			Kind:          string(o.EffectiveKind()),
			ItemName:      itemName(city, o.Item),
			Quantity:      o.Boxes(),
			KitchenID:     o.KitchenID,
			CustomerID:    o.CustomerID,
			District:      w.CustomerDistrict(o.CustomerID),
			PayMultiplier: w.DistrictPayMultiplier(o.CustomerID),
			State:         string(o.State),
			AssignedCar:   o.AssignedCar,
			CreatedTick:   o.CreatedTick,
			ReadyTick:     o.ReadyTick,
			SpoilTick:     spoilTick,
			BatchID:       o.BatchID,
			DeadlineTick:  o.DeadlineTick,
			DeclinedTick:  o.DeclinedTick,
			TicksLeft:     o.TicksLeft(w.Tick),
			Reward:        o.Reward,
			Paid:          o.Paid,
			Late:          o.Late,
			Guaranteed:    o.Guaranteed,
		})
	}
	snap.Batches = w.Batches()
	if snap.Batches == nil {
		snap.Batches = []engine.BatchStatus{}
	}
	snap.Modifiers = w.Modifiers()
	if snap.Modifiers == nil {
		snap.Modifiers = []engine.ModifierView{}
	}

	// The snapshot carries the newest DefaultStatementMonths of the report and
	// the rows of those months, capped by maxCashRows. Older history stays in
	// the ledger and is served on demand through StatementReader, so a frame
	// never pays for years of rows.
	ticksPerMonth := w.TicksPerMonth()
	lastMonth := w.MonthForTick(w.Tick)
	firstMonth := lastMonth - DefaultStatementMonths + 1
	if firstMonth < 1 {
		firstMonth = 1
	}
	windowStart := int64(firstMonth-1) * int64(ticksPerMonth)

	snap.Ledger = LedgerView{
		Money:            w.Ledger.Money,
		MoneyEarned:      w.Ledger.MoneyEarned,
		Reputation:       w.Ledger.Reputation,
		Deliveries:       w.Ledger.Deliveries,
		LateDeliveries:   w.Ledger.LateDeliveries,
		ExpiredOrders:    w.Ledger.ExpiredOrders,
		DeclinedOrders:   w.Ledger.DeclinedOrders,
		OrdersSpoiled:    w.Ledger.OrdersSpoiled,
		OrdersSpawned:    w.Ledger.OrdersSpawned,
		OnTimeStreak:     w.Ledger.OnTimeStreak,
		Tows:             w.Ledger.Tows,
		DeliveriesByItem: w.Ledger.DeliveriesByItem,
		OperationsPaid:   w.Ledger.OperationsPaid,
		TowFees:          w.Ledger.TowFees,
		CashEntries:      cashEntriesWindow(w.Ledger.Cash, windowStart, w.Tick, "", "", maxCashRows),
		TicksPerMonth:    ticksPerMonth,
		Months:           monthRange(w.Ledger.Months, firstMonth, lastMonth, ticksPerMonth, ""),
	}

	for _, cc := range w.CarClassCatalog() {
		snap.CarClasses = append(snap.CarClasses, CarClassView{
			Class:      cc.Class,
			Price:      cc.Price,
			Capacity:   cc.Capacity,
			MaxBattery: cc.MaxBattery,
			StepCost:   cc.StepCost,
			Unlocked:   cc.Unlocked,
			Affordable: cc.Affordable,
		})
	}

	snap.Tier = w.Tier()
	snap.Pressure = w.Pressure()
	for _, t := range w.Tiers() {
		tv := TierView{
			ID: t.ID, Index: t.Index, Title: t.Title, Description: t.Description,
			Applied: t.Applied, AppliedTick: t.AppliedTick,
			Eligible: t.Eligible, Unmet: t.Unmet, Unlocks: t.Unlocks,
		}
		snap.Tiers = append(snap.Tiers, tv)
	}

	for _, e := range w.Events {
		snap.Events = append(snap.Events, EventView{
			Tick: e.Tick, Type: e.Type, Message: e.Message,
			CarID: e.CarID, X: e.Pos.X, Y: e.Pos.Y,
		})
	}
	snap.EventCapacity = w.MaxEvents()
	return snap
}

// className was removed: Car now carries ClassName, so the label is the real
// catalogue key rather than a guess from capacity.

// itemName resolves a display name, falling back to the id.
func itemName(city *engine.City, item string) string {
	if n, ok := city.Items[item]; ok && n != "" {
		return n
	}
	return item
}

// nonNilStrings keeps JSON output as [] rather than null, so clients can
// iterate without a nil check.
func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// queuedDirections renders the full movement plan as strings. The GraphQL view
// is the agent-facing surface, so it exposes the whole backlog and not just the
// step for the next tick.
func queuedDirections(c *engine.Car) []string {
	moves := c.PendingMoves()
	if len(moves) == 0 {
		return nil
	}
	out := make([]string, len(moves))
	for i, d := range moves {
		out[i] = string(d)
	}
	return out
}
