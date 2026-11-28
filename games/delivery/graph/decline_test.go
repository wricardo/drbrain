package graph

import (
	"context"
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

const declineMutation = `mutation ($id: ID!, $order: ID!, $token: String) {
	declineOrder(id: $id, orderId: $order, ownerToken: $token) {
		tick
		orders(state: [DECLINED]) { id state declinedTick }
		openOrders { id }
		live: orders(includeFinished: false) { id }
		ledger { declinedOrders expiredOrders money reputation }
	}
}`

// A private copy exercises decline without enabling it in any shipped city's
// progression ladder.
func newDeclineTestServer(t *testing.T) (*httptest.Server, *session.Manager) {
	t.Helper()
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.OrderKinds = map[engine.OrderKind]engine.OrderKindConfig{
		engine.KindStandard: {Weight: engine.Curve{Base: 1, Min: 1, Max: 1}, MinSize: 1, MaxSize: 3, DeadlineMult: 1, PayMult: 1},
	}
	cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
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

func TestDeclineOrderMutation(t *testing.T) {
	ts, mgr := newDeclineTestServer(t)
	for _, assigned := range []bool{false, true} {
		name := "pending"
		if assigned {
			name = "assigned"
		}
		t.Run(name, func(t *testing.T) {
			token := createSession(t, ts, name, 5)
			advanceTicks(t, mgr, name, 1)
			sess, ok := mgr.Get(name)
			if !ok {
				t.Fatal("session not loaded")
			}
			before := sess.Snapshot()
			if len(before.Orders) == 0 {
				t.Fatal("no first order")
			}
			orderID := before.Orders[0].ID
			if assigned {
				mustQuery(t, ts, `mutation ($id: ID!, $order: ID!, $token: String) {
					assignOrder(id: $id, orderId: $order, carId: "car_1", ownerToken: $token) { tick }
				}`, map[string]any{"id": name, "order": orderID, "token": token}, nil)
			}
			var out struct {
				DeclineOrder struct {
					Tick   int
					Orders []struct {
						ID, State    string
						DeclinedTick int
					}
					OpenOrders, Live []struct{ ID string }
					Ledger           struct {
						DeclinedOrders, ExpiredOrders, Money int
						Reputation                           float64
					}
				}
			}
			vars := map[string]any{"id": name, "order": orderID, "token": token}
			mustQuery(t, ts, declineMutation, vars, &out)
			got := out.DeclineOrder
			if len(got.Orders) != 1 || got.Orders[0].ID != orderID || got.Orders[0].State != "DECLINED" || got.Orders[0].DeclinedTick != got.Tick {
				t.Fatalf("declined orders = %+v at tick %d", got.Orders, got.Tick)
			}
			for _, orders := range [][]struct{ ID string }{got.OpenOrders, got.Live} {
				for _, order := range orders {
					if order.ID == orderID {
						t.Fatal("declined order remains actionable")
					}
				}
			}
			if got.Ledger.DeclinedOrders != 1 || got.Ledger.ExpiredOrders != before.Ledger.ExpiredOrders || got.Ledger.Money != before.Ledger.Money || got.Ledger.Reputation != 2.5 {
				t.Fatalf("decline ledger = %+v, before %+v", got.Ledger, before.Ledger)
			}
			if code := cityErrCode(query(t, ts, declineMutation, vars)); code != codeConflict {
				t.Fatalf("repeat decline code = %q, want %s", code, codeConflict)
			}
			var nearby struct {
				CarView struct{ NearbyOrders []struct{ ID string } }
			}
			mustQuery(t, ts, `query ($id: ID!) { carView(id: $id, carId: "car_1", radius: 50) { nearbyOrders { id } } }`, map[string]any{"id": name}, &nearby)
			for _, order := range nearby.CarView.NearbyOrders {
				if order.ID == orderID {
					t.Fatal("declined order remains in nearbyOrders")
				}
			}
		})
	}
}

func TestDeclineOrderMutationAuthorizationAndRunOver(t *testing.T) {
	ts, mgr := newDeclineTestServer(t)
	token := createSession(t, ts, "authdecline", 5)
	advanceTicks(t, mgr, "authdecline", 1)
	sess, _ := mgr.Get("authdecline")
	before := sess.Snapshot()
	if len(before.Orders) == 0 {
		t.Fatal("no first order")
	}
	vars := map[string]any{"id": "authdecline", "order": before.Orders[0].ID}
	for _, credential := range []any{nil, "wrong-token"} {
		vars["token"] = credential
		if code := cityErrCode(query(t, ts, declineMutation, vars)); code != codeForbidden {
			t.Fatalf("unauthorized decline code = %q, want %s", code, codeForbidden)
		}
	}
	if got := sess.Snapshot(); got.Ledger.DeclinedOrders != 0 || got.Orders[0].State != before.Orders[0].State {
		t.Fatalf("unauthorized decline changed state: %+v", got.Orders)
	}
	vars["token"] = token
	mustQuery(t, ts, `mutation ($id: ID!, $token: String) { retire(id: $id, ownerToken: $token) { runOver } }`, vars, nil)
	if code := cityErrCode(query(t, ts, declineMutation, vars)); code != "GAME_OVER" {
		t.Fatalf("retired decline code = %q, want GAME_OVER", code)
	}
}

func TestDeclineOrderMutationLockedInShippedCity(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	token := createSession(t, ts, "lockeddecline", 5)
	advanceTicks(t, mgr, "lockeddecline", 1)
	sess, _ := mgr.Get("lockeddecline")
	before := sess.Snapshot()
	if len(before.Orders) == 0 {
		t.Fatal("no first order")
	}
	res := query(t, ts, declineMutation, map[string]any{"id": "lockeddecline", "order": before.Orders[0].ID, "token": token})
	if code := cityErrCode(res); code != codeConflict {
		t.Fatalf("locked decline code = %q, want %s", code, codeConflict)
	}
	if got := sess.Snapshot(); got.Ledger.DeclinedOrders != 0 || got.Orders[0].State != before.Orders[0].State {
		t.Fatalf("locked decline changed state: %+v", got.Orders)
	}
}

func TestDeclinedOrderViewAndFilters(t *testing.T) {
	snap := snapshotFrom(session.Snapshot{
		Orders: []session.OrderView{{ID: "declined", State: string(engine.OrderDeclined), DeclinedTick: 7}, {ID: "pending", State: string(engine.OrderPending)}},
		Ledger: session.LedgerView{DeclinedOrders: 1},
	})
	if snap.Orders[0].State != model.OrderStateDeclined || snap.Orders[0].DeclinedTick != 7 || snap.Orders[1].DeclinedTick != 0 || snap.Ledger.DeclinedOrders != 1 {
		t.Fatalf("decline view = %+v, ledger %+v", snap.Orders, snap.Ledger)
	}
	if len(snap.OpenOrders) != 1 || snap.OpenOrders[0].ID != "pending" {
		t.Fatalf("open orders = %+v", snap.OpenOrders)
	}
	r := &snapshotResolver{}
	keepFinished := false
	orders, err := r.Orders(context.Background(), snap, nil, nil, nil, &keepFinished, nil)
	if err != nil || len(orders) != 1 || orders[0].ID != "pending" {
		t.Fatalf("live orders = %+v, %v", orders, err)
	}
	snap.OpenOrders = nil
	orders, err = r.OpenOrders(context.Background(), snap)
	if err != nil || len(orders) != 1 || orders[0].ID != "pending" {
		t.Fatalf("fallback open orders = %+v, %v", orders, err)
	}
}
