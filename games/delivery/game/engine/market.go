package engine

import (
	"fmt"
	"math"
	"sort"
)

// The business market.
//
// Phase 5 gave a kitchen a single fair valuation. This phase makes the price
// move: a sector's multiple oscillates on a slow seeded wave, so the same
// kitchen is dear at one month and cheap at another, and the question becomes
// *when* to buy rather than only *whether*.
//
// Everything here is derived. The wave, the noise and the listings are pure
// functions of (seed, month, sector), never saved and never scheduled, exactly
// as disruptions are. That is what makes the market safe to read from a
// snapshot: asking what a kitchen is worth cannot change the world, and a save
// replayed from the same seed sees the same market it saw the first time. Only
// the trades are decisions, and those are already saved.
//
// The cycle is deliberately not published as a formula. The snapshot exposes the
// observed history — the multiples it has already quoted — so a player has to
// infer where in the wave the sector is, which is the decision the market exists
// to create.

// MarketConfig prices the cycles. Present means the city runs a market.
type MarketConfig struct {
	// CycleMonths is how many accounting months one full wave takes. Required:
	// positive.
	CycleMonths int `json:"cycle_months"`
	// AmplitudePct is how far the multiple swings either side of its base, as
	// whole percent. Required: 0..90, so a multiple never reaches zero.
	AmplitudePct int `json:"amplitude_pct"`
	// NoisePct is the month-to-month jitter added on top of the wave, as whole
	// percent. Required: 0..50.
	NoisePct int `json:"noise_pct"`
	// ListingsPerMonth is how many unowned kitchens are offered each month.
	// Required: non-negative; 0 still quotes prices but never lists anything new.
	ListingsPerMonth int `json:"listings_per_month"`
	// OfferWindowMonths is how many months a listing stays open before it
	// lapses. Required: positive.
	OfferWindowMonths int `json:"offer_window_months"`
	// SpreadPct is the gap between the ask and the bid, as whole percent: the
	// market maker's cut, and the reason an instant round trip loses money.
	SpreadPct int `json:"spread_pct"`
	// HistoryMonths is how many months of multiples the snapshot publishes.
	// Required: positive.
	HistoryMonths int `json:"history_months"`
}

// Sector is a group of kitchens that the market prices together. A kitchen's
// sector is its first menu item, or "core" when it has no menu.
func (w *World) sectorOf(kitchenID string) string {
	k, ok := w.kitchenByID(kitchenID)
	if !ok || len(k.Menu) == 0 {
		return "core"
	}
	return k.Menu[0]
}

// marketMultiple is the sector's valuation multiple in a given month, as a
// fraction of the base: 1.0 is the base multiple.
//
// It is a sine wave on the month with a per-sector phase, plus seeded noise. The
// phase is what makes sectors peak at different times, so a player who owns two
// kitchens is not simply early or late on both.
func (w *World) marketMultiple(sector string, month int64) float64 {
	if w.marketCfg == nil {
		return 1
	}
	cfg := w.marketCfg
	phase := float64(Roll(w.Seed, 0, "market_phase:"+sector, 360)) * math.Pi / 180
	wave := math.Sin(2*math.Pi*float64(month)/float64(cfg.CycleMonths) + phase)
	multiple := 1 + float64(cfg.AmplitudePct)/100*wave
	if cfg.NoisePct > 0 {
		noise := RollRange(w.Seed, month, "market_noise:"+sector, -cfg.NoisePct, cfg.NoisePct)
		multiple += float64(noise) / 100
	}
	return max(0.1, multiple)
}

// marketPrice is a kitchen's ask in a given month: its trailing profit at the
// base multiple, scaled by the sector's multiple that month.
func (w *World) marketPrice(kitchenID string, month int64) int {
	econ, ok := w.KitchenEconomicsFor(kitchenID)
	if !ok {
		return 0
	}
	return w.marketPriceFor(econ.TrailingProfit, w.sectorOf(kitchenID), month)
}

func (w *World) marketPriceFor(trailingProfit int, sector string, month int64) int {
	if w.businessCfg == nil {
		return 0
	}
	base := w.businessPrice(trailingProfit)
	price := int(math.Round(float64(base) * w.marketMultiple(sector, month)))
	if w.marketCfg != nil && price < w.businessCfg.MinPrice {
		price = w.businessCfg.MinPrice
	}
	return price
}

// marketBid is what selling an owned kitchen banks in a given month: the ask
// less the spread. The spread is why buying and selling in the same month always
// loses money, which makes timing a decision rather than a free loop.
func (w *World) marketBid(kitchenID string, month int64) int {
	ask := w.marketPrice(kitchenID, month)
	if w.marketCfg == nil || w.marketCfg.SpreadPct <= 0 {
		return ask
	}
	return ask * (100 - w.marketCfg.SpreadPct) / 100
}

// marketMonth is the accounting month the market is quoting on now.
func (w *World) marketMonth() int64 { return w.Tick / w.ticksPerMonth }

// MarketListing is one kitchen offered for sale this month.
type MarketListing struct {
	KitchenID string
	Sector    string
	// Ask is what buying it costs now.
	Ask int
	// OfferUntilTick is exclusive: the listing lapses at that tick, so it cannot
	// be accepted at the cutoff.
	OfferUntilTick int64
}

// MarketListings returns this month's listings.
//
// They are drawn from (seed, month) rather than stored, so a listing appears and
// lapses on exactly the same ticks for a replayed save. Owned kitchens are never
// listed: the market offers what is for sale, not what the player already has.
func (w *World) MarketListings() []MarketListing {
	if w.marketCfg == nil || !w.businessEnabled() || w.marketCfg.ListingsPerMonth <= 0 {
		return nil
	}
	month := w.marketMonth()
	// The window counts back from the current month, so a listing from an
	// earlier month can still be open — that is what makes an offer lapse rather
	// than vanish. A kitchen can be drawn again in a later month while its first
	// offer is still open, so the result is deduplicated by kitchen: one row per
	// kitchen, keeping the deadline that lapses soonest. Emitting the same kitchen
	// twice would also break any client that keys a list by kitchen id.
	best := make(map[string]MarketListing, w.marketCfg.ListingsPerMonth)
	for lookback := 0; lookback < max(1, w.marketCfg.OfferWindowMonths); lookback++ {
		at := month - int64(lookback)
		if at < 0 {
			continue
		}
		for _, id := range w.monthlyListingIDs(at) {
			until := (at + int64(w.marketCfg.OfferWindowMonths)) * w.ticksPerMonth
			if w.Tick >= until {
				continue
			}
			if _, owned := w.Businesses[id]; owned {
				continue
			}
			if existing, seen := best[id]; seen && existing.OfferUntilTick <= until {
				continue
			}
			best[id] = MarketListing{
				KitchenID:      id,
				Sector:         w.sectorOf(id),
				Ask:            w.marketPrice(id, month),
				OfferUntilTick: until,
			}
		}
	}
	out := make([]MarketListing, 0, len(best))
	for _, listing := range best {
		out = append(out, listing)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OfferUntilTick != out[j].OfferUntilTick {
			return out[i].OfferUntilTick < out[j].OfferUntilTick
		}
		return out[i].KitchenID < out[j].KitchenID
	})
	return out
}

// monthlyListingIDs picks the kitchens offered in one month, deterministically.
//
// The draw walks a shuffled copy of the eligible ids rather than rolling
// independently, so the same kitchen is never listed twice in one month and the
// count is exactly ListingsPerMonth when there are enough candidates.
func (w *World) monthlyListingIDs(month int64) []string {
	cfg := w.marketCfg
	if cfg == nil || cfg.ListingsPerMonth <= 0 {
		return nil
	}
	ids := make([]string, 0, len(w.City.Kitchens))
	for _, k := range w.City.Kitchens {
		if w.City.IsHidden(k.Pos) {
			continue
		}
		ids = append(ids, k.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	// Fisher-Yates from the seeded stream: a stable permutation per month.
	for i := len(ids) - 1; i > 0; i-- {
		j := Roll(w.Seed, month, fmt.Sprintf("listing:%d", i), i+1)
		ids[i], ids[j] = ids[j], ids[i]
	}
	n := min(cfg.ListingsPerMonth, len(ids))
	return ids[:n]
}

// SectorHistory is one sector's published multiples, oldest first.
type SectorHistory struct {
	Sector string
	// Months are the multiples as fractions, one per accounting month.
	Months []float64
	// FirstMonth is the month index of Months[0].
	FirstMonth int64
}

// MarketHistory returns each sector's recent multiples, so a player can read
// where in the cycle a sector is without being told the formula.
func (w *World) MarketHistory() []SectorHistory {
	if w.marketCfg == nil {
		return nil
	}
	months := max(1, w.marketCfg.HistoryMonths)
	now := w.marketMonth()
	start := max(0, now-int64(months)+1)
	sectors := map[string]bool{}
	for _, k := range w.City.Kitchens {
		if w.City.IsHidden(k.Pos) {
			continue
		}
		sectors[w.sectorOf(k.ID)] = true
	}
	out := make([]SectorHistory, 0, len(sectors))
	for sector := range sectors {
		history := SectorHistory{Sector: sector, FirstMonth: start}
		for month := start; month <= now; month++ {
			history.Months = append(history.Months, w.marketMultiple(sector, month))
		}
		out = append(out, history)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sector < out[j].Sector })
	return out
}

// validateMarketConfig checks the cycles block. A spread of zero would make a
// round trip free, and an amplitude that can reach the whole multiple would price
// kitchens at nothing.
func validateMarketConfig(cfg *CityConfig) []string {
	if cfg.Market == nil {
		return nil
	}
	var problems []string
	m := cfg.Market
	if m.CycleMonths <= 0 {
		problems = append(problems, "market.cycle_months must be > 0 (suggested 6)")
	}
	if m.AmplitudePct < 0 || m.AmplitudePct > 90 {
		problems = append(problems, "market.amplitude_pct must be in [0, 90] (suggested 40)")
	}
	if m.NoisePct < 0 || m.NoisePct > 50 {
		problems = append(problems, "market.noise_pct must be in [0, 50] (suggested 10)")
	}
	if m.ListingsPerMonth < 0 {
		problems = append(problems, "market.listings_per_month must be >= 0 (suggested 1)")
	}
	if m.OfferWindowMonths <= 0 {
		problems = append(problems, "market.offer_window_months must be > 0 (suggested 2)")
	}
	// A zero spread makes buy-then-sell a free round trip, which would make the
	// cycle a way to print money rather than a decision.
	if m.SpreadPct <= 0 || m.SpreadPct > 50 {
		problems = append(problems, "market.spread_pct must be in (0, 50] (suggested 12), so a round trip always loses money")
	}
	if m.HistoryMonths <= 0 {
		problems = append(problems, "market.history_months must be > 0 (suggested 6)")
	}
	if cfg.Business == nil {
		problems = append(problems, "market requires the business block: without it there is no valuation to move")
	}
	return problems
}

// listingState reports whether a listing is open for a kitchen right now, and
// the exclusive tick it lapses on. It scans the current listings rather than
// recomputing the draw, so a listing and its deadline can never disagree.
func (w *World) listingState(kitchenID string) (bool, int64) {
	for _, listing := range w.MarketListings() {
		if listing.KitchenID == kitchenID {
			return true, listing.OfferUntilTick
		}
	}
	return false, 0
}
