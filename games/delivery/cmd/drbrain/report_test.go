package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func readReport(t *testing.T, path string) escalationReport {
	t.Helper()
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc escalationReport
	if err := json.Unmarshal(blob, &doc); err != nil {
		t.Fatalf("report is not valid JSON: %v", err)
	}
	return doc
}

// The window counts are differenced from the ledger, so they must add back up
// to the ledger totals and each window must cover exactly one month.
func TestSimReportWindowsSumToLedger(t *testing.T) {
	city := cliCity(t)
	c, cfg, err := engine.CityFromFile(city)
	if err != nil {
		t.Fatal(err)
	}
	perMonth := cfg.TicksPerMonth
	out := filepath.Join(t.TempDir(), "report.json")
	ticks := 2*perMonth + perMonth/2
	args := []string{"-f", city, "-ticks", strconv.Itoa(ticks), "-seed", "1", "-report", "json", "-out", out}
	if got := cmdSim(args); got != 0 {
		t.Fatalf("cmdSim = %d", got)
	}
	doc := readReport(t, out)
	if len(doc.Runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(doc.Runs))
	}
	run := doc.Runs[0]
	if len(run.Windows) != 3 {
		t.Fatalf("windows = %d, want 2 months + 1 partial", len(run.Windows))
	}
	if last := run.Windows[2]; last.EndTick-last.StartTick != int64(perMonth/2) {
		t.Errorf("partial window spans %d ticks, want %d", last.EndTick-last.StartTick, perMonth/2)
	}

	// Replay the same run to read the ledger it ended with.
	w, err := engine.NewWorldSeeded(c, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	for range ticks {
		botStep(w)
		w.Advance()
	}
	var onTime, late, expired, spawned int
	for i, ws := range run.Windows {
		if ws.Delivered != ws.OnTime+ws.Late || ws.OnTime < 0 || ws.Late < 0 || ws.Expired < 0 || ws.Spawned < 0 || ws.Costs < 0 || ws.Income < 0 {
			t.Errorf("window %d has inconsistent counts: %+v", i+1, ws)
		}
		onTime += ws.OnTime
		late += ws.Late
		expired += ws.Expired
		spawned += ws.Spawned
	}
	l := w.Ledger
	if onTime != l.Deliveries || late != l.LateDeliveries || expired != l.ExpiredOrders || spawned != l.OrdersSpawned {
		t.Errorf("window sums on_time=%d late=%d expired=%d spawned=%d, ledger %d %d %d %d",
			onTime, late, expired, spawned, l.Deliveries, l.LateDeliveries, l.ExpiredOrders, l.OrdersSpawned)
	}
	if got := run.Windows[2].MoneyEnd; got != l.Money {
		t.Errorf("final money_end = %d, ledger %d", got, l.Money)
	}
}

func TestEscalationListsRunsInSeedOrderWithAggregate(t *testing.T) {
	city := cliCity(t)
	out := filepath.Join(t.TempDir(), "esc.json")
	args := []string{"-driver", "sim", "-f", city, "-ticks", "1300", "-seeds", "2..1", "-out", out}
	if got := cmdEscalation(args); got != 2 {
		t.Fatalf("reversed seed range = %d, want usage error 2", got)
	}
	args = []string{"-driver", "sim", "-f", city, "-ticks", "1300", "-seeds", "5,2", "-parallel", "2", "-out", out}
	if got := cmdEscalation(args); got != 0 {
		t.Fatalf("cmdEscalation = %d", got)
	}
	doc := readReport(t, out)
	if len(doc.Runs) != 2 || doc.Runs[0].Seed != 5 || doc.Runs[1].Seed != 2 {
		t.Fatalf("runs out of requested order: %+v", doc.Runs)
	}
	if len(doc.Aggregate) != 3 {
		t.Fatalf("aggregate windows = %d, want 3", len(doc.Aggregate))
	}
	d := doc.Aggregate[0].Stats["delivered"]
	if d.Min > d.Mean || d.Mean > d.Max || d.Min > d.P10 || d.P90 > d.Max {
		t.Errorf("delivered stats are not ordered: %+v", d)
	}
}

func TestParseSeeds(t *testing.T) {
	got, err := parseSeeds("3..5")
	if err != nil || len(got) != 3 || got[0] != 3 || got[2] != 5 {
		t.Fatalf("3..5 = %v, %v", got, err)
	}
	if _, err := parseSeeds("5..3"); err == nil {
		t.Error("reversed range accepted")
	}
	if _, err := parseSeeds("x"); err == nil {
		t.Error("garbage accepted")
	}
}

func TestReportFlagsRejectContradictions(t *testing.T) {
	city := cliCity(t)
	for _, args := range [][]string{
		{"-f", city, "-ticks", "5", "-report", "xml"},
		{"-f", city, "-ticks", "5", "-report", "none", "-out", "/tmp/x.json"},
		{"-f", city, "-ticks", "5", "-out", "-"},
	} {
		if got := cmdSim(args); got != 2 {
			t.Errorf("cmdSim(%v) = %d, want 2", args, got)
		}
	}
}

func calendarReportWorld(t *testing.T) *engine.World {
	t.Helper()
	city, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.TicksPerMonth = 8
	cfg.Economy = nil // Isolate the short calendar clock from operating bills.
	cfg.Calendar = &engine.CalendarConfig{
		DayTicks: 4,
		DemandCurve: [][2]float64{
			{0, 0.5}, {0.25, 0.5}, {0.5, 3}, {0.75, 0.5}, {1, 0.5},
		},
	}
	cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	w, err := engine.NewWorldRestore(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestReportCalendarOutcomeRatesAndWindowReset(t *testing.T) {
	w := calendarReportWorld(t)
	r := newReporter(w)
	w.Tick = 1
	r.recordOutcome(engine.OutcomeOnTime)
	w.Tick = 2
	for _, out := range []engine.Outcome{
		engine.OutcomeOnTime, engine.OutcomeLate, engine.OutcomeDeclined, engine.OutcomeSpoiled,
	} {
		r.recordOutcome(out)
	}
	w.Tick = 3
	r.recordOutcome(engine.OutcomeOnTime)
	r.recordOutcome(engine.OutcomeExpired)
	w.Tick = 8
	r.observe()
	if len(r.windows) != 1 {
		t.Fatalf("windows = %d, want 1", len(r.windows))
	}
	ws := r.windows[0]
	if ws.PeakOnTimeRate != 0.25 || ws.TroughOnTimeRate != 2.0/3 {
		t.Fatalf("peak/trough = %g/%g, want .25 / two-thirds", ws.PeakOnTimeRate, ws.TroughOnTimeRate)
	}
	w.Tick = 9
	r.recordOutcome(engine.OutcomeOnTime)
	w.Tick = 10
	r.recordOutcome(engine.OutcomeDeclined)
	w.Tick = 11
	r.finish()
	ws = r.windows[1]
	if ws.PeakOnTimeRate != 0 || ws.TroughOnTimeRate != 1 {
		t.Fatalf("second window peak/trough = %g/%g, want 0/1", ws.PeakOnTimeRate, ws.TroughOnTimeRate)
	}
}

func TestReportCalendarHookUsesOutcomeTransitionTick(t *testing.T) {
	w := calendarReportWorld(t)
	r := newReporter(w)
	customer := w.City.Customers[0].ID
	w.Tick = 2
	w.Orders = append(w.Orders,
		&engine.Order{ID: "expire", CustomerID: customer, State: engine.OrderPending, DeadlineTick: 1},
		&engine.Order{ID: "decline", CustomerID: customer, State: engine.OrderPending, DeadlineTick: 10},
	)
	if err := w.DeclineOrder("decline"); err != nil {
		t.Fatal(err)
	}
	w.AdvanceNoPause()
	r.observe()
	if w.Tick != 3 || w.IsPeak() {
		t.Fatal("fixture must observe a trough after advancing the peak tick")
	}
	if r.peak.total != 2 || r.trough.total != 0 {
		t.Fatalf("peak/trough outcomes = %d/%d, want 2/0", r.peak.total, r.trough.total)
	}
	r.finish()
	// A completed reporter must not retain a live hook into its counters.
	w.Orders = append(w.Orders, &engine.Order{
		ID: "after", CustomerID: customer, State: engine.OrderPending, DeadlineTick: 10,
	})
	if err := w.DeclineOrder("after"); err != nil {
		t.Fatal(err)
	}
	if r.trough.total != 0 {
		t.Fatal("finished reporter still observes outcomes")
	}
}

func TestReportCalendarOffKeepsBothMetricsZero(t *testing.T) {
	_, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, configured := range []bool{false, true} {
		// Shipped tiers do not unlock calendar even when a block exists.
		if configured {
			cfg.Calendar = &engine.CalendarConfig{
				DayTicks: 4, DemandCurve: [][2]float64{{0, 3}, {1, 3}},
			}
		}
		city, err := engine.NewCity(cfg)
		if err != nil {
			t.Fatal(err)
		}
		w, err := engine.NewWorldRestore(city, cfg, 1)
		if err != nil {
			t.Fatal(err)
		}
		r := newReporter(w)
		r.recordOutcome(engine.OutcomeOnTime)
		w.Tick = 1
		r.finish()
		ws := r.windows[0]
		if ws.PeakOnTimeRate != 0 || ws.TroughOnTimeRate != 0 {
			t.Fatalf("configured=%t: disabled rates = %g/%g", configured, ws.PeakOnTimeRate, ws.TroughOnTimeRate)
		}
	}
}

func TestReportRecordsActualBankruptcyBoundary(t *testing.T) {
	_, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Calendar = nil
	cfg.TicksPerMonth, cfg.StartMoney = 8, 0
	cfg.Credit = &engine.CreditConfig{InterestRate: .1}
	cfg.Economy = &engine.EconomyConfig{
		ParkedWageShare: 1, BillingDayTicks: 4,
		ResaleShare: .7, ResaleFloor: .2, ResaleLifeFactor: 4,
	}
	cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	for name, class := range cfg.CarClasses {
		class.WagePerDay, class.MaintenancePerDay, class.AgingSteps = 1, 0, 100
		cfg.CarClasses[name] = class
	}
	city, err := engine.CityFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	report := newReporter(w)
	for i := 0; i < 10 && !w.RunOver; i++ {
		w.Advance()
		report.observe()
	}
	got := report.run("perfect", cfg.Name, 1, 10)
	if !w.RunOver || got.BankruptTick != 8 {
		t.Fatalf("bankrupt=%t report tick=%d, want month boundary 8", w.RunOver, got.BankruptTick)
	}
}
