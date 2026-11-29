package engine

import (
	"fmt"
	"math"
	"sort"
)

// Kitchen economics.
//
// Until now a kitchen was a place food came from and the player was paid a
// delivery fee for carrying it. Phase 4 gives each kitchen a P&L: an item price,
// a food cost and a monthly operating cost, so the business behind the pickup
// has a number attached to it. Phase 5 can then let the player own it and phase
// 6 can price it.
//
// Revenue is recognised at PICKUP, not at delivery. That is the moment the food
// leaves the kitchen's hands, so it is the moment the kitchen has been paid for
// it; an order that expires or is declined before pickup never became a sale and
// books its food cost as waste instead. The consequence is deliberate and worth
// stating: how well the player delivers changes what every kitchen is worth.
//
// The numbers are derived, never stored. Like Ledger.Months, the monthly figures
// are folded from the saved order history on import, so an old save backfills
// without a migration and the order list stays the only source of truth.

// KitchenEconomicsConfig is the optional block that gives kitchens money.
// Absent means kitchens have no P&L and nothing that reads it is enabled.
type KitchenEconomicsConfig struct {
	// ItemPrice is the dollars a kitchen charges per box of an item. Required
	// for every item the city declares; a missing item is a load error.
	ItemPrice map[string]int `json:"item_price"`
	// FoodCost is the share of that price the kitchen spends on ingredients, as
	// whole percent. Required: 0..100.
	FoodCostPct int `json:"food_cost_pct"`
	// OpexPerMonth is the kitchen's fixed cost each accounting month before the
	// pressure cost multiplier. Required: non-negative.
	OpexPerMonth int `json:"opex_per_month"`
	// WindowMonths is how many trailing months `trailingProfit` averages over.
	// Required: positive.
	WindowMonths int `json:"window_months"`
}

// kitchenRevenuePerBox is what one box of item sells for at this kitchen.
func (w *World) kitchenRevenuePerBox(item string) int {
	if w.kitchenEconCfg == nil {
		return 0
	}
	return w.kitchenEconCfg.ItemPrice[item]
}

// kitchenFoodCostPerBox is what one box of item costs the kitchen in food.
func (w *World) kitchenFoodCostPerBox(item string) int {
	price := w.kitchenRevenuePerBox(item)
	if price <= 0 {
		return 0
	}
	return pctOf(price, w.kitchenEconCfg.FoodCostPct)
}

// KitchenMonth is one kitchen's trading in one accounting month.
type KitchenMonth struct {
	// Index is the zero-based accounting month.
	Index int
	// Revenue is boxes sold times the item price, at pickup.
	Revenue int
	// FoodCost is the ingredients for what was sold.
	FoodCost int
	// Waste is the food booked on orders that expired or were declined before
	// pickup: paid for, never sold.
	Waste int
	// Opex is the monthly running cost.
	Opex int
	// Orders is how many boxes were sold this month.
	Orders int
	// Profit is Revenue - FoodCost - Waste - Opex.
	Profit int
}

// KitchenEconomics is one kitchen's trading history and current standing.
type KitchenEconomics struct {
	KitchenID string
	// Months is the trading history, oldest first, with no gaps: a quiet month
	// is a zero row so a chart does not skip it.
	Months []KitchenMonth
	// TrailingProfit is the mean monthly profit over the configured window, the
	// number phase 6 prices a kitchen on. It can be negative.
	TrailingProfit int
}

// KitchenEconomicsFor returns one kitchen's derived trading history. It walks
// the session's orders, so it is O(orders) and meant for a snapshot or a
// business panel, not for the tick loop.
func (w *World) KitchenEconomicsFor(kitchenID string) (KitchenEconomics, bool) {
	if w.kitchenEconCfg == nil || !w.Unlocked(MechBusiness) {
		return KitchenEconomics{}, false
	}
	if _, ok := w.kitchenByID(kitchenID); !ok {
		return KitchenEconomics{}, false
	}
	months := int(max(0, w.Tick)/w.ticksPerMonth) + 1
	econ := KitchenEconomics{
		KitchenID: kitchenID,
		Months:    make([]KitchenMonth, months),
	}
	for i := range econ.Months {
		econ.Months[i].Index = i
	}
	// The opex is charged for every month the kitchen existed, so an empty one
	// still reports its cost rather than a suspicious zero. An owner who bought
	// extra capacity carries that cost too.
	opex := w.kitchenOpexFor(kitchenID)
	for i := range econ.Months {
		econ.Months[i].Opex = opex
	}
	for _, o := range w.Orders {
		if o.KitchenID != kitchenID {
			continue
		}
		month := int(o.CreatedTick / w.ticksPerMonth)
		if month < 0 || month >= len(econ.Months) {
			continue
		}
		row := &econ.Months[month]
		// An owned kitchen's price multiplier is what it actually sells for;
		// an unowned one sells at the city base.
		price := w.kitchenRevenueFor(kitchenID, o.Item)
		// Revenue is keyed on whether the food LEFT the kitchen, not on the
		// order's final state: a picked-up order is a sale even if it later
		// spoiled in the customer's hands or is still running. Only an order
		// that never left (expired, declined) is waste.
		switch {
		case o.PickedUpTick > 0 || o.State == OrderDone || o.State == OrderPickedUp:
			boxes := o.Boxes()
			row.Revenue += price * boxes
			row.FoodCost += w.kitchenFoodCostFor(kitchenID, o.Item) * boxes
			row.Orders += boxes
		case o.State == OrderExpired || o.State == OrderDeclined || o.State == OrderSpoiled:
			// Never collected: the kitchen bought ingredients it never sold.
			row.Waste += w.kitchenFoodCostFor(kitchenID, o.Item) * o.Boxes()
		}
	}
	for i := range econ.Months {
		row := &econ.Months[i]
		row.Profit = row.Revenue - row.FoodCost - row.Waste - row.Opex
	}
	econ.TrailingProfit = trailingMean(econ.Months, w.kitchenEconCfg.WindowMonths)
	return econ, true
}

// trailingMean averages the profit of the last windowMonths months. With fewer
// months of history than the window it averages what exists, so a young run
// still has a number; an empty history is zero.
func trailingMean(months []KitchenMonth, window int) int {
	if len(months) == 0 {
		return 0
	}
	if window <= 0 {
		window = 1
	}
	start := max(0, len(months)-window)
	total := 0
	for _, row := range months[start:] {
		total += row.Profit
	}
	return int(math.Round(float64(total) / float64(len(months)-start)))
}

// kitchenOpex is the monthly running cost at current pressure.
func (w *World) kitchenOpex() int {
	if w.kitchenEconCfg == nil {
		return 0
	}
	return int(math.Ceil(float64(w.kitchenEconCfg.OpexPerMonth) * w.CostMultiplier()))
}

// KitchenEconomicsAll returns every revealed kitchen's history, ordered by id so
// a panel renders a stable list.
func (w *World) KitchenEconomicsAll() []KitchenEconomics {
	if w.kitchenEconCfg == nil || !w.Unlocked(MechBusiness) {
		return nil
	}
	out := make([]KitchenEconomics, 0, len(w.City.Kitchens))
	for _, k := range w.City.Kitchens {
		if w.City.IsHidden(k.Pos) {
			continue
		}
		if econ, ok := w.KitchenEconomicsFor(k.ID); ok {
			out = append(out, econ)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].KitchenID < out[j].KitchenID })
	return out
}

// validateKitchenEconomicsConfig checks the optional block. Every item the city
// declares must be priced: a missing price would silently make a kitchen's
// revenue zero, which reads as a broken business rather than a missing knob.
func validateKitchenEconomicsConfig(cfg *CityConfig) []string {
	if cfg.KitchenEconomics == nil {
		return nil
	}
	var problems []string
	econ := cfg.KitchenEconomics
	if len(econ.ItemPrice) == 0 {
		problems = append(problems, "kitchen_economics.item_price must price at least one item (suggested: every key of items)")
	}
	for item := range cfg.Items {
		if econ.ItemPrice[item] <= 0 {
			problems = append(problems, fmt.Sprintf("kitchen_economics.item_price.%s must be > 0 (suggested 40)", item))
		}
	}
	for item := range econ.ItemPrice {
		if _, ok := cfg.Items[item]; !ok {
			problems = append(problems, fmt.Sprintf("kitchen_economics.item_price names unknown item %q", item))
		}
	}
	if econ.FoodCostPct < 0 || econ.FoodCostPct > 100 {
		problems = append(problems, "kitchen_economics.food_cost_pct must be in [0, 100] (suggested 35)")
	}
	if econ.OpexPerMonth < 0 {
		problems = append(problems, "kitchen_economics.opex_per_month must be >= 0 (suggested 200)")
	}
	if econ.WindowMonths <= 0 {
		problems = append(problems, "kitchen_economics.window_months must be > 0 (suggested 3)")
	}
	return problems
}
