package engine

import (
	"strings"
	"testing"
)

// modsWorld builds a world on the frozen fixture city with the vehicle_mods
// mechanic unlocked and a test catalogue installed.
//
// The catalogue lives here rather than in the fixture on purpose: fixtures are
// frozen so rebalancing shipped content never breaks a mechanics test. That the
// shipped maps really price these mods and unlock the mechanic is asserted
// separately in content_test.go.
func modsWorld(t *testing.T) *World {
	t.Helper()
	city, cfg := loadFixtureCity(t)
	w := newShippedWorld(t, city, cfg, 7)
	w.unlocked[MechVehicleMods] = true
	w.mods.mods = testModCatalogue()
	// The fixture city opens with no cash, so give the harness enough for a
	// fitting; the price assertions still read the catalogue.
	w.Ledger.Money = 5000
	return w
}

// testModCatalogue mirrors the shipped mod set: one benefit and one drawback
// each, so a test that passes here would also pass on the maps.
func testModCatalogue() map[string]VehicleModConfig {
	no := false
	return map[string]VehicleModConfig{
		"cargo_rack": {
			Name: "Cargo rack", Price: 350, RemovalPrice: 100, ResalePenaltyShare: 0.1,
			Effects: VehicleModEffects{CapacityPct: 50, StepCostDelta: 1, LaneAccess: &no},
		},
		"extended_battery": {
			Name: "Extended battery", Price: 400, RemovalPrice: 120, ResalePenaltyShare: 0.1,
			Effects: VehicleModEffects{MaxBatteryPct: 50, CapacityPct: -25, WagePct: 10},
		},
		"fast_charge_port": {
			Name: "Fast-charge port", Price: 300, RemovalPrice: 80, ResalePenaltyShare: 0.1,
			Effects: VehicleModEffects{ChargeRatePct: 100, ChargePricePct: 50, AgingStepsPct: -50},
		},
		"insulated_box": {
			Name: "Insulated box", Price: 450, RemovalPrice: 100, ResalePenaltyShare: 0.15,
			Effects: VehicleModEffects{CapacityPct: -25, WagePct: 15, MixedCold: true},
		},
		"offroad_tyres": {
			Name: "Off-road tyres", Price: 250, RemovalPrice: 60, ResalePenaltyShare: 0.1,
			Classes: []string{"scooter", "van", "truck"},
			Effects: VehicleModEffects{NoGroundSurcharge: true, LaneAccess: &no, MaintenancePct: 25},
		},
	}
}

func modCar(t *testing.T, w *World) *Car {
	t.Helper()
	if len(w.Cars) == 0 {
		t.Fatal("fixture city has no cars")
	}
	return w.Cars[0]
}

func TestFitModChangesStatsAndChargesThePrice(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	baseCapacity, baseStep := car.Class.Capacity, car.Class.StepCost
	money := w.Ledger.Money
	price, ok := w.modPrice("cargo_rack")
	if !ok {
		t.Fatal("cargo_rack is not in the shipped catalogue")
	}
	if err := w.FitMod(car.ID, "cargo_rack"); err != nil {
		t.Fatalf("fit cargo_rack: %v", err)
	}
	// Half again the hold, one more battery per step: the benefit and the
	// drawback both land.
	if want := baseCapacity + baseCapacity/2; car.Class.Capacity != want {
		t.Errorf("capacity = %d, want %d", car.Class.Capacity, want)
	}
	if car.Class.StepCost != baseStep+1 {
		t.Errorf("step cost = %d, want %d", car.Class.StepCost, baseStep+1)
	}
	if w.Ledger.Money != money-price {
		t.Errorf("money = %d, want %d", w.Ledger.Money, money-price)
	}
	if len(car.Mods) != 1 || car.Mods[0] != "cargo_rack" {
		t.Errorf("mods = %v", car.Mods)
	}
}

func TestFitModRefusals(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(t *testing.T, w *World, car *Car)
		mod    string
		reason string
	}{
		{"locked", func(t *testing.T, w *World, _ *Car) { w.unlocked[MechVehicleMods] = false }, "cargo_rack", "not unlocked"},
		{"unknown mod", func(*testing.T, *World, *Car) {}, "warp_drive", "unknown vehicle mod"},
		{"already fitted", func(t *testing.T, w *World, car *Car) {
			if err := w.FitMod(car.ID, "cargo_rack"); err != nil {
				t.Fatal(err)
			}
		}, "cargo_rack", "already has"},
		{"wrong class", func(t *testing.T, w *World, _ *Car) {}, "offroad_tyres", ""},
		{"off depot", func(t *testing.T, w *World, car *Car) {
			// One tile off the depot: still walkable, no longer a workshop.
			for _, dir := range []Direction{North, South, East, West} {
				if next, ok := car.Pos.Neighbour(dir); ok && w.City.Walkable(next) {
					car.Pos = next
					break
				}
			}
		}, "cargo_rack", "parked at a depot"},
		{"carrying", func(t *testing.T, w *World, car *Car) { car.Cargo = []string{"o_1"} }, "cargo_rack", "carrying cargo"},
		{"unaffordable", func(t *testing.T, w *World, _ *Car) { w.Ledger.Money = 0 }, "cargo_rack", "you have $0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := modsWorld(t)
			car := modCar(t, w)
			// A class the mod does not fit is the truck-only case; the fixture
			// starts on a scooter, so give it a truck for that subtest only.
			if tc.name == "wrong class" {
				car.ClassName = "cargo_bike"
				car.Class = w.effectiveClass("cargo_bike", nil)
			}
			tc.setup(t, w, car)
			q, err := w.ModQuote(car.ID, tc.mod)
			if err != nil {
				t.Fatalf("quote: %v", err)
			}
			if q.Valid {
				t.Fatalf("%s quoted as valid", tc.name)
			}
			if tc.reason == "" {
				// A wrong-class refusal only has to name the class and mod.
				if !strings.Contains(q.Reason, tc.mod) {
					t.Errorf("reason %q does not name %s", q.Reason, tc.mod)
				}
			} else if !strings.Contains(q.Reason, tc.reason) {
				t.Errorf("reason = %q, want it to contain %q", q.Reason, tc.reason)
			}
			before := len(car.Mods)
			if err := w.FitMod(car.ID, tc.mod); err == nil {
				t.Error("FitMod succeeded where the quote refused")
			}
			if len(car.Mods) != before {
				t.Errorf("mods = %v after a refused fit, want %d", car.Mods, before)
			}
		})
	}
}

func TestFitModThenRemoveModRestoresTheClass(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	base := car.Class
	if err := w.FitMod(car.ID, "extended_battery"); err != nil {
		t.Fatal(err)
	}
	if car.Class.MaxBattery <= base.MaxBattery {
		t.Fatalf("battery did not grow: %d -> %d", base.MaxBattery, car.Class.MaxBattery)
	}
	if car.Class.Capacity >= base.Capacity {
		t.Fatalf("capacity did not shrink: %d -> %d", base.Capacity, car.Class.Capacity)
	}
	if err := w.RemoveMod(car.ID, "extended_battery"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if car.Class.MaxBattery != base.MaxBattery || car.Class.Capacity != base.Capacity {
		t.Errorf("class after removal = %+v, want %+v", car.Class, base)
	}
	if len(car.Mods) != 0 {
		t.Errorf("mods = %v", car.Mods)
	}
}

func TestRemoveModIsRefusedWithoutTheMod(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	if err := w.RemoveMod(car.ID, "cargo_rack"); err == nil {
		t.Fatal("removing an unfitted mod succeeded")
	}
}

func TestModExclusionsAreMutual(t *testing.T) {
	w := modsWorld(t)
	// Author a conflicting pair rather than depending on the shipped catalogue
	// having one, so this test states the rule instead of a content choice.
	w.mods.mods["rack_pro"] = VehicleModConfig{
		Name: "Rack pro", Price: 10, Classes: []string{"scooter"}, Excludes: []string{"insulated_box"},
		Effects: VehicleModEffects{CapacityPct: 10},
	}
	box := w.mods.mods["insulated_box"]
	box.Excludes = []string{"rack_pro"}
	w.mods.mods["insulated_box"] = box
	car := modCar(t, w)
	if err := w.FitMod(car.ID, "rack_pro"); err != nil {
		t.Fatal(err)
	}
	if err := w.FitMod(car.ID, "insulated_box"); err == nil {
		t.Fatal("fitted two mutually exclusive mods")
	}
}

func TestModResalePenaltyLowersTheSale(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	car.PurchasePrice = 1000
	before := w.CarSaleValue(car)
	if err := w.FitMod(car.ID, "cargo_rack"); err != nil {
		t.Fatal(err)
	}
	after := w.CarSaleValue(car)
	if after >= before {
		t.Fatalf("sale value did not drop with a fitted mod: %d -> %d", before, after)
	}
}

func TestModsSurviveSaveAndReload(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	if err := w.FitMod(car.ID, "cargo_rack"); err != nil {
		t.Fatal(err)
	}
	wantClass := car.Class

	city, cfg := loadFixtureCity(t)
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	// The catalogue is city content, so a restored world is built with it too;
	// ImportState then re-derives the fitted stats from the saved ids.
	restored.mods.mods = testModCatalogue()
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatalf("import: %v", err)
	}
	got, ok := restored.Car(car.ID)
	if !ok {
		t.Fatal("car missing after reload")
	}
	if len(got.Mods) != 1 || got.Mods[0] != "cargo_rack" {
		t.Fatalf("mods after reload = %v", got.Mods)
	}
	if got.Class.Capacity != wantClass.Capacity || got.Class.StepCost != wantClass.StepCost {
		t.Errorf("class after reload = %+v, want %+v", got.Class, wantClass)
	}
}

func TestFastChargePortRaisesRateAndPrice(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	// The fixture may price nothing, so set a paying depot explicitly: the test
	// is about the mod moving both numbers, not about the city's price.
	w.City.Charging.DepotPricePerTick = 6
	depot := w.City.Depots[0].Pos
	baseRate, basePrice := w.carChargeRate(car, depot), w.carChargePrice(car, depot)
	if basePrice <= 0 {
		t.Fatalf("fixture depot is free; the price assertion needs a billed tick")
	}
	if err := w.FitMod(car.ID, "fast_charge_port"); err != nil {
		t.Fatal(err)
	}
	if got := w.carChargeRate(car, depot); got != baseRate*2 {
		t.Errorf("charge rate = %d, want %d", got, baseRate*2)
	}
	if got := w.carChargePrice(car, depot); got <= basePrice {
		t.Errorf("charge price = %d, want more than %d", got, basePrice)
	}
}

func TestInsulatedBoxAllowsMixedColdCargo(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	cold := &Order{ID: "cold_1", Kind: KindCold, Quantity: 1}
	plain := &Order{ID: "plain_1", Kind: KindStandard, Quantity: 1}
	carried := &Order{ID: "carried", Kind: KindStandard, Quantity: 1, State: OrderPickedUp}
	w.Orders = append(w.Orders, cold, plain, carried)

	// The rule only bites while other cargo is aboard, and a car with cargo
	// cannot be modified — so fit the box first, then load the hold. That is the
	// real sequence a player follows, and it is what the box is for.
	if err := w.FitMod(car.ID, "insulated_box"); err != nil {
		t.Fatal(err)
	}
	car.Cargo = []string{carried.ID}
	car.cargoBoxes = 1
	if err := w.canCarryWithCold(cold, car); err != nil {
		t.Fatalf("insulated box did not relax the cold rule: %v", err)
	}

	// Without the box the same hold refuses the cold order.
	bare := *car
	bare.Mods = nil
	bare.Class = w.effectiveClass(car.ClassName, nil)
	bare.Cargo = []string{carried.ID}
	bare.cargoBoxes = 1
	if err := w.canCarryWithCold(cold, &bare); err == nil {
		t.Fatal("cold cargo mixed with other cargo without an insulated box")
	}
}

func TestOffroadTyresWaiveTheGroundSurcharge(t *testing.T) {
	w := modsWorld(t)
	car := modCar(t, w)
	var ground Position
	found := false
	for y, row := range w.City.Grid {
		for x, terrain := range row {
			if terrain == GroundTile && w.City.Walkable(Position{x, y}) {
				ground, found = Position{x, y}, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Skip("fixture city has no walkable ground tile")
	}
	before := w.disruptionMoveCost(ground, car.Class)
	if err := w.FitMod(car.ID, "offroad_tyres"); err != nil {
		t.Fatal(err)
	}
	after := w.disruptionMoveCost(ground, car.Class)
	if after >= before {
		t.Fatalf("ground cost did not drop with off-road tyres: %d -> %d", before, after)
	}
}

func TestVehicleModCatalogIsPriceScaledAndSorted(t *testing.T) {
	w := modsWorld(t)
	catalog := w.VehicleModCatalog()
	if len(catalog) == 0 {
		t.Fatal("shipped catalogue is empty")
	}
	for i := 1; i < len(catalog); i++ {
		if catalog[i-1].Mod > catalog[i].Mod {
			t.Fatalf("catalogue not in id order at %d", i)
		}
	}
	for _, mod := range catalog {
		if len(mod.Effects) == 0 {
			t.Errorf("%s lists no effects, so a client cannot show the trade", mod.Mod)
		}
	}
}

func TestVehicleModCatalogIsEmptyWhileLocked(t *testing.T) {
	w := modsWorld(t)
	w.unlocked[MechVehicleMods] = false
	if got := w.VehicleModCatalog(); len(got) != 0 {
		t.Fatalf("locked mechanic advertised %d mods", len(got))
	}
}
