package engine

import (
	"path/filepath"
	"testing"
)

// quantityWorld isolates order size and hold accounting from a full playthrough.
func quantityWorld(t *testing.T, cap int, kinds map[OrderKind]OrderKindConfig) *World {
	t.Helper()
	// City validation requires a standard entry. Bulk-only tests remove it
	// from the draw only after constructing a valid city.
	validKinds := map[OrderKind]OrderKindConfig{
		KindStandard: {
			Weight:  Curve{Base: 1, Min: 1, Max: 1},
			MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1,
		},
	}
	for kind, settings := range kinds {
		validKinds[kind] = settings
	}
	rows := []string{
		"WWWWWWW",
		"WRRRRRW",
		"WDKRKHR",
		"WRRRRRW",
		"WWWWWWW",
		"WWWWWWW",
		"WWWWWWW",
	}
	cfg := completeConfig(&CityConfig{
		Name:  "qty",
		Width: 7, Height: 7,
		TickMS: 100,
		Layout: rows,
		Legend: map[string]string{
			"W": "water", "R": "road", "D": "depot", "K": "kitchen", "H": "house",
		},
		Items:    map[string]string{"pizza": "Pizza"},
		Depots:   []DepotConfig{{ID: "d1", Pos: Position{1, 2}, ChargeSlots: 2}},
		Kitchens: []KitchenConfig{{ID: "k1", Name: "Kitchen", Pos: Position{2, 2}, Menu: []string{"pizza"}}},
		Customers: []CustomerConfig{{
			ID: "c1", Name: "Cust", Pos: Position{5, 2}, Demands: []string{"pizza"},
			OrderIntervalTicks: 20,
		}},
		CarClasses: map[string]CarClassConfig{
			"scooter": {Capacity: cap, MaxBattery: 20, StepCost: 1, Price: 0},
		},
		InitialCars: []InitialCarConfig{{Class: "scooter", Name: "S1", Pos: Position{1, 2}}},
		OrderKinds:  validKinds,
		Orders: OrdersConfig{
			MinSpawnGapTicks: 1,
			RewardBase:       map[string]int{"pizza": 40},
		},
		Charging: ChargingConfig{DepotRate: 5, ChargerRate: 2},
	})
	cfg.Pressure.AlphaPerMonth = float64(cfg.TicksPerMonth)
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 1, Min: 1, Max: 1}
	cfg.Pressure.Curves.DeadlineSlack = Curve{Base: 3, Min: 3, Max: 3}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatalf("city: %v", err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatalf("world: %v", err)
	}
	if _, standard := kinds[KindStandard]; !standard {
		delete(w.orderKindsCfg, KindStandard)
	}
	return w
}

func testOrderKinds() map[OrderKind]OrderKindConfig {
	return map[OrderKind]OrderKindConfig{
		KindStandard: {
			Weight:  Curve{Base: 10, Min: 10, Max: 10},
			MinSize: 1, MaxSize: 3, DeadlineMult: 1, PayMult: 1,
		},
		KindBulk: {
			Mechanic: MechBulk, Weight: Curve{Base: 1, PerP: 1, Min: 1, Max: 10},
			MinSize: 5, MaxSize: 40, DeadlineMult: 1.3, PayMult: 1,
		},
	}
}

// Demand may exceed the fleet, but assignment must still reserve the full load.
func TestQuantityMayExceedTheFleet(t *testing.T) {
	kinds := testOrderKinds()
	delete(kinds, KindStandard)
	w := quantityWorld(t, 4, kinds)
	if !w.spawnOneFor(w.City.Customers[0]) {
		t.Fatal("bulk order did not spawn")
	}
	o := w.Orders[0]
	if o.Kind != KindBulk || o.Boxes() <= w.Cars[0].Class.Capacity {
		t.Fatalf("bulk order = %s/%d boxes, want more than scooter capacity", o.Kind, o.Boxes())
	}
	if err := w.AssignOrder(o.ID, w.Cars[0].ID); err == nil {
		t.Fatal("oversized bulk order was assigned")
	}
	w.Cars[0].Class.Capacity = 40
	if err := w.AssignOrder(o.ID, w.Cars[0].ID); err != nil {
		t.Fatalf("upgraded fleet cannot take bulk order: %v", err)
	}
}

func TestBulkSizeUsesPressureBoundNotFleetCapacity(t *testing.T) {
	kinds := testOrderKinds()
	delete(kinds, KindStandard)
	bulk := kinds[KindBulk]
	bulk.SizeByP = &Curve{Base: 8, PerP: 4, Min: 8, Max: 40}
	kinds[KindBulk] = bulk
	w := quantityWorld(t, 4, kinds)
	cu := w.City.Customers[0]
	for _, tc := range []struct {
		tick  int64
		upper int
	}{{0, 8}, {3, 20}, {20, 40}} {
		w.Tick = tc.tick
		seenUpper := false
		for seed := uint64(0); seed < 2000; seed++ {
			w.Seed = seed
			kind, size, ok := w.rollOrderKind(cu)
			if !ok || kind != KindBulk || size < bulk.MinSize || size > tc.upper {
				t.Fatalf("tick %d: rolled %s/%d/%t, want bulk in %d..%d", tc.tick, kind, size, ok, bulk.MinSize, tc.upper)
			}
			seenUpper = seenUpper || size == tc.upper
		}
		if !seenUpper {
			t.Fatalf("tick %d never reached pressure size bound %d", tc.tick, tc.upper)
		}
	}
	// A curve below min_size collapses the range to the configured minimum.
	bulk.SizeByP = &Curve{Base: 1, Min: 1, Max: 1}
	w.orderKindsCfg[KindBulk] = bulk
	if _, size, ok := w.rollOrderKind(cu); !ok || size != bulk.MinSize {
		t.Fatalf("size below minimum: got %d/%t", size, ok)
	}
}

// TestBulkRewardIsSublinear is the economic guard. Linear pay per box makes
// bulk strictly better, which turns "which order do I take?" into a non-question.
func TestBulkRewardIsSublinear(t *testing.T) {
	w := quantityWorld(t, 40, testOrderKinds())
	kitchen, customer := Position{2, 2}, Position{5, 2}

	one := w.rewardFor("pizza", kitchen, customer, 1)
	ten := w.rewardFor("pizza", kitchen, customer, 10)
	forty := w.rewardFor("pizza", kitchen, customer, 40)

	if ten <= one {
		t.Fatalf("10 boxes pay %d, not more than 1 box at %d", ten, one)
	}
	if forty <= ten {
		t.Fatalf("40 boxes pay %d, not more than 10 boxes at %d", forty, ten)
	}
	// Per-box value must fall as the order grows.
	if forty/40 >= one {
		t.Errorf("per-box pay at 40 boxes is %d, not below the single-box rate %d", forty/40, one)
	}
}

// TestBoxLoadTracksPickupAndDropoff proves the hold accounting does not drift:
// what goes in comes out, including when an order expires mid-transit.
func TestBoxLoadTracksPickupAndDropoff(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 3)
	if err != nil {
		t.Fatal(err)
	}
	car := w.Cars[0]
	car.Class.Capacity = 20

	var kitchen Kitchen
	for _, k := range w.City.Kitchens {
		if k.ID == "k_pizza" {
			kitchen = k
		}
	}
	if kitchen.ID == "" {
		t.Fatal("no k_pizza")
	}

	o := &Order{
		ID: "ord_x", Item: "pizza", KitchenID: kitchen.ID, CustomerID: "c_anna",
		Quantity: 5, State: OrderAssigned, AssignedCar: car.ID,
		DeadlineTick: 100000, Reward: 100,
	}
	w.Orders = append(w.Orders, o)

	car.Pos = kitchen.Pos
	w.resolveTileInteractions(car)
	if o.State != OrderPickedUp {
		t.Fatalf("state = %s, want picked_up", o.State)
	}
	if car.Load() != 5 {
		t.Fatalf("load = %d, want 5", car.Load())
	}

	// Expiry mid-transit must free the boxes, or a car silently loses hold
	// space for the rest of the session.
	w.Tick = o.DeadlineTick + 1
	w.expireOrders()
	if car.Load() != 0 {
		t.Fatalf("load after expiry = %d, want 0", car.Load())
	}
	if len(car.Cargo) != 0 {
		t.Fatalf("cargo after expiry = %v, want empty", car.Cargo)
	}
}

func TestShippedCitiesDoNotAskForWhatTheStartingFleetCannotCarry(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "maps", "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no shipped cities found: %v", err)
	}
	for _, path := range paths {
		city, cfg, err := CityFromFile(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		w, err := NewWorldSeeded(city, cfg, 1)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		startCap := 0
		for _, c := range cfg.InitialCars {
			startCap = max(startCap, cfg.CarClasses[c.Class].Capacity)
		}
		for kind, settings := range cfg.OrderKinds {
			if settings.Weight.At(w.Pressure()) <= 0 || !w.kindEligible(kind, settings, w.City.Customers[0]) {
				continue
			}
			if settings.MaxSize > startCap {
				t.Errorf("%s: opening kind %s allows %d boxes but starting fleet carries %d",
					filepath.Base(path), kind, settings.MaxSize, startCap)
			}
		}
	}
}
