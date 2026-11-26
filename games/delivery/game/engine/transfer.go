package engine

import (
	"fmt"
	"slices"
)

// TransferOrder hands picked-up cargo to another car at the same depot without
// advancing time or refreshing any delivery or cold-chain clock.
func (w *World) TransferOrder(orderID, toCarID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.requireMechanic(MechTransfer, "transfer"); err != nil {
		return err
	}
	o, ok := w.Order(orderID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	if o.State != OrderPickedUp {
		return fmt.Errorf("order %q is %s, not picked up", orderID, o.State)
	}
	from, ok := w.Car(o.AssignedCar)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, o.AssignedCar)
	}
	to, ok := w.Car(toCarID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, toCarID)
	}
	if from == to {
		return fmt.Errorf("order %q is already in %s", orderID, toCarID)
	}
	if !slices.Contains(from.Cargo, orderID) {
		return fmt.Errorf("order %q is not in %s's cargo", orderID, from.Name)
	}
	if from.Pos != to.Pos {
		return fmt.Errorf("both cars must be at the same depot")
	}
	depotID := ""
	if tile, ok := w.City.At(from.Pos); ok && tile == DepotTile {
		for _, depot := range w.City.Depots {
			if depot.Pos == from.Pos {
				depotID = depot.ID
				break
			}
		}
	}
	if depotID == "" {
		return fmt.Errorf("both cars must be at the same depot")
	}
	if o.EffectiveKind() == KindCold && w.Tick > o.SpoilTick {
		return fmt.Errorf("order %q has passed its cold-chain limit", orderID)
	}
	rules := rulesForKind(o.EffectiveKind())
	if rules == nil {
		return fmt.Errorf("unsupported order kind %q", o.EffectiveKind())
	}
	// Assignment checks include promised hold space and cold cargo exclusion.
	// Do not invoke pickup: transferring must never restart the spoil timer.
	if err := rules.canAssign(w, o, to); err != nil {
		return err
	}
	from.removeCargo(orderID, o.Boxes())
	to.addCargo(orderID, o.Boxes())
	o.AssignedCar = to.ID
	w.emit(EventTransfer, to, fmt.Sprintf("Order %s transferred from %s (%s) to %s (%s) at depot %s", orderID, from.Name, from.ID, to.Name, to.ID, depotID))
	return nil
}
