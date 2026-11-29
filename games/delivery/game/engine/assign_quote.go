package engine

import (
	"fmt"
	"math"
)

// AssignQuote prices one order on one car before the player commits: what the
// delivery pays on time, what the drive burns, and what that energy costs to
// put back. Driving is not free once charging is priced, but the bill only
// arrives later, at a charger, against the car; the quote moves that cost to
// the moment the decision is made.
//
// Energy is the battery both legs burn for this car's class (step cost, ground
// surcharge, storms), from the car's tile to the kitchen and on to the
// customer. It is priced at EnergyUnitPrice, the cheapest unit price any
// working charging tile in the city charges, because battery already in the
// car still has to be bought back. Pay is the on-time settlement at the current
// district rate and kitchen contract, before tips; a batch member is quoted on
// its own. Tile counts ignore other cars, like every route quote.
type AssignQuote struct {
	Valid  bool
	Reason string

	Pay             int
	DeadheadTiles   int
	RouteTiles      int
	Energy          int
	EnergyUnitPrice float64
	EnergyCost      int
	Margin          int
	BatteryAfter    int
	DeadlineTick    int64
}

// AssignQuote quotes AssignOrder(orderID, carID) without changing the world.
// Unknown ids are errors; every refusal AssignOrder would give, and a route
// this car's class cannot drive, is Valid=false with the reason.
func (w *World) AssignQuote(orderID, carID string) (AssignQuote, error) {
	o, car, err := w.orderAndCar(orderID, carID)
	if err != nil {
		return AssignQuote{}, err
	}
	q := AssignQuote{Valid: true, Pay: w.adjustPay(o, o.Reward), EnergyUnitPrice: w.carEnergyUnitPrice(car)}
	q.DeadlineTick, _ = w.AssignmentDeadline(o, car.Pos)
	refuse := func(err error) {
		if q.Valid {
			q.Valid, q.Reason = false, err.Error()
		}
	}
	if err := w.guard(); err != nil {
		refuse(err)
	}
	if err := w.checkAssign(o, car); err != nil {
		refuse(err)
	}

	kitchen, kitchenOK := w.kitchenByID(o.KitchenID)
	customer, customerOK := w.customerByID(o.CustomerID)
	if !kitchenOK || !customerOK {
		refuse(fmt.Errorf("order %q has no kitchen or customer on the map", o.ID))
	} else {
		approach, ok := w.autopilotRoutes(car.Pos, car.Class).get(kitchen.Pos)
		if !ok {
			refuse(fmt.Errorf("%s cannot reach kitchen %s", car.Name, kitchen.Name))
		}
		delivery, ok := w.autopilotRoutes(kitchen.Pos, car.Class).get(customer.Pos)
		if !ok {
			refuse(fmt.Errorf("%s cannot reach customer %s from kitchen %s", car.Name, customer.Name, kitchen.Name))
		}
		q.DeadheadTiles, q.RouteTiles = approach.steps, delivery.steps
		q.Energy = approach.energy + delivery.energy
	}
	q.EnergyCost = int(math.Ceil(float64(q.Energy) * q.EnergyUnitPrice))
	q.Margin = q.Pay - q.EnergyCost
	q.BatteryAfter = car.Battery - q.Energy
	return q, nil
}

// energyUnitPrice is the cheapest dollars per battery unit at any revealed
// depot or charger that is charging right now (an outage does not count as
// free). Zero when charging is free somewhere or nowhere sells it.
func (w *World) energyUnitPrice() float64 {
	return w.cheapestUnitPrice(nil)
}

// carEnergyUnitPrice prices the same top-up for a specific car, so a
// fast-charge port's dearer unit price shows up in that car's assignment quote.
func (w *World) carEnergyUnitPrice(car *Car) float64 {
	return w.cheapestUnitPrice(car)
}

func (w *World) cheapestUnitPrice(car *Car) float64 {
	best, found := 0.0, false
	consider := func(p Position) {
		if w.City.IsHidden(p) || w.chargeRate(p) <= 0 {
			return
		}
		price := w.unitPrice(p)
		if car != nil {
			price = w.carUnitPrice(car, p)
		}
		if !found || price < best {
			best, found = price, true
		}
	}
	for _, d := range w.City.Depots {
		consider(d.Pos)
	}
	for _, ch := range w.City.Chargers {
		consider(ch.Pos)
	}
	return best
}

// adjustPay applies the customer's district service factor and an exclusive
// kitchen contract to a base payment, exactly as settlement does.
func (w *World) adjustPay(o *Order, base int) int {
	pay := int(math.Round(float64(base) * w.DistrictPayMultiplier(o.CustomerID)))
	if w.exclusiveKitchen(o.KitchenID) {
		pay = int(math.Round(float64(pay) * 1.2))
	}
	return pay
}
