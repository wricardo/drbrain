package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func batchFixture() *Snapshot {
	batch := "batch_1"
	return corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "a", Kind: "BATCH", BatchID: &batch, Quantity: 2, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 100},
		{ID: "b", Kind: "BATCH", BatchID: &batch, Quantity: 2, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 100},
	})
}

func TestBatchReservationCountsMembersExactlyOnce(t *testing.T) {
	s := batchFixture()
	r := newRouter(newGrid(s))
	if facts := analyze(s).Facts; len(facts) != 1 || !facts[0].A.OK {
		t.Fatalf("batch was not offered as one takeable reservation: %+v", facts)
	}
	if a := r.assess(s, s.OpenOrders[0]); !a.OK {
		t.Fatalf("exact-capacity batch rejected: %+v", a)
	}
	s.OpenOrders[0].State, s.OpenOrders[0].AssignedCar = "ASSIGNED", "car_a"
	if a := r.assess(s, s.OpenOrders[1]); !a.OK {
		t.Fatalf("already-reserved member counted twice: %+v", a)
	}
	s.OpenOrders[1].Quantity++
	if a := r.assess(s, s.OpenOrders[1]); a.OK {
		t.Fatal("oversized complete batch accepted")
	}
}

func TestBatchCannotMoveAwayFromPickedUpMember(t *testing.T) {
	s := batchFixture()
	s.Cars = append(s.Cars, scooter("car_b", 6))
	s.OpenOrders[0].State, s.OpenOrders[0].AssignedCar = "PICKED_UP", "car_a"
	s.OpenOrders[1].State, s.OpenOrders[1].AssignedCar = "ASSIGNED", "car_a"
	if a := newRouter(newGrid(s)).assessCars(s, s.OpenOrders[1], s.Cars[1:]); a.OK {
		t.Fatal("split a batch with cargo already aboard another car")
	}
}

func TestBatchAssignmentSurvivesUnavailableRefresh(t *testing.T) {
	s := batchFixture()
	assignments := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query string                     `json:"query"`
			Vars  map[string]json.RawMessage `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case strings.Contains(body.Query, "deliveryAssignOrder("):
			assignments++
			if string(body.Vars["o"]) != `"a"` || string(body.Vars["c"]) != `"car_a"` || string(body.Vars["t"]) != `"owner"` {
				t.Errorf("native assignment variables = %s", body.Vars)
			}
			fmt.Fprint(w, `{"data":{"deliveryAssignOrder":{"tick":100}}}`)
		case strings.Contains(body.Query, "session(id:"):
			fmt.Fprint(w, `{"errors":[{"message":"read unavailable"}]}`)
		default:
			fmt.Fprint(w, `{"data":{}}`)
		}
	}))
	defer srv.Close()
	_, err := Execute(context.Background(), NewClient(srv.URL, "session", "owner"), s,
		&Decision{TakeOrders: []string{"a", "b"}}, newFleetLedger(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if assignments != 1 || s.OpenOrders[0].State != "ASSIGNED" || s.OpenOrders[1].State != "ASSIGNED" {
		t.Fatalf("atomic assignment lost on refresh failure: calls %d, orders %+v", assignments, s.OpenOrders)
	}
}

func TestColdAssignmentsRespectActualCargo(t *testing.T) {
	for _, tc := range []struct{ name, carriedKind, newKind string }{
		{"cold_to_loaded_car", "STANDARD", "COLD"},
		{"new_work_while_cold_aboard", "COLD", "STANDARD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := corridor([]Car{scooter("car_a", 0)}, []Order{
				{ID: "aboard", Kind: tc.carriedKind, Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PICKED_UP", AssignedCar: "car_a", TicksLeft: 100},
				{ID: "new", Kind: tc.newKind, Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 100},
			})
			s.Cars[0].Load = 1
			if a := newRouter(newGrid(s)).assess(s, s.OpenOrders[1]); a.OK {
				t.Fatalf("illegal cold-chain assignment accepted: %+v", a)
			}
		})
	}
}

func TestColdTourDropsCargoBeforeAnotherPickup(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 6)}, []Order{
		{ID: "cold", Kind: "COLD", Quantity: 1, Customer: Point{ID: "c1"}, State: "PICKED_UP", AssignedCar: "car_a", TicksLeft: 100},
		{ID: "other", Kind: "STANDARD", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 100},
	})
	stops, ok := newRouter(newGrid(s)).orderStops(s.Cars[0], s.LiveOrdersFor("car_a"))
	if !ok || len(stops) != 3 || stops[0].Order != "cold" || !stops[0].Drop {
		t.Fatalf("pickup planned while cold aboard: %+v", stops)
	}
}

func TestColdCargoWindowIncludesLastSafeTick(t *testing.T) {
	old := cityRules
	t.Cleanup(func() { cityRules = old })
	cityRules = &MechanicRules{OrderKinds: map[string]KindRule{"cold": {MaxCargoTicks: 1}}}
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "cold", Kind: "COLD", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PENDING", TicksLeft: 100},
	})
	if a := newRouter(newGrid(s)).assess(s, s.OpenOrders[0]); !a.OK {
		t.Fatalf("delivery at last safe cargo tick rejected: %+v", a)
	}
	s.City.Customers[0].X = 9
	s.City.Rows[0] += "."
	if a := newRouter(newGrid(s)).assess(s, s.OpenOrders[0]); a.OK {
		t.Fatal("delivery after cargo window accepted")
	}
}

func TestScheduledTourWaitsWithoutQueueingDeparture(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "scheduled", Kind: "SCHEDULED", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", ReadyTick: 120, TicksLeft: 25},
	})
	r := newRouter(newGrid(s))
	tour := r.planTour(s.Cars[0], s.LiveOrdersFor("car_a"))
	if !tour.OK || len(tour.Moves) != 7 || tour.Pickup["scheduled"] != 20 || tour.Arrive["scheduled"] != 21 || tour.WaitTicks != 13 {
		t.Fatalf("readiness wait not preserved: %+v", tour)
	}
	s.Cars[0].X = 7
	tour = newRouter(newGrid(s)).planTour(s.Cars[0], s.LiveOrdersFor("car_a"))
	if !tour.OK || !tour.Hold || len(tour.Moves) != 0 || tour.WaitTicks != 20 {
		t.Fatalf("departed before scheduled pickup: %+v", tour)
	}
	s.OpenOrders[0].State, s.OpenOrders[0].AssignedCar, s.OpenOrders[0].TicksLeft = "PENDING", "", 20
	if a := newRouter(newGrid(s)).assess(s, s.OpenOrders[0]); a.OK {
		t.Fatal("treated a scheduled fixed deadline as extendable")
	}
}

func TestAssignmentAtKitchenWaitsForAutomaticPickup(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 7)}, []Order{
		{ID: "a", Kind: "STANDARD", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 100},
	})
	tour := newRouter(newGrid(s)).planTour(s.Cars[0], s.OpenOrders)
	if !tour.OK || !tour.Hold || len(tour.Moves) != 0 || tour.WaitTicks != 1 {
		t.Fatalf("left kitchen before pickup pass: %+v", tour)
	}
}

func TestClassAccessUsesLivePeakAndEntryOnlyRules(t *testing.T) {
	old := cityRules
	t.Cleanup(func() { cityRules = old })
	cityRules = &MechanicRules{CarClasses: map[string]AccessRule{"scooter": {}}, Layout: []string{".L."}, Legend: map[string]string{".": "road", "L": "lane"}}
	s := &Snapshot{City: City{Rows: []string{".L."}}, Tiers: []Tier{{Applied: true, Unlocks: []string{"vehicle_access"}}}}
	car := scooter("car_a", 0)
	if _, _, ok := newGrid(s).forCar(car).path(0, 0, 2, 0); ok {
		t.Fatal("class without lane access routed through lane")
	}
	car.X = 1
	if _, _, ok := newGrid(s).forCar(car).path(1, 0, 2, 0); !ok {
		t.Fatal("entry restriction trapped car already on lane")
	}
	s.Tiers[0].Applied = false
	if _, _, ok := newGrid(s).forCar(car).path(0, 0, 2, 0); !ok {
		t.Fatal("locked access mechanic blocked lane")
	}
	s.Tiers[0].Applied = true
	cityRules.CarClasses["scooter"] = AccessRule{LaneAccess: true, PeakBannedDistricts: []string{"rush"}}
	cityRules.Districts = map[string]struct {
		Rects [][4]int `json:"rects"`
	}{"rush": {Rects: [][4]int{{1, 0, 1, 0}}}}
	s.Calendar = &Calendar{IsPeak: true}
	if _, _, ok := newGrid(s).forCar(car).path(0, 0, 2, 0); ok {
		t.Fatal("peak-banned district remained passable")
	}
	s.Calendar.IsPeak = false
	if _, _, ok := newGrid(s).forCar(car).path(0, 0, 2, 0); !ok {
		t.Fatal("off-peak district remained blocked")
	}
}

func TestClosureExceptionRestoresKnownTerrainOnly(t *testing.T) {
	old := cityRules
	t.Cleanup(func() { cityRules = old })
	cityRules = &MechanicRules{CarClasses: map[string]AccessRule{"scooter": {IgnoresClosures: true}}, Layout: []string{"..."}, Legend: map[string]string{".": "road"}}
	s := &Snapshot{City: City{Rows: []string{".X."}}, Tiers: []Tier{{Applied: true, Unlocks: []string{"vehicle_access"}}}}
	car := scooter("car_a", 0)
	if _, _, ok := newGrid(s).forCar(car).path(0, 0, 2, 0); !ok {
		t.Fatal("closure-ignoring class could not use known road")
	}
	cityRules.Layout = nil
	if _, _, ok := newGrid(s).forCar(car).path(0, 0, 2, 0); ok {
		t.Fatal("unknown terrain under closure was invented")
	}
}

func TestSessionDecodesOpaqueSeedAndSpecializedFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprint(w, `{"data":{"delivery":{"session":{"id":"s","seed":"18446744073709551615","openOrders":[{"id":"a","spoilTick":120,"batchId":"b"},{"id":"terminal","state":"SPOILED","spoilTick":null,"batchId":null}],"batches":[{"id":"b","members":["a","z"],"delivered":1,"onTime":1,"bonus":7}],"modifiers":[{"id":"m","title":"M","description":"effect","stacks":2}],"calendar":{"isPeak":true,"nextPeakTick":300},"cars":[{"lastReject":"RESTRICTED"}]}}}}`)
	}))
	defer srv.Close()
	s, err := NewClient(srv.URL, "s", "owner").Session(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Seed != "18446744073709551615" || s.OpenOrders[0].SpoilTick == nil || *s.OpenOrders[0].SpoilTick != 120 || s.OpenOrders[0].BatchID == nil || *s.OpenOrders[0].BatchID != "b" || s.OpenOrders[1].SpoilTick != nil || s.OpenOrders[1].BatchID != nil || len(s.PendingOrders()) != 0 || s.Batches[0].Bonus != 7 || s.Modifiers[0].Stacks != 2 || !s.Calendar.IsPeak || s.Cars[0].LastReject != "RESTRICTED" {
		t.Fatalf("specialized wire data changed: %+v", s)
	}
}

func TestPickupWaitWakesOnNextTick(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 7)}, []Order{
		{ID: "cold", Kind: "COLD", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", ReadyTick: 101, TicksLeft: 100},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprint(w, `{"data":{}}`)
	}))
	defer srv.Close()
	moves, wake := planMoves(context.Background(), NewClient(srv.URL, "s", "owner"), s, newGrid(s), nil, &ExecResult{})
	if len(moves) != 0 || wake != 1 {
		t.Fatalf("short cargo pickup wait rounded up: moves %v, wake %d", moves, wake)
	}
}
