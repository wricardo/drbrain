package main

import (
	"strings"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// defaultTuning must reproduce the constants the pinned harness numbers were
// measured with. Every published table in README.md and every floor in
// sim_bot_test.go / perfect_test.go depends on these exact values; if this test
// has to change, the tables have to be re-measured, not just re-pinned.
func TestDefaultTuningIsTheShippedConstants(t *testing.T) {
	got := defaultTuning()
	want := tuning{
		fleetSlack:     3,
		needSlack:      3,
		surplusCash:    3000,
		surplusClass:   "van",
		chargerEvery:   20,
		chargerCash:    1500,
		chargerMinGain: 40,
		cashReserve:    50,
		slackCap:       6,
		legSlack:       2,
		battMargin:     2,
		handBack:       false,
	}
	if got != want {
		t.Fatalf("defaultTuning() = %+v, want %+v", got, want)
	}
}

// Every ladder must contain its own default, or candidates() would silently drop
// that knob from the search: it skips a knob whose current value is not in the
// ladder, and a dropped knob looks exactly like a searched one in the output.
func TestEveryKnobLadderContainsTheDefault(t *testing.T) {
	def := defaultTuning()
	for _, k := range knobs {
		cur := k.get(def)
		found := false
		for _, v := range k.ladder {
			if v == cur {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("knob %s: default %d is not in its ladder %v", k.name, cur, k.ladder)
		}
	}
}

// candidates returns the neighbours of a tuning and never the tuning itself: a
// level that re-evaluated its own beam would waste a rollout per candidate and
// could not improve.
func TestCandidatesAreNeighboursNotTheBaseline(t *testing.T) {
	def := defaultTuning()
	cands := candidates(def)
	if len(cands) != 2*len(knobs) {
		// Two per knob, minus any knob sitting on an end of its ladder.
		if len(cands) >= 2*len(knobs) {
			t.Errorf("%d candidates, want at most %d", len(cands), 2*len(knobs))
		}
	}
	seen := map[tuning]bool{}
	for _, c := range cands {
		if c == def {
			t.Error("a candidate is the baseline itself")
		}
		if seen[c] {
			t.Errorf("duplicate candidate %+v", c)
		}
		seen[c] = true
		// Each candidate differs in exactly one field.
		diff := 0
		if c.fleetSlack != def.fleetSlack {
			diff++
		}
		if c.needSlack != def.needSlack {
			diff++
		}
		if c.surplusCash != def.surplusCash {
			diff++
		}
		if c.cashReserve != def.cashReserve {
			diff++
		}
		if c.chargerEvery != def.chargerEvery {
			diff++
		}
		if c.chargerCash != def.chargerCash {
			diff++
		}
		if c.chargerMinGain != def.chargerMinGain {
			diff++
		}
		if c.slackCap != def.slackCap {
			diff++
		}
		if c.battMargin != def.battMargin {
			diff++
		}
		if diff != 1 {
			t.Errorf("candidate %+v differs in %d fields, want 1", c, diff)
		}
	}
}

// A beam must never report a result worse than the baseline it started from,
// and it must always report the baseline, so a search that finds nothing is
// visible as "no gain" rather than as an empty result.
func TestBeamNeverScoresBelowItsBaseline(t *testing.T) {
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	s := &beamSearch{city: c, cfg: cfg, ticks: 400, seeds: []uint64{1, 2}, driver: "perfect", width: 2, rounds: 1}
	res := s.run()
	if res.Best < res.Baseline {
		t.Fatalf("beam best %.1f below baseline %.1f", res.Best, res.Baseline)
	}
	if len(res.Rounds) == 0 {
		t.Fatal("no rounds recorded")
	}
	if res.Rollouts <= 2 {
		t.Fatalf("%d rollouts: the baseline and at least one candidate must be evaluated on every seed", res.Rollouts)
	}
	// The per-seed evidence the mean summarises must be present and the same
	// length as the seed list: a mean whose components are not reported cannot
	// be checked for being an artefact of one seed.
	if len(res.BaselinePerSeed) != 2 || len(res.BestPerSeed) != 2 {
		t.Fatalf("per-seed rows = %d / %d, want 2", len(res.BaselinePerSeed), len(res.BestPerSeed))
	}
}

// A degenerate ladder - every knob pinned to one value - leaves the beam with no
// candidates. It must terminate and report the baseline instead of looping or
// panicking.
func TestBeamTerminatesWithNoCandidates(t *testing.T) {
	saved := knobs
	knobs = nil
	defer func() { knobs = saved }()

	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	s := &beamSearch{city: c, cfg: cfg, ticks: 200, seeds: []uint64{1}, driver: "perfect", width: 2, rounds: 3}
	res := s.run()
	if res.Best != res.Baseline {
		t.Fatalf("best %v != baseline %v with no candidates", res.Best, res.Baseline)
	}
	if res.BestTuning != toJSON(defaultTuning()) {
		t.Fatalf("best tuning = %+v, want the default", res.BestTuning)
	}
}

// The beam must not change the simulation: a rollout at the default tuning has
// to produce exactly the ledger a plain `perfect` run does. If it does not, the
// search is scoring a different game from the one the tables describe.
func TestBeamRolloutMatchesAPlainPerfectRun(t *testing.T) {
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	const ticks, seed = 1200, uint64(1)

	s := &beamSearch{city: c, cfg: cfg, ticks: ticks, seeds: []uint64{seed}, driver: "perfect", width: 1, rounds: 1}
	got := s.rollout(defaultTuning(), seed)

	want := runPerfect(t, ticks, seed)
	if got != want.Score() {
		t.Fatalf("rollout score %d, plain perfect score %d", got, want.Score())
	}
}

// A multi-seed search must score the same tuning on EVERY seed, and the mean it
// ranks by must be the mean of those scores. The single-seed version of this
// search produced a winner that two charger knobs happened to like on one city;
// this is the test that would have shown the gap.
func TestBeamScoresEverySeedAndRanksByTheMean(t *testing.T) {
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	seeds := []uint64{1, 99}
	s := &beamSearch{city: c, cfg: cfg, ticks: 300, seeds: seeds, driver: "perfect", width: 1, rounds: 1}

	per := s.score(defaultTuning())
	if len(per) != len(seeds) {
		t.Fatalf("%d scores for %d seeds", len(per), len(seeds))
	}
	if s.rollouts != len(seeds) {
		t.Fatalf("%d rollouts for %d seeds: a tuning must be scored on each", s.rollouts, len(seeds))
	}
	// Each score is the plain single-seed rollout of the same tuning, so the
	// multi-seed path cannot be scoring something different from the CLI.
	for i, seed := range seeds {
		want := runPerfect(t, 300, seed)
		if per[i] != want.Score() {
			t.Fatalf("seed %#x scored %d, plain perfect %d", seed, per[i], want.Score())
		}
	}
	if got, want := mean(per), float64(per[0]+per[1])/2; got != want {
		t.Fatalf("mean = %v, want %v", got, want)
	}
}

// The tuning must round-trip through its exported shape, so a printed report can
// be re-run without hand-copying fields.
func TestTuningJSONRoundTrips(t *testing.T) {
	def := defaultTuning()
	if got := fromJSON(toJSON(def)); got != def {
		t.Fatalf("round trip = %+v, want %+v", got, def)
	}
}

// The verdict rule is what stops the tool presenting seed noise as a finding.
// These cases are the real 2026-11-25 eight-seed deltas that produced a false
// winner, plus the patterns each condition exists to reject.
func TestVerdictRejectsSeedNoise(t *testing.T) {
	cases := []struct {
		name  string
		base  []int
		best  []int
		want  bool
		match string
	}{
		{
			// The actual 8-seed run: mean +4.8, six seeds worse, one +152 and
			// one -93. This is the case that made the rule necessary.
			name:  "the eight-seed run that produced a false winner",
			base:  []int{8611, 8635, 8711, 8562, 8634, 8574, 8756, 8696},
			best:  []int{8617, 8630, 8706, 8557, 8628, 8726, 8750, 8603},
			want:  false,
			match: "only 2 of 8 seeds improved",
		},
		{
			// Majority improves but one seed supplies more than the total gain:
			// the mean is not describing a general improvement.
			name:  "one seed carries the mean above the majority threshold",
			base:  []int{1000, 1000, 1000, 1000, 1000},
			best:  []int{1001, 1001, 1001, 1000, 1010},
			want:  false,
			match: "within the",
		},
		{
			// Mean gain is real but the spread is larger: indistinguishable.
			name:  "mean inside the spread",
			base:  []int{1000, 1000, 1000, 1000},
			best:  []int{1005, 995, 1005, 995},
			want:  false,
			match: "only 2 of 4 seeds improved",
		},
		{
			// Symmetric luck: best gain equals worst loss.
			name:  "best gain equals worst loss",
			base:  []int{1000, 1000, 1000},
			best:  []int{1010, 1000, 990},
			want:  false,
			match: "",
		},
		{
			// A real, consistent gain: every seed better by a similar amount.
			name:  "consistent gain on every seed",
			base:  []int{1000, 1000, 1000, 1000, 1000},
			best:  []int{1050, 1048, 1052, 1049, 1051},
			want:  true,
			match: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, improved, worse, _, _, spread, reason := verdictOf(tc.base, tc.best)
			if got != tc.want {
				t.Fatalf("supported = %v, want %v (%s)", got, tc.want, reason)
			}
			if improved+worse > len(tc.base) {
				t.Fatalf("improved+worse = %d > %d seeds", improved+worse, len(tc.base))
			}
			if spread < 0 {
				t.Fatalf("negative spread %.2f", spread)
			}
			if tc.match != "" && !strings.Contains(reason, tc.match) {
				t.Fatalf("reason %q does not mention %q", reason, tc.match)
			}
			if !got && reason == "" {
				t.Fatal("a rejection must say why")
			}
		})
	}
}

// The verdict must be computed as part of run(), not left to the caller: a
// result struct whose Supported field can disagree with its own per-seed rows is
// the bug this whole rule exists to prevent.
func TestBeamRunFillsTheVerdict(t *testing.T) {
	c, cfg, err := engine.CityFromFile(cliCity(t))
	if err != nil {
		t.Fatal(err)
	}
	s := &beamSearch{city: c, cfg: cfg, ticks: 300, seeds: []uint64{1, 2}, driver: "perfect", width: 1, rounds: 1}
	res := s.run()
	if res.Verdict == "" {
		t.Fatal("run() did not record a verdict reason")
	}
	if res.SeedsImproved+res.SeedsWorse > len(res.Seeds) {
		t.Fatalf("improved+worse %d > %d seeds", res.SeedsImproved+res.SeedsWorse, len(res.Seeds))
	}
	// The recorded verdict must be the verdict of the recorded evidence.
	if want := verdict(res.BaselinePerSeed, res.BestPerSeed); want != res.Supported {
		t.Fatalf("Supported = %v, recomputing from the rows gives %v", res.Supported, want)
	}
}

// The beam's argument contract mirrors the other drivers: a typo must fail
// loudly rather than start a search on a silently zeroed setting.
func TestBeamRejectsBadArguments(t *testing.T) {
	city := cliCity(t)
	for _, args := range [][]string{
		{"-f", city, "-ticks", "0"},
		{"-f", city, "-ticks", "5", "-width", "0"},
		{"-f", city, "-ticks", "5", "-rounds", "0"},
		{"-f", city, "-ticks", "5", "-driver", "bogus"},
		{"-f", city, "-ticks", "abc"},
		{"-f", city, "-ticks", "5", "-seeds", "x"},
		{"-f", city, "-ticks", "5", "-seeds", "9..3"},
		{"-f", city, "-ticks", "5", "extra"},
	} {
		if got := cmdBeam(args); got != 2 {
			t.Errorf("cmdBeam(%v) = %d, want 2 (usage error)", args, got)
		}
	}
}
