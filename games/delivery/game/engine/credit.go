package engine

import (
	"fmt"
	"math"
)

func (w *World) creditEnabled() bool {
	return w.creditCfg != nil && w.Unlocked(MechCredit)
}

// CreditLimit is the borrowing capacity currently unlocked by progression.
func (w *World) CreditLimit() int {
	if !w.creditEnabled() {
		return 0
	}
	return w.creditCfg.CreditBase + w.creditCfg.CreditPerTier*w.Tier()
}

func (w *World) canSpend(amount int) bool {
	if !w.creditEnabled() {
		return w.Ledger.Money >= amount
	}
	if w.Mode == ModeRelaxed {
		return true
	}
	return w.Ledger.Money-amount >= -w.CreditLimit()
}

// InterestDueEstimate quotes the next month's charge at the current debt.
func (w *World) InterestDueEstimate() int {
	if !w.creditEnabled() || w.Mode == ModeRelaxed || w.Ledger.Money >= 0 {
		return 0
	}
	return int(math.Ceil(-float64(w.Ledger.Money) * w.creditCfg.InterestRate))
}

func (w *World) estimatedMonthlyCost() int {
	daily := w.AutomationDailyCost()
	rent := 0
	if w.economyEnabled() {
		for _, car := range w.Cars {
			wage, maintenance := w.carDailyCosts(car, true)
			daily += wage + maintenance
		}
		rent = w.monthlyRent()
	}
	day := w.billingDayTicks()
	if daily > 0 && day > 0 {
		rent += int(math.Ceil(float64(daily) * float64(w.ticksPerMonth) / float64(day)))
	}
	return rent + w.InterestDueEstimate()
}

// BankruptcyRisk projects expenses only, not speculative future deliveries.
func (w *World) BankruptcyRisk() bool {
	return w.creditEnabled() && w.Mode != ModeRelaxed && w.Ledger.Money-w.estimatedMonthlyCost() < -w.CreditLimit()
}

func (w *World) billInterest() {
	if w.Tick == 0 || w.Tick%w.ticksPerMonth != 0 {
		return
	}
	if interest := w.InterestDueEstimate(); interest > 0 {
		w.recordCash(CashInterest, -interest, nil, "", "monthly credit interest")
		w.emit(EventInterest, nil, fmt.Sprintf("credit interest $%d; balance $%d", interest, w.Ledger.Money))
	}
}

func (w *World) checkBankruptcy() {
	if !w.creditEnabled() || w.Mode == ModeRelaxed || w.Tick == 0 || w.Tick%w.ticksPerMonth != 0 {
		return
	}
	if w.BankruptcyRisk() {
		w.emit(EventBankruptcyWarning, nil, fmt.Sprintf("projected monthly expenses exceed the $%d credit line", w.CreditLimit()))
	}
	if w.Ledger.Money < -w.CreditLimit() {
		// Kitchens are sold before the run ends, not written off: the frozen
		// score must count what they could actually be turned into, and a
		// finished run cannot sell anything afterwards.
		w.LiquidateBusinesses(EndBankrupt)
		w.EndRun(EndBankrupt)
	}
}
