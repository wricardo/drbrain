package engine

import (
	"fmt"
	"maps"
)

// Tiers.
//
// The city climbs a ladder of tiers. Tier 0 applies at tick 0 and every later
// tier applies on its own, for free, the first tick its requirements are met.
// Progression is therefore earned by playing — deliveries, reputation, elapsed
// time — and never bought. A tier is atomic: districts reveal together, a
// bridge and its charger appear together, and one that would strand a kitchen
// or a customer is rejected rather than partially applied.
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
	// Skipped marks a tier whose effects failed at runtime (authoring
	// validation should have caught it). It counts as applied so the ladder
	// moves on, but changed nothing.
	Skipped bool `json:"skipped,omitempty"`
}

// TierStatus is the per-tier view the API exposes.
type TierStatus struct {
	Index       int
	ID          string
	Title       string
	Description string
	Applied     bool
	AppliedTick int64
	// Eligible is true for the next tier only, when its requirements are met.
	// It is informational: an eligible tier applies itself on the next tick.
	Eligible bool
	// Unmet lists the requirements still outstanding; empty when they are met.
	Unmet   []string
	Unlocks []string
}

// Tiers returns the ladder with its current status, in order.
func (w *World) Tiers() []TierStatus {
	out := make([]TierStatus, 0, len(w.tiers))
	next := len(w.TierLog)
	for i, t := range w.tiers {
		st := TierStatus{
			Index:       i,
			ID:          t.ID,
			Title:       t.Title,
			Description: t.Description,
			Unlocks:     append([]string{}, t.Unlocks...),
			Unmet:       []string{},
		}
		switch {
		case i < next:
			st.Applied = true
			st.AppliedTick = w.TierLog[i].Tick
		default:
			ok, unmet := w.Eligible(i)
			st.Eligible = ok
			st.Unmet = append(st.Unmet, unmet...)
		}
		out = append(out, st)
	}
	return out
}

// Eligible reports whether tier next may be applied now and, when it may not,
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

type tierApplyOpts struct {
	// replay restores a saved tier: city effects and unlocks only, no events
	// (those are already in the save).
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
	entry := TierApplied{Index: idx, Tick: w.Tick}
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
	w.TierLog = probe.TierLog
	w.tiers = probe.tiers
	w.rebuildAscension()
	if o.replay || o.quiet {
		return nil
	}
	w.emit(EventTier, nil, fmt.Sprintf("%s: %s", t.Title, t.Description))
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

// stepTiers is phase 5 of Advance: the city applies its next tier the moment
// that tier's requirements are met, for free. It loops, so a tier whose
// requirements are already satisfied by the previous one applies in the same
// tick. Progression is earned by play only: nothing here reads the balance.
func (w *World) stepTiers() {
	for {
		next := len(w.TierLog)
		if next >= len(w.tiers) {
			return
		}
		if ok, _ := w.Eligible(next); !ok {
			return
		}
		if err := w.applyTier(next, tierApplyOpts{}); err != nil {
			// Authoring validation should have caught this. Count the tier as
			// applied so the ladder moves on instead of retrying every tick.
			w.TierLog = append(w.TierLog, TierApplied{Index: next, Tick: w.Tick, Skipped: true})
			w.emit(EventTier, nil, err.Error())
		}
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
		err := w.applyTier(i, tierApplyOpts{replay: true})
		w.Tick = saved
		if err != nil {
			return fmt.Errorf("replay tier %d: %w", i, err)
		}
	}
	w.rebuildAscension()
	return nil
}

// legacyTierLog synthesizes the log for a save written before tiers existed.
// A tier applies the tick its requirements are met, so it is considered
// applied once the saved tick has reached min_tick.
func (w *World) legacyTierLog(tick int64) []TierApplied {
	var log []TierApplied
	for i, t := range w.tiers[:w.authoredTierCount] {
		at := t.Requires.MinTick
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
		if i == 0 && t.Requires != (TierRequires{}) {
			return fmt.Errorf("tier %q is tier 0: requires must be empty", t.ID)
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

// ApplyAllTiersForTest applies the authored remainder, ignoring requirements.
// Procedural tiers are unbounded and are applied by gameplay or tooling.
func (w *World) ApplyAllTiersForTest() error {
	for next := len(w.TierLog); next < w.authoredTierCount; next++ {
		if err := w.applyTier(next, tierApplyOpts{quiet: true}); err != nil {
			return err
		}
	}
	return nil
}

// ApplyNextTierForTest applies the next tier immediately, satisfying its tick
// requirement if the world has not reached it yet. Gameplay never needs this:
// tiers apply themselves in stepTiers. Tests and tooling use it to walk the
// ladder without advancing the whole simulation.
func (w *World) ApplyNextTierForTest() error {
	if err := w.ensureNextProceduralTier(); err != nil {
		return err
	}
	next := len(w.TierLog)
	if next >= len(w.tiers) {
		return fmt.Errorf("there is no further tier to apply")
	}
	if req := w.tiers[next].Requires; w.Tick < req.MinTick {
		w.Tick = req.MinTick
	}
	return w.applyTier(next, tierApplyOpts{})
}
