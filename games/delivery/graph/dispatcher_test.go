package graph

import (
	"encoding/json"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
)

func dispatcherAPIConfig(t *testing.T) *engine.CityConfig {
	t.Helper()
	cfg := reputationCalendarConfig(t)
	cfg.StartMoney = 5000
	cfg.Automation = &engine.AutomationConfig{
		RoutePlannerPrice: 100, RoutePlannerPerDay: 1, RechargeTo: 0.9, ChargeMargin: 2,
		DispatcherPrice: 200, DispatcherPerDay: 2, MaxRules: 2,
	}
	return cfg
}

func TestDispatcherRuleMutationsAPI(t *testing.T) {
	ts, mgr := newReputationCalendarServer(t, dispatcherAPIConfig(t))
	token := createSession(t, ts, "rules-api", 17)
	vars := map[string]any{"t": token, "r": map[string]any{
		"priority": 3, "enabled": true, "kinds": []string{"STANDARD"}, "districts": []string{"service"},
		"maxBoxes": 4, "minPay": 10, "classes": []string{"scooter"}, "pick": "NEAREST", "autoDecline": false,
	}}
	upsert := `mutation($t: String, $r: RuleInput!) { upsertRule(id: "rules-api", rule: $r, ownerToken: $t) { seed startingMoney rules { id priority enabled kinds districts maxBoxes minPay classes pick autoDecline assignedThisMonth declinedThisMonth } } }`
	res := query(t, ts, upsert, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "CONFLICT" {
		t.Fatalf("unlicensed upsert: %+v", res)
	}
	mustQuery(t, ts, `mutation($t: String) { buyLicense(id: "rules-api", license: DISPATCHER, ownerToken: $t) { licenses } }`, vars, nil)
	type policy struct {
		ID                                   string
		Priority                             int
		Enabled                              bool
		Kinds, Districts, Classes            []string
		MaxBoxes, MinPay                     int
		Pick                                 string
		AutoDecline                          bool
		AssignedThisMonth, DeclinedThisMonth int
	}
	type snapshot struct {
		Seed          string
		StartingMoney int
		Rules         []policy
	}
	var out struct{ UpsertRule snapshot }
	mustQuery(t, ts, upsert, vars, &out)
	if out.UpsertRule.Seed != "17" || out.UpsertRule.StartingMoney != 5000 || len(out.UpsertRule.Rules) != 1 {
		t.Fatalf("metadata/rules: %+v", out)
	}
	first := out.UpsertRule.Rules[0]
	if first.ID == "" || first.Pick != "NEAREST" || first.MaxBoxes != 4 || first.AssignedThisMonth != 0 || len(first.Kinds) != 1 || first.Kinds[0] != "STANDARD" {
		t.Fatalf("rule conversion: %+v", first)
	}
	input := vars["r"].(map[string]any)
	input["id"], input["priority"], input["pick"] = first.ID, 1, "MOST_BATTERY"
	mustQuery(t, ts, upsert, vars, &out)
	if len(out.UpsertRule.Rules) != 1 || out.UpsertRule.Rules[0].Pick != "MOST_BATTERY" {
		t.Fatalf("update duplicated/lost rule: %+v", out)
	}
	input["minPay"] = -1
	res = query(t, ts, upsert, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "INVALID_ARGUMENT" {
		t.Fatalf("bad rule: %+v", res)
	}
	input["minPay"] = 10
	vars["t"] = "wrong"
	res = query(t, ts, upsert, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "FORBIDDEN" {
		t.Fatalf("ownership: %+v", res)
	}
	vars["t"] = token
	delete(input, "id")
	input["priority"] = 8
	mustQuery(t, ts, upsert, vars, &out)
	second := out.UpsertRule.Rules[1].ID
	res = query(t, ts, upsert, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "LIMIT_REACHED" {
		t.Fatalf("rule cap: %+v", res)
	}
	vars["ids"] = []string{first.ID, first.ID}
	reorder := `mutation($t: String, $ids: [ID!]!) { reorderRules(id: "rules-api", ids: $ids, ownerToken: $t) { rules { id priority } } }`
	res = query(t, ts, reorder, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "INVALID_ARGUMENT" {
		t.Fatalf("bad reorder: %+v", res)
	}
	vars["ids"] = []string{second, first.ID}
	var ordered struct{ ReorderRules snapshot }
	mustQuery(t, ts, reorder, vars, &ordered)
	if ordered.ReorderRules.Rules[0].ID != second || ordered.ReorderRules.Rules[1].Priority != 1 {
		t.Fatalf("reorder: %+v", ordered)
	}
	vars["rid"] = first.ID
	var deleted struct{ DeleteRule snapshot }
	remove := `mutation($t: String, $rid: ID!) { deleteRule(id: "rules-api", ruleId: $rid, ownerToken: $t) { rules { id } } }`
	mustQuery(t, ts, remove, vars, &deleted)
	if len(deleted.DeleteRule.Rules) != 1 || deleted.DeleteRule.Rules[0].ID != second {
		t.Fatalf("delete: %+v", deleted)
	}
	res = query(t, ts, remove, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "NOT_FOUND" {
		t.Fatalf("delete missing: %+v", res)
	}
	sess, _ := mgr.Get("rules-api")
	sess.Do(func(w *engine.World) { w.EndRun(engine.EndRetired) })
	for _, operation := range []string{upsert, reorder, remove} {
		res = query(t, ts, operation, vars)
		if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "GAME_OVER" {
			t.Fatalf("post-run mutation: %+v", res)
		}
	}
}

func TestDispatcherRuleAndExactEconomyConversions(t *testing.T) {
	id := "rule_8"
	for _, pick := range []model.DispatchPick{model.DispatchPick("NEAREST"), model.DispatchPick("LEAST_LOADED"), model.DispatchPick("MOST_BATTERY")} {
		if !pick.IsValid() {
			t.Fatalf("bad pick %s", pick)
		}
		rule := engineDispatchRule(model.RuleInput{ID: &id, Priority: 2, Enabled: true, Kinds: []model.OrderKind{model.OrderKind("BULK")}, Pick: pick, MaxBoxes: 20, MinPay: 50, AutoDecline: true})
		if rule.ID != id || rule.Kinds[0] != "bulk" || rule.MaxBoxes != 20 || !rule.AutoDecline {
			t.Fatalf("rule input: %+v", rule)
		}
		out := snapshotFrom(session.Snapshot{
			Seed: "18446744073709551615", StartingMoney: 500,
			Rules:   []session.DispatchRuleView{{ID: id, Priority: 2, Enabled: true, Kinds: rule.Kinds, Pick: rule.Pick, AssignedThisMonth: 7, DeclinedThisMonth: 3}},
			Economy: &session.EconomyView{WagePerDay: 11, MaintenancePerDay: 7, RentPerMonth: 13, AutomationPerDay: 3, DaysPerMonth: 30},
		})
		if out.Seed != "18446744073709551615" || out.StartingMoney != 500 || out.Rules[0].Pick != pick || out.Rules[0].AssignedThisMonth != 7 || out.Rules[0].DeclinedThisMonth != 3 || out.Rules[0].Classes == nil || out.Rules[0].Districts == nil {
			t.Fatalf("snapshot metadata/rules: %+v", out)
		}
		if e := out.Economy; e.WagePerDay != 11 || e.MaintenancePerDay != 7 || e.RentPerMonth != 13 || e.AutomationPerDay != 3 || e.DaysPerMonth != 30 {
			t.Fatalf("exact economy: %+v", e)
		}
	}
	if out := snapshotFrom(session.Snapshot{}); out.Rules == nil {
		t.Fatal("empty rules must not be null")
	}
}

func TestDispatcherSnapshotUsesUnsignedSeedAndIsolatedRules(t *testing.T) {
	cfg := dispatcherAPIConfig(t)
	city, err := engine.NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.Seed = ^uint64(0)
	if err := w.BuyLicense(engine.LicenseDispatcher); err != nil {
		t.Fatal(err)
	}
	if err := w.UpsertRule(engine.DispatchRule{Enabled: true, Kinds: []string{"standard"}, Pick: "nearest"}); err != nil {
		t.Fatal(err)
	}
	snap := session.BuildSnapshot(w)
	if snap.Seed != "18446744073709551615" || snap.StartingMoney != cfg.StartMoney {
		t.Fatalf("metadata: %s/%d", snap.Seed, snap.StartingMoney)
	}
	snap.Rules[0].Kinds[0] = "bulk"
	if w.Rules[0].Kinds[0] != "standard" {
		t.Fatal("snapshot aliases saved policy")
	}
	raw, err := json.Marshal(snap.Rules[0])
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["assigned_this_month"]; !ok {
		t.Fatalf("JSON counters missing: %s", raw)
	}
	if _, ok := fields["CounterMonth"]; ok {
		t.Fatal("private counter epoch leaked")
	}
}
