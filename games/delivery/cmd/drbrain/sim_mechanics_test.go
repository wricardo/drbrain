package main

import (
	"encoding/json"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func simPolicyWorld(t *testing.T, configure func(*engine.CityConfig)) *engine.World {
	t.Helper()
	_, cfg, err := engine.CityFromFile(fixtureCity(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Calendar = nil
	cfg.StartMoney = 0
	cfg.TicksPerMonth = 120
	// Drop the shipped ladder: these fixtures reconfigure the city and derive a
	// tier 0 that unlocks what they author. A test that wants a locked mechanic
	// supplies its own ladder through configure.
	cfg.Tiers = nil
	for name, class := range cfg.CarClasses {
		class.MaxBattery = 1000
		cfg.CarClasses[name] = class
	}
	if configure != nil {
		configure(cfg)
	}
	if len(cfg.Tiers) == 0 {
		cfg.Tiers = []engine.TierConfig{engine.FreeStartTier(cfg)}
	}
	city, err := engine.NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func simPolicyOrder(t *testing.T, w *engine.World) *engine.Order {
	t.Helper()
	kitchen := w.City.Kitchens[0]
	customer, distance := "", 0
	for _, candidate := range w.City.Customers {
		if d := w.RouteDistance(kitchen.Pos, candidate.Pos); d > distance {
			customer, distance = candidate.ID, d
		}
	}
	if distance <= 1 {
		t.Fatal("fixture requires a visible customer more than one step from pickup")
	}
	return &engine.Order{
		ID: "policy", KitchenID: kitchen.ID, CustomerID: customer,
		Quantity: 1, State: engine.OrderPending, Reward: 1000,
		DeadlineTick: 1000, DeadlineQuoted: true,
	}
}

func simPolicyEconomy(cfg *engine.CityConfig) {
	cfg.Economy = &engine.EconomyConfig{
		ParkedWageShare: 1, ResaleShare: .7, ResaleFloor: .2,
		ResaleLifeFactor: 2, BillingDayTicks: 10,
	}
	for name, class := range cfg.CarClasses {
		class.WagePerDay, class.MaintenancePerDay, class.AgingSteps = 1, 1, 1000
		cfg.CarClasses[name] = class
	}
}

func TestSimDeclinesImpossibleDeadlineAndColdChain(t *testing.T) {
	for _, cold := range []bool{false, true} {
		name := "deadline"
		if cold {
			name = "cold"
		}
		t.Run(name, func(t *testing.T) {
			w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
				if cold {
					cfg.OrderKinds[engine.KindCold] = engine.OrderKindConfig{
						Mechanic: engine.MechColdChain, Weight: engine.Curve{Base: 1, Min: 1, Max: 1},
						MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1, MaxCargoTicks: 1,
					}
				}
			})
			o := simPolicyOrder(t, w)
			if cold {
				o.Kind = engine.KindCold
			} else {
				o.DeadlineTick = 1
			}
			w.Orders = []*engine.Order{o}
			botStep(w)
			if o.State != engine.OrderDeclined {
				t.Fatalf("impossible order state = %s, want declined", o.State)
			}
		})
	}
}

func TestSimDeclinesNegativeOperatingMargin(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		simPolicyEconomy(cfg)
		for name, class := range cfg.CarClasses {
			class.WagePerDay = 1000
			cfg.CarClasses[name] = class
		}
	})
	o := simPolicyOrder(t, w)
	o.Reward = 1
	w.Orders = []*engine.Order{o}
	botStep(w)
	if o.State != engine.OrderDeclined {
		t.Fatalf("loss-making order state = %s, want declined", o.State)
	}
}

func TestSimReservesNewFleetOperatingCosts(t *testing.T) {
	w := simPolicyWorld(t, simPolicyEconomy)
	var upgrade engine.CarClassInfo
	for _, class := range w.CarClassCatalog() {
		if class.Unlocked && class.Capacity > w.Cars[0].Class.Capacity &&
			(upgrade.Capacity == 0 || class.Capacity < upgrade.Capacity) {
			upgrade = class
		}
	}
	if upgrade.Capacity == 0 {
		t.Fatal("fixture requires an unlocked capability upgrade")
	}
	o := simPolicyOrder(t, w)
	o.Quantity = upgrade.Capacity
	w.Orders = []*engine.Order{o}
	additional, ok := w.NewCarMonthlyCost(upgrade.Class)
	if !ok {
		t.Fatal("upgrade has no monthly quote")
	}
	reserve := w.Economy().MonthlyCostEstimate + additional
	w.Ledger.Money = upgrade.Price + reserve - 1
	botSpend(w)
	if len(w.Cars) != 1 {
		t.Fatal("bought a vehicle without its next month's operating reserve")
	}
	w.Ledger.Money++
	botSpend(w)
	if len(w.Cars) != 2 || w.Cars[1].ClassName != upgrade.Class || w.Ledger.Money != reserve {
		t.Fatalf("upgrade/reserve = fleet %d, cash %d; want smallest upgrade and cash %d", len(w.Cars), w.Ledger.Money, reserve)
	}
}

// Tiers need no bot action: the city applies its next tier the moment the
// requirements are met, so the sim inherits progression from Advance alone.
func TestSimProgressesTiersWithoutBuying(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		simPolicyEconomy(cfg)
		cfg.Tiers = []engine.TierConfig{
			{ID: "opening", Title: "Opening", Unlocks: []string{string(engine.MechEconomy)}},
			{ID: "expansion", Title: "Expansion", Requires: engine.TierRequires{MinTick: 5}},
		}
	})
	for w.Tier() == 0 {
		w.AdvanceNoPause()
	}
	if w.Tier() != 1 {
		t.Fatalf("tier = %d, want the expansion tier applied by the clock alone", w.Tier())
	}
}

func TestSimWaitsForRegisteredScheduledPickup(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		cfg.OrderKinds[engine.KindScheduled] = engine.OrderKindConfig{
			Mechanic: engine.MechScheduled, Weight: engine.Curve{Base: 1, Min: 1, Max: 1},
			MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1,
			LeadMin: 10, LeadMax: 10, WindowTicks: 100,
		}
	})
	o := simPolicyOrder(t, w)
	o.Kind, o.ReadyTick = engine.KindScheduled, 50
	w.Orders = []*engine.Order{o}
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	car.Pos = w.City.Kitchens[0].Pos
	arrival := car.Pos
	car.WaitingAt, car.WaitingOrders = &arrival, []string{o.ID}
	if goal, ok := carGoal(w, car); ok {
		t.Fatalf("left registered prep wait for %v before readiness", goal)
	}
}

func TestSimBatchReservesCombinedCapacity(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		cfg.OrderKinds[engine.KindBatch] = engine.OrderKindConfig{
			Mechanic: engine.MechBatch, Weight: engine.Curve{Base: 1, Min: 1, Max: 1},
			MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1,
			DropsMin: 2, DropsMax: 2, BonusShare: .2,
		}
	})
	first := simPolicyOrder(t, w)
	second := *first
	first.ID, second.ID = "batch-a", "batch-b"
	first.Kind, second.Kind = engine.KindBatch, engine.KindBatch
	first.BatchID, second.BatchID = "batch", "batch"
	second.Quantity = w.Cars[0].Class.Capacity
	w.Orders = []*engine.Order{first, &second}
	if nearestFreeCar(w, first) != nil {
		t.Fatal("selected a vehicle which fits one drop but not the entire batch")
	}
}

func TestSimSellsOnlyAfterWholeIdleDay(t *testing.T) {
	w := simPolicyWorld(t, simPolicyEconomy)
	w.Ledger.Money = 10000
	bought, err := w.BuyCar(w.Cars[0].ClassName, w.City.Depots[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Tick = w.BillingDayTicks() - 1
	if simSellIdleCar(w) {
		t.Fatal("sold a vehicle before a whole idle day")
	}
	w.Tick++
	if !simSellIdleCar(w) || len(w.Cars) != 1 || w.Cars[0].ID == bought.ID {
		t.Fatal("did not sell the idle spare while preserving a working vehicle")
	}
}

func TestSimQuotesActualClassEnergy(t *testing.T) {
	w := simPolicyWorld(t, nil)
	car := w.Cars[0]
	car.Class.StepCost = 3
	o := simPolicyOrder(t, w)
	customer, _ := findCustomer(w, o.CustomerID)
	steps, energy, ok := w.RouteQuote(car, car.Pos, customer.Pos)
	if !ok || energy < steps*car.Class.StepCost {
		t.Fatalf("class route quote = %d steps/%d energy, reachable %v", steps, energy, ok)
	}
	car.Battery = steps
	if canCompleteRoute(w, car, customer.Pos) {
		t.Fatal("used tile distance as battery cost for a high-drain class")
	}
}

func TestSimDoesNotMutateFinishedRun(t *testing.T) {
	w := simPolicyWorld(t, nil)
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	botStep(w)
	botSpend(w)
	after, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("reactive policy mutated a finished run")
	}
}

func TestSimHonorsLockedDecline(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		cfg.Tiers = []engine.TierConfig{{ID: "opening", Title: "Opening"}}
	})
	o := simPolicyOrder(t, w)
	o.DeadlineTick = 1
	w.Orders = []*engine.Order{o}
	botStep(w)
	if o.State != engine.OrderPending {
		t.Fatalf("locked triage changed impossible order to %s", o.State)
	}
}

func TestSimRespectsClassEntryRestrictions(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		name := cfg.InitialCars[0].Class
		class := cfg.CarClasses[name]
		class.RestrictedTerrain = []string{"road"}
		cfg.CarClasses[name] = class
	})
	car := w.Cars[0]
	o := simPolicyOrder(t, w)
	w.Orders = []*engine.Order{o}
	if nearestFreeCar(w, o) != nil {
		t.Fatal("assigned a road-restricted vehicle through the street network")
	}
	if step := driveStep(w, car); step != "" {
		next, ok := car.Pos.Neighbour(step)
		if !ok {
			t.Fatal("selected an invalid move")
		}
		if _, allowed := w.RouteStepCost(car, next); !allowed {
			t.Fatalf("queued class-forbidden entry at %v", next)
		}
	}
}

func TestSimWaitsForEntireBatchPreparation(t *testing.T) {
	w := simPolicyWorld(t, nil)
	first := simPolicyOrder(t, w)
	second := *first
	car := w.Cars[0]
	first.ID, second.ID = "picked", "preparing"
	first.Kind, second.Kind = engine.KindBatch, engine.KindBatch
	first.BatchID, second.BatchID = "batch", "batch"
	first.State, second.State = engine.OrderPickedUp, engine.OrderAssigned
	first.AssignedCar, second.AssignedCar = car.ID, car.ID
	second.ReadyTick = 50
	w.Orders = []*engine.Order{first, &second}
	car.Cargo = []string{first.ID}
	car.Pos = w.City.Kitchens[0].Pos
	arrival := car.Pos
	car.WaitingAt, car.WaitingOrders = &arrival, []string{second.ID}
	if goal, ok := carGoal(w, car); ok {
		t.Fatalf("left batch preparation early for %v", goal)
	}
}

func TestSimAvoidsAnnouncedAndActiveChargingOutage(t *testing.T) {
	w := simPolicyWorld(t, func(cfg *engine.CityConfig) {
		cfg.Disruptions = &engine.DisruptionsConfig{
			AnnounceLeadTicks: 8, WindowTicks: 100,
			Outage: &engine.OutageDisruptionConfig{
				DisruptionKindConfig: engine.DisruptionKindConfig{
					Weight: 1, DurationMin: 10, DurationMax: 10,
				},
			},
		}
		cfg.Pressure.Curves.DisruptionRate = engine.Curve{Base: 1, Min: 1, Max: 1}
	})
	var outage engine.Disruption
	for tick := int64(0); tick < 300; tick++ {
		w.Tick = tick
		forecast := w.Forecast()
		if len(forecast) > 0 {
			outage = forecast[0]
			break
		}
	}
	if outage.Kind != engine.DisruptionOutage || len(outage.Tiles) == 0 {
		t.Fatal("fixture did not announce a charging outage")
	}
	target := outage.Tiles[0]
	car := w.Cars[0]
	car.Pos = target
	for _, tick := range []int64{outage.StartTick - 1, outage.StartTick} {
		w.Tick = tick
		if !simOutageBefore(w, target, outage.StartTick) {
			t.Fatal("ignored an outage announced before the charging arrival")
		}
		if stop := bestChargeStop(w, car); stop != nil && *stop == target {
			t.Fatalf("selected disabled/imminently disabled charger at tick %d", tick)
		}
	}
}
