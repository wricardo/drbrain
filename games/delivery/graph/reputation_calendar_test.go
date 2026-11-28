package graph

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

const reputationCalendarFields = `tick
	districts { name rate outcomes payMultiplier customers }
	calendar { day timeOfDay multiplier isPeak nextPeakTick curve }
	openOrders { id customer { id } district payMultiplier }
	ledger { reputation }`

type reputationCalendarSnapshot struct {
	Tick      int
	Districts []struct {
		Name          string
		Rate          float64
		Outcomes      int
		PayMultiplier float64
		Customers     []string
	}
	Calendar *struct {
		Day                   int
		TimeOfDay, Multiplier float64
		IsPeak                bool
		NextPeakTick          int
		Curve                 [][]float64
	}
	OpenOrders []struct {
		ID            string
		Customer      struct{ ID string }
		District      string
		PayMultiplier float64
	}
	Ledger struct{ Reputation float64 }
}

func reputationCalendarConfig(t *testing.T) *engine.CityConfig {
	t.Helper()
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	// Drop the shipped ladder: these tests replace the districts it reveals.
	// newReputationCalendarServer derives a tier 0 once every config block is
	// final, so optional mechanics stay reachable.
	cfg.Tiers = nil
	cfg.Reputation = &engine.ReputationConfig{
		Window: 50, GlobalWindow: 100, InitialRate: 0.9, PayFloor: 0.4,
		Scores: engine.ReputationScores{OnTime: 1, Late: 0.5, Declined: 0.5},
	}
	cfg.Calendar = &engine.CalendarConfig{
		DayTicks: 20, DemandCurve: [][2]float64{{0, 1}, {0.5, 3}, {1, 1}}, PeakThreshold: 2,
	}
	cfg.Districts = map[string]engine.DistrictConfig{
		"service": {Rects: [][4]int{{0, 0, cfg.Width - 1, cfg.Height - 1}}},
	}
	// The ladder is deliberately left empty here. Callers add config blocks
	// (Automation, PrepTicks, Economy, ...) after this returns, and tier 0 must
	// unlock whatever the final config contains. newReputationCalendarServer
	// derives it once every block is final; tests that build a world directly
	// call engine.FreeStartTier themselves.
	return cfg
}

// deriveTiers gives cfg the free tier 0 its final set of config blocks implies,
// unless the caller authored a ladder (which is how a test keeps a mechanic
// locked). Idempotent, so it is safe to call from several entry points.
func deriveTiers(cfg *engine.CityConfig) {
	if len(cfg.Tiers) == 0 {
		cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	}
}

// Private configs exercise optional mechanics without changing shipped progression.
func newReputationCalendarServer(t *testing.T, cfg *engine.CityConfig) (*httptest.Server, *session.Manager) {
	t.Helper()
	// Callers mutate config blocks after building the base, so the ladder that
	// unlocks them is derived here, once every block is final. A caller that
	// authors its own tiers (to keep a mechanic locked) is left alone.
	deriveTiers(cfg)
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "city.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	pool := pgtest.Pool(t)
	catalog, err := cityconfig.Open(cityconfig.Options{BuiltinDir: dir, DefaultCityID: "city", Pool: pool})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := session.NewManager(catalog, pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	ts := httptest.NewServer(testHandler(mgr, catalog))
	t.Cleanup(ts.Close)
	return ts, mgr
}

func TestDistrictAndCalendarSnapshotQuery(t *testing.T) {
	cfg := reputationCalendarConfig(t)
	ts, mgr := newReputationCalendarServer(t, cfg)
	token := createSession(t, ts, "district-calendar", 5)
	read := func() reputationCalendarSnapshot {
		var out struct{ Session reputationCalendarSnapshot }
		mustQuery(t, ts, `{ session(id: "district-calendar") { `+reputationCalendarFields+` } }`, nil, &out)
		return out.Session
	}
	initial := read()
	if len(initial.Districts) != 2 || initial.Districts[0].Name != "core" || initial.Districts[1].Name != "service" {
		t.Fatalf("initial districts = %+v", initial.Districts)
	}
	d := initial.Districts[1]
	if d.Name != "service" || d.Outcomes != 0 || math.Abs(d.Rate-0.9) > 1e-9 || math.Abs(d.PayMultiplier-0.94) > 1e-9 || len(d.Customers) != len(cfg.Customers) {
		t.Fatalf("initial district = %+v", d)
	}
	c := initial.Calendar
	if c == nil || c.Day != 0 || c.TimeOfDay != 0 || c.Multiplier != 1 || c.IsPeak || c.NextPeakTick != 5 || len(c.Curve) != 3 || len(c.Curve[1]) != 2 || c.Curve[1][0] != 0.5 || c.Curve[1][1] != 3 {
		t.Fatalf("initial calendar = %+v", c)
	}
	advanceTicks(t, mgr, "district-calendar", 10)
	peak := read()
	if peak.Calendar == nil || peak.Calendar.TimeOfDay != 0.5 || peak.Calendar.Multiplier != 3 || !peak.Calendar.IsPeak || peak.Calendar.NextPeakTick != 25 {
		t.Fatalf("peak calendar = %+v", peak.Calendar)
	}
	if len(peak.OpenOrders) == 0 {
		t.Fatal("no order to decline")
	}
	for _, o := range peak.OpenOrders {
		if o.District != "service" || math.Abs(o.PayMultiplier-0.94) > 1e-9 {
			t.Fatalf("initial order pay = %+v", o)
		}
	}
	var declined struct{ DeclineOrder reputationCalendarSnapshot }
	mustQuery(t, ts, `mutation($order: ID!, $token: String) {
		declineOrder(id: "district-calendar", orderId: $order, ownerToken: $token) { `+reputationCalendarFields+` }
	}`, map[string]any{"order": peak.OpenOrders[0].ID, "token": token}, &declined)
	if len(declined.DeclineOrder.Districts) != 2 {
		t.Fatalf("declined districts = %+v", declined.DeclineOrder.Districts)
	}
	d = declined.DeclineOrder.Districts[1]
	if d.Outcomes != 1 || d.Rate != 0.5 || math.Abs(d.PayMultiplier-0.7) > 1e-9 || declined.DeclineOrder.Ledger.Reputation != cfg.MaxReputation*0.5 {
		t.Fatalf("declined district = %+v; reputation = %v", d, declined.DeclineOrder.Ledger.Reputation)
	}
	for _, o := range declined.DeclineOrder.OpenOrders {
		if o.District != "service" || math.Abs(o.PayMultiplier-0.7) > 1e-9 {
			t.Fatalf("updated order pay = %+v", o)
		}
	}
}

func TestDistrictCalendarSnapshotOwnsCurve(t *testing.T) {
	cfg := reputationCalendarConfig(t)
	deriveTiers(cfg)
	city, err := engine.CityFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 5)
	if err != nil {
		t.Fatal(err)
	}
	snap := session.BuildSnapshot(w)
	if snap.Calendar == nil || len(snap.Calendar.Curve) != 3 || len(snap.Districts) != 2 {
		t.Fatalf("snapshot calendar = %+v; districts = %+v", snap.Calendar, snap.Districts)
	}
	snap.Calendar.Curve[0][1] = 99
	if got := w.DemandMultiplier(); got != 1 {
		t.Fatalf("snapshot mutated world demand multiplier: %v", got)
	}
}

func TestCalendarSnapshotNullWhenAbsentOrLocked(t *testing.T) {
	for _, mode := range []string{"absent", "locked"} {
		t.Run(mode, func(t *testing.T) {
			cfg := reputationCalendarConfig(t)
			if mode == "absent" {
				cfg.Calendar = nil
			} else {
				cfg.Tiers = []engine.TierConfig{{ID: "start", Title: "Start"}}
			}
			ts, _ := newReputationCalendarServer(t, cfg)
			createSession(t, ts, "calendar-off", 5)
			var out struct{ Session reputationCalendarSnapshot }
			mustQuery(t, ts, `{ session(id: "calendar-off") { `+reputationCalendarFields+` } }`, nil, &out)
			if out.Session.Calendar != nil {
				t.Fatalf("%s calendar = %+v", mode, out.Session.Calendar)
			}
			if mode == "locked" {
				for _, d := range out.Session.Districts {
					if d.PayMultiplier != 1 {
						t.Fatalf("locked district pay = %+v", d)
					}
				}
			}
		})
	}
}
