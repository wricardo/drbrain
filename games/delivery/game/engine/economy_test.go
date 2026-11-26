package engine

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestEconomyBillsDailyAfterMovementNotAtOpening(t *testing.T) {
	w := economyWorld(t, 10)
	w.Ledger.Money = 100
	w.billEconomy()
	w.Tick = 9
	w.billEconomy()
	if w.Ledger.Money != 100 {
		t.Fatal("billed before the first day boundary")
	}
	w.Tick = 10
	w.billEconomy()
	if w.Ledger.Money != 99 {
		t.Fatalf("parked wages: money=%d, want99", w.Ledger.Money)
	}
	car := w.Cars[0]
	car.Pos = Position{4, 1}
	car.StepsTaken = 10
	w.Tick = 20
	w.billEconomy()
	if w.Ledger.Money != 92 || car.LastDayOdometer != 10 {
		t.Fatalf("moving day: money=%d odometer=%d", w.Ledger.Money, car.LastDayOdometer)
	}
	w.pressureCfg.Curves.CostMultiplier = Curve{Base: 2, Min: 2, Max: 2}
	w.Tick = 30
	w.billEconomy()
	if w.Ledger.Money != 84 {
		t.Fatalf("stationary day should charge doubled wage but no maintenance: %d", w.Ledger.Money)
	}
	if w.Ledger.OperationsPaid != 16 {
		t.Fatalf("operations=%d", w.Ledger.OperationsPaid)
	}
}

func TestEconomyMaintenanceAgesAndRentOnlyAtMonthBoundary(t *testing.T) {
	w := economyWorld(t, 10)
	car := w.Cars[0]
	car.Pos = Position{4, 1}
	car.StepsTaken = 100
	_, old := w.carDailyCosts(car, false)
	car.StepsTaken = 10
	_, young := w.carDailyCosts(car, false)
	if old != 4 || young != 3 {
		t.Fatalf("old/young maintenance=%d/%d", old, young)
	}
	w.City.Depots = append(w.City.Depots, Depot{ID: "second"}, Depot{ID: "third"})
	w.Builds = []Build{{Kind: BuildCharger, ID: "ch_p1"}, {Kind: BuildCharger, ID: "ch_p2"}}
	w.Ledger.Money = 100
	w.Tick = 59
	w.billEconomy()
	if w.Ledger.Money != 100 {
		t.Fatal("rent charged before month boundary")
	}
	w.Tick = 60
	w.billEconomy()
	var rent int
	for _, entry := range w.Ledger.Cash {
		if entry.Kind == CashRent {
			rent -= entry.Amount
		}
	}
	if rent != 30 {
		t.Fatalf("rent=%d, want2 extra depots*10 +2 placed chargers*5", rent)
	}
}

func TestEconomyResaleAgesToConfiguredFloor(t *testing.T) {
	w := economyWorld(t, 10)
	car := w.Cars[0]
	car.PurchasePrice = 1000
	for _, tc := range []struct{ steps, want int }{{0, 700}, {200, 350}, {10000, 140}} {
		car.StepsTaken = tc.steps
		if got := w.CarSaleValue(car); got != tc.want {
			t.Fatalf("steps%d resale%d want%d", tc.steps, got, tc.want)
		}
	}
}

func TestEconomySavesLastDayAndDoesNotForgiveUnfundedBills(t *testing.T) {
	w := economyWorld(t, 10)
	car := w.Cars[0]
	car.Pos = Position{4, 1}
	car.StepsTaken = 20
	w.Tick = 10
	w.Ledger.Money = 0
	w.billEconomy()
	if w.Ledger.Money != -7 {
		t.Fatalf("unfunded bill balance%d want-7", w.Ledger.Money)
	}
	pos := car.Pos
	car.WaitingAt = &pos
	state := w.ExportState()
	*state.Cars[0].WaitingAt = Position{99, 99}
	if *car.WaitingAt != car.Pos {
		t.Fatal("saved kitchen arrival aliases live car")
	}
	state = w.ExportState()
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var loaded SavedState
	if err = json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	restored := economyWorld(t, 10)
	if err = restored.ImportState(loaded); err != nil {
		t.Fatal(err)
	}
	roundtrip, err := json.Marshal(restored.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, roundtrip) {
		t.Fatalf("operating-cost save changed on roundtrip:\n%s\n%s", data, roundtrip)
	}
	restored.Tick = 20
	restored.billEconomy()
	if restored.Ledger.Money != -11 {
		t.Fatalf("stationary restored car billed maintenance again: %d", restored.Ledger.Money)
	}
}

func TestLegacyOperationsMigrationPreservesCashAndTotals(t *testing.T) {
	var ledger Ledger
	if err := json.Unmarshal([]byte(`{"Money":95,"UpkeepPaid":5,"Cash":[{"Kind":"upkeep","Amount":-5,"Balance":95}]}`), &ledger); err != nil {
		t.Fatal(err)
	}
	if ledger.OperationsPaid != 5 || ledger.Money != 95 || ledger.Cash[0].Kind != CashMaintenance {
		t.Fatalf("migrated ledger=%+v", ledger)
	}
	if ledger.Cash[0].Kind.Category() != CashCategoryOperations {
		t.Fatal("migrated historical cost missing from operations")
	}
}
