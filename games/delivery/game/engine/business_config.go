package engine

// BusinessConfig prices owning a kitchen: the valuation multiple, the price band
// an owner may set, and the cost of extra capacity.
//
// The block is required to sell businesses. Two of its knobs exist purely to keep
// ownership a decision rather than free margin: the price band bounds the menu
// lever, and `price_penalty_per_pct` makes a higher price cost orders, which is
// the only reason the lever has two sides.
type BusinessConfig struct {
	// ProfitMultiplePct is the valuation multiple as whole percent of the
	// kitchen's trailing monthly profit: 1200 is twelve months' profit.
	// Required: positive.
	ProfitMultiplePct int `json:"profit_multiple_pct"`
	// MinPrice floors a valuation, so a kitchen with no history or a loss still
	// has a price and can be bought. Required: non-negative.
	MinPrice int `json:"min_price"`
	// MinPricePct and MaxPricePct bound an owner's menu price as a percentage of
	// the city's base item price. Required: 1..MaxPricePct.
	MinPricePct int `json:"min_price_pct"`
	MaxPricePct int `json:"max_price_pct"`
	// PricePenaltyPerPct is the routing penalty in tiles for each percent a
	// menu price sits above base. Required: non-negative. Zero would make a
	// higher price free margin, which is not a decision.
	PricePenaltyPerPct float64 `json:"price_penalty_per_pct"`
	// PriceBonusCapTiles bounds the discount in routing tiles a price below base
	// can earn, so a kitchen cannot be made infinitely attractive. Required:
	// non-negative.
	PriceBonusCapTiles int `json:"price_bonus_cap_tiles"`
	// SlotUpgradePrice is what one extra preparation slot costs, before the
	// pressure cost multiplier. Zero means the city does not sell slots.
	SlotUpgradePrice int `json:"slot_upgrade_price"`
	// SlotUpgradeOpex is the monthly running cost one extra slot adds to the
	// kitchen, so capacity is a commitment rather than a one-off purchase.
	SlotUpgradeOpex int `json:"slot_upgrade_opex"`
}

// SlotsUpgradeOffered reports whether this city sells extra preparation slots.
// A positive price is what enables it: a free slot would be a free upgrade, and
// zero is the documented way to say "not in this city".
func (cfg *BusinessConfig) SlotsUpgradeOffered() bool {
	return cfg != nil && cfg.SlotUpgradePrice > 0
}

// validateBusinessConfig checks the ownership block. A city that prices a
// business must give the menu lever both sides: an unbounded band, or a price
// rise that costs nothing, would make owning a kitchen a free-money button.
func validateBusinessConfig(cfg *CityConfig) []string {
	if cfg.Business == nil {
		return nil
	}
	var problems []string
	b := cfg.Business
	if b.ProfitMultiplePct <= 0 {
		problems = append(problems, "business.profit_multiple_pct must be > 0 (suggested 1200)")
	}
	if b.MinPrice < 0 {
		problems = append(problems, "business.min_price must be >= 0 (suggested 50)")
	}
	if b.MinPricePct <= 0 || b.MinPricePct > 100 {
		problems = append(problems, "business.min_price_pct must be in (0, 100] (suggested 80)")
	}
	if b.MaxPricePct < 100 || b.MaxPricePct > 300 {
		problems = append(problems, "business.max_price_pct must be in [100, 300] (suggested 150)")
	}
	if b.MaxPricePct < b.MinPricePct {
		problems = append(problems, "business.max_price_pct must be >= min_price_pct")
	}
	if b.PricePenaltyPerPct < 0 {
		problems = append(problems, "business.price_penalty_per_pct must be >= 0 (suggested 1.5)")
	}
	// A band that allows a rise but makes it free is not a decision.
	if b.MaxPricePct > 100 && b.PricePenaltyPerPct == 0 {
		problems = append(problems, "business.price_penalty_per_pct must be > 0 when max_price_pct allows a rise, or a higher price would be free margin (suggested 1.5)")
	}
	if b.PriceBonusCapTiles < 0 {
		problems = append(problems, "business.price_bonus_cap_tiles must be >= 0 (suggested 4)")
	}
	if b.SlotUpgradePrice < 0 {
		problems = append(problems, "business.slot_upgrade_price must be >= 0 (suggested 300)")
	}
	if b.SlotUpgradeOpex < 0 {
		problems = append(problems, "business.slot_upgrade_opex must be >= 0 (suggested 60)")
	}
	if cfg.KitchenEconomics == nil {
		problems = append(problems, "business requires the kitchen_economics block: without it a kitchen has no value to own")
	}
	return problems
}

// kitchenOpexWithSlots is a kitchen's monthly running cost including any
// capacity its owner has bought. Phase 4's opex is the zero-slots case.
func (w *World) kitchenOpexFor(kitchenID string) int {
	base := w.kitchenOpex()
	owned, ok := w.Businesses[kitchenID]
	if !ok || owned.ExtraSlots <= 0 || w.businessCfg == nil {
		return base
	}
	extra := int(float64(owned.ExtraSlots*int(w.businessCfg.SlotUpgradeOpex)) * w.CostMultiplier())
	return base + extra
}
