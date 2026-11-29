package engine

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func disruptionTestConfig(kind DisruptionKind) *CityConfig {
	common := DisruptionKindConfig{Weight: 1, DurationMin: 12, DurationMax: 12}
	disruptions := &DisruptionsConfig{AnnounceLeadTicks: 8, WindowTicks: 100}
	switch kind {
	case DisruptionClosure:
		disruptions.Closure = &ClosureDisruptionConfig{DisruptionKindConfig: common, SegmentTiles: 1}
	case DisruptionStorm:
		disruptions.Storm = &StormDisruptionConfig{DisruptionKindConfig: common, StormStepAdd: 3, StormDrainMult: 1.5, WholeMap: true}
	case DisruptionOutage:
		disruptions.Outage = &OutageDisruptionConfig{DisruptionKindConfig: common}
	case DisruptionFestival:
		disruptions.Festival = &FestivalDisruptionConfig{DisruptionKindConfig: common, FestivalMult: 3, FestivalExpressAdd: 100}
	case DisruptionStrike:
		disruptions.Strike = &StrikeDisruptionConfig{DisruptionKindConfig: common}
	}
	cfg := completeConfig(&CityConfig{
		Name: "disruptions", Width: 7, Height: 7, TickMS: 100,
		Layout: []string{"WWWWWWW", "WDKRRKW", "WRRRRRW", "WRHRRHW", "WRRRRRW", "WRGGRRW", "WWWWWWW"},
		Legend: map[string]string{"W": "water", "D": "depot", "K": "kitchen", "R": "road", "H": "house", "G": "ground"},
		Items:  map[string]string{"pizza": "Pizza"},
		Depots: []DepotConfig{{ID: "d1", Pos: Position{1, 1}, ChargeSlots: 2}},
		Kitchens: []KitchenConfig{
			{ID: "k1", Name: "West", Pos: Position{2, 1}, Menu: []string{"pizza"}, PrepTicks: map[string]int{"pizza": 6}, Slots: 2, Bays: 2},
			{ID: "k2", Name: "East", Pos: Position{5, 1}, Menu: []string{"pizza"}, PrepTicks: map[string]int{"pizza": 6}, Slots: 2, Bays: 2},
		},
		Customers: []CustomerConfig{
			{ID: "c1", Name: "West", Pos: Position{2, 3}, Demands: []string{"pizza"}, OrderIntervalTicks: 30},
			{ID: "c2", Name: "East", Pos: Position{5, 3}, Demands: []string{"pizza"}, OrderIntervalTicks: 30},
		},
		Districts:   map[string]DistrictConfig{"west": {Rects: [][4]int{{1, 1, 3, 5}}}, "east": {Rects: [][4]int{{4, 1, 5, 5}}}},
		CarClasses:  map[string]CarClassConfig{"scooter": {Capacity: 4, MaxBattery: 50, StepCost: 2, Price: 0}},
		InitialCars: []InitialCarConfig{{Class: "scooter", Name: "S1", Pos: Position{1, 1}}},
		Orders:      OrdersConfig{RewardBase: map[string]int{"pizza": 50}},
		Disruptions: disruptions,
	})
	cfg.Pressure.Curves.DisruptionRate = Curve{Base: 1, Min: 1, Max: 1}
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 3, Min: 3, Max: 3}
	return cfg
}

func disruptionTestWorld(t *testing.T, cfg *CityConfig) *World {
	t.Helper()
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorldSeeded(city, cfg, 17)
	if err != nil {
		t.Fatal(err)
	}
	return w
}
func installTestDisruption(w *World, d Disruption, tick int64) {
	w.Tick = tick
	w.disruptions = []Disruption{d}
	w.disruptionWindow = tick / int64(w.disruptionsCfg.WindowTicks)
	w.disruptionCacheValid = true
	w.disruptionBuildCount, w.disruptionTierCount = len(w.Builds), len(w.TierLog)
	w.closures = nil
	if d.Kind == DisruptionClosure {
		w.closures = []Closure{{ID: d.ID, Tiles: d.Tiles, StartTick: d.StartTick, EndTick: d.EndTick}}
	}
	w.invalidateRoutes()
}

func TestDisruptionForecastAndLifecycle(t *testing.T) {
	for _, kind := range disruptionKinds {
		t.Run(string(kind), func(t *testing.T) {
			cfg := disruptionTestConfig(kind)
			w := disruptionTestWorld(t, cfg)
			events := w.rawDisruptionWindow(0)
			if len(events) != 1 {
				t.Fatalf("events = %v, want one", events)
			}
			d := events[0]
			if d.StartTick-d.AnnounceTick != int64(cfg.Disruptions.AnnounceLeadTicks) {
				t.Fatal("forecast has wrong lead")
			}
			installTestDisruption(w, d, d.AnnounceTick-1)
			if len(w.Forecast()) != 0 || len(w.ActiveDisruptions()) != 0 {
				t.Fatal("unannounced disruption exposed")
			}
			installTestDisruption(w, d, d.AnnounceTick)
			if len(w.Forecast()) != 1 || len(w.ActiveDisruptions()) != 0 {
				t.Fatal("forecast missing at lead boundary")
			}
			w.stepDisruptions()
			installTestDisruption(w, d, d.StartTick)
			if len(w.Forecast()) != 0 || len(w.ActiveDisruptions()) != 1 {
				t.Fatal("effect missing at start boundary")
			}
			w.stepDisruptions()
			installTestDisruption(w, d, d.EndTick)
			if len(w.Forecast()) != 0 || len(w.ActiveDisruptions()) != 0 {
				t.Fatal("effect survived end boundary")
			}
			w.stepDisruptions()
			var types []string
			for _, event := range w.Events {
				types = append(types, event.Type)
			}
			want := []string{EventDisruptionAnnounced, EventDisruptionStarted, EventDisruptionEnded}
			if !reflect.DeepEqual(types, want) {
				t.Fatalf("events = %v, want %v", types, want)
			}
		})
	}
}

func TestDisruptionStormMovementAndEnd(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionStorm))
	d := Disruption{ID: "storm", Kind: DisruptionStorm, StartTick: 5, EndTick: 10}
	car := w.Cars[0]
	ground := Position{2, 5}
	installTestDisruption(w, d, 5)
	if got := w.disruptionMoveCost(ground, car.Class); got != 9 {
		t.Fatalf("ground drain = %d, want 9", got)
	}
	if got := w.disruptionMoveCost(Position{2, 2}, car.Class); got != 3 {
		t.Fatalf("road drain = %d, want 3", got)
	}
	car.Pos, car.Battery = Position{2, 4}, 8
	car.QueuedMove = South
	if _, ok := w.planMove(car); ok {
		t.Fatal("movement ignored storm battery cost")
	}
	car.Battery, car.QueuedMove = 20, South
	plan, ok := w.planMove(car)
	if !ok || plan.cost != 9 {
		t.Fatalf("storm movement = %+v, %v", plan, ok)
	}
	installTestDisruption(w, d, 10)
	if got := w.disruptionMoveCost(ground, car.Class); got != 3 {
		t.Fatalf("storm cost survived end: %d", got)
	}
	// District storms leave other districts unchanged.
	d.District = "east"
	installTestDisruption(w, d, 5)
	if got := w.disruptionMoveCost(ground, car.Class); got != 3 {
		t.Fatal("storm crossed district boundary")
	}
}

func TestDisruptionOutageChargingAndEnd(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionOutage))
	d := Disruption{ID: "outage", Kind: DisruptionOutage, District: "west", StartTick: 5, EndTick: 10}
	car := w.Cars[0]
	car.Battery = 0
	installTestDisruption(w, d, 5)
	if w.chargeRate(car.Pos) != 0 {
		t.Fatal("outage did not disable depot charging")
	}
	w.chargeCar(car, map[Position]int{})
	if car.Battery != 0 || car.ChargeDue != 0 {
		t.Fatal("outage charged a car or billed absent energy")
	}
	if w.ChargingOutageAt(Position{5, 2}) {
		t.Fatal("outage crossed district boundary")
	}
	installTestDisruption(w, d, 10)
	w.chargeCar(car, map[Position]int{})
	if car.Battery <= 0 {
		t.Fatal("charging did not resume after outage")
	}
}

func TestDisruptionFestivalDemandAndExpressEnd(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionFestival)
	cfg.OrderKinds[KindExpress] = OrderKindConfig{Mechanic: MechExpress, Weight: Curve{Base: 0, Max: 1}, MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1}
	w := disruptionTestWorld(t, cfg)
	grant(w, MechExpress)
	d := Disruption{ID: "festival", Kind: DisruptionFestival, District: "west", StartTick: 5, EndTick: 10}
	baseTarget := w.targetActive()
	installTestDisruption(w, d, 5)
	if w.targetActive() != 2*baseTarget {
		t.Fatalf("festival target = %d, want %d", w.targetActive(), 2*baseTarget)
	}
	west, east := w.City.Customers[0], w.City.Customers[1]
	w.advanceCooldown(west, "pizza")
	w.advanceCooldown(east, "pizza")
	westDelay, eastDelay := w.spawn.NextEligibleTick[west.ID]-w.Tick, w.spawn.NextEligibleTick[east.ID]-w.Tick
	if math.Abs(float64(westDelay)*3-float64(eastDelay)) > 2 {
		t.Fatalf("cooldowns west/east = %d/%d", westDelay, eastDelay)
	}
	westPicks := 0
	for i := range 1000 {
		w.Seed = uint64(i)
		if w.pickFestivalCustomer(w.City.Customers, "test-festival") == 0 {
			westPicks++
		}
	}
	if westPicks < 700 || westPicks > 800 {
		t.Fatalf("weighted customer picks = %d/1000", westPicks)
	}
	foundExpress := false
	for i := range 30 {
		w.Seed = uint64(i)
		kind, _, ok := w.rollOrderKind(west)
		if ok && kind == KindExpress {
			foundExpress = true
		}
		other, _, _ := w.rollOrderKind(east)
		if other == KindExpress {
			t.Fatal("festival added express weight outside its district")
		}
	}
	if !foundExpress {
		t.Fatal("festival never added express orders")
	}
	installTestDisruption(w, d, 10)
	if w.targetActive() != baseTarget || w.festivalExpressAdd(west.Pos) != 0 {
		t.Fatal("festival effects survived end")
	}
	for range 10 {
		kind, _, _ := w.rollOrderKind(west)
		if kind == KindExpress {
			t.Fatal("express bonus survived festival end")
		}
	}
}

func TestDisruptionStrikeRoutingPickupsAndEnd(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionStrike))
	d := Disruption{ID: "strike", Kind: DisruptionStrike, KitchenID: "k1", StartTick: 5, EndTick: 10}
	if !w.spawnOneFor(w.City.Customers[0]) {
		t.Fatal("spawn failed")
	}
	o := w.Orders[0]
	car := w.Cars[0]
	o.State, o.AssignedCar, o.ReadyTick = OrderAssigned, car.ID, 7
	car.Pos = w.City.Kitchens[0].Pos
	installTestDisruption(w, d, 5)
	if k, ok := w.nearestKitchenFor(w.City.Customers[0].Pos, "pizza"); !ok || k.ID != "k2" {
		t.Fatal("spawn routing selected striking kitchen")
	}
	if !w.spawnOneFor(w.City.Customers[0]) || w.Orders[1].KitchenID != "k2" {
		t.Fatal("new order routed to striking kitchen")
	}
	w.stepKitchenStrikes()
	if o.ReadyTick != 8 {
		t.Fatal("strike did not pause preparation")
	}
	o.ReadyTick = 0
	w.resolveTileInteractions(car)
	if o.State != OrderAssigned {
		t.Fatal("strike allowed a pickup")
	}
	installTestDisruption(w, d, 10)
	w.resolveTileInteractions(car)
	if o.State != OrderPickedUp {
		t.Fatal("pickups did not resume after strike")
	}
	if k, ok := w.nearestKitchenFor(w.City.Customers[0].Pos, "pizza"); !ok || k.ID != "k1" {
		t.Fatal("kitchen did not rejoin routing")
	}
}

func TestDisruptionClosureSafetyAndRouteInvalidation(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionClosure)
	cfg.Disruptions.Closure.DurationMin, cfg.Disruptions.Closure.DurationMax = 250, 250
	cfg.Pressure.Curves.DisruptionRate = Curve{Base: 5, Min: 5, Max: 5}
	w := disruptionTestWorld(t, cfg)
	before := w.City.Distances(w.City.Depots[0].Pos)
	seen := 0
	var latest Disruption
	for tick := int64(0); tick < 500; tick++ {
		w.Tick = tick
		closed := w.ClosedSet()
		if len(closed) == 0 {
			continue
		}
		seen++
		after := w.City.DistancesAvoiding(w.City.Depots[0].Pos, closed)
		for p := range before {
			if !closed[p] {
				if _, ok := after[p]; !ok {
					t.Fatalf("closures disconnected %v at tick %d", p, tick)
				}
			}
		}
		latest = w.ActiveDisruptions()[0]
		for p := range closed {
			if w.RouteDistance(w.City.Depots[0].Pos, p) >= 0 {
				t.Fatalf("route cache entered closure %v", p)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no closure tested")
	}
	d := latest
	installTestDisruption(w, d, d.StartTick)
	if w.RouteDistance(w.City.Depots[0].Pos, d.Tiles[0]) >= 0 {
		t.Fatal("closure did not invalidate route")
	}
	installTestDisruption(w, d, d.EndTick)
	if w.RouteDistance(w.City.Depots[0].Pos, d.Tiles[0]) < 0 {
		t.Fatal("route remained closed at end")
	}
}

func TestDisruptionRatePressureAndHistoricalWindows(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionStorm)
	cfg.Pressure.AlphaPerMonth = 1
	cfg.Pressure.Curves.DisruptionRate = Curve{Base: 1, PerP: 1, Min: 1, Max: 20}
	w := disruptionTestWorld(t, cfg)
	w.ticksPerMonth = 100
	w.TierLog = []TierApplied{{Index: 0, Tick: 0}}
	if got := len(w.rawDisruptionWindow(0)); got != 1 {
		t.Fatalf("early count = %d", got)
	}
	if got := len(w.rawDisruptionWindow(3)); got != 4 {
		t.Fatalf("late count = %d", got)
	}
	early := w.rawDisruptionWindow(1)
	w.Tick = 199
	w.TierLog = append(w.TierLog, TierApplied{Index: 1, Tick: 150})
	if later := w.rawDisruptionWindow(1); !reflect.DeepEqual(early, later) {
		t.Fatal("later tier reshaped historical pressure window")
	}
	w.Tick = 9999
	if later := w.rawDisruptionWindow(1); !reflect.DeepEqual(early, later) {
		t.Fatal("current tick reshaped historical window")
	}
	// Fractional expected rates must not be truncated into an integer cadence.
	cfg.Pressure.Curves.DisruptionRate = Curve{Base: 0.25, Min: 0.25, Max: 0.25}
	fractional := disruptionTestWorld(t, cfg)
	count := 0
	for window := range int64(1000) {
		count += len(fractional.rawDisruptionWindow(window))
	}
	if count < 210 || count > 290 {
		t.Fatalf("fractional count = %d/1000, want about 250", count)
	}
}

func TestDisruptionTierGateAndImmutableTargets(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionStrike)
	cfg.Tiers = []TierConfig{{ID: "start", Title: "Start"}, {ID: "forecast", Title: "Forecast", Unlocks: []string{string(MechDisruptions)}}}
	w := disruptionTestWorld(t, cfg)
	if len(w.rawDisruptionWindow(0)) != 0 {
		t.Fatal("locked disruptions scheduled")
	}
	w.Tick = 50
	if err := w.applyTier(1, tierApplyOpts{quiet: true}); err != nil {
		t.Fatal(err)
	}
	if len(w.rawDisruptionWindow(0)) != 0 {
		t.Fatal("unlock changed old window")
	}
	if len(w.rawDisruptionWindow(1)) != 1 {
		t.Fatal("unlocked disruptions not scheduled")
	}
	original := w.rawDisruptionWindow(1)
	w.City.Kitchens = append(w.City.Kitchens, Kitchen{ID: "a-new", Pos: Position{4, 4}, Menu: []string{"pizza"}})
	if got := w.rawDisruptionWindow(1); !reflect.DeepEqual(got, original) {
		t.Fatal("later city mutation changed announced target")
	}
	w.disruptionsCfg.Strike.FromTier = 2
	if len(w.rawDisruptionWindow(1)) != 0 {
		t.Fatal("kind bypassed from_tier")
	}
}

func TestDisruptionDeterminismAndLoadRederivation(t *testing.T) {
	for _, kind := range disruptionKinds {
		t.Run(string(kind), func(t *testing.T) {
			cfg := disruptionTestConfig(kind)
			w, other := disruptionTestWorld(t, cfg), disruptionTestWorld(t, cfg)
			for range 180 {
				w.Advance()
				other.Advance()
			}
			data, err := json.Marshal(w.ExportState())
			if err != nil {
				t.Fatal(err)
			}
			otherData, _ := json.Marshal(other.ExportState())
			if !bytes.Equal(data, otherData) {
				t.Fatal("same seed diverged")
			}
			var saved SavedState
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			reloaded := disruptionTestWorld(t, cfg)
			if err := reloaded.ImportState(saved); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(w.Forecast(), reloaded.Forecast()) || !reflect.DeepEqual(w.ActiveDisruptions(), reloaded.ActiveDisruptions()) || !reflect.DeepEqual(w.ClosedSet(), reloaded.ClosedSet()) {
				t.Fatal("derived effects changed after load")
			}
			for range 180 {
				w.Advance()
				reloaded.Advance()
				left, _ := json.Marshal(w.ExportState())
				right, _ := json.Marshal(reloaded.ExportState())
				if !bytes.Equal(left, right) {
					t.Fatalf("reloaded run diverged at tick %d", w.Tick)
				}
			}
		})
	}
}

func TestDisruptionsConfigValidation(t *testing.T) {
	for _, kind := range disruptionKinds {
		cfg := disruptionTestConfig(kind)
		if problems := validateDisruptionsConfig(cfg); len(problems) != 0 {
			t.Fatal(problems)
		}
		settings := cfg.Disruptions.kind(kind)
		settings.Weight, settings.DurationMin, settings.DurationMax, settings.FromTier = math.NaN(), 0, -1, -1
		problems := strings.Join(validateDisruptionsConfig(cfg), ";")
		for _, field := range []string{"weight", "duration_min", "duration_max", "from_tier"} {
			if !strings.Contains(problems, "disruptions."+string(kind)+"."+field) {
				t.Fatalf("missing validation for %s: %s", field, problems)
			}
		}
	}
	cfg := disruptionTestConfig(DisruptionStorm)
	cfg.Disruptions.WindowTicks, cfg.Disruptions.AnnounceLeadTicks = 0, -1
	cfg.Disruptions.Storm.StormStepAdd, cfg.Disruptions.Storm.StormDrainMult = -1, math.Inf(1)
	problems := strings.Join(validateDisruptionsConfig(cfg), ";")
	for _, field := range []string{"window_ticks", "announce_lead_ticks", "storm.storm_step_add", "storm.storm_drain_mult"} {
		if !strings.Contains(problems, "disruptions."+field) {
			t.Fatalf("missing %s validation", field)
		}
	}
	cfg = disruptionTestConfig(DisruptionFestival)
	cfg.Disruptions.Festival.FestivalMult, cfg.Disruptions.Festival.FestivalExpressAdd = 0, -1
	problems = strings.Join(validateDisruptionsConfig(cfg), ";")
	if !strings.Contains(problems, "festival_mult") || !strings.Contains(problems, "festival_express_add") {
		t.Fatal(problems)
	}
}

func TestDisruptionCachedStormEnergyAndCharging(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionStorm)
	w := disruptionTestWorld(t, cfg)
	car := w.Cars[0]
	car.Pos = Position{2, 4}
	d := Disruption{ID: "storm", Kind: DisruptionStorm, District: "west", StartTick: 5, EndTick: 10}
	installTestDisruption(w, d, 5)
	nodes := w.autopilotRoutes(car.Pos, car.Class)
	for _, target := range []Position{{2, 5}, {5, 5}, {5, 1}, car.Pos} {
		node, ok := nodes.get(target)
		if !ok {
			t.Fatalf("unreachable target %v", target)
		}
		want := 0
		at := target
		for at != car.Pos {
			want += w.disruptionMoveCost(at, car.Class)
			step, _ := nodes.step(at)
			at = step.parent
		}
		if node.energy != want {
			t.Fatalf("storm route to %v costs %d, want %d", target, node.energy, want)
		}
	}
	car.Stops = []Position{{5, 5}}
	w.planAutopilot(car, nodes)
	if car.pendingMoveCount() != 4 {
		t.Fatalf("storm changed route length: %d", car.pendingMoveCount())
	}
	installTestDisruption(w, d, 10)
	clearNodes := w.autopilotRoutes(car.Pos, car.Class)
	if clearNodes.stormWorld != nil {
		t.Fatal("no-storm route lost cheap energy aggregate")
	}
	node, _ := clearNodes.get(Position{2, 5})
	if node.energy != 3 {
		t.Fatalf("storm route energy survived end: %d", node.energy)
	}
}

func TestDisruptionCachedOutageChargerSelectionAndEnd(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionOutage))
	east := Position{5, 5}
	if err := w.City.SetTerrain(east, ChargerTile); err != nil {
		t.Fatal(err)
	}
	w.City.Chargers = append(w.City.Chargers, Charger{ID: "east", Pos: east, Rate: 4})
	d := Disruption{ID: "outage", Kind: DisruptionOutage, District: "west", StartTick: 5, EndTick: 10}
	installTestDisruption(w, d, 5)
	chargers := w.NearestChargers(w.Cars[0].Pos, 0)
	if !reflect.DeepEqual(chargers, []Position{east}) {
		t.Fatalf("outage chargers = %v", chargers)
	}
	nodes := w.autopilotRoutes(w.Cars[0].Pos, w.Cars[0].Class)
	if selected, ok := w.nearestAutoCharger(nil, nodes, 100); !ok || selected != east {
		t.Fatalf("automatic charger = %v, %v", selected, ok)
	}
	installTestDisruption(w, d, 10)
	if chargers := w.NearestChargers(w.Cars[0].Pos, 0); len(chargers) != 2 || chargers[0] != w.Cars[0].Pos {
		t.Fatalf("chargers did not recover after outage: %v", chargers)
	}
}

func TestDisruptionClosureImmuneRouteProfile(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionClosure))
	grant(w, MechVehicleAccess)
	d := Disruption{ID: "closure", Kind: DisruptionClosure, Tiles: []Position{{2, 2}}, StartTick: 5, EndTick: 10}
	installTestDisruption(w, d, 5)
	class := w.Cars[0].Class
	class.IgnoresClosures = true
	w.carClasses["immune"] = class
	from, to := Position{1, 2}, Position{2, 2}
	if w.RouteDistance(from, to) >= 0 {
		t.Fatal("class-agnostic promise entered closure")
	}
	table := w.cachedRoutes(from, &class)
	if got := table.steps(to); got != 1 {
		t.Fatalf("closure-immune route = %d, want 1", got)
	}
	if !w.routeCache.hasClosures {
		t.Fatal("route profile did not record active closure")
	}
	installTestDisruption(w, d, 10)
	if w.RouteDistance(from, to) != 1 || w.routeCache.hasClosures {
		t.Fatal("closure cache did not recover at end")
	}
}

func TestDisruptionConfigPresenceAndStrictDecoding(t *testing.T) {
	for _, kind := range disruptionKinds {
		cfg := disruptionTestConfig(kind)
		raw, err := json.Marshal(cfg.Disruptions)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		var knobs map[string]json.RawMessage
		if err := json.Unmarshal(fields[string(kind)], &knobs); err != nil {
			t.Fatal(err)
		}
		for field := range knobs {
			candidate := make(map[string]json.RawMessage, len(knobs))
			for key, value := range knobs {
				if key != field {
					candidate[key] = value
				}
			}
			fields[string(kind)], _ = json.Marshal(candidate)
			doc, _ := json.Marshal(fields)
			var decoded DisruptionsConfig
			if err := json.Unmarshal(doc, &decoded); err != nil {
				t.Fatal(err)
			}
			problems := strings.Join(validateDisruptionsConfig(&CityConfig{Disruptions: &decoded}), ";")
			if !strings.Contains(problems, "disruptions."+string(kind)+"."+field+" is required") {
				t.Fatalf("missing presence check for %s.%s: %s", kind, field, problems)
			}
		}
		var original map[string]json.RawMessage
		if err := json.Unmarshal(raw, &original); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"announce_lead_ticks", "window_ticks"} {
			candidate := make(map[string]json.RawMessage, len(original))
			for key, value := range original {
				if key != field {
					candidate[key] = value
				}
			}
			doc, _ := json.Marshal(candidate)
			var decoded DisruptionsConfig
			if err := json.Unmarshal(doc, &decoded); err != nil {
				t.Fatal(err)
			}
			problems := strings.Join(validateDisruptionsConfig(&CityConfig{Disruptions: &decoded}), ";")
			if !strings.Contains(problems, "disruptions."+field+" is required") {
				t.Fatalf("missing root presence check: %s", field)
			}
		}
		var decoded DisruptionsConfig
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if problems := validateDisruptionsConfig(&CityConfig{Disruptions: &decoded}); len(problems) != 0 {
			t.Fatalf("explicit zeros rejected: %v", problems)
		}
	}
	for _, raw := range []string{
		`{"announce_lead_ticks":0,"window_ticks":10,"typo":1}`,
		`{"announce_lead_ticks":0,"window_ticks":10,"storm":{"weight":1,"typo":1}}`,
	} {
		var cfg DisruptionsConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err == nil {
			t.Fatalf("unknown field accepted: %s", raw)
		}
	}
}

func TestDisruptionHistorySurvivesTierPurchaseAndLoad(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionStorm)
	cfg.Tiers = []TierConfig{
		{ID: "start", Title: "Start", Unlocks: []string{string(MechDisruptions)}},
		{ID: "next", Title: "Next"},
	}
	cfg.Pressure.AlphaPerMonth = 2
	cfg.Pressure.Curves.DisruptionRate = Curve{Base: 1, PerP: 1, Min: 1, Max: 10}
	w := disruptionTestWorld(t, cfg)
	original := w.rawDisruptionWindow(0)
	w.Tick = 50
	if err := w.applyTier(1, tierApplyOpts{quiet: true}); err != nil {
		t.Fatal(err)
	}
	w.Tick = 75
	w.rebuildDisruptions()
	if got := w.rawDisruptionWindow(0); !reflect.DeepEqual(got, original) {
		t.Fatal("purchase rewrote already-announced window")
	}
	data, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"disruptions", "forecast", "closures"} {
		if _, stored := doc[field]; stored {
			t.Fatalf("derived %s was saved", field)
		}
	}
	var saved SavedState
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	loaded := disruptionTestWorld(t, cfg)
	if err := loaded.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if got := loaded.rawDisruptionWindow(0); !reflect.DeepEqual(got, original) {
		t.Fatal("reload used current tier pressure for an old window")
	}
	if !reflect.DeepEqual(w.Forecast(), loaded.Forecast()) || !reflect.DeepEqual(w.ActiveDisruptions(), loaded.ActiveDisruptions()) {
		t.Fatal("reload reshaped cached historical events")
	}
}

func TestDisruptionHistoricalPaidBuildsDoNotMutateBaseline(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionClosure))
	pos := Position{3, 3}
	build := Build{Kind: BuildDepot, Pos: pos, Tick: 50, ID: "d_p1"}
	if err := w.applyBuild(build); err != nil {
		t.Fatal(err)
	}
	w.Builds = append(w.Builds, build)
	before := w.disruptionCityAt(50)
	after := w.disruptionCityAt(51)
	if before == nil || after == nil {
		t.Fatal("historical build replay failed")
	}
	if before.hasEntityAt(pos) {
		t.Fatal("same-tick build leaked into historical snapshot")
	}
	if !after.hasEntityAt(pos) {
		t.Fatal("completed build missing from historical snapshot")
	}
	if w.disruptionBase.hasEntityAt(pos) {
		t.Fatal("replay mutated shared immutable baseline")
	}
	for _, event := range w.rawDisruptionWindow(1) {
		for _, tile := range event.Tiles {
			if tile == pos {
				t.Fatal("new window closed an existing paid depot")
			}
		}
	}
}

func TestDisruptionUnannouncedGeometryTracksBuildsButForecastFreezes(t *testing.T) {
	w := disruptionTestWorld(t, disruptionTestConfig(DisruptionClosure))
	var original Disruption
	for seed := uint64(1); seed < 100; seed++ {
		w.Seed = seed
		events := w.rawDisruptionWindow(0)
		if len(events) == 1 && events[0].AnnounceTick > 2 {
			original = events[0]
			break
		}
	}
	if original.ID == "" {
		t.Fatal("no useful deterministic fixture")
	}
	w.Tick = original.AnnounceTick - 1
	w.rebuildDisruptions()
	first := Build{Kind: BuildDepot, Pos: original.Tiles[0], Tick: w.Tick, ID: "d_p1"}
	if err := w.applyBuild(first); err != nil {
		t.Fatal(err)
	}
	w.Builds = append(w.Builds, first)
	w.ensureDisruptions()
	if w.disruptionBuildCount != 1 {
		t.Fatal("build did not invalidate unannounced geometry")
	}
	var announced Disruption
	for _, d := range w.disruptions {
		if d.ID == original.ID {
			announced = d
			break
		}
	}
	if announced.ID == "" || announced.Tiles[0] == first.Pos {
		t.Fatal("unannounced closure targeted newly built depot")
	}
	if announced.AnnounceTick != original.AnnounceTick || announced.StartTick != original.StartTick || announced.EndTick != original.EndTick {
		t.Fatal("build rerolled timing instead of geometry")
	}
	w.Tick = announced.AnnounceTick + 1
	var nextPos Position
	found := false
	for y := range w.City.Height {
		for x := range w.City.Width {
			p := Position{x, y}
			if w.City.Walkable(p) && !w.City.hasEntityAt(p) && p != announced.Tiles[0] {
				nextPos, found = p, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no second build site")
	}
	second := Build{Kind: BuildDepot, Pos: nextPos, Tick: w.Tick, ID: "d_p2"}
	if err := w.applyBuild(second); err != nil {
		t.Fatal(err)
	}
	w.Builds = append(w.Builds, second)
	w.ensureDisruptions()
	stable := false
	for _, d := range w.disruptions {
		if d.ID == announced.ID {
			stable = reflect.DeepEqual(d, announced)
			break
		}
	}
	if !stable {
		t.Fatal("later build reshaped an announced forecast")
	}
}

func TestDisruptionSnapshotFootprints(t *testing.T) {
	for _, kind := range []DisruptionKind{DisruptionStorm, DisruptionOutage, DisruptionFestival} {
		w := disruptionTestWorld(t, disruptionTestConfig(kind))
		d := Disruption{ID: "area", Kind: kind, District: "west", StartTick: 5, EndTick: 10}
		installTestDisruption(w, d, 5)
		view := w.ActiveDisruptions()
		if len(view) != 1 || len(view[0].Tiles) == 0 {
			t.Fatalf("%s has no map footprint", kind)
		}
		for _, tile := range view[0].Tiles {
			if !disruptionInDistrict(w.City.Districts["west"], tile) {
				t.Fatal("footprint crossed district boundary")
			}
			if kind == DisruptionOutage && !w.City.ChargingAt(tile) {
				t.Fatal("outage footprint includes non-charging tile")
			}
		}
		view[0].Tiles[0] = Position{-1, -1}
		if next := w.ActiveDisruptions(); next[0].Tiles[0].X < 0 {
			t.Fatal("snapshot mutated derived schedule")
		}
	}
}

func TestDisruptionClosuresReserveAuthoredFutureEntitySites(t *testing.T) {
	cfg := disruptionTestConfig(DisruptionClosure)
	pos := Position{3, 3}
	entity, _ := json.Marshal(DepotConfig{ID: "future", Pos: pos, ChargeSlots: 2})
	cfg.Tiers = []TierConfig{
		{ID: "start", Title: "Start", Unlocks: []string{string(MechDisruptions)}},
		{ID: "next", Title: "Next", Effects: []TierEffect{{Type: EffectAddDepot, Entities: []json.RawMessage{entity}}}},
	}
	w := disruptionTestWorld(t, cfg)
	for seed := range 100 {
		w.Seed = uint64(seed)
		for _, d := range w.rawDisruptionWindow(0) {
			for _, tile := range d.Tiles {
				if tile == pos {
					t.Fatal("forecast closure occupies mandatory future entity site")
				}
			}
		}
	}
}

func TestDisruptionConfigExplicitZeroAndFalseKnobs(t *testing.T) {
	const raw = `{"announce_lead_ticks":0,"window_ticks":10,"storm":{"weight":1,"duration_min":1,"duration_max":1,"from_tier":0,"storm_step_add":0,"storm_drain_mult":1,"whole_map":false}}`
	var cfg DisruptionsConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatal(err)
	}
	if problems := validateDisruptionsConfig(&CityConfig{Disruptions: &cfg}); len(problems) != 0 {
		t.Fatalf("explicit zero/false rejected: %v", problems)
	}
}

func TestDisruptionChronologicalCapJSONReload(t *testing.T) {
	for _, cap := range []int{1, 2} {
		cfg := disruptionTestConfig(DisruptionClosure)
		cfg.Disruptions.WindowTicks = 3
		cfg.Disruptions.Closure.DurationMin, cfg.Disruptions.Closure.DurationMax = 20, 20
		cfg.Disruptions.Closure.MaxConcurrent = cap
		w := disruptionTestWorld(t, cfg)
		for tick := range int64(100) {
			w.Tick = tick
			_ = w.ActiveClosures()
		}
		raw, err := json.Marshal(w.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		var saved SavedState
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		loaded := disruptionTestWorld(t, cfg)
		if err := loaded.ImportState(saved); err != nil {
			t.Fatal(err)
		}
		for tick := int64(99); tick < 200; tick++ {
			w.Tick, loaded.Tick = tick, tick
			left, right := w.ActiveClosures(), loaded.ActiveClosures()
			if len(left) > cap || len(right) > cap {
				t.Fatalf("cap %d exceeded at %d", cap, tick)
			}
			if !reflect.DeepEqual(left, right) {
				t.Fatalf("cap %d changed after reload at tick %d", cap, tick)
			}
		}
	}
	cfg := disruptionTestConfig(DisruptionClosure)
	cfg.Disruptions.Closure.MaxConcurrent = -1
	if problems := strings.Join(validateDisruptionsConfig(cfg), ";"); !strings.Contains(problems, "disruptions.closure.max_concurrent") {
		t.Fatal("negative concurrency cap accepted")
	}
}
