package engine

import (
	"errors"
	"testing"
)

func creditWorld(t *testing.T) *World {
	t.Helper()
	w := economyWorld(t, 10)
	w.creditCfg = &CreditConfig{CreditBase: 500, CreditPerTier: 100, InterestRate: .1}
	return w
}

func TestCreditPurchaseCanBorrowButCannotCrossLimit(t *testing.T) {
	w := creditWorld(t)
	w.Ledger.Money = 0
	w.carClasses["credit_van"] = CarClassConfig{Capacity: 4, MaxBattery: 24, StepCost: 1, Price: 400, WagePerDay: 4, MaintenancePerDay: 2, AgingSteps: 100}
	if _, err := w.BuyCar("credit_van", "d1"); err != nil {
		t.Fatal(err)
	}
	if w.Ledger.Money != -400 {
		t.Fatalf("purchase balance%d want-400", w.Ledger.Money)
	}
	if _, err := w.BuyCar("credit_van", "d1"); err == nil {
		t.Fatal("purchase beyond credit line accepted")
	}
	if len(w.Cars) != 2 || w.Ledger.Money != -400 {
		t.Fatal("rejected purchase changed fleet or debt")
	}
	w.creditCfg = nil
	if w.canSpend(1) {
		t.Fatal("disabled credit still allows borrowing")
	}
}

func TestInterestIsRoundedAndOnlyChargedAtMonthBoundary(t *testing.T) {
	w := creditWorld(t)
	w.Ledger.Money = -101
	w.Tick = 59
	w.billInterest()
	if w.Ledger.Money != -101 {
		t.Fatal("interest charged between months")
	}
	w.Tick = 60
	w.billInterest()
	if w.Ledger.Money != -112 {
		t.Fatalf("interest balance%d want-112", w.Ledger.Money)
	}
	row := w.Ledger.Cash[len(w.Ledger.Cash)-1]
	if row.Kind != CashInterest || row.Amount != -11 || row.Kind.Category() != CashCategoryOperations {
		t.Fatalf("interest row%+v", row)
	}
}

func TestBankruptcyWaitsForMonthAndFreezesRun(t *testing.T) {
	w := creditWorld(t)
	w.economyCfg = nil
	w.creditCfg.InterestRate = 0
	w.Ledger.Money = -501
	w.Tick = 59
	w.checkBankruptcy()
	if w.RunOver {
		t.Fatal("bankrupt before month boundary")
	}
	w.Tick = 60
	w.Ledger.Money = -500
	w.checkBankruptcy()
	if w.RunOver {
		t.Fatal("bankrupt at exactly the allowed credit limit")
	}
	w.Ledger.Money = -501
	w.checkBankruptcy()
	if !w.RunOver || w.EndReason != EndBankrupt || w.EndTick != 60 {
		t.Fatalf("run end%v %s %d", w.RunOver, w.EndReason, w.EndTick)
	}
	before := w.Score()
	w.AdvanceNoPause()
	if w.Tick != 60 || w.Score() != before {
		t.Fatal("ended run advanced")
	}
	if err := w.QueueMove(w.Cars[0].ID, East); !errors.Is(err, ErrRunOver) {
		t.Fatalf("ended move=%v", err)
	}
}

func TestRelaxedCreditAllowsPurchasesWithoutInterestOrBankruptcy(t *testing.T) {
	w := creditWorld(t)
	w.Mode = ModeRelaxed
	w.Ledger.Money = -10000
	if !w.canSpend(100000) {
		t.Fatal("relaxed spending restricted by credit")
	}
	w.Tick = 60
	w.billInterest()
	w.checkBankruptcy()
	if w.Ledger.Money != -10000 || w.RunOver || w.BankruptcyRisk() {
		t.Fatal("relaxed run charged interest or failed")
	}
}

func TestBankruptcyProjectionIncludesUpcomingOperations(t *testing.T) {
	w := creditWorld(t)
	w.Ledger.Money = -495
	if !w.BankruptcyRisk() {
		t.Fatal("forecast ignored upcoming wages and interest")
	}
	w.Ledger.Money = 1000
	if w.BankruptcyRisk() {
		t.Fatal("well-funded fleet incorrectly flagged")
	}
}

func TestRetiredTickZeroCannotChangeScoringMode(t *testing.T) {
	w := creditWorld(t)
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	if err := w.SetMode(ModeRelaxed); !errors.Is(err, ErrRunOver) {
		t.Fatalf("retired mode change=%v", err)
	}
	if w.Mode != ModeStandard {
		t.Fatal("retired run changed mode")
	}
}
