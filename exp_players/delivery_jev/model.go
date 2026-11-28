package main

import (
	"fmt"
	"sort"
)

// Session snapshot: the subset of the delivery session the player reasons
// about. Field names match the GraphQL selection in graphql.go.
type Snapshot struct {
	ID             string          `json:"id"`
	Seed           string          `json:"seed"`
	Tick           int             `json:"tick"`
	Seq            int             `json:"seq"`
	Paused         bool            `json:"paused"`
	Speed          int             `json:"speed"`
	City           City            `json:"city"`
	Cars           []Car           `json:"cars"`
	OpenOrders     []Order         `json:"openOrders"`
	CarClasses     []Class         `json:"carClasses"`
	Ledger         Ledger          `json:"ledger"`
	Economy        *Economy        `json:"economy"`
	Batches        []Batch         `json:"batches"`
	Modifiers      []Modifier      `json:"modifiers"`
	Calendar       *Calendar       `json:"calendar"`
	Disruptions    []Disruption    `json:"activeDisruptions"`
	Forecast       []Disruption    `json:"forecast"`
	Customers      []Point         `json:"customers"`
	Offers         []Contract      `json:"contractOffers"`
	Contracts      []Contract      `json:"activeContracts"`
	Infrastructure *Infrastructure `json:"infrastructure"`
	BuildOptions   []BuildOption   `json:"-"`
	// RunOver is true once the run has ended (bankruptcy or retirement). The
	// clock is stopped for good and every mutation fails with GAME_OVER.
	RunOver             bool     `json:"runOver"`
	EndReason           *string  `json:"endReason"`
	Mode                string   `json:"mode"`
	Score               int      `json:"score"`
	FinalScore          *int     `json:"finalScore"`
	CreditLimit         int      `json:"creditLimit"`
	InterestDueEstimate int      `json:"interestDueEstimate"`
	BankruptcyRisk      bool     `json:"bankruptcyRisk"`
	Licenses            []string `json:"licenses"`
	Pressure            float64  `json:"pressure"`
	// Tier is the index of the last applied tier; Tiers is the whole ladder.
	// The pacing tables (demand, rewards, deadlines) intensify with Tier, and a
	// mechanic such as charger purchases stays locked until an applied tier
	// lists it.
	Tier  int    `json:"tier"`
	Tiers []Tier `json:"tiers"`
}

type BuildOption struct {
	Kind    string
	P       Point
	Price   int
	Benefit string
}

func (b BuildOption) key() string {
	return fmt.Sprintf("%s:%d,%d", b.Kind, b.P.X, b.P.Y)
}

// Tier is one rung of the city's progression ladder.
type Tier struct {
	ID          string   `json:"id"`
	Index       int      `json:"index"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Applied     bool     `json:"applied"`
	AppliedTick int      `json:"appliedTick"`
	Eligible    bool     `json:"eligible"`
	Unmet       []string `json:"unmet"`
	Unlocks     []string `json:"unlocks"`
}

// EndedWhy returns why the run ended and true, or "" and false while it is live.
func (s *Snapshot) EndedWhy() (string, bool) {
	if !s.RunOver {
		return "", false
	}
	if s.EndReason != nil {
		return *s.EndReason, true
	}
	return "unknown", true
}

// mechChargingPurchase is the mechanic that gates CHARGER infrastructure builds.
const mechChargingPurchase = "charging_purchase"

// NextTier returns the first tier not yet applied, or nil at the top of the
// ladder. Only that tier can ever be bought.
func (s *Snapshot) NextTier() *Tier {
	for i := range s.Tiers {
		if !s.Tiers[i].Applied {
			return &s.Tiers[i]
		}
	}
	return nil
}

// Unlocked mirrors the engine: a city with a ladder unlocks exactly what its
// applied tiers list; a city without one keeps charger purchases (they predate
// tiers) and nothing newer.
func (s *Snapshot) Unlocked(mech string) bool {
	if len(s.Tiers) == 0 {
		return mech == mechChargingPurchase
	}
	for _, t := range s.Tiers {
		if !t.Applied {
			continue
		}
		for _, m := range t.Unlocks {
			if m == mech {
				return true
			}
		}
	}
	return false
}

type City struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	Rows      []string `json:"rows"`
	Kitchens  []Point  `json:"kitchens"`
	Customers []Point  `json:"customers"`
	Depots    []Point  `json:"depots"`
	Chargers  []Point  `json:"chargers"`
}

type Point struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	// ChargeSlots is a depot's simultaneous-charging bays; 0 elsewhere means no
	// separate slot limit.
	ChargeSlots int `json:"chargeSlots"`
	// Satisfaction and churn belong to customer points; the depot/kitchen
	// entries leave them zero.
	Satisfaction *float64 `json:"satisfaction"`
	Churned      bool     `json:"churned"`
	ChurnedUntil int      `json:"churnedUntil"`
}

type Car struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	ClassName   string   `json:"className"`
	X           int      `json:"x"`
	Y           int      `json:"y"`
	Battery     int      `json:"battery"`
	MaxBattery  int      `json:"maxBattery"`
	BatteryPct  float64  `json:"batteryPct"`
	Capacity    int      `json:"capacity"`
	Load        int      `json:"load"`
	FreeBoxes   int      `json:"freeBoxes"`
	State       string   `json:"state"`
	QueuedMove  *string  `json:"queuedMove"`
	QueuedMoves []string `json:"queuedMoves"`
	LastReject  string   `json:"lastReject"`
	ResaleValue int      `json:"resaleValue"`
	Stops       []Point  `json:"stops"`
	AutoRun     bool     `json:"autoRun"`
}

type Order struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	ItemName string `json:"itemName"`
	Quantity int    `json:"quantity"`
	Kitchen  Point  `json:"kitchen"`
	// Customer is the dropoff site: the schema resolves it as an object, so an
	// order carries its id, name and position together.
	Customer      Point   `json:"customer"`
	State         string  `json:"state"`
	AssignedCar   string  `json:"assignedCar"`
	SpoilTick     *int    `json:"spoilTick"`
	BatchID       *string `json:"batchId"`
	TicksLeft     int     `json:"ticksLeft"`
	ReadyTick     int     `json:"readyTick"`
	Reward        float64 `json:"reward"`
	District      string  `json:"district"`
	PayMultiplier float64 `json:"payMultiplier"`
}

type Batch struct {
	ID        string   `json:"id"`
	Members   []string `json:"members"`
	Delivered int      `json:"delivered"`
	OnTime    int      `json:"onTime"`
	Bonus     int      `json:"bonus"`
}

type Modifier struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Stacks      int    `json:"stacks"`
}

type Calendar struct {
	IsPeak       bool `json:"isPeak"`
	NextPeakTick int  `json:"nextPeakTick"`
}

// assignmentOrders is the reservation unit of the native assign/unassign
// operations. Picked-up and terminal members never reserve space twice.
func (s *Snapshot) assignmentOrders(selected Order) []Order {
	if selected.BatchID == nil || *selected.BatchID == "" {
		return []Order{selected}
	}
	var group []Order
	for _, o := range s.OpenOrders {
		if o.BatchID != nil && *o.BatchID == *selected.BatchID && (o.State == "PENDING" || o.State == "ASSIGNED") {
			group = append(group, o)
		}
	}
	return group
}

func (o Order) safeTicks(now int) int {
	if o.SpoilTick != nil {
		return min(o.TicksLeft, *o.SpoilTick-now)
	}
	return o.TicksLeft
}

type Class struct {
	ClassName  string  `json:"className"`
	Price      float64 `json:"price"`
	Capacity   int     `json:"capacity"`
	MaxBattery int     `json:"maxBattery"`
	Unlocked   bool    `json:"unlocked"`
	Affordable bool    `json:"affordable"`
}

type Ledger struct {
	Money          float64 `json:"money"`
	Deliveries     int     `json:"deliveries"`
	LateDeliveries int     `json:"lateDeliveries"`
	ExpiredOrders  int     `json:"expiredOrders"`
	OrdersSpoiled  int     `json:"ordersSpoiled"`
	Tows           int     `json:"tows"`
	OperationsPaid float64 `json:"operationsPaid"`
	TowFees        float64 `json:"towFees"`
	Reputation     float64 `json:"reputation"`
	TicksPerMonth  int     `json:"ticksPerMonth"`
}

type Economy struct {
	DailyCostEstimate   float64   `json:"dailyCostEstimate"`
	MonthlyCostEstimate float64   `json:"monthlyCostEstimate"`
	RunwayMonths        *float64  `json:"runwayMonths"`
	NextBillingTick     int       `json:"nextBillingTick"`
	CarCosts            []CarCost `json:"carCosts"`
}

type CarCost struct {
	CarID             string  `json:"carId"`
	WagePerDay        float64 `json:"wagePerDay"`
	MaintenancePerDay float64 `json:"maintenancePerDay"`
	Odometer          int     `json:"odometer"`
	SaleValue         int     `json:"saleValue"`
}

// Disruption is an announced or active shock. Only kind "closure" blocks
// tiles; storm, outage, festival and strike change costs or demand.
type Disruption struct {
	ID        string  `json:"id"`
	Kind      string  `json:"kind"`
	StartTick int     `json:"startTick"`
	EndTick   int     `json:"endTick"`
	Tiles     []Point `json:"tiles"`
}

// ActiveClosures returns the active closure zones as tiles the grid must
// block, with the ticks they still last.
func (s *Snapshot) ActiveClosures() []Disruption {
	var out []Disruption
	for _, d := range s.Disruptions {
		if d.Kind == "closure" && d.EndTick > s.Tick {
			out = append(out, d)
		}
	}
	return out
}

// Contract is a monthly commitment offer or an accepted contract.
type Contract struct {
	ID             string  `json:"id"`
	Kind           string  `json:"kind"`
	Month          int     `json:"month"`
	StartTick      int     `json:"startTick"`
	EndTick        int     `json:"endTick"`
	OfferUntilTick int     `json:"offerUntilTick"`
	District       string  `json:"district"`
	KitchenID      string  `json:"kitchenID"`
	Target         int     `json:"target"`
	MinOnTimeRate  float64 `json:"minOnTimeRate"`
	Bonus          int     `json:"bonus"`
	Penalty        int     `json:"penalty"`
	PenaltyEach    int     `json:"penaltyEach"`
	AcceptedTick   int     `json:"acceptedTick"`
	Delivered      int     `json:"delivered"`
	OnTime         int     `json:"onTime"`
	Outcomes       int     `json:"outcomes"`
	Failures       int     `json:"failures"`
	Settled        bool    `json:"settled"`
	Succeeded      bool    `json:"succeeded"`
	SettledTick    int     `json:"settledTick"`
}

// OwnsLicense reports whether an automation licence is owned.
func (s *Snapshot) OwnsLicense(name string) bool {
	for _, l := range s.Licenses {
		if l == name {
			return true
		}
	}
	return false
}

// ChurnedCustomers returns revealed customers that a win-back could recover.
func (s *Snapshot) ChurnedCustomers() []Point {
	var out []Point
	for _, c := range s.Customers {
		if c.Churned {
			out = append(out, c)
		}
	}
	return out
}

// CustomerByID returns a revealed customer, or nil.
func (s *Snapshot) CustomerByID(id string) *Point {
	for i := range s.Customers {
		if s.Customers[i].ID == id {
			return &s.Customers[i]
		}
	}
	return nil
}

func (s *Snapshot) CarByID(id string) *Car {
	for i := range s.Cars {
		if s.Cars[i].ID == id {
			return &s.Cars[i]
		}
	}
	return nil
}

func (s *Snapshot) OrderByID(id string) *Order {
	for i := range s.OpenOrders {
		if s.OpenOrders[i].ID == id {
			return &s.OpenOrders[i]
		}
	}
	return nil
}

func (s *Snapshot) ClassByName(name string) *Class {
	for i := range s.CarClasses {
		if s.CarClasses[i].ClassName == name {
			return &s.CarClasses[i]
		}
	}
	return nil
}

func (s *Snapshot) ChargeAt(x, y int) bool {
	for _, p := range s.City.Depots {
		if p.X == x && p.Y == y {
			return true
		}
	}
	for _, p := range s.City.Chargers {
		if p.X == x && p.Y == y {
			return true
		}
	}
	return false
}

func (s *Snapshot) Depot() Point {
	for _, p := range s.City.Depots {
		if p.ID == depotID {
			return p
		}
	}
	if len(s.City.Depots) > 0 {
		return s.City.Depots[0]
	}
	return Point{}
}

// PendingOrders returns unassigned orders, most urgent first.
func (s *Snapshot) PendingOrders() []Order {
	var out []Order
	for _, o := range s.OpenOrders {
		if o.State == "PENDING" {
			out = append(out, o)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TicksLeft != out[j].TicksLeft {
			return out[i].TicksLeft < out[j].TicksLeft
		}
		return out[i].Reward > out[j].Reward
	})
	return out
}

func (s *Snapshot) LiveOrdersFor(carID string) []Order {
	var out []Order
	for _, o := range s.OpenOrders {
		if o.AssignedCar == carID && (o.State == "ASSIGNED" || o.State == "PICKED_UP") {
			out = append(out, o)
		}
	}
	return out
}

func (c Car) String() string {
	return fmt.Sprintf("%s(%s %d,%d batt %d/%d load %d/%d %s)",
		c.ID, c.ClassName, c.X, c.Y, c.Battery, c.MaxBattery, c.Load, c.Capacity, c.State)
}
