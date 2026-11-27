package main

import (
	"fmt"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// runOracle drives the teleport oracle for n ticks and returns the world.
func runOracle(t *testing.T, ticks int, seed uint64) *engine.World {
	t.Helper()
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(c, cfg, seed)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)
	pl.tune.legSlack = 0
	ox := &oracle{pilot: pl, pending: map[string]engine.Position{}}
	for range ticks {
		ox.step()
		ox.after(w.Advance())
	}
	return w
}

// runPerfect drives the planning bot for n ticks and returns the world.
func runPerfect(t *testing.T, ticks int, seed uint64) *engine.World {
	t.Helper()
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(c, cfg, seed)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)
	for range ticks {
		pl.step()
		pl.after(w.Advance())
	}
	return w
}

// The entire claim of the oracle is that it is an upper bound for policies
// whose route lengths are the real ones: skipping contention cannot deliver
// fewer orders than paying for it. If this fails the driver is losing work
// somewhere the planner does not, and its numbers mean nothing.
func TestOracleDeliversAtLeastAsMuchAsPerfect(t *testing.T) {
	const ticks = 3000
	for _, seed := range []uint64{1, 99, 0x5eed5eed} {
		t.Run(fmt.Sprintf("seed_%#x", seed), func(t *testing.T) {
			perfect := runPerfect(t, ticks, seed)
			oracle := runOracle(t, ticks, seed)

			if oracle.Ledger.Deliveries < perfect.Ledger.Deliveries {
				t.Errorf("oracle delivered %d, perfect %d: the ceiling is below the policy it bounds",
					oracle.Ledger.Deliveries, perfect.Ledger.Deliveries)
			}
			if oracle.Ledger.ExpiredOrders > perfect.Ledger.ExpiredOrders {
				t.Errorf("oracle expired %d, perfect %d", oracle.Ledger.ExpiredOrders, perfect.Ledger.ExpiredOrders)
			}
			if oracle.Score() < perfect.Score() {
				t.Errorf("oracle scored %d, perfect %d", oracle.Score(), perfect.Score())
			}
		})
	}
}

// The teleport must not bypass the engine: every delivery is paid through
// completeOrder, so the cash ledger has a row per delivered order and the money
// earned matches the sum of those rows. A shortcut that moved a car onto a
// customer without a real step would deliver for free.
func TestOracleDeliveriesArePaidThroughTheLedger(t *testing.T) {
	w := runOracle(t, 1200, 1)
	l := w.Ledger
	if l.Deliveries == 0 {
		t.Fatal("no deliveries; the oracle is not driving")
	}

	paid, rows := 0, 0
	for _, e := range l.Cash {
		if e.Kind == engine.CashTip || e.Kind == engine.CashBatchBonus {
			// Customer tips and batch bonuses unlock with the tiers and are
			// lifetime earnings too, but ride on a delivery rather than being one.
			paid += e.Amount
			continue
		}
		if e.Kind != engine.CashDelivery && e.Kind != engine.CashLateDelivery {
			continue
		}
		rows++
		paid += e.Amount
		// A delivery row names the car that moved and the order it carried, so
		// a teleport that skipped the mover would leave OrderID empty.
		if e.OrderID == "" || e.CarID == "" {
			t.Fatalf("delivery row without order or car: %+v", e)
		}
	}
	if rows != l.Deliveries+l.LateDeliveries {
		t.Fatalf("%d delivery rows for %d deliveries (%d late)", rows, l.Deliveries, l.LateDeliveries)
	}
	if paid != l.MoneyEarned {
		t.Fatalf("delivery rows sum to %d, MoneyEarned is %d", paid, l.MoneyEarned)
	}
}

// A slip - a final step the engine refused because another car was physically
// in the way - must cost a tick, not the order: the work is still the car's and
// the run still finishes it. A handful in 3000 ticks is the expected rate; a
// large number would mean the oracle is not modelling something it thinks it is.
func TestOracleSlipsDoNotLoseOrders(t *testing.T) {
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(c, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)
	pl.tune.legSlack = 0
	ox := &oracle{pilot: pl, pending: map[string]engine.Position{}}
	for range 3000 {
		ox.step()
		ox.after(w.Advance())
	}
	if ox.slips > 50 {
		t.Errorf("%d slips in 3000 ticks: contention-free planning should rarely be refused", ox.slips)
	}
	if w.Ledger.ExpiredOrders > 2 {
		t.Errorf("%d expiries: a slipped step must be retried, not abandoned", w.Ledger.ExpiredOrders)
	}
	// Every spawned order ended in a terminal state or is still open: delivered,
	// expired, or declined (triage is part of the shipped game). The oracle does
	// not leave work stranded in a half-finished state.
	done := w.Ledger.Deliveries + w.Ledger.LateDeliveries
	declined, spoiled := w.Ledger.DeclinedOrders, w.Ledger.OrdersSpoiled
	if open := w.ActiveOrderCount(); w.Ledger.OrdersSpawned != done+w.Ledger.ExpiredOrders+declined+spoiled+open {
		t.Errorf("spawned %d, done %d, expired %d, declined %d, spoiled %d, open %d: orders vanished",
			w.Ledger.OrdersSpawned, done, w.Ledger.ExpiredOrders, declined, spoiled, open)
	}
}

// The oracle's argument parsing mirrors the other drivers: a typo must fail
// loudly rather than print a plausible-looking table.
func TestOracleRejectsBadArguments(t *testing.T) {
	city := cliCity(t)
	for _, args := range [][]string{
		{"-f", city, "-ticks", "0"},
		{"-f", city, "-every", "0", "-ticks", "5"},
		{"-f", city, "-ticks", "abc"},
		{"-f", city, "-nope"},
		{"-f", city, "-ticks", "5", "extra"},
	} {
		if got := cmdOracle(args); got != 2 {
			t.Errorf("cmdOracle(%v) = %d, want 2 (usage error)", args, got)
		}
	}
	if got := cmdOracle([]string{"-f", city, "-ticks", "3", "-every", "1", "-report", "none"}); got != 0 {
		t.Errorf("cmdOracle with valid arguments = %d, want 0", got)
	}
}
