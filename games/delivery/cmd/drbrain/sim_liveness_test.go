package main

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func reactiveRegressionWorld(t *testing.T, mutate ...func(*engine.CityConfig)) *engine.World {
	t.Helper()
	city, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mutate {
		m(cfg)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestBotSkipsUnserviceablePendingOrder(t *testing.T) {
	for _, reason := range []string{"oversized", "insufficient_charge"} {
		t.Run(reason, func(t *testing.T) {
			w := reactiveRegressionWorld(t)
			car := w.Cars[0]
			kitchen := w.City.Kitchens[0]
			customer := w.City.Customers[0]
			older := &engine.Order{
				ID: "older", KitchenID: kitchen.ID, CustomerID: customer.ID,
				Quantity: 1, State: engine.OrderPending, DeadlineTick: 100,
			}
			switch reason {
			case "oversized":
				older.Kind = engine.KindBulk
				older.Quantity = car.Class.Capacity + 1
			case "insufficient_charge":
				older.CustomerID = w.City.Customers[1].ID
				charger := w.NearestChargers(customer.Pos, 1)[0]
				car.Battery = w.RouteDistance(car.Pos, kitchen.Pos) +
					w.RouteDistance(kitchen.Pos, customer.Pos) +
					w.RouteDistance(customer.Pos, charger) + 1
			}
			serviceable := &engine.Order{
				ID: "serviceable", KitchenID: kitchen.ID, CustomerID: customer.ID,
				Quantity: 1, State: engine.OrderPending, DeadlineTick: 100,
			}
			w.Orders = []*engine.Order{older, serviceable}
			if nearestFreeCar(w, older) != nil || nearestFreeCar(w, serviceable) != car {
				t.Fatal("fixture must have an unserviceable order followed by serviceable work")
			}

			botStep(w)

			if older.State != engine.OrderPending {
				t.Fatalf("unserviceable order state = %s, want pending", older.State)
			}
			if serviceable.State != engine.OrderAssigned || serviceable.AssignedCar != car.ID {
				t.Fatalf("serviceable order state/car = %s/%q, want assigned/%q", serviceable.State, serviceable.AssignedCar, car.ID)
			}
			if car.QueuedMove == "" {
				t.Fatal("assigned car did not start toward the serviceable pickup")
			}
		})
	}
}

func TestBotBuysIntermediateCapabilityForMixedDemand(t *testing.T) {
	// The reserve below is the legacy no-economy harness reserve, so run
	// this world without recurring operating costs.
	w := reactiveRegressionWorld(t, func(cfg *engine.CityConfig) { cfg.Economy = nil })
	var intermediate, largest engine.CarClassInfo
	for _, class := range w.CarClassCatalog() {
		if !class.Unlocked || class.Capacity <= w.Cars[0].Class.Capacity {
			continue
		}
		if intermediate.Capacity == 0 || class.Capacity < intermediate.Capacity {
			intermediate = class
		}
		if class.Capacity > largest.Capacity {
			largest = class
		}
	}
	if intermediate.Capacity == 0 || largest.Capacity <= intermediate.Capacity || largest.Price <= intermediate.Price {
		t.Fatal("fixture requires two progressively larger purchasable classes")
	}
	w.Ledger.Money = intermediate.Price + 100
	kitchen, customer := w.City.Kitchens[0], w.City.Customers[0]
	w.Orders = []*engine.Order{
		{ID: "largest", KitchenID: kitchen.ID, CustomerID: customer.ID, Quantity: largest.Capacity, State: engine.OrderPending, DeadlineTick: 1000, DeadlineQuoted: true},
		{ID: "intermediate", KitchenID: kitchen.ID, CustomerID: customer.ID, Quantity: intermediate.Capacity, State: engine.OrderPending, DeadlineTick: 1000, DeadlineQuoted: true},
	}

	botSpend(w)

	if len(w.Cars) != 2 {
		t.Fatalf("fleet size = %d, want an affordable intermediate vehicle instead of saving for the largest", len(w.Cars))
	}
	if got := w.Cars[1].ClassName; got != intermediate.Class {
		t.Fatalf("purchased class = %q, want %q", got, intermediate.Class)
	}
	if w.Ledger.Money != 100 {
		t.Fatalf("purchase reserve = %d, want 100", w.Ledger.Money)
	}
}
