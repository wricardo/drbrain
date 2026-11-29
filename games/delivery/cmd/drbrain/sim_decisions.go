package main

import "github.com/wricardo/drbrain/games/delivery/game/engine"

// The reactive bot's decision policies.
//
// The `perfect` planner has policies for these in decisions.go. The sim bot is
// the *floor*: an attentive but unsophisticated player, one decision per tick,
// no planning. It still has to touch each decision, or the balance gates would
// measure a game where half the content is never exercised and a mechanic that
// was broken would look merely unused.
//
// Each policy here is deliberately the obvious naive rule, not a tuned one. If a
// naive rule loses money, that is the correct reading of the decision: it is a
// risk with a downside, and the balance numbers should show the downside.

// botMemory is the little state these policies need between ticks. It lives in
// the harness, not the engine: nothing in the game rules depends on it, and the
// sim is the only caller.
type botMemory struct {
	// lastWork is the last tick each car did anything, for the gig policy.
	// Absent means it has not worked since the policy first saw it.
	lastWork map[string]int64
	// lastSteps is each car's odometer at the previous tick, so "did the car
	// move" is a comparison rather than an inference from battery.
	lastSteps map[string]int
	// gigSeen tracks cars the policy has already registered, so "idle since"
	// starts from when the bot first saw the car rather than from tick 0.
	gigSeen map[string]bool
}

func newBotMemory() *botMemory {
	return &botMemory{lastWork: map[string]int64{}, gigSeen: map[string]bool{}, lastSteps: map[string]int{}}
}

// botDecisions runs the naive decision policies. It is called once per tick from
// botStep, before the fleet is driven, so a decision that changes a car's class
// is in effect for that tick's moves.
func (m *botMemory) botDecisions(w *engine.World) {
	if w.RunOver {
		return
	}
	m.botInsurance(w)
	m.botGigDrivers(w)
	m.botBusiness(w)
}

// observe records what the tick actually did, for the policies that ask "has
// this car been idle". It must run after Advance.
func (m *botMemory) observe(w *engine.World) {
	for _, car := range w.Cars {
		if !m.gigSeen[car.ID] {
			m.gigSeen[car.ID] = true
			m.lastWork[car.ID] = w.Tick
			m.lastSteps[car.ID] = car.StepsTaken
			continue
		}
		if len(car.Cargo) > 0 || car.StepsTaken > m.lastSteps[car.ID] {
			m.lastWork[car.ID] = w.Tick
		}
		m.lastSteps[car.ID] = car.StepsTaken
	}
}

// botInsurance buys cover when the fleet can afford a few months of it.
//
// The naive rule a player would use: if the balance covers the premium several
// times over, the downside of a storm or an outage is worth insuring against. It
// cancels when the money gets tight, which is exactly when the premium matters —
// so this policy shows insurance's real trade-off rather than only its benefit.
func (m *botMemory) botInsurance(w *engine.World) {
	if !w.InsuranceOffered() {
		return
	}
	premium := w.InsurancePremium()
	if premium <= 0 {
		return
	}
	risk := w.Risk()
	if risk == nil {
		return
	}
	if !risk.Insured && w.Ledger.Money >= premium*6 {
		_ = w.SetInsurance(true)
	} else if risk.Insured && w.Ledger.Money < premium*2 {
		_ = w.SetInsurance(false)
	}
}

// botGigDrivers puts a car on a gig driver when it has been idle long enough
// that a wage is pure cost, and takes it back off when there is work for it.
//
// Idle cars are the reason: a salaried car that has not moved for a day is
// paying for nothing, and a gig driver costs nothing on a day with no work.
func (m *botMemory) botGigDrivers(w *engine.World) {
	if w.GigTermsQuote() == nil {
		return
	}
	day := w.BillingDayTicks()
	if day <= 1 {
		// Without an operating day there is no "idle for a day" signal; the
		// policy would fire on the first tick and stay on.
		return
	}
	for _, car := range w.Cars {
		idle := w.Tick-m.lastWork[car.ID] >= day
		switch {
		case car.Gig && !idle:
			_ = w.SetGigDriver(car.ID, false)
		case !car.Gig && idle && len(car.Cargo) == 0:
			_ = w.SetGigDriver(car.ID, true)
		}
	}
}

// botBusiness buys a kitchen when its trailing profit is positive and the price
// is under a few months of that profit; sells when the market pays more than it
// cost.
//
// Those are the two signals a player can read off the panel without knowing
// anything about the price cycle: a kitchen that earns more than it costs is
// worth holding, and a bid above the cost basis is a realised gain. Buying at a
// low multiple and selling at a high one is the planner's job.
func (m *botMemory) botBusiness(w *engine.World) {
	offers := w.BusinessOffers()
	if len(offers) == 0 {
		return
	}
	for _, o := range offers {
		if o.Owned {
			// Sell when the bid has clearly beaten what went in, so the bot banks
			// a realised gain rather than holding forever.
			if o.CostBasis > 0 && o.Bid >= o.CostBasis*3/2 {
				_, _, _ = w.SellBusiness(o.KitchenID)
			}
			continue
		}
		if !o.Listed || o.TrailingProfit <= 0 {
			continue
		}
		// Pay at most what the city's own valuation makes the kitchen worth,
		// never more. Reading the multiple out of the engine keeps the policy
		// honest when a city rebalances: a hard-coded payback period was wrong
		// here, because the shipped multiple is 12× monthly profit, so a
		// $260/month kitchen is worth $3120 and a six-month rule refused every
		// listing the market offered.
		fair, ok := w.BusinessValue(o.KitchenID)
		if !ok || o.Ask > fair {
			continue
		}
		// Only with money to spare: a kitchen is a capital purchase with a
		// running cost attached, and the bot still has cars to buy.
		if w.Ledger.Money-o.Ask < w.Ledger.Money/2 {
			continue
		}
		_, _ = w.BuyBusiness(o.KitchenID)
	}
}
