package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Triage declines only work that expires before the next decision and that no
// car can serve: an unservable order with time left waits for a later car or a
// fleet purchase instead of pulling reputation down early.
func TestExecuteDeclinesOnlyExpiringUnservableOrders(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "ord_ok", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 100, PayMultiplier: 1},
		{ID: "ord_big", Quantity: 99, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 5, PayMultiplier: 1},
		{ID: "ord_far", Quantity: 99, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 100, PayMultiplier: 1},
	})
	snap, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var declined []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case contains(body.Query, "deliveryDeclineOrder("):
			declined = append(declined, fmt.Sprint(body.Variables["order"]))
			_, _ = w.Write([]byte(`{"data":{"deliveryDeclineOrder":{"tick":100}}}`))
		case contains(body.Query, "session(id:"):
			_, _ = w.Write([]byte(`{"data":{"delivery":{"session":` + string(snap) + `}}}`))
		case contains(body.Query, "deliveryMoveCar("), contains(body.Query, "deliveryClearMoves("):
			_, _ = w.Write([]byte(`{"data":{}}`))
		default:
			t.Errorf("unexpected request: %s", body.Query)
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer srv.Close()

	res, err := Execute(context.Background(), NewClient(srv.URL, "session", "owner"), s, &Decision{}, newFleetLedger(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(declined) != "[ord_big]" {
		t.Fatalf("declined=%v logs=%v", declined, res.Logs)
	}
}

// Contracts and win-backs are only asked when the turn has something to name,
// and every named id is described in its criteria.
func TestQuestionsOfferContractsAndWinBacks(t *testing.T) {
	old := winBackPrice
	winBackPrice = 150
	t.Cleanup(func() { winBackPrice = old })

	s := corridor([]Car{scooter("car_a", 0)}, nil)
	s.Tick = 100
	s.Ledger.Money = 900
	s.Offers = []Contract{
		{ID: "off_now", Kind: "district_volume", District: "core", Target: 5, MinOnTimeRate: 0.9, Bonus: 300, Penalty: 150, OfferUntilTick: 300, EndTick: 1000},
		{ID: "off_past", Kind: "district_volume", District: "core", Target: 5, OfferUntilTick: 50, EndTick: 1000},
	}
	s.Contracts = []Contract{{ID: "c_live", Kind: "zero_expiry", Bonus: 100, EndTick: 900}}
	s.Customers = []Point{{ID: "c1", Name: "C", Churned: true, ChurnedUntil: 400}}

	qs, _ := questions(s, analyze(s), 150, newFleetLedger())
	contract, ok := qs["contract"].(Choice)
	if !ok {
		t.Fatalf("no contract question: %v", qs)
	}
	if _, ok := contract.Criteria["off_now"]; !ok {
		t.Error("open offer missing from criteria")
	}
	if _, ok := contract.Criteria["off_past"]; ok {
		t.Error("expired offer offered")
	}
	wb, ok := qs["win_back"].(Choice)
	if !ok {
		t.Fatalf("no win_back question: %v", qs)
	}
	if _, ok := wb.Criteria["c1"]; !ok {
		t.Error("churned customer missing from criteria")
	}
	if _, ok := wb.Criteria["none"]; !ok {
		t.Error("win_back question has no none option")
	}

	s.Customers = nil
	s.Offers = nil
	qs, _ = questions(s, analyze(s), 150, newFleetLedger())
	if _, ok := qs["contract"]; ok {
		t.Error("contract question asked with no offers")
	}
	if _, ok := qs["win_back"]; ok {
		t.Error("win_back question asked with no churned customers")
	}
}

// Automation questions appear only when the tier unlocks the mechanic, the
// licence is buyable, and (for rules) both licences are owned. Cargo transfer
// and retirement are offered when their own preconditions hold.
func TestQuestionsOfferLicencesAutoRunTransferAndRetire(t *testing.T) {
	oldRules := cityRules
	cityRules = &MechanicRules{Automation: &AutomationRules{
		RoutePlannerPrice: 800, RoutePlannerPerDay: 8,
	}}
	t.Cleanup(func() { cityRules = oldRules })

	s := corridor([]Car{scooter("car_a", 0), scooter("car_b", 0)}, []Order{
		{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PICKED_UP", AssignedCar: "car_a", TicksLeft: 100, PayMultiplier: 1},
	})
	s.Tiers = []Tier{{ID: "t", Applied: true, Unlocks: []string{"route_planner", "transfer"}}}
	s.Ledger.Money, s.CreditLimit, s.BankruptcyRisk = 9000, 1000, true

	qs, _ := questions(s, analyze(s), 150, newFleetLedger())
	lic, ok := qs["buy_license"].(Choice)
	if !ok {
		t.Fatalf("no licence question: %v", qs)
	}
	if _, ok := lic.Criteria["ROUTE_PLANNER"]; !ok {
		t.Error("ROUTE_PLANNER missing from licence criteria")
	}
	// The autopilot requires the planner licence, and this player buys one
	// licence per cycle, so it is offered only once the planner is owned.
	if _, ok := lic.Criteria["AUTOPILOT"]; ok {
		t.Error("AUTOPILOT offered before the route planner is owned")
	}
	s.Licenses = []string{"ROUTE_PLANNER"}
	qs, _ = questions(s, analyze(s), 150, newFleetLedger())
	lic, ok = qs["buy_license"].(Choice)
	if !ok {
		t.Fatalf("no licence question after the planner: %v", qs)
	}
	if _, ok := lic.Criteria["AUTOPILOT"]; !ok {
		t.Error("AUTOPILOT missing once the route planner is owned")
	}
	// Assignment is manual now, so there is no dispatcher licence or policy.
	for _, k := range []string{"auto_run", "dispatcher_policy"} {
		if _, ok := qs[k]; ok {
			t.Errorf("%q asked before the licence is owned", k)
		}
	}
	if _, ok := lic.Criteria["DISPATCHER"]; ok {
		t.Error("retired DISPATCHER licence still offered")
	}
	if _, ok := qs["transfer"]; !ok {
		t.Error("transfer not offered with picked cargo and a second car on the depot")
	}
	if _, ok := qs["retire"]; !ok {
		t.Error("retire not offered while bankruptcy risk is flagged")
	}

	// The autopilot builds on the planner: the planner alone gives
	// repositioning, not auto-run; owning both gives auto-run.
	s.Licenses = []string{"ROUTE_PLANNER"}
	qs, _ = questions(s, analyze(s), 150, newFleetLedger())
	if _, ok := qs["auto_run"]; ok {
		t.Error("auto_run asked with only the route planner owned")
	}
	s.Licenses = []string{"ROUTE_PLANNER", "AUTOPILOT"}
	qs, _ = questions(s, analyze(s), 150, newFleetLedger())
	if _, ok := qs["auto_run"].(Choice); !ok {
		t.Error("auto_run missing with the autopilot owned")
	}
	if _, ok := qs["dispatcher_policy"]; ok {
		t.Error("dispatcher_policy asked after dispatch was retired")
	}
	run := qs["auto_run"].(Choice)
	for _, want := range []string{"keep", "none", "all", "car_a", "car_b"} {
		if _, ok := run.Criteria[want]; !ok {
			t.Errorf("auto_run option %q missing", want)
		}
	}
}
