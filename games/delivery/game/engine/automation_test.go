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
		AutopilotPrice: 40, AutopilotPerDay: 0,
		RechargeTo: 0.9, ChargeMargin: 1,
	}
	grant(w, MechRoutePlanner)
	w.recordCash(CashGrant, 1000, nil, "", "automation test capital")
	if err := w.BuyLicense(LicenseRoutePlanner); err != nil {
		t.Fatalf("buy route planner: %v", err)
	}
	if err := w.BuyLicense(LicenseAutopilot); err != nil {
		t.Fatalf("buy autopilot: %v", err)
	}
	return w
}

// The autopilot builds on drive-to: auto-run needs its own licence and the
// route planner that moves the car, while drive-to needs only the planner.
func TestLicencesGateTheirOwnCapabilities(t *testing.T) {
	target := Position{4, 1}

	w := automationWorld(t)
	delete(w.Licenses, string(LicenseAutopilot))
	if err := w.DriveTo(w.Cars[0].ID, target); err != nil {
		t.Fatalf("drive-to with only the route planner: %v", err)
	}
	if err := w.SetAutoRun(w.Cars[0].ID, true); !errors.Is(err, ErrLocked) {
		t.Fatalf("auto-run without the autopilot = %v, want ErrLocked", err)
	}
	assignAutomationOrder(t, w, automationOrder("o1", "c1", 100))
	if w.Cars[0].AutoRun {
		t.Fatal("assignment enabled auto-run without the autopilot")
	}
	start := w.Cars[0].Pos
	w.Advance()
	if w.Cars[0].Pos == start {
		t.Fatal("destination did not run with the route planner alone")
	}

	// Auto-run without its prerequisite is sold nothing: the dependency is
	// enforced at purchase, so a save can only own it this way by being old.
	w = automationWorld(t)
	delete(w.Licenses, string(LicenseRoutePlanner))
	if err := w.SetAutoRun(w.Cars[0].ID, true); !errors.Is(err, ErrLocked) {
		t.Fatalf("auto-run without the route planner = %v, want ErrLocked", err)
	}
	assignAutomationOrder(t, w, automationOrder("o1", "c1", 100))
	if w.Cars[0].AutoRun {
		t.Fatal("assignment enabled auto-run without the route planner")
	}
}

// The autopilot is the larger half of automation, so it cannot be bought
// before the route planner it drives by.
func TestAutopilotLicenceRequiresTheRoutePlanner(t *testing.T) {
	w := orderWorld(t)
	w.automationCfg = &AutomationConfig{
		RoutePlannerPrice: 75, RoutePlannerPerDay: 3,
		AutopilotPrice: 40, AutopilotPerDay: 0,
		RechargeTo: 0.9, ChargeMargin: 1,
	}
	grant(w, MechRoutePlanner)
	w.recordCash(CashGrant, 1000, nil, "", "automation test capital")

	if err := w.BuyLicense(LicenseAutopilot); err == nil || w.Licenses[string(LicenseAutopilot)] {
		t.Fatalf("autopilot bought before the route planner: %v", err)
	}
	if err := w.BuyLicense(LicenseRoutePlanner); err != nil {
		t.Fatalf("buy route planner: %v", err)
	}
	if err := w.BuyLicense(LicenseAutopilot); err != nil {
		t.Fatalf("buy autopilot after the route planner: %v", err)
	}
}

// A save that owns auto-run without the route planner keeps both capabilities:
// the planner is granted rather than the autopilot revoked.
func TestOldSaveWithAutopilotAloneKeepsIt(t *testing.T) {
	w := automationWorld(t)
	saved := w.ExportState()
	saved.Licenses = map[string]bool{"autopilot": true}
	restored := automationWorld(t)
	restored.Licenses = nil
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if !restored.Licenses["autopilot"] || !restored.Licenses["route_planner"] {
		t.Fatalf("licences after import = %v, want both", restored.Licenses)
	}
}

// A save written before the split sold auto-run inside the route planner; the
// owner keeps what they paid for.
func TestOldSaveOwnerKeepsAutoRunAsAutopilot(t *testing.T) {
	w := automationWorld(t)
	saved := w.ExportState()
	saved.Version = 10
	saved.Licenses = map[string]bool{"route_planner": true}
	restored := automationWorld(t)
	restored.Licenses = nil
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if !restored.Licenses["autopilot"] {
		t.Fatalf("licences after import = %v", restored.Licenses)
	}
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

// countAutopilotStuck counts the feed rows, so a test can prove one report per
// episode rather than one per retry.
func countAutopilotStuck(w *World) int {
	n := 0
	for _, event := range w.Events {
		if event.Type == EventAutopilotStuck {
			n++
		}
	}
	return n
}

func TestRoutePlannerLicenceAndGuards(t *testing.T) {
	w := orderWorld(t)
	car := w.Cars[0]
	if err := w.BuyLicense(LicenseRoutePlanner); !errors.Is(err, ErrLocked) {
		t.Fatalf("unconfigured licence = %v, want locked", err)
	}
	w.automationCfg = &AutomationConfig{RoutePlannerPrice: 75, RechargeTo: 0.9, ChargeMargin: 1}
	grant(w, MechRoutePlanner)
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
	if err := w.BuyLicense(License("dispatcher")); err == nil {
		t.Fatal("retired dispatcher licence still sold")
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
	grant(w, MechKitchenPrep)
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

func TestAutoRunTowsWhenChargerOutOfRange(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	car.Pos, car.Battery = Position{5, 5}, 1
	assignAutomationOrder(t, w, automationOrder("stranded", "c1", 100))
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	// Nothing is reachable, so the car cannot recover by driving: it is brought
	// in instead of being left parked, and auto-run keeps its instruction.
	if !car.AutoRun || !hasAutopilotStuck(w) || w.Ledger.Tows != 1 {
		t.Fatalf("unreachable charger: car=%+v tows=%d events=%v", car, w.Ledger.Tows, w.Events)
	}
	if car.Pos != (Position{1, 1}) {
		t.Fatalf("towed car at %v, want the depot", car.Pos)
	}
}

// TestChargeReserveScalesWithClass pins that charge_margin is counted in steps:
// a flat unit margin is one van step, which is how vans planned themselves dry.
func TestChargeReserveScalesWithClass(t *testing.T) {
	w := automationWorld(t)
	w.automationCfg.ChargeMargin = 3
	for _, tc := range []struct{ step, want int }{{1, 3}, {2, 6}, {3, 9}, {0, 3}} {
		if got := w.chargeReserve(CarClassConfig{StepCost: tc.step}); got != tc.want {
			t.Errorf("chargeReserve(step %d) = %d, want %d", tc.step, got, tc.want)
		}
	}
}

// TestUnreachableWorkIsReleased pins the recovery path: work this car cannot
// route at all goes back to the pool so another vehicle can serve it, and the car
// keeps auto-run instead of sitting wedged on an impossible order.
func TestUnreachableWorkIsReleased(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	w.City.HideRect(2, 1, 2, 1) // the only kitchen, now unexplored and unwalkable
	order := automationOrder("unreachable", "c1", 100)
	assignAutomationOrder(t, w, order)
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	w.stepAutopilot()
	if !car.AutoRun {
		t.Fatal("auto-run was switched off by an unreachable order")
	}
	if order.AssignedCar != "" || order.State != OrderPending {
		t.Fatalf("unreachable order not released: car=%q state=%s", order.AssignedCar, order.State)
	}
	if !hasAutopilotStuck(w) {
		t.Fatal("no autopilot-waiting event for unreachable work")
	}
}

// TestTowKeepsAutoRun pins that a rescue moves the car, not the instruction.
func TestTowKeepsAutoRun(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	assignAutomationOrder(t, w, automationOrder("towed", "c1", 100))
	if err := w.SetAutoRun(car.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := w.Tow(car.ID); err != nil {
		t.Fatal(err)
	}
	if !car.AutoRun || car.AutoCharging || len(car.Stops) != 0 || car.pendingMoveCount() != 0 {
		t.Fatalf("tow dropped the auto-run instruction: %+v", car)
	}
}

func TestAutomationManualOverrideAndCancel(t *testing.T) {
	// A tow is a rescue, not an override: it keeps the instruction (see
	// TestTowKeepsAutoRun), so only real overrides belong in this list.
	for _, command := range []string{"move", "clear", "cancel", "disable"} {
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
	grant(w, MechEconomy)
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

// A save written before the dispatcher was retired still names its licence.
// Licences are a free-form map, so importing must drop names this build no
// longer sells; otherwise the unknown entry reaches the GraphQL enum and the
// snapshot cannot be serialized at all.
func TestImportStateDropsRetiredLicences(t *testing.T) {
	w := automationWorld(t)
	saved := w.ExportState()
	saved.Licenses = map[string]bool{"route_planner": true, "dispatcher": true}
	restored := automationWorld(t)
	restored.Licenses = nil
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if !restored.Licenses["route_planner"] {
		t.Error("owned route planner was dropped")
	}
	if restored.Licenses["dispatcher"] {
		t.Fatalf("retired licence survived import: %v", restored.Licenses)
	}
	// The daily fee follows the surviving licence, not the dropped one.
	if got := restored.AutomationDailyCost(); got != 3 {
		t.Errorf("automation daily cost = %d, want 3", got)
	}
}

// Assignment is the whole instruction: with the licence owned it must also turn
// auto-run on, so a caller does not have to pair assignOrder with setAutoRun.
func TestAssignOrderEnablesAutoRunWhenLicensed(t *testing.T) {
	w := automationWorld(t)
	car := w.Cars[0]
	if car.AutoRun {
		t.Fatal("car started in auto-run")
	}
	order := automationOrder("implicit", "c1", 100)
	assignAutomationOrder(t, w, order)
	if !car.AutoRun {
		t.Fatal("assigning did not enable auto-run")
	}
	if len(car.Stops) == 0 && car.pendingMoveCount() == 0 {
		t.Fatalf("no plan was made for the assigned order: %+v", car)
	}
	// A second assignment must not interrupt the drive already in progress.
	queued := car.pendingMoveCount()
	second := automationOrder("implicit2", "c1", 140)
	assignAutomationOrder(t, w, second)
	if queued > 0 && car.pendingMoveCount() == 0 {
		t.Fatal("assigning a second order cleared the in-flight plan")
	}
}

// Without the licence the engine must behave exactly as it did before:
// assignment succeeds, and the car stays manual.
func TestAssignOrderLeavesUnlicensedCarManual(t *testing.T) {
	w := orderWorld(t)
	order := automationOrder("manual", "c1", 100)
	assignAutomationOrder(t, w, order)
	if w.Cars[0].AutoRun {
		t.Fatal("auto-run enabled without the route-planner licence")
	}
	if err := w.AssignOrder(order.ID, w.Cars[0].ID); err != nil {
		t.Fatalf("re-assigning unlicensed: %v", err)
	}
	if w.Cars[0].AutoRun {
		t.Fatal("auto-run enabled on re-assign without the licence")
	}
}
