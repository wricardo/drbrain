package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func dispatcherWorld(t *testing.T) *World {
	t.Helper()
	w := automationWorld(t)
	w.automationCfg.DispatcherPrice = 100
	w.automationCfg.DispatcherPerDay = 4
	w.automationCfg.MaxRules = 8
	if err := w.BuyLicense(LicenseDispatcher); err != nil {
		t.Fatal(err)
	}
	if err := w.SetAutoRun(w.Cars[0].ID, true); err != nil {
		t.Fatal(err)
	}
	return w
}

func dispatcherRule() DispatchRule { return DispatchRule{Enabled: true, Pick: "nearest"} }

func putDispatcherRule(t *testing.T, w *World, rule DispatchRule) string {
	t.Helper()
	if err := w.UpsertRule(rule); err != nil {
		t.Fatal(err)
	}
	for _, saved := range w.Rules {
		if saved.Priority == rule.Priority && saved.Pick == rule.Pick {
			return saved.ID
		}
	}
	t.Fatal("saved rule missing")
	return ""
}

func TestDispatcherLicenceGuardsAndFees(t *testing.T) {
	w := automationWorld(t)
	if err := w.BuyLicense(LicenseDispatcher); !errors.Is(err, ErrLocked) {
		t.Fatalf("absent dispatcher: %v", err)
	}
	w.automationCfg.MaxRules = 2
	w.automationCfg.DispatcherPrice, w.automationCfg.DispatcherPerDay = 100, 4
	if err := w.UpsertRule(dispatcherRule()); !errors.Is(err, ErrLocked) {
		t.Fatalf("unlicensed rule: %v", err)
	}
	w.Ledger.Money = 99
	if err := w.BuyLicense(LicenseDispatcher); err == nil || w.Licenses[string(LicenseDispatcher)] {
		t.Fatal("unaffordable dispatcher granted")
	}
	w.Ledger.Money = 200
	if err := w.BuyLicense(LicenseDispatcher); err != nil {
		t.Fatal(err)
	}
	if w.Ledger.Money != 100 || w.Ledger.Cash[len(w.Ledger.Cash)-1].Kind != CashLicense {
		t.Fatal("dispatcher purchase did not use licence ledger")
	}
	if err := w.BuyLicense(LicenseDispatcher); err == nil || w.Ledger.Money != 100 {
		t.Fatal("duplicate dispatcher purchase")
	}
	w.pressureCfg.Curves.CostMultiplier = Curve{Base: 1.5, Min: 1.5, Max: 1.5}
	if got := w.AutomationDailyCost(); got != 11 {
		t.Fatalf("combined daily fee = %d, want 11", got)
	}
	w.tiers = []TierConfig{{ID: "locked"}}
	w.unlocked = map[Mechanic]bool{MechRoutePlanner: true}
	if err := w.UpsertRule(dispatcherRule()); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked rule: %v", err)
	}
	if got := w.AutomationDailyCost(); got != 5 {
		t.Fatalf("locked dispatcher fee = %d", got)
	}
	w.unlocked[MechDispatcher] = true
	putDispatcherRule(t, w, dispatcherRule())
	w.EndRun(EndRetired)
	for name, command := range map[string]func() error{
		"buy":     func() error { return w.BuyLicense(LicenseDispatcher) },
		"upsert":  func() error { return w.UpsertRule(dispatcherRule()) },
		"delete":  func() error { return w.DeleteRule(w.Rules[0].ID) },
		"reorder": func() error { return w.ReorderRules([]string{w.Rules[0].ID}) },
	} {
		if err := command(); !errors.Is(err, ErrRunOver) {
			t.Errorf("%s after run: %v", name, err)
		}
	}
}

func TestDispatcherValidatesAndOwnsRules(t *testing.T) {
	w := dispatcherWorld(t)
	for _, change := range []func(*DispatchRule){
		func(r *DispatchRule) { r.Priority = -1 }, func(r *DispatchRule) { r.MaxBoxes = -1 },
		func(r *DispatchRule) { r.MinPay = -1 }, func(r *DispatchRule) { r.Pick = "random" },
		func(r *DispatchRule) { r.Kinds = []string{"unknown"} }, func(r *DispatchRule) { r.Kinds = []string{"standard", "standard"} },
		func(r *DispatchRule) { r.Districts = []string{"unknown"} }, func(r *DispatchRule) { r.Classes = []string{"unknown"} },
	} {
		rule := dispatcherRule()
		change(&rule)
		if err := w.UpsertRule(rule); !errors.Is(err, ErrInvalidDispatchRule) {
			t.Errorf("bad rule %+v: %v", rule, err)
		}
	}
	input := dispatcherRule()
	input.Kinds, input.Classes = []string{"standard"}, []string{"scooter"}
	id := putDispatcherRule(t, w, input)
	input.Kinds[0], input.Classes[0] = "bulk", "other"
	if w.Rules[0].Kinds[0] != "standard" || w.Rules[0].Classes[0] != "scooter" {
		t.Fatal("upsert aliases input")
	}
	view := w.DispatchRules()
	view[0].Kinds[0] = "bulk"
	if w.Rules[0].Kinds[0] != "standard" {
		t.Fatal("read aliases saved filters")
	}
	w.Rules[0].AssignedThisMonth = 3
	edit := dispatcherRule()
	edit.ID = id
	edit.AssignedThisMonth = 999
	if err := w.UpsertRule(edit); err != nil || w.Rules[0].AssignedThisMonth != 3 {
		t.Fatal("client replaced saved counters", err)
	}
	w.automationCfg.MaxRules = 1
	if err := w.UpsertRule(dispatcherRule()); !errors.Is(err, ErrDispatchRuleLimit) {
		t.Fatalf("rule cap: %v", err)
	}
	if err := w.DeleteRule("missing"); !errors.Is(err, ErrNoDispatchRule) {
		t.Fatalf("delete missing: %v", err)
	}
	edit.ID = "missing"
	if err := w.UpsertRule(edit); !errors.Is(err, ErrNoDispatchRule) {
		t.Fatalf("edit missing: %v", err)
	}
	if err := w.DeleteRule(id); err != nil || len(w.Rules) != 0 {
		t.Fatal("delete failed", err)
	}
	putDispatcherRule(t, w, dispatcherRule())
	if w.Rules[0].ID == id {
		t.Fatal("deleted ID reused")
	}
}

func TestDispatcherFiltersPriorityAndDeadlineOrdering(t *testing.T) {
	w := dispatcherWorld(t)
	w.City.Districts = map[string]District{"centre": {Name: "centre", Rects: [][4]int{{1, 1, 5, 5}}}}
	w.rebuildCustomerDistricts()
	rule := dispatcherRule()
	rule.Kinds, rule.Districts = []string{"standard"}, []string{"centre"}
	rule.MaxBoxes, rule.MinPay = 1, 40
	putDispatcherRule(t, w, rule)
	matching := automationOrder("matching", "c1", 100)
	if !w.dispatchMatches(&rule, matching) {
		t.Fatal("complete match rejected")
	}
	for _, mutate := range []func(*Order){
		func(o *Order) { o.Kind = KindBulk }, func(o *Order) { o.Quantity = 2 },
		func(o *Order) { o.Reward = 39 }, func(o *Order) { o.CustomerID = "missing" },
	} {
		order := *matching
		mutate(&order)
		if w.dispatchMatches(&rule, &order) {
			t.Fatalf("filter matched %+v", order)
		}
	}
	w.Cars[0].Class.Capacity = 1
	w.Orders = []*Order{automationOrder("z", "c1", 200), automationOrder("b", "c1", 100), automationOrder("a", "c1", 100)}
	w.stepDispatcher()
	if w.Orders[2].State != OrderAssigned || w.Orders[0].State != OrderPending || w.Orders[1].State != OrderPending {
		t.Fatal("deadline/ID order or reserved capacity ignored")
	}
	if w.Rules[0].AssignedThisMonth != 1 {
		t.Fatal("assignment counter wrong")
	}
	w = dispatcherWorld(t)
	first := dispatcherRule()
	first.Priority = 5
	first.Classes = []string{"scooter"}
	first.MaxBoxes = 1
	firstID := putDispatcherRule(t, w, first)
	second := dispatcherRule()
	second.Priority = 1
	second.MinPay = 999
	secondID := putDispatcherRule(t, w, second)
	if w.Rules[0].ID != secondID {
		t.Fatal("priority not sorted")
	}
	before := cloneDispatchRules(w.Rules)
	for _, ids := range [][]string{{firstID}, {firstID, firstID}, {firstID, "missing"}} {
		if err := w.ReorderRules(ids); !errors.Is(err, ErrInvalidDispatchRule) || !reflect.DeepEqual(before, w.Rules) {
			t.Fatal("invalid reorder changed policies", err)
		}
	}
	if err := w.ReorderRules([]string{firstID, secondID}); err != nil || w.Rules[0].ID != firstID || w.Rules[1].Priority != 1 {
		t.Fatal("reorder failed", err)
	}
}

func TestDispatcherPickStrategiesAndStableTies(t *testing.T) {
	for _, tc := range []struct{ pick, want string }{{"nearest", "car_1"}, {"least_loaded", "car_2"}, {"most_battery", "car_2"}} {
		t.Run(tc.pick, func(t *testing.T) {
			w := dispatcherWorld(t)
			one := w.Cars[0]
			one.Pos, one.Battery, one.Class.Capacity = Position{2, 1}, 10, 4
			two := *one
			two.ID, two.Pos, two.Battery = "car_2", Position{5, 5}, 20
			w.Cars = append(w.Cars, &two)
			reserved := automationOrder("reserved", "c1", 300)
			reserved.AssignedCar, reserved.State = one.ID, OrderAssigned
			job := automationOrder("job", "c1", 200)
			w.Orders = []*Order{reserved, job}
			rule := dispatcherRule()
			rule.Pick = tc.pick
			putDispatcherRule(t, w, rule)
			w.stepDispatcher()
			if job.AssignedCar != tc.want {
				t.Fatalf("picked %s, want %s", job.AssignedCar, tc.want)
			}
			job.State, job.AssignedCar = OrderPending, ""
			reserved.State = OrderDone
			two.Pos, two.Battery = one.Pos, one.Battery
			w.Cars[0], w.Cars[1] = w.Cars[1], w.Cars[0]
			w.stepDispatcher()
			if job.AssignedCar != "car_1" {
				t.Fatalf("tie picked %s", job.AssignedCar)
			}
		})
	}
}

func TestDispatcherFirstMatchAndConservativeDecline(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*World, *Order)
		want   OrderState
	}{
		{"feasible", func(*World, *Order) {}, OrderAssigned},
		{"full", func(w *World, o *Order) { w.Cars[0].cargoBoxes = w.Cars[0].Class.Capacity }, OrderPending},
		{"not automatic", func(w *World, o *Order) { w.Cars[0].AutoRun = false }, OrderDeclined},
		{"oversized", func(w *World, o *Order) { o.Quantity = 3 }, OrderDeclined},
		{"too late", func(w *World, o *Order) { o.DeadlineQuoted = true; o.DeadlineTick = w.Tick + 1 }, OrderDeclined},
		{"fresh quote", func(w *World, o *Order) { o.DeadlineTick = w.Tick + 1 }, OrderAssigned},
		{"unreachable", func(w *World, o *Order) { w.City.Customers[0].Pos = Position{0, 0} }, OrderDeclined},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := dispatcherWorld(t)
			rule := dispatcherRule()
			rule.AutoDecline = true
			putDispatcherRule(t, w, rule)
			job := automationOrder("job", "c1", 100)
			w.Orders = []*Order{job}
			tc.change(w, job)
			w.stepDispatcher()
			if job.State != tc.want {
				t.Fatalf("state %s, want %s", job.State, tc.want)
			}
			if tc.want == OrderDeclined && w.Rules[0].DeclinedThisMonth != 1 {
				t.Fatal("decline counter missing")
			}
		})
	}
	w := dispatcherWorld(t)
	first := dispatcherRule()
	first.Classes = []string{"scooter"}
	first.Priority = 0
	putDispatcherRule(t, w, first)
	second := dispatcherRule()
	second.Priority = 1
	second.AutoDecline = true
	putDispatcherRule(t, w, second)
	job := automationOrder("job", "c1", 1)
	job.DeadlineQuoted = true
	w.Orders = []*Order{job}
	w.stepDispatcher()
	if job.State != OrderPending {
		t.Fatal("fell through first matching rule")
	}
	w.Rules[0].Enabled = false
	w.stepDispatcher()
	if job.State != OrderDeclined {
		t.Fatal("disabled rule still intercepted job")
	}
}

func TestDispatcherSaveContinuationAndMonthCounters(t *testing.T) {
	w := dispatcherWorld(t)
	rule := dispatcherRule()
	rule.Kinds = []string{"standard"}
	putDispatcherRule(t, w, rule)
	w.Orders = []*Order{automationOrder("saved", "c1", 100)}
	w.Advance()
	if w.Rules[0].AssignedThisMonth != 1 || w.Orders[0].State == OrderPending {
		t.Fatal("dispatcher phase did not run before autopilot")
	}
	encoded, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var state SavedState
	if err := json.Unmarshal(encoded, &state); err != nil {
		t.Fatal(err)
	}
	restored := dispatcherWorld(t)
	if err := restored.ImportState(state); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(restored.ExportState())
	if err != nil || !bytes.Equal(encoded, again) {
		t.Fatalf("save round trip changed: %v", err)
	}
	state.Rules[0].Kinds[0] = "bulk"
	if restored.Rules[0].Kinds[0] != "standard" {
		t.Fatal("import aliases rules")
	}
	cloned := cloneDispatchRules(restored.Rules)
	cloned[0].Kinds[0] = "bulk"
	if restored.Rules[0].Kinds[0] != "standard" {
		t.Fatal("clone aliases rules")
	}
	for range 8 {
		w.Advance()
		restored.Advance()
	}
	a, _ := json.Marshal(w.ExportState())
	b, _ := json.Marshal(restored.ExportState())
	if !bytes.Equal(a, b) {
		t.Fatal("save continuation diverged")
	}
	restored.Tick = int64(restored.ticksPerMonth)
	before := restored.Rules[0]
	view := restored.DispatchRules()
	if view[0].AssignedThisMonth != 0 || !reflect.DeepEqual(before, restored.Rules[0]) {
		t.Fatal("new-month read modified save or showed old counters")
	}
	restored.countDispatch(&restored.Rules[0], true)
	if restored.Rules[0].AssignedThisMonth != 0 || restored.Rules[0].DeclinedThisMonth != 1 || restored.Rules[0].CounterMonth != 1 {
		t.Fatal("month counter rollover wrong")
	}
}

func TestDispatcherTickRequiresBothLicencesAndMechanics(t *testing.T) {
	for _, disable := range []func(*World){
		func(w *World) { delete(w.Licenses, string(LicenseDispatcher)) },
		func(w *World) { delete(w.Licenses, string(LicenseRoutePlanner)) },
		func(w *World) { w.automationCfg.MaxRules = 0 },
		func(w *World) {
			w.tiers = []TierConfig{{ID: "locked"}}
			w.unlocked = map[Mechanic]bool{MechRoutePlanner: true}
		},
		func(w *World) {
			w.tiers = []TierConfig{{ID: "locked"}}
			w.unlocked = map[Mechanic]bool{MechDispatcher: true}
		},
	} {
		w := dispatcherWorld(t)
		putDispatcherRule(t, w, dispatcherRule())
		job := automationOrder("job", "c1", 100)
		w.Orders = []*Order{job}
		disable(w)
		w.stepDispatcher()
		if job.State != OrderPending || w.Rules[0].AssignedThisMonth != 0 {
			t.Fatal("dispatcher ran while a prerequisite was absent or locked")
		}
	}
}
