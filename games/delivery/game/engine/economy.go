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
	AutomationPerDay    int
	DaysPerMonth        int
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
	return w.classDailyCosts(&car.Class, parked, car.StepsTaken, moved)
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
func (w *World) CarSaleValue(car *Car) int {
	if car.PurchasePrice <= 0 {
		return 0
	}
	if !w.economyEnabled() {
		return car.PurchasePrice * 70 / 100
	}
	cfg := w.economyCfg
	wear := max(cfg.ResaleFloor, 1-float64(car.StepsTaken)/(float64(car.Class.AgingSteps)*cfg.ResaleLifeFactor))
	return int(float64(car.PurchasePrice) * cfg.ResaleShare * wear)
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
	view.MonthlyCostEstimate = view.DailyCostEstimate*view.DaysPerMonth + view.RentPerMonth + w.InterestDueEstimate()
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
				total -= w.recordCash(CashWage, -wage, car, "", "daily wages")
				total -= w.recordCash(CashMaintenance, -maintenance, car, "", "daily maintenance")
				car.LastDayOdometer = car.StepsTaken
			}
		}
		total -= w.recordCash(CashAutomation, -w.AutomationDailyCost(), nil, "", "daily automation licence")
	}
	if economy && w.Tick%w.ticksPerMonth == 0 {
		total -= w.recordCash(CashRent, -w.monthlyRent(), nil, "", "monthly property rent")
	}
	if total > 0 {
		w.emit(EventOperatingBill, nil, fmt.Sprintf("operating bill $%d; balance $%d", total, w.Ledger.Money))
	}
}
