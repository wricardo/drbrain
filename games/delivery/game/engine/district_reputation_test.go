package engine

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
)

func districtWorld(t *testing.T) *World {
	t.Helper()
	cfg := tierCityConfig(nil)
	cfg.Reputation = &ReputationConfig{
		Window: 2, GlobalWindow: 3, InitialRate: 0.9, PayFloor: 0.4,
		Scores: ReputationScores{OnTime: 1, Late: 0.5, Declined: 0.5},
	}
	cfg.Districts = map[string]DistrictConfig{"west": {Rects: [][4]int{{1, 1, 3, 4}}}}
	cfg.Tiers = []TierConfig{FreeStartTier(cfg)}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	cu := w.City.Customers[0]
	cu.ID, cu.Pos = "outside", Position{5, 3}
	w.City.Customers = append(w.City.Customers, cu)
	w.rebuildCustomerDistricts()
	return w
}

func TestOutcomeWindowDropsOldestAndResizes(t *testing.T) {
	var r OutcomeWindow
	for range 3 {
		r.add(1, 3)
	}
	for i := range 3 {
		r.add(0, 3)
		if want := float64(2-i) / 3; math.Abs(r.rate(.9)-want) > 1e-9 {
			t.Fatalf("ring rate = %g, want %g", r.rate(.9), want)
		}
	}
	r.add(1, 5)
	r.add(1, 5)
	if r.rate(.9) != .4 {
		t.Fatalf("expanded ring rate = %g", r.rate(.9))
	}
	r.add(.5, 2)
	if r.rate(.9) != .75 {
		t.Fatalf("shrunk ring rate=%g, want.75", r.rate(.9))
	}
}

func TestDistrictAndGlobalRatesUseIndependentWindows(t *testing.T) {
	w := districtWorld(t)
	if w.CustomerDistrict("c1") != "west" || w.CustomerDistrict("outside") != "core" {
		t.Fatal("incorrect district mapping")
	}
	if got := w.DistrictPayMultiplier("c1"); math.Abs(got-.94) > 1e-9 {
		t.Fatalf("initial multiplier=%g", got)
	}
	for _, tt := range []struct {
		id     string
		out    Outcome
		global float64
	}{
		{"c1", OutcomeOnTime, 5}, {"outside", OutcomeExpired, 2.5}, {"c1", OutcomeDeclined, 2.5}, {"outside", OutcomeOnTime, 2.5},
	} {
		w.recordOutcome(&Order{ID: tt.id, CustomerID: tt.id, Item: "pizza"}, tt.out)
		if math.Abs(w.Ledger.Reputation-tt.global) > 1e-9 {
			t.Fatalf("global reputation=%g,want%g", w.Ledger.Reputation, tt.global)
		}
	}
	if got := w.DistrictPayMultiplier("c1"); math.Abs(got-.85) > 1e-9 {
		t.Fatalf("west pay=%g,want.85", got)
	}
	if got := w.DistrictPayMultiplier("outside"); math.Abs(got-.7) > 1e-9 {
		t.Fatalf("core pay=%g,want.7", got)
	}
	var found bool
	for _, d := range w.Districts() {
		if d.Name == "west" {
			found = true
			if d.Outcomes != 2 || d.Rate != .75 || !reflect.DeepEqual(d.Customers, []string{"c1"}) {
				t.Fatalf("west view=%+v", d)
			}
		}
	}
	if !found {
		t.Fatal("district missing from view")
	}
}

func TestDistrictPayUsesPreOutcomeRate(t *testing.T) {
	w := districtWorld(t)
	w.recordOutcome(&Order{ID: "miss", CustomerID: "c1"}, OutcomeExpired)
	o := &Order{ID: "delivery", CustomerID: "c1", Item: "pizza", Reward: 100, DeadlineTick: 100, State: OrderPickedUp}
	w.completeOrder(w.Cars[0], o, w.City.Customers[0])
	if o.Paid != 40 {
		t.Fatalf("paid=%d,want40 from pre-outcome district rate", o.Paid)
	}
	if got := w.DistrictPayMultiplier("c1"); math.Abs(got-.7) > 1e-9 {
		t.Fatalf("post-delivery multiplier=%g", got)
	}
}

func TestDistrictCacheSortedOverlapAndTierRebuild(t *testing.T) {
	w := districtWorld(t)
	w.City.Districts["aaa"] = District{Rects: [][4]int{{1, 1, 3, 4}}}
	w.rebuildCustomerDistricts()
	if got := w.CustomerDistrict("c1"); got != "aaa" {
		t.Fatalf("overlap picked%q,wantaaa", got)
	}
	before := w.CustomerDistrict("c1")
	w.tiers = []TierConfig{{ID: "t0"}, {ID: "t1", Title: "Reveal", Effects: []TierEffect{{Type: EffectRevealDistrict, District: "west"}}}}
	w.TierLog = []TierApplied{{Index: 0}}
	if err := w.ApplyNextTierForTest(); err != nil {
		t.Fatal(err)
	}
	if w.CustomerDistrict("c1") != before {
		t.Fatal("revealing district remapped existing customer")
	}
}

func TestDistrictReputationSaveRoundTripAndIsolation(t *testing.T) {
	w := districtWorld(t)
	for _, out := range []Outcome{OutcomeExpired, OutcomeOnTime, OutcomeDeclined, OutcomeLate} {
		w.recordOutcome(&Order{CustomerID: "c1", Item: "pizza"}, out)
	}
	data, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	restored := districtWorld(t)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restored.Districts(), w.Districts()) {
		t.Fatalf("restored districts=%+v,want%+v", restored.Districts(), w.Districts())
	}
	got, err := json.Marshal(restored.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(got) {
		t.Fatalf("roundtrip differs:\n%s\n%s", data, got)
	}
	saved.GlobalWindow.Scores[0] = 99
	d := saved.DistrictWindows["west"]
	d.Scores[0] = 99
	if restored.globalWindow.Scores[0] == 99 || restored.districtWindows["west"].Scores[0] == 99 {
		t.Fatal("restored ring aliases save")
	}
}

func TestDistrictMechanicOffStillAggregatesGlobalOutcomes(t *testing.T) {
	w := orderWorld(t)
	w.recordOutcome(&Order{CustomerID: "c1"}, OutcomeExpired)
	if w.Ledger.Reputation != 0 || w.DistrictPayMultiplier("c1") != 1 {
		t.Fatal("disabled district mechanic changed pay or failed aggregate")
	}
	w.recordOutcome(&Order{CustomerID: "c1"}, OutcomeDeclined)
	if w.Ledger.Reputation != 1.25 {
		t.Fatalf("aggregate=%g,want1.25", w.Ledger.Reputation)
	}
	last := w.Ledger.ReputationEntries[len(w.Ledger.ReputationEntries)-1]
	if last.Reason != ReputationDeclined || last.Balance != 1.25 {
		t.Fatalf("decline reputation row=%+v", last)
	}
}
