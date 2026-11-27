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
	MechDispatcher    Mechanic = "dispatcher"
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
	MechDispatcher:       true,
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
}

// ErrLocked is returned when a mechanic has not been unlocked by a tier yet.
var ErrLocked = errors.New("locked")

// Unlocked reports whether the player may use m.
//
// A city with a tiers block unlocks exactly what its applied tiers list. A
// legacy city (no tiers) has no ladder to climb, so each mechanic answers for
// itself through legacyEnabled and defaults to locked: a mechanic added after
// a legacy map was written must not appear in it unannounced.
func (w *World) Unlocked(m Mechanic) bool {
	if len(w.tiers) == 0 {
		return w.legacyEnabled(m)
	}
	return w.unlocked[m]
}

// legacyEnabled is the per-mechanic answer for cities without tiers. Each
// mechanic ticket adds a case keyed on its own config block.
func (w *World) legacyEnabled(m Mechanic) bool {
	switch m {
	case MechChargingPurchase, MechDecline:
		// Charging predates tiers; decline is block-less in legacy cities.
		return true
	case MechTransfer:
		// Transfer has no legacy config block; require an explicit tier unlock.
		return false
	case MechSatisfaction:
		return w.satisfactionCfg != nil
	case MechDistrictRep:
		return w.reputationCfg != nil
	case MechCalendar:
		return w.calendarCfg != nil
	case MechEconomy:
		return w.economyCfg != nil
	case MechCredit:
		return w.creditCfg != nil
	case MechRoutePlanner:
		return w.automationCfg != nil
	case MechDispatcher:
		return w.automationCfg != nil && w.automationCfg.MaxRules > 0
	case MechProcedural:
		return w.proceduralCfg != nil
	case MechInfrastructure:
		return w.infrastructureCfg != nil && w.infrastructureCfg.Enabled
	case MechContracts:
		return w.contractsCfg != nil
	case MechDisruptions:
		return w.disruptionsCfg != nil
	case MechVehicleAccess:
		for _, class := range w.carClasses {
			if class.LaneAccess || class.IgnoresClosures || len(class.RestrictedTerrain) > 0 || len(class.PeakBannedDistricts) > 0 {
				return true
			}
		}
	case MechBulk, MechExpress, MechColdChain, MechScheduled, MechBatch, MechVIP:
		for _, rule := range w.orderKindsCfg {
			if rule.Mechanic == m {
				return true
			}
		}
	case MechKitchenPrep:
		for _, kitchen := range w.City.Kitchens {
			if len(kitchen.PrepTicks) > 0 {
				return true
			}
		}
	}
	return false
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
