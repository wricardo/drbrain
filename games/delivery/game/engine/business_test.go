package engine

import "testing"

// bizWorld builds the fixture city with kitchen economics, ownership pricing and
// the business mechanic unlocked, so the rules can be stated without depending on
// the shipped numbers.
func bizWorld(t *testing.T) *World {
	t.Helper()
	city, cfg := loadFixtureCity(t)
	w := newShippedWorld(t, city, cfg, 17)
	w.unlocked[MechBusiness] = true
	w.kitchenEconCfg = &KitchenEconomicsConfig{
		ItemPrice:    map[string]int{"pizza": 40, "sushi": 60},
		FoodCostPct:  35,
		OpexPerMonth: 200,
		WindowMonths: 3,
	}
	w.businessCfg = &BusinessConfig{
		ProfitMultiplePct:  1200,
		MinPrice:           50,
		MinPricePct:        80,
		MaxPricePct:        150,
		PricePenaltyPerPct: 1.5,
		PriceBonusCapTiles: 4,
		SlotUpgradePrice:   300,
		SlotUpgradeOpex:    60,
	}
	w.Businesses = map[string]OwnedBusiness{}
	w.Ledger.Money = 20000
	return w
}

// profitKitchen makes a kitchen actually profitable by booking sold boxes in the
// newest month, so a valuation is above the floor.
func profitKitchen(w *World, kitchenID string, boxes int) {
	month := w.Tick / w.ticksPerMonth
	addOrder(w, "sale_"+kitchenID, kitchenID, "sushi", boxes, OrderDone, month*w.ticksPerMonth)
}

func TestBusinessValueFollowsTrailingProfit(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	// No trading yet: the valuation is the floor, not zero and not negative.
	if got, ok := w.BusinessValue(k); !ok || got != w.businessCfg.MinPrice {
		t.Fatalf("empty kitchen value = %d (ok=%v), want the floor %d", got, ok, w.businessCfg.MinPrice)
	}
	profitKitchen(w, k, 40)
	econ, _ := w.KitchenEconomicsFor(k)
	want := int(float64(econ.TrailingProfit) * 12)
	if want < w.businessCfg.MinPrice {
		t.Fatalf("fixture is not profitable enough to test the multiple: trailing %d", econ.TrailingProfit)
	}
	if got, _ := w.BusinessValue(k); got != want {
		t.Errorf("value = %d, want %d (12x trailing profit %d)", got, want, econ.TrailingProfit)
	}
}

func TestBuyBusinessChargesAndRecordsCostBasis(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	price, _ := w.BusinessValue(k)
	money := w.Ledger.Money
	owned, err := w.BuyBusiness(k)
	if err != nil {
		t.Fatalf("buy: %v", err)
	}
	if w.Ledger.Money != money-price {
		t.Errorf("money = %d, want %d", w.Ledger.Money, money-price)
	}
	if owned.PurchasePrice != price || owned.PriceMultiplierPct != 100 {
		t.Errorf("owned = %+v", *owned)
	}
	// Buying the same kitchen twice is refused rather than doubling the cost.
	if _, err := w.BuyBusiness(k); err == nil {
		t.Fatal("bought the same kitchen twice")
	}
}

func TestSellBusinessReportsRealisedGain(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	bid, realised, err := w.SellBusiness(k)
	if err != nil {
		t.Fatalf("sell: %v", err)
	}
	// Sold in the same month at the same valuation: no gain, no loss.
	if bid <= 0 || realised != 0 {
		t.Errorf("bid = %d, realised = %d, want a positive bid and no gain", bid, realised)
	}
	if _, still := w.Businesses[k]; still {
		t.Error("sold kitchen is still owned")
	}
	if _, _, err := w.SellBusiness(k); err == nil {
		t.Fatal("sold a kitchen twice")
	}
}

func TestMenuPriceMultiplierHasTwoSides(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	baseRevenue := w.kitchenRevenueFor(k, "pizza")
	basePenalty := w.kitchenPricePenalty(k)
	if basePenalty != 0 {
		t.Fatalf("base price carries a penalty of %d tiles", basePenalty)
	}

	if err := w.SetMenuPriceMultiplier(k, 150); err != nil {
		t.Fatal(err)
	}
	// The benefit: more per box.
	if got := w.kitchenRevenueFor(k, "pizza"); got <= baseRevenue {
		t.Errorf("raised price earns %d per box, want more than %d", got, baseRevenue)
	}
	// The cost: customers treat it as further away.
	if got := w.kitchenPricePenalty(k); got <= 0 {
		t.Errorf("raised price penalty = %d tiles, want a positive penalty", got)
	}

	if err := w.SetMenuPriceMultiplier(k, 80); err != nil {
		t.Fatal(err)
	}
	if got := w.kitchenRevenueFor(k, "pizza"); got >= baseRevenue {
		t.Errorf("lowered price earns %d per box, want less than %d", got, baseRevenue)
	}
	if got := w.kitchenPricePenalty(k); got >= 0 {
		t.Errorf("lowered price penalty = %d, want a discount (negative)", got)
	}
}

func TestMenuPriceIsBoundedByTheCityBand(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	for _, pct := range []int{0, 79, 151, 500} {
		if err := w.SetMenuPriceMultiplier(k, pct); err == nil {
			t.Errorf("menu price %d%% was accepted outside the 80-150 band", pct)
		}
	}
}

func TestPriceAwareKitchenChoice(t *testing.T) {
	w := bizWorld(t)
	// The fixture starts with one kitchen per item, so add a second one serving
	// the same item at a deliberately worse position. Without a rival there is no
	// choice to make and the rule would go untested.
	customer, item := w.City.Customers[0], w.City.Customers[0].Demands[0]
	orig, ok := w.City.Kitchens[0], true
	if !ok {
		t.Fatal("fixture has no kitchen")
	}
	rival := addRivalKitchen(t, w, item)
	near, far := orig, rival
	if mustDistance(w, rival.Pos, customer.Pos) < mustDistance(w, orig.Pos, customer.Pos) {
		near, far = rival, orig
	}
	nearCost, _ := w.kitchenRoutingCost(near, customer.Pos)
	farCost, _ := w.kitchenRoutingCost(far, customer.Pos)
	if nearCost >= farCost {
		t.Fatalf("fixture assumption broken: near cost %d is not below far cost %d", nearCost, farCost)
	}
	// At base prices the nearer kitchen is the one routed to.
	if chosen, _ := w.nearestKitchenFor(customer.Pos, item); chosen.ID != near.ID {
		t.Fatalf("chose %s at base prices, want the nearer %s", chosen.ID, near.ID)
	}

	// A raised price adds a routing penalty: the same kitchen now looks further
	// away to the customer, which is the cost side of the menu lever.
	w.Businesses[near.ID] = OwnedBusiness{KitchenID: near.ID, PriceMultiplierPct: 150}
	priced, _ := w.kitchenRoutingCost(near, customer.Pos)
	if priced <= nearCost {
		t.Fatalf("raised price did not raise routing cost: %d -> %d", nearCost, priced)
	}

	// When the penalty is large enough to close the gap, the far kitchen wins.
	// That is the whole rule: price competes with distance in the same units.
	if priced > farCost {
		if chosen, _ := w.nearestKitchenFor(customer.Pos, item); chosen.ID != far.ID {
			t.Errorf("chose %s when the near kitchen is priced above the far one, want %s", chosen.ID, far.ID)
		}
	} else {
		t.Skipf("the distance gap (%d) exceeds the maximum penalty, so price cannot flip this pair",
			farCost-nearCost)
	}

	// And at the floor price the discount can pull a customer back.
	w.Businesses[near.ID] = OwnedBusiness{KitchenID: near.ID, PriceMultiplierPct: 80}
	if discounted, _ := w.kitchenRoutingCost(near, customer.Pos); discounted >= nearCost {
		t.Errorf("a below-base price did not lower routing cost: %d -> %d", nearCost, discounted)
	}
}

// addRivalKitchen appends a kitchen serving item on the walkable tile furthest
// from every existing kitchen, so a test always has two rivals to choose between.
func addRivalKitchen(t *testing.T, w *World, item string) Kitchen {
	t.Helper()
	best, bestGap := Position{-1, -1}, -1
	for y, row := range w.City.Grid {
		for x := range row {
			p := Position{x, y}
			if !w.City.Walkable(p) || w.City.IsHidden(p) {
				continue
			}
			gap := 1 << 20
			for _, k := range w.City.Kitchens {
				if d := w.routeDistance(k.Pos, p); d >= 0 && d < gap {
					gap = d
				}
			}
			if gap > bestGap {
				best, bestGap = p, gap
			}
		}
	}
	if bestGap < 0 {
		t.Fatal("fixture has no second walkable tile for a rival kitchen")
	}
	kitchen := Kitchen{ID: "k_rival", Name: "Rival Kitchen", Pos: best, Menu: []string{item}}
	w.City.Kitchens = append(w.City.Kitchens, kitchen)
	return kitchen
}

// twoKitchenCustomer finds a customer and an item served by two reachable
// kitchens, returning the nearest and farthest of them.
func twoKitchenCustomer(w *World) (Customer, string, Kitchen, Kitchen, bool) {
	for _, cu := range w.City.Customers {
		for _, item := range cu.Demands {
			var serving []Kitchen
			for _, k := range w.City.Kitchens {
				if k.Serves(item) && w.City.Walkable(k.Pos) {
					serving = append(serving, k)
				}
			}
			if len(serving) < 2 {
				continue
			}
			near, far := serving[0], serving[0]
			for _, k := range serving[1:] {
				if mustDistance(w, k.Pos, cu.Pos) < mustDistance(w, near.Pos, cu.Pos) {
					near = k
				}
				if mustDistance(w, k.Pos, cu.Pos) > mustDistance(w, far.Pos, cu.Pos) {
					far = k
				}
			}
			if near.ID != far.ID {
				return cu, item, near, far, true
			}
		}
	}
	return Customer{}, "", Kitchen{}, Kitchen{}, false
}

// mustDistance is the route distance, or a large number when unreachable, so
// candidate kitchens can be compared without a nil-check at every call.
func mustDistance(w *World, from, to Position) int {
	if d := w.routeDistance(from, to); d >= 0 {
		return d
	}
	return 1 << 20
}

func TestUnpricedCityKeepsTheShortestRouteKitchen(t *testing.T) {
	// Without ownership the rule must be exactly the shortest route it always
	// was: every penalty is zero by construction.
	city, cfg := loadFixtureCity(t)
	w := newShippedWorld(t, city, cfg, 19)
	w.unlocked[MechBusiness] = true
	w.kitchenEconCfg = &KitchenEconomicsConfig{ItemPrice: map[string]int{"pizza": 40}, FoodCostPct: 30, OpexPerMonth: 100, WindowMonths: 3}
	w.businessCfg = nil
	w.Businesses = nil
	for _, k := range w.City.Kitchens {
		if got := w.kitchenPricePenalty(k.ID); got != 0 {
			t.Fatalf("kitchen %s carries a penalty %d with no ownership block", k.ID, got)
		}
	}
}

func TestBusinessMonthlyResultPostsToTheLedger(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	w.Businesses[k] = OwnedBusiness{KitchenID: k, PurchasePrice: 1000, PriceMultiplierPct: 100}
	// Put the clock on a month boundary so the closed month settles.
	w.Tick = w.ticksPerMonth
	before := w.Ledger.Money
	posted := w.billBusinesses()
	if posted == 0 {
		t.Fatal("nothing posted for a losing kitchen, so ownership has no downside")
	}
	if w.Ledger.Money == before {
		t.Error("ledger unchanged after posting a kitchen result")
	}
	// An empty kitchen loses exactly its opex: the loss is real, and it is the
	// opex the player chose when buying a kitchen with running costs.
	// posted is the magnitude of the bill, as billLeases reports it.
	if got, want := posted, w.kitchenOpexFor(k); got != want {
		t.Errorf("posted loss %d, want the opex %d", got, want)
	}
}

func TestBusinessHoldingsCountInTheScore(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	holdings := w.BusinessHoldingsValue()
	if holdings <= 0 {
		t.Fatalf("holdings value = %d", holdings)
	}
	// The score's cash term must count the kitchen, or buying one reads as a
	// loss the moment the money leaves.
	withKitchen := w.scoreCash()
	delete(w.Businesses, k)
	w.Ledger.Money += holdings // the counterfactual: the same capital as cash
	withoutKitchen := w.scoreCash()
	if withKitchen != withoutKitchen {
		t.Errorf("holding a kitchen scores %d, the same money in cash scores %d", withKitchen, withoutKitchen)
	}
}

func TestBankruptcyLiquidatesKitchensBeforeEnding(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	w.unlocked[MechCredit] = true
	w.creditCfg = &CreditConfig{CreditBase: 100, CreditPerTier: 0, InterestRate: 0}
	w.Mode = ModeStandard
	w.Tick = w.ticksPerMonth
	w.Ledger.Money = -1000
	w.checkBankruptcy()
	if !w.RunOver {
		t.Fatal("the run did not end below the credit line")
	}
	if len(w.Businesses) != 0 {
		t.Error("kitchens survived bankruptcy instead of being sold")
	}
	if w.FinalScore <= 0 {
		t.Errorf("final score = %d, want the sale proceeds to count", w.FinalScore)
	}
}

func TestBuyKitchenSlotsRaisesBasisAndOpex(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	opexBefore := w.kitchenOpexFor(k)
	money := w.Ledger.Money
	price, err := w.BuyKitchenSlots(k)
	if err != nil {
		t.Fatalf("buy slot: %v", err)
	}
	if w.Ledger.Money != money-price {
		t.Errorf("money = %d, want %d", w.Ledger.Money, money-price)
	}
	if got := w.kitchenOpexFor(k); got <= opexBefore {
		t.Errorf("opex = %d after a slot, want more than %d: capacity is a running cost", got, opexBefore)
	}
	owned := w.Businesses[k]
	if owned.ExtraSlots != 1 || owned.Capex != price {
		t.Errorf("owned = %+v, want one slot and capex %d", owned, price)
	}
}

func TestBusinessOwnershipNeedsTheMechanicAndConfig(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	w.unlocked[MechBusiness] = false
	if _, err := w.BuyBusiness(k); err == nil {
		t.Fatal("bought a kitchen with the mechanic locked")
	}
	w.unlocked[MechBusiness] = true
	w.businessCfg = nil
	if _, err := w.BuyBusiness(k); err == nil {
		t.Fatal("bought a kitchen with no ownership pricing")
	}
}

func TestBusinessSurvivesSaveAndReload(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMenuPriceMultiplier(k, 120); err != nil {
		t.Fatal(err)
	}
	if _, err := w.BuyKitchenSlots(k); err != nil {
		t.Fatal(err)
	}
	want := w.Businesses[k]

	city, cfg := loadFixtureCity(t)
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	restored.unlocked[MechBusiness] = true
	restored.kitchenEconCfg = w.kitchenEconCfg
	restored.businessCfg = w.businessCfg
	if err := restored.ImportState(w.ExportState()); err != nil {
		t.Fatalf("import: %v", err)
	}
	got, ok := restored.Businesses[k]
	if !ok {
		t.Fatal("owned kitchen lost across reload")
	}
	if got != want {
		t.Errorf("owned business after reload = %+v, want %+v", got, want)
	}
}

func TestBusinessConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*BusinessConfig, *CityConfig)
		ok   bool
	}{
		{"valid", func(*BusinessConfig, *CityConfig) {}, true},
		{"no multiple", func(b *BusinessConfig, _ *CityConfig) { b.ProfitMultiplePct = 0 }, false},
		{"inverted band", func(b *BusinessConfig, _ *CityConfig) { b.MinPricePct = 160 }, false},
		{"free price rise", func(b *BusinessConfig, _ *CityConfig) { b.PricePenaltyPerPct = 0 }, false},
		{"missing economics", func(_ *BusinessConfig, c *CityConfig) { c.KitchenEconomics = nil }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, cfg := loadFixtureCity(t)
			cfg.SchemaVersion = CitySchemaVersion
			cfg.Items = map[string]string{"pizza": "Pizza", "sushi": "Sushi"}
			cfg.KitchenEconomics = &KitchenEconomicsConfig{
				ItemPrice: map[string]int{"pizza": 40, "sushi": 60}, FoodCostPct: 35, OpexPerMonth: 200, WindowMonths: 3,
			}
			cfg.Business = &BusinessConfig{
				ProfitMultiplePct: 1200, MinPrice: 50, MinPricePct: 80, MaxPricePct: 150,
				PricePenaltyPerPct: 1.5, PriceBonusCapTiles: 4, SlotUpgradePrice: 300, SlotUpgradeOpex: 60,
			}
			tc.mut(cfg.Business, cfg)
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

func TestBusinessOffersListOwnedAndForSale(t *testing.T) {
	w := bizWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	offers := w.BusinessOffers()
	if len(offers) == 0 {
		t.Fatal("no business offers")
	}
	for _, o := range offers {
		if o.Owned {
			t.Fatalf("%s reads as owned before purchase", o.KitchenID)
		}
		if o.Ask <= 0 || o.Bid <= 0 {
			t.Errorf("%+v has no ask or bid", o)
		}
	}
	if _, err := w.BuyBusiness(k); err != nil {
		t.Fatal(err)
	}
	for _, o := range w.BusinessOffers() {
		if o.KitchenID != k {
			continue
		}
		if !o.Owned || o.CostBasis <= 0 || o.PriceMultiplierPct != 100 {
			t.Errorf("owned offer = %+v", o)
		}
	}
}
