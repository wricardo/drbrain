package main

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// TestBotDecisionsAreExercised proves the reactive floor actually takes the
// decisions it has policies for, not merely that the city offers them.
//
// This is the test the ticket needed. A balance report showing "lease 0, gig 0,
// kitchens 0" is only a design finding if the bot *could* have taken those
// decisions; twice while building these policies the counters stayed at zero
// because of a harness bug — a policy that returned before its lease branch, and
// an idle check that read the odometer before the tick so every car looked
// permanently busy. Both looked exactly like "the mechanic is unused".
//
// The lease is checked through the policy entry point rather than by running the
// game to the point where cash is short: whether a given run leases depends on
// how fast it earns, which is a balance question, not a wiring one. The policy
// itself is exercised on a world where buying is out of reach.
func TestBotDecisionsAreExercised(t *testing.T) {
	city, cfg, err := engine.CityFromFile("../../maps/sandbox.json")
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 3)
	if err != nil {
		t.Fatal(err)
	}
	m := newBotMemory()
	var gigTicks, businessTicks, insuredTicks int
	for range 4000 {
		if w.RunOver {
			break
		}
		m.botDecisions(w)
		if w.Insured {
			insuredTicks++
		}
		for _, c := range w.Cars {
			if c.Gig {
				gigTicks++
			}
		}
		if len(w.Businesses) > 0 {
			businessTicks++
		}
		botStep(w)
		w.Advance()
		m.observe(w)
	}
	if gigTicks == 0 {
		t.Error("the floor never put a car on a gig driver")
	}
	if businessTicks == 0 {
		t.Error("the floor never owned a kitchen")
	}
	if insuredTicks == 0 {
		t.Error("the floor never bought insurance")
	}
	t.Logf("gigTicks=%d businessTicks=%d insuredTicks=%d", gigTicks, businessTicks, insuredTicks)
}

// TestGigPolicyTracksMovement pins the odometer comparison the idle policy
// depends on: a car that moves is working, a car that sits is idle. Reading the
// odometer before the tick compared it with itself and made every car forever
// busy, which silently disabled the policy.
func TestGigPolicyTracksMovement(t *testing.T) {
	city, cfg, err := engine.CityFromFile("../../maps/sandbox.json")
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 3)
	if err != nil {
		t.Fatal(err)
	}
	m := newBotMemory()
	m.observe(w) // first sight: everything idle from now
	start := m.lastWork[w.Cars[0].ID]

	w.Tick++
	m.observe(w)
	if m.lastWork[w.Cars[0].ID] != start {
		t.Fatal("a car that did not move was recorded as working")
	}
}
