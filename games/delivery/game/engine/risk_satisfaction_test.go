package engine

import (
	"strings"
	"testing"
)

// satisfactionRiskWorld is the satisfaction fixture with the risk levers
// enabled and priced, so the guarantee multiplier and surge drift can be
// exercised without a shipped map.
func satisfactionRiskWorld(t *testing.T) *World {
	t.Helper()
	w := satisfactionWorld(t)
	grant(w, MechRisk)
	w.riskCfg = &RiskConfig{
		Guarantee: &GuaranteeConfig{BonusPct: 30, FineMultiplierPct: 200, SatisfactionPenaltyPct: 200},
		Surge:     &SurgeConfig{PayBonusPct: 25, CooldownPct: 150, SatisfactionDriftPct: 10},
	}
	return w
}

func TestGuaranteeDoublesNegativeSatisfactionChanges(t *testing.T) {
	for _, tt := range []struct {
		outcome Outcome
		want    float64
	}{
		{OutcomeLate, 48},     // 60 - 2*6
		{OutcomeExpired, 30},  // 60 - 2*15
		{OutcomeSpoiled, 30},  // 60 - 2*15
		{OutcomeDeclined, 50}, // 60 - 2*5: a broken promise, not a free exit
		{OutcomeOnTime, 64},   // the promise does not dampen a good outcome
	} {
		t.Run(string(tt.outcome), func(t *testing.T) {
			w := satisfactionRiskWorld(t)
			w.recordOutcome(&Order{ID: "guaranteed", CustomerID: "c1", Item: "pizza", Guaranteed: true}, tt.outcome)
			if got, _ := w.CustomerSatisfaction("c1"); got != tt.want {
				t.Fatalf("guaranteed %s = %g, want %g", tt.outcome, got, tt.want)
			}
		})
	}
}

func TestGuaranteeOnlyScalesWhileTheLeverIsLive(t *testing.T) {
	w := satisfactionRiskWorld(t)
	w.recordOutcome(&Order{ID: "plain", CustomerID: "c1", Item: "pizza"}, OutcomeLate)
	if got, _ := w.CustomerSatisfaction("c1"); got != 54 {
		t.Fatalf("unguaranteed late = %g, want 54", got)
	}
	w = satisfactionRiskWorld(t)
	w.unlocked[MechRisk] = false
	w.recordOutcome(&Order{ID: "locked", CustomerID: "c1", Item: "pizza", Guaranteed: true}, OutcomeLate)
	if got, _ := w.CustomerSatisfaction("c1"); got != 54 {
		t.Fatalf("guaranteed late with the lever locked = %g, want 54", got)
	}
}

func TestDecliningAGuaranteedOrderBreaksThePromise(t *testing.T) {
	w := satisfactionRiskWorld(t)
	grant(w, MechDecline)
	w.Orders = []*Order{{ID: "o1", CustomerID: "c1", Item: "pizza", State: OrderPending, Guaranteed: true}}
	if err := w.DeclineOrder("o1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.CustomerSatisfaction("c1"); got != 50 {
		t.Fatalf("guaranteed decline = %g, want 50", got)
	}
}

// advanceToNextMonth runs the phases at the month-boundary tick, which is what
// applies monthly costs and, now, the surge relationship drift.
func advanceToNextMonth(t *testing.T, w *World) {
	t.Helper()
	w.spawn.HasSpawned = true
	w.Tick = w.ticksPerMonth
	w.Advance()
}

func TestSurgeCostsSatisfactionOncePerMonth(t *testing.T) {
	w := satisfactionRiskWorld(t)
	district := w.CustomerDistrict("c1")
	if err := w.SetSurge(district, true); err != nil {
		t.Fatal(err)
	}
	w.setCustomerSatisfaction("c1", 60)
	advanceToNextMonth(t, w)
	// 10% of the configured expiry loss (15) is 1.5 points.
	if got, _ := w.CustomerSatisfaction("c1"); got != 58.5 {
		t.Fatalf("surged satisfaction = %g, want 58.5", got)
	}
}

func TestSurgeDriftDoesNotRunOffTheMonthBoundary(t *testing.T) {
	w := satisfactionRiskWorld(t)
	district := w.CustomerDistrict("c1")
	if err := w.SetSurge(district, true); err != nil {
		t.Fatal(err)
	}
	w.setCustomerSatisfaction("c1", 60)
	w.spawn.HasSpawned = true
	w.Tick = 120 // a natural-drift boundary, not an accounting month
	w.Advance()
	if got, _ := w.CustomerSatisfaction("c1"); got != 60 {
		t.Fatalf("surge drifted off the month boundary: %g", got)
	}
}

func TestSurgeDriftOnlyHitsItsOwnDistrictAndOnlyWhileLive(t *testing.T) {
	w := satisfactionRiskWorld(t)
	if err := w.SetSurge("somewhere_else", true); err != nil {
		t.Fatal(err)
	}
	w.setCustomerSatisfaction("c1", 60)
	advanceToNextMonth(t, w)
	if got, _ := w.CustomerSatisfaction("c1"); got != 60 {
		t.Fatalf("another district's surge changed this customer: %g", got)
	}

	w = satisfactionRiskWorld(t)
	w.unlocked[MechRisk] = false
	if err := w.SetSurge(w.CustomerDistrict("c1"), true); err == nil {
		t.Fatal("surge was set while the lever was locked")
	}
	advanceToNextMonth(t, w)
	if got, _ := w.CustomerSatisfaction("c1"); got != 60 {
		t.Fatalf("locked surge drifted satisfaction: %g", got)
	}
}

func TestSurgeDriftIsADocumentedPercentageOfTheExpiryLoss(t *testing.T) {
	w := satisfactionRiskWorld(t)
	w.satisfactionCfg.Expired = -30
	if err := w.SetSurge(w.CustomerDistrict("c1"), true); err != nil {
		t.Fatal(err)
	}
	w.setCustomerSatisfaction("c1", 60)
	advanceToNextMonth(t, w)
	if got, _ := w.CustomerSatisfaction("c1"); got != 57 {
		t.Fatalf("surge drift = %g, want 57 (10%% of -30)", got)
	}
}

func TestSurgeDriftCanChurnACustomer(t *testing.T) {
	w := satisfactionRiskWorld(t)
	// Keep the natural recovery drift out of the assertion.
	w.satisfactionCfg.DriftEveryTicks = 10000
	if err := w.SetSurge(w.CustomerDistrict("c1"), true); err != nil {
		t.Fatal(err)
	}
	w.setCustomerSatisfaction("c1", 15.5)
	advanceToNextMonth(t, w)
	if got, _ := w.CustomerSatisfaction("c1"); got >= 15 {
		t.Fatalf("surged satisfaction = %g, want below the churn threshold", got)
	}
	if _, churned := w.CustomerChurnedUntil("c1"); !churned {
		t.Fatal("surge drift below the threshold did not churn the customer")
	}
}

func TestSatisfactionFrequencyCurveMustNotInvert(t *testing.T) {
	_, cfg, err := CityFromFile("../../maps/city.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Satisfaction.FrequencyAtZero = 0.5
	cfg.Satisfaction.FrequencyAt100 = 2
	err = ValidateCityConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "frequency_at_zero") {
		t.Fatalf("inverted frequency curve accepted: %v", err)
	}

	cfg.Satisfaction.FrequencyAtZero = 1.6
	cfg.Satisfaction.FrequencyAt100 = 2
	if err = ValidateCityConfig(cfg); err == nil || !strings.Contains(err.Error(), "frequency_at_100") {
		t.Fatalf("happy customers ordering less was accepted: %v", err)
	}
}

func TestSurgeDriftNeedsAConfiguredExpiryLoss(t *testing.T) {
	_, cfg, err := CityFromFile("../../maps/city.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Satisfaction.Expired = 0
	err = ValidateCityConfig(cfg)
	if err == nil || !strings.Contains(err.Error(), "satisfaction_drift_pct") {
		t.Fatalf("surge drift with no expiry-loss base accepted: %v", err)
	}
}
