package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// corridor is a one-row street: depot at x=0, kitchen at x=7, customer at x=8.
func corridor(cars []Car, orders []Order) *Snapshot {
	return &Snapshot{
		Tick: 100,
		City: City{
			ID: "c", Width: 9, Height: 1,
			Rows:      []string{"........."},
			Kitchens:  []Point{{ID: "k1", Name: "K", X: 7, Y: 0}},
			Customers: []Point{{ID: "c1", Name: "C", X: 8, Y: 0}},
			Depots:    []Point{{ID: "d_main", X: 0, Y: 0}},
		},
		Cars:       cars,
		OpenOrders: orders,
		CarClasses: []Class{{ClassName: "scooter", Price: 250, Capacity: 4, MaxBattery: 48, Unlocked: true}},
	}
}

func scooter(id string, x int) Car {
	return Car{ID: id, ClassName: "scooter", X: x, Battery: 48, MaxBattery: 48, Capacity: 4, FreeBoxes: 4}
}

func withRates(t *testing.T, r chargeRates) {
	t.Helper()
	old := rates
	t.Cleanup(func() { rates = old })
	rates = r
}

func quoteRules(slack float64) *CityRules {
	r := &CityRules{}
	if err := json.Unmarshal([]byte(fmt.Sprintf(`{"pressure":{"curves":{"deadline_slack":{"base":%g,"min":%g,"max":%g}}}}`, slack, slack, slack)), r); err != nil {
		panic(err)
	}
	return r
}

// A never-assigned order is priced against the deadline the engine would
// re-quote on assignment, so an order whose current clock is too short is
// still shown as deliverable on time. Once it has been assigned, the clock it
// has is the clock it keeps.
func TestMenuPricesFirstAssignmentAgainstTheRequotedDeadline(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)},
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 5, PayMultiplier: 1}})
	rules := quoteRules(3)

	opt := buildMenu(s, rules, map[string]bool{}).Pending[0].Options[0]
	// 7 steps to the kitchen + 1 to the customer = 8, x3 slack = 24 ticks.
	if opt.Left != 24 || !opt.OnTime {
		t.Fatalf("fresh order: left=%d onTime=%v, want 24 and on time (ETA %d)", opt.Left, opt.OnTime, opt.ETA)
	}
	opt = buildMenu(s, rules, map[string]bool{"ord_1": true}).Pending[0].Options[0]
	if opt.Left != 5 || opt.OnTime {
		t.Fatalf("already quoted order: left=%d onTime=%v, want 5 and late", opt.Left, opt.OnTime)
	}
	if got := optionText(opt, 5); !strings.Contains(got, "LATE") {
		t.Fatalf("late option reads %q", got)
	}
}

// A late assigned order keeps its car but shows who could still make it, so a
// move is the LLM's to make.
func TestMovableOrderShowsCurrentCarAndAlternatives(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0), scooter("car_b", 6)},
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 8, PayMultiplier: 1}})
	m := buildMenu(s, nil, nil)
	if len(m.Movable) != 1 || m.Movable[0].Current == nil {
		t.Fatalf("movable = %+v", m.Movable)
	}
	om := m.Movable[0]
	if om.Current.OnTime {
		t.Fatalf("car_a 8 steps away reads on time with 8 ticks left: %+v", om.Current)
	}
	if len(om.Options) != 1 || om.Options[0].CarID != "car_b" || !om.Options[0].Good() {
		t.Fatalf("alternatives = %+v, want car_b on time", om.Options)
	}
}

func TestParsePlanDropsOnlyTheBadActions(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "ord_1", State: "PENDING", PayMultiplier: 1},
		{ID: "ord_2", State: "ASSIGNED", AssignedCar: "car_a", PayMultiplier: 1},
		{ID: "ord_3", State: "PICKED_UP", AssignedCar: "car_a", PayMultiplier: 1},
	})
	sp := newPlanSpec(s, &Menu{})
	content := "```json\n" + `{
		"read": "r",
		"assign": [{"order":"ord_1","car":"new_scooter"}, {"order":"ord_3","car":"car_a"}, {"order":"ord_1","car":"car_a"}, {"order":"ord_2","car":"car_z"}],
		"unassign": ["ord_2", "ord_1"],
		"buy": ["scooter", "rocket"],
		"sell": ["car_a"],
		"build": [{"kind":"INVALID", "x":3, "y":0}],
		"wake_in_ticks": 7,
		"wake_on": ["delivery", "sunrise"],
		"notebook": "` + strings.Repeat("x", maxNotebook+5) + `"
	}` + "\n```"
	p, dropped, err := parsePlan(content, sp)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Assign) != 1 || p.Assign[0] != (Assign{Order: "ord_1", Car: "new_scooter"}) {
		t.Fatalf("assign = %+v", p.Assign)
	}
	if fmt.Sprint(p.Unassign, p.Buy, p.Sell, p.WakeOn) != "[ord_2] [scooter] [car_a] [delivery]" {
		t.Fatalf("unassign/buy/sell/wake_on = %v %v %v %v", p.Unassign, p.Buy, p.Sell, p.WakeOn)
	}
	if len(p.Build) != 0 || p.WakeIn != wakeChoices[1] || len(p.Notebook) != maxNotebook {
		t.Fatalf("build=%v wake=%d notebook=%d", p.Build, p.WakeIn, len(p.Notebook))
	}
	// ord_3 (picked up), the duplicate ord_1, car_z, unassign ord_1, rocket,
	// the build, the wake length, sunrise, the notebook.
	if len(dropped) != 9 {
		t.Fatalf("dropped %d: %q", len(dropped), dropped)
	}
}

// Every field the schema requires must exist, and no enum may be empty: a
// strict provider rejects both.
func TestSchemaOmitsFieldsWithNothingToName(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, nil)
	s.CarClasses = nil
	schema, order := newPlanSpec(s, &Menu{}).schema()
	props := schema["properties"].(map[string]any)
	for _, k := range order {
		if _, ok := props[k]; !ok {
			t.Fatalf("required %q has no property", k)
		}
	}
	for _, k := range []string{"assign", "unassign", "buy"} {
		if _, ok := props[k]; ok {
			t.Errorf("%q offered with nothing to name", k)
		}
	}
	if _, ok := props["sell"]; !ok {
		t.Error("sell missing with a car in the fleet")
	}
}

func TestGenericBuildPlanAndClient(t *testing.T) {
	s := corridor(nil, nil)
	s.Infrastructure.AllowedKinds = buildKinds
	sp := newPlanSpec(s, &Menu{})
	for _, kind := range buildKinds {
		p, dropped, err := parsePlan(fmt.Sprintf(`{"build":[{"kind":%q,"x":2,"y":3}],"wake_in_ticks":10}`, kind), sp)
		if err != nil || len(dropped) != 0 || len(p.Build) != 1 || p.Build[0] != (BuildAction{Kind: kind, X: 2, Y: 3}) {
			t.Fatalf("%s: plan=%+v dropped=%v err=%v", kind, p, dropped, err)
		}
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Variables["kind"] != "BRIDGE" || body.Variables["x"] != float64(2) || body.Variables["y"] != float64(3) || body.Variables["id"] != "session" {
			t.Errorf("variables=%v", body.Variables)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(body.Query, "buildQuote") {
			_, _ = w.Write([]byte(`{"data":{"delivery":{"buildQuote":{"price":417,"valid":true,"reason":""}}}}`))
		} else {
			if !strings.Contains(body.Query, "deliveryBuild(") || body.Variables["t"] != "owner" {
				t.Errorf("mutation=%s variables=%v", body.Query, body.Variables)
			}
			_, _ = w.Write([]byte(`{"data":{"deliveryBuild":{"tick":100}}}`))
		}
		calls++
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "session", "owner")
	quote, err := client.QuoteBuild(context.Background(), "BRIDGE", 2, 3)
	if err != nil || !quote.Valid || quote.Price != 417 {
		t.Fatalf("quote=%+v err=%v", quote, err)
	}
	if err := client.Build(context.Background(), "BRIDGE", 2, 3); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestInvalidBuildQuoteDoesNotMutate(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if !strings.Contains(body.Query, "buildQuote") {
			t.Errorf("unexpected mutation or fallback: %s", body.Query)
		}
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"delivery":{"buildQuote":{"price":91,"valid":false,"reason":"tile is occupied"}}}}`))
	}))
	defer srv.Close()
	s := corridor(nil, nil)
	results, _, _ := Execute(context.Background(), NewClient(srv.URL, "s", "owner"), s, Plan{Build: []BuildAction{{Kind: "DEPOT", X: 2, Y: 0}}}, nil)
	if calls != 1 || len(results) != 1 || results[0].OK || results[0].Detail != "tile is occupied" {
		t.Fatalf("calls=%d results=%+v", calls, results)
	}
}

func TestWakeEvents(t *testing.T) {
	busy := corridor([]Car{scooter("car_a", 0)},
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 60, PayMultiplier: 1}})
	done := corridor([]Car{scooter("car_a", 0)}, nil)
	done.Cars[0].Battery = 10

	w := newWaker(nil, busy)
	if why := w.check(busy, done, nil, nil); why != "" {
		t.Fatalf("woke with no subscription: %s", why)
	}
	if why := w.check(busy, done, nil, []string{"car_a"}); !strings.Contains(why, evStranded) {
		t.Fatalf("a tow must always wake: %q", why)
	}
	w = newWaker([]string{evCarFree, evLowBattery, evDelivery}, busy)
	why := w.check(busy, done, []Event{{Tick: 101, Type: "order_delivered", Message: "x"}, {Type: "car_moved"}}, nil)
	for _, want := range []string{evCarFree, evLowBattery, evDelivery} {
		if !strings.Contains(why, want) {
			t.Errorf("wake reason %q missing %s", why, want)
		}
	}
}

// TestDepotBaysCutTheChargeRate pins the bay model: the engine charges at most
// ChargeSlots cars per depot tick, so a fleet larger than the bays fills in
// turns rather than all at once.
func TestDepotBaysCutTheChargeRate(t *testing.T) {
	withRates(t, chargeRates{Depot: 12, Charger: 4})
	depot := Point{ID: "d_main", X: 2, Y: 0, ChargeSlots: 4}
	s := &Snapshot{City: City{ID: "c", Width: 8, Height: 1, Rows: []string{"........"}, Depots: []Point{depot}}}
	for i := range 9 {
		s.Cars = append(s.Cars, Car{ID: fmt.Sprintf("car_%d", i), X: 2, Y: 0})
	}
	if got := newGrid(s).rateAt(depot); got != 5 {
		t.Fatalf("depot rate with 9 cars and 4 bays = %d, want 5", got)
	}
	s.Cars = s.Cars[:1]
	if got := newGrid(s).rateAt(depot); got != 12 {
		t.Fatalf("depot rate with one car = %d, want 12", got)
	}
}

func TestIdleCarParksOnDepotNotStandaloneCharger(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 4)}, nil)
	s.City.Chargers = []Point{{ID: "ch1", X: 5, Y: 0}}
	p, path, _, ok := newGrid(s).bestDepot(s.Cars[0])
	if !ok || p.X != 0 || len(path) != 4 {
		t.Fatalf("bestDepot = %+v, %v steps, ok=%v", p, path, ok)
	}
}

// A city without a ladder keeps charger purchases and nothing newer; a city
// with one unlocks only what an applied tier lists.
func TestUnlockedFollowsAppliedTiers(t *testing.T) {
	if !(&Snapshot{}).Unlocked(mechChargingPurchase) || (&Snapshot{}).Unlocked("other") {
		t.Fatal("legacy city must keep charger purchases only")
	}
	s := &Snapshot{Tiers: []Tier{{Applied: true, Unlocks: []string{mechChargingPurchase}}, {Unlocks: []string{"other"}}}}
	if !s.Unlocked(mechChargingPurchase) || s.Unlocked("other") {
		t.Fatal("unlocks must follow applied tiers only")
	}
}

// The quote uses each order's district pay, not aggregate reputation.
func TestRewardIsQuotedAtWhatItPays(t *testing.T) {
	for _, tt := range []struct {
		multiplier float64
		want       string
	}{
		{1, "reward $500"},
		{0.85, "reward $500, pays $425 at district pay x0.85"},
		{0, "reward $500, pays $0 at district pay x0.00"},
	} {
		o := Order{ID: "ord_1", District: "north", Reward: 500, PayMultiplier: tt.multiplier}
		if got := rewardLine(o); got != tt.want {
			t.Errorf("district multiplier %g: got %q, want %q", tt.multiplier, got, tt.want)
		}
	}
}

// A car with a few battery left beside an occupied charger can reach no charge
// tile at all: routing skips the occupied one, so the car idles there forever
// and cannot be given work either. It must be recognised as needing a tow. The
// old test (battery <= 1) missed it, and a live run lost six cars to it.
func TestCarWithNoChargeInReachIsTowedNotLeftIdle(t *testing.T) {
	// A nine-tile street: depot at 0, an occupied charger at 4, the car at 5
	// with 2 battery — not enough to drive back to the depot.
	s := corridor([]Car{
		{ID: "blocker", ClassName: "van", X: 4, Y: 0, Battery: 72, MaxBattery: 72, Capacity: 24, FreeBoxes: 24},
		{ID: "low", ClassName: "scooter", X: 5, Y: 0, Battery: 2, MaxBattery: 96, Capacity: 4, FreeBoxes: 4},
	}, nil)
	s.City.Chargers = []Point{{ID: "ch1", X: 4, Y: 0}}
	g := newGrid(s)

	if g.canReachCharge(s.Cars[1]) {
		t.Fatal("a 2-battery car 1 tile from a depot claims to reach a charge tile")
	}
	if _, _, cost, ok := g.bestCharge(s.Cars[1]); ok && cost <= s.Cars[1].Battery {
		t.Fatalf("bestCharge found a route costing %d for %d battery", cost, s.Cars[1].Battery)
	}
	// Standing on a charge tile always counts: the car charges where it is.
	onTile := s.Cars[1]
	onTile.X = 0
	if !newGrid(s).canReachCharge(onTile) {
		t.Fatal("a car standing on the depot was reported out of reach")
	}
	// With the battery to drive to the depot it is not stranded.
	ok := s.Cars[1]
	ok.Battery = 8
	if !g.canReachCharge(ok) {
		t.Fatal("an 8-battery car 5 tiles from the depot was reported stranded")
	}
}

// A long run dies on one bad turn, so the retry decision is load-bearing: the
// provider must be retried when the connection drops mid-request, when it says
// 429 or 5xx, or when the reply does not decode; and never when the account
// cannot use the model at all.
func TestRetryDecisions(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"connection reset mid-request", errors.New("Post \"https://x\": read tcp 1.2.3.4:5->6.7.8.9:443: read: connection reset by peer"), true},
		{"provider overloaded", &httpError{Status: "429 Too Many Requests", Body: `{"error":{"type":"server_error","message":"The inference service is overloaded."}}`}, true},
		{"gateway timeout", &httpError{Status: "504 Gateway Timeout", Body: ""}, true},
		{"undecodable reply", errors.New(`decoding plan "{oops": unexpected end of JSON input`), true},
		{"model not on this plan", &httpError{Status: "500 Internal Server Error", Body: `{"error":{"message":"Model big-pickle isn't included in OpenCode Go."}}`}, false},
		{"free tier exhausted", &httpError{Status: "429 Too Many Requests", Body: `{"type":"error","error":{"type":"FreeUsageLimitError"}}`}, false},
		{"caller cancelled", fmt.Errorf("Post: %w", context.Canceled), false},
	}
	for _, c := range cases {
		if got := retryable(c.err); got != c.want {
			t.Errorf("%s: retryable = %v, want %v (%v)", c.name, got, c.want, c.err)
		}
	}
}

// Retry-After is believed, but capped so a provider cannot park a turn on a
// value longer than the turn's own budget.
func TestBackoffHonoursRetryAfter(t *testing.T) {
	if got := backoff(1, &httpError{RetryAfter: 30 * time.Second}); got != 30*time.Second {
		t.Errorf("Retry-After 30s -> %s", got)
	}
	if got := backoff(1, &httpError{RetryAfter: time.Hour}); got != 120*time.Second {
		t.Errorf("Retry-After 1h -> %s, want the 120s cap", got)
	}
	if got := backoff(1, errors.New("boom")); got != 15*time.Second {
		t.Errorf("first plain retry -> %s, want 15s", got)
	}
	if got := backoff(9, errors.New("boom")); got != 240*time.Second {
		t.Errorf("ninth plain retry -> %s, want the 240s cap", got)
	}
}

func TestEconomyPromptUsesQuotesAndHandlesDisabledEconomy(t *testing.T) {
	var b strings.Builder
	writeEconomy(&b, nil)
	if !strings.Contains(b.String(), "Economy inactive") || strings.Contains(b.String(), "estimated daily") {
		t.Fatal(b.String())
	}
	b.Reset()
	writeEconomy(&b, &Economy{DailyCostEstimate: 12, MonthlyCostEstimate: 360, NextBillingTick: 40,
		CarCosts: []CarCost{{CarID: "car_a", WagePerDay: 8, MaintenancePerDay: 4, Odometer: 99, SaleValue: 123}}})
	for _, want := range []string{"daily $12", "monthly $360", "tick 40", "car_a", "odometer 99", "quoted sale $123"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %q: %s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "Cash runway") {
		t.Fatal("nil runway must not be presented as zero")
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
	for _, want := range []string{"quantity 3..7", "deadline x1.5", "pay x2", "credit limit $500", "interest due estimate $3", "bankruptcy risk true", "ROUTE_PLANNER (drive_to) $99 once + $7 per billing day", "generated districts"} {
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

// Engine-driven cars are a decision, not a thing to overwrite: planMoves must
// leave auto-run and drive_to cars alone, and only the plan's auto_run false
// (or a manual move) takes control back.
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
	_ = planMoves(context.Background(), NewClient(srv.URL, "s", "t"), s, newGrid(s), nil)
	if calls != 0 {
		t.Fatalf("planMoves touched engine-driven cars %d times", calls)
	}
}

func TestFirstAssignmentQuoteUsesPressureKindAndPreparation(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, []Order{{ID: "ord_1", Kind: "BULK", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", ReadyTick: 106, TicksLeft: 5}})
	s.Pressure = 2
	var rules CityRules
	if err := json.Unmarshal([]byte(`{"pressure":{"curves":{"deadline_slack":{"base":3,"per_p":-0.5,"min":1,"max":3}}},"order_kinds":{"bulk":{"deadline_mult":1.5}}}`), &rules); err != nil {
		t.Fatal(err)
	}
	// Eight route tiles x slack 2, plus six prep ticks, then kind x1.5.
	opt := buildMenu(s, &rules, nil).Pending[0].Options[0]
	if opt.Left != 33 {
		t.Fatalf("deadline window %d, want 33", opt.Left)
	}
	// An unavailable pressure config must not invent a re-quote.
	rules.Pressure = nil
	if got := buildMenu(s, &rules, nil).Pending[0].Options[0].Left; got != 5 {
		t.Fatalf("unknown rules extended deadline to %d", got)
	}
}

func TestUnknownCityConfigDoesNotAdvertiseFreeCharging(t *testing.T) {
	got := staticCity(corridor(nil, nil), nil)
	if !strings.Contains(got, "charging fees and purchase terms are unknown") || strings.Contains(got, "at $0/tick") {
		t.Fatal(got)
	}
}

func TestScheduledPromiseIncludesReadinessWithoutRequote(t *testing.T) {
	o := Order{ID: "scheduled", Kind: "SCHEDULED", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", ReadyTick: 115, TicksLeft: 5}
	s := corridor([]Car{scooter("car_a", 0)}, []Order{o})
	opt := buildMenu(s, quoteRules(3), nil).Pending[0].Options[0]
	if opt.Left != 5 || opt.ETA != 16 || opt.OnTime {
		t.Fatalf("scheduled estimate = %+v, want fixed 5-tick promise and 16-tick ETA", opt)
	}
	o.State, o.AssignedCar = "ASSIGNED", "car_a"
	tour := newRouter(newGrid(s)).planTour(s.Cars[0], []Order{o})
	if !tour.OK || len(tour.Moves) != 7 || tour.Arrive[o.ID] != 16 {
		t.Fatalf("route must stop at the kitchen before readiness: %+v", tour)
	}
	var timing struct {
		DeadlineTick int  `json:"deadlineTick"`
		FixedPromise bool `json:"fixedPromise"`
	}
	if err := json.Unmarshal([]byte(orderTiming(s.Tick, o)), &timing); err != nil {
		t.Fatal(err)
	}
	if timing.DeadlineTick != 105 || !timing.FixedPromise {
		t.Fatalf("structured promise = %+v", timing)
	}
}

func TestBatchMenuReservesWholeGroupAndChecksEachDeadline(t *testing.T) {
	batch := "batch_a"
	orders := []Order{
		{ID: "b", Kind: "BATCH", BatchID: &batch, Quantity: 3, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 3},
		{ID: "a", Kind: "BATCH", BatchID: &batch, Quantity: 3, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 30},
	}
	s := corridor([]Car{scooter("car_a", 0)}, orders)
	menu := buildMenu(s, nil, nil)
	if len(menu.Pending) != 1 || menu.Pending[0].Order.ID != "a" || menu.Pending[0].Boxes != 6 {
		t.Fatalf("batch did not become one six-box action: %+v", menu.Pending)
	}
	if menu.Pending[0].Options[0].Fits {
		t.Fatal("four-box car was offered half of a six-box atomic batch")
	}
	spec := newPlanSpec(s, menu)
	if len(spec.orders) != 1 || spec.orders[0] != "a" {
		t.Fatalf("schema exposes independent sibling actions: %+v", spec.orders)
	}
	s.Cars[0].Capacity = 6
	opt := buildMenu(s, nil, nil).Pending[0].Options[0]
	if !opt.Fits || !opt.Plannable || opt.OnTime || opt.Good() {
		t.Fatalf("sibling's short promise was ignored: %+v", opt)
	}
}

func TestColdCargoBoundaryIsInclusiveAndSeparateFromLateness(t *testing.T) {
	for _, safeTick := range []int{100, 101} {
		t.Run(fmt.Sprint(safeTick), func(t *testing.T) {
			car := scooter("car_a", 7)
			car.Load = 1
			o := Order{ID: "cold", Kind: "COLD", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PICKED_UP", AssignedCar: car.ID, TicksLeft: 50, SpoilTick: &safeTick}
			s := corridor([]Car{car}, []Order{o})
			tour := newRouter(newGrid(s)).planTour(car, s.OpenOrders)
			if !tour.OK || tour.Arrive[o.ID] != 1 || tour.Spoiled[o.ID] != (safeTick == 100) {
				t.Fatalf("inclusive cargo boundary: %+v", tour)
			}
			if lateOrders(s)[o.ID] != (safeTick == 100) {
				t.Fatal("late-risk wake ignored cargo spoilage")
			}
			var timing struct {
				LastSafeDeliveryTick int `json:"lastSafeDeliveryTick"`
				SpoilsAfterTick      int `json:"spoilsAfterTick"`
			}
			if err := json.Unmarshal([]byte(orderTiming(s.Tick, o)), &timing); err != nil {
				t.Fatal(err)
			}
			if timing.LastSafeDeliveryTick != safeTick || timing.SpoilsAfterTick != safeTick {
				t.Fatalf("ambiguous structured cargo boundary: %+v", timing)
			}
		})
	}
}

func TestColdRestrictionsAndPickupTourCannotInterleave(t *testing.T) {
	car := scooter("car_a", 0)
	s := corridor([]Car{car}, []Order{
		{ID: "cold", Kind: "COLD", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 50},
		{ID: "normal", Quantity: 1, Kitchen: Point{ID: "k2"}, Customer: Point{ID: "c2"}, State: "ASSIGNED", AssignedCar: car.ID, TicksLeft: 50},
	})
	s.City.Kitchens = append(s.City.Kitchens, Point{ID: "k2", X: 6})
	s.City.Customers = append(s.City.Customers, Point{ID: "c2", X: 5})
	r := newRouter(newGrid(s))
	r.coldTicks = 10
	opt := r.assessCar(s, s.OpenOrders[0], car, 50)
	if !opt.Good() {
		t.Fatalf("legal sequential empty-hold cold route rejected: %+v", opt)
	}
	live := append([]Order(nil), s.OpenOrders...)
	live[0].State, live[0].AssignedCar = "ASSIGNED", car.ID
	stops, ok := r.orderStops(car, live)
	if !ok {
		t.Fatal("sequential route not found")
	}
	for i, st := range stops {
		if st.Order == "cold" && !st.Drop && (i+1 >= len(stops) || stops[i+1].Order != "cold" || !stops[i+1].Drop) {
			t.Fatalf("cold pickup was followed by a different stop: %+v", stops)
		}
	}
	// Shared-kitchen automatic pickups cannot implement separate planned holds.
	s.OpenOrders[1].Kitchen.ID = "k1"
	if got := r.assessCar(s, s.OpenOrders[0], car, 50); got.Plannable || got.Reason == "" {
		t.Fatalf("shared-kitchen automatic pickup conflict was not surfaced: %+v", got)
	}
	s.OpenOrders[1].Kitchen.ID = "k2"
	car.Load = 1
	if got := r.assessCar(s, s.OpenOrders[0], car, 50); got.Fits {
		t.Fatalf("cold assignment to a loaded car was offered: %+v", got)
	}
	s.OpenOrders[1].Kind, s.OpenOrders[1].State = "COLD", "PICKED_UP"
	car.Load = 1
	s.OpenOrders[0].Kind = "STANDARD"
	if got := r.assessCar(s, s.OpenOrders[0], car, 50); got.Fits {
		t.Fatalf("assignment while carrying cold was offered: %+v", got)
	}
}

func TestMovingPartlyDeliveredBatchDoesNotReleaseRemainder(t *testing.T) {
	batch := "batch_a"
	s := corridor([]Car{scooter("car_a", 0), scooter("car_b", 3)}, []Order{
		{ID: "remaining", Kind: "BATCH", BatchID: &batch, Quantity: 1, State: "ASSIGNED", AssignedCar: "car_a", Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, TicksLeft: 50},
	})
	s.Batches = []Batch{{ID: batch, Members: []string{"done", "remaining"}, Delivered: 1, OnTime: 1}}
	menu := buildMenu(s, nil, nil)
	if len(menu.Movable) != 1 || len(menu.Movable[0].Options) != 1 || menu.Movable[0].Options[0].Fits {
		t.Fatalf("bound batch offered to a different car: %+v", menu.Movable)
	}
	results, after, changed := Execute(context.Background(), NewClient("http://invalid.invalid", "session", "private-token"), s, Plan{Assign: []Assign{{Order: "remaining", Car: "car_b"}}}, nil)
	if len(results) != 1 || results[0].OK || after.OpenOrders[0].AssignedCar != "car_a" || len(changed) != 0 {
		t.Fatalf("bound batch should be refused without releasing cargo: %+v, %+v", results, changed)
	}
}

// Triage fields exist only when the turn offers something to name, and an id
// outside that list is dropped like every other action.
func TestParsePlanFiltersDeclineWinBackAndContracts(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "ord_1", State: "PENDING", PayMultiplier: 1},
		{ID: "ord_2", State: "ASSIGNED", AssignedCar: "car_a", PayMultiplier: 1},
		{ID: "ord_3", State: "PICKED_UP", AssignedCar: "car_a", PayMultiplier: 1},
	})
	s.Tick = 100
	s.Customers = []Point{{ID: "cust_a", Name: "A", Churned: true}}
	s.ContractOffers = []Contract{
		{ID: "off_now", OfferUntilTick: 200},
		{ID: "off_past", OfferUntilTick: 50},
	}
	sp := newPlanSpec(s, &Menu{})
	schema, _ := sp.schema()
	props := schema["properties"].(map[string]any)
	for _, k := range []string{"decline", "win_back", "accept_contract"} {
		if _, ok := props[k]; !ok {
			t.Fatalf("%q missing from the schema", k)
		}
	}
	// The model may not end the run: there is no retire action to take.
	if _, ok := props["retire"]; ok {
		t.Fatal("retire offered in the schema")
	}
	p, dropped, err := parsePlan(`{"decline":["ord_1","ord_2","ord_3","ord_x"],"win_back":["cust_a","cust_x"],"accept_contract":["off_now","off_past"],"wake_in_ticks":10}`, sp)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(p.Decline, p.WinBack, p.AcceptContract) != "[ord_1 ord_2] [cust_a] [off_now]" {
		t.Fatalf("decline=%v winback=%v contracts=%v", p.Decline, p.WinBack, p.AcceptContract)
	}
	if len(dropped) != 4 {
		t.Fatalf("dropped %d: %q", len(dropped), dropped)
	}
}

// A decline settles the batch once, not once per member.
func TestExecuteDeclinesBatchOnce(t *testing.T) {
	batch := "batch_a"
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "b1", Kind: "BATCH", BatchID: &batch, Quantity: 1, State: "PENDING", PayMultiplier: 1},
		{ID: "b2", Kind: "BATCH", BatchID: &batch, Quantity: 1, State: "PENDING", PayMultiplier: 1},
	})
	snap, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case strings.Contains(body.Query, "deliveryDeclineOrder("):
			calls = append(calls, "decline:"+fmt.Sprint(body.Variables["order"]))
			_, _ = w.Write([]byte(`{"data":{"deliveryDeclineOrder":{"tick":100}}}`))
		case strings.Contains(body.Query, "session(id:"):
			_, _ = w.Write([]byte(`{"data":{"delivery":{"session":` + string(snap) + `}}}`))
		default:
			t.Errorf("unexpected request: %s", body.Query)
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer srv.Close()
	results, _, _ := Execute(context.Background(), NewClient(srv.URL, "session", "owner"), s, Plan{Decline: []string{"b1", "b2"}}, nil)
	if fmt.Sprint(calls) != "[decline:b1]" {
		t.Fatalf("calls=%v results=%+v", calls, results)
	}
}

// Automation actions exist only when the licence makes them legal: auto-run and
// drive-to drive assigned work, transfer moves cargo, and no rule field exists
// because assignment is always the player's decision.
func TestAutomationPlanUsesLicenceAndTransfers(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0), scooter("car_b", 3)}, []Order{
		{ID: "picked", State: "PICKED_UP", AssignedCar: "car_a", Quantity: 1, PayMultiplier: 1},
	})
	s.Licenses = []string{"ROUTE_PLANNER", "AUTOPILOT"}
	m := &Menu{Automation: &AutomationRules{RoutePlannerPrice: 800, AutopilotPrice: 1200}, Kinds: []string{"STANDARD", "COLD"}, Districts: []string{"core"}, Classes: []string{"scooter"}}
	sp := newPlanSpec(s, m)
	schema, order := sp.schema()
	props := schema["properties"].(map[string]any)
	for _, k := range []string{"transfer", "auto_run", "drive_to"} {
		if _, ok := props[k]; !ok {
			t.Fatalf("%q missing from schema: %v", k, order)
		}
	}
	if _, ok := props["buy_license"]; ok {
		t.Fatal("licence offered while owned")
	}
	// A document that still asks for dispatched rules must not be honoured.
	for _, k := range []string{"upsert_rule", "delete_rule", "reorder_rules"} {
		if _, ok := props[k]; ok {
			t.Fatalf("retired %q still offered", k)
		}
	}
	p, _, err := parsePlan(`{
		"transfer":[{"order":"picked","car":"car_b"},{"order":"car_a","car":"car_b"}],
		"auto_run":[{"car":"car_a","enabled":true},{"car":"ghost","enabled":true}],
		"drive_to":[{"car":"car_b","x":6,"y":0}],
		"wake_in_ticks":10
	}`, sp)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Transfer) != 1 || p.Transfer[0].Car != "car_b" || len(p.AutoRun) != 1 || len(p.DriveTo) != 1 {
		t.Fatalf("plan = %+v", p)
	}
}

// The autopilot builds on the route planner: auto_run needs the autopilot
// licence, drive_to needs the planner, and a plan that names an action the
// player cannot use is refused. A licence offered this turn already makes its
// action usable, because licences are bought first.
func TestAutomationActionsFollowTheirOwnLicence(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, nil)
	m := &Menu{Automation: &AutomationRules{RoutePlannerPrice: 800, AutopilotPrice: 1200}, Kinds: []string{"STANDARD"}, Districts: []string{"core"}, Classes: []string{"scooter"}}
	has := func(sp planSpec, k string) bool {
		schema, _ := sp.schema()
		_, ok := schema["properties"].(map[string]any)[k]
		return ok
	}
	// Owned only, nothing on offer (no automation config): the planner alone
	// gives drive_to, and auto-run needs both licences, so the autopilot alone
	// (only reachable in a save older than the dependency) gives drive_to too
	// because ownership of the autopilot implies the planner.
	bare := &Menu{Kinds: m.Kinds, Districts: m.Districts, Classes: m.Classes}
	s.Licenses = []string{"ROUTE_PLANNER"}
	if sp := newPlanSpec(s, bare); !has(sp, "drive_to") || has(sp, "auto_run") {
		t.Fatalf("planner only: drive_to=%t auto_run=%t, want true/false", has(sp, "drive_to"), has(sp, "auto_run"))
	}
	s.Licenses = []string{"ROUTE_PLANNER", "AUTOPILOT"}
	if sp := newPlanSpec(s, bare); !has(sp, "drive_to") || !has(sp, "auto_run") {
		t.Fatalf("both owned: drive_to=%t auto_run=%t, want true/true", has(sp, "drive_to"), has(sp, "auto_run"))
	}
	// With the planner owned and the autopilot on offer, only the offer is listed.
	s.Licenses = []string{"ROUTE_PLANNER"}
	if sp := newPlanSpec(s, m); len(sp.licenses) != 1 || sp.licenses[0] != "AUTOPILOT" {
		t.Fatalf("offered licences = %v, want [AUTOPILOT]", sp.licenses)
	}
	// Nothing owned and both offered: both actions are usable in one plan,
	// because buying the planner in the same plan satisfies the dependency.
	s.Licenses = nil
	sp := newPlanSpec(s, m)
	if !has(sp, "drive_to") || !has(sp, "auto_run") {
		t.Fatal("offered licences must make their actions usable this turn")
	}
	if len(sp.licenses) != 2 {
		t.Fatalf("offered licences = %v, want both", sp.licenses)
	}
}

// A run that ended while the player was idle refuses pausing just like every
// other mutation. The stale snapshot still looks live, so advance must re-read
// it and report the end instead of letting the loop spend paid turns forever.
func TestEndedRunStopsTheWaitLoop(t *testing.T) {
	reason := "retired"
	over := &Snapshot{ID: "s", Tick: 12, RunOver: true, EndReason: &reason}
	snap, err := json.Marshal(over)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case strings.Contains(body.Query, "session(id:"):
			_, _ = w.Write([]byte(`{"data":{"delivery":{"session":` + string(snap) + `}}}`))
		case strings.Contains(body.Query, "deliverySetSpeed("):
			_, _ = w.Write([]byte(`{"errors":[{"message":"game_over: the run is over; start a new session"}]}`))
		default:
			t.Errorf("unexpected request: %s", body.Query)
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer srv.Close()

	live := &Snapshot{ID: "s", Tick: 10}
	fresh, woke := advance(context.Background(), NewClient(srv.URL, "s", "t"), live, Plan{WakeIn: 10}, config{slice: 5, speed: 4})
	if fresh == nil || !fresh.RunOver || woke != "the run ended" {
		t.Fatalf("advance returned %+v, %q; want the sealed run and its end", fresh, woke)
	}
}

// The build hints show only steps saved, which looks trivial on its own. The
// prompt must also say what running out of range costs: cars already below the
// range of any charger, and what tows have cost so far.
func TestRangeRiskNamesStrandedCarsAndTowCost(t *testing.T) {
	low := scooter("car_low", 7)
	low.Battery = 3
	fine := scooter("car_ok", 1)
	s := corridor([]Car{low, fine}, nil)
	s.Ledger.Tows, s.Ledger.TowFees = 4, 200
	var b strings.Builder
	writeRangeRisk(&b, s, newGrid(s))
	got := b.String()
	for _, want := range []string{"1 of 2 cars", "car_low", "cannot reach any charge tile", "4 tows", "$200", "$50"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "car_ok") {
		t.Fatalf("a car with range was listed:\n%s", got)
	}
}
