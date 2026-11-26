package main

import (
	"fmt"
	"math"
	"strings"
)

// tier.go is everything the player knows about the city's progression ladder:
// what the next tier costs and requires, when the council would force it, and
// when Jev's answer to "buy it now?" may stand.
//
// A tier is pulled by buying its licence (deliveryBuyTier) once eligible, or
// pushed by the council after council_grace_ticks at a fee. Either way it opens
// districts and customers and raises the pacing tables, so the question is not
// whether to climb but whether the fleet is ready for the harder city.

// tierFeeShare maps tier id to the council's fee as a share of the licence
// price, read from the city config. Empty when the config is unavailable.
var tierFeeShare = map[string]float64{}

// forcedFee is what the council would charge to apply t, and whether the
// config said so. It mirrors the engine's round(license_price x share).
func forcedFee(t *Tier) (int, bool) {
	share, ok := tierFeeShare[t.ID]
	if !ok {
		return 0, false
	}
	return int(math.Round(float64(t.LicensePrice) * share)), true
}

// councilTicksLeft is the ticks until the council applies the tier anyway, or
// -1 when no council clock is running.
func councilTicksLeft(s *Snapshot, t *Tier) int {
	if t == nil || t.CouncilDueTick == nil {
		return -1
	}
	return max(0, *t.CouncilDueTick-s.Tick)
}

// nextTierSummary describes the next tier in one clause, for the log and the
// state text.
func nextTierSummary(s *Snapshot) string {
	t := s.NextTier()
	if t == nil {
		return "top of the ladder, nothing left to buy"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%q licence $%d", t.Title, t.LicensePrice)
	switch {
	case t.Eligible:
		b.WriteString(", requirements met")
	case len(t.Unmet) > 0:
		fmt.Fprintf(&b, ", not yet available (%s)", strings.Join(t.Unmet, "; "))
	}
	if left := councilTicksLeft(s, t); left >= 0 {
		fmt.Fprintf(&b, ", council applies it in %d ticks", left)
		if fee, ok := forcedFee(t); ok {
			fmt.Fprintf(&b, " for $%d", fee)
		}
	}
	if len(t.Unlocks) > 0 {
		fmt.Fprintf(&b, ", unlocks %s", strings.Join(t.Unlocks, ", "))
	}
	return b.String()
}

// tierState renders the ladder for the state text Jev classifies.
func tierState(s *Snapshot) string {
	if len(s.Tiers) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "City tier: %d of %d applied. Each tier opens districts, customers and kitchens and raises demand, rewards and deadline pressure, so the city gets harder as it climbs.\n",
		s.Tier, len(s.Tiers)-1)
	t := s.NextTier()
	if t == nil {
		b.WriteString("Next tier: none currently reported; procedural growth depends on config and unlocks.\n")
	} else {
		fmt.Fprintf(&b, "Next tier: %s.\n", nextTierSummary(s))
		if t.Description != "" {
			fmt.Fprintf(&b, "  It adds: %s\n", t.Description)
		}
		if t.Eligible && t.LicensePrice > 0 {
			fmt.Fprintf(&b, "  Cash $%.0f against licence $%d.\n", s.Ledger.Money, t.LicensePrice)
		}
	}
	if !infrastructureAllows(s, "CHARGER") {
		b.WriteString("Standalone CHARGER builds are not currently offered by the infrastructure catalogue.\n")
	}
	return b.String()
}

// tierReserve is the cash that must remain after paying a licence, by stance.
// It is larger than a vehicle's reserve: a harder city needs working capital.
func tierReserve(stance string) float64 {
	switch stance {
	case "expand":
		return 100
	case "conserve":
		return 400
	case "recover":
		return 800
	}
	return 200
}

// tierAllowed is the safety net under the buy-tier answer: the next tier must
// be eligible and the licence plus a stance reserve must be on hand. Free tiers
// skip the reserve, as buying one spends nothing.
func tierAllowed(s *Snapshot, stance string) (string, bool) {
	t := s.NextTier()
	switch {
	case t == nil:
		return "no further tier", false
	case !t.Eligible:
		return fmt.Sprintf("tier %q not available: %s", t.Title, strings.Join(t.Unmet, "; ")), false
	case t.LicensePrice == 0:
		return "", true
	}
	if need := float64(t.LicensePrice) + tierReserve(stance); s.Ledger.Money < need {
		return fmt.Sprintf("cash %.0f < licence %d + reserve %.0f", s.Ledger.Money, t.LicensePrice, tierReserve(stance)), false
	}
	return "", true
}

// councilImminent reports whether the council will apply the next tier within
// the coming chunk at a fee no lower than the licence. Then the tier is coming
// regardless and buying it first is never worse.
func councilImminent(s *Snapshot, nextTicks int) bool {
	t := s.NextTier()
	if t == nil || !t.Eligible {
		return false
	}
	left := councilTicksLeft(s, t)
	if left < 0 || left > nextTicks {
		return false
	}
	fee, ok := forcedFee(t)
	return ok && t.LicensePrice <= fee
}

// tierQuestion is the typed question asked when the next tier can be bought.
func tierQuestion(s *Snapshot) (Noul, bool) {
	if _, ok := tierAllowed(s, "serve"); !ok {
		return Noul{}, false
	}
	t := s.NextTier()
	council := "The council has no clock running on it."
	if left := councilTicksLeft(s, t); left >= 0 {
		council = fmt.Sprintf("The council will apply it in %d ticks anyway", left)
		if fee, ok := forcedFee(t); ok {
			council += fmt.Sprintf(" for $%d", fee)
		}
		council += "."
	}
	return Noul{
		Instructions: fmt.Sprintf("Should the next tier (%s, licence $%d, cash $%.0f) be bought now? It opens new districts and raises demand and deadline pressure. %s Answer yes only when the fleet is comfortably clearing the queue: few or no recent expiries, idle cars or spare boxes, and cash left over for another vehicle. Answer no when orders are expiring because the fleet is short, since a harder city makes that worse.",
			t.Title, t.LicensePrice, s.Ledger.Money, council),
	}, true
}
