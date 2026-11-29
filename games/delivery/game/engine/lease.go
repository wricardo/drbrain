package engine

import (
	"fmt"
	"math"
	"sort"
)

// Fleet financing: leasing a vehicle and hiring a gig driver.
//
// Both change the *shape* of a car's cost, not its price. Buying a vehicle is a
// large payment today and an asset that can be sold later; leasing is a deposit
// plus a bill every month and nothing to sell. A salaried driver is paid whether
// the car moves or not; a gig driver costs nothing while parked, takes a share
// of every delivery, and may simply not turn up.
//
// That is the whole decision on each axis, and the engine never picks it: the
// player chooses per car, because the right answer depends on how much work that
// car actually does.

// LeaseConfig prices leasing. Present means the city offers leases at all.
type LeaseConfig struct {
	// DepositShare is the fraction of the class price charged up front, as
	// whole percent of the price (20 = a fifth). Required: 0..100.
	DepositShare int `json:"deposit_share"`
	// MonthlyShare is the fraction of the class price billed each accounting
	// month, as whole percent. Required: positive.
	MonthlyShare int `json:"monthly_share"`
	// TermMonths is how many months the lease runs before it can be ended
	// without an early-exit fee. Required: positive.
	TermMonths int `json:"term_months"`
	// ExitFeeShare is the fraction of the class price charged to end a lease
	// before its term ends, as whole percent. Zero ends it free at any time.
	ExitFeeShare int `json:"exit_fee_share"`
}

// GigConfig prices gig drivers. Present means the city offers them.
type GigConfig struct {
	// PaySharePct is the share of each delivery's pay the driver keeps, as
	// whole percent. Required: 0..100.
	PaySharePct int `json:"pay_share_pct"`
	// NoShowChancePct is the chance in any given day that the driver does not
	// turn up and the car cannot move that day, as whole percent. Required:
	// 0..100. It is rolled from (seed, day, car id), so it is reproducible and
	// is never saved.
	NoShowChancePct int `json:"no_show_chance_pct"`
}

// LeaseTerms are one car's live lease. It is saved with the car because the
// terms were agreed when the lease started; a later city edit must not rewrite
// a running commitment, exactly as a contract keeps the quote it was accepted at.
type LeaseTerms struct {
	StartTick int64 `json:"start_tick"`
	// Monthly is the dollars billed each accounting month, fixed at signing
	// (the pressure multiplier was applied then).
	Monthly int `json:"monthly"`
	// TermMonths is the agreed term; EndTick is when it completes.
	TermMonths int   `json:"term_months"`
	EndTick    int64 `json:"end_tick"`
	// ExitFee is what ending it before EndTick costs, fixed at signing.
	ExitFee int `json:"exit_fee"`
}

// LeaseOffer quotes leasing one class in this city right now.
type LeaseOffer struct {
	ClassName string
	// Deposit is what starting the lease charges now.
	Deposit int
	// Monthly is billed each accounting month.
	Monthly    int
	TermMonths int
	// ExitFee is charged to end it before the term.
	ExitFee int
	// Unlocked and Affordable mirror the purchase gate, so a client enables the
	// lease exactly when the server would accept it.
	Unlocked   bool
	Affordable bool
}

// leaseCfg and gigCfg are the copied config blocks, so a running world never
// reads back from the CityConfig.
func (w *World) leaseOffered() bool {
	return w.leaseCfg != nil && w.Unlocked(MechFleetFinancing)
}

func (w *World) gigOffered() bool {
	return w.gigCfg != nil && w.Unlocked(MechFleetFinancing)
}

// pctOf is an integer percentage of v: the money rules stay in whole dollars so
// two runs with the same ledger cannot disagree on a rounding.
func pctOf(v, pct int) int {
	if pct <= 0 {
		return 0
	}
	return v * pct / 100
}

// leaseTerms prices leasing a class at current pressure. The pressure cost
// multiplier applies exactly as it does to buying and building.
func (w *World) leaseTerms(className string) (LeaseOffer, error) {
	cc, ok := w.carClasses[className]
	if !ok {
		return LeaseOffer{}, fmt.Errorf("unknown car class %q", className)
	}
	if w.leaseCfg == nil {
		return LeaseOffer{}, fmt.Errorf("this city does not lease vehicles")
	}
	mult := w.CostMultiplier()
	scale := func(v int) int { return int(math.Ceil(float64(v) * mult)) }
	return LeaseOffer{
		ClassName:  className,
		Deposit:    scale(pctOf(cc.Price, w.leaseCfg.DepositShare)),
		Monthly:    max(1, scale(pctOf(cc.Price, w.leaseCfg.MonthlyShare))),
		TermMonths: w.leaseCfg.TermMonths,
		ExitFee:    scale(pctOf(cc.Price, w.leaseCfg.ExitFeeShare)),
		Unlocked:   w.BuyCarClass(className) == nil,
		Affordable: true,
	}, nil
}

// LeaseOffers quotes every class, ordered cheapest deposit first so a client
// renders a stable list.
func (w *World) LeaseOffers() []LeaseOffer {
	if !w.leaseOffered() {
		return nil
	}
	out := make([]LeaseOffer, 0, len(w.carClasses))
	for name := range w.carClasses {
		offer, err := w.leaseTerms(name)
		if err != nil {
			continue
		}
		offer.Affordable = w.canSpend(offer.Deposit)
		out = append(out, offer)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Deposit != out[j].Deposit {
			return out[i].Deposit < out[j].Deposit
		}
		return out[i].ClassName < out[j].ClassName
	})
	return out
}

// LeaseCar starts a leased vehicle at a depot: the deposit is charged now and a
// payment follows every accounting month. A leased car has no resale value —
// it belongs to the lessor — so ending the lease hands it back rather than
// banking anything.
func (w *World) LeaseCar(class, depotID string) (*Car, error) {
	if err := w.guard(); err != nil {
		return nil, err
	}
	if !w.leaseOffered() {
		return nil, errLocked("leasing vehicles")
	}
	offer, err := w.leaseTerms(class)
	if err != nil {
		return nil, err
	}
	if err := w.BuyCarClass(class); err != nil {
		return nil, err
	}
	depot, ok := w.depot(depotID)
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrNoDepot, depotID)
	}
	if !w.canSpend(offer.Deposit) {
		return nil, fmt.Errorf("leasing %s costs $%d up front, you have $%d", class, offer.Deposit, w.Ledger.Money)
	}
	id := fmt.Sprintf("car_%d", w.NextCarSeq)
	name := fmt.Sprintf("%s %d", titleWord(class), w.NextCarSeq)
	car, err := NewCar(id, name, class, depot.Pos, map[string]CarClassConfig{class: w.carClasses[class]})
	if err != nil {
		return nil, err
	}
	// A leased car is not capital: it keeps the "not bought" price sentinel, so
	// FleetSaleValue and the score's cash term leave it out by construction.
	car.Lease = &LeaseTerms{
		StartTick:  w.Tick,
		Monthly:    offer.Monthly,
		TermMonths: offer.TermMonths,
		EndTick:    w.Tick + int64(offer.TermMonths)*w.ticksPerMonth,
		ExitFee:    offer.ExitFee,
	}
	w.recordCash(CashLeaseDeposit, -offer.Deposit, car, "", "leased "+car.Name)
	w.Cars = append(w.Cars, car)
	w.NextCarSeq++
	w.emit(EventLeasedCar, car, fmt.Sprintf("leased %s at %s for $%d down", car.Name, depotID, offer.Deposit))
	return car, nil
}

// EndLease hands a leased car back. Before the term ends the exit fee is
// charged; after it, the car simply goes back. There is never a refund: a lease
// is a rental, and the deposit bought the usage already consumed.
func (w *World) EndLease(carID string) (*Car, int, error) {
	if err := w.guard(); err != nil {
		return nil, 0, err
	}
	if !w.leaseOffered() {
		return nil, 0, errLocked("leasing vehicles")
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
	if car.Lease == nil {
		return nil, 0, fmt.Errorf("%s is not leased; sell it instead", car.Name)
	}
	if len(w.Cars) == 1 {
		return nil, 0, fmt.Errorf("cannot return the last vehicle")
	}
	if len(car.Cargo) > 0 {
		return nil, 0, fmt.Errorf("%s is carrying %d order(s); deliver them before returning it", car.Name, len(car.Cargo))
	}
	for _, o := range w.Orders {
		if o.AssignedCar == carID && !o.State.Terminal() {
			return nil, 0, fmt.Errorf("%s has order %s assigned; unassign it before returning it", car.Name, o.ID)
		}
	}
	w.settleCharging(car)
	fee := 0
	if w.Tick < car.Lease.EndTick {
		fee = car.Lease.ExitFee
	}
	w.Cars = append(w.Cars[:idx], w.Cars[idx+1:]...)
	if fee > 0 {
		w.recordCash(CashLeaseExit, -fee, car, "", "early return of "+car.Name)
	}
	w.emit(EventLeaseEnded, car, fmt.Sprintf("returned %s", car.Name))
	return car, fee, nil
}

// billLeases charges every leased car's monthly payment. It runs with the other
// recurring bills, so a lease stays owed when the treasury cannot cover it:
// ending a lease to dodge a payment costs the exit fee, which is what stops
// "lease, run up a month, hand back" from being free working capital.
func (w *World) billLeases() int {
	total := 0
	for _, car := range w.Cars {
		if car.Lease == nil {
			continue
		}
		total -= w.recordCash(CashLease, -car.Lease.Monthly, car, "", "monthly lease")
	}
	return total
}

// LeaseMonthly is the fleet's committed lease bill per accounting month, so the
// economy forecast includes a cost that has already been signed for.
func (w *World) LeaseMonthly() int {
	if !w.leaseOffered() {
		return 0
	}
	total := 0
	for _, car := range w.Cars {
		if car.Lease != nil {
			total += car.Lease.Monthly
		}
	}
	return total
}

// SetGigDriver puts a car on a gig driver. The driver is paid a share of each
// delivery instead of a wage, costs nothing while the car is parked, and may not
// turn up on a given day.
func (w *World) SetGigDriver(carID string, enabled bool) error {
	if err := w.guard(); err != nil {
		return err
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if enabled && !w.gigOffered() {
		return errLocked("gig drivers")
	}
	if car.Gig == enabled {
		return nil
	}
	car.Gig = enabled
	if enabled {
		w.emit(EventGigHired, car, car.Name+" now has a gig driver")
	} else {
		w.emit(EventGigEnded, car, car.Name+" back on the payroll")
	}
	return nil
}

// gigPayShare is the dollars a delivery on this car hands to its gig driver.
func (w *World) gigPayShare(car *Car, pay int) int {
	if !car.Gig || w.gigCfg == nil || pay <= 0 {
		return 0
	}
	return pay * w.gigCfg.PaySharePct / 100
}

// gigNoShow reports whether this car's gig driver failed to turn up today.
//
// It is rolled from (seed, day, car id) rather than stored: the answer is a
// function of the clock, so a save replayed from the same seed sees exactly the
// same absences without a second schedule to keep in step. A day is the
// accounting day, so the answer is stable for every tick within it.
func (w *World) gigNoShow(car *Car) bool {
	if !car.Gig || w.gigCfg == nil || w.gigCfg.NoShowChancePct <= 0 {
		return false
	}
	if w.gigCfg.NoShowChancePct >= 100 {
		return true
	}
	day := w.gigDay()
	return RollRange(w.Seed, day, "gig:"+car.ID, 0, 99) < w.gigCfg.NoShowChancePct
}

// GigNoShow is gigNoShow for the client: whether this car's gig driver is
// absent on the current day, so a panel can say why the car is parked.
func (w *World) GigNoShow(car *Car) bool { return w.gigNoShow(car) }

// gigDay is the day index the no-show roll is keyed on: the billing day when
// the city has one, so a driver's absence matches the wage day it replaces.
func (w *World) gigDay() int64 {
	if day := w.billingDayTicks(); day > 0 {
		return w.Tick / day
	}
	return w.Tick
}

// GigTerms is the published gig-driver contract, for the snapshot.
type GigTerms struct {
	PaySharePct     int
	NoShowChancePct int
}

// GigTermsQuote returns the contract, or nil when the city offers none.
func (w *World) GigTermsQuote() *GigTerms {
	if !w.gigOffered() {
		return nil
	}
	return &GigTerms{PaySharePct: w.gigCfg.PaySharePct, NoShowChancePct: w.gigCfg.NoShowChancePct}
}
