package graph

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
)

func creditAutomationConfig(t *testing.T) *engine.CityConfig {
	t.Helper()
	cfg := reputationCalendarConfig(t)
	cfg.Calendar, cfg.Economy = nil, nil
	cfg.StartMoney = 0
	cfg.Credit = &engine.CreditConfig{CreditBase: 100, CreditPerTier: 25, InterestRate: 0.1}
	cfg.Automation = &engine.AutomationConfig{RoutePlannerPrice: 100, RoutePlannerPerDay: 0, RechargeTo: 0.9, ChargeMargin: 2}
	return cfg
}

func TestCreditPurchaseInterestBankruptcyAPI(t *testing.T) {
	cfg := creditAutomationConfig(t)
	ts, mgr := newReputationCalendarServer(t, cfg)
	token := createSession(t, ts, "credit-end", 2)
	fields := `mode tick runOver endReason score finalScore creditLimit interestDueEstimate bankruptcyRisk licenses
		ledger { money cashEntries { kind category amount } }`
	type snapshot struct {
		Mode, EndReason                               string
		Tick, Score, CreditLimit, InterestDueEstimate int
		RunOver, BankruptcyRisk                       bool
		FinalScore                                    *int
		Licenses                                      []string
		Ledger                                        struct {
			Money       int
			CashEntries []struct {
				Kind, Category string
				Amount         int
			}
		}
	}
	var bought struct{ BuyLicense snapshot }
	mustQuery(t, ts, `mutation($t: String) { buyLicense(id: "credit-end", license: ROUTE_PLANNER, ownerToken: $t) { `+fields+` } }`, map[string]any{"t": token}, &bought)
	b := bought.BuyLicense
	if b.Ledger.Money != -100 || b.CreditLimit != 100 || b.InterestDueEstimate != 10 || !b.BankruptcyRisk || b.RunOver || b.FinalScore != nil || len(b.Licenses) != 1 || b.Licenses[0] != "ROUTE_PLANNER" {
		t.Fatalf("purchase at credit limit = %+v", b)
	}
	res := query(t, ts, `mutation($t: String) { buyCar(id: "credit-end", className: "scooter", ownerToken: $t) { tick } }`, map[string]any{"t": token})
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "CONFLICT" {
		t.Fatalf("purchase beyond credit = %+v", res)
	}
	sess, _ := mgr.Get("credit-end")
	// Skip quiet time without introducing old orders whose expiry would obscure interest.
	sess.Do(func(w *engine.World) { w.Tick = int64(cfg.TicksPerMonth - 1) })
	advanceTicks(t, mgr, "credit-end", 1)
	var read struct{ Session snapshot }
	mustQuery(t, ts, `{ session(id: "credit-end") { `+fields+` } }`, nil, &read)
	if read.Session.RunOver || read.Session.Ledger.Money != -100 {
		t.Fatalf("interest billed before boundary: %+v", read.Session)
	}
	advanceTicks(t, mgr, "credit-end", 1)
	mustQuery(t, ts, `{ session(id: "credit-end") { `+fields+` } }`, nil, &read)
	ended := read.Session
	if !ended.RunOver || ended.EndReason != "bankrupt" || ended.Ledger.Money != -110 || ended.FinalScore == nil || ended.Score != *ended.FinalScore {
		t.Fatalf("bankruptcy result = %+v", ended)
	}
	interestRows := 0
	for _, row := range ended.Ledger.CashEntries {
		if row.Kind == "INTEREST" {
			interestRows++
			if row.Category != "OPERATIONS" || row.Amount != -10 {
				t.Fatalf("interest row = %+v", row)
			}
		}
	}
	if interestRows != 1 {
		t.Fatalf("interest rows = %d", interestRows)
	}
	for name, command := range map[string]string{
		"licence": `buyLicense(id: "credit-end", license: ROUTE_PLANNER, ownerToken: $t)`,
		"goal":    `driveTo(id: "credit-end", carId: "missing", x: 1, y: 1, ownerToken: $t)`,
		"auto":    `setAutoRun(id: "credit-end", carId: "missing", enabled: true, ownerToken: $t)`,
		"cancel":  `cancelDrive(id: "credit-end", carId: "missing", ownerToken: $t)`,
	} {
		res := query(t, ts, `mutation($t: String) { `+command+` { tick } }`, map[string]any{"t": token})
		if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "GAME_OVER" {
			t.Errorf("%s after bankruptcy = %+v", name, res)
		}
	}
}

func TestRelaxedCreditAndRetirementAPI(t *testing.T) {
	cfg := creditAutomationConfig(t)
	cfg.Automation.RoutePlannerPrice = 1000
	ts, mgr := newReputationCalendarServer(t, cfg)
	var created struct{ CreateSession struct{ OwnerToken string } }
	mustQuery(t, ts, `mutation { createSession(id: "credit-relaxed", mode: RELAXED) { ownerToken } }`, nil, &created)
	vars := map[string]any{"t": created.CreateSession.OwnerToken}
	mustQuery(t, ts, `mutation($t: String) { buyLicense(id: "credit-relaxed", license: ROUTE_PLANNER, ownerToken: $t) { tick } }`, vars, nil)
	sess, _ := mgr.Get("credit-relaxed")
	sess.Do(func(w *engine.World) { w.Tick = int64(cfg.TicksPerMonth) })
	advanceTicks(t, mgr, "credit-relaxed", 1)
	var out struct {
		Session struct {
			Mode                       string
			RunOver, BankruptcyRisk    bool
			InterestDueEstimate, Score int
			FinalScore                 *int
			Ledger                     struct{ Money int }
		}
	}
	mustQuery(t, ts, `{ session(id: "credit-relaxed") { mode runOver bankruptcyRisk interestDueEstimate score finalScore ledger { money } } }`, nil, &out)
	if s := out.Session; s.Mode != "RELAXED" || s.RunOver || s.BankruptcyRisk || s.InterestDueEstimate != 0 || s.FinalScore != nil || s.Ledger.Money != -1000 {
		t.Fatalf("relaxed debt = %+v", s)
	}
	var retired struct {
		Retire struct {
			RunOver    bool
			Score      int
			FinalScore *int
		}
	}
	mustQuery(t, ts, `mutation($t: String) { retire(id: "credit-relaxed", ownerToken: $t) { runOver score finalScore } }`, vars, &retired)
	if r := retired.Retire; !r.RunOver || r.FinalScore == nil || *r.FinalScore != r.Score {
		t.Fatalf("retire score = %+v", r)
	}
}

func TestAutomationRoutesOverridesAndOwnershipAPI(t *testing.T) {
	cfg := creditAutomationConfig(t)
	cfg.StartMoney = 10000
	cfg.InitialCars = cfg.InitialCars[:1]
	ts, mgr := newReputationCalendarServer(t, cfg)
	token := createSession(t, ts, "route-api", 4)
	vars := map[string]any{"t": token}
	var initial struct {
		Session struct {
			Licenses []string
			City     struct {
				Rows     []string
				Kitchens []struct{ X, Y int }
			}
			Cars []struct {
				ID      string
				X, Y    int
				Stops   []struct{ X, Y int }
				AutoRun bool
			}
		}
	}
	mustQuery(t, ts, `{ session(id: "route-api") { licenses city { rows kitchens { x y } } cars { id x y stops { x y } autoRun } } }`, nil, &initial)
	if initial.Session.Licenses == nil || len(initial.Session.Licenses) != 0 || initial.Session.Cars[0].Stops == nil {
		t.Fatalf("empty automation lists = %+v", initial)
	}
	car := initial.Session.Cars[0]
	vars["car"] = car.ID
	command := `mutation($t: String, $car: ID!) { setAutoRun(id: "route-api", carId: $car, enabled: true, ownerToken: $t) { tick } }`
	res := query(t, ts, command, vars)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "CONFLICT" {
		t.Fatalf("unlicensed auto-run = %+v", res)
	}
	res = query(t, ts, `mutation { buyLicense(id: "route-api", license: ROUTE_PLANNER) { tick } }`, nil)
	if len(res.Errors) != 1 || res.Errors[0].Extensions["code"] != "FORBIDDEN" {
		t.Fatalf("unowned licence purchase = %+v", res)
	}
	mustQuery(t, ts, `mutation($t: String) { buyLicense(id: "route-api", license: ROUTE_PLANNER, ownerToken: $t) { licenses } }`, map[string]any{"t": token}, nil)
	from := engine.Position{X: car.X, Y: car.Y}
	var target engine.Position
	var path []engine.Direction
	for _, kitchen := range initial.Session.City.Kitchens {
		target = engine.Position{X: kitchen.X, Y: kitchen.Y}
		path = testRoute(initial.Session.City.Rows, from, target)
		if len(path) > 0 {
			break
		}
	}
	if len(path) == 0 {
		t.Fatal("no reachable kitchen for driving test")
	}
	vars["x"], vars["y"] = target.X, target.Y
	var goal struct {
		DriveTo struct {
			Cars []struct {
				ID          string
				X, Y        int
				AutoRun     bool
				Stops       []struct{ X, Y int }
				QueuedMoves []string
			}
		}
	}
	mustQuery(t, ts, `mutation($t: String, $car: ID!, $x: Int!, $y: Int!) { driveTo(id: "route-api", carId: $car, x: $x, y: $y, ownerToken: $t) { cars { id x y autoRun stops { x y } queuedMoves } } }`, vars, &goal)
	g := goal.DriveTo.Cars[0]
	if g.X != from.X || g.Y != from.Y || g.AutoRun || len(g.Stops) != 1 || g.Stops[0].X != target.X || g.Stops[0].Y != target.Y || len(g.QueuedMoves) == 0 {
		t.Fatalf("queued route = %+v", g)
	}
	advanceTicks(t, mgr, "route-api", len(path))
	var arrived struct {
		Session struct{ Cars []struct{ X, Y int } }
	}
	mustQuery(t, ts, `{ session(id: "route-api") { cars { x y } } }`, nil, &arrived)
	if a := arrived.Session.Cars[0]; a.X != target.X || a.Y != target.Y {
		t.Fatalf("route ended at %+v, want %+v", a, target)
	}
	mustQuery(t, ts, command, map[string]any{"t": token, "car": car.ID}, nil)
	var moved struct {
		MoveCar struct {
			AutoRun     bool
			Stops       []struct{ X, Y int }
			QueuedMoves []string
		}
	}
	mustQuery(t, ts, `mutation($t: String, $car: ID!) { moveCar(id: "route-api", carId: $car, direction: NORTH, ownerToken: $t) { autoRun stops { x y } queuedMoves } }`, map[string]any{"t": token, "car": car.ID}, &moved)
	if m := moved.MoveCar; m.AutoRun || len(m.Stops) != 0 || len(m.QueuedMoves) != 1 {
		t.Fatalf("manual override = %+v", m)
	}
	mustQuery(t, ts, command, map[string]any{"t": token, "car": car.ID}, nil)
	var cancelled struct {
		CancelDrive struct {
			Cars []struct {
				AutoRun     bool
				Stops       []struct{ X, Y int }
				QueuedMoves []string
			}
		}
	}
	mustQuery(t, ts, `mutation($t: String, $car: ID!) { cancelDrive(id: "route-api", carId: $car, ownerToken: $t) { cars { autoRun stops { x y } queuedMoves } } }`, map[string]any{"t": token, "car": car.ID}, &cancelled)
	if c := cancelled.CancelDrive.Cars[0]; c.AutoRun || len(c.Stops) != 0 || len(c.QueuedMoves) != 0 {
		t.Fatalf("cancelled drive = %+v", c)
	}
}

func TestOrderKindAndAutomationSnapshotConversions(t *testing.T) {
	for _, kind := range []engine.OrderKind{engine.KindStandard, engine.KindBulk, engine.KindExpress, engine.KindCold, engine.KindScheduled, engine.KindBatch, engine.KindVIP} {
		view := orderFrom(session.OrderView{Kind: string(kind), ReadyTick: 23})
		if !view.Kind.IsValid() || view.ReadyTick != 23 {
			t.Errorf("kind %q conversion = %+v", kind, view)
		}
	}
	if got := orderFrom(session.OrderView{}).Kind; got != model.OrderKindStandard {
		t.Fatalf("legacy kind = %q", got)
	}
	for _, license := range []engine.License{engine.LicenseRoutePlanner, engine.LicenseDispatcher} {
		out := snapshotFrom(session.Snapshot{Licenses: []string{string(license)}})
		if len(out.Licenses) != 1 || !out.Licenses[0].IsValid() || engineLicense(out.Licenses[0]) != license {
			t.Fatalf("licence %q conversion = %v", license, out.Licenses)
		}
	}
	out := snapshotFrom(session.Snapshot{Cars: []session.CarView{{AutoRun: true, Stops: []session.PositionView{{X: 8, Y: 3}}}}})
	if c := out.Cars[0]; !c.AutoRun || len(c.Stops) != 1 || c.Stops[0].X != 8 || c.Stops[0].Y != 3 {
		t.Fatalf("automation conversion = %+v", c)
	}
	for _, kind := range []engine.CashEntryKind{engine.CashAutomation, engine.CashInterest, engine.CashLicense} {
		out := cashEntriesFrom([]session.CashEntryView{{Kind: string(kind), Category: string(kind.Category())}})
		if !out[0].Kind.IsValid() || !out[0].Category.IsValid() {
			t.Errorf("cash conversion = %+v", out[0])
		}
	}
}

func TestAutomationSnapshotOwnsSortedDecisions(t *testing.T) {
	cfg := creditAutomationConfig(t)
	city, err := engine.NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 9)
	if err != nil {
		t.Fatal(err)
	}
	w.Licenses = map[string]bool{"route_planner": true, "dispatcher": true, "unowned": false}
	w.Cars[0].Stops = []engine.Position{{X: 3, Y: 4}}
	w.Cars[0].AutoRun = true
	snap := session.BuildSnapshot(w)
	if len(snap.Licenses) != 2 || snap.Licenses[0] != "dispatcher" || snap.Licenses[1] != "route_planner" {
		t.Fatalf("owned licence order = %v", snap.Licenses)
	}
	w.Cars[0].Stops[0] = engine.Position{X: 8, Y: 9}
	if c := snap.Cars[0]; !c.AutoRun || len(c.Stops) != 1 || c.Stops[0].X != 3 || c.Stops[0].Y != 4 {
		t.Fatalf("snapshot aliases live automation decisions: %+v", c)
	}
}
