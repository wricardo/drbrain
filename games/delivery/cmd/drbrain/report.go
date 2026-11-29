package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// The escalation report is the evidence format for balance work: one row per
// accounting month, read by DIFFERENCING the ledger between window boundaries
// (never by re-deriving from the order list, which grows without bound).
// sim, perfect and `escalation` all drive the same reporter, so a number quoted
// from any of them means the same thing.

// windowStats is one accounting month (or the final partial window).
type windowStats struct {
	Index     int   `json:"window"`
	StartTick int64 `json:"start_tick"`
	EndTick   int64 `json:"end_tick"`

	Spawned   int `json:"spawned"`
	Delivered int `json:"delivered"` // on_time + late
	OnTime    int `json:"on_time"`
	Late      int `json:"late"`
	Expired   int `json:"expired"`
	Declined  int `json:"declined"`

	MoneyEnd     int     `json:"money_end"`
	Income       int     `json:"income"`
	Costs        int     `json:"costs"`
	RunwayMonths float64 `json:"runway_months"`

	ReputationEnd float64 `json:"reputation_end"`

	CarsEnd     int            `json:"cars_end"`
	Fleet       map[string]int `json:"fleet"`
	TargetEnd   int            `json:"target_end"`
	TierEnd     int            `json:"tier_end"`
	PressureEnd float64        `json:"pressure_end"`

	PeakOnTimeRate   float64 `json:"peak_on_time_rate"`
	TroughOnTimeRate float64 `json:"trough_on_time_rate"`
	// Outcome counts behind the two rates, so a consumer can weight windows
	// instead of averaging rates over windows that saw few or no outcomes. The
	// declined counts let a consumer leave the player's own triage choices out of
	// the rate (declines land a few ticks after the order spawned, so they say
	// little about whether a rush hour overloaded the fleet).
	PeakOutcomes   int `json:"peak_outcomes"`
	TroughOutcomes int `json:"trough_outcomes"`
	PeakDeclined   int `json:"peak_declined"`
	TroughDeclined int `json:"trough_declined"`

	// Decision spend in this window, by decision. Each is a slice of Costs, so a
	// balance report can show what the new choices cost rather than only what the
	// run as a whole cost. BusinessHoldings is a level, not a flow: what the
	// owned kitchens would sell for at the window's end.
	ModUpgradeSpend   int `json:"mod_upgrade_spend"`
	LeaseSpend        int `json:"lease_spend"`
	LeaseDepositSpend int `json:"lease_deposit_spend"`
	GigShareSpend     int `json:"gig_share_spend"`
	InsuranceSpend    int `json:"insurance_spend"`
	InsuranceCovered  int `json:"insurance_covered"`
	GuaranteeBonus    int `json:"guarantee_bonus"`
	SurgeBonus        int `json:"surge_bonus"`
	BusinessSpend     int `json:"business_spend"`
	BusinessIncome    int `json:"business_income"`
	BusinessHoldings  int `json:"business_holdings"`
}

// runReport is one seed's windows plus run-level fields.
type runReport struct {
	Driver       string        `json:"driver"`
	Map          string        `json:"map"`
	Seed         uint64        `json:"seed"`
	Ticks        int           `json:"ticks"`
	BankruptTick int64         `json:"bankrupt_tick"`
	Score        int           `json:"score"`
	Windows      []windowStats `json:"windows"`
}

// escalationReport is the JSON document. Aggregate is only present for the
// multi-seed `escalation` command.
type escalationReport struct {
	Runs      []runReport       `json:"runs"`
	Aggregate []aggregateWindow `json:"aggregate,omitempty"`
}

func tierOf(w *engine.World) int         { return w.Tier() }
func pressureOf(w *engine.World) float64 { return w.Pressure() }
func bankruptTickOf(w *engine.World) int64 {
	if w.RunOver && w.EndReason == engine.EndBankrupt {
		return w.EndTick
	}
	return -1
}
func scoreOf(w *engine.World) int { return w.Score() }

type ledgerMark struct{ spawned, onTime, late, expired, declined int }

func markOf(l *engine.Ledger) ledgerMark {
	return ledgerMark{l.OrdersSpawned, l.Deliveries, l.LateDeliveries, l.ExpiredOrders, l.DeclinedOrders}
}

// reporter closes one windowStats per accounting month.
type reporter struct {
	w        *engine.World
	perMonth int64
	start    int64
	mark     ledgerMark
	cashIdx  int // first Cash entry not yet attributed to a window
	windows  []windowStats
	peak     outcomeCounts
	trough   outcomeCounts
}

type outcomeCounts struct{ onTime, total, declined int }

func (c outcomeCounts) rate() float64 {
	if c.total == 0 {
		return 0
	}
	return float64(c.onTime) / float64(c.total)
}

// newReporter starts at the world's current state; the opening balance entry is
// not income.
func newReporter(w *engine.World) *reporter {
	r := &reporter{
		w:        w,
		perMonth: int64(w.TicksPerMonth()),
		start:    w.Tick,
		mark:     markOf(w.Ledger),
		cashIdx:  len(w.Ledger.Cash),
	}
	w.SetOutcomeHook(r.recordOutcome)
	return r
}

// Outcomes arrive at their transition tick, before Advance increments the
// clock. This also captures declines issued by a driver between advances.
func (r *reporter) recordOutcome(out engine.Outcome) {
	if !r.w.CalendarEnabled() {
		return
	}
	counts := &r.trough
	if r.w.IsPeak() {
		counts = &r.peak
	}
	counts.total++
	if out == engine.OutcomeOnTime {
		counts.onTime++
	}
	if out == engine.OutcomeDeclined {
		counts.declined++
	}
}

// observe must be called after every Advance.
func (r *reporter) observe() {
	if r.w.Tick%r.perMonth == 0 {
		r.close()
	}
}

// finish closes the trailing partial window, if any.
func (r *reporter) finish() {
	if r.w.Tick > r.start {
		r.close()
	}
	r.w.SetOutcomeHook(nil)
}

func (r *reporter) close() {
	w := r.w
	l := w.Ledger
	now := markOf(l)
	ws := windowStats{
		Index:     len(r.windows) + 1,
		StartTick: r.start,
		EndTick:   w.Tick,
		Spawned:   now.spawned - r.mark.spawned,
		OnTime:    now.onTime - r.mark.onTime,
		Late:      now.late - r.mark.late,
		Expired:   now.expired - r.mark.expired,
		Declined:  now.declined - r.mark.declined,
		MoneyEnd:  l.Money,
	}
	ws.Delivered = ws.OnTime + ws.Late
	for _, e := range l.Cash[r.cashIdx:] {
		if e.Amount >= 0 {
			ws.Income += e.Amount
		} else {
			ws.Costs += -e.Amount
		}
		// Attribute the decision kinds to their own counters, so a report can
		// answer "what did the new choices cost" without re-reading the ledger.
		// Amounts are signed in the ledger; these fields are magnitudes.
		switch e.Kind {
		case engine.CashVehicleMod:
			ws.ModUpgradeSpend += -e.Amount
		case engine.CashLease, engine.CashLeaseExit:
			ws.LeaseSpend += -e.Amount
		case engine.CashLeaseDeposit:
			ws.LeaseDepositSpend += -e.Amount
		case engine.CashGigShare:
			ws.GigShareSpend += -e.Amount
		case engine.CashInsurance:
			ws.InsuranceSpend += -e.Amount
		case engine.CashInsuranceCovered:
			ws.InsuranceCovered += e.Amount
		case engine.CashGuaranteeBonus:
			ws.GuaranteeBonus += e.Amount
		case engine.CashSurgeBonus:
			ws.SurgeBonus += e.Amount
		case engine.CashBusinessPurchase, engine.CashBusinessCapex:
			ws.BusinessSpend += -e.Amount
		case engine.CashBusinessIncome:
			ws.BusinessIncome += e.Amount
		}
	}
	ws.BusinessHoldings = w.BusinessHoldingsValue()
	span := ws.EndTick - ws.StartTick
	costsPerMonth := float64(ws.Costs) * float64(r.perMonth) / float64(span)
	ws.RunwayMonths = float64(ws.MoneyEnd) / math.Max(1, costsPerMonth)
	ws.ReputationEnd = l.Reputation
	ws.CarsEnd = len(w.Cars)
	ws.Fleet = fleetBreakdown(w)
	ws.TargetEnd = w.TargetActive()
	ws.TierEnd = tierOf(w)
	ws.PressureEnd = pressureOf(w)
	ws.PeakOnTimeRate = r.peak.rate()
	ws.TroughOnTimeRate = r.trough.rate()
	ws.PeakOutcomes, ws.TroughOutcomes = r.peak.total, r.trough.total
	ws.PeakDeclined, ws.TroughDeclined = r.peak.declined, r.trough.declined

	r.windows = append(r.windows, ws)
	r.start, r.mark, r.cashIdx = w.Tick, now, len(l.Cash)
	r.peak, r.trough = outcomeCounts{}, outcomeCounts{}
}

// run finalises the reporter into a runReport.
func (r *reporter) run(driver, mapName string, seed uint64, ticks int) runReport {
	r.finish()
	return runReport{
		Driver: driver, Map: mapName, Seed: seed, Ticks: ticks,
		BankruptTick: bankruptTickOf(r.w), Score: scoreOf(r.w),
		Windows: r.windows,
	}
}

// --- report flags shared by sim and perfect ----------------------------------

const (
	reportText = "text"
	reportJSON = "json"
	reportNone = "none"
)

// reportOptions are the -report/-out flags of sim and perfect.
type reportOptions struct {
	mode string
	out  string
}

func (o *reportOptions) bind(fs *flag.FlagSet) {
	fs.StringVar(&o.mode, "report", reportText, "text (the table), json (monthly report to -out, default stdout) or none")
	fs.StringVar(&o.out, "out", "", "write the monthly report JSON to this path (\"-\" = stdout)")
}

func (o *reportOptions) validate() error {
	switch o.mode {
	case reportText, reportJSON, reportNone:
	default:
		return fmt.Errorf("-report must be text, json or none, got %q", o.mode)
	}
	if o.mode == reportNone && o.out != "" {
		return fmt.Errorf("-out needs -report text or json")
	}
	if o.mode == reportText && o.out == "-" {
		return fmt.Errorf("-out - would interleave JSON with the text table; use -report json")
	}
	return nil
}

// table reports whether the classic text output is wanted.
func (o *reportOptions) table() bool { return o.mode == reportText }

// wantsJSON reports whether the monthly report must be collected.
func (o *reportOptions) wantsJSON() bool {
	return o.mode == reportJSON || (o.mode != reportNone && o.out != "")
}

// emit writes doc as JSON to the configured destination.
func (o *reportOptions) emit(doc escalationReport) error {
	dest := o.out
	if dest == "" {
		dest = "-"
	}
	return writeJSON(dest, doc)
}

func writeJSON(dest string, doc any) error {
	blob, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	blob = append(blob, '\n')
	if dest == "-" {
		_, err = os.Stdout.Write(blob)
		return err
	}
	return os.WriteFile(dest, blob, 0o644)
}

// --- aggregation -------------------------------------------------------------

// reportField is one numeric column of windowStats.
type reportField struct {
	name string
	get  func(windowStats) float64
}

var reportFields = []reportField{
	{"spawned", func(w windowStats) float64 { return float64(w.Spawned) }},
	{"delivered", func(w windowStats) float64 { return float64(w.Delivered) }},
	{"on_time", func(w windowStats) float64 { return float64(w.OnTime) }},
	{"late", func(w windowStats) float64 { return float64(w.Late) }},
	{"expired", func(w windowStats) float64 { return float64(w.Expired) }},
	{"declined", func(w windowStats) float64 { return float64(w.Declined) }},
	{"money_end", func(w windowStats) float64 { return float64(w.MoneyEnd) }},
	{"income", func(w windowStats) float64 { return float64(w.Income) }},
	{"costs", func(w windowStats) float64 { return float64(w.Costs) }},
	{"runway_months", func(w windowStats) float64 { return w.RunwayMonths }},
	{"reputation_end", func(w windowStats) float64 { return w.ReputationEnd }},
	{"cars_end", func(w windowStats) float64 { return float64(w.CarsEnd) }},
	{"target_end", func(w windowStats) float64 { return float64(w.TargetEnd) }},
	{"tier_end", func(w windowStats) float64 { return float64(w.TierEnd) }},
	{"pressure_end", func(w windowStats) float64 { return w.PressureEnd }},
	{"peak_on_time_rate", func(w windowStats) float64 { return w.PeakOnTimeRate }},
	{"trough_on_time_rate", func(w windowStats) float64 { return w.TroughOnTimeRate }},
	// Decision spend, so a balance result can be read against what the new
	// choices actually cost rather than only against the run total.
	{"mod_upgrade_spend", func(w windowStats) float64 { return float64(w.ModUpgradeSpend) }},
	{"lease_spend", func(w windowStats) float64 { return float64(w.LeaseSpend) }},
	{"lease_deposit_spend", func(w windowStats) float64 { return float64(w.LeaseDepositSpend) }},
	{"gig_share_spend", func(w windowStats) float64 { return float64(w.GigShareSpend) }},
	{"insurance_spend", func(w windowStats) float64 { return float64(w.InsuranceSpend) }},
	{"insurance_covered", func(w windowStats) float64 { return float64(w.InsuranceCovered) }},
	{"guarantee_bonus", func(w windowStats) float64 { return float64(w.GuaranteeBonus) }},
	{"surge_bonus", func(w windowStats) float64 { return float64(w.SurgeBonus) }},
	{"business_spend", func(w windowStats) float64 { return float64(w.BusinessSpend) }},
	{"business_income", func(w windowStats) float64 { return float64(w.BusinessIncome) }},
	{"business_holdings", func(w windowStats) float64 { return float64(w.BusinessHoldings) }},
}

// fieldStats summarises one field across seeds.
type fieldStats struct {
	Mean float64 `json:"mean"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	P10  float64 `json:"p10"`
	P90  float64 `json:"p90"`
}

// aggregateWindow is one window index summarised across the runs that have it.
type aggregateWindow struct {
	Window    int                   `json:"window"`
	StartTick int64                 `json:"start_tick"`
	EndTick   int64                 `json:"end_tick"`
	Runs      int                   `json:"runs"`
	Stats     map[string]fieldStats `json:"stats"`
}

func summarise(vals []float64) fieldStats {
	sort.Float64s(vals)
	var sum float64
	for _, v := range vals {
		sum += v
	}
	pick := func(p float64) float64 { // nearest rank
		i := int(math.Ceil(p*float64(len(vals)))) - 1
		return vals[max(0, min(i, len(vals)-1))]
	}
	return fieldStats{
		Mean: sum / float64(len(vals)),
		Min:  vals[0], Max: vals[len(vals)-1],
		P10: pick(0.10), P90: pick(0.90),
	}
}

func aggregate(runs []runReport) []aggregateWindow {
	longest := 0
	for _, r := range runs {
		longest = max(longest, len(r.Windows))
	}
	out := make([]aggregateWindow, 0, longest)
	for i := range longest {
		agg := aggregateWindow{Window: i + 1, Stats: map[string]fieldStats{}}
		var ws []windowStats
		for _, r := range runs {
			if i < len(r.Windows) {
				ws = append(ws, r.Windows[i])
			}
		}
		agg.Runs = len(ws)
		agg.StartTick, agg.EndTick = ws[0].StartTick, ws[0].EndTick
		for _, f := range reportFields {
			vals := make([]float64, len(ws))
			for j, w := range ws {
				vals[j] = f.get(w)
			}
			agg.Stats[f.name] = summarise(vals)
		}
		out = append(out, agg)
	}
	return out
}

// --- the escalation command --------------------------------------------------

// parseSeeds accepts "N", "A..B" (inclusive) or "A,B,C".
func parseSeeds(s string) ([]uint64, error) {
	const maxSeeds = 10000
	if lo, hi, ok := strings.Cut(s, ".."); ok {
		a, err1 := strconv.ParseUint(lo, 0, 64)
		b, err2 := strconv.ParseUint(hi, 0, 64)
		if err1 != nil || err2 != nil || b < a || b-a >= maxSeeds {
			return nil, fmt.Errorf("-seeds %q is not a valid range", s)
		}
		out := make([]uint64, 0, b-a+1)
		for v := a; v <= b; v++ {
			out = append(out, v)
		}
		return out, nil
	}
	var out []uint64
	for _, part := range strings.Split(s, ",") {
		v, err := strconv.ParseUint(strings.TrimSpace(part), 0, 64)
		if err != nil {
			return nil, fmt.Errorf("-seeds %q: %v", s, err)
		}
		out = append(out, v)
	}
	return out, nil
}

// driverTick builds one driver's per-tick function (decide, then Advance).
//
// The sim branch runs the decision policies before the bot's step, exactly as
// cmdSim does. Without that, `escalation -driver sim` and `drbrain sim` would be
// two different bots wearing the same name, and the escalation floor would never
// exercise the decisions at all — a balance report would show zero spend on
// mechanics the reactive bot in `sim` does use.
func driverTick(name string, w *engine.World, cfg *engine.CityConfig) (func(), error) {
	switch name {
	case "sim":
		memory := newBotMemory()
		return func() {
			memory.botDecisions(w)
			botStep(w)
			w.Advance()
			memory.observe(w)
		}, nil
	case "perfect":
		pl := newPilot(w, cfg, false)
		return func() { pl.step(); pl.after(w.Advance()) }, nil
	}
	return nil, fmt.Errorf("-driver must be sim or perfect, got %q", name)
}

// runEscalationSeed plays one seed until its run ends (bankruptcy) or ticks
// run out, on its own World.
func runEscalationSeed(driver, path string, seed uint64, ticks int) (rr runReport, err error) {
	// A driver panic must fail the caller with the seed named, not kill the
	// goroutine pool (and with it every other seed's evidence).
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("driver panic: %v", p)
		}
	}()
	city, cfg, err := engine.CityFromFile(path)
	if err != nil {
		return runReport{}, err
	}
	w, err := engine.NewWorldSeeded(city, cfg, seed)
	if err != nil {
		return runReport{}, err
	}
	tick, err := driverTick(driver, w, cfg)
	if err != nil {
		return runReport{}, err
	}
	rep := newReporter(w)
	for range ticks {
		tick()
		rep.observe()
		if w.RunOver {
			break
		}
	}
	return rep.run(driver, cfg.Name, seed, ticks), nil
}

// runEscalationSeeds plays every seed with at most parallel running at once
// and returns the reports in seed order.
func runEscalationSeeds(driver, path string, seeds []uint64, ticks, parallel int) ([]runReport, error) {
	runs := make([]runReport, len(seeds))
	errs := make([]error, len(seeds))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, seed := range seeds {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			runs[i], errs[i] = runEscalationSeed(driver, path, seed, ticks)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("seed %d: %w", seeds[i], err)
		}
	}
	return runs, nil
}

type escalationOptions struct {
	driver   string
	path     string
	ticks    int
	seeds    string
	parallel int
	out      string
}

func cmdEscalation(args []string) int {
	opts := &escalationOptions{driver: "perfect", path: "maps/city.json", ticks: 24000, seeds: "1..48", parallel: 8}
	fs := flag.NewFlagSet("escalation", flag.ContinueOnError)
	fs.StringVar(&opts.driver, "driver", opts.driver, "sim or perfect")
	fs.StringVar(&opts.path, "f", opts.path, "path to city file")
	fs.IntVar(&opts.ticks, "ticks", opts.ticks, "ticks per seed (must be > 0)")
	fs.StringVar(&opts.seeds, "seeds", opts.seeds, "seeds: N, A..B (inclusive) or A,B,C")
	fs.IntVar(&opts.parallel, "parallel", opts.parallel, "seeds run at once (must be > 0)")
	fs.StringVar(&opts.out, "out", "", "write the report JSON to this path (\"-\" = stdout)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "escalation: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	seeds, err := parseSeeds(opts.seeds)
	if err == nil && opts.ticks <= 0 {
		err = fmt.Errorf("-ticks must be > 0, got %d", opts.ticks)
	}
	if err == nil && opts.parallel <= 0 {
		err = fmt.Errorf("-parallel must be > 0, got %d", opts.parallel)
	}
	if err == nil && opts.driver != "sim" && opts.driver != "perfect" {
		err = fmt.Errorf("-driver must be sim or perfect, got %q", opts.driver)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "escalation: %v\n", err)
		return 2
	}

	runs, err := runEscalationSeeds(opts.driver, opts.path, seeds, opts.ticks, opts.parallel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		return 1
	}

	doc := escalationReport{Runs: runs, Aggregate: aggregate(runs)}
	toStdout := opts.out == "-"
	if toStdout {
		if err := writeJSON("-", doc); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
		return 0
	}
	printAggregate(os.Stdout, runs, doc.Aggregate)
	if opts.out != "" {
		if err := writeJSON(opts.out, doc); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			return 1
		}
	}
	return 0
}

// printAggregate prints the per-month table: means across seeds, with the
// 10th..90th percentile spread of deliveries.
func printAggregate(out io.Writer, runs []runReport, agg []aggregateWindow) {
	r := runs[0]
	fmt.Fprintf(out, "escalation: %s, %s driver, %d seeds, %d ticks\n\n", r.Map, r.Driver, len(runs), r.Ticks)
	fmt.Fprintf(out, "%5s %7s %4s %7s %9s %6s %7s %8s %6s %9s %5s %5s\n",
		"month", "end", "n", "spawn", "deliv", "late", "expired", "money", "rep", "runway", "cars", "tgt")
	for _, a := range agg {
		s := a.Stats
		fmt.Fprintf(out, "%5d %7d %4d %7.1f %9.1f %6.1f %7.1f %8.0f %6.2f %9.1f %5.1f %5.1f\n",
			a.Window, a.EndTick, a.Runs,
			s["spawned"].Mean, s["delivered"].Mean, s["late"].Mean, s["expired"].Mean,
			s["money_end"].Mean, s["reputation_end"].Mean, s["runway_months"].Mean,
			s["cars_end"].Mean, s["target_end"].Mean)
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "deliveries per month, p10..p90 across seeds:")
	for _, a := range agg {
		fmt.Fprintf(out, " %.0f..%.0f", a.Stats["delivered"].P10, a.Stats["delivered"].P90)
	}
	fmt.Fprintln(out)
}
