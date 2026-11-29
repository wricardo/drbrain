package main

import (
	"fmt"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// Harness policies for the epic's trade-off decisions.
//
// The pilot is a measuring instrument, not a player, so each policy here has to
// be defensible and boring: it exists so the balance gates can see what happens
// when someone actually uses the decisions, not to squeeze out a better score.
// Where a decision is genuinely a judgement (which kitchen is cheap this month)
// the policy states a simple rule and leaves the judgement to a human.
//
// Every policy is gated on the mechanic being unlocked and the city pricing it,
// so a city that sells nothing behaves exactly as it did before this file
// existed. That is what keeps the shipped balance comparable across the change.

// manageDecisions runs the per-tick decision policies: leases over purchases
// where affordable, mods on a car that would otherwise strand, insurance before
// a forecast shock, overtime during a peak, and business trades on the market.
func (pl *pilot) manageDecisions() {
	pl.decideInsurance()
	pl.decideOvertime()
	pl.decideBusiness()
	pl.decideBusinessMenu()
}

// decideInsurance takes cover when a forecast disruption could actually cost
// money, and drops it once nothing is announced.
//
// The rule is deliberately about the forecast rather than about the premium: a
// policy that pays for itself only when a tow or fine lands is worth exactly the
// expected cost of the shocks in view, and this driver can see them.
func (pl *pilot) decideInsurance() {
	if pl.w.Risk() == nil || pl.w.Risk().Insurance == nil {
		return
	}
	// A forecast storm or closure means real tows and real expiries ahead; a
	// quiet forecast means the premium is pure cost.
	atRisk := len(pl.w.Forecast()) > 0
	if pl.w.Risk().Insured == atRisk {
		return
	}
	if err := pl.w.SetInsurance(atRisk); err == nil {
		pl.logf("insurance %v (forecast %d)", atRisk, len(pl.w.Forecast()))
	}
}

// decideOvertime puts an idle depot car to work when a peak is on and work is
// waiting that the moving fleet cannot take. It is the narrow case the lever is
// for: otherwise it is double wage for a car that would have been idle anyway.
func (pl *pilot) decideOvertime() {
	if pl.w.Risk() == nil || pl.w.Risk().Overtime == nil || !pl.w.IsPeak() {
		return
	}
	pending := 0
	for _, o := range pl.openOrders() {
		if o.State == engine.OrderPending {
			pending++
		}
	}
	if pending == 0 {
		return
	}
	for _, d := range pl.drivers {
		if len(d.base) > 0 || len(d.route) > 0 {
			continue
		}
		if !pl.w.Parked(d.car) {
			continue
		}
		if err := pl.w.ActivateOvertime(d.car.ID); err == nil {
			pl.logf("overtime for %s with %d orders waiting", d.car.ID, pending)
			return
		}
	}
}

// decideBusiness buys a listed kitchen when its trailing profit is positive and
// the price is cheap against its own history, and sells one when the bid is
// above what was paid.
//
// "Cheap" is the sector's current multiple against the mean of the published
// history, which is the same reading the market panel shows a player. The policy
// does not try to time the peak: it buys below the mean and sells above, which
// is the boring rule a human would be told to follow.
func (pl *pilot) decideBusiness() {
	if len(pl.w.BusinessOffers()) == 0 || pl.w.MarketHistory() == nil {
		return
	}
	// Sell first: an owned kitchen above what was paid is money the planner can
	// spend on capacity, and holding for a higher bid is speculation.
	for _, b := range pl.w.BusinessOffers() {
		if !b.Owned || b.UnrealisedGain <= 0 || b.TrailingProfit <= 0 {
			continue
		}
		if bid, realised, err := pl.w.SellBusiness(b.KitchenID); err == nil {
			pl.logf("sell kitchen %s for $%d (%+d)", b.KitchenID, bid, realised)
			pl.sync()
		}
	}
	// Then buy: a listed kitchen with positive trailing profit while the sector
	// is below its average multiple.
	for _, listing := range pl.w.MarketListings() {
		if pl.w.Ledger.Money < pl.reserveCash(listing.Ask)+listing.Ask {
			break
		}
		if !pl.sectorIsCheap(listing.Sector) {
			continue
		}
		econ, ok := pl.w.KitchenEconomicsFor(listing.KitchenID)
		if !ok || econ.TrailingProfit <= 0 {
			continue
		}
		if _, err := pl.w.BuyBusiness(listing.KitchenID); err == nil {
			pl.logf("buy kitchen %s for $%d (trailing $%d, cheap sector)", listing.KitchenID, listing.Ask, econ.TrailingProfit)
			pl.sync()
		}
	}
}

// sectorIsCheap reports whether a sector's latest multiple is below the mean of
// its published history: the same reading a player takes from the market panel.
func (pl *pilot) sectorIsCheap(sector string) bool {
	for _, h := range pl.w.MarketHistory() {
		if h.Sector != sector || len(h.Months) < 2 {
			continue
		}
		mean := 0.0
		for _, m := range h.Months {
			mean += m
		}
		mean /= float64(len(h.Months))
		latest := h.Months[len(h.Months)-1]
		return latest < mean
	}
	return false
}

// decideBusinessMenu lowers an owned kitchen's price when its trailing profit is
// negative (the lever's discount side wins customers back) and leaves a healthy
// kitchen at base. It never raises: this driver has no way to know whether a
// rival is close enough for a rise to keep its orders.
func (pl *pilot) decideBusinessMenu() {
	for _, b := range pl.w.BusinessOffers() {
		if !b.Owned {
			continue
		}
		want := 100
		if b.TrailingProfit < 0 {
			want = 90
		}
		if b.PriceMultiplierPct == want {
			continue
		}
		if err := pl.w.SetMenuPriceMultiplier(b.KitchenID, want); err == nil {
			pl.logf("menu price for %s -> %d%%", b.KitchenID, want)
		}
	}
}

// fitMods spends on the one modification that pays for itself in this driver's
// own failure mode: a car that would otherwise strand on a long route.
//
// It picks the biggest battery gain available for the car rather than the
// cheapest, because the cost of a strand is a tow plus every order the car was
// holding, and it only fits when the car is actually near a depot with the cash
// free.
//
// A mod always costs something, and this one costs HOLD: -25% on the shipped
// catalogue. Fitting it to a car that is loaded to its capacity is therefore a
// downgrade dressed as an upgrade — measured: fitting it freely on the São Paulo
// run took avoidable expiries from 0 to 6, because the planner then kept
// assigning work the smaller hold could no longer take. So a car is only fitted
// when the resulting hold still covers the biggest single order the city raises
// for it. That is the rule a careful player would apply, and it is what keeps
// this policy from making the fleet worse.
func (pl *pilot) fitMods() {
	catalog := pl.w.VehicleModCatalog()
	if len(catalog) == 0 {
		return
	}
	// Prefer a battery mod where it exists; otherwise leave the fleet alone.
	var battery *engine.VehicleModInfo
	for i := range catalog {
		if catalog[i].Mod == "extended_battery" {
			battery = &catalog[i]
			break
		}
	}
	if battery == nil {
		return
	}
	// The mod cuts hold, so it is only worth fitting where the cut costs no
	// work at all. Two facts decide that, and a fixed threshold gets both wrong:
	// the biggest order the city can raise, and the biggest hold the fleet
	// already has. Fitting a scooter to 3 boxes while it is the only vehicle
	// that can reach a 4-box order is a downgrade; fitting a van that still holds
	// 18 boxes when nothing asks for more than 4 costs nothing. So the rule is
	// "the mod may not take this car below the largest order the city raises, nor
	// below what the fleet's other vehicles can already carry".
	// Only kinds the city currently unlocks can raise work, so a locked bulk
	// kind asking for 40 boxes must not block a mod that costs nothing today.
	largest := 0
	for kind, cfg := range pl.cfg.OrderKinds {
		if cfg.Mechanic != "" && !pl.w.Unlocked(cfg.Mechanic) {
			continue
		}
		_ = kind
		if cfg.MaxSize > largest {
			largest = cfg.MaxSize
		}
	}
	// The fleet's own ceiling: if every car is a 4-box scooter, cutting one to 3
	// removes the only capacity the planner has for 4-box work.
	fleetBest := 0
	for _, c := range pl.w.Cars {
		if c.Class.Capacity > fleetBest {
			fleetBest = c.Class.Capacity
		}
	}
	for _, d := range pl.drivers {
		if len(d.car.Mods) > 0 || !pl.w.Parked(d.car) || d.car.Load() > 0 {
			continue
		}
		if pl.w.Ledger.Money < pl.reserveCash(battery.Price)+battery.Price {
			continue
		}
		// Ask the engine what the fit would do rather than assuming: the
		// catalogue states the effects, and the quote applies them for this car.
		quote, err := pl.w.ModQuote(d.car.ID, battery.Mod)
		if err != nil || !quote.Valid {
			continue
		}
		if quote.Capacity < max(largest, fleetBest) {
			continue
		}
		if err := pl.w.FitMod(d.car.ID, battery.Mod); err == nil {
			pl.logf("fit %s to %s for $%d (hold %d)", battery.Mod, d.car.ID, battery.Price, quote.Capacity)
			pl.sync()
		}
	}
}

// leaseInsteadOfBuy considers a lease when the cash to buy the class is not
// comfortably there but the deposit is.
//
// A lease is a commitment, so the rule is deliberately conservative: only when
// the car is needed now (an order waits), the purchase would eat the reserve,
// and the monthly payment fits inside the estimated monthly budget. That is the
// honest case for renting rather than buying.
func (pl *pilot) leaseInsteadOfBuy(class string, price int, depot engine.Depot) bool {
	for _, offer := range pl.w.LeaseOffers() {
		if offer.ClassName != class || !offer.Unlocked {
			continue
		}
		if pl.w.Ledger.Money >= pl.reserveCash(price)+price {
			return false // buying is affordable: own it, and keep the asset
		}
		if pl.w.Ledger.Money < pl.reserveCash(offer.Deposit)+offer.Deposit {
			return false
		}
		if e := pl.economy; e != nil && e.MonthlyCostEstimate > 0 && offer.Monthly > e.MonthlyCostEstimate/2 {
			return false // the payment would dominate the budget
		}
		if _, err := pl.w.LeaseCar(class, depot.ID); err == nil {
			pl.logf("lease %s ($%d down, $%d/month)", class, offer.Deposit, offer.Monthly)
			pl.sync()
			return true
		}
	}
	return false
}

// gigTheIdle puts a car on a gig driver when the planner's own idle time says it
// is spare capacity: gig work costs nothing when the car waits, which is exactly
// what a mostly-idle car is.
func (pl *pilot) gigTheIdle() {
	if pl.w.Risk() == nil {
		return
	}
	terms := pl.w.GigTermsQuote()
	if terms == nil {
		return
	}
	// A gig driver sometimes does not turn up, and a car whose driver is absent
	// cannot move at all that day. A planner that puts a working car on a gig
	// driver therefore converts a no-show day into guaranteed expiries — measured
	// as "assigned, then missed" on the São Paulo runs. With a risk of absence,
	// gig drivers are only ever taken off, never put on: what the planner gains
	// from a free idle day it loses many times over on a promised delivery.
	if terms.NoShowChancePct > 0 {
		for _, d := range pl.drivers {
			if d.car.Gig && len(d.route) == 0 && d.car.Load() == 0 {
				if err := pl.w.SetGigDriver(d.car.ID, false); err == nil {
					pl.logf("gig driver off for %s: a no-show would strand it", d.car.ID)
				}
			}
		}
		return
	}
	idleLimit := int64(max(1, pl.w.TicksPerMonth()/3))
	for _, d := range pl.drivers {
		want := pl.w.Tick-d.lastWork >= idleLimit
		if d.car.Gig == want {
			continue
		}
		if len(d.route) > 0 || d.car.Load() > 0 {
			continue
		}
		if err := pl.w.SetGigDriver(d.car.ID, want); err == nil {
			pl.logf("gig driver for %s: %v", d.car.ID, want)
		}
	}
}

// decisionSummary is the per-run line the escalation report uses to show that
// the decisions were exercised rather than merely available.
func (pl *pilot) decisionSummary() string {
	mods, leased, gig, insured := 0, 0, 0, false
	for _, c := range pl.w.Cars {
		mods += len(c.Mods)
		if c.Lease != nil {
			leased++
		}
		if c.Gig {
			gig++
		}
	}
	if r := pl.w.Risk(); r != nil {
		insured = r.Insured
	}
	bought := 0
	for _, b := range pl.w.BusinessOffers() {
		if b.Owned {
			bought++
		}
	}
	return fmt.Sprintf("mods=%d leased=%d gig=%d insured=%v kitchens=%d", mods, leased, gig, insured, bought)
}
