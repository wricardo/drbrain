package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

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
	// Nothing is blocked here; Jev still ordered the truck, so it is bought.
	if reason, ok := buyAllowed(s, "truck"); !ok {
		t.Fatalf("refused an affordable truck: %s", reason)
	}
}

func TestBuyRefusedWhenCashDoesNotCoverThePrice(t *testing.T) {
	s := &Snapshot{
		Tick:       100,
		Ledger:     Ledger{Money: 599},
		CarClasses: []Class{{ClassName: "van", Price: 600, Capacity: 24, MaxBattery: 72, Unlocked: true}},
	}
	reason, ok := buyAllowed(s, "van")
	if ok {
		t.Fatal("bought a van with $599")
	}
	if reason == "" {
		t.Fatal("refusal must explain itself to the log")
	}
	// Exactly the price is enough: the reserve is Jev's judgement, not a rule.
	s.Ledger.Money = 600
	if reason, ok := buyAllowed(s, "van"); !ok {
		t.Fatalf("refused a van at exactly its price: %s", reason)
	}
}

func TestBuyRefusedForLockedOrUnknownClass(t *testing.T) {
	s := &Snapshot{
		Ledger:     Ledger{Money: 9000},
		CarClasses: []Class{{ClassName: "truck", Price: 2100, Unlocked: false}},
	}
	if _, ok := buyAllowed(s, "truck"); ok {
		t.Fatal("bought a locked class")
	}
	if _, ok := buyAllowed(s, "spaceship"); ok {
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

// Fleet quantity is one count decision per class: no separate buy/sell
// questions, and no cap on the count itself.
func TestFleetTargetQuestionReplacesBuyAndSell(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0), scooter("car_b", 6)}, nil)
	s.CarClasses = []Class{{ClassName: "scooter", Price: 250, Capacity: 4, MaxBattery: 48, Unlocked: true}}
	qs, _ := questions(s, analyze(s), 10, newFleetLedger())
	q, ok := qs["fleet_scooter"].(Choice)
	if !ok {
		t.Fatalf("fleet_scooter missing: %v", qs)
	}
	for _, want := range []string{"keep", "0", "3"} {
		if _, ok := q.Criteria[want]; !ok {
			t.Errorf("fleet_scooter option %q missing", want)
		}
	}
	for _, gone := range []string{"buy_class", "sell_car"} {
		if _, ok := qs[gone]; ok {
			t.Errorf("%q still asked after the quantity decision replaced it", gone)
		}
	}
}

// The harness trades only the difference toward the target: an unchanged count
// does nothing, a higher target buys, a lower target sells.
func TestFleetTargetTradesOnlyTheDifference(t *testing.T) {
	s := corridor([]Car{
		scooter("car_1", 0), scooter("car_2", 1), scooter("car_3", 2), scooter("car_4", 3),
	}, nil)
	s.CarClasses = []Class{{ClassName: "scooter", Price: 250, Capacity: 4, MaxBattery: 48, Unlocked: true, Affordable: true}}
	buys, sells := 0, 0
	// The fake engine applies each trade to its snapshot; otherwise the harness
	// would keep buying toward an unreachable target in one cycle.
	cur := *s
	cur.Cars = append([]Car(nil), s.Cars...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case contains(body.Query, "deliveryBuyCar("):
			buys++
			cur.Cars = append(cur.Cars, Car{ID: fmt.Sprintf("car_buy_%d", buys), ClassName: "scooter", Capacity: 4, FreeBoxes: 4})
			_, _ = w.Write([]byte(`{"data":{"deliveryBuyCar":{"tick":100}}}`))
		case contains(body.Query, "deliverySellCar("):
			sells++
			id, _ := body.Variables["c"].(string)
			kept := cur.Cars[:0]
			for _, c := range cur.Cars {
				if c.ID != id {
					kept = append(kept, c)
				}
			}
			cur.Cars = kept
			_, _ = w.Write([]byte(`{"data":{"deliverySellCar":{"tick":100}}}`))
		case contains(body.Query, "session(id:"):
			snap, _ := json.Marshal(&cur)
			_, _ = w.Write([]byte(`{"data":{"delivery":{"session":` + string(snap) + `}}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "session", "owner")

	if _, err := Execute(context.Background(), client, s, &Decision{FleetTargets: map[string]int{"scooter": 4}}, newFleetLedger(), 10); err != nil {
		t.Fatal(err)
	}
	if buys != 0 || sells != 0 {
		t.Fatalf("unchanged target traded: buys=%d sells=%d", buys, sells)
	}
	if _, err := Execute(context.Background(), client, s, &Decision{FleetTargets: map[string]int{"scooter": 5}}, newFleetLedger(), 10); err != nil {
		t.Fatal(err)
	}
	if buys != 1 || sells != 0 {
		t.Fatalf("growth target: buys=%d sells=%d, want 1/0", buys, sells)
	}
	if _, err := Execute(context.Background(), client, &cur, &Decision{FleetTargets: map[string]int{"scooter": 4}}, newFleetLedger(), 10); err != nil {
		t.Fatal(err)
	}
	if buys != 1 || sells != 1 {
		t.Fatalf("shrink target: buys=%d sells=%d, want 1/1", buys, sells)
	}
}
