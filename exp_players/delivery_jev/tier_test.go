package main

import (
	"strings"
	"testing"
)

func ladder(applied int, next Tier) *Snapshot {
	s := &Snapshot{Tick: 1000, Tier: applied - 1, Ledger: Ledger{Money: 1000}}
	for i := 0; i < applied; i++ {
		t := Tier{ID: "t", Index: i, Applied: true}
		if i == 0 {
			t.Unlocks = []string{mechChargingPurchase}
		}
		s.Tiers = append(s.Tiers, t)
	}
	next.Index = applied
	s.Tiers = append(s.Tiers, next)
	return s
}

// A city without a ladder keeps charger purchases and nothing newer; a city
// with one unlocks only what an applied tier lists.
func TestUnlockedFollowsAppliedTiers(t *testing.T) {
	if !(&Snapshot{}).Unlocked(mechChargingPurchase) || (&Snapshot{}).Unlocked("other") {
		t.Fatal("legacy city must keep charger purchases only")
	}
	s := ladder(1, Tier{Unlocks: []string{"other"}})
	if !s.Unlocked(mechChargingPurchase) {
		t.Fatal("tier 0 unlocks charger purchases")
	}
	if s.Unlocked("other") {
		t.Fatal("an unapplied tier unlocked a mechanic")
	}
	s.Tiers[1].Applied = true
	if !s.Unlocked("other") {
		t.Fatal("applied tier did not unlock its mechanic")
	}
	locked := &Snapshot{Tiers: []Tier{{Applied: true}}}
	if locked.Unlocked(mechChargingPurchase) {
		t.Fatal("ladder that never lists the mechanic still unlocked it")
	}
}

func TestTierAllowed(t *testing.T) {
	cases := []struct {
		name   string
		next   Tier
		money  float64
		stance string
		ok     bool
		why    string
	}{
		{"not eligible", Tier{Unmet: []string{"needs tick 1500 (now 1000)"}}, 5000, "expand", false, "needs tick"},
		{"free tier needs no cash", Tier{Eligible: true}, 0, "serve", true, ""},
		{"cash short of licence", Tier{Eligible: true, LicensePrice: 800}, 900, "serve", false, "cash"},
		{"licence plus serve reserve", Tier{Eligible: true, LicensePrice: 800}, 1000, "serve", true, ""},
		{"conserve demands a bigger reserve", Tier{Eligible: true, LicensePrice: 800}, 1000, "conserve", false, "reserve"},
	}
	for _, c := range cases {
		s := ladder(1, c.next)
		s.Ledger.Money = c.money
		why, ok := tierAllowed(s, c.stance)
		if ok != c.ok || (!ok && !strings.Contains(why, c.why)) {
			t.Errorf("%s: allowed=%v why=%q, want allowed=%v containing %q", c.name, ok, why, c.ok, c.why)
		}
	}
	top := ladder(1, Tier{})
	top.Tiers[1].Applied = true
	if _, ok := tierAllowed(top, "expand"); ok {
		t.Error("tier bought past the top of the ladder")
	}
}

// The council forcing a tier at a fee no lower than the licence makes buying
// first weakly better; a cheaper forced fee makes waiting the better deal.
func TestCouncilImminent(t *testing.T) {
	old := tierFeeShare
	defer func() { tierFeeShare = old }()
	due := 1004
	s := ladder(1, Tier{ID: "next", Eligible: true, LicensePrice: 500, CouncilDueTick: &due})

	tierFeeShare = map[string]float64{"next": 1.5}
	if !councilImminent(s, 10) {
		t.Error("forced fee above licence and due this chunk should buy first")
	}
	if councilImminent(s, 3) {
		t.Error("council due after this chunk is not imminent")
	}
	tierFeeShare = map[string]float64{"next": 0.5}
	if councilImminent(s, 10) {
		t.Error("a cheaper forced fee should be waited for")
	}
	tierFeeShare = map[string]float64{}
	if councilImminent(s, 10) {
		t.Error("unknown fee must not trigger a purchase")
	}
}

// The live infrastructure catalogue is authoritative, not an inferred tier gate.
func TestNoChargerSpotsWhileLocked(t *testing.T) {
	s := &Snapshot{Ledger: Ledger{Money: 10000}, Tiers: []Tier{{Applied: true, Unlocks: []string{mechChargingPurchase}}},
		Infrastructure: &Infrastructure{Enabled: true}}
	if got := chargerSpots(s, nil); got != nil {
		t.Fatalf("offered %d charger spots while locked", len(got))
	}
}

func TestStateTextShowsNextTier(t *testing.T) {
	old := tierFeeShare
	defer func() { tierFeeShare = old }()
	tierFeeShare = map[string]float64{"harbour": 2}
	due := 1040
	s := ladder(1, Tier{ID: "harbour", Title: "Harbour Gate", Description: "opens the harbour", Eligible: true,
		LicensePrice: 300, CouncilDueTick: &due, Unlocks: []string{"x"}})
	got := tierState(s)
	for _, want := range []string{"Harbour Gate", "licence $300", "40 ticks", "$600", "opens the harbour"} {
		if !strings.Contains(got, want) {
			t.Errorf("state text missing %q:\n%s", want, got)
		}
	}
}
