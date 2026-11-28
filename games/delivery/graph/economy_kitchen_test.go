package graph

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
)

func TestEconomyKitchenSnapshotAPI(t *testing.T) {
	cfg := reputationCalendarConfig(t)
	cfg.Calendar = nil
	cfg.StartMoney = 10000
	cfg.Economy = &engine.EconomyConfig{ParkedWageShare: 1, ResaleShare: 0.5, ResaleFloor: 0.1, ResaleLifeFactor: 2, BillingDayTicks: 20}
	cfg.Pressure.Curves.CostMultiplier = engine.Curve{Base: 1, Min: 1, Max: 1}
	for id, c := range cfg.CarClasses {
		c.WagePerDay, c.MaintenancePerDay, c.AgingSteps = 10, 4, 100
		cfg.CarClasses[id] = c
	}
	for i := range cfg.Kitchens {
		k := &cfg.Kitchens[i]
		k.Slots, k.Bays = 2, 2
		k.PrepTicks = make(map[string]int, len(k.Menu))
		for _, item := range k.Menu {
			k.PrepTicks[item] = 80
		}
	}
	ts, mgr := newReputationCalendarServer(t, cfg)
	createSession(t, ts, "cost-prep", 3)
	var out struct {
		Session struct {
			Economy *struct {
				DailyCostEstimate, MonthlyCostEstimate, NextBillingTick int
				RunwayMonths                                            float64
				CarCosts                                                []struct {
					CarID                                              string
					WagePerDay, MaintenancePerDay, Odometer, SaleValue int
				}
			}
			City struct {
				Kitchens []struct{ QueueLength, Slots *int }
				Depots   []struct{ QueueLength, Slots *int }
			}
			OpenOrders []struct{ CreatedTick, ReadyTick int }
			Ledger     struct {
				OperationsPaid int
				CashEntries    []struct {
					Kind, Category string
					Amount         int
				}
			}
		}
	}
	fields := `economy { dailyCostEstimate monthlyCostEstimate nextBillingTick runwayMonths carCosts { carId wagePerDay maintenancePerDay odometer saleValue } }
		city { kitchens { queueLength slots } depots { queueLength slots } }
		openOrders { createdTick readyTick }
		ledger { operationsPaid cashEntries { kind category amount } }`
	mustQuery(t, ts, `query { session(id: "cost-prep") { `+fields+` } }`, nil, &out)
	e := out.Session.Economy
	if e == nil || len(e.CarCosts) == 0 || e.DailyCostEstimate != 10*len(e.CarCosts) || e.MonthlyCostEstimate != e.DailyCostEstimate*cfg.TicksPerMonth/20 || e.NextBillingTick != 20 || e.RunwayMonths <= 0 {
		t.Fatalf("unexpected initial economy: %+v", e)
	}
	for _, k := range out.Session.City.Kitchens {
		if k.QueueLength == nil || k.Slots == nil || *k.Slots != 2 {
			t.Fatalf("kitchen feedback = %+v", k)
		}
	}
	for _, d := range out.Session.City.Depots {
		if d.QueueLength != nil || d.Slots != nil {
			t.Fatalf("depot has kitchen feedback: %+v", d)
		}
	}
	advanceTicks(t, mgr, "cost-prep", 20)
	mustQuery(t, ts, `query { session(id: "cost-prep") { `+fields+` } }`, nil, &out)
	if out.Session.Ledger.OperationsPaid != 0 {
		t.Fatal("daily bill landed before processing its boundary tick")
	}
	advanceTicks(t, mgr, "cost-prep", 1)
	mustQuery(t, ts, `query { session(id: "cost-prep") { `+fields+` } }`, nil, &out)
	if len(out.Session.OpenOrders) == 0 {
		t.Fatal("expected spawned orders")
	}
	for _, o := range out.Session.OpenOrders {
		if o.ReadyTick < o.CreatedTick+80 {
			t.Fatalf("preparation missing from order: %+v", o)
		}
	}
	wages := 0
	for _, row := range out.Session.Ledger.CashEntries {
		if row.Kind == "WAGE" {
			if row.Category != "OPERATIONS" || row.Amount != -10 {
				t.Fatalf("wage row = %+v", row)
			}
			wages++
		}
	}
	if wages != len(e.CarCosts) || out.Session.Ledger.OperationsPaid != 10*wages {
		t.Fatalf("wages=%d ledger=%+v", wages, out.Session.Ledger)
	}
}

func TestRemovedRunningCostSchemaFieldsRejected(t *testing.T) {
	ts := newTestServer(t)
	for _, q := range []string{
		`query { session(id: "unused") { ledger { upkeepPaid } } }`,
		`query { session(id: "unused") { ledger { upkeepDue } } }`,
		`query { session(id: "unused") { ledger { cashEntries(category: UPKEEP) { amount } } } }`,
	} {
		if got := query(t, ts, q, nil); len(got.Errors) == 0 {
			t.Fatalf("removed contract accepted: %s", q)
		}
	}
}

func TestEconomySnapshotAbsentAndMileageSaleQuote(t *testing.T) {
	cfg := reputationCalendarConfig(t)
	cfg.Economy = nil
	deriveTiers(cfg)
	city, err := engine.CityFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 5)
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshotFrom(session.BuildSnapshot(w)).Economy; got != nil {
		t.Fatalf("disabled economy = %+v", got)
	}
	cfg.Economy = &engine.EconomyConfig{ParkedWageShare: 1, ResaleShare: 0.5, ResaleFloor: 0.1, ResaleLifeFactor: 2, BillingDayTicks: 20}
	for id, c := range cfg.CarClasses {
		c.WagePerDay, c.MaintenancePerDay, c.AgingSteps = 10, 4, 100
		cfg.CarClasses[id] = c
	}
	// Economy was absent for the first build; re-derive so the ladder unlocks it.
	cfg.Tiers = nil
	deriveTiers(cfg)
	city, err = engine.CityFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err = engine.NewWorldSeeded(city, cfg, 5)
	if err != nil {
		t.Fatal(err)
	}
	car := w.Cars[0]
	car.PurchasePrice, car.StepsTaken = 1000, 100
	got := snapshotFrom(session.BuildSnapshot(w))
	if got.Cars[0].ResaleValue != 250 || got.Economy.CarCosts[0].SaleValue != 250 || got.Economy.CarCosts[0].Odometer != 100 {
		t.Fatalf("mileage quote: car=%+v economy=%+v", got.Cars[0], got.Economy.CarCosts[0])
	}
}
