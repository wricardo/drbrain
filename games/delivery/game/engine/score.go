package engine

// The run score.
//
// A run is scored on three things and nothing else, so a player can read the
// number and know what to do about it:
//
//	tier      how far the city got you
//	cash      what you made above the starting balance, plus what your fleet is
//	          worth if sold, so converting money into vehicles is not a
//	          penalty and hoarding is not a bonus
//	reliability how much of the work that finished, finished on time
//
// Everything is integer arithmetic so two runs with the same ledger cannot
// score differently on a float rounding. The rate term is rounded to a
// percentage first for the same reason: onTimeRate is a float and 0.6999
// against 0.7000 must not be a score difference of 1.
//
// Why these weights:
//
//   - Tier is worth a thousand, an order of magnitude above the other two
//     terms can reach early. Progression is the thing the run is about; a
//     well-run tier-3 fleet must beat a hoarding tier-1 one.
//   - Cash is divided by 100, so the term is "hundreds of dollars", which puts
//     a good 3000-tick run (a few hundred thousand) in the same range as a
//     couple of tiers. Without the divisor, cash would swamp tier because the
//     shipped map's late game is measured in millions.
//   - The on-time term is capped by construction at 1000 (round(1.0*100)*10),
//     so a perfect-reliability run is worth about one tier. Enough that losing
//     reliability costs something visible, not enough that a player can farm it.
//
// Cash is max(0, …) so a player in debt does not get a negative score: the run
// already has bankruptcy to punish that, and a negative cash term would make
// "retire now with nothing" better than "play on and recover".

// StartingMoney is the session's immutable opening capital, not delivery income.
func (w *World) StartingMoney() int { return w.startMoney }

// scoreCash is the run's cash term: hundreds of dollars above the starting
// balance, including the fleet at its resale value. Never negative.
func (w *World) scoreCash() int {
	// Owned kitchens count at their bid, exactly as the fleet counts at resale:
	// converting money into a business must not read as a loss.
	net := w.Ledger.Money - w.startMoney + w.FleetSaleValue() + w.BusinessHoldingsValue()
	if net < 0 {
		return 0
	}
	return net / 100
}

// scoreRate is the reliability term: on-time deliveries as a percentage of
// every order that reached a terminal state, times ten. A run with no terminal
// outcomes at all scores 0 here rather than dividing by zero; there is nothing
// to be reliable about yet.
func (w *World) scoreRate() int {
	outcomes := w.Ledger.TerminalOutcomes()
	if outcomes == 0 {
		return 0
	}
	// Integer rounding to the nearest percent, matching math.Round for the
	// non-negative ratio this always is: (200n + d) / (2d) is round(100n/d).
	pct := (200*w.Ledger.Deliveries + outcomes) / (2 * outcomes)
	return pct * 10
}

// Score is the run's score. Once the run has ended it is the frozen FinalScore
// recorded by EndRun; while the run is live it is recomputed from the ledger,
// so a HUD and the final result cannot disagree.
func (w *World) Score() int {
	if w.RunOver {
		return w.FinalScore
	}
	return w.liveScore()
}

// liveScore is the formula itself, ignoring FinalScore. It exists for the two
// places that must compute a score for a world whose RunOver flag is already
// set: EndRun (before the flag flips) and ImportState's backfill of a save
// written before FinalScore was recorded.
func (w *World) liveScore() int {
	return w.Tier()*1000 + w.scoreCash() + w.scoreRate()
}

// NetWorth is what the company is worth right now: cash plus the fleet at resale
// plus owned kitchens at bid. It is the same capital the score's cash term
// counts, exposed on its own so analytics can chart whether the decisions
// compounded rather than only what cash did — cash alone falls every time an
// asset is bought.
func (w *World) NetWorth() int {
	return w.Ledger.Money + w.FleetSaleValue() + w.BusinessHoldingsValue()
}

// FleetSaleValue is what the fleet would return if every car were sold now. It
// exists so the score can count capital the player has tied up in vehicles:
// without it, buying a $2100 truck would read as a $2100 loss on the score the
// moment the money left, which punishes exactly the decision the game wants.
//
// Starter, granted and authored cars have no purchase price and are worth
// nothing, so a player cannot farm the term by shuffling free cars.
func (w *World) FleetSaleValue() int {
	total := 0
	for _, c := range w.Cars {
		total += w.CarSaleValue(c)
	}
	return total
}
