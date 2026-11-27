package engine

import (
	"fmt"
	"math"
	"slices"
	"sort"
)

// ContractsConfig prices optional monthly commitments. Curves are evaluated at
// the month's opening pressure, never at the later acceptance or payment tick.
type ContractsConfig struct {
	OffersPerMonth   int                    `json:"offers_per_month"`
	OfferWindowTicks int64                  `json:"offer_window_ticks"`
	MaxActive        int                    `json:"max_active"`
	DistrictVolume   DistrictVolumeConfig   `json:"district_volume"`
	KitchenExclusive KitchenExclusiveConfig `json:"kitchen_exclusive"`
	ZeroExpiry       ZeroExpiryConfig       `json:"zero_expiry"`
	missing          []string
}

// UnmarshalJSON records missing knobs for the loader. Required:
// offers_per_month, offer_window_ticks, max_active, and every field of all
// four curves in each of the three kind blocks (a partial curve is an error,
// not a defaulted one).
func (c *ContractsConfig) UnmarshalJSON(raw []byte) error {
	type plain ContractsConfig
	var value plain
	required := []string{"offers_per_month", "offer_window_ticks", "max_active", "district_volume.min_on_time_rate"}
	for _, curve := range []string{
		"district_volume.orders", "district_volume.bonus", "district_volume.penalty",
		"kitchen_exclusive.penalty_each", "zero_expiry.ticks", "zero_expiry.bonus", "zero_expiry.penalty",
	} {
		for _, field := range []string{"base", "per_p", "min", "max"} {
			required = append(required, curve+"."+field)
		}
	}
	missing, err := decodeRequiredConfig(raw, &value, required...)
	if err != nil {
		return err
	}
	*c = ContractsConfig(value)
	c.missing = missing
	return nil
}

// DistrictVolumeConfig prices a district_volume contract: the target is the
// number of orders (evaluated at the month's opening pressure), the contract
// pays Bonus and charges Penalty when the on-time rate over its outcomes falls
// below MinOnTimeRate. All four knobs are required.
type DistrictVolumeConfig struct {
	Orders        Curve   `json:"orders"`
	MinOnTimeRate float64 `json:"min_on_time_rate"`
	Bonus         Curve   `json:"bonus"`
	Penalty       Curve   `json:"penalty"`
}

// KitchenExclusiveConfig prices a kitchen_exclusive contract: the player holds
// the kitchen for the month and pays PenaltyEach (per missed outcome) for
// every qualifying order it fails. Required.
type KitchenExclusiveConfig struct {
	PenaltyEach Curve `json:"penalty_each"`
}

// ZeroExpiryConfig prices a zero_expiry contract: Ticks (from the curve, in
// ticks) is the window length pinned at acceptance, the contract pays Bonus on
// success and charges Penalty on failure. All three curves are required.
type ZeroExpiryConfig struct {
	Ticks   Curve `json:"ticks"`
	Bonus   Curve `json:"bonus"`
	Penalty Curve `json:"penalty"`
}

// ContractKind names the rule set behind a monthly contract offer. The three
// kinds are the only ones the offer generator produces, and each has its own
// config block (DistrictVolumeConfig, KitchenExclusiveConfig,
// ZeroExpiryConfig).
type ContractKind string

const (
	ContractDistrictVolume   ContractKind = "district_volume"
	ContractKitchenExclusive ContractKind = "kitchen_exclusive"
	ContractZeroExpiry       ContractKind = "zero_expiry"
)

// ContractOffer is a deterministic quote. EndTick and OfferUntilTick are
// exclusive: outcomes at the next month's opening belong to the next month.
type ContractOffer struct {
	ID             string       `json:"id"`
	Kind           ContractKind `json:"kind"`
	Month          int          `json:"month"`
	StartTick      int64        `json:"start_tick"`
	EndTick        int64        `json:"end_tick"`
	OfferUntilTick int64        `json:"offer_until_tick"`
	District       string       `json:"district,omitempty"`
	KitchenID      string       `json:"kitchen_id,omitempty"`
	Target         int          `json:"target,omitempty"`
	MinOnTimeRate  float64      `json:"min_on_time_rate,omitempty"`
	Bonus          int          `json:"bonus,omitempty"`
	Penalty        int          `json:"penalty,omitempty"`
	PenaltyEach    int          `json:"penalty_each,omitempty"`
}

// Contract stores the accepted quote as well as progress and settlement, so
// neither a later tier nor loading a save can rewrite a player's commitment.
type Contract struct {
	ContractOffer
	AcceptedTick int64 `json:"accepted_tick"`
	Delivered    int   `json:"delivered,omitempty"`
	OnTime       int   `json:"on_time,omitempty"`
	Outcomes     int   `json:"outcomes,omitempty"`
	Failures     int   `json:"failures,omitempty"`
	Settled      bool  `json:"settled,omitempty"`
	Succeeded    bool  `json:"succeeded,omitempty"`
	SettledTick  int64 `json:"settled_tick,omitempty"`
}

func validateContractsConfig(cfg *CityConfig) []string {
	c := cfg.Contracts
	if c == nil {
		return nil
	}
	var problems []string
	for _, field := range c.missing {
		problems = append(problems, "contracts."+field+" is required (suggested 1)")
	}
	if c.OffersPerMonth <= 0 {
		problems = append(problems, "contracts.offers_per_month must be > 0 (suggested 3)")
	}
	if c.MaxActive <= 0 {
		problems = append(problems, "contracts.max_active must be > 0 (suggested 2)")
	}
	if c.OfferWindowTicks <= 0 || c.OfferWindowTicks >= int64(cfg.TicksPerMonth) {
		problems = append(problems, "contracts.offer_window_ticks must be > 0 and < ticks_per_month (suggested 240)")
	}
	if rate := c.DistrictVolume.MinOnTimeRate; math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 || rate > 1 {
		problems = append(problems, "contracts.district_volume.min_on_time_rate must be finite and in [0, 1] (suggested 0.9)")
	}
	for _, entry := range []struct {
		name    string
		curve   Curve
		minimum float64
	}{
		{"district_volume.orders", c.DistrictVolume.Orders, 1},
		{"district_volume.bonus", c.DistrictVolume.Bonus, 0},
		{"district_volume.penalty", c.DistrictVolume.Penalty, 0},
		{"kitchen_exclusive.penalty_each", c.KitchenExclusive.PenaltyEach, 0},
		{"zero_expiry.ticks", c.ZeroExpiry.Ticks, 1},
		{"zero_expiry.bonus", c.ZeroExpiry.Bonus, 0},
		{"zero_expiry.penalty", c.ZeroExpiry.Penalty, 0},
	} {
		prefix := "contracts." + entry.name
		for _, field := range []struct {
			name  string
			value float64
		}{{"base", entry.curve.Base}, {"per_p", entry.curve.PerP}, {"min", entry.curve.Min}, {"max", entry.curve.Max}} {
			if math.IsNaN(field.value) || math.IsInf(field.value, 0) {
				problems = append(problems, prefix+"."+field.name+" must be finite (suggested 1)")
			}
		}
		if entry.curve.Min < entry.minimum || entry.curve.Min > entry.curve.Max {
			problems = append(problems, fmt.Sprintf("%s.min must be >= %g and <= max (suggested %g)", prefix, entry.minimum, entry.minimum))
		}
	}
	if c.ZeroExpiry.Ticks.Max > float64(int64(cfg.TicksPerMonth)-c.OfferWindowTicks) {
		problems = append(problems, "contracts.zero_expiry.ticks.max must fit within ticks_per_month - contracts.offer_window_ticks (suggested 120)")
	}
	return problems
}

func (w *World) contractsEnabled() bool {
	return w.contractsCfg != nil && w.Unlocked(MechContracts)
}

// contractOpeningTier excludes changes made during the opening tick itself:
// offers must be identical before and after that tick's council phase.
func (w *World) contractOpeningTier(start int64) (int, int64, bool) {
	tier, since := 0, int64(0)
	unlocked := len(w.tiers) == 0
	for _, applied := range w.TierLog {
		if applied.Tick >= start && applied.Index != 0 {
			break
		}
		tier, since = applied.Index, applied.Tick
		if !applied.Skipped && slices.Contains(w.tiers[applied.Index].Unlocks, string(MechContracts)) {
			unlocked = true
		}
	}
	return tier, since, unlocked
}

func (w *World) contractMarket(start int64) *City {
	city := w.contractsBaseCity.Clone()
	for _, applied := range w.TierLog {
		if applied.Tick >= start && applied.Index != 0 {
			break
		}
		if applied.Skipped {
			continue
		}
		// These exact effects already committed successfully to the live city.
		// An error here is an internal replay invariant violation, not an empty
		// market that should silently remove the month's offers.
		if err := city.applyEffects(w.tiers[applied.Index].Effects); err != nil {
			panic(fmt.Sprintf("contract market tier %d replay: %v", applied.Index, err))
		}
	}
	return city
}

func (w *World) monthlyContractOffers() []ContractOffer {
	if !w.contractsEnabled() {
		return nil
	}
	month := w.Tick / w.ticksPerMonth
	start := month * w.ticksPerMonth
	if w.contractOfferMonth == month && w.contractOffers != nil {
		return w.contractOffers
	}
	tier, since, unlocked := w.contractOpeningTier(start)
	if !unlocked {
		return nil
	}
	market := World{City: w.contractMarket(start)}
	market.rebuildCustomerDistricts()
	visibleDistricts := make(map[string]bool, len(market.districtNames))
	for _, customer := range market.City.Customers {
		if !market.City.IsHidden(customer.Pos) {
			visibleDistricts[market.CustomerDistrict(customer.ID)] = true
		}
	}
	districts := make([]string, 0, len(visibleDistricts))
	for _, district := range market.districtNames {
		if visibleDistricts[district] {
			districts = append(districts, district)
		}
	}
	kitchens := make([]string, 0, len(market.City.Kitchens))
	for _, kitchen := range market.City.Kitchens {
		if !market.City.IsHidden(kitchen.Pos) {
			kitchens = append(kitchens, kitchen.ID)
		}
	}
	sort.Strings(kitchens)
	p := float64(tier) + w.pressureCfg.AlphaPerMonth*float64(start-since)/float64(w.ticksPerMonth)
	c := w.contractsCfg
	offers := make([]ContractOffer, 0, c.OffersPerMonth)
	rotation := Roll(w.Seed, month, "contracts:template", 3)
	for i := range c.OffersPerMonth {
		offer := ContractOffer{
			ID: fmt.Sprintf("contract_%d_%d", month+1, i+1), Month: int(month) + 1,
			StartTick: start, EndTick: start + w.ticksPerMonth, OfferUntilTick: start + c.OfferWindowTicks,
		}
		switch (i + rotation) % 3 {
		case 0:
			if len(districts) > 0 {
				offer.Kind = ContractDistrictVolume
				offer.District = Pick(w.Seed, month, fmt.Sprintf("contracts:district:%d", i), districts)
				offer.Target = int(math.Round(c.DistrictVolume.Orders.At(p)))
				offer.MinOnTimeRate = c.DistrictVolume.MinOnTimeRate
				offer.Bonus = int(math.Round(c.DistrictVolume.Bonus.At(p)))
				offer.Penalty = int(math.Round(c.DistrictVolume.Penalty.At(p)))
			}
		case 1:
			if len(kitchens) > 0 {
				offer.Kind = ContractKitchenExclusive
				offer.KitchenID = Pick(w.Seed, month, fmt.Sprintf("contracts:kitchen:%d", i), kitchens)
				offer.PenaltyEach = int(math.Round(c.KitchenExclusive.PenaltyEach.At(p)))
			}
		}
		if offer.Kind == "" {
			offer.Kind = ContractZeroExpiry
			offer.Target = int(math.Round(c.ZeroExpiry.Ticks.At(p)))
			offer.Bonus = int(math.Round(c.ZeroExpiry.Bonus.At(p)))
			offer.Penalty = int(math.Round(c.ZeroExpiry.Penalty.At(p)))
		}
		offers = append(offers, offer)
	}
	w.contractOffers, w.contractOfferMonth = offers, month
	return offers
}

func (w *World) contractAccepted(id string) bool {
	month := monthForTick(w.Tick, w.ticksPerMonth)
	for i := len(w.Contracts) - 1; i >= 0; i-- {
		if w.Contracts[i].Month < month {
			break
		}
		if w.Contracts[i].ID == id {
			return true
		}
	}
	return false
}

// ContractOffers returns open-window, not-yet-accepted quotes.
// It owns the returned slice so callers cannot change cached terms.
func (w *World) ContractOffers() []ContractOffer {
	if w.RunOver {
		return nil
	}
	var out []ContractOffer
	for _, offer := range w.monthlyContractOffers() {
		if w.Tick < offer.OfferUntilTick && !w.contractAccepted(offer.ID) {
			out = append(out, offer)
		}
	}
	return out
}

// AcceptContract takes one of the month's open offers. It requires the
// contracts mechanic and a configured block, refuses an id that is not in the
// live offer window, refuses an expired offer, and enforces MaxActive plus the
// per-kitchen exclusivity rule. The accepted offer is stored verbatim (quote
// included) so a later tier or a reload cannot rewrite what the player
// committed to; a zero-expiry contract additionally pins EndTick at acceptance.
func (w *World) AcceptContract(id string) error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.requireMechanic(MechContracts, "contracts"); err != nil {
		return err
	}
	if !w.contractsEnabled() {
		return fmt.Errorf("contracts are not configured")
	}
	var selected *ContractOffer
	for i := range w.monthlyContractOffers() {
		if w.contractOffers[i].ID == id {
			selected = &w.contractOffers[i]
			break
		}
	}
	if selected == nil {
		return fmt.Errorf("no contract offer %q", id)
	}
	if w.Tick >= selected.OfferUntilTick {
		return fmt.Errorf("contract offer %q closed at tick %d", id, selected.OfferUntilTick)
	}
	if w.contractAccepted(id) {
		return fmt.Errorf("contract %q is already accepted", id)
	}
	active := 0
	for i := len(w.Contracts) - 1; i >= 0; i-- {
		c := &w.Contracts[i]
		if c.Month < selected.Month {
			break
		}
		if !c.Settled && w.Tick < c.EndTick {
			active++
			if c.Kind == ContractKitchenExclusive && selected.Kind == c.Kind && c.KitchenID == selected.KitchenID {
				return fmt.Errorf("kitchen %q already has an exclusive contract", c.KitchenID)
			}
		}
	}
	if active >= w.contractsCfg.MaxActive {
		return fmt.Errorf("at most %d active contracts are allowed", w.contractsCfg.MaxActive)
	}
	accepted := Contract{ContractOffer: *selected, AcceptedTick: w.Tick}
	if accepted.Kind == ContractZeroExpiry {
		accepted.EndTick = w.Tick + int64(accepted.Target)
	}
	w.Contracts = append(w.Contracts, accepted)
	w.emit(EventContractAccepted, nil, fmt.Sprintf("Accepted %s contract %s until tick %d", selected.Kind, id, accepted.EndTick))
	return nil
}

func (w *World) exclusiveKitchen(kitchenID string) bool {
	if !w.contractsEnabled() {
		return false
	}
	month := monthForTick(w.Tick, w.ticksPerMonth)
	for i := len(w.Contracts) - 1; i >= 0; i-- {
		c := &w.Contracts[i]
		if c.Month < month {
			break
		}
		if !c.Settled && c.AcceptedTick <= w.Tick && w.Tick < c.EndTick && c.Kind == ContractKitchenExclusive && c.KitchenID == kitchenID {
			return true
		}
	}
	return false
}

func (w *World) recordContractOutcome(o *Order, out Outcome) {
	if !w.contractsEnabled() {
		return
	}
	month := monthForTick(w.Tick, w.ticksPerMonth)
	for i := len(w.Contracts) - 1; i >= 0; i-- {
		c := &w.Contracts[i]
		if c.Month < month {
			break
		}
		if c.Settled || w.Tick < c.AcceptedTick || w.Tick >= c.EndTick {
			continue
		}
		if c.Kind == ContractDistrictVolume && c.District != w.CustomerDistrict(o.CustomerID) {
			continue
		}
		if c.Kind == ContractKitchenExclusive && c.KitchenID != o.KitchenID {
			continue
		}
		c.Outcomes++
		if out == OutcomeOnTime || out == OutcomeLate {
			c.Delivered++
		}
		if out == OutcomeOnTime {
			c.OnTime++
		}
		if out == OutcomeExpired || (out == OutcomeDeclined && c.Kind == ContractKitchenExclusive) {
			c.Failures++
			if c.Kind == ContractKitchenExclusive && c.PenaltyEach > 0 {
				w.recordCash(CashContractPenalty, -c.PenaltyEach, nil, o.ID, "exclusive kitchen failure: "+c.ID)
				w.emit(EventContractPenalty, nil, fmt.Sprintf("Contract %s: kitchen %s failure -$%d", c.ID, c.KitchenID, c.PenaltyEach))
			}
		}
	}
}

// stepContracts follows terminal outcomes and monthly bills, but precedes the
// bankruptcy check so an earned bonus can rescue the run on the same boundary.
func (w *World) stepContracts() {
	if !w.contractsEnabled() {
		return
	}
	month := monthForTick(w.Tick, w.ticksPerMonth)
	for i := len(w.Contracts) - 1; i >= 0; i-- {
		c := &w.Contracts[i]
		if c.Month < month-1 {
			break
		}
		if c.Settled || w.Tick < c.EndTick {
			continue
		}
		success := c.Failures == 0
		if c.Kind == ContractDistrictVolume {
			success = c.Delivered >= c.Target && c.Outcomes > 0 && float64(c.OnTime)/float64(c.Outcomes) >= c.MinOnTimeRate
		}
		c.Settled, c.Succeeded, c.SettledTick = true, success, w.Tick
		amount, kind := -c.Penalty, CashContractPenalty
		if success {
			amount, kind = c.Bonus, CashContractBonus
			w.Ledger.MoneyEarned += amount
		}
		if amount != 0 {
			w.recordCash(kind, amount, nil, "", "contract settlement: "+c.ID)
		}
		w.emit(EventContractSettled, nil, fmt.Sprintf("Contract %s settled: success=%t, $%d", c.ID, success, amount))
	}
	if w.Tick%w.ticksPerMonth == 0 {
		if offers := w.monthlyContractOffers(); len(offers) > 0 {
			w.emit(EventContractOffered, nil, fmt.Sprintf("%d contracts offered for month %d until tick %d", len(offers), offers[0].Month, offers[0].OfferUntilTick))
		}
	}
}
