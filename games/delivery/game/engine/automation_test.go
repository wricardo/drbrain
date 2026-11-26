package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func automationWorld(t *testing.T) *World {
	t.Helper()
	w := orderWorld(t)
	w.automationCfg = &AutomationConfig{
		RoutePlannerPrice: 75, RoutePlannerPerDay: 3,
		RechargeTo: 0.9, ChargeMargin: 1,
	}
	w.recordCash(CashGrant, 1000, nil, "", "automation test capital")
	if err := w.BuyLicense(LicenseRoutePlanner); err != nil {
		t.Fatalf("buy route planner: %v", err)
	}
	return w
}

func automationOrder(id, customer string, deadline int64) *Order {
	return &Order{
		ID: id, Item: "pizza", KitchenID: "k1", CustomerID: customer,
		Quantity: 1, DeadlineTick: deadline, Reward: 50, State: OrderPending,
	}
}

func assignAutomationOrder(t *testing.T, w *World, order *Order) {
	t.Helper()
	w.Orders = append(w.Orders, order)
	if err := w.AssignOrder(order.ID, w.Cars[0].ID); err != nil {
		t.Fatalf("assign %s: %v", order.ID, err)
	}
}

func hasAutopilotStuck(w *World) bool {
	for _, event := range w.Events {
		if event.Type == EventAutopilotStuck {
			return true
		}
	}
	return false
}

func TestRoutePlannerLicenceAndGuards(t *testing.T) {
	w := orderWorld(t)
	car := w.Cars[0]
	if err := w.BuyLicense(LicenseRoutePlanner); !errors.Is(err, ErrLocked) {
		t.Fatalf("unconfigured licence = %v, want locked", err)
	}
	w.automationCfg = &AutomationConfig{RoutePlannerPrice: 75, RechargeTo: 0.9, ChargeMargin: 1}
	for name, command := range map[string]func() error{
		"drive":  func() error { return w.DriveTo(car.ID, Position{3, 1}) },
		"enable": func() error { return w.SetAutoRun(car.ID, true) },
		"cancel": func() error { return w.CancelDrive(car.ID) },
	} {
		if err := command(); !errors.Is(err, ErrLocked) {
			t.Fatalf("%s without licence = %v, want locked", name, err)
		}
	}
	w.Ledger.Money = 0
	if err := w.BuyLicense(LicenseRoutePlanner); err == nil || w.Licenses[string(LicenseRoutePlanner)] {
		t.Fatal("unaffordable licence was granted")
	}
	w.recordCash(CashGrant, 100, nil, "", "test capital")
	before := w.Ledger.Money
	if err := w.BuyLicense(LicenseRoutePlanner); err != nil {
		t.Fatal(err)
	}
	if w.Ledger.Money != before-75 {
		t.Fatalf("licence balance = %d, want %d", w.Ledger.Money, before-75)
	}
	cash := w.Ledger.Cash[len(w.Ledger.Cash)-1]
	if cash.Kind != CashLicense || cash.Amount != -75 {
		t.Fatalf("licence cash = %+v", cash)
	}
	if err := w.BuyLicense(LicenseRoutePlanner); err == nil || w.Ledger.Money != before-75 {
		t.Fatal("duplicate purchase succeeded or spent money")
	}
	if err := w.BuyLicense(LicenseDispatcher); !errors.Is(err, ErrLocked) {
		t.Fatalf("dispatcher = %v, want locked", err)
	}
	if err := w.BuyLicense(License("unknown")); err == nil {
		t.Fatal("unknown licence accepted")
	}
	if err := w.DriveTo("missing", Position{3, 1}); !errors.Is(err, ErrNoCar) {
		t.Fatalf("missing car = %v", err)
	}
	if err := w.DriveTo(car.ID, Position{-1, 1}); err == nil {
		t.Fatal("off-grid destination accepted")
	}
	w.tiers = []TierConfig{{ID: "locked"}}
	w.unlocked = make(map[Mechanic]bool)
	if err := w.DriveTo(car.ID, Position{3, 1}); !errors.Is(err, ErrLocked) {
		t.Fatalf("tier-locked route planner = %v", err)
	}
	w.unlocked[MechRoutePlanner] = true
	w.EndRun(EndRetired)
	for name, command := range map[string]func() error{
		"buy":    func() error { return w.BuyLicense(LicenseRoutePlanner) },
		"drive":  func() error { return w.DriveTo(car.ID, Position{3, 1}) },
		"enable": func() error { return w.SetAutoRun(car.ID, true) },
		"cancel": func() error { return w.CancelDrive(car.ID) },
	} {
		if err := command(); !errors.Is(err, ErrRunOver) {
			t.Fatalf("%s after retirement = %v", name, err)
		}
	}
}

func TestDriveToAvoidsClosuresAndLeavesClosedOrigin(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 2}
	w.closures = []Closure{{ID: "test", Tiles: []Position{{2, 2}, car.Pos}, StartTick: 0, EndTick: 100}}
	target := Position{3, 2}
	if err := w.DriveTo(car.ID, target); err != nil {
		t.Fatal(err)
	}
	if len(car.PendingMoves()) != 4 {
		t.Fatalf("closure detour = %v, want 4 steps", car.PendingMoves())
	}
	for range 8 {
		w.Advance()
		if car.Pos == (Position{2, 2}) {
			t.Fatal("autopilot entered a closure")
		}
	}
	if car.Pos != target || len(car.Stops) != 0 || car.pendingMoveCount() != 0 {
		t.Fatalf("completed route: pos=%s stops=%v moves=%v", car.Pos, car.Stops, car.PendingMoves())
	}
}

func TestDriveToReplansAfterRejectedStep(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 2}
	target := Position{4, 2}
	if err := w.DriveTo(car.ID, target); err != nil {
		t.Fatal(err)
	}
	w.closures = []Closure{{ID: "late", Tiles: []Position{{2, 2}}, StartTick: 0, EndTick: 100}}
	w.Advance()
	if car.LastReject != RejectClosed || car.Pos != (Position{1, 2}) {
		t.Fatalf("first rejection: pos=%s reason=%s", car.Pos, car.LastReject)
	}
	for range 8 {
		w.Advance()
	}
	if car.Pos != target || hasAutopilotStuck(w) {
		t.Fatalf("replanned route: pos=%s events=%v", car.Pos, w.Events)
	}
}

func TestDriveToStuckClearsGoalsAndEmitsOnce(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	target := Position{3, 3}
	w.closures = []Closure{{ID: "sealed", Tiles: []Position{{2, 3}, {4, 3}, {3, 2}, {3, 4}}, StartTick: 0, EndTick: 100}}
	if err := w.DriveTo(car.ID, target); err != nil {
		t.Fatal(err)
	}
	if len(car.Stops) != 0 || car.pendingMoveCount() != 0 || !hasAutopilotStuck(w) {
		t.Fatalf("stuck state: stops=%v moves=%v events=%v", car.Stops, car.PendingMoves(), w.Events)
	}
	before := len(w.Events)
	for range 3 {
		w.stepAutopilot()
	}
	if len(w.Events) != before {
		t.Fatal("stuck event repeated after the goals were cleared")
	}
}

func TestAutoRunDeliversTwoOrdersByDeadlineWithoutManualMoves(t *testing.T) {
	w := automationWorld(t)
	if err := w.City.SetTerrain(Position{4, 1}, HouseTile); err != nil {
		t.Fatal(err)
	}
	w.City.Customers = append(w.City.Customers, Customer{ID: "c2", Pos: Position{4, 1}, Demands: []string{"pizza"}, OrderIntervalTicks: 1000})
	later := automationOrder("later", "c1", 100)
	earlier := automationOrder("earlier", "c2", 80)
	assignAutomationOrder(t, w, later)
	assignAutomationOrder(t, w, earlier)
	if err := w.SetAutoRun(w.Cars[0].ID, true); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		w.Advance()
		if later.State == OrderDone && earlier.State == OrderDone {
			break
		}
	}
	if earlier.State != OrderDone || later.State != OrderDone || earlier.DeliveredTick >= later.DeliveredTick {
		t.Fatalf("delivery order: earlier=%+v later=%+v", earlier, later)
	}
	if !w.Cars[0].AutoRun {
		t.Fatal("auto-run stopped after completing its work")
	}
}

func TestAutoRunWaitsForPreparation(t *testing.T) {
	w := automationWorld(t)
	w.City.Kitchens[0].PrepTicks = map[string]int{"pizza": 6}
	w.City.Kitchens[0].Slots = 1
	w.City.Kitchens[0].Bays = 1
	order := automationOrder("preparing", "c1", 100)
	order.ReadyTick = 6
	assignAutomationOrder(t, w, order)
	if err := w.SetAutoRun(w.Cars[0].ID, true); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		w.Advance()
		if order.State != OrderAssigned || w.Cars[0].Pos != w.City.Kitchens[0].Pos {
			t.Fatalf("left kitchen or picked up early: tick=%d order=%s pos=%s", w.Tick, order.State, w.Cars[0].Pos)
		}
	}
	for range 15 {
		w.Advance()
	}
	if order.State != OrderDone {
		t.Fatalf("prepared order not delivered: %+v", order)
	}
}

func TestAutoRunRevisitsStationaryPickup(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos = w.City.Kitchens[0].Pos
	order := automationOrder("at-kitchen", "c1", 100)
	assignAutomationOrder(t, w, order)
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		w.Advance()
	}
	if order.State != OrderDone || car.StepsTaken < 4 {
		t.Fatalf("stationary pickup was not visited and delivered: order=%s steps=%d", order.State, car.StepsTaken)
	}
}

func TestAutoRunChargesWithHysteresisThenDelivers(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos = Position{2, 2}
	car.Battery = 2
	order := automationOrder("low-battery", "c1", 100)
	assignAutomationOrder(t, w, order)
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if !car.AutoCharging || len(car.Stops) != 1 || car.Stops[0] != w.City.Depots[0].Pos {
		t.Fatalf("did not choose depot: charging=%v stops=%v", car.AutoCharging, car.Stops)
	}
	visited, departed := false, false
	for range 40 {
		wasAtDepot := car.Pos == w.City.Depots[0].Pos
		before := car.Battery
		w.Advance()
		if car.Pos == w.City.Depots[0].Pos {
			visited = true
		}
		if visited && wasAtDepot && car.Pos != w.City.Depots[0].Pos {
			departed = true
			if before < 18 {
				t.Fatalf("left below recharge threshold: %d", before)
			}
		}
		if order.State == OrderDone {
			break
		}
	}
	if !visited || !departed || order.State != OrderDone || w.Ledger.Tows != 0 {
		t.Fatalf("charge cycle: visited=%v departed=%v order=%s tows=%d", visited, departed, order.State, w.Ledger.Tows)
	}
}

func TestAutoRunCannotTowWhenChargerOutOfRange(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos, car.Battery = Position{5, 5}, 1
	assignAutomationOrder(t, w, automationOrder("stranded", "c1", 100))
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if car.AutoRun || car.AutoCharging || len(car.Stops) != 0 || !hasAutopilotStuck(w) || w.Ledger.Tows != 0 {
		t.Fatalf("unreachable charger: car=%+v tows=%d events=%v", car, w.Ledger.Tows, w.Events)
	}
}

func TestAutomationManualOverrideAndCancel(t *testing.T) {
	for _, command := range []string{"move", "clear", "tow", "cancel", "disable"} {
		t.Run(command, func(t *testing.T) {
			w := automationWorld(t)
			car := w.Cars[0]
			assignAutomationOrder(t, w, automationOrder("override", "c1", 100))
			if err := w.SetAutoRun(car.ID, true); err != nil {
				t.Fatal(err)
			}
			var err error
			switch command {
			case "move":
				err = w.QueueMove(car.ID, South)
			case "clear":
				err = w.ClearMoves(car.ID)
			case "tow":
				err = w.Tow(car.ID)
			case "cancel":
				err = w.CancelDrive(car.ID)
			case "disable":
				err = w.SetAutoRun(car.ID, false)
			}
			if err != nil {
				t.Fatal(err)
			}
			if car.AutoRun || car.AutoCharging || len(car.Stops) != 0 {
				t.Fatalf("%s retained automation: %+v", command, car)
			}
			if command == "move" {
				if got := car.PendingMoves(); len(got) != 1 || got[0] != South {
					t.Fatalf("manual override kept old path: %v", got)
				}
			} else if car.pendingMoveCount() != 0 {
				t.Fatalf("%s retained queued route: %v", command, car.PendingMoves())
			}
		})
	}
	w := automationWorld(t)
	car := w.Cars[0]
	car.QueuedMove, car.MoveQueue = South, []Direction{East}
	cancelAutomation(car)
	if got := car.PendingMoves(); len(got) != 0 {
		t.Fatalf("cancel helper retained manual backlog: %v", got)
	}
}

func TestAutomationDailyCostAndBilling(t *testing.T) {
	w := automationWorld(t)
	w.pressureCfg.Curves.CostMultiplier = Curve{Base: 1.5, Min: 1.5, Max: 1.5}
	if cost := w.AutomationDailyCost(); cost != 5 {
		t.Fatalf("scaled daily cost = %d, want 5", cost)
	}
	w.economyCfg = defaultEconomyConfig()
	w.economyCfg.BillingDayTicks = 4
	w.Tick = 4
	w.billEconomy()
	billed := 0
	for _, entry := range w.Ledger.Cash {
		if entry.Kind == CashAutomation {
			billed -= entry.Amount
		}
	}
	if billed != 5 {
		t.Fatalf("daily automation bill = %d, want 5", billed)
	}
	delete(w.Licenses, string(LicenseRoutePlanner))
	if cost := w.AutomationDailyCost(); cost != 0 {
		t.Fatalf("unlicensed cost = %d", cost)
	}
	w.Licenses[string(LicenseRoutePlanner)] = true
	w.tiers = []TierConfig{{ID: "locked"}}
	w.unlocked = make(map[Mechanic]bool)
	if cost := w.AutomationDailyCost(); cost != 0 {
		t.Fatalf("locked cost = %d", cost)
	}
}

func TestAutoRunColdCargoPrecedesPickups(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	assignAutomationOrder(t, w, automationOrder("pickup", "c1", 80))
	cold := automationOrder("cold", "c1", 100)
	cold.Kind = KindCold
	cold.State, cold.AssignedCar = OrderPickedUp, car.ID
	w.Orders = append(w.Orders, cold)
	car.addCargo(cold.ID, cold.Boxes())
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if len(car.Stops) != 1 || car.Stops[0] != w.City.Customers[0].Pos {
		t.Fatalf("cold cargo did not take precedence: %v", car.Stops)
	}
}

func TestAutomationSaveRoundTripAndDeterminism(t *testing.T) {
	run := func() *World {
		w := automationWorld(t)
		assignAutomationOrder(t, w, automationOrder("deterministic", "c1", 100))
		if err := w.SetAutoRun(w.Cars[0].ID, true); err != nil {
			t.Fatal(err)
		}
		for range 12 {
			w.Advance()
		}
		return w
	}
	first, second := run(), run()
	a, err := json.Marshal(first.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(second.ExportState())
	if err != nil || !bytes.Equal(a, b) {
		t.Fatalf("automation diverged: err=%v\n%s\n%s", err, a, b)
	}
	w := automationWorld(t)
	car := w.Cars[0]
	car.AutoRun, car.AutoCharging = true, true
	car.Stops = []Position{{2, 1}, {2, 3}}
	saved := w.ExportState()
	car.Stops[0] = Position{5, 5}
	w.Licenses[string(LicenseRoutePlanner)] = false
	if saved.Cars[0].Stops[0] != (Position{2, 1}) || !saved.Licenses[string(LicenseRoutePlanner)] {
		t.Fatal("export aliases automation state")
	}
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var decoded SavedState
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	restored := automationWorld(t)
	if err := restored.ImportState(decoded); err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(restored.ExportState())
	if err != nil || !bytes.Equal(encoded, reencoded) {
		t.Fatalf("automation save round trip changed: err=%v\n%s\n%s", err, encoded, reencoded)
	}
	decoded.Cars[0].Stops[0] = Position{4, 4}
	decoded.Licenses[string(LicenseRoutePlanner)] = false
	if restored.Cars[0].Stops[0] != (Position{2, 1}) || !restored.Licenses[string(LicenseRoutePlanner)] {
		t.Fatal("import aliases automation state")
	}
}

func TestDriveToCapsQueueAndContinuesLongRoute(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	if err := w.City.growGrid(80, 7); err != nil {
		t.Fatal(err)
	}
	for x := 6; x < 79; x++ {
		pos := Position{x, 1}
		if err := w.City.SetTerrain(pos, RoadTile); err != nil {
			t.Fatal(err)
		}
		w.City.RevealTile(pos)
	}
	car.Class.MaxBattery, car.Battery = 200, 200
	target := Position{78, 1}
	if err := w.DriveTo(car.ID, target); err != nil {
		t.Fatal(err)
	}
	if car.pendingMoveCount() != MaxQueuedMoves {
		t.Fatalf("long-route queue = %d, want %d", car.pendingMoveCount(), MaxQueuedMoves)
	}
	for range 85 {
		w.Advance()
		if car.pendingMoveCount() > MaxQueuedMoves {
			t.Fatal("replanning overflowed the queue")
		}
	}
	if car.Pos != target || len(car.Stops) != 0 {
		t.Fatalf("long route did not finish: pos=%s stops=%v", car.Pos, car.Stops)
	}
}

func TestAutoRunIdleReturnDepot(t *testing.T) {
	w := automationWorld(t)
	w.automationCfg.IdleReturnDepot = true
	car := w.Cars[0]
	car.Pos = Position{3, 2}
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		w.Advance()
	}
	if car.Pos != w.City.Depots[0].Pos || !car.AutoRun || car.pendingMoveCount() != 0 {
		t.Fatalf("idle return: pos=%s auto=%v moves=%v", car.Pos, car.AutoRun, car.PendingMoves())
	}
}

func TestAutopilotWaitsForTrafficAndResumes(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos = Position{1, 2}
	blocker, err := NewCar("car_2", "Traffic", "scooter", Position{2, 2}, w.carClasses)
	if err != nil {
		t.Fatal(err)
	}
	w.Cars = append(w.Cars, blocker)
	if err := w.DriveTo(car.ID, Position{3, 2}); err != nil {
		t.Fatal(err)
	}
	w.Advance()
	if car.LastReject != RejectOccupied || car.Pos != (Position{1, 2}) {
		t.Fatalf("traffic block: pos=%s rejection=%s", car.Pos, car.LastReject)
	}
	if err := w.QueueMove(blocker.ID, North); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		w.Advance()
	}
	if car.Pos != (Position{3, 2}) || hasAutopilotStuck(w) {
		t.Fatalf("traffic never cleared: pos=%s events=%v", car.Pos, w.Events)
	}
}

func TestAutopilotDiscardsUnlicensedSavedRoute(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	if err := w.DriveTo(car.ID, Position{4, 1}); err != nil {
		t.Fatal(err)
	}
	delete(w.Licenses, string(LicenseRoutePlanner))
	start := car.Pos
	w.Advance()
	if car.Pos != start || len(car.Stops) != 0 || car.pendingMoveCount() != 0 {
		t.Fatalf("unlicensed route ran: pos=%s stops=%v moves=%v", car.Pos, car.Stops, car.PendingMoves())
	}
	if err := w.QueueMove(car.ID, South); err != nil {
		t.Fatal(err)
	}
	w.Advance()
	if car.Pos == start {
		t.Fatal("licence gate also cancelled manual movement")
	}
}

func TestAutomationRestoredRouteMatchesUninterrupted(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos, car.Battery = Position{2, 2}, 2
	order := automationOrder("resume-charging", "c1", 100)
	assignAutomationOrder(t, w, order)
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if !car.AutoRun || !car.AutoCharging || len(car.Stops) == 0 {
		t.Fatalf("expected a resumable charging route: %+v", car)
	}
	encoded, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(encoded, &saved); err != nil {
		t.Fatal(err)
	}
	restored := automationWorld(t)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	reencoded, err := json.Marshal(restored.ExportState())
	if err != nil || !bytes.Equal(encoded, reencoded) {
		t.Fatalf("charging route round trip changed: err=%v\n%s\n%s", err, encoded, reencoded)
	}
	for range 35 {
		w.Advance()
		restored.Advance()
	}
	if order.State != OrderDone {
		t.Fatalf("uninterrupted route failed: %s", order.State)
	}
	uninterruptedState, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	restoredState, err := json.Marshal(restored.ExportState())
	if err != nil || !bytes.Equal(uninterruptedState, restoredState) {
		t.Fatalf("resumed automation diverged: err=%v\n%s\n%s", err, uninterruptedState, restoredState)
	}
}
