package graph

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

// newFleetTestServer serves a private two-car copy of the shipped city, so a
// reassignment has a target without the test buying a vehicle first.
func newFleetTestServer(t *testing.T) (*httptest.Server, *session.Manager) {
	t.Helper()
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.InitialCars) == 0 || len(cfg.Depots) == 0 {
		t.Fatal("shipped city has no starting car or depot")
	}
	cfg.InitialCars = append(cfg.InitialCars, engine.InitialCarConfig{
		Class: cfg.InitialCars[0].Class, Name: "Scooter Two", Pos: cfg.Depots[0].Pos,
	})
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

func TestAssignOrdersIsAtomicOverGraphQL(t *testing.T) {
	ts, mgr := newFleetTestServer(t)
	token := createSession(t, ts, "atomic", 5)
	advanceTicks(t, mgr, "atomic", 1)

	var orderID, carID string
	var kitchen engine.Position
	sess, ok := mgr.Get("atomic")
	if !ok {
		t.Fatal("session is not live")
	}
	sess.Do(func(w *engine.World) {
		if len(w.Orders) == 0 || len(w.Cars) == 0 || len(w.City.Kitchens) == 0 {
			return
		}
		w.Orders[0].Quantity = 1
		orderID = w.Orders[0].ID
		carID = w.Cars[0].ID
		kitchen = w.City.Kitchens[0].Pos
	})
	if orderID == "" || carID == "" {
		t.Fatal("world has no order, car or kitchen")
	}

	fail := `mutation ($id: ID!, $token: String, $order: ID!, $car: ID!) {
		assignOrders(id: $id, ownerToken: $token, assignments: [
			{orderId: $order, carId: $car},
			{orderId: "missing", carId: $car}
		]) { tick }
	}`
	res := query(t, ts, fail, map[string]any{"id": "atomic", "token": token, "order": orderID, "car": carID})
	if code := cityErrCode(res); code != codeNotFound {
		t.Fatalf("failed batch code = %q, want %s (%v)", code, codeNotFound, res.Errors)
	}
	var after struct {
		Session struct {
			OpenOrders []struct {
				ID          string
				AssignedCar *string
			}
		}
	}
	mustQuery(t, ts, `query ($id: ID!) {
		session(id: $id) { openOrders { id assignedCar } }
	}`, map[string]any{"id": "atomic"}, &after)
	seen := false
	for _, o := range after.Session.OpenOrders {
		if o.ID == orderID {
			seen = true
			if o.AssignedCar != nil {
				t.Fatalf("failed batch left the order assigned to %q", *o.AssignedCar)
			}
		}
	}
	if !seen {
		t.Fatal("failed batch removed the order from the open queue")
	}

	assign := `mutation ($id: ID!, $token: String, $order: ID!, $car: ID!) {
		assignOrders(id: $id, ownerToken: $token, assignments: [{orderId: $order, carId: $car}]) {
			orders(state: [ASSIGNED]) { id deadlineTick car { id } }
		}
	}`
	var assigned struct {
		AssignOrders struct {
			Orders []struct {
				ID           string
				DeadlineTick int
				Car          *struct{ ID string }
			}
		}
	}
	mustQuery(t, ts, assign, map[string]any{"id": "atomic", "token": token, "order": orderID, "car": carID}, &assigned)
	if len(assigned.AssignOrders.Orders) != 1 || assigned.AssignOrders.Orders[0].Car == nil ||
		assigned.AssignOrders.Orders[0].Car.ID != carID {
		t.Fatalf("assignOrders result = %+v", assigned.AssignOrders.Orders)
	}
	deadline := assigned.AssignOrders.Orders[0].DeadlineTick

	var otherCar string
	sess.Do(func(w *engine.World) {
		if len(w.Cars) > 1 {
			otherCar = w.Cars[1].ID
		}
	})
	if otherCar == "" {
		t.Fatal("second car missing")
	}
	var moved struct {
		ReassignOrder struct {
			Orders []struct {
				ID           string
				DeadlineTick int
				Car          *struct{ ID string }
			}
		}
	}
	mustQuery(t, ts, `mutation ($id: ID!, $token: String, $order: ID!, $car: ID!) {
		reassignOrder(id: $id, ownerToken: $token, orderId: $order, toCarId: $car) {
			orders(state: [ASSIGNED]) { id deadlineTick car { id } }
		}
	}`, map[string]any{"id": "atomic", "token": token, "order": orderID, "car": otherCar}, &moved)
	if len(moved.ReassignOrder.Orders) != 1 || moved.ReassignOrder.Orders[0].Car == nil ||
		moved.ReassignOrder.Orders[0].Car.ID != otherCar {
		t.Fatalf("reassignOrder result = %+v", moved.ReassignOrder.Orders)
	}
	if moved.ReassignOrder.Orders[0].DeadlineTick != deadline {
		t.Fatalf("reassign moved the deadline: %d != %d", moved.ReassignOrder.Orders[0].DeadlineTick, deadline)
	}

	// A second read confirms the same snapshot the read-only queries price.
	var reads struct {
		AssignQuotes []struct {
			OrderID, CarID string
			Valid          bool
		}
		CarQuotes []struct {
			OrderID, CarID string
		}
		RouteQuote struct {
			Reachable                 bool
			Reason                    string
			Tiles, Energy, EnergyCost int
			BatteryAfter              int
		}
		SessionConfig string
	}
	mustQuery(t, ts, `query ($id: ID!, $order: ID!, $car: ID!, $x: Int!, $y: Int!) {
		assignQuotes(id: $id, orderId: $order) { orderId carId valid }
		carQuotes(id: $id, carId: $car, limit: 5) { orderId carId }
		routeQuote(id: $id, carId: $car, x: $x, y: $y) {
			reachable reason tiles energy energyCost batteryAfter
		}
		sessionConfig(id: $id)
	}`, map[string]any{"id": "atomic", "order": orderID, "car": otherCar, "x": kitchen.X, "y": kitchen.Y}, &reads)
	if len(reads.AssignQuotes) != 2 {
		t.Fatalf("assignQuotes rows = %d, want the whole fleet", len(reads.AssignQuotes))
	}
	for _, q := range reads.AssignQuotes {
		if q.OrderID != orderID || q.CarID == "" {
			t.Fatalf("assignQuotes row lost its identity: %+v", q)
		}
	}
	found := false
	for _, q := range reads.CarQuotes {
		if q.OrderID == orderID && q.CarID == otherCar {
			found = true
		}
	}
	if !found {
		t.Fatalf("carQuotes = %+v, want the order already assigned to that car", reads.CarQuotes)
	}
	if !reads.RouteQuote.Reachable || reads.RouteQuote.Tiles == 0 || reads.RouteQuote.Energy == 0 {
		t.Fatalf("routeQuote = %+v, want a reachable route to the kitchen", reads.RouteQuote)
	}
	if !strings.Contains(reads.SessionConfig, `"layout"`) {
		t.Fatalf("sessionConfig is not the city document: %.80q", reads.SessionConfig)
	}
}

func TestRouteQuoteRejectsOffGridTiles(t *testing.T) {
	ts, mgr := newFleetTestServer(t)
	createSession(t, ts, "offgrid", 7)
	advanceTicks(t, mgr, "offgrid", 1)
	var carID string
	sess, _ := mgr.Get("offgrid")
	sess.Do(func(w *engine.World) {
		if len(w.Cars) > 0 {
			carID = w.Cars[0].ID
		}
	})
	res := query(t, ts, `query ($id: ID!, $car: ID!) {
		routeQuote(id: $id, carId: $car, x: -1, y: 0) { reachable tiles }
	}`, map[string]any{"id": "offgrid", "car": carID})
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("off-grid code = %q, want %s (%v)", code, codeInvalidArgument, res.Errors)
	}
}
