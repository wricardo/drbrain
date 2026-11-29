package engine

import (
	"math"
	"testing"
)

// marketWorld builds the fixture city with ownership AND the market running, so
// the cycle, the spread and the listings can be exercised.
func marketWorld(t *testing.T) *World {
	t.Helper()
	w := bizWorld(t)
	w.marketCfg = &MarketConfig{
		CycleMonths:       6,
		AmplitudePct:      40,
		NoisePct:          10,
		ListingsPerMonth:  len(w.City.Kitchens), // every kitchen listable, so a purchase is always possible
		OfferWindowMonths: 2,
		SpreadPct:         12,
		HistoryMonths:     6,
	}
	return w
}

func TestMarketMultipleCyclesAndIsReproducible(t *testing.T) {
	w := marketWorld(t)
	sector := w.sectorOf(firstKitchenID(w))
	// The wave must actually move: a constant multiple would make "when" moot.
	seen := map[int]bool{}
	low, high := math.Inf(1), math.Inf(-1)
	for month := int64(0); month < 12; month++ {
		m := w.marketMultiple(sector, month)
		if m < low {
			low = m
		}
		if m > high {
			high = m
		}
		seen[int(math.Round(m*100))] = true
	}
	if high-low < 0.2 {
		t.Fatalf("the multiple barely moves: %.3f..%.3f", low, high)
	}
	if len(seen) < 5 {
		t.Errorf("only %d distinct multiples over 12 months", len(seen))
	}
	if low <= 0 {
		t.Errorf("the multiple reached %.3f, which would price a kitchen at nothing", low)
	}

	// Same seed, same sector, same month: identical, with nothing saved.
	city, cfg := loadFixtureCity(t)
	restored, err := NewWorldRestore(city, cfg, w.Seed)
	if err != nil {
		t.Fatal(err)
	}
	restored.marketCfg = w.marketCfg
	restored.unlocked[MechBusiness] = true
	restored.kitchenEconCfg = w.kitchenEconCfg
	restored.businessCfg = w.businessCfg
	for month := int64(0); month < 6; month++ {
		if got, want := restored.marketMultiple(sector, month), w.marketMultiple(sector, month); got != want {
			t.Fatalf("month %d multiple after reload = %.6f, want %.6f", month, got, want)
		}
	}
}

func TestSectorsPeakAtDifferentTimes(t *testing.T) {
	w := marketWorld(t)
	// Two sectors must have different phases, or owning two kitchens would be
	// one decision wearing two hats.
	phaseA := w.marketMultiple("pizza", 0) - w.marketMultiple("pizza", 1)
	phaseB := w.marketMultiple("sushi", 0) - w.marketMultiple("sushi", 1)
	if math.Abs(phaseA-phaseB) < 1e-9 {
		t.Fatal("two sectors move in lockstep, so sector choice is not a decision")
	}
}

func TestBidSitsBelowAskByTheSpread(t *testing.T) {
	w := marketWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	ask, _ := w.BuyPrice(k)
	bid, _ := w.SellBid(k)
	if bid >= ask {
		t.Fatalf("bid %d is not below ask %d, so a round trip would be free", bid, ask)
	}
	want := ask * (100 - w.marketCfg.SpreadPct) / 100
	if bid != want {
		t.Errorf("bid = %d, want %d (ask %d less %d%%)", bid, want, ask, w.marketCfg.SpreadPct)
	}
}

func TestMarketPricesAHigherMultipleAsDearer(t *testing.T) {
	w := marketWorld(t)
	k := firstKitchenID(w)
	profitKitchen(w, k, 40)
	sector := w.sectorOf(k)
	// Find the cheapest and dearest months in one cycle and prove the ask
	// follows the multiple in the same direction.
	cheapMonth, dearMonth := int64(0), int64(0)
	cheap, dear := math.Inf(1), math.Inf(-1)
	for month := int64(0); month < int64(w.marketCfg.CycleMonths); month++ {
		m := w.marketMultiple(sector, month)
		if m < cheap {
			cheap, cheapMonth = m, month
		}
		if m > dear {
			dear, dearMonth = m, month
		}
	}
	econ, _ := w.KitchenEconomicsFor(k)
	cheapPrice := w.marketPriceFor(econ.TrailingProfit, sector, cheapMonth)
	dearPrice := w.marketPriceFor(econ.TrailingProfit, sector, dearMonth)
	if dearPrice <= cheapPrice {
		t.Errorf("dear month %d prices %d, cheap month %d prices %d", dearMonth, dearPrice, cheapMonth, cheapPrice)
	}
}

func TestListingsAreDeterministicAndLapse(t *testing.T) {
	w := marketWorld(t)
	first := w.MarketListings()
	if len(first) == 0 {
		t.Fatal("no listings with listings_per_month set")
	}
	// Stable for the same tick.
	again := w.MarketListings()
	if len(again) != len(first) {
		t.Fatalf("listings changed between reads: %d vs %d", len(first), len(again))
	}
	for i := range first {
		if first[i].KitchenID != again[i].KitchenID {
			t.Fatalf("listing %d changed between reads", i)
		}
	}
	// Each carries an exclusive deadline and the sector it belongs to.
	for _, listing := range first {
		if listing.OfferUntilTick <= w.Tick {
			t.Errorf("%s lapses at %d, already past tick %d", listing.KitchenID, listing.OfferUntilTick, w.Tick)
		}
		if listing.Sector == "" {
			t.Errorf("%s has no sector", listing.KitchenID)
		}
	}

	// Past the window, a listing from the first month is gone.
	w.Tick = (int64(w.marketCfg.OfferWindowMonths) + 1) * w.ticksPerMonth
	for _, listing := range w.MarketListings() {
		if listing.OfferUntilTick <= w.Tick {
			t.Errorf("expired listing %s survived past its deadline %d", listing.KitchenID, listing.OfferUntilTick)
		}
	}
}

func TestOwningAKitchenRemovesItFromListings(t *testing.T) {
	w := marketWorld(t)
	for _, listing := range w.MarketListings() {
		if _, owned := w.Businesses[listing.KitchenID]; owned {
			t.Fatalf("%s is listed while owned", listing.KitchenID)
		}
	}
	// Take the first listing and buy it.
	listings := w.MarketListings()
	first := listings[0]
	w.Ledger.Money = 100000
	if _, err := w.BuyBusiness(first.KitchenID); err != nil {
		t.Fatalf("buy a listed kitchen: %v", err)
	}
	for _, listing := range w.MarketListings() {
		if listing.KitchenID == first.KitchenID {
			t.Errorf("%s is still listed after purchase", first.KitchenID)
		}
	}
}

func TestBuyingUnlistedKitchenIsRefused(t *testing.T) {
	w := marketWorld(t)
	w.marketCfg.ListingsPerMonth = 0 // nothing for sale
	w.Ledger.Money = 100000
	if _, err := w.BuyBusiness(firstKitchenID(w)); err == nil {
		t.Fatal("bought a kitchen that is not for sale")
	}
}

func TestMarketIsAbsentWithoutTheBlock(t *testing.T) {
	w := bizWorld(t) // no marketCfg
	k := firstKitchenID(w)
	ask, _ := w.BuyPrice(k)
	bid, _ := w.SellBid(k)
	// Without a market both are the fair value, which is phase 5's behaviour.
	fair, _ := w.BusinessValue(k)
	if ask != fair || bid != fair {
		t.Errorf("ask %d / bid %d differ from the fair value %d without a market", ask, bid, fair)
	}
	if got := w.MarketListings(); len(got) != 0 {
		t.Errorf("%d listings with no market block", len(got))
	}
	if got := w.MarketHistory(); len(got) != 0 {
		t.Errorf("%d sector histories with no market block", len(got))
	}
}

func TestMarketHistoryPublishesTheCycle(t *testing.T) {
	w := marketWorld(t)
	w.Tick = 4 * w.ticksPerMonth
	history := w.MarketHistory()
	if len(history) == 0 {
		t.Fatal("no sector history")
	}
	for _, h := range history {
		if len(h.Months) == 0 || len(h.Months) > w.marketCfg.HistoryMonths {
			t.Errorf("sector %s published %d months", h.Sector, len(h.Months))
		}
		if h.FirstMonth+int64(len(h.Months))-1 != w.marketMonth() {
			t.Errorf("sector %s history ends at %d, want the current month %d",
				h.Sector, h.FirstMonth+int64(len(h.Months))-1, w.marketMonth())
		}
	}
}

func TestMarketConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*MarketConfig, *CityConfig)
		ok   bool
	}{
		{"valid", func(*MarketConfig, *CityConfig) {}, true},
		{"no spread", func(m *MarketConfig, _ *CityConfig) { m.SpreadPct = 0 }, false},
		{"amplitude too high", func(m *MarketConfig, _ *CityConfig) { m.AmplitudePct = 100 }, false},
		{"no cycle", func(m *MarketConfig, _ *CityConfig) { m.CycleMonths = 0 }, false},
		{"no business block", func(_ *MarketConfig, c *CityConfig) { c.Business = nil }, false},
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
			cfg.Market = &MarketConfig{
				CycleMonths: 6, AmplitudePct: 40, NoisePct: 10, ListingsPerMonth: 1,
				OfferWindowMonths: 2, SpreadPct: 12, HistoryMonths: 6,
			}
			tc.mut(cfg.Market, cfg)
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

func TestListingsNeverRepeatAKitchen(t *testing.T) {
	// A kitchen can be drawn in month N and again in month N+1 while the first
	// offer is still open. The market must offer it once: a duplicate breaks any
	// client that keys the list by kitchen id, and it is a lie besides — there is
	// one kitchen to sell.
	//
	// The fixture has ONE revealed kitchen, so every month's draw is that kitchen
	// and every open window would list it again. That is the sharpest possible
	// case: with the dedup removed this yields as many rows as open months.
	w := marketWorld(t)
	w.marketCfg.OfferWindowMonths = 4
	revealed := 0
	for _, k := range w.City.Kitchens {
		if !w.City.IsHidden(k.Pos) {
			revealed++
		}
	}
	if revealed == 0 {
		t.Fatal("fixture reveals no kitchen, so nothing can be listed")
	}
	w.Tick = 2 * w.ticksPerMonth // several offer windows are open at once
	listings := w.MarketListings()
	if len(listings) == 0 {
		t.Fatal("no listing where one kitchen is available")
	}
	if len(listings) != revealed {
		t.Fatalf("%d listings for %d revealed kitchens at tick %d: the same kitchen is listed %d times",
			len(listings), revealed, w.Tick, len(listings))
	}
	seen := map[string]bool{}
	for _, listing := range listings {
		if seen[listing.KitchenID] {
			t.Fatalf("kitchen %s listed twice", listing.KitchenID)
		}
		seen[listing.KitchenID] = true
	}
}
