package main

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func perfectPolicyPilot(t *testing.T) *pilot {
	t.Helper()
	city, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	// Derive special rules from the loaded, complete standard rule, matching
	// the engine's specializedKindConfig fixture rather than partial configs.
	for name, class := range cfg.CarClasses {
		class.LaneAccess = true
		cfg.CarClasses[name] = class
	}
	batch := cfg.OrderKinds[engine.KindStandard]
	batch.Mechanic, batch.DropsMin, batch.DropsMax = engine.MechBatch, 2, 2
	cfg.OrderKinds[engine.KindBatch] = batch
	cold := cfg.OrderKinds[engine.KindStandard]
	cold.Mechanic, cold.MaxCargoTicks = engine.MechColdChain, 20
	cfg.OrderKinds[engine.KindCold] = cold
	cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.City = &engine.City{
		Width: 6, Height: 1,
		Grid:      [][]engine.CellType{{engine.DepotTile, engine.KitchenTile, engine.LaneTile, engine.HouseTile, engine.HouseTile, engine.RoadTile}},
		Hidden:    [][]bool{make([]bool, 6)},
		Depots:    []engine.Depot{{ID: "depot", Pos: P{X: 0, Y: 0}, ChargeSlots: 10}},
		Kitchens:  []engine.Kitchen{{ID: "kitchen", Pos: P{X: 1, Y: 0}}},
		Customers: []engine.Customer{{ID: "a", Pos: P{X: 3, Y: 0}}, {ID: "b", Pos: P{X: 4, Y: 0}}},
		Charging:  engine.ChargingConfig{DepotRate: 10},
	}
	w.Cars = w.Cars[:1]
	car := w.Cars[0]
	car.Pos, car.Battery = P{}, 100
	car.Class.Capacity, car.Class.MaxBattery, car.Class.StepCost = 20, 100, 1
	car.Class.LaneAccess = true
	pl := newPilot(w, cfg, false)
	pl.sync()
	return pl
}

func TestPerfectDistanceCacheIncludesClassAccess(t *testing.T) {
	pl := perfectPolicyPilot(t)
	class := pl.drivers[0].car.Class
	goal := P{X: 4, Y: 0}
	allowed := pl.dm(goal, class)
	class.LaneAccess = false
	denied := pl.dm(goal, class)
	if allowed == denied {
		t.Fatal("different lane access reused the same distance map")
	}
	if allowed.steps[0] != 4 || denied.steps[0] != -1 {
		t.Fatalf("lane distances = %d, %d; want 4, unreachable", allowed.steps[0], denied.steps[0])
	}
	class.LaneAccess = true
	class.RestrictedTerrain = []string{string(engine.HouseTile)}
	if got := pl.dm(goal, class).steps[0]; got != -1 {
		t.Fatalf("restricted destination distance = %d, want unreachable", got)
	}
}

func TestPerfectSearchUsesClassEntryRules(t *testing.T) {
	pl := perfectPolicyPilot(t)
	d := pl.drivers[0]
	d.car.Class.LaneAccess = false
	if route := pl.search(d, P{X: 4, Y: 0}, 100, true, nil); route != nil {
		t.Fatalf("planned a route across a forbidden lane: %v", route)
	}
}

func TestPerfectPickupWaitHonorsForecastStrikeAndPreparation(t *testing.T) {
	pl := perfectPolicyPilot(t)
	pl.shocks = []engine.Disruption{
		{Kind: engine.DisruptionStrike, KitchenID: "kitchen", StartTick: 5, EndTick: 12},
		{Kind: engine.DisruptionStrike, KitchenID: "kitchen", StartTick: 10, EndTick: 18},
	}
	o := &engine.Order{ID: "scheduled", KitchenID: "kitchen", CustomerID: "a", Kind: engine.KindScheduled, ReadyTick: 6, DeadlineTick: 19, DeadlineQuoted: true, Quantity: 1, State: engine.OrderPending}
	pl.w.Orders = []*engine.Order{o}
	if got := pl.pickupReady(o, 2); got != 18 {
		t.Fatalf("pickup ready = %d, want 18", got)
	}
	base := []stop{{kind: skPickup, pos: P{X: 1}, order: o.ID}, {kind: skDropoff, pos: P{X: 3}, order: o.ID}}
	if _, _, _, ok := pl.tourOK(pl.drivers[0].car, base, nil); ok {
		t.Fatal("accepted a scheduled promise whose strike-delayed pickup misses its fixed deadline")
	}
}

func TestPerfectColdTourIsDirectAndSpoilBounded(t *testing.T) {
	pl := perfectPolicyPilot(t)
	cold := &engine.Order{ID: "cold", KitchenID: "kitchen", CustomerID: "a", Kind: engine.KindCold, Quantity: 1, DeadlineTick: 100}
	other := &engine.Order{ID: "other", KitchenID: "kitchen", CustomerID: "b", Quantity: 1, DeadlineTick: 100}
	pl.w.Orders = []*engine.Order{cold, other}
	base := []stop{{kind: skPickup, pos: P{X: 1}, order: cold.ID}, {kind: skPickup, pos: P{X: 1}, order: other.ID}, {kind: skDropoff, pos: P{X: 3}, order: cold.ID}, {kind: skDropoff, pos: P{X: 4}, order: other.ID}}
	if _, _, _, ok := pl.tourOK(pl.drivers[0].car, base, nil); ok {
		t.Fatal("accepted another pickup during cold cargo")
	}
	coldRule := pl.cfg.OrderKinds[engine.KindCold]
	coldRule.MaxCargoTicks = 1
	pl.cfg.OrderKinds[engine.KindCold] = coldRule
	base = []stop{base[0], base[2]}
	if _, _, _, ok := pl.tourOK(pl.drivers[0].car, base, nil); ok {
		t.Fatal("accepted a direct delivery beyond the cold cargo timer")
	}
}

func TestPerfectCommitsEveryBatchMemberToOneCar(t *testing.T) {
	pl := perfectPolicyPilot(t)
	a := &engine.Order{ID: "batch_a", BatchID: "batch", KitchenID: "kitchen", CustomerID: "a", Kind: engine.KindBatch, Quantity: 2, DeadlineTick: 100, DeadlineQuoted: true, State: engine.OrderPending}
	b := &engine.Order{ID: "batch_b", BatchID: "batch", KitchenID: "kitchen", CustomerID: "b", Kind: engine.KindBatch, Quantity: 3, DeadlineTick: 100, DeadlineQuoted: true, State: engine.OrderPending}
	a.Reward, b.Reward = 10000, 10000
	pl.w.Orders = []*engine.Order{a, b}
	if !pl.tryAssign(a) {
		t.Fatal("feasible batch was not assigned")
	}
	if a.AssignedCar == "" || a.AssignedCar != b.AssignedCar {
		t.Fatal("batch was not assigned atomically to one car")
	}
	stops := map[string]int{}
	for _, s := range pl.byCar[a.AssignedCar].base {
		stops[s.order]++
	}
	if stops[a.ID] != 2 || stops[b.ID] != 2 {
		t.Fatalf("committed member stops = %v, want both pickups and dropoffs", stops)
	}
}

func TestPerfectReservesOneAndHalfMonthsAndContractLiability(t *testing.T) {
	pl := &pilot{w: &engine.World{}, tune: defaultTuning(), economy: &engine.EconomyStatus{MonthlyCostEstimate: 200}}
	pl.w.Contracts = []engine.Contract{{ContractOffer: engine.ContractOffer{Penalty: 70}}}
	if got := pl.reserveCash(100); got != 520 {
		t.Fatalf("reserve = %d, want 1.5*(200+100)+70 = 520", got)
	}
}

func TestPerfectChargingDelayIncludesOverlappingOutages(t *testing.T) {
	pl := &pilot{shocks: []engine.Disruption{
		{Kind: engine.DisruptionOutage, StartTick: 5, EndTick: 12, Tiles: []P{{}}},
		{Kind: engine.DisruptionOutage, StartTick: 10, EndTick: 20, Tiles: []P{{}}},
	}}
	if got := pl.chargeDelay(P{}, 2, 4); got != 18 {
		t.Fatalf("outage wait = %d, want 18", got)
	}
	if got := pl.chargeDelay(P{}, 2, 0); got != 0 {
		t.Fatalf("no-charge delay = %d, want 0", got)
	}
}

func TestPerfectDeclinesUncarryableBatchTogether(t *testing.T) {
	pl := perfectPolicyPilot(t)
	pl.w.Ledger.Money = 0
	a := &engine.Order{ID: "huge_a", BatchID: "huge", KitchenID: "kitchen", CustomerID: "a", Kind: engine.KindBatch, Quantity: 100000, DeadlineTick: 100, State: engine.OrderPending}
	b := &engine.Order{ID: "huge_b", BatchID: "huge", KitchenID: "kitchen", CustomerID: "b", Kind: engine.KindBatch, Quantity: 100000, DeadlineTick: 100, State: engine.OrderPending}
	pl.w.Orders = []*engine.Order{a, b}
	pl.declinePending()
	if a.State != engine.OrderDeclined || b.State != engine.OrderDeclined {
		t.Fatalf("infeasible batch states = %s, %s; want both declined", a.State, b.State)
	}
}

func TestPerfectPurchaseKeepsProjectedRunway(t *testing.T) {
	pl := perfectPolicyPilot(t)
	pl.economy = &engine.EconomyStatus{MonthlyCostEstimate: 200}
	class := pl.w.CarClassCatalog()[0]
	extra, ok := pl.w.NewCarMonthlyCost(class.Class)
	if !ok {
		t.Fatal("catalogue class has no monthly quote")
	}
	pl.w.Ledger.Money = class.Price + pl.reserveCash(extra) - 1
	if pl.affordCar(class.Class, class.Price) {
		t.Fatal("purchase would consume the operating reserve")
	}
	pl.w.Ledger.Money++
	if !pl.affordCar(class.Class, class.Price) {
		t.Fatal("purchase exactly preserving runway was refused")
	}
}

func TestPerfectPrioritizesExpressAndVIPPromises(t *testing.T) {
	pl := &pilot{}
	normal := &engine.Order{DeadlineTick: 40}
	express := &engine.Order{Kind: engine.KindExpress, DeadlineTick: 50}
	vip := &engine.Order{Kind: engine.KindVIP, DeadlineTick: 50}
	if pl.orderPriority(express) >= pl.orderPriority(normal) || pl.orderPriority(vip) >= pl.orderPriority(normal) {
		t.Fatal("express/VIP promises did not receive planning priority")
	}
}
