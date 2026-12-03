package main

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func oracleRegressionWorld(t *testing.T, battery, prep int) (*oracle, *driver, *engine.Order) {
	t.Helper()
	cfg, err := engine.LoadCityConfig(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Width, cfg.Height = 11, 5
	cfg.Layout = []string{"WWWWWWWWWWW", "WDKRRRRRHRW", "WWWWWWWWWWW", "WWWWWWWWWWW", "WWWWWWWWWWW"}
	cfg.Legend = map[string]string{"W": "water", "D": "depot", "K": "kitchen", "R": "road", "H": "house"}
	cfg.Items = map[string]string{"pizza": "Pizza"}
	cfg.Kitchens = []engine.KitchenConfig{{ID: "k", Pos: P{X: 2, Y: 1}, Menu: []string{"pizza"}, PrepTicks: map[string]int{"pizza": prep}, Slots: 1}}
	if prep == 0 {
		cfg.Kitchens[0].PrepTicks = nil
		cfg.Kitchens[0].Slots = 0
	}
	cfg.Orders.RewardBase = map[string]int{"pizza": cfg.Orders.RewardBase["pizza"]}
	cfg.Customers = []engine.CustomerConfig{{ID: "c", Pos: P{X: 8, Y: 1}, Demands: []string{"pizza"}, OrderIntervalTicks: 10000}}
	cfg.Depots = []engine.DepotConfig{{ID: "d", Pos: P{X: 1, Y: 1}, ChargeSlots: 2}}
	cfg.Chargers, cfg.Districts = nil, nil
	cfg.Economy, cfg.Credit, cfg.Procedural = nil, nil, nil
	cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	cfg.CarClasses = map[string]engine.CarClassConfig{"test": {Capacity: 40, MaxBattery: battery, StepCost: 1}}
	cfg.InitialCars = []engine.InitialCarConfig{{Class: "test", Pos: P{X: 1, Y: 1}}}
	cfg.Orders.ForceFirstOrderAtTick = 10000
	cfg.Orders.MinSpawnGapTicks = 10000
	cfg.Pressure.MaxSpawnsPerTick = 1
	city, err := engine.NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 7)
	if err != nil {
		t.Fatal(err)
	}
	pl := newPilot(w, cfg, false)
	pl.tune.legSlack = 0
	pl.dmCache = map[dmKey]*dmap{}
	pl.sync()
	ox := &oracle{pilot: pl, pending: map[string]engine.Position{}}
	d := pl.drivers[0]
	o := &engine.Order{ID: "regression", Kind: engine.KindStandard, Item: "pizza", KitchenID: "k", CustomerID: "c", Quantity: 1, State: engine.OrderPending, DeadlineTick: 100, ReadyTick: int64(prep), Reward: 50}
	w.Orders = append(w.Orders, o)
	w.Ledger.OrdersSpawned++
	if err := w.AssignOrder(o.ID, d.car.ID); err != nil {
		t.Fatal(err)
	}
	d.base = []stop{{kind: skPickup, pos: city.Kitchens[0].Pos, order: o.ID}, {kind: skDropoff, pos: city.Customers[0].Pos, order: o.ID}}
	return ox, d, o
}

func TestOracleLeavesCappedChargeForRealDropoff(t *testing.T) {
	ox, d, o := oracleRegressionWorld(t, 10, 0)
	for range 4 {
		ox.prune(d)
		ox.teleport(d)
		ox.after(ox.w.Advance())
	}
	if o.State != engine.OrderDone || ox.w.Ledger.Deliveries != 1 {
		t.Fatalf("capped charger stranded work: state %s, deliveries %d", o.State, ox.w.Ledger.Deliveries)
	}
	if o.Paid != o.Reward || len(d.car.Cargo) != 0 {
		t.Fatalf("dropoff bypassed settlement: paid %d, cargo %v", o.Paid, d.car.Cargo)
	}
	if d.car.Battery != 3 {
		t.Fatalf("battery = %d, want 10 minus the seven-tile delivery leg", d.car.Battery)
	}
}

func TestOracleRecoversAfterCappedChargeWithoutLosingSettlement(t *testing.T) {
	ox, d, o := oracleRegressionWorld(t, 10, 0)
	for range 4 {
		ox.prune(d)
		ox.teleport(d)
		ox.after(ox.w.Advance())
	}
	if o.State != engine.OrderDone || ox.canReachCharger(d.car) {
		t.Fatalf("fixture did not finish beyond charging reach: state %s, battery %d", o.State, d.car.Battery)
	}
	before := ox.w.Ledger.Money
	ox.step()
	ox.after(ox.w.Advance())
	if ox.w.Ledger.Tows != 1 || d.car.Pos != ox.w.City.Depots[0].Pos {
		t.Fatalf("unreachable charger stranded the fleet: tows %d, position %v", ox.w.Ledger.Tows, d.car.Pos)
	}
	if ox.w.Ledger.TowFees <= 0 || ox.w.Ledger.Money != before-ox.w.Ledger.TowFees {
		t.Fatalf("recovery bypassed paid towing: before %d, money %d, fees %d", before, ox.w.Ledger.Money, ox.w.Ledger.TowFees)
	}
	if o.Paid != o.Reward || ox.w.Ledger.Deliveries != 1 || len(d.car.Cargo) != 0 {
		t.Fatalf("recovery changed settlement: paid %d, deliveries %d, cargo %v", o.Paid, ox.w.Ledger.Deliveries, d.car.Cargo)
	}
}

func TestOracleKeepsCommittedChargeUntilTarget(t *testing.T) {
	ox, d, _ := oracleRegressionWorld(t, 30, 0)
	d.car.Battery = 2
	d.commit = &stop{kind: skCharge, pos: d.car.Pos, chargeTo: 30}
	for range 2 {
		ox.teleport(d)
		if d.car.Pos != ox.w.City.Depots[0].Pos || d.car.QueuedMove != "" {
			t.Fatal("left a committed charger before reaching its target")
		}
		if d.commit == nil || d.commit.chargeTo != 30 {
			t.Fatalf("replaced committed charge: %+v", d.commit)
		}
		ox.after(ox.w.Advance())
	}
}

func TestOracleWaitsForRealKitchenPreparation(t *testing.T) {
	ox, d, o := oracleRegressionWorld(t, 40, 6)
	ox.teleport(d)
	ox.after(ox.w.Advance())
	if o.State != engine.OrderAssigned || d.car.WaitingAt == nil {
		t.Fatalf("missing real kitchen arrival: state %s, waiting %v", o.State, d.car.WaitingAt)
	}
	battery, steps := d.car.Battery, d.car.StepsTaken
	for ox.w.Tick <= o.ReadyTick {
		ox.teleport(d)
		ox.after(ox.w.Advance())
		if d.car.Battery != battery || d.car.StepsTaken != steps {
			t.Fatal("preparing pickup repeatedly left and re-entered the kitchen")
		}
	}
	if o.State != engine.OrderPickedUp || len(d.car.Cargo) != 1 {
		t.Fatalf("waiting pickup did not use the engine: state %s, cargo %v", o.State, d.car.Cargo)
	}
}

// A kitchen holds any number of cars, so a second car standing on it must not
// turn the pickup into a refused final step. Before that rule the oracle had to
// slip and retry; now the first arrival collects the order, once, for one
// step's travel.
func TestOracleSecondCarOnKitchenDoesNotBlockPickup(t *testing.T) {
	ox, d, o := oracleRegressionWorld(t, 40, 0)
	blocker, err := engine.NewCar("blocker", "Blocker", "test", ox.w.City.Kitchens[0].Pos, ox.cfg.CarClasses)
	if err != nil {
		t.Fatal(err)
	}
	ox.w.Cars = append(ox.w.Cars, blocker)
	ox.stepOnto(d, ox.w.City.Kitchens[0].Pos)
	ox.after(ox.w.Advance())
	if ox.slips != 0 || o.State != engine.OrderPickedUp || len(d.car.Cargo) != 1 {
		t.Fatalf("shared kitchen blocked pickup: slips %d, state %s, cargo %v", ox.slips, o.State, d.car.Cargo)
	}
	if d.car.Battery != 39 {
		t.Fatalf("pickup double-billed travel: battery %d, want 39", d.car.Battery)
	}
}

func TestOracleReentryPaysDepartureAndClearsQueuedMoves(t *testing.T) {
	ox, d, o := oracleRegressionWorld(t, 40, 0)
	ox.arrive(d, ox.w.City.Kitchens[0].Pos)
	battery := d.car.Battery
	if err := ox.w.QueueMove(d.car.ID, engine.East); err != nil {
		t.Fatal(err)
	}
	if err := ox.w.QueueMove(d.car.ID, engine.East); err != nil {
		t.Fatal(err)
	}
	ox.stepOnto(d, ox.w.City.Kitchens[0].Pos)
	ox.after(ox.w.Advance())
	if o.State != engine.OrderPickedUp || d.car.Battery != battery-2 {
		t.Fatalf("reentry did not pay for both steps: state %s, battery %d, before %d", o.State, d.car.Battery, battery)
	}
	if moves := d.car.PendingMoves(); len(moves) != 0 {
		t.Fatalf("stale manual backlog survived teleport: %v", moves)
	}
}

func TestOracleDoesNotWaiveUnaffordableTravel(t *testing.T) {
	ox, d, _ := oracleRegressionWorld(t, 40, 0)
	d.car.Battery = 2
	pos := d.car.Pos
	ox.arrive(d, ox.w.City.Customers[0].Pos)
	ox.stepOnto(d, ox.w.City.Customers[0].Pos)
	if d.car.Pos != pos || d.car.Battery != 2 || d.car.QueuedMove != "" {
		t.Fatalf("unaffordable leg changed car: position %v, battery %d, move %q", d.car.Pos, d.car.Battery, d.car.QueuedMove)
	}
}
