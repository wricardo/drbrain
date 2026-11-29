package engine

import "testing"

// econWorld builds the fixture city with kitchen economics unlocked and priced,
// so the tests state the rules instead of depending on shipped numbers.
func econWorld(t *testing.T) *World {
	t.Helper()
	city, cfg := loadFixtureCity(t)
	w := newShippedWorld(t, city, cfg, 13)
	w.unlocked[MechBusiness] = true
	w.kitchenEconCfg = &KitchenEconomicsConfig{
		ItemPrice:    map[string]int{"pizza": 40, "sushi": 60},
		FoodCostPct:  35,
		OpexPerMonth: 200,
		WindowMonths: 3,
	}
	return w
}

func firstKitchenID(w *World) string {
	if len(w.City.Kitchens) == 0 {
		return ""
	}
	return w.City.Kitchens[0].ID
}

// addOrder appends an order in the given state for the given kitchen.
func addOrder(w *World, id, kitchen, item string, qty int, state OrderState, created int64) *Order {
	o := &Order{
		ID: id, KitchenID: kitchen, Item: item, Quantity: qty,
		State: state, CreatedTick: created,
	}
	if state == OrderDone || state == OrderPickedUp {
		o.PickedUpTick = created
	}
	w.Orders = append(w.Orders, o)
	return o
}

func TestKitchenRevenueIsRecognisedAtPickup(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	addOrder(w, "o1", k, "pizza", 4, OrderDone, 0)
	addOrder(w, "o2", k, "pizza", 2, OrderPickedUp, 0)

	econ, ok := w.KitchenEconomicsFor(k)
	if !ok {
		t.Fatal("no economics for a revealed kitchen")
	}
	month := econ.Months[0]
	if want := 6 * 40; month.Revenue != want {
		t.Errorf("revenue = %d, want %d (6 boxes at $40)", month.Revenue, want)
	}
	if month.Orders != 6 {
		t.Errorf("orders = %d, want 6 boxes", month.Orders)
	}
	if month.FoodCost != pctOf(6*40, 35) && month.FoodCost != 6*14 {
		t.Errorf("food cost = %d", month.FoodCost)
	}
}

func TestKitchenWasteBooksOnPrePickupFailure(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	addOrder(w, "o1", k, "pizza", 2, OrderExpired, 0)
	addOrder(w, "o2", k, "pizza", 3, OrderDeclined, 0)
	// An order spoiled in the customer's hands was picked up, so it was a sale.
	spoiled := addOrder(w, "o3", k, "pizza", 2, OrderSpoiled, 0)
	spoiled.PickedUpTick = 5

	econ, _ := w.KitchenEconomicsFor(k)
	month := econ.Months[0]
	if month.Revenue != 2*40 {
		t.Errorf("revenue = %d, want only the picked-up order's $80", month.Revenue)
	}
	wantWaste := 5 * w.kitchenFoodCostPerBox("pizza")
	if month.Waste != wantWaste {
		t.Errorf("waste = %d, want %d (5 boxes never collected)", month.Waste, wantWaste)
	}
}

func TestKitchenOpexIsChargedEveryMonth(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	w.Tick = 2 * w.ticksPerMonth
	econ, _ := w.KitchenEconomicsFor(k)
	if len(econ.Months) != 3 {
		t.Fatalf("months = %d, want 3 (current month plus two)", len(econ.Months))
	}
	for _, month := range econ.Months {
		if month.Opex != w.kitchenOpex() {
			t.Errorf("month %d opex = %d, want %d", month.Index, month.Opex, w.kitchenOpex())
		}
	}
	// An empty month is a loss of exactly its opex, not a zero row.
	if econ.Months[0].Profit != -w.kitchenOpex() {
		t.Errorf("empty month profit = %d, want %d", econ.Months[0].Profit, -w.kitchenOpex())
	}
}

func TestKitchenTrailingProfitUsesTheWindow(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	w.Tick = 2 * w.ticksPerMonth
	// One profitable order in the newest month only.
	addOrder(w, "o1", k, "sushi", 10, OrderDone, 2*w.ticksPerMonth)
	econ, _ := w.KitchenEconomicsFor(k)
	last := econ.Months[len(econ.Months)-1].Profit
	if last <= 0 {
		t.Fatalf("newest month is not profitable: %d", last)
	}
	// The window of 3 averages the two empty months with the profitable one.
	want := (last - 2*w.kitchenOpex()) / 3
	if econ.TrailingProfit != want {
		t.Errorf("trailing profit = %d, want %d", econ.TrailingProfit, want)
	}
}

func TestKitchenEconomicsNeedsTheMechanic(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	w.unlocked[MechBusiness] = false
	if _, ok := w.KitchenEconomicsFor(k); ok {
		t.Fatal("economics reported while the mechanic is locked")
	}
	if got := w.KitchenEconomicsAll(); len(got) != 0 {
		t.Fatalf("locked mechanic listed %d kitchens", len(got))
	}
}

func TestKitchenEconomicsNeedsPricing(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	w.kitchenEconCfg = nil
	if _, ok := w.KitchenEconomicsFor(k); ok {
		t.Fatal("economics reported with no pricing configured")
	}
}

func TestKitchenEconomicsValidation(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*KitchenEconomicsConfig, *CityConfig)
		ok   bool
	}{
		{"valid", func(*KitchenEconomicsConfig, *CityConfig) {}, true},
		{"missing item price", func(e *KitchenEconomicsConfig, _ *CityConfig) { delete(e.ItemPrice, "pizza") }, false},
		{"unknown item", func(e *KitchenEconomicsConfig, _ *CityConfig) { e.ItemPrice["caviar"] = 100 }, false},
		{"food cost too high", func(e *KitchenEconomicsConfig, _ *CityConfig) { e.FoodCostPct = 101 }, false},
		{"no window", func(e *KitchenEconomicsConfig, _ *CityConfig) { e.WindowMonths = 0 }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg := loadFixtureCity(t)
			cfg.SchemaVersion = CitySchemaVersion
			cfg.Items = map[string]string{"pizza": "Pizza", "sushi": "Sushi"}
			cfg.KitchenEconomics = &KitchenEconomicsConfig{
				ItemPrice:    map[string]int{"pizza": 40, "sushi": 60},
				FoodCostPct:  35,
				OpexPerMonth: 200,
				WindowMonths: 3,
			}
			tc.mut(cfg.KitchenEconomics, cfg)
			err := cfg.validate()
			if tc.ok && err != nil {
				t.Fatalf("valid config rejected: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}

func TestKitchenEconomicsSurviveReload(t *testing.T) {
	w := econWorld(t)
	k := firstKitchenID(w)
	addOrder(w, "o1", k, "pizza", 3, OrderDone, 0)
	before, _ := w.KitchenEconomicsFor(k)

	city, cfg := loadFixtureCity(t)
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	restored.unlocked[MechBusiness] = true
	restored.kitchenEconCfg = w.kitchenEconCfg
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatalf("import: %v", err)
	}
	after, ok := restored.KitchenEconomicsFor(k)
	if !ok {
		t.Fatal("kitchen economics missing after reload")
	}
	if after.Months[0].Revenue != before.Months[0].Revenue || after.TrailingProfit != before.TrailingProfit {
		t.Errorf("economics changed across reload: %+v vs %+v", after.Months[0], before.Months[0])
	}
}
