package main

import (
	"fmt"
	"strings"
)

// tier.go is everything the player knows about the city's progression ladder.
//
// Tiers are not bought: the city applies the next one itself, for free, the
// first tick its requirements are met. So there is no "should I buy it now?"
// decision left to make — the only thing worth knowing is how close the next
// tier is, because reaching it raises demand, deadlines and costs.

// nextTierSummary describes the next tier in one clause, for the log and the
// state text.
func nextTierSummary(s *Snapshot) string {
	t := s.NextTier()
	if t == nil {
		return "top of the ladder, nothing left to open"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%q", t.Title)
	switch {
	case t.Eligible:
		b.WriteString(", requirements met — it opens next tick")
	case len(t.Unmet) > 0:
		fmt.Fprintf(&b, ", not yet available (%s)", strings.Join(t.Unmet, "; "))
	}
	return b.String()
}

// tierNote describes the next tier in the state text.
func tierNote(s *Snapshot) string {
	t := s.NextTier()
	if t == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Next tier: %s.\n", nextTierSummary(s))
	if t.Description != "" {
		fmt.Fprintf(&b, "  It adds: %s\n", t.Description)
	}
	if t.Eligible {
		b.WriteString("  It applies on its own next tick; no purchase is needed.\n")
	}
	return b.String()
}
