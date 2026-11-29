package engine

import (
	"fmt"
	"math"
	"sort"
)

// Business ownership.
//
// Phase 4 gave a kitchen a P&L; this lets the player buy one and run its menu.
// It is the largest decision in the epic because it is the only one that turns
// recurring income into the player's own, and it is the reason every other
// trade-off has a payoff to spend.
//
// Two rules keep it a decision rather than free money:
//
//   - **A price is a lever with two sides.** Raising a menu price earns more per
//     box but sends customers elsewhere, lowering it does the opposite. The
//     routing rule below is what makes that real, and the city's price band is
//     what stops either side being unbounded.
//   - **An owned kitchen's losses are the player's losses.** Every month its
//     profit (or its loss) posts to the checked account, and a loss is owed like
//     rent, so a kitchen bought at the top of a cycle can push a standard run
//     toward bankruptcy.

// OwnedBusiness is one kitchen the player owns. The purchase price is kept so a
// sale can report the realised gain, which is the only honest measure of whether
// the decision paid.
type OwnedBusiness struct {
	KitchenID string `json:"kitchen_id"`
	// BoughtTick and PurchasePrice record the transaction.
	BoughtTick    int64 `json:"bought_tick"`
	PurchasePrice int   `json:"purchase_price"`
	// PriceMultiplierPct scales this kitchen's menu price against the city's
	// base price, as whole percent. 100 is the base price; the city's band is
	// the permitted range.
	PriceMultiplierPct int `json:"price_multiplier_pct"`
	// Capex is what the player has spent on extra preparation slots, so a sale
	// can report the realised gain against the true cost basis.
	Capex int `json:"capex,omitempty"`
	// ExtraSlots is the preparation capacity bought on top of the authored one.
	ExtraSlots int `json:"extra_slots,omitempty"`
}

// cloneBusinesses returns a deep copy. OwnedBusiness is a value type with no
// pointers, but "no businesses" must be nil rather than an empty map: the field
// is omitempty, so an empty map would be written as absent and read back as nil,
// and a save round trip would then compare unequal to itself.
func cloneBusinesses(in map[string]OwnedBusiness) map[string]OwnedBusiness {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]OwnedBusiness, len(in))
	for id, owned := range in {
		out[id] = owned
	}
	return out
}

// businessCostBasis is everything the player has put into a kitchen.
func (b OwnedBusiness) businessCostBasis() int {
	return b.PurchasePrice + b.Capex
}

// BusinessValue is a kitchen's FAIR value: a multiple of its trailing profit,
// floored, and never below the configured minimum. It is the base every price
// derives from — the market's cycle scales it, the score and the bankruptcy
// liquidation value holdings with it — so those can never disagree about what a
// kitchen is fundamentally worth.
func (w *World) BusinessValue(kitchenID string) (int, bool) {
	if !w.businessEnabled() {
		return 0, false
	}
	econ, ok := w.KitchenEconomicsFor(kitchenID)
	if !ok {
		return 0, false
	}
	return w.businessPrice(econ.TrailingProfit), true
}

// BuyPrice is what buying a kitchen costs right now, and SellBid is what selling
// it banks. With a market they are this month's ask and bid, so both move with
// the sector's cycle and the bid sits below the ask by the spread. Without one
// both are the fair value, which is phase 5's behaviour.
func (w *World) BuyPrice(kitchenID string) (int, bool) {
	if w.marketCfg == nil {
		return w.BusinessValue(kitchenID)
	}
	if _, ok := w.KitchenEconomicsFor(kitchenID); !ok {
		return 0, false
	}
	if !w.businessEnabled() {
		return 0, false
	}
	return w.marketPrice(kitchenID, w.marketMonth()), true
}

func (w *World) SellBid(kitchenID string) (int, bool) {
	if w.marketCfg == nil {
		return w.BusinessValue(kitchenID)
	}
	if _, ok := w.KitchenEconomicsFor(kitchenID); !ok {
		return 0, false
	}
	if !w.businessEnabled() {
		return 0, false
	}
	return w.marketBid(kitchenID, w.marketMonth()), true
}

// businessPrice turns a trailing profit into a valuation. A negative trailing
// profit is worth the configured floor, not a negative price: the market will
// not pay you to take a business, it just will not pay much.
func (w *World) businessPrice(trailingProfit int) int {
	cfg := w.businessCfg
	multiple := float64(cfg.ProfitMultiplePct) / 100
	price := int(math.Round(float64(max(0, trailingProfit)) * multiple))
	if price < cfg.MinPrice {
		price = cfg.MinPrice
	}
	return price
}

// MenuPriceMultiplier is the current price multiplier for a kitchen as a
// fraction (1.0 at the city's base price).
func (w *World) MenuPriceMultiplier(kitchenID string) float64 {
	if owned, ok := w.Businesses[kitchenID]; ok && owned.PriceMultiplierPct > 0 {
		return float64(owned.PriceMultiplierPct) / 100
	}
	return 1
}

// kitchenRevenueFor is what one box of item sells for at this kitchen after its
// owner's price multiplier. Phase 4's base price is the 100% case.
func (w *World) kitchenRevenueFor(kitchenID, item string) int {
	base := w.kitchenRevenuePerBox(item)
	if base <= 0 {
		return 0
	}
	return int(math.Round(float64(base) * w.MenuPriceMultiplier(kitchenID)))
}

// kitchenFoodCostFor is the ingredient cost at this kitchen. The cost is a share
// of the BASE price, not of what the owner charges: raising a menu price is
// margin, not a dearer supplier, which is what makes the lever worth pulling.
func (w *World) kitchenFoodCostFor(kitchenID, item string) int {
	return w.kitchenFoodCostPerBox(item)
}

// kitchenPricePenalty is the extra routing cost a kitchen carries for pricing
// above the base. It is what makes a price a decision rather than free margin:
// customers compare the food's price against the detour, so an expensive kitchen
// loses orders to a cheaper one further away.
//
// The penalty is expressed in tiles so it composes with the distance rule that
// already decides the kitchen: at 100% it is zero, and each percent above base
// adds `price_penalty_per_pct` tiles of "distance". A lower price grants a
// discount in the same currency, bounded by `price_bonus_cap_tiles` so a
// kitchen cannot be made infinitely attractive.
func (w *World) kitchenPricePenalty(kitchenID string) int {
	mult := w.MenuPriceMultiplier(kitchenID)
	if mult == 1 || w.businessCfg == nil {
		return 0
	}
	cfg := w.businessCfg
	if mult > 1 {
		pct := (mult - 1) * 100
		return int(math.Round(pct * cfg.PricePenaltyPerPct))
	}
	pct := (1 - mult) * 100
	bonus := int(math.Round(pct * cfg.PricePenaltyPerPct))
	return -min(bonus, cfg.PriceBonusCapTiles)
}

// kitchenRoutingCost is the distance a customer "sees" to a kitchen: the real
// route plus the price penalty. It is the one place the price becomes behaviour.
func (w *World) kitchenRoutingCost(kitchen Kitchen, dest Position) (int, bool) {
	d := w.routeDistance(kitchen.Pos, dest)
	if d < 0 {
		return 0, false
	}
	penalty := w.kitchenPricePenalty(kitchen.ID)
	// A discounted kitchen can never be "closer than zero": the customer still
	// has to receive the food.
	return max(0, d+penalty), true
}

// BuyBusiness buys a kitchen at its current valuation. The price is charged now
// and from then on the kitchen's monthly profit — or loss — posts to the
// checked account.
func (w *World) BuyBusiness(kitchenID string) (*OwnedBusiness, error) {
	if err := w.guard(); err != nil {
		return nil, err
	}
	if !w.businessEnabled() {
		return nil, errLocked("owning businesses")
	}
	if _, ok := w.kitchenByID(kitchenID); !ok {
		return nil, fmt.Errorf("unknown kitchen %q", kitchenID)
	}
	if _, owned := w.Businesses[kitchenID]; owned {
		return nil, fmt.Errorf("kitchen %q is already yours", kitchenID)
	}
	// With a market, only what is actually for sale can be bought: the cycle
	// prices everything, but a listing is what a seller has put on the table, and
	// that is what makes timing a decision rather than a free pick.
	if w.marketCfg != nil {
		if listed, _ := w.listingState(kitchenID); !listed {
			return nil, fmt.Errorf("kitchen %q is not for sale this month", kitchenID)
		}
	}
	price, ok := w.BuyPrice(kitchenID)
	if !ok {
		return nil, fmt.Errorf("kitchen %q has no valuation", kitchenID)
	}
	if !w.canSpend(price) {
		return nil, fmt.Errorf("kitchen %q costs $%d, you have $%d", kitchenID, price, w.Ledger.Money)
	}
	if w.Businesses == nil {
		w.Businesses = map[string]OwnedBusiness{}
	}
	owned := OwnedBusiness{
		KitchenID:          kitchenID,
		BoughtTick:         w.Tick,
		PurchasePrice:      price,
		PriceMultiplierPct: 100,
	}
	w.Businesses[kitchenID] = owned
	w.recordCash(CashBusinessPurchase, -price, nil, "", "bought kitchen "+kitchenID)
	w.emit(EventBusinessBought, nil, fmt.Sprintf("bought kitchen %s for $%d", kitchenID, price))
	return &owned, nil
}

// SellBusiness sells an owned kitchen at its current bid. The realised gain is
// the sale price against everything put into it, so a kitchen sold after a good
// season reports what the decision actually earned.
func (w *World) SellBusiness(kitchenID string) (int, int, error) {
	if err := w.guard(); err != nil {
		return 0, 0, err
	}
	if !w.businessEnabled() {
		return 0, 0, errLocked("owning businesses")
	}
	owned, ok := w.Businesses[kitchenID]
	if !ok {
		return 0, 0, fmt.Errorf("you do not own kitchen %q", kitchenID)
	}
	bid, ok := w.SellBid(kitchenID)
	if !ok {
		return 0, 0, fmt.Errorf("kitchen %q has no valuation", kitchenID)
	}
	delete(w.Businesses, kitchenID)
	w.recordCash(CashBusinessSale, bid, nil, "", "sold kitchen "+kitchenID)
	realised := bid - owned.businessCostBasis()
	w.emit(EventBusinessSold, nil, fmt.Sprintf("sold kitchen %s for $%d (%+d)", kitchenID, bid, realised))
	return bid, realised, nil
}

// SetMenuPriceMultiplier sets an owned kitchen's menu price against the city's
// base, clamped to the configured band. The band is enforced here rather than
// rejected, because it is the rule the city states, not a caller's error.
func (w *World) SetMenuPriceMultiplier(kitchenID string, pct int) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !w.businessEnabled() {
		return errLocked("owning businesses")
	}
	owned, ok := w.Businesses[kitchenID]
	if !ok {
		return fmt.Errorf("you do not own kitchen %q", kitchenID)
	}
	if w.businessCfg == nil {
		return fmt.Errorf("this city has no menu pricing")
	}
	low, high := w.businessCfg.MinPricePct, w.businessCfg.MaxPricePct
	if pct < low || pct > high {
		return fmt.Errorf("menu price must be between %d%% and %d%% of base (got %d%%)", low, high, pct)
	}
	owned.PriceMultiplierPct = pct
	w.Businesses[kitchenID] = owned
	return nil
}

// BuyKitchenSlots buys extra preparation capacity for an owned kitchen. The
// capex raises the cost basis (so a sale reports it) and the monthly opex (so
// capacity is a running commitment, not a one-off purchase).
func (w *World) BuyKitchenSlots(kitchenID string) (int, error) {
	if err := w.guard(); err != nil {
		return 0, err
	}
	if !w.businessEnabled() {
		return 0, errLocked("owning businesses")
	}
	owned, ok := w.Businesses[kitchenID]
	if !ok {
		return 0, fmt.Errorf("you do not own kitchen %q", kitchenID)
	}
	if !w.businessCfg.SlotsUpgradeOffered() {
		return 0, fmt.Errorf("this city does not sell extra preparation slots")
	}
	price := int(math.Ceil(float64(w.businessCfg.SlotUpgradePrice) * w.CostMultiplier()))
	if !w.canSpend(price) {
		return 0, fmt.Errorf("an extra preparation slot costs $%d, you have $%d", price, w.Ledger.Money)
	}
	owned.ExtraSlots++
	owned.Capex += price
	w.Businesses[kitchenID] = owned
	w.recordCash(CashBusinessCapex, -price, nil, "", "extra prep slot for "+kitchenID)
	w.emit(EventBusinessCapex, nil, fmt.Sprintf("bought a prep slot for %s for $%d", kitchenID, price))
	return price, nil
}

// billBusinesses posts every owned kitchen's monthly result to the checked
// account. It runs with the recurring bills, so a losing kitchen is owed like
// rent and can take the balance down — which is what makes owning one a risk
// rather than a guaranteed upgrade.
func (w *World) billBusinesses() int {
	if !w.businessEnabled() {
		return 0
	}
	total := 0
	ids := make([]string, 0, len(w.Businesses))
	for id := range w.Businesses {
		ids = append(ids, id)
	}
	// Id order, so two runs with the same decisions post the same rows in the
	// same order and a replay's statement matches.
	sort.Strings(ids)
	for _, id := range ids {
		econ, ok := w.KitchenEconomicsFor(id)
		if !ok {
			continue
		}
		// The month that just closed is the one being settled: at a month
		// boundary the newest bucket has only the tick 0 row so far.
		month := int(w.Tick/w.ticksPerMonth) - 1
		if month < 0 || month >= len(econ.Months) {
			continue
		}
		profit := econ.Months[month].Profit
		if profit == 0 {
			continue
		}
		kind := CashBusinessIncome
		if profit < 0 {
			kind = CashBusinessLoss
		}
		total -= w.recordCash(kind, profit, nil, "", "kitchen "+id+" monthly result")
	}
	return total
}

// BusinessHoldingsValue is what the player's owned kitchens would sell for now.
// It is part of the score's capital term and the net-worth reading, exactly as
// the fleet's resale value is: without it, buying a kitchen would read as a pure
// loss the moment the money left.
func (w *World) BusinessHoldingsValue() int {
	if !w.businessEnabled() {
		return 0
	}
	total := 0
	ids := make([]string, 0, len(w.Businesses))
	for id := range w.Businesses {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if value, ok := w.SellBid(id); ok {
			total += value
		}
	}
	return total
}

// LiquidateBusinesses sells every owned kitchen at its bid. Bankruptcy calls
// this before the run ends, so a finished run's score counts what the kitchens
// could actually be turned into rather than zero.
func (w *World) LiquidateBusinesses(reason string) int {
	if !w.businessEnabled() || len(w.Businesses) == 0 {
		return 0
	}
	ids := make([]string, 0, len(w.Businesses))
	for id := range w.Businesses {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	total := 0
	for _, id := range ids {
		bid, ok := w.SellBid(id)
		if !ok {
			delete(w.Businesses, id)
			continue
		}
		delete(w.Businesses, id)
		w.recordCash(CashBusinessSale, bid, nil, "", "forced sale of "+id+" ("+reason+")")
		total += bid
	}
	if total > 0 {
		w.emit(EventBusinessLiquidated, nil, fmt.Sprintf("kitchens sold for $%d (%s)", total, reason))
	}
	return total
}

// BusinessOffer is one kitchen as a client sees it: what it is worth, what it
// would cost, and how it is being run.
type BusinessOffer struct {
	KitchenID string
	// Owned is true for a kitchen the player already has.
	Owned bool
	// Ask is what buying it costs now; Bid is what selling an owned one banks.
	Ask int
	Bid int
	// TrailingProfit and MonthProfit are the economics the price is derived from.
	TrailingProfit int
	MonthProfit    int
	// PriceMultiplierPct is the owner's menu price, 100 when not owned.
	PriceMultiplierPct int
	// ExtraSlots is preparation capacity bought beyond the authored slots.
	ExtraSlots int
	// CostBasis and UnrealisedGain are only meaningful while owned: what the
	// player has put in, and the bid against it.
	CostBasis      int
	UnrealisedGain int
	// Sector is the market group this kitchen is priced with (its first menu
	// item), and its multiple moves on that sector's cycle.
	Sector string
	// Listed reports whether a market listing is open for it, with the exclusive
	// tick the offer lapses on.
	Listed         bool
	OfferUntilTick int64
}

// BusinessOffers lists every revealed kitchen that has a valuation, ordered by
// id so a panel renders a stable list.
func (w *World) BusinessOffers() []BusinessOffer {
	if !w.businessEnabled() {
		return nil
	}
	out := make([]BusinessOffer, 0, len(w.City.Kitchens))
	for _, k := range w.City.Kitchens {
		if w.City.IsHidden(k.Pos) {
			continue
		}
		econ, ok := w.KitchenEconomicsFor(k.ID)
		if !ok {
			continue
		}
		ask, _ := w.BuyPrice(k.ID)
		bid, _ := w.SellBid(k.ID)
		offer := BusinessOffer{
			KitchenID: k.ID, Ask: ask, Bid: bid,
			TrailingProfit:     econ.TrailingProfit,
			PriceMultiplierPct: 100,
			Sector:             w.sectorOf(k.ID),
		}
		if w.marketCfg != nil {
			offer.Listed, offer.OfferUntilTick = w.listingState(k.ID)
		}
		if last := len(econ.Months) - 1; last >= 0 {
			offer.MonthProfit = econ.Months[last].Profit
		}
		if owned, ok := w.Businesses[k.ID]; ok {
			offer.Owned = true
			offer.PriceMultiplierPct = max(100, owned.PriceMultiplierPct)
			offer.ExtraSlots = owned.ExtraSlots
			offer.CostBasis = owned.businessCostBasis()
			offer.UnrealisedGain = offer.Bid - offer.CostBasis
		}
		out = append(out, offer)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].KitchenID < out[j].KitchenID })
	return out
}

// businessEnabled requires the mechanic, the economics block that gives a
// kitchen a value at all, and the ownership block that prices one.
func (w *World) businessEnabled() bool {
	return w.businessCfg != nil && w.kitchenEconCfg != nil && w.Unlocked(MechBusiness)
}
