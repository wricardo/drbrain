package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The sell question offers every car a sale could legally take, once it is
// asked at all: it only appears when Jev's last fleet target is below the
// current size (TestSellQuestionOnlyAskedAboveTarget). The planner's knowledge —
// age, idle time, and whether the rest of the fleet could still serve a pending
// order — is printed on the option; it never removes it.

func TestJustDeliveredCarIsOfferedWithIdleNote(t *testing.T) {
	s := &Snapshot{
		Tick: 1527,
		Cars: []Car{
			{ID: "car_9", ClassName: "van", Battery: 80, MaxBattery: 72},
			{ID: "car_10", ClassName: "van", Battery: 72, MaxBattery: 72},
		},
	}
	f := newFleetLedger()
	f.bought["car_9"] = 1000
	f.bought["car_10"] = 1497
	// car_9 was working right up to this tick; car_10 has been idle much longer.
	f.observe(&Snapshot{Tick: 1526, Cars: s.Cars[:1],
		OpenOrders: []Order{{ID: "ord_30", State: "ASSIGNED", AssignedCar: "car_9", PayMultiplier: 1}}})
	got := sellCriteria(s, f, analyze(s))
	entry, ok := got["car_9"]
	if !ok {
		t.Fatalf("car that delivered this tick not offered: %v", got)
	}
	if want := "idle 1 ticks"; !contains(entry, want) {
		t.Fatalf("entry %q missing %q", entry, want)
	}
	if want := "owned 527 ticks"; !contains(entry, want) {
		t.Fatalf("entry %q missing %q", entry, want)
	}
	// A car never seen busy in this run carries no idle figure at all.
	if entry := got["car_10"]; contains(entry, "idle") {
		t.Fatalf("unknown idle history invented: %q", entry)
	}
}

// TestSellCandidateCarriesTheHarmsWarning keeps the run-6 lesson visible to Jev
// without hiding the choice: selling car_35 would leave ord_9 unserved, and the
// option says so.
func TestSellCandidateCarriesTheHarmsWarning(t *testing.T) {
	s := &Snapshot{
		Tick: 5356,
		City: City{
			ID: "c", Width: 4, Height: 4,
			Rows:      []string{"....", ".kk.", ".cc.", "...."},
			Kitchens:  []Point{{ID: "k1", X: 1, Y: 1}},
			Customers: []Point{{ID: "c1", X: 1, Y: 2}},
			Depots:    []Point{{ID: "d_main", X: 0, Y: 0}},
		},
		Cars: []Car{
			// truck parked beside the kitchen: the only car that can serve
			{ID: "car_35", ClassName: "truck", X: 1, Y: 0, Battery: 96, MaxBattery: 96, Capacity: 40, FreeBoxes: 40},
			// scooter too small for the 10-box order
			{ID: "car_36", ClassName: "scooter", X: 0, Y: 0, Battery: 48, MaxBattery: 48, Capacity: 4, FreeBoxes: 4},
		},
		OpenOrders: []Order{
			{ID: "ord_9", Quantity: 10, KitchenID: "k1", CustomerID: "c1", State: "PENDING", TicksLeft: 900, Reward: 300, PayMultiplier: 1},
		},
		CarClasses: []Class{{ClassName: "van", Price: 600, Capacity: 24, MaxBattery: 72, Unlocked: true}},
	}
	an := analyze(s)
	if f := an.Fact("ord_9"); f == nil || !f.A.OK || f.A.CarID != "car_35" {
		t.Fatalf("fixture must have car_35 as the only server: %+v", f)
	}
	got := sellCriteria(s, newFleetLedger(), an)
	entry, ok := got["car_35"]
	if !ok {
		t.Fatalf("only capable car hidden from the question: %v", got)
	}
	if want := "warning: removing car_35 would leave ord_9 unserved"; !contains(entry, want) {
		t.Fatalf("entry %q missing %q", entry, want)
	}
	// The surplus scooter carries no warning: the order does not need it.
	if entry := got["car_36"]; contains(entry, "warning") {
		t.Fatalf("surplus car warned about: %q", entry)
	}
}

func TestSellCriteriaOmitsCargoAndAssignedCars(t *testing.T) {
	queued := []string{"EAST"}
	s := &Snapshot{
		Tick: 100,
		Cars: []Car{
			{ID: "car_1", ClassName: "van", Load: 14},
			{ID: "car_2", ClassName: "van", QueuedMoves: queued},
			{ID: "car_3", ClassName: "van"},
		},
		OpenOrders: []Order{{ID: "ord_1", State: "ASSIGNED", AssignedCar: "car_2", Quantity: 4, PayMultiplier: 1}},
	}
	got := sellCriteria(s, newFleetLedger(), analyze(s))
	if _, ok := got["car_1"]; ok {
		t.Fatalf("car carrying cargo offered: %v", got)
	}
	if _, ok := got["car_2"]; ok {
		t.Fatalf("car with a live order offered: %v", got)
	}
	if _, ok := got["car_3"]; !ok {
		t.Fatalf("free car not offered: %v", got)
	}
}

func TestSellCriteriaNeverOffersTheLastCar(t *testing.T) {
	s := &Snapshot{Tick: 10, Cars: []Car{{ID: "car_1", ClassName: "van"}}}
	got := sellCriteria(s, newFleetLedger(), analyze(s))
	if len(got) != 1 || got["none"] == "" {
		t.Fatalf("last car offered for sale: %v", got)
	}
}

// TestBuyAndSellInSameCycleCannotBothLand pins the one cross-question rule that
// survives: a sale loses to a same-cycle purchase, because the two answers
// contradict each other and the fleet would shrink during the bottleneck that
// prompted the purchase.
func TestBuyAndSellInSameCycleCannotBothLand(t *testing.T) {
	// Cycle 40 of run 3: Jev answered buy=van and sell=car_25 on one snapshot.
	s := &Snapshot{Cars: []Car{{ID: "car_25", ClassName: "van"}}}
	if ok, note := resolveSell("car_25", "van", s); ok {
		t.Fatalf("sale survived a same-cycle purchase: %q", note)
	}
	// A sale alone lands, whatever confidence Jev attached to it: the answer is
	// the decision, not the probability.
	if ok, _ := resolveSell("car_25", "", s); !ok {
		t.Fatal("sale dropped without a purchase")
	}
	// An unknown car is never sold.
	if ok, _ := resolveSell("car_99", "", s); ok {
		t.Fatal("unknown car sold")
	}
}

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
	for _, want := range []string{"quantity 3..7", "deadline x1.5", "pay x2", "credit limit $500", "interest due estimate $3", "bankruptcy risk true", "route_planner_per_day", "generated districts"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q: %s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "Dispatcher config") {
		t.Fatal("absent dispatcher advertised")
	}
	b.Reset()
	writeMechanics(&b, s, nil)
	if !strings.Contains(b.String(), "unknown") || strings.Contains(b.String(), "config (") {
		t.Fatal(b.String())
	}
}

func TestManualPlannerOverridesAutoRunBeforeReusingQueue(t *testing.T) {
	clears := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if !strings.Contains(body.Query, "deliveryClearMoves") {
			t.Errorf("unexpected query: %s", body.Query)
		}
		clears++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"deliveryClearMoves":{"tick":100}}}`))
	}))
	defer srv.Close()
	car := scooter("car_a", 0)
	car.AutoRun, car.QueuedMoves = true, []string{"EAST", "EAST", "EAST"}
	s := corridor([]Car{car}, nil)
	_, _ = planMoves(context.Background(), NewClient(srv.URL, "s", "t"), s, newGrid(s), nil, &ExecResult{})
	if clears != 1 {
		t.Fatalf("manual takeover cleared %d times, want 1", clears)
	}
}

func TestBuyAllowedUsesCreditAwareServerQuote(t *testing.T) {
	s := &Snapshot{CreditLimit: 500, Ledger: Ledger{Money: -20}, CarClasses: []Class{{ClassName: "scooter", Price: 250, Unlocked: true, Affordable: true}}}
	if why, ok := buyAllowed(s, &Decision{BuyClass: "scooter"}); !ok {
		t.Fatalf("server-affordable credit purchase refused: %s", why)
	}
	s.CarClasses[0].Affordable = false
	if _, ok := buyAllowed(s, &Decision{BuyClass: "scooter"}); ok {
		t.Fatal("unaffordable purchase allowed")
	}
}
