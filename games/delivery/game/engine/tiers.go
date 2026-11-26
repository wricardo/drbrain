package engine

import (
	"fmt"
	"maps"
	"math"
	"strings"
)

// Tiers.
//
// The city climbs a ladder of tiers. Tier 0 applies at tick 0; the player PULLS
// each later tier by buying its licence once the requirements are met
// (BuyTier), and the council PUSHES it if the player stalls: a tier that has
// been eligible for council_grace_ticks is applied anyway and the council
// charges a fee. A tier is atomic — districts reveal together, a bridge and
// its charger appear together — and one that would strand a kitchen or a
// customer is rejected rather than partially applied.
//
// World.Tier() is the index of the last applied tier, so the pacing tables
// (quantity floor, reward multiplier, deadline slack) intensify with the city
// itself.

// TierApplied is one entry of the saved tier log. Replaying the log in order
// over a fresh city reproduces the same districts, roads, chargers, licensed
// classes and unlocked mechanics, so the city is never stored a second time.
type TierApplied struct {
	// Index is the tier's position in the city's tiers list.
	Index int `json:"index"`
	// Tick is when it applied.
	Tick int64 `json:"tick"`
	// Forced is true when the council applied it rather than the player.
	Forced bool `json:"forced,omitempty"`
	// Fee is the licence or council fee the tier cost, nominally. The cash
	// ledger holds what was actually charged.
	Fee int `json:"fee,omitempty"`
	// Skipped marks a tier whose effects failed at runtime (authoring
	// validation should have caught it). It counts as applied so the ladder
	// moves on, but changed nothing.
	Skipped bool `json:"skipped,omitempty"`
}

// TierStatus is the per-tier view the API exposes.
type TierStatus struct {
	Index        int
	ID           string
	Title        string
	Description  string
	LicensePrice int
	Applied      bool
	AppliedTick  int64
	Forced       bool
	// Eligible is true for the next tier only, when its requirements are met.
	Eligible bool
	// Unmet lists the reasons the tier cannot be bought yet; empty when it can.
	Unmet []string
	// CouncilDueTick is the tick the council will force the tier, or -1 when
	// it is not running a clock (not next, not eligible, or grace is 0).
	CouncilDueTick int64
	Unlocks        []string
}

// Tiers returns the ladder with its current status, in order.
func (w *World) Tiers() []TierStatus {
	out := make([]TierStatus, 0, len(w.tiers))
	next := len(w.TierLog)
	for i, t := range w.tiers {
		st := TierStatus{
			Index:          i,
			ID:             t.ID,
			Title:          t.Title,
			Description:    t.Description,
			LicensePrice:   t.LicensePrice,
			CouncilDueTick: -1,
			Unlocks:        append([]string{}, t.Unlocks...),
			Unmet:          []string{},
		}
		switch {
		case i < next:
			st.Applied = true
			st.AppliedTick = w.TierLog[i].Tick
			st.Forced = w.TierLog[i].Forced
		default:
			ok, unmet := w.Eligible(i)
			st.Eligible = ok
			st.Unmet = append(st.Unmet, unmet...)
			if ok && i == next && t.CouncilGraceTicks > 0 && w.tierEligibleSince >= 0 {
				st.CouncilDueTick = w.tierEligibleSince + t.CouncilGraceTicks
			}
		}
		out = append(out, st)
	}
	return out
}

// Eligible reports whether tier next may be bought now and, when it may not,
// the unmet requirements in plain words. Only the tier after the last applied
// one is ever eligible: the ladder is climbed in order.
func (w *World) Eligible(next int) (bool, []string) {
	if next < 0 || next >= len(w.tiers) {
		return false, []string{"there is no such tier"}
	}
	if next < len(w.TierLog) {
		return false, []string{"already applied"}
	}
	var unmet []string
	if next > len(w.TierLog) {
		unmet = append(unmet, fmt.Sprintf("tier %q must be applied first", w.tiers[len(w.TierLog)].Title))
	}
	req := w.tiers[next].Requires
	if w.Tick < req.MinTick {
		unmet = append(unmet, fmt.Sprintf("needs tick %d (now %d)", req.MinTick, w.Tick))
	}
	if w.Ledger.Deliveries < req.MinDeliveries {
		unmet = append(unmet, fmt.Sprintf("needs %d on-time deliveries (have %d)", req.MinDeliveries, w.Ledger.Deliveries))
	}
	if w.Ledger.Reputation < req.MinReputation {
		unmet = append(unmet, fmt.Sprintf("needs reputation %.1f (have %.1f)", req.MinReputation, w.Ledger.Reputation))
	}
	return len(unmet) == 0, unmet
}

// BuyTier buys the next tier: the player pulls the city forward.
func (w *World) BuyTier() error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.ensureNextProceduralTier(); err != nil {
		return err
	}
	next := len(w.TierLog)
	if next >= len(w.tiers) {
		return fmt.Errorf("there is no further tier to buy")
	}
	if ok, unmet := w.Eligible(next); !ok {
		return fmt.Errorf("tier %q is not available yet: %s", w.tiers[next].Title, strings.Join(unmet, "; "))
	}
	t := w.tiers[next]
	if !w.canSpend(t.LicensePrice) {
		return fmt.Errorf("tier %q costs $%d, you have $%d", t.Title, t.LicensePrice, w.Ledger.Money)
	}
	if err := w.applyTier(next, tierApplyOpts{fee: t.LicensePrice, memo: "licence: " + t.Title}); err != nil {
		return err
	}
	w.tierEligibleSince = -1
	return nil
}

type tierApplyOpts struct {
	forced bool
	// fee is charged as CashLicense after the effects land.
	fee  int
	memo string
	// replay restores a saved tier: city effects and unlocks only, no money,
	// reputation, events or ledger rows (those are already in the save).
	replay bool
	// quiet suppresses the event (tier 0 at world construction).
	quiet bool
}

// applyTier applies tier idx atomically: effects on a throwaway city clone,
// committed only if they succeed and strand nothing. On failure the world is
// unchanged and the error says why; the caller decides whether that is fatal.
func (w *World) applyTier(idx int, o tierApplyOpts) error {
	t := w.tiers[idx]
	next := w.City.Clone()
	if err := w.applyTierEffectsWithBuilds(next, t.Effects); err != nil {
		return fmt.Errorf("tier %q could not be applied: %w", t.Title, err)
	}
	if stranded := next.StrandedEntities(); len(stranded) > 0 {
		return fmt.Errorf("tier %q would strand %v", t.Title, stranded)
	}
	entry := TierApplied{Index: idx, Tick: w.Tick, Forced: o.forced, Fee: o.fee}
	// Preparing the next district is atomic with applying this tier.
	probe := *w
	probe.City = next
	if w.proceduralCfg != nil && len(t.Unlocks) > 0 {
		probe.unlocked = maps.Clone(w.unlocked)
		for _, m := range t.Unlocks {
			probe.unlocked[Mechanic(m)] = true
		}
	}
	probe.TierLog = append(w.TierLog, entry)
	if err := probe.ensureNextProceduralTier(); err != nil {
		return err
	}
	w.City = next
	w.rebuildCustomerDistricts()
	w.applyTierGrants(t, o.replay)
	for _, m := range t.Unlocks {
		w.unlocked[Mechanic(m)] = true
	}
	if !o.replay && o.fee > 0 {
		w.recordCash(CashLicense, -o.fee, nil, "", o.memo)
	}
	w.TierLog = probe.TierLog
	w.tiers = probe.tiers
	w.rebuildAscension()
	if o.replay || o.quiet {
		return nil
	}
	if o.forced {
		w.emit(EventTierForced, nil, fmt.Sprintf("The council applied %s (fee $%d): %s", t.Title, o.fee, t.Description))
	} else {
		w.emit(EventTier, nil, fmt.Sprintf("%s: %s", t.Title, t.Description))
	}
	return nil
}

// applyTierGrants handles the non-geographic half of a tier: money and
// reputation grants, and car classes licensed for purchase. A replay restores
// only the class licences; the ledger already holds the money and reputation.
func (w *World) applyTierGrants(t TierConfig, replay bool) {
	for _, e := range t.Effects {
		switch e.Type {
		case EffectGrantMoney:
			if !replay {
				w.recordCash(CashGrant, e.Amount, nil, "", t.Title+" grant")
				w.Ledger.MoneyEarned += e.Amount
			}
		case EffectGrantCarClass:
			if e.Class != "" {
				w.buyableClasses[e.Class] = true
			}
		}
	}
}

// stepCouncil is phase 3b of Advance: start the council clock on the next tier
// the first tick it is eligible, warn when a quarter of the grace is left, and
// force the tier when the grace runs out. It loops so tiers whose clocks have
// already run out apply in the same tick, in order.
func (w *World) stepCouncil() {
	for {
		next := len(w.TierLog)
		if next >= len(w.tiers) {
			w.tierEligibleSince = -1
			return
		}
		ok, _ := w.Eligible(next)
		if !ok {
			return
		}
		if w.tierEligibleSince < 0 {
			w.tierEligibleSince = w.Tick
		}
		t := w.tiers[next]
		grace := t.CouncilGraceTicks
		if grace <= 0 {
			return
		}
		due := w.tierEligibleSince + grace
		if w.Tick < due {
			// Warn once, on the tick a quarter of the grace remains. Short
			// graces (the migrated schedule's 1 tick) are too brief to warn.
			if quarter := grace / 4; quarter >= 1 && w.Tick == due-quarter {
				w.emit(EventTierWarning, nil, fmt.Sprintf("The council will apply %s in %d ticks unless you buy it", t.Title, quarter))
			}
			return
		}
		fee := t.LicensePrice
		if scaled := math.Round(float64(fee) * t.ForcedFeeShare); scaled < float64(fee) {
			fee = int(scaled)
		}
		err := w.applyTier(next, tierApplyOpts{forced: true, fee: fee, memo: "council fee: " + t.Title})
		if err != nil {
			// Authoring validation should have caught this. Count the tier as
			// applied so the ladder moves on instead of retrying every tick.
			w.TierLog = append(w.TierLog, TierApplied{Index: next, Tick: w.Tick, Forced: true, Skipped: true})
			w.emit(EventTierForced, nil, err.Error())
		}
		w.tierEligibleSince = -1
	}
}

// replayTierLog brings a freshly built world up to a saved tier log. The world
// is fresh by contract (see ImportState), so it already holds tier 0 from
// construction; only the entries after those are applied.
func (w *World) replayTierLog(log []TierApplied) error {
	if w.proceduralCfg != nil {
		// Construction may have prepared a tier before the save's seed was
		// restored. Only the authored ladder is authoritative before replay.
		w.tiers = w.tiers[:w.authoredTierCount]
	}
	if err := w.ensureNextProceduralTier(); err != nil {
		return err
	}
	w.tierEligibleSince = -1
	have := len(w.TierLog)
	for i, e := range log {
		if e.Index != i || e.Index >= len(w.tiers) {
			return fmt.Errorf("tier log entry %d names tier %d, want %d of %d", i, e.Index, i, len(w.tiers))
		}
		if i < have {
			continue
		}
		if e.Skipped {
			w.TierLog = append(w.TierLog, e)
			if err := w.ensureNextProceduralTier(); err != nil {
				return err
			}
			continue
		}
		saved := w.Tick
		w.Tick = e.Tick
		err := w.applyTier(i, tierApplyOpts{replay: true, forced: e.Forced, fee: e.Fee})
		w.Tick = saved
		if err != nil {
			return fmt.Errorf("replay tier %d: %w", i, err)
		}
	}
	w.rebuildAscension()
	return nil
}

// legacyTierLog synthesizes the log for a save written before tiers existed.
// The migrated schedule applies a tier on min_tick + grace, which is the old
// stage tick, so a tier is considered applied once the saved tick has reached
// that moment.
func (w *World) legacyTierLog(tick int64) []TierApplied {
	var log []TierApplied
	for i, t := range w.tiers[:w.authoredTierCount] {
		at := t.Requires.MinTick + t.CouncilGraceTicks
		if at > tick {
			break
		}
		log = append(log, TierApplied{Index: i, Tick: at})
	}
	return log
}

// validateTierSchedule proves the whole ladder can run in order before a
// session starts: tier 0 free and unconditional, ids unique, mechanics known,
// and every tier's effects must apply to the city the previous tiers leave
// behind without stranding a kitchen or customer.
//
// This runs at load, so a bad content edit fails startup naming the tier
// instead of silently skipping half the city's growth twenty minutes into a
// game.
func (w *World) validateTierSchedule() error {
	seen := map[string]bool{}
	city := w.City.Clone()
	for i, t := range w.tiers[:w.authoredTierCount] {
		if t.ID == "" {
			return fmt.Errorf("tier %d has no id", i)
		}
		if seen[t.ID] {
			return fmt.Errorf("duplicate tier id %q", t.ID)
		}
		seen[t.ID] = true
		if t.LicensePrice < 0 {
			return fmt.Errorf("tier %q: license_price must not be negative", t.ID)
		}
		if t.ForcedFeeShare < 0 || t.ForcedFeeShare > 1 {
			return fmt.Errorf("tier %q: forced_fee_share must be in [0,1], got %v", t.ID, t.ForcedFeeShare)
		}
		if t.CouncilGraceTicks < 0 {
			return fmt.Errorf("tier %q: council_grace_ticks must not be negative", t.ID)
		}
		if i == 0 && (t.LicensePrice != 0 || t.Requires != (TierRequires{})) {
			return fmt.Errorf("tier %q is tier 0: license_price must be 0 and requires empty", t.ID)
		}
		for _, m := range t.Unlocks {
			if !knownMechanics[Mechanic(m)] {
				return fmt.Errorf("tier %q unlocks unknown mechanic %q", t.ID, m)
			}
		}
		next := city.Clone()
		if err := next.applyEffects(t.Effects); err != nil {
			return fmt.Errorf("tier %q: %w", t.ID, err)
		}
		if stranded := next.StrandedEntities(); len(stranded) > 0 {
			return fmt.Errorf("tier %q would strand %v", t.ID, stranded)
		}
		city = next
	}
	return nil
}

// ApplyAllTiersForTest applies the authored remainder, ignoring requirements
// and licence prices. Procedural tiers are unbounded and must be bought
// explicitly by gameplay or tooling.
func (w *World) ApplyAllTiersForTest() error {
	for next := len(w.TierLog); next < w.authoredTierCount; next++ {
		if err := w.applyTier(next, tierApplyOpts{forced: true, quiet: true}); err != nil {
			return err
		}
	}
	return nil
}
