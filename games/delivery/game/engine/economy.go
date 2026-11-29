package engine

import (
	"fmt"
	"math"
)

// CarCost quotes one car at the current pressure and mileage.
type CarCost struct {
	CarID string
	// Name is the car's display name, carried alongside the id so a cost table
	// can label a row without joining the fleet.
	Name              string
	WagePerDay        int
	MaintenancePerDay int
	Odometer          int
	SaleValue         int
}

// EconomyStatus is a current-fleet forecast, not an income projection.
type EconomyStatus struct {
	DailyCostEstimate   int
	MonthlyCostEstimate int
	RunwayMonths        float64
	NextBillingTick     int64
	CarCosts            []CarCost
	WagePerDay          int
	MaintenancePerDay   int
	RentPerMonth        int
	// LeasePerMonth is the fleet's committed lease bill, already signed for.
	LeasePerMonth    int
	AutomationPerDay int
	DaysPerMonth     int
}

func (w *World) economyEnabled() bool {
	return w.economyCfg != nil && w.Unlocked(MechEconomy)
}

func (w *World) billingDayTicks() int64 {
	if w.CalendarEnabled() {
		return w.calendarCfg.DayTicks
	}
	if w.economyCfg != nil {
		return w.economyCfg.BillingDayTicks
	}
	return 0
}

func (w *World) carDailyCosts(car *Car, forecast bool) (wage, maintenance int) {
	parked := w.Parked(car)
	moved := car.StepsTaken > car.LastDayOdometer || (forecast && !parked)
	wage, maintenance = w.classDailyCosts(&car.Class, parked, car.StepsTaken, moved)
	// A gig driver is not on the payroll: they take a share of each delivery
	// instead, so the wage is zero whether the car moved or not. That is the
	// whole trade — no fixed cost, a variable one.
	if car.Gig {
		wage = 0
	}
	return wage, maintenance
}

func (w *World) classDailyCosts(class *CarClassConfig, parked bool, steps int, moved bool) (wage, maintenance int) {
	multiplier := w.CostMultiplier()
	share := 1.0
	if parked {
		share = w.economyCfg.ParkedWageShare
	}
	wage = int(math.Ceil(float64(class.WagePerDay) * share * multiplier))
	if moved {
		wear := 1 + float64(steps)/float64(class.AgingSteps)
		maintenance = int(math.Ceil(float64(class.MaintenancePerDay) * wear * multiplier))
	}
	return wage, maintenance
}

func (w *World) monthlyRent() int {
	base := max(0, len(w.City.Depots)-1)*w.economyCfg.DepotRentPerMonth + w.buildCount(BuildCharger)*w.economyCfg.ChargerRentPerMonth
	return int(math.Ceil(float64(base) * w.CostMultiplier()))
}

// CarSaleValue prices actual paid capital. Without the economy mechanic there
// is no aging: the ordinary 70-percent resale rule remains in effect.
//
// Fitted modifications lower the value: each mod's resale_penalty_share is a cut
// to the sale, which is what stops a player fitting a mod for one job and
// selling the car at no cost. Removing the mod removes the penalty.
func (w *World) CarSaleValue(car *Car) int {
	if car.PurchasePrice <= 0 {
		return 0
	}
	value := 0
	if !w.economyEnabled() {
		value = car.PurchasePrice * 70 / 100
	} else {
		cfg := w.economyCfg
		wear := max(cfg.ResaleFloor, 1-float64(car.StepsTaken)/(float64(car.Class.AgingSteps)*cfg.ResaleLifeFactor))
		value = int(float64(car.PurchasePrice) * cfg.ResaleShare * wear)
	}
	if penalty := w.modResalePenalty(car); penalty > 0 {
		value -= int(math.Round(float64(car.PurchasePrice) * penalty * 0.7))
	}
	return max(0, value)
}

// Economy reports nil until configured and unlocked. Quotes assume cars away
// from a depot keep working; maintenance already incurred today is included
// even when the car has since parked.
func (w *World) Economy() *EconomyStatus {
	if !w.economyEnabled() {
		return nil
	}
	day := w.billingDayTicks()
	view := &EconomyStatus{CarCosts: make([]CarCost, 0, len(w.Cars))}
	for _, car := range w.Cars {
		wage, maintenance := w.carDailyCosts(car, true)
		view.WagePerDay += wage
		view.MaintenancePerDay += maintenance
		view.CarCosts = append(view.CarCosts, CarCost{CarID: car.ID, Name: car.Name, WagePerDay: wage, MaintenancePerDay: maintenance, Odometer: car.StepsTaken, SaleValue: w.CarSaleValue(car)})
	}
	view.AutomationPerDay = w.AutomationDailyCost()
	view.RentPerMonth = w.monthlyRent()
	view.DaysPerMonth = int(w.ticksPerMonth / day)
	view.DailyCostEstimate = view.WagePerDay + view.MaintenancePerDay + view.AutomationPerDay
	view.LeasePerMonth = w.LeaseMonthly()
	view.MonthlyCostEstimate = view.DailyCostEstimate*view.DaysPerMonth + view.RentPerMonth + view.LeasePerMonth + w.InterestDueEstimate()
	if view.MonthlyCostEstimate > 0 {
		view.RunwayMonths = float64(max(0, w.Ledger.Money)) / float64(view.MonthlyCostEstimate)
	}
	view.NextBillingTick = w.Tick
	if w.Tick == 0 || w.Tick%day != 0 {
		view.NextBillingTick += day - w.Tick%day
	}
	return view
}

// billEconomy runs after movement. Recurring bills remain owed even when the
// treasury cannot cover them; voluntary purchases still check affordability.
func (w *World) billEconomy() {
	economy := w.economyEnabled()
	if w.Tick == 0 || (!economy && !w.ownsAnyLicense()) {
		return
	}
	total := 0
	if day := w.billingDayTicks(); day > 0 && w.Tick%day == 0 {
		if economy {
			for _, car := range w.Cars {
				wage, maintenance := w.carDailyCosts(car, false)
				// Overtime multiplies the day's wage, which is the price of
				// putting a parked car back to work.
				wage = w.overtimeWage(car, wage)
				total -= w.recordCash(CashWage, -wage, car, "", "daily wages")
				total -= w.recordCash(CashMaintenance, -maintenance, car, "", "daily maintenance")
				car.LastDayOdometer = car.StepsTaken
			}
		}
		total -= w.recordCash(CashAutomation, -w.AutomationDailyCost(), nil, "", "daily automation licence")
	}
	if economy && w.Tick%w.ticksPerMonth == 0 {
		total -= w.recordCash(CashRent, -w.monthlyRent(), nil, "", "monthly property rent")
		total -= w.billLeases()
		total -= w.billInsurance()
		// Owned kitchens settle their own month. A kitchen with no economics
		// contributes nothing, so a city that does not price them is unaffected.
		total -= w.billBusinesses()
	}
	if total > 0 {
		w.emit(EventOperatingBill, nil, fmt.Sprintf("operating bill $%d; balance $%d", total, w.Ledger.Money))
	}
}
