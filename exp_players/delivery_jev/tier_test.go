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

func TestNextTierSummaryDescribesRequirements(t *testing.T) {
	s := ladder(1, Tier{Title: "Harbour Gate", Unmet: []string{"needs tick 1500 (now 1000)"}})
	if got := nextTierSummary(s); !strings.Contains(got, "Harbour Gate") || !strings.Contains(got, "not yet available") {
		t.Fatalf("summary = %q, want the title and the unmet requirement", got)
	}
	s.Tiers[1].Eligible = true
	s.Tiers[1].Unmet = nil
	if got := nextTierSummary(s); !strings.Contains(got, "opens next tick") {
		t.Fatalf("summary = %q, want it to say the tier opens itself", got)
	}
	top := ladder(1, Tier{})
	top.Tiers[1].Applied = true
	if got := nextTierSummary(top); !strings.Contains(got, "top of the ladder") {
		t.Fatalf("summary = %q, want the top-of-ladder text", got)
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
	s := ladder(1, Tier{ID: "harbour", Title: "Harbour Gate", Description: "opens the harbour",
		Eligible: true, Unlocks: []string{"x"}})
	got := tierNote(s)
	for _, want := range []string{"Harbour Gate", "opens next tick", "opens the harbour", "no purchase is needed"} {
		if !strings.Contains(got, want) {
			t.Errorf("state text missing %q:\n%s", want, got)
		}
	}
}
