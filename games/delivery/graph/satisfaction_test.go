package graph

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

const satisfactionFields = `tick customers { id satisfaction churned churnedUntil }
	city { customers { id } kitchens { id satisfaction churned churnedUntil } }
	ledger { money cashEntries { kind category amount } }`

const winBackMutation = `mutation ($id: ID!, $customer: ID!, $token: String) {
	winBackCustomer(id: $id, customerId: $customer, ownerToken: $token) {
		` + satisfactionFields + `
	}
}`

type satisfactionCustomer struct {
	ID           string
	Satisfaction *float64
	Churned      bool
	ChurnedUntil *int64
}

type satisfactionSnapshot struct {
	Tick      int64
	Customers []satisfactionCustomer
	City      struct {
		Customers []struct{ ID string }
		Kitchens  []satisfactionCustomer
	}
	Ledger struct {
		Money       int
		CashEntries []struct {
			Kind, Category string
			Amount         int
		}
	}
}

// A private settings block makes one decline sufficient to churn. Authored map
// files stay untouched; tiered fixtures retain their existing mechanic locks.
func newSatisfactionTestServer(t *testing.T, tiered bool, funds int) (*httptest.Server, *session.Manager) {
	t.Helper()
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.StartMoney = funds
	cfg.Satisfaction = &engine.SatisfactionConfig{
		Start: 60, OnTime: 4, Late: -6, Expired: -15, Declined: -50, Spoiled: -15,
		DriftEveryTicks: 120, FrequencyAtZero: 1.6, FrequencyAt100: 0.7,
		TipMax: 0.25, ChurnBelow: 15, ChurnTicks: 1200,
		ReturnSatisfaction: 40, WinBackPrice: 150,
	}
	if !tiered {
		// No authored ladder: derive one that unlocks the satisfaction block
		// injected above, so a single decline reaches the churn threshold.
		cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "city.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	pool := pgtest.Pool(t)
	catalog, err := cityconfig.Open(cityconfig.Options{BuiltinDir: dir, DefaultCityID: "city", Pool: pool})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := session.NewManager(catalog, pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	ts := httptest.NewServer(testHandler(mgr, catalog))
	t.Cleanup(ts.Close)
	return ts, mgr
}

func readSatisfaction(t *testing.T, ts *httptest.Server, id string) satisfactionSnapshot {
	t.Helper()
	var out struct{ Session satisfactionSnapshot }
	mustQuery(t, ts, `query ($id: ID!) { session(id: $id) { `+satisfactionFields+` } }`, map[string]any{"id": id}, &out)
	return out.Session
}

func churnSatisfactionCustomer(t *testing.T, ts *httptest.Server, mgr *session.Manager, id, token string) string {
	t.Helper()
	advanceTicks(t, mgr, id, 1)
	sess, ok := mgr.Get(id)
	if !ok {
		t.Fatal("session not loaded")
	}
	orders := sess.Snapshot().Orders
	if len(orders) == 0 {
		t.Fatal("no initial order")
	}
	customerID := orders[0].CustomerID
	for _, order := range orders {
		if order.CustomerID == customerID {
			mustQuery(t, ts, declineMutation, map[string]any{"id": id, "order": order.ID, "token": token}, nil)
		}
	}
	return customerID
}

func findSatisfactionCustomer(t *testing.T, customers []satisfactionCustomer, id string) satisfactionCustomer {
	t.Helper()
	for _, c := range customers {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("customer %q missing from relationships", id)
	return satisfactionCustomer{}
}

func TestSatisfactionCustomerSnapshotAndWinBack(t *testing.T) {
	ts, mgr := newSatisfactionTestServer(t, false, 300)
	token := createSession(t, ts, "relationships", 5)
	initial := readSatisfaction(t, ts, "relationships")
	if len(initial.Customers) == 0 || len(initial.City.Customers) != 0 {
		t.Fatalf("idle relationships = %+v, map markers = %+v", initial.Customers, initial.City.Customers)
	}
	sess, _ := mgr.Get("relationships")
	visible := map[string]bool{}
	sess.Do(func(w *engine.World) {
		for _, c := range w.City.Customers {
			if !w.City.IsHidden(c.Pos) {
				visible[c.ID] = true
			}
		}
	})
	if len(initial.Customers) != len(visible) {
		t.Fatalf("relationships = %d, revealed customers = %d", len(initial.Customers), len(visible))
	}
	for _, c := range initial.Customers {
		if !visible[c.ID] || c.Satisfaction == nil || *c.Satisfaction != 60 || c.Churned || c.ChurnedUntil != nil {
			t.Fatalf("initial relationship = %+v", c)
		}
	}
	for _, k := range initial.City.Kitchens {
		if k.Satisfaction != nil || k.Churned || k.ChurnedUntil != nil {
			t.Fatalf("kitchen has relationship state: %+v", k)
		}
	}
	customerID := churnSatisfactionCustomer(t, ts, mgr, "relationships", token)
	churned := readSatisfaction(t, ts, "relationships")
	c := findSatisfactionCustomer(t, churned.Customers, customerID)
	if c.Satisfaction == nil || *c.Satisfaction != 10 || !c.Churned || c.ChurnedUntil == nil || *c.ChurnedUntil != churned.Tick+1200 {
		t.Fatalf("churned relationship = %+v at tick %d", c, churned.Tick)
	}
	for _, marker := range churned.City.Customers {
		if marker.ID == customerID {
			t.Fatal("churned customer remains an active-order map marker")
		}
	}
	var out struct{ WinBackCustomer satisfactionSnapshot }
	vars := map[string]any{"id": "relationships", "customer": customerID, "token": token}
	mustQuery(t, ts, winBackMutation, vars, &out)
	returned := findSatisfactionCustomer(t, out.WinBackCustomer.Customers, customerID)
	if returned.Satisfaction == nil || *returned.Satisfaction != 40 || returned.Churned || returned.ChurnedUntil != nil {
		t.Fatalf("paid return = %+v", returned)
	}
	if out.WinBackCustomer.Ledger.Money != churned.Ledger.Money-150 {
		t.Fatalf("win-back money = %d, before %d", out.WinBackCustomer.Ledger.Money, churned.Ledger.Money)
	}
	entries := out.WinBackCustomer.Ledger.CashEntries
	if len(entries) == 0 || entries[0].Kind != "WIN_BACK" || entries[0].Category != "OTHER" || entries[0].Amount != -150 {
		t.Fatalf("win-back cash rows = %+v", entries)
	}
	if code := cityErrCode(query(t, ts, winBackMutation, vars)); code != codeConflict {
		t.Fatalf("repeat win-back code = %q", code)
	}
	vars["customer"] = "missing-customer"
	if code := cityErrCode(query(t, ts, winBackMutation, vars)); code != codeNotFound {
		t.Fatalf("unknown customer code = %q", code)
	}
}

func TestWinBackAuthorizationAndRunOver(t *testing.T) {
	ts, mgr := newSatisfactionTestServer(t, false, 300)
	token := createSession(t, ts, "winauth", 5)
	customerID := churnSatisfactionCustomer(t, ts, mgr, "winauth", token)
	before := readSatisfaction(t, ts, "winauth")
	vars := map[string]any{"id": "winauth", "customer": customerID}
	for _, credential := range []any{nil, "wrong-token"} {
		vars["token"] = credential
		if code := cityErrCode(query(t, ts, winBackMutation, vars)); code != codeForbidden {
			t.Fatalf("unauthorized win-back code = %q", code)
		}
	}
	after := readSatisfaction(t, ts, "winauth")
	if after.Ledger.Money != before.Ledger.Money || !findSatisfactionCustomer(t, after.Customers, customerID).Churned {
		t.Fatal("unauthorized win-back changed state")
	}
	vars["token"] = token
	mustQuery(t, ts, `mutation ($id: ID!, $token: String) { retire(id: $id, ownerToken: $token) { runOver } }`, vars, nil)
	if code := cityErrCode(query(t, ts, winBackMutation, vars)); code != "GAME_OVER" {
		t.Fatalf("retired win-back code = %q", code)
	}
}

func TestWinBackLockedAndInsufficientFunds(t *testing.T) {
	for _, tiered := range []bool{false, true} {
		name := "insufficient"
		if tiered {
			name = "locked"
		}
		t.Run(name, func(t *testing.T) {
			ts, mgr := newSatisfactionTestServer(t, tiered, 0)
			token := createSession(t, ts, name, 5)
			before := readSatisfaction(t, ts, name)
			if len(before.Customers) == 0 {
				t.Fatal("no revealed customers")
			}
			customerID := before.Customers[0].ID
			if tiered {
				for _, c := range before.Customers {
					if c.Satisfaction != nil || c.Churned || c.ChurnedUntil != nil {
						t.Fatalf("locked relationship = %+v", c)
					}
				}
			} else {
				customerID = churnSatisfactionCustomer(t, ts, mgr, name, token)
			}
			res := query(t, ts, winBackMutation, map[string]any{"id": name, "customer": customerID, "token": token})
			if code := cityErrCode(res); code != codeConflict {
				t.Fatalf("%s win-back code = %q", name, code)
			}
			after := readSatisfaction(t, ts, name)
			if after.Ledger.Money != 0 || (!tiered && !findSatisfactionCustomer(t, after.Customers, customerID).Churned) {
				t.Fatalf("failed win-back changed state: %+v", after)
			}
		})
	}
}

func TestSatisfactionCashEnums(t *testing.T) {
	for _, pair := range []struct {
		kind     engine.CashEntryKind
		category model.CashCategory
	}{
		{engine.CashTip, model.CashCategoryDeliveryIncome},
		{engine.CashWinBack, model.CashCategoryOther},
	} {
		rows := cashEntriesFrom([]session.CashEntryView{{Kind: string(pair.kind), Category: string(pair.kind.Category())}})
		if len(rows) != 1 || !rows[0].Kind.IsValid() || rows[0].Category != pair.category {
			t.Fatalf("cash conversion for %q = %+v", pair.kind, rows)
		}
	}
}
