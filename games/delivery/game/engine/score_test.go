package engine

import (
	"encoding/json"
	"testing"
)

// The cash term is a delta from the starting balance, so a map that hands out
// a large opening balance does not hand out score with it.
func TestScoreCashIsADeltaFromStartMoney(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.scoreCash(); got != 0 {
		t.Fatalf("fresh world cash term = %d, want 0", got)
	}
	w.Ledger.Money += 1000
	if got := w.scoreCash(); got != 10 {
		t.Fatalf("cash term at +$1000 = %d, want 10", got)
	}
	// Debt is not negative score: bankruptcy is the punishment.
	w.Ledger.Money -= 5000
	if got := w.scoreCash(); got != 0 {
		t.Fatalf("cash term in debt = %d, want 0", got)
	}
}

// A bought car leaves the balance and comes back as resale value, so the cash
// term barely moves. Without this, buying the truck the game wants you to buy
// would read as a loss.
func TestScoreCountsTheFleetAtResaleValue(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 5000
	before := w.Score()

	car, err := w.BuyCar("van", cfg.Depots[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.FleetSaleValue(); got != w.CarSaleValue(car) || got <= 0 {
		t.Fatalf("fleet sale value = %d, want %d", got, w.CarSaleValue(car))
	}
	// The van costs 600 and resells at 70%, so the score may drop by the
	// uncompensated 30% - at most a couple of hundreds-of-dollars points - and
	// must never drop by the whole price.
	if after := w.Score(); after < before-5 {
		t.Fatalf("buying a van cost %d score points (%d -> %d); resale is not counted",
			before-after, before, after)
	}

	// Starter and granted cars are worth nothing, so the term cannot be farmed.
	free := 0
	for _, c := range w.Cars {
		if c.ID != car.ID {
			free += w.CarSaleValue(c)
		}
	}
	if free != 0 {
		t.Fatalf("authored cars are worth %d, want 0", free)
	}
}

// The reliability term is on-time deliveries over every terminal outcome,
// rounded to whole percent, times ten.
func TestScoreRateRoundsToWholePercent(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.scoreRate(); got != 0 {
		t.Fatalf("no outcomes scores %d, want 0", got)
	}
	w.Ledger.Deliveries = 70
	w.Ledger.LateDeliveries = 20
	w.Ledger.ExpiredOrders = 10
	if got, want := w.scoreRate(), 700; got != want {
		t.Fatalf("70%% on time scores %d, want %d", got, want)
	}
	w.Ledger.DeclinedOrders = 100
	if got := w.scoreRate(); got != 350 {
		t.Fatalf("declined orders omitted from reliability: score = %d, want 350", got)
	}
	w.Ledger.DeclinedOrders = 0
	// 2/3 = 66.67% rounds to 67, not 66: the rate is rounded before it is
	// multiplied, so a run at 66.6% and a run at 67.4% both score 670.
	w.Ledger.Deliveries, w.Ledger.LateDeliveries, w.Ledger.ExpiredOrders = 2, 1, 0
	if got, want := w.scoreRate(), 670; got != want {
		t.Fatalf("2/3 on time scores %d, want %d", got, want)
	}
	// Only expiries: the rate is 0, not negative and not NaN.
	w.Ledger.Deliveries, w.Ledger.LateDeliveries, w.Ledger.ExpiredOrders = 0, 0, 5
	if got := w.scoreRate(); got != 0 {
		t.Fatalf("all expired scores %d, want 0", got)
	}
}

// Score is monotone in each term, which is the only thing a player can rely on
// when choosing between them.
func TestScoreIsMonotoneInTierCashAndRate(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	base := func() *World {
		w, err := NewWorldSeeded(city, cfg, 1)
		if err != nil {
			t.Fatal(err)
		}
		w.Ledger.Money = 10000
		w.Ledger.Deliveries, w.Ledger.LateDeliveries = 90, 10
		return w
	}

	w := base()
	s0 := w.Score()
	w.Ledger.Money += 1000
	if s1 := w.Score(); s1 <= s0 {
		t.Fatalf("more cash did not raise the score: %d -> %d", s0, s1)
	}

	w = base()
	s0 = w.Score()
	// Late deliveries stay put and on-time ones grow, which is the only way the
	// rate can actually improve: adding to both sides leaves the ratio alone.
	w.Ledger.Deliveries += 100
	if s1 := w.Score(); s1 <= s0 {
		t.Fatalf("better reliability did not raise the score: %d -> %d", s0, s1)
	}

	w = base()
	s0 = w.Score()
	w.TierLog = make([]TierApplied, 2) // tier 1
	if s1 := w.Score(); s1 <= s0+900 {
		t.Fatalf("a tier did not raise the score by at least a thousand: %d -> %d", s0, s1)
	}
}

// EndRun freezes the score: the run reports the number it ended with, and a
// later change to the ledger does not move it.
func TestEndRunFreezesTheFinalScore(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 20000
	w.Ledger.Deliveries, w.Ledger.LateDeliveries = 40, 0
	live := w.Score()
	if w.FinalScore != 0 {
		t.Fatalf("FinalScore before EndRun = %d, want 0", w.FinalScore)
	}
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	if w.FinalScore != live {
		t.Fatalf("FinalScore = %d, live was %d", w.FinalScore, live)
	}
	if got := w.Score(); got != live {
		t.Fatalf("Score after EndRun = %d, want frozen %d", got, live)
	}
	w.Ledger.Money += 100000
	if got := w.Score(); got != live {
		t.Fatalf("score moved after the run ended: %d -> %d", live, got)
	}
}

// A finished save round-trips its FinalScore, and one written before the field
// existed is backfilled from the restored fleet and ledger.
func TestFinalScoreRoundTripsAndBackfills(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 30000
	w.Ledger.Deliveries, w.Ledger.LateDeliveries = 60, 4
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	want := w.FinalScore
	if want == 0 {
		t.Fatal("final score is 0; the formula is not reached")
	}

	blob, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(blob, &saved); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewWorldRestore(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if fresh.FinalScore != want || fresh.Score() != want {
		t.Fatalf("restored FinalScore = %d / %d, want %d", fresh.FinalScore, fresh.Score(), want)
	}

	// A pre-score save: the run state is there but the field is missing.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(blob, &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw, "final_score")
	old, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var legacy SavedState
	if err := json.Unmarshal(old, &legacy); err != nil {
		t.Fatal(err)
	}
	fresh, err = NewWorldRestore(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.ImportState(legacy); err != nil {
		t.Fatal(err)
	}
	if fresh.FinalScore != want {
		t.Fatalf("backfilled FinalScore = %d, want %d", fresh.FinalScore, want)
	}
}
