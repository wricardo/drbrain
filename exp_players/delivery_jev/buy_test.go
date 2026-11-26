package main

import "testing"

// The player answers to Jev, not the other way round: a purchase Jev ordered is
// refused only when the game itself would refuse it — unknown or locked class,
// or cash below the price. Capacity arithmetic is a fact for the question, not
// a veto (tmp/jev-run.log showed a confident truck refused by a planner rule
// while the queue was served by the fleet, which is exactly what this contract
// removes).

func TestBuyAllowedWhenAffordableAndUnlocked(t *testing.T) {
	s := &Snapshot{
		Tick:       100,
		Ledger:     Ledger{Money: 5000},
		CarClasses: []Class{{ClassName: "truck", Price: 2100, Capacity: 40, MaxBattery: 96, Unlocked: true}},
		Cars:       []Car{{ID: "car_1", ClassName: "van", FreeBoxes: 24}},
	}
	d := &Decision{Stance: "serve", BuyClass: "truck"}
	// Nothing is blocked here; Jev still ordered the truck, so it is bought.
	if reason, ok := buyAllowed(s, d); !ok {
		t.Fatalf("refused an affordable truck: %s", reason)
	}
}

func TestBuyRefusedWhenCashDoesNotCoverThePrice(t *testing.T) {
	s := &Snapshot{
		Tick:       100,
		Ledger:     Ledger{Money: 599},
		CarClasses: []Class{{ClassName: "van", Price: 600, Capacity: 24, MaxBattery: 72, Unlocked: true}},
	}
	d := &Decision{Stance: "expand", BuyClass: "van"}
	reason, ok := buyAllowed(s, d)
	if ok {
		t.Fatal("bought a van with $599")
	}
	if reason == "" {
		t.Fatal("refusal must explain itself to the log")
	}
	// Exactly the price is enough: the reserve is Jev's judgement, not a rule.
	s.Ledger.Money = 600
	if reason, ok := buyAllowed(s, d); !ok {
		t.Fatalf("refused a van at exactly its price: %s", reason)
	}
}

func TestBuyRefusedForLockedOrUnknownClass(t *testing.T) {
	s := &Snapshot{
		Ledger:     Ledger{Money: 9000},
		CarClasses: []Class{{ClassName: "truck", Price: 2100, Unlocked: false}},
	}
	if _, ok := buyAllowed(s, &Decision{BuyClass: "truck"}); ok {
		t.Fatal("bought a locked class")
	}
	if _, ok := buyAllowed(s, &Decision{BuyClass: "spaceship"}); ok {
		t.Fatal("bought an unknown class")
	}
}

// TestCommittedCarsAreNotIdleCapacity pins the counting rule: a car carrying
// cargo or driving a queued route must not contribute free boxes, because its
// space is already promised. Those counts feed the state text Jev reads.
func TestCommittedCarsAreNotIdleCapacity(t *testing.T) {
	queued := []string{"EAST"}
	s := &Snapshot{
		Tick: 10,
		Cars: []Car{
			{ID: "car_1", ClassName: "van", FreeBoxes: 24},                      // idle
			{ID: "car_2", ClassName: "van", FreeBoxes: 24, QueuedMoves: queued}, // en route
			{ID: "car_3", ClassName: "van", FreeBoxes: 10, Load: 14},            // carrying
		},
		OpenOrders: []Order{
			{ID: "ord_1", State: "ASSIGNED", AssignedCar: "car_3", Quantity: 14, PayMultiplier: 1},
		},
	}
	an := analyze(s)
	if an.IdleCars != 1 {
		t.Fatalf("idle cars = %d, want 1", an.IdleCars)
	}
	if an.IdleBoxes != 24 {
		t.Fatalf("idle boxes = %d, want 24 (only the free car)", an.IdleBoxes)
	}
	if an.CommittedCars != 2 {
		t.Fatalf("committed cars = %d, want 2", an.CommittedCars)
	}
}

// TestSellQuestionOnlyAskedAboveTarget pins the gate: run 5 produced 170 sell
// answers that execution dropped, because the question was asked while Jev's own
// fleet target said "keep". A sale is now only offered when the last target put
// the fleet above it.
func TestSellQuestionOnlyAskedAboveTarget(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0), scooter("car_b", 6)}, nil)
	for _, tc := range []struct {
		target int
		want   bool
	}{
		{0, false}, // no target answered yet
		{2, false}, // target == fleet: holding
		{3, false}, // target above fleet: buying, not selling
		{1, true},  // target below fleet: one sale expected
	} {
		f := newFleetLedger()
		f.setTarget(tc.target)
		qs, _ := questions(s, analyze(s), 10, f)
		if _, got := qs["sell_car"]; got != tc.want {
			t.Fatalf("target %d, fleet %d: sell_car asked = %v, want %v",
				tc.target, len(s.Cars), got, tc.want)
		}
	}
}

// TestFleetTargetStopsChurn pins the hysteresis: Jev's fleet target is read in
// the same request as its buy and sell answers, and only a trade that moves the
// fleet toward that size is executed. Run 4 bought 24 cars and sold 24 while
// cash climbed to $107k — a buy on one cycle and the matching sale a few ticks
// later, each pair losing 30% of the price.
func TestFleetTargetStopsChurn(t *testing.T) {
	// keep: neither direction trades.
	if ok, why := tradeAgainstTarget("sell", 4, 4); ok || why == "" {
		t.Fatalf("sale landed while holding the fleet size: ok=%v why=%q", ok, why)
	}
	if ok, why := tradeAgainstTarget("buy", 4, 4); ok || why == "" {
		t.Fatalf("purchase landed while holding the fleet size: ok=%v why=%q", ok, why)
	}
	// Growing: a buy lands, the matching sale does not.
	if ok, _ := tradeAgainstTarget("buy", 4, 5); !ok {
		t.Fatal("buy refused while the target is above the fleet")
	}
	if ok, _ := tradeAgainstTarget("sell", 4, 5); ok {
		t.Fatal("sell landed while the target is above the fleet")
	}
	// Shrinking: the mirror.
	if ok, _ := tradeAgainstTarget("sell", 5, 3); !ok {
		t.Fatal("sell refused while the target is below the fleet")
	}
	if ok, _ := tradeAgainstTarget("buy", 5, 3); ok {
		t.Fatal("buy landed while the target is below the fleet")
	}
	// A failed Jev call leaves the target unset: no trades on stale answers.
	if ok, _ := tradeAgainstTarget("buy", 4, 0); ok {
		t.Fatal("buy landed without a fleet target")
	}
}
