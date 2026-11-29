package engine

import "errors"

// Mechanic names one player-facing capability that a tier can unlock
// (contract C1). Every mechanic ticket adds its constants here and gates its
// entry point on World.Unlocked.
type Mechanic string

const (
	// MechChargingPurchase gates standalone charger builds.
	MechChargingPurchase Mechanic = "charging_purchase"
	// MechDecline gates refusal of an order before pickup.
	MechDecline       Mechanic = "decline"
	MechSatisfaction  Mechanic = "satisfaction"
	MechDistrictRep   Mechanic = "district_rep"
	MechCalendar      Mechanic = "calendar"
	MechEconomy       Mechanic = "economy"
	MechKitchenPrep   Mechanic = "kitchen_prep"
	MechCredit        Mechanic = "credit"
	MechRoutePlanner  Mechanic = "route_planner"
	MechProcedural    Mechanic = "procedural"
	MechBulk          Mechanic = "bulk"
	MechExpress       Mechanic = "express"
	MechColdChain     Mechanic = "cold_chain"
	MechScheduled     Mechanic = "scheduled"
	MechBatch         Mechanic = "batch"
	MechVIP           Mechanic = "vip"
	MechVehicleAccess Mechanic = "vehicle_access"
	// MechTransfer gates picked-up cargo handoffs at depots.
	MechTransfer       Mechanic = "transfer"
	MechInfrastructure Mechanic = "infrastructure"
	MechContracts      Mechanic = "contracts"
	MechDisruptions    Mechanic = "disruptions"
	// MechVehicleMods gates per-car modifications purchased from the city's
	// vehicle_mods catalogue.
	MechVehicleMods Mechanic = "vehicle_mods"
	// MechFleetFinancing gates leasing a vehicle and hiring a gig driver. One
	// mechanic for both: they are the same decision seen from two sides, buy vs
	// rent and salary vs share, and a city that offers one almost always offers
	// the other.
	MechFleetFinancing Mechanic = "fleet_financing"
	// MechBusiness gates kitchen economics and, later, owning and pricing a
	// kitchen. It is one mechanic because a P&L nobody can trade on is just a
	// readout: the decision arrives with the ownership it enables.
	MechBusiness Mechanic = "business"
	// MechRisk gates the risk levers: insurance, guaranteed delivery, district
	// surge pricing and rush-hour overtime. One gate for four levers because they
	// are the same decision — buy certainty, sell upside — at different scales.
	MechRisk Mechanic = "risk"
)

// knownMechanics is the registry the tier validator checks `unlocks` against.
// A typo in a map file must fail at load, not leave a mechanic locked forever.
var knownMechanics = map[Mechanic]bool{
	MechChargingPurchase: true,
	MechDecline:          true,
	MechSatisfaction:     true,
	MechDistrictRep:      true,
	MechCalendar:         true,
	MechEconomy:          true,
	MechKitchenPrep:      true,
	MechCredit:           true,
	MechRoutePlanner:     true,
	MechProcedural:       true,
	MechBulk:             true,
	MechExpress:          true,
	MechColdChain:        true,
	MechScheduled:        true,
	MechBatch:            true,
	MechVIP:              true,
	MechVehicleAccess:    true,
	MechTransfer:         true,
	MechInfrastructure:   true,
	MechContracts:        true,
	MechDisruptions:      true,
	MechVehicleMods:      true,
	MechFleetFinancing:   true,
	MechBusiness:         true,
	MechRisk:             true,
}

// ErrLocked is returned when a mechanic has not been unlocked by a tier yet.
var ErrLocked = errors.New("locked")

// Unlocked reports whether the player may use m: true only once an applied
// tier lists it. Every city has a ladder, so a mechanic nobody unlocks stays
// locked; there is no per-mechanic fallback for a city without tiers.
func (w *World) Unlocked(m Mechanic) bool {
	return w.unlocked[m]
}

// requireMechanic is the one-line gate for a mechanic's entry point.
func (w *World) requireMechanic(m Mechanic, what string) error {
	if w.Unlocked(m) {
		return nil
	}
	return errLocked(what)
}

func errLocked(what string) error {
	return &lockedError{what: what}
}

type lockedError struct{ what string }

func (e *lockedError) Error() string { return e.what + " is not unlocked yet" }
func (e *lockedError) Unwrap() error { return ErrLocked }
