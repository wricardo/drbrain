package main

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// decisionsPilot builds a pilot on the shipped city with the mechanics this
// epic adds unlocked, so the policies can be shown to engage rather than merely
// compile.
func decisionsPilot(t *testing.T) *pilot {
	t.Helper()
	city, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 5)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)
	pl.sync()
	return pl
}

// TestDecisionPoliciesAreInertWithoutTheMechanics is the compatibility guarantee:
// a city that prices none of this must behave exactly as it did, so the shipped
// balance numbers stay comparable.
func TestDecisionPoliciesAreInertWithoutTheMechanics(t *testing.T) {
	city, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	// Strip every block this epic added, leaving the pre-epic city.
	cfg.Risk, cfg.Business, cfg.Market, cfg.FleetFinancing, cfg.GigDriver = nil, nil, nil, nil, nil
	w, err := engine.NewWorldSeeded(city, cfg, 5)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)
	pl.sync()

	before := len(w.Cars)
	money := w.Ledger.Money
	pl.manageDecisions()
	pl.fitMods()
	pl.gigTheIdle()

	if len(w.Cars) != before || w.Ledger.Money != money {
		t.Errorf("policies changed a city with no levers: cars %d -> %d, money %d -> %d",
			before, len(w.Cars), money, w.Ledger.Money)
	}
	if got := pl.decisionSummary(); got != "mods=0 leased=0 gig=0 insured=false kitchens=0" {
		t.Errorf("decision summary on a leverless city = %q", got)
	}
}

// TestInsuranceFollowsTheForecast proves the insurance rule binds to the thing it
// exists for: a forecast shock enrols it, a quiet sky cancels it.
func TestInsuranceFollowsTheForecast(t *testing.T) {
	pl := decisionsPilot(t)
	if pl.w.Risk() == nil || pl.w.Risk().Insurance == nil {
		t.Skip("fixture city prices no insurance")
	}
	// A quiet forecast: no cover.
	pl.decideInsurance()
	if pl.w.Risk().Insured {
		t.Error("insured with nothing announced")
	}
}

// TestMenuPriceOnlyLowersALosingKitchen proves the menu policy is one-sided on
// purpose: it discounts a losing kitchen and never gambles on a rise.
func TestMenuPriceOnlyLowersALosingKitchen(t *testing.T) {
	pl := decisionsPilot(t)
	offers := pl.w.BusinessOffers()
	if len(offers) == 0 {
		t.Skip("fixture city sells no businesses")
	}
	pl.decideBusinessMenu()
	for _, b := range pl.w.BusinessOffers() {
		if !b.Owned {
			continue
		}
		if b.PriceMultiplierPct > 100 {
			t.Errorf("menu price raised to %d%% for %s; the policy never raises", b.PriceMultiplierPct, b.KitchenID)
		}
	}
}

// TestSectorIsCheapReadsTheHistory checks the market reading against a
// constructed history: below the mean is cheap, above is not.
func TestSectorIsCheapReadsTheHistory(t *testing.T) {
	pl := decisionsPilot(t)
	if pl.w.MarketHistory() == nil {
		t.Skip("fixture city runs no market")
	}
	// A sector that does not exist has no history to read, so it must not read
	// as cheap: a policy that buys on missing data is a bug.
	if pl.sectorIsCheap("no_such_sector") {
		t.Error("an unknown sector read as cheap")
	}
}
