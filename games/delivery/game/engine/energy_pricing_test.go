package engine

import (
	"errors"
	"strings"
	"testing"
)

// A depot bills its own price by energy, settles once on fill under the depot's
// name, and never borrows the standalone charger price.
func TestDepotChargingBillsDepotPrice(t *testing.T) {
	w := paidChargerWorld(t, 2, 1, 24)
	w.City.Charging.DepotPricePerTick = 3 // rate 5: $0.60 a unit
	car := w.Cars[0]
	car.Pos = Position{1, 1}

	for range 5 {
		w.Advance()
	}
	if car.Battery != 24 {
		t.Fatalf("battery = %d, want full 24", car.Battery)
	}
	// 4 full ticks at $3 plus a 4-unit tick at ceil(3*4/5) = $3.
	if w.Ledger.Money != 100-15 {
		t.Fatalf("money = %d, want %d", w.Ledger.Money, 100-15)
	}
	if n := len(w.Ledger.Cash); n != 1 || w.Ledger.Cash[0].Kind != CashCharging || !strings.Contains(w.Ledger.Cash[0].Memo, "d_main") {
		t.Fatalf("cash rows = %+v, want one charging row naming d_main", w.Ledger.Cash)
	}
}

// Without credit, incidental expenses clamp to cash on hand; energy must not,
// or a broke fleet would drive for free.
func TestChargingStaysOwedWithoutCredit(t *testing.T) {
	w := paidChargerWorld(t, 2, 1, 24)
	if w.creditEnabled() {
		t.Fatal("fixture unexpectedly enables credit")
	}
	w.Ledger.Money = 0
	for range 12 {
		w.Advance()
	}
	if w.Ledger.Money != -12 {
		t.Fatalf("money = %d, want -12 for 24 units at $1 per 2", w.Ledger.Money)
	}
}

// With charge_tick_value the autopilot weighs the bill and the ticks; without
// it the nearest charging tile still wins.
func TestAutopilotChargeTargetWeighsPriceAndTime(t *testing.T) {
	w := paidChargerWorld(t, 2, 1, 24) // depot (1,1) rate 5, charger (2,2) rate 2 $1
	car := w.Cars[0]
	car.Pos, car.Battery = Position{3, 3}, 4
	w.automationCfg = &AutomationConfig{RechargeTo: 1}
	nodes := w.autopilotRoutes(car.Pos, car.Class)

	if got, _ := w.autoChargeTarget(car, nodes); got != (Position{2, 2}) {
		t.Fatalf("legacy target = %v, want the nearest tile (2,2)", got)
	}

	w.automationCfg.ChargeTickValue = 1
	// Charger: 2 steps, 22 units = 11 ticks and $11 -> 24. Free depot: 4
	// steps, 24 units = 5 ticks -> 9.
	if got, _ := w.autoChargeTarget(car, nodes); got != (Position{1, 1}) {
		t.Fatalf("free fast depot not chosen: got %v", got)
	}
	// $20/tick at the depot: $96 + 9 ticks loses to the charger's 24.
	w.City.Charging.DepotPricePerTick = 20
	if got, _ := w.autoChargeTarget(car, nodes); got != (Position{2, 2}) {
		t.Fatalf("expensive depot chosen over the cheaper charger: got %v", got)
	}
}

// deadhead_slack prices the approach leg separately; unset keeps the legacy
// single product exactly.
func TestDeadheadSlackQuotesTheApproachLeg(t *testing.T) {
	w := orderWorld(t) // slack 3, kitchen (2,1), customer (2,3)
	far, kitchen, customer := Position{5, 5}, Position{2, 1}, Position{2, 3}

	if got := w.estimateFrom(far, kitchen, customer, 0, 0); got != 27 {
		t.Fatalf("legacy window = %d, want (7+2)*3 = 27", got)
	}
	w.ordersCfg.DeadheadSlack = 1.2
	if got := w.estimateFrom(far, kitchen, customer, 0, 0); got != 14 {
		t.Fatalf("window = %d, want round(7*1.2 + 2*3) = 14", got)
	}
}

// The quote prices both legs for the car's class at the cheapest unit, and it
// refuses exactly what AssignOrder refuses.
func TestAssignQuoteMatchesAssignment(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]                      // on the depot (1,1): 1 tile to the kitchen, 2 to the customer
	w.City.Charging.DepotPricePerTick = 2 // rate 5: $0.40 a unit

	q, err := w.AssignQuote(o.ID, car.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !q.Valid || q.DeadheadTiles != 1 || q.RouteTiles != 2 || q.Energy != 3 || q.EnergyCost != 2 {
		t.Fatalf("quote = %+v, want valid, 1+2 tiles, 3 energy, $2", q)
	}
	if q.Pay != o.Reward || q.Margin != o.Reward-2 || q.BatteryAfter != car.Battery-3 {
		t.Fatalf("quote = %+v, want pay %d and margin %d", q, o.Reward, o.Reward-2)
	}
	if want, _ := w.AssignmentDeadline(o, car.Pos); q.DeadlineTick != want {
		t.Fatalf("deadline = %d, want %d", q.DeadlineTick, want)
	}

	car.Class.StepCost = 2
	if q, _ = w.AssignQuote(o.ID, car.ID); q.Energy != 6 || q.EnergyCost != 3 {
		t.Fatalf("step cost 2: quote = %+v, want 6 energy, $3", q)
	}

	o.DeadlineTick = w.Tick - 1
	q, _ = w.AssignQuote(o.ID, car.ID)
	assignErr := w.AssignOrder(o.ID, car.ID)
	if q.Valid || assignErr == nil || q.Reason != assignErr.Error() {
		t.Fatalf("quote %+v disagrees with assignment error %v", q, assignErr)
	}

	if _, err := w.AssignQuote("nope", car.ID); !errors.Is(err, ErrNoOrder) {
		t.Fatalf("unknown order: err = %v, want ErrNoOrder", err)
	}
}
