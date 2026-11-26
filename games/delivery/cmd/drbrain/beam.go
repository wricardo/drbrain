package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// cmdBeam is a beam search over the harness policy.
//
// What it is: a beam over TUNINGS. A level is a set of policy parameters; a
// candidate is one parameter perturbed by one step; every candidate is scored by
// a full rollout on the real engine and ranked by World.Score(). Keep the best
// -width, repeat -rounds.
//
// What it is NOT: an exact optimum, and the help text says so. Per tick the real
// action space is per-car moves x assignments x purchases x tier choices, and the
// order stream is coupled to play (eligibleCustomers excludes sites that already
// have an order, and the draw indexes that filtered list), so delivering one
// order changes which order is raised next. There is no offline exact answer to
// compute. The honest claim is "the best tuning of this policy family we found in
// this budget, on this seed".
//
// Why not search actions directly: a rollout is the unit of truth and it costs
// about 1.5s for 3000 ticks (measured: Advance alone is 18us/tick), so a search
// over parameters is affordable and a search over per-tick action sequences is
// not.
func cmdBeam(args []string) int {
	var (
		opts   = &simOptions{path: "maps/city.json", ticks: 3000, every: 200, seed: 0x5eed5eed}
		seeds  = "1,99,0x5eed5eed"
		width  = 4
		rounds = 3
		driver = "perfect"
		out    = ""
	)
	fs := flag.NewFlagSet("beam", flag.ContinueOnError)
	fs.StringVar(&opts.path, "f", opts.path, "path to city file")
	fs.IntVar(&opts.ticks, "ticks", opts.ticks, "ticks per rollout (must be > 0)")
	fs.StringVar(&seeds, "seeds", seeds, "seeds to score every candidate on: N, A..B or A,B,C. A tuning is ranked by its MEAN score across them, because one seed cannot tell a real gain from seed noise")
	fs.IntVar(&width, "width", width, "candidates kept per round (must be > 0)")
	fs.IntVar(&rounds, "rounds", rounds, "rounds to run (must be > 0)")
	fs.StringVar(&driver, "driver", driver, "perfect or oracle")
	fs.StringVar(&out, "out", out, `write the result JSON here ("-" = stdout)`)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "beam: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if opts.ticks <= 0 {
		fmt.Fprintf(os.Stderr, "beam: -ticks must be > 0, got %d\n", opts.ticks)
		return 2
	}
	if width <= 0 || rounds <= 0 {
		fmt.Fprintf(os.Stderr, "beam: -width and -rounds must be > 0, got %d and %d\n", width, rounds)
		return 2
	}
	if driver != "perfect" && driver != "oracle" {
		fmt.Fprintf(os.Stderr, "beam: -driver must be perfect or oracle, got %q\n", driver)
		return 2
	}
	seedList, err := parseSeeds(seeds)
	if err == nil && len(seedList) == 0 {
		err = fmt.Errorf("-seeds selected no seeds")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "beam: %v\n", err)
		return 2
	}

	city, cfg, err := engine.CityFromFile(opts.path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}
	// Validate every seed against a throwaway world so a bad city or config
	// fails before the search spends minutes discovering it.
	for _, seed := range seedList {
		if _, err := engine.NewWorldSeeded(city, cfg, seed); err != nil {
			fmt.Fprintf(os.Stderr, "error: seed %#x: %v\n", seed, err)
			return 1
		}
	}

	search := &beamSearch{
		city: city, cfg: cfg, ticks: opts.ticks, seeds: seedList,
		driver: driver, width: width, rounds: rounds,
	}
	start := time.Now()
	res := search.run()
	res.Driver, res.Map, res.Ticks, res.Seeds = driver, cfg.Name, opts.ticks, seedList
	res.WallSeconds = time.Since(start).Seconds()

	fmt.Printf("beam: %s, %s, %d ticks, %d seeds, width %d, %d rounds\n",
		driver, cfg.Name, opts.ticks, len(seedList), width, rounds)
	fmt.Printf("%4s %6s %9s %9s %9s\n", "round", "evals", "mean", "baseline", "gain")
	fmt.Printf("%4s %6d %9.1f %9.1f %9.1f\n", "base", 1, res.Baseline, res.Baseline, float64(0))
	for _, r := range res.Rounds {
		fmt.Printf("%4d %6d %9.1f %9.1f %9.1f\n", r.Index, r.Evaluated, r.Best, res.Baseline, r.Best-res.Baseline)
	}
	fmt.Println()
	fmt.Printf("VERDICT: %s\n", res.Verdict)
	fmt.Printf("  %d of %d seeds improved, %d worse; gain %+d..%+d (stddev %.1f)\n",
		res.SeedsImproved, len(res.Seeds), res.SeedsWorse, res.MinGain, res.MaxGain, res.GainSpread)
	fmt.Println()
	if res.Best <= res.Baseline {
		fmt.Printf("no tuning beat the baseline (%.1f mean) in %d rollouts over %.1fs\n",
			res.Baseline, res.Rollouts, res.WallSeconds)
	} else {
		fmt.Printf("highest-mean tuning scores %.1f against the baseline's %.1f, in %d rollouts over %.1fs\n",
			res.Best, res.Baseline, res.Rollouts, res.WallSeconds)
		printTuning("start", defaultTuning())
		printTuning("found", fromJSON(res.BestTuning))
		fmt.Println()
		fmt.Println("Per seed (the gain has to hold on most of them, or it is noise):")
		fmt.Printf("  %10s %9s %9s %7s\n", "seed", "baseline", "found", "gain")
		for i, seed := range res.Seeds {
			fmt.Printf("  %10s %9d %9d %+7d\n",
				seedLabel(seed), res.BaselinePerSeed[i], res.BestPerSeed[i], res.BestPerSeed[i]-res.BaselinePerSeed[i])
		}
		fmt.Println()
		if res.Supported {
			fmt.Println("This tuning is SUPPORTED by the rule above. Propose it against")
			fmt.Println("defaultTuning() with these numbers attached and re-run the pinned")
			fmt.Println("harness tests; never apply it silently.")
		} else {
			fmt.Println("This tuning is NOT supported: the gain is within seed noise. Keep")
			fmt.Println("defaultTuning(). A different number here would be a default changed")
			fmt.Println("on luck, and every published table is measured against it.")
		}
	}

	if out != "" {
		blob, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		blob = append(blob, '\n')
		if out == "-" {
			os.Stdout.Write(blob)
		} else if err := os.WriteFile(out, blob, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}

// beamSearch is the search state. It is a struct rather than a function so the
// tests can drive one round at a time and pin the ordering rules.
type beamSearch struct {
	city   *engine.City
	cfg    *engine.CityConfig
	ticks  int
	seeds  []uint64
	driver string
	width  int
	rounds int

	rollouts int
}

// beamRound is one round's evidence: what it evaluated and what it found.
type beamRound struct {
	Index     int     `json:"round"`
	Evaluated int     `json:"evaluated"`
	Best      float64 `json:"best_mean_score"`
}

// beamResult is the search's evidence AND its verdict.
//
// The mean alone is not a verdict. On 8 seeds the 2026-11-25 run scored a mean
// gain of +4.8 while SIX of the eight seeds got worse: one seed gained +152 and
// another lost -93, and the mean was the residue of those two. Reporting that as
// "the best tuning" is exactly the mistake this struct prevents, so the per-seed
// deltas are summarised into numbers a reader can judge:
//
//	SeedsImproved/SeedsWorse  how the sign of the gain splits
//	MaxGain/MinGain           the best and worst single-seed delta
//	GainSpread                the standard deviation of the deltas
//
// and Supported applies the rule in verdict() to them.
type beamResult struct {
	Driver     string      `json:"driver"`
	Map        string      `json:"map"`
	Seeds      []uint64    `json:"seeds"`
	Ticks      int         `json:"ticks"`
	Baseline   float64     `json:"baseline_mean_score"`
	Best       float64     `json:"best_mean_score"`
	BestTuning tuningJSON  `json:"best_tuning"`
	Rounds     []beamRound `json:"rounds"`

	// BaselinePerSeed and BestPerSeed are the evidence the mean summarises. A
	// mean gain that comes from one seed and a loss on the others is not a
	// finding, and only the per-seed rows show the difference.
	BaselinePerSeed []int `json:"baseline_per_seed"`
	BestPerSeed     []int `json:"best_per_seed"`

	SeedsImproved int     `json:"seeds_improved"`
	SeedsWorse    int     `json:"seeds_worse"`
	MaxGain       int     `json:"max_seed_gain"`
	MinGain       int     `json:"min_seed_gain"`
	GainSpread    float64 `json:"gain_stddev"`
	Supported     bool    `json:"supported"`
	Verdict       string  `json:"verdict"`

	Rollouts    int     `json:"rollouts"`
	WallSeconds float64 `json:"wall_seconds"`
}

// verdict decides whether a mean gain is a finding or seed noise, and returns
// the reason either way so the output can be read without the source.
//
// Three conditions, all necessary:
//
//  1. A strict majority of seeds improved. A gain that loses on most seeds is
//     not a gain, whatever its mean: it is one or two lucky cities.
//  2. The mean gain exceeds the spread of the per-seed deltas. With deltas of
//     +6,-5,-5,-5,-6,+152,-6,-93 the mean is +4.8 and the standard deviation is
//     about 70, so the mean sits inside the noise and the answer is "no".
//  3. No single seed can supply the whole gain on its own: the worst loss must
//     not be as large as the best gain. A tuning whose profit is one seed's luck
//     and whose loss is another seed's bad luck is a coin flip.
//
// It is deliberately conservative. The cost of a false "supported" is a default
// changed on noise, and a default is a number every published table is measured
// against.
func verdict(basePerSeed, bestPerSeed []int) bool {
	ok, _, _, _, _, _, _ := verdictOf(basePerSeed, bestPerSeed)
	return ok
}

func verdictOf(basePerSeed, bestPerSeed []int) (supported bool, improved, worse, maxGain, minGain int, spread float64, reason string) {
	n := len(basePerSeed)
	if n == 0 || n != len(bestPerSeed) {
		return false, 0, 0, 0, 0, 0, "no per-seed evidence"
	}
	deltas := make([]float64, n)
	for i := range basePerSeed {
		d := bestPerSeed[i] - basePerSeed[i]
		deltas[i] = float64(d)
		if d > 0 {
			improved++
		}
		if d < 0 {
			worse++
		}
		if i == 0 || d > maxGain {
			maxGain = d
		}
		if i == 0 || d < minGain {
			minGain = d
		}
	}
	m := meanFloat(deltas)
	var variance float64
	for _, d := range deltas {
		variance += (d - m) * (d - m)
	}
	spread = math.Sqrt(variance / float64(n))

	switch {
	case improved <= n/2:
		return false, improved, worse, maxGain, minGain, spread,
			fmt.Sprintf("only %d of %d seeds improved", improved, n)
	case m <= spread:
		return false, improved, worse, maxGain, minGain, spread,
			fmt.Sprintf("mean gain %+.1f is within the %.1f seed-to-seed spread", m, spread)
	case -minGain >= maxGain:
		return false, improved, worse, maxGain, minGain, spread,
			fmt.Sprintf("the worst seed (%+d) is as large as the best (%+d): the gain is one seed's luck", minGain, maxGain)
	}
	return true, improved, worse, maxGain, minGain, spread,
		fmt.Sprintf("gain holds on %d of %d seeds and is %.1fx the spread", improved, n, m/spread)
}

// tuningJSON is the exported shape of a tuning, so a report can be read without
// the Go source and a winning tuning can be pasted into a ticket.
type tuningJSON struct {
	FleetSlack     int    `json:"fleet_slack"`
	NeedSlack      int    `json:"need_slack"`
	SurplusCash    int    `json:"surplus_cash"`
	SurplusClass   string `json:"surplus_class"`
	ChargerEvery   int    `json:"charger_every"`
	ChargerCash    int    `json:"charger_cash"`
	ChargerMinGain int    `json:"charger_min_gain"`
	CashReserve    int    `json:"cash_reserve"`
	SlackCap       int64  `json:"slack_cap"`
	LegSlack       int64  `json:"leg_slack"`
	BattMargin     int    `json:"batt_margin"`
	HandBack       bool   `json:"hand_back"`
}

func toJSON(t tuning) tuningJSON {
	return tuningJSON{
		FleetSlack: t.fleetSlack, NeedSlack: t.needSlack,
		SurplusCash: t.surplusCash, SurplusClass: t.surplusClass,
		ChargerEvery: t.chargerEvery, ChargerCash: t.chargerCash,
		ChargerMinGain: t.chargerMinGain, CashReserve: t.cashReserve,
		SlackCap: t.slackCap, LegSlack: t.legSlack,
		BattMargin: t.battMargin, HandBack: t.handBack,
	}
}

// fromJSON rebuilds a tuning from its exported shape, so a printed report can be
// re-run without hand-copying fields.
func fromJSON(j tuningJSON) tuning {
	return tuning{
		fleetSlack: j.FleetSlack, needSlack: j.NeedSlack,
		surplusCash: j.SurplusCash, surplusClass: j.SurplusClass,
		chargerEvery: j.ChargerEvery, chargerCash: j.ChargerCash,
		chargerMinGain: j.ChargerMinGain, cashReserve: j.CashReserve,
		slackCap: j.SlackCap, legSlack: j.LegSlack,
		battMargin: j.BattMargin, handBack: j.HandBack,
	}
}

func printTuning(label string, t tuning) {
	fmt.Printf("  %s fleetSlack %d, needSlack %d, surplusCash %d, surplusClass %s, cashReserve %d\n",
		label, t.fleetSlack, t.needSlack, t.surplusCash, t.surplusClass, t.cashReserve)
	fmt.Printf("  %s chargerEvery %d, chargerCash %d, chargerMinGain %d, slackCap %d, battMargin %d, handBack %v\n",
		"     ", t.chargerEvery, t.chargerCash, t.chargerMinGain, t.slackCap, t.battMargin, t.handBack)
}

// knobs is one searchable field: how to read it, and the values to try.
//
// Each ladder steps AROUND the default rather than sweeping a wide range: the
// default was tuned by hand against measured runs, so the useful question is
// "is the neighbour better?", not "is the default anywhere near right?".
type knob struct {
	name   string
	get    func(tuning) int
	set    func(*tuning, int)
	ladder []int
	// step is the index of the default within ladder, so a candidate can be
	// described as "one step from where we are" per level.
	step int
}

var knobs = []knob{
	{"fleetSlack", func(t tuning) int { return t.fleetSlack },
		func(t *tuning, v int) { t.fleetSlack = v }, []int{1, 3, 6, 10}, 1},
	{"needSlack", func(t tuning) int { return t.needSlack },
		func(t *tuning, v int) { t.needSlack = v }, []int{0, 3, 6}, 1},
	{"surplusCash", func(t tuning) int { return t.surplusCash },
		func(t *tuning, v int) { t.surplusCash = v }, []int{1000, 3000, 8000, 20000}, 1},
	{"cashReserve", func(t tuning) int { return t.cashReserve },
		func(t *tuning, v int) { t.cashReserve = v }, []int{0, 50, 500}, 1},
	{"chargerEvery", func(t tuning) int { return t.chargerEvery },
		func(t *tuning, v int) { t.chargerEvery = v }, []int{1, 5, 20, 60}, 2},
	{"chargerCash", func(t tuning) int { return t.chargerCash },
		func(t *tuning, v int) { t.chargerCash = v }, []int{150, 1500, 5000}, 1},
	{"chargerMinGain", func(t tuning) int { return t.chargerMinGain },
		func(t *tuning, v int) { t.chargerMinGain = v }, []int{10, 40, 120}, 1},
	{"slackCap", func(t tuning) int { return int(t.slackCap) },
		func(t *tuning, v int) { t.slackCap = int64(v) }, []int{2, 6, 20}, 1},
	{"battMargin", func(t tuning) int { return t.battMargin },
		func(t *tuning, v int) { t.battMargin = v }, []int{1, 2, 4}, 1},
}

// candidates expands a tuning into its neighbours: for each knob, the values one
// step either side of where it currently sits.
//
// Neighbours, not the whole ladder, because a width-N beam over the full cross
// product of nine ladders is 4^9 tunings and a rollout each. One step per level,
// width candidates kept, rounds repeated, is what makes this a beam rather than
// an exhaustive sweep.
func candidates(t tuning) []tuning {
	var out []tuning
	for _, k := range knobs {
		cur := k.get(t)
		at := -1
		for i, v := range k.ladder {
			if v == cur {
				at = i
				break
			}
		}
		if at < 0 {
			continue
		}
		for _, d := range []int{-1, 1} {
			i := at + d
			if i < 0 || i >= len(k.ladder) {
				continue
			}
			next := t
			k.set(&next, k.ladder[i])
			out = append(out, next)
		}
	}
	return out
}

// rollout scores one tuning on one seed by running the whole simulation.
func (s *beamSearch) rollout(t tuning, seed uint64) int {
	w, err := engine.NewWorldSeeded(s.city, s.cfg, seed)
	if err != nil {
		// NewWorldSeeded was validated before the search started, so a failure
		// here is a bug, not user input. Report it as the worst possible score
		// so the search continues on the other candidates and the run visibly
		// does not improve.
		fmt.Fprintf(os.Stderr, "beam: rollout failed: %v\n", err)
		return -1 << 40
	}
	s.rollouts++
	if s.driver == "oracle" {
		pl := newPilotWith(w, s.cfg, false, t)
		pl.tune.legSlack = 0
		ox := &oracle{pilot: pl, pending: map[string]engine.Position{}}
		for range s.ticks {
			ox.step()
			ox.after(w.Advance())
		}
		return w.Score()
	}
	pl := newPilotWith(w, s.cfg, false, t)
	for range s.ticks {
		pl.step()
		pl.after(w.Advance())
	}
	return w.Score()
}

// score is one tuning's score on every seed, in seed order. The MEAN is what
// ranks a candidate: a single seed cannot distinguish a real gain from seed
// noise, which is exactly how the first search produced a winner that two
// charger knobs happened to like on one city.
func (s *beamSearch) score(t tuning) []int {
	out := make([]int, len(s.seeds))
	for i, seed := range s.seeds {
		out[i] = s.rollout(t, seed)
	}
	return out
}

func mean(xs []int) float64 {
	if len(xs) == 0 {
		return 0
	}
	total := 0
	for _, v := range xs {
		total += v
	}
	return float64(total) / float64(len(xs))
}

func meanFloat(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	total := 0.0
	for _, v := range xs {
		total += v
	}
	return total / float64(len(xs))
}

// seedLabel prints a seed as hex, matching every other place this repo shows one
// ("seed 0x5eed5eed"). %#x on a uint64 is not a valid Printf verb with a width,
// so a zero-padded hex string is built explicitly.
func seedLabel(seed uint64) string {
	return "0x" + strconv.FormatUint(seed, 16)
}

// run executes the search and returns its evidence. It always includes the
// baseline as level 0, so a search that never improves is reported as such
// rather than as an empty result.
func (s *beamSearch) run() beamResult {
	base := defaultTuning()
	basePerSeed := s.score(base)

	res := beamResult{
		Seeds:           s.seeds,
		Baseline:        mean(basePerSeed),
		Best:            mean(basePerSeed),
		BestTuning:      toJSON(base),
		BaselinePerSeed: basePerSeed,
		BestPerSeed:     basePerSeed,
	}

	type scored struct {
		t   tuning
		per []int
	}
	beam := []scored{{base, basePerSeed}}
	seen := map[string]bool{fmt.Sprint(base): true}

	for r := range s.rounds {
		var pool []scored
		evaluated := 0
		for _, cur := range beam {
			for _, cand := range candidates(cur.t) {
				key := fmt.Sprint(cand)
				if seen[key] {
					continue
				}
				seen[key] = true
				pool = append(pool, scored{cand, s.score(cand)})
				evaluated++
			}
		}

		// Rank by mean, then by the tuning itself so two equally good
		// candidates do not make the search order-dependent.
		sort.SliceStable(pool, func(i, j int) bool {
			mi, mj := mean(pool[i].per), mean(pool[j].per)
			if mi != mj {
				return mi > mj
			}
			return fmt.Sprint(pool[i].t) < fmt.Sprint(pool[j].t)
		})
		if len(pool) > s.width {
			pool = pool[:s.width]
		}
		if len(pool) == 0 {
			res.Rounds = append(res.Rounds, beamRound{Index: r + 1, Evaluated: evaluated, Best: res.Best})
			break
		}
		beam = pool
		if m := mean(pool[0].per); m > res.Best {
			res.Best, res.BestTuning, res.BestPerSeed = m, toJSON(pool[0].t), pool[0].per
		}
		res.Rounds = append(res.Rounds, beamRound{Index: r + 1, Evaluated: evaluated, Best: res.Best})
	}
	res.Rollouts = s.rollouts

	// The verdict is part of the result, not something a reader has to work out
	// from eight rows of deltas.
	ok, improved, worse, maxGain, minGain, spread, reason := verdictOf(res.BaselinePerSeed, res.BestPerSeed)
	res.Supported, res.SeedsImproved, res.SeedsWorse = ok, improved, worse
	res.MaxGain, res.MinGain, res.GainSpread, res.Verdict = maxGain, minGain, spread, reason
	return res
}
