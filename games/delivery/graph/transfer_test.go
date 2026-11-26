package graph

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

const transferMutation = `mutation ($id: ID!, $order: ID!, $car: ID!, $token: String) {
	transferOrder(id: $id, orderId: $order, toCarId: $car, ownerToken: $token) {
		tick
		cars { id cargo load freeBoxes }
		orders(state: [PICKED_UP]) { id state assignedCar deadlineTick }
		events { tick type carId message }
	}
}`

func TestTransferOrderMutation(t *testing.T) {
	cfg := reputationCalendarConfig(t)
	cfg.Calendar = nil
	cfg.StartMoney = 10000
	cfg.Tiers = []engine.TierConfig{{ID: "hub", Title: "Hub and spoke", Unlocks: []string{string(engine.MechTransfer)}}}
	cfg.OrderKinds = map[engine.OrderKind]engine.OrderKindConfig{
		engine.KindStandard: {Weight: engine.Curve{Base: 1, Min: 1, Max: 1}, MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1},
	}
	ts, mgr := newReputationCalendarServer(t, cfg)
	token := createSession(t, ts, "transfer", 7)
	advanceTicks(t, mgr, "transfer", 1)
	sess, _ := mgr.Get("transfer")
	var orderID, fromID, toID string
	var deadline int64
	sess.Do(func(w *engine.World) {
		if len(w.Orders) == 0 {
			t.Fatal("no first order")
		}
		o := w.Orders[0]
		from := w.Cars[0]
		depot := w.City.Depots[0]
		to, err := w.BuyCar("scooter", depot.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.AssignOrder(o.ID, from.ID); err != nil {
			t.Fatal(err)
		}
		for _, kitchen := range w.City.Kitchens {
			if kitchen.ID == o.KitchenID {
				from.Pos = kitchen.Pos
				break
			}
		}
		from.Pos.X--
		if !w.City.Walkable(from.Pos) {
			t.Fatal("fixture kitchen needs a walkable western approach")
		}
		o.ReadyTick = w.Tick
		if err := w.QueueMove(from.ID, engine.East); err != nil {
			t.Fatal(err)
		}
		w.Advance()
		if o.State != engine.OrderPickedUp {
			t.Fatalf("fixture pickup = %s", o.State)
		}
		from.Pos, to.Pos = depot.Pos, depot.Pos
		orderID, fromID, toID, deadline = o.ID, from.ID, to.ID, o.DeadlineTick
	})
	before := sess.Snapshot()
	vars := map[string]any{"id": "transfer", "order": orderID, "car": toID}
	for _, credential := range []any{nil, "wrong-token"} {
		vars["token"] = credential
		if code := cityErrCode(query(t, ts, transferMutation, vars)); code != codeForbidden {
			t.Fatalf("unauthorized transfer code = %q, want %s", code, codeForbidden)
		}
	}
	if got := sess.Snapshot(); got.Orders[0].AssignedCar != before.Orders[0].AssignedCar {
		t.Fatal("unauthorized handoff changed assignment")
	}
	vars["token"] = token
	var out struct {
		TransferOrder struct {
			Tick int64
			Cars []struct {
				ID              string
				Cargo           []string
				Load, FreeBoxes int
			}
			Orders []struct {
				ID, State, AssignedCar string
				DeadlineTick           int64
			}
			Events []struct {
				Tick                 int64
				Type, CarID, Message string
			}
		}
	}
	mustQuery(t, ts, transferMutation, vars, &out)
	got := out.TransferOrder
	if got.Tick != before.Tick {
		t.Fatal("transfer advanced the clock")
	}
	found := false
	for _, order := range got.Orders {
		if order.ID == orderID {
			found = true
			if order.State != "PICKED_UP" || order.AssignedCar != toID || order.DeadlineTick != deadline {
				t.Fatalf("transferred order = %+v", order)
			}
		}
	}
	if !found {
		t.Fatal("transferred order missing from snapshot")
	}
	for _, car := range got.Cars {
		if car.ID == fromID && (car.Load != 0 || len(car.Cargo) != 0) {
			t.Fatalf("source still loaded: %+v", car)
		}
		if car.ID == toID && (car.Load != 1 || len(car.Cargo) != 1 || car.Cargo[0] != orderID) {
			t.Fatalf("receiver cargo = %+v", car)
		}
	}
	found = false
	for _, event := range got.Events {
		if event.Type == engine.EventTransfer && event.CarID == toID && event.Tick == got.Tick {
			found = true
		}
	}
	if !found {
		t.Fatal("transfer event missing from snapshot")
	}
	vars["order"] = "missing"
	if code := cityErrCode(query(t, ts, transferMutation, vars)); code != codeNotFound {
		t.Fatalf("missing order code = %q", code)
	}
	mustQuery(t, ts, `mutation($id: ID!, $token: String) { retire(id: $id, ownerToken: $token) { runOver } }`, vars, nil)
	if code := cityErrCode(query(t, ts, transferMutation, vars)); code != codeGameOver {
		t.Fatalf("retired transfer code = %q, want %s", code, codeGameOver)
	}
}

func TestTransferOrderMutationLocked(t *testing.T) {
	ts := newTestServer(t)
	token := createSession(t, ts, "locked-transfer", 7)
	vars := map[string]any{"id": "locked-transfer", "order": "missing", "car": "missing", "token": token}
	if code := cityErrCode(query(t, ts, transferMutation, vars)); code != codeConflict {
		t.Fatalf("locked transfer code = %q, want %s", code, codeConflict)
	}
}
