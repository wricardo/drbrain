package engine

import (
	"fmt"
	"math"
)

// Assignment is one order-to-car commitment in an atomic batch.
type Assignment struct {
	OrderID string
	CarID   string
}

// AssignOrders commits several assignments atomically. It applies them in
// order; the first refusal restores the world exactly as it was and returns
// that refusal, so a planner never has to reason about a half-applied batch.
//
// The rollback is a whole-state restore rather than an inverse operation per
// assignment: assignment also turns on auto-run and may extend a deadline, and
// reconstructing every side effect by hand is how half-states get shipped.
// ExportState/ImportState is the same pair a reload uses, so the restored world
// is one the engine already knows how to run.
func (w *World) AssignOrders(assignments []Assignment) error {
	if len(assignments) == 0 {
		return fmt.Errorf("no assignments to apply")
	}
	if err := w.guard(); err != nil {
		return err
	}
	before := w.ExportState()
	for _, a := range assignments {
		if err := w.AssignOrder(a.OrderID, a.CarID); err != nil {
			if restoreErr := w.ImportState(before); restoreErr != nil {
				return fmt.Errorf("%w (restoring the batch failed: %v)", err, restoreErr)
			}
			return err
		}
	}
	return nil
}

// AssignQuotes prices one order on several cars. A nil carIDs means the whole
// fleet, in fleet order; duplicate ids collapse to their first occurrence and
// the result keeps the requested order. Unknown order or car ids are errors.
func (w *World) AssignQuotes(orderID string, carIDs []string) ([]AssignQuote, error) {
	if _, ok := w.Order(orderID); !ok {
		return nil, fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	ids := carIDs
	if ids == nil {
		ids = make([]string, len(w.Cars))
		for i, car := range w.Cars {
			ids[i] = car.ID
		}
	}
	seen := make(map[string]bool, len(ids))
	out := make([]AssignQuote, 0, len(ids))
	for _, carID := range ids {
		if seen[carID] {
			continue
		}
		seen[carID] = true
		q, err := w.AssignQuote(orderID, carID)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, nil
}

// CarQuotes prices the open orders one car could take: pending orders and
// orders already assigned to it, newest first. Orders held by another car are
// skipped because assigning them is refused by definition; everything else is
// quoted, so a refusal (battery, capacity, kind rules) arrives as valid=false
// instead of silently disappearing from the list.
func (w *World) CarQuotes(carID string, limit int) ([]AssignQuote, error) {
	if _, ok := w.Car(carID); !ok {
		return nil, fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if limit < 1 {
		return nil, fmt.Errorf("limit must be 1 or later")
	}
	out := make([]AssignQuote, 0, limit)
	for _, o := range w.OrdersList() {
		if o.State.Terminal() || o.State == OrderPickedUp {
			continue
		}
		if o.AssignedCar != "" && o.AssignedCar != carID {
			continue
		}
		q, err := w.AssignQuote(o.ID, carID)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// RouteQuote is the read-only price of driving one car to one tile. It is a
// plan, not a commitment: like every route quote it ignores other cars, and it
// is priced at the cheapest charging tile because battery already aboard still
// has to be bought back.
type RouteQuote struct {
	Reachable       bool
	Reason          string
	Tiles           int
	Energy          int
	EnergyUnitPrice float64
	EnergyCost      int
	BatteryAfter    int
}

// CarRouteQuote prices carID driving from its current tile to pos. Unknown car
// ids are errors; a destination outside the grid returns Reachable=false rather
// than pretending the route is zero tiles. The route is the same class-aware
// one AssignQuote uses, so it respects closures, terrain access, storms and the
// car's step cost.
func (w *World) CarRouteQuote(carID string, pos Position) (RouteQuote, error) {
	car, ok := w.Car(carID)
	if !ok {
		return RouteQuote{}, fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	q := RouteQuote{EnergyUnitPrice: w.carEnergyUnitPrice(car)}
	if !w.City.InBounds(pos) {
		return RouteQuote{}, fmt.Errorf("%w: (%d,%d) is outside the city", ErrOffGrid, pos.X, pos.Y)
	}
	steps, energy, ok := w.RouteQuote(car, car.Pos, pos)
	if !ok {
		q.Reason = fmt.Sprintf("%s cannot reach (%d,%d)", car.Name, pos.X, pos.Y)
		return q, nil
	}
	q.Reachable = true
	q.Tiles = steps
	q.Energy = energy
	q.EnergyCost = int(math.Ceil(float64(energy) * q.EnergyUnitPrice))
	q.BatteryAfter = car.Battery - energy
	return q, nil
}
