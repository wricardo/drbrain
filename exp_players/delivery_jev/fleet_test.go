package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewCarsDetectsPurchase(t *testing.T) {
	before := &Snapshot{Cars: []Car{{ID: "car_1"}}}
	after := &Snapshot{Cars: []Car{{ID: "car_1"}, {ID: "car_9", ClassName: "van"}}}
	added := newCars(before, after)
	if len(added) != 1 || added[0].ID != "car_9" {
		t.Fatalf("added = %v", added)
	}
	if len(newCars(after, after)) != 0 {
		t.Fatal("no purchase should report nothing")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestEconomyPromptUsesQuotesAndHandlesDisabledEconomy(t *testing.T) {
	var b strings.Builder
	writeEconomy(&b, nil)
	if !strings.Contains(b.String(), "Economy inactive") || strings.Contains(b.String(), "estimated daily") {
		t.Fatal(b.String())
	}
	b.Reset()
	runway := 2.5
	writeEconomy(&b, &Economy{DailyCostEstimate: 12, MonthlyCostEstimate: 360, RunwayMonths: &runway, NextBillingTick: 40,
		CarCosts: []CarCost{{CarID: "car_a", WagePerDay: 8, MaintenancePerDay: 4, Odometer: 99, SaleValue: 123}}})
	for _, want := range []string{"daily $12", "monthly $360", "tick 40", "2.50 months", "car_a", "odometer 99", "quoted sale $123"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %q: %s", want, b.String())
		}
	}
}

func TestCurrentSnapshotQueryContract(t *testing.T) {
	for _, field := range []string{"kind", "readyTick", "creditLimit", "interestDueEstimate", "bankruptcyRisk", "score", "mode", "licenses", "finalScore", "stops { x y }", "autoRun", "pressure"} {
		if !strings.Contains(sessionFields, field) {
			t.Errorf("snapshot selection missing %s", field)
		}
	}
	var s Snapshot
	if err := json.Unmarshal([]byte(`{"mode":"RELAXED","score":12,"finalScore":null,"creditLimit":400,"interestDueEstimate":0,"bankruptcyRisk":false,"licenses":["ROUTE_PLANNER"],"cars":[{"autoRun":true,"stops":[{"x":4,"y":2}]}],"openOrders":[{"kind":"BULK","quantity":17,"readyTick":88}]}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.FinalScore != nil || s.Mode != "RELAXED" || s.CreditLimit != 400 || s.Score != 12 || len(s.Licenses) != 1 || !s.Cars[0].AutoRun || s.Cars[0].Stops[0].X != 4 || s.OpenOrders[0].Kind != "BULK" || s.OpenOrders[0].ReadyTick != 88 {
		t.Fatalf("snapshot = %+v", s)
	}
	if err := json.Unmarshal([]byte(`{"finalScore":0}`), &s); err != nil {
		t.Fatal(err)
	}
	if s.FinalScore == nil || *s.FinalScore != 0 {
		t.Fatal("final zero score was lost")
	}
}

func TestKindRulesUsePressureSizesAndOptionalBlocks(t *testing.T) {
	var r MechanicRules
	if err := json.Unmarshal([]byte(`{"order_kinds":{"bulk":{"weight":{"base":1,"min":1,"max":1},"min_size":3,"max_size":17,"size_by_p":{"base":3,"per_p":2,"min":3,"max":17},"deadline_mult":1.5,"pay_mult":2}},"credit":{"credit_base":400,"credit_per_tier":50,"interest_rate":0.03},"automation":{"route_planner_price":99,"route_planner_per_day":7},"procedural":{"chunk_size":12}}`), &r); err != nil {
		t.Fatal(err)
	}
	s := &Snapshot{Pressure: 2, Mode: "STANDARD", CreditLimit: 500, InterestDueEstimate: 3, BankruptcyRisk: true}
	var b strings.Builder
	writeMechanics(&b, s, &r)
	for _, want := range []string{"quantity 3..7", "deadline x1.5", "pay x2", "credit limit $500", "interest due estimate $3", "bankruptcy risk true", "ROUTE_PLANNER (drive-to) $99 once + $7 per billing day", "generated districts"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q: %s", want, b.String())
		}
	}
	b.Reset()
	writeMechanics(&b, s, nil)
	if !strings.Contains(b.String(), "unknown") || strings.Contains(b.String(), "config (") {
		t.Fatal(b.String())
	}
}

// Engine-driven cars are a decision: planMoves must leave auto-run and
// drive-to cars alone, and only the auto_run answer takes control back.
func TestPlanMovesLeavesEngineDrivenCarsAlone(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		t.Errorf("unexpected mutation: %s", req.URL.Path)
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer srv.Close()
	auto := scooter("car_a", 0)
	auto.AutoRun, auto.QueuedMoves = true, []string{"EAST", "EAST", "EAST"}
	stopped := scooter("car_b", 4)
	stopped.QueuedMoves = []string{"EAST", "EAST", "EAST"}
	stopped.Stops = []Point{{X: 7, Y: 0}}
	s := corridor([]Car{auto, stopped}, nil)
	_, _ = planMoves(context.Background(), NewClient(srv.URL, "s", "t"), s, newGrid(s), nil, &ExecResult{})
	if calls != 0 {
		t.Fatalf("planMoves touched engine-driven cars %d times", calls)
	}
}

func TestBuyAllowedUsesCreditAwareServerQuote(t *testing.T) {
	s := &Snapshot{CreditLimit: 500, Ledger: Ledger{Money: -20}, CarClasses: []Class{{ClassName: "scooter", Price: 250, Unlocked: true, Affordable: true}}}
	if why, ok := buyAllowed(s, "scooter"); !ok {
		t.Fatalf("server-affordable credit purchase refused: %s", why)
	}
	s.CarClasses[0].Affordable = false
	if _, ok := buyAllowed(s, "scooter"); ok {
		t.Fatal("unaffordable purchase allowed")
	}
}
