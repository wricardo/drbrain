package main

import "testing"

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
	}
}

func scooter(id string, x int) Car {
	return Car{ID: id, ClassName: "scooter", X: x, Battery: 48, MaxBattery: 48, Capacity: 4, FreeBoxes: 4}
}

func TestLateOrderMovesToCarThatCanMakeIt(t *testing.T) {
	// car_a is 8 steps from the customer via the kitchen: 8 ticks left is late
	// once the 2-tick slack is counted. car_b stands next to the kitchen.
	s := corridor(
		[]Car{scooter("car_a", 0), scooter("car_b", 6)},
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 8, PayMultiplier: 1}},
	)
	got := lateReassignments(s)
	if len(got) != 1 || got[0] != (Reassignment{Order: "ord_1", From: "car_a", To: "car_b"}) {
		t.Fatalf("reassignments = %+v, want ord_1 car_a -> car_b", got)
	}
}

func TestLateOrderStaysWhenNoCarCanDoBetter(t *testing.T) {
	// Only car_a exists: releasing the order would trade a late delivery for
	// an expiry.
	s := corridor(
		[]Car{scooter("car_a", 0)},
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 8, PayMultiplier: 1}},
	)
	if got := lateReassignments(s); len(got) != 0 {
		t.Fatalf("moved an order nobody can improve: %+v", got)
	}
}

func TestOnTimeAndPickedUpOrdersNeverMove(t *testing.T) {
	cars := []Car{scooter("car_a", 0), scooter("car_b", 6)}
	onTime := corridor(cars,
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "ASSIGNED", AssignedCar: "car_a", TicksLeft: 60, PayMultiplier: 1}})
	if got := lateReassignments(onTime); len(got) != 0 {
		t.Fatalf("moved an on-time order: %+v", got)
	}
	// Boxes already aboard car_a cannot be handed over, however late.
	aboard := corridor(cars,
		[]Order{{ID: "ord_1", Quantity: 1, Kitchen: Point{ID: "k1"}, Customer: Point{ID: "c1"}, State: "PICKED_UP", AssignedCar: "car_a", TicksLeft: 3, PayMultiplier: 1}})
	if got := lateReassignments(aboard); len(got) != 0 {
		t.Fatalf("moved a picked-up order: %+v", got)
	}
}

func TestEndedRunIsReported(t *testing.T) {
	why := "retired"
	if got, over := (&Snapshot{RunOver: true, EndReason: &why}).EndedWhy(); !over || got != "retired" {
		t.Fatalf("EndedWhy = %q, %v", got, over)
	}
	if _, over := (&Snapshot{}).EndedWhy(); over {
		t.Fatal("a live run reported as over")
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
