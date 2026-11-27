package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// The escalation gates are the epic's definition of "balanced": a planner that
// plays the shipped city perfectly must find the early game possible, the
// middle game ever tighter, and the late game unwinnable. They are measured on
// the perfect driver over seeds 1..48 until bankruptcy, never by hand-picked
// seeds, because a gate that one lucky seed can pass proves nothing.
//
// The run is minutes long, so it only runs on request:
//
//	DRBRAIN_BALANCE=1 go test -run TestEscalationGates -timeout 60m ./games/delivery/cmd/drbrain
//
// (just balance). DELIVERY_FAST=1 cuts it to 8 seeds for a tuning loop; the
// gates are still checked but only the 48-seed run is evidence. DRBRAIN_BALANCE_MAP
// points the run at a scratch copy of the city, so a tuning experiment never has
// to touch the shipped file. DRBRAIN_BALANCE_REPORT=path re-scores a saved
// `drbrain escalation -out` JSON instead of replaying it (no sim check).
const (
	balanceSeeds    = 48
	balanceFastSeed = 8
	balanceMaxTicks = 120000
	// The reactive bot only has to prove it still plays, so it gets a short
	// horizon: its failure mode is stalling early, not dying late.
	balanceSimTicks = 30000

	gateOnTimeMean   = 0.85 // possible: mean on-time rate per month
	gateOnTimeMin    = 0.75 // possible: worst seed in any month
	gatePossibleTier = 10   // possible holds through this tier
	gateWallLow      = 15   // wall: median bankruptcy tier
	gateWallHigh     = 25
	gateRunwayLow    = 0.5 // money matters: mean runway in months
	gateRunwayHigh   = 4.0
	gateDeclineLow   = 0.10 // triage: declined share after tier 2
	gateDeclineHigh  = 0.30
	gateRhythmAfter  = 6 // rhythm: peak < trough for tiers above this
	gateSimTier      = 5 // sim sanity: median tier reached

	// Tolerances for the "margin shrinks every tier" gate. The per-tier means of
	// 48 seeds still move by about 0.1 months of runway and 0.01 of declined
	// share from sampling alone, wherever a tier unlocks a mechanic the planner
	// has to learn; a strictly monotone check would fail on that noise instead of
	// on a planner whose margin stopped shrinking. Approved on drbrain-moa.38.
	gateRunwayTol  = 0.05 // months the tier-end runway may rise
	gateDeclineTol = 0.01 // share the declined share may fall
)

// seedTier is one seed's windows inside one tier.
type seedTier struct {
	spawned, declined      int
	onTime, late, expired  int
	runway, prevRunway     float64 // last two windows of the tier
	windows                int
	peakOn, peakServed     float64 // peak on-time outcomes, outcomes that were not declines
	troughOn, troughServed float64
	completed              bool // the seed left this tier alive
}

// tierRow is the cross-seed mean for one tier. Only seeds that finished the
// tier count: a seed's final tier ends in a death spiral whose negative runway
// is the wall working, not the planner margin the gates measure.
type tierRow struct {
	tier                     int
	seeds                    int // seeds that finished this tier
	onTime, declined, runway float64
	peak, trough             float64
	peakKnown                bool
}

func (r runReport) finalTier() int {
	if len(r.Windows) == 0 {
		return 0
	}
	return r.Windows[len(r.Windows)-1].TierEnd
}

// perTier groups one run's windows by the tier current at the window's end.
func perTier(r runReport) map[int]*seedTier {
	out := map[int]*seedTier{}
	for _, w := range r.Windows {
		st := out[w.TierEnd]
		if st == nil {
			st = &seedTier{}
			out[w.TierEnd] = st
		}
		st.spawned += w.Spawned
		st.declined += w.Declined
		st.onTime += w.OnTime
		st.late += w.Late
		st.expired += w.Expired
		st.prevRunway, st.runway = st.runway, w.RunwayMonths
		st.windows++
		// Declines are the player's own triage choice and land a few ticks after
		// the order spawned, i.e. often outside the rush hour that raised it, so
		// the rhythm compares only outcomes the fleet actually served or failed.
		st.peakOn += w.PeakOnTimeRate * float64(w.PeakOutcomes)
		st.peakServed += float64(w.PeakOutcomes - w.PeakDeclined)
		st.troughOn += w.TroughOnTimeRate * float64(w.TroughOutcomes)
		st.troughServed += float64(w.TroughOutcomes - w.TroughDeclined)
	}
	last := r.finalTier()
	for t, st := range out {
		st.completed = t < last
	}
	return out
}

// tierRows averages every tier over the seeds that completed it.
func tierRows(runs []runReport) []tierRow {
	per := make([]map[int]*seedTier, len(runs))
	top := 0
	for i, r := range runs {
		per[i] = perTier(r)
		top = max(top, r.finalTier())
	}
	var rows []tierRow
	for t := range top + 1 {
		row := tierRow{tier: t}
		var peak, trough float64
		var peakSeeds int
		for _, m := range per {
			st := m[t]
			if st == nil || !st.completed {
				continue
			}
			row.seeds++
			if resolved := st.onTime + st.late + st.expired; resolved > 0 {
				row.onTime += float64(st.onTime) / float64(resolved)
			}
			if st.spawned > 0 {
				row.declined += float64(st.declined) / float64(st.spawned)
			}
			// Tier-end runway is the mean of the tier's last two windows: one
			// month-end snapshot swings with where in the month a purchase landed.
			if st.windows >= 2 {
				row.runway += (st.runway + st.prevRunway) / 2
			} else {
				row.runway += st.runway
			}
			if st.peakServed > 0 && st.troughServed > 0 {
				peak += st.peakOn / st.peakServed
				trough += st.troughOn / st.troughServed
				peakSeeds++
			}
		}
		if row.seeds == 0 {
			continue
		}
		n := float64(row.seeds)
		row.onTime /= n
		row.declined /= n
		row.runway /= n
		if peakSeeds > 0 {
			row.peak, row.trough, row.peakKnown = peak/float64(peakSeeds), trough/float64(peakSeeds), true
		}
		rows = append(rows, row)
	}
	return rows
}

// monthRow is one accounting month across the seeds still in tiers up to
// gatePossibleTier at that month.
type monthRow struct {
	month    int
	seeds    int
	mean     float64
	min      float64
	minSeed  uint64
	maxTier  int
	resolved float64
}

// monthRows measures the "possible" gate: on-time rate per month through
// tier 10. Declines are the player's choice, so they stay out of the rate.
func monthRows(runs []runReport, throughTier int) []monthRow {
	longest := 0
	for _, r := range runs {
		longest = max(longest, len(r.Windows))
	}
	var rows []monthRow
	for m := range longest {
		row := monthRow{month: m + 1, min: 2}
		var sum float64
		for _, r := range runs {
			if m >= len(r.Windows) {
				continue
			}
			w := r.Windows[m]
			resolved := w.OnTime + w.Late + w.Expired
			if w.TierEnd > throughTier || resolved == 0 {
				continue
			}
			rate := float64(w.OnTime) / float64(resolved)
			sum += rate
			row.seeds++
			row.maxTier = max(row.maxTier, w.TierEnd)
			row.resolved += float64(resolved)
			if rate < row.min {
				row.min, row.minSeed = rate, r.Seed
			}
		}
		if row.seeds == 0 {
			continue
		}
		row.mean = sum / float64(row.seeds)
		row.resolved /= float64(row.seeds)
		rows = append(rows, row)
	}
	return rows
}

func median(vals []int) float64 {
	s := append([]int(nil), vals...)
	sort.Ints(s)
	if len(s) == 0 {
		return 0
	}
	if len(s)%2 == 1 {
		return float64(s[len(s)/2])
	}
	return float64(s[len(s)/2-1]+s[len(s)/2]) / 2
}

// evaluateGates prints the evidence tables and returns one message per violated
// gate, each naming the numbers.
func evaluateGates(out *strings.Builder, perfect, sim []runReport) []string {
	var fails []string
	fail := func(format string, args ...any) { fails = append(fails, fmt.Sprintf(format, args...)) }

	rows := tierRows(perfect)
	months := monthRows(perfect, gatePossibleTier)

	// Tiers with fewer than half the seeds finishing them are survivor-biased
	// tail: printed, not gated.
	gated := map[int]bool{}
	for _, r := range rows {
		gated[r.tier] = 2*r.seeds >= len(perfect)
	}

	fmt.Fprintf(out, "\nescalation gates: perfect driver, %d seeds, until bankruptcy or tick %d\n\n", len(perfect), balanceMaxTicks)
	fmt.Fprintf(out, "%4s %6s %8s %9s %8s %8s %8s %6s\n", "tier", "seeds", "on-time", "declined", "runway", "peak", "trough", "gated")
	for _, r := range rows {
		peak, trough := "-", "-"
		if r.peakKnown {
			peak, trough = fmt.Sprintf("%.3f", r.peak), fmt.Sprintf("%.3f", r.trough)
		}
		fmt.Fprintf(out, "%4d %6d %8.3f %9.3f %8.2f %8s %8s %6t\n", r.tier, r.seeds, r.onTime, r.declined, r.runway, peak, trough, gated[r.tier])
	}

	fmt.Fprintf(out, "\non-time rate per month through tier %d (mean / worst seed)\n", gatePossibleTier)
	fmt.Fprintf(out, "%5s %6s %5s %7s %7s %6s\n", "month", "seeds", "tier", "mean", "min", "seed")
	for _, m := range months {
		fmt.Fprintf(out, "%5d %6d %5d %7.3f %7.3f %6d\n", m.month, m.seeds, m.maxTier, m.mean, m.min, m.minSeed)
	}

	// 1. possible
	for _, m := range months {
		if m.mean < gateOnTimeMean {
			fail("possible: month %d (tier <= %d) mean on-time %.3f over %d seeds, want >= %.2f", m.month, m.maxTier, m.mean, m.seeds, gateOnTimeMean)
		}
		if m.min < gateOnTimeMin {
			fail("possible: month %d worst seed %d on-time %.3f, want >= %.2f", m.month, m.minSeed, m.min, gateOnTimeMin)
		}
	}

	// 3. wall
	var bankruptTiers []int
	survivors := 0
	for _, r := range perfect {
		if r.BankruptTick < 0 {
			survivors++
			continue
		}
		bankruptTiers = append(bankruptTiers, r.finalTier())
	}
	if survivors > 0 {
		fail("wall: %d of %d seeds survived %d ticks", survivors, len(perfect), balanceMaxTicks)
	}
	fmt.Fprintf(out, "\nbankruptcy tiers: %v (median %.1f), survivors %d\n", bankruptTiers, median(bankruptTiers), survivors)
	if len(bankruptTiers) > 0 {
		if med := median(bankruptTiers); med < gateWallLow || med > gateWallHigh {
			fail("wall: median bankruptcy tier %.1f, want in [%d, %d]", med, gateWallLow, gateWallHigh)
		}
	}

	var prev *tierRow
	for i := range rows {
		r := rows[i]
		if !gated[r.tier] {
			continue
		}
		// 4. money matters
		if r.tier >= 1 && (r.runway < gateRunwayLow || r.runway > gateRunwayHigh) {
			fail("money matters: tier %d mean runway %.2f months, want in [%.1f, %.1f]", r.tier, r.runway, gateRunwayLow, gateRunwayHigh)
		}
		// 5. triage
		if r.tier > 2 && (r.declined < gateDeclineLow || r.declined > gateDeclineHigh) {
			fail("triage: tier %d declined share %.3f, want in [%.2f, %.2f]", r.tier, r.declined, gateDeclineLow, gateDeclineHigh)
		}
		// 2. challenging: the planner's margin shrinks every tier (within noise)
		if prev != nil && r.tier > 3 && prev.tier == r.tier-1 {
			if r.runway > prev.runway+gateRunwayTol {
				fail("challenging: runway rose from %.2f (tier %d) to %.2f (tier %d), tolerance %.2f", prev.runway, prev.tier, r.runway, r.tier, gateRunwayTol)
			}
			if r.declined < prev.declined-gateDeclineTol {
				fail("challenging: declined share fell from %.3f (tier %d) to %.3f (tier %d), tolerance %.2f", prev.declined, prev.tier, r.declined, r.tier, gateDeclineTol)
			}
		}
		// 6. rhythm
		if r.tier > gateRhythmAfter {
			if !r.peakKnown {
				fail("rhythm: tier %d has no peak/trough outcomes to compare", r.tier)
			} else if r.peak >= r.trough {
				fail("rhythm: tier %d peak on-time %.3f not below trough %.3f", r.tier, r.peak, r.trough)
			}
		}
		if r.tier >= 3 {
			prev = &rows[i]
		}
	}

	// Sim sanity: the reactive bot never panics (a panic is an error before we
	// get here) and gets somewhere.
	if len(sim) > 0 {
		var tiers []int
		for _, r := range sim {
			tiers = append(tiers, r.finalTier())
		}
		fmt.Fprintf(out, "\nsim driver: %d seeds, %d ticks, final tiers %v (median %.1f)\n", len(sim), balanceSimTicks, tiers, median(tiers))
		if med := median(tiers); med < gateSimTier {
			fail("sim sanity: median final tier %.1f, want >= %d", med, gateSimTier)
		}
	}
	return fails
}

func TestEscalationGates(t *testing.T) {
	if os.Getenv("DRBRAIN_BALANCE") != "1" {
		t.Skip("set DRBRAIN_BALANCE=1 to run the 48-seed balance gates (minutes)")
	}
	var perfect, sim []runReport
	if path := os.Getenv("DRBRAIN_BALANCE_REPORT"); path != "" {
		// Re-score an escalation JSON (drbrain escalation -out) without replaying it.
		perfect = readReport(t, path).Runs
	} else {
		n := balanceSeeds
		if os.Getenv("DELIVERY_FAST") == "1" {
			n = balanceFastSeed
		}
		seeds := make([]uint64, n)
		for i := range seeds {
			seeds[i] = uint64(i + 1)
		}
		city := cliCity(t)
		if p := os.Getenv("DRBRAIN_BALANCE_MAP"); p != "" {
			city = p
		}
		parallel := runtime.NumCPU()

		var err error
		perfect, err = runEscalationSeeds("perfect", city, seeds, balanceMaxTicks, parallel)
		if err != nil {
			t.Fatalf("perfect driver: %v", err)
		}
		sim, err = runEscalationSeeds("sim", city, seeds, balanceSimTicks, parallel)
		if err != nil {
			t.Fatalf("sim driver: %v", err)
		}
	}

	var out strings.Builder
	fails := evaluateGates(&out, perfect, sim)
	t.Log(out.String())
	for _, f := range fails {
		t.Error(f)
	}
}

// synthRun is a seed that completes tiers 0..finalTier-1 at one window per tier
// and then ends there; bankrupt < 0 means it survived.
func synthRun(seed uint64, finalTier int, bankrupt int64, runway, declined float64) runReport {
	r := runReport{Seed: seed, BankruptTick: bankrupt}
	for tier := 0; tier <= finalTier; tier++ {
		r.Windows = append(r.Windows, windowStats{
			Index: tier + 1, TierEnd: tier, Spawned: 100, Declined: int(declined * 100),
			OnTime: 70, Late: 15, Expired: 15, RunwayMonths: runway,
			PeakOnTimeRate: 0.5, TroughOnTimeRate: 0.9, PeakOutcomes: 10, TroughOutcomes: 10,
		})
	}
	return r
}

// A seed's last tier is where it died: its collapse is the wall, not planner
// margin, so tierRows must leave it out of the per-tier means.
func TestTierRowsSkipTheTierASeedDiedIn(t *testing.T) {
	rows := tierRows([]runReport{synthRun(1, 3, 100, 2, 0.1), synthRun(2, 5, 100, 4, 0.2)})
	got := map[int]int{}
	for _, r := range rows {
		got[r.tier] = r.seeds
	}
	if got[2] != 2 || got[3] != 1 || got[4] != 1 || got[5] != 0 {
		t.Fatalf("seeds per tier = %v, want tier 2:2 3:1 4:1 5:none", got)
	}
	for _, r := range rows {
		if r.tier == 3 && r.runway != 4 {
			t.Errorf("tier 3 runway = %g, want only the surviving seed's 4", r.runway)
		}
	}
}

// Each gate must fail loudly with its own name, so a tuning run says what broke.
func TestEvaluateGatesNamesTheViolatedGate(t *testing.T) {
	var out strings.Builder
	survivors := []runReport{synthRun(1, 8, -1, 9, 0), synthRun(2, 8, -1, 9, 0)}
	fails := strings.Join(evaluateGates(&out, survivors, nil), "\n")
	for _, want := range []string{"wall: 2 of 2 seeds survived", "money matters: tier 1", "triage: tier 3", "possible: month 1"} {
		if !strings.Contains(fails, want) {
			t.Errorf("failures missing %q:\n%s", want, fails)
		}
	}
}
