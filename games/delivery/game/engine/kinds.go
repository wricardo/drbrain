package engine

import (
	"fmt"
	"math"
)

// OrderKind identifies the rule set attached to an order for its whole life.
type OrderKind string

const (
	KindStandard  OrderKind = "standard"
	KindBulk      OrderKind = "bulk"
	KindExpress   OrderKind = "express"
	KindCold      OrderKind = "cold"
	KindScheduled OrderKind = "scheduled"
	KindBatch     OrderKind = "batch"
	KindVIP       OrderKind = "vip"
)

// Fixed lexical order avoids both map iteration nondeterminism and a sort on
// every spawn. New kinds belong here as well as in rulesForKind.
var orderKindOrder = [...]OrderKind{
	KindBatch, KindBulk, KindCold, KindExpress, KindScheduled, KindStandard, KindVIP,
}

// EffectiveKind keeps orders written before kinds existed on standard rules.
func (o *Order) EffectiveKind() OrderKind {
	if o.Kind == "" {
		return KindStandard
	}
	return o.Kind
}

type kindRules interface {
	onSpawn(*World, *Order, Kitchen, Customer)
	canAssign(*World, *Order, *Car) error
	onPickup(*World, *Order, *Car) bool
	onTick(*World, *Order)
	onComplete(*World, *Order, *Car, Customer)
	lateReward(*World, *Order) int
	satisfactionDelta(*World, *Order, Outcome, float64) float64
}

type standardKindRules struct{}
type bulkKindRules struct{ standardKindRules }
type expressKindRules struct{ standardKindRules }
type vipKindRules struct{ standardKindRules }
type coldKindRules struct{ standardKindRules }
type scheduledKindRules struct{ standardKindRules }
type batchKindRules struct{ standardKindRules }

func rulesForKind(kind OrderKind) kindRules {
	switch kind {
	case KindStandard:
		return standardKindRules{}
	case KindBulk:
		return bulkKindRules{}
	case KindExpress:
		return expressKindRules{}
	case KindVIP:
		return vipKindRules{}
	case KindCold:
		return coldKindRules{}
	case KindScheduled:
		return scheduledKindRules{}
	case KindBatch:
		return batchKindRules{}
	default:
		return nil
	}
}

func (w *World) kindEligible(kind OrderKind, cfg OrderKindConfig, cu Customer) bool {
	if rulesForKind(kind) == nil || cfg.Mechanic != "" && !w.Unlocked(cfg.Mechanic) {
		return false
	}
	if cfg.MinDistrictRate > 0 {
		rate := w.districtWindows[w.CustomerDistrict(cu.ID)].rate(w.reputationSettings().InitialRate)
		if rate < cfg.MinDistrictRate {
			return false
		}
	}
	if cfg.MinSatisfaction > 0 {
		satisfaction, enabled := w.CustomerSatisfaction(cu.ID)
		if !enabled || satisfaction < cfg.MinSatisfaction {
			return false
		}
	}
	if cfg.MaxOpen > 0 {
		open := 0
		for _, o := range w.Orders {
			if !o.State.Terminal() && o.EffectiveKind() == kind {
				open++
			}
		}
		if open >= cfg.MaxOpen {
			return false
		}
	}
	return true
}

// rollOrderKind draws only from eligible configured kinds. No candidate means
// no order, not an unconfigured fallback that bypasses a relationship gate.
func (w *World) rollOrderKind(cu Customer) (OrderKind, int, bool) {
	var weights [len(orderKindOrder)]float64
	pressure, total := w.Pressure(), 0.0
	for i, kind := range orderKindOrder {
		cfg, ok := w.orderKindsCfg[kind]
		if !ok || !w.kindEligible(kind, cfg, cu) {
			continue
		}
		weights[i] = w.ascensionKindWeight(kind, cfg.Weight.At(pressure))
		if kind == KindExpress {
			weights[i] += w.festivalExpressAdd(cu.Pos)
		}
		total += weights[i]
	}
	if total <= 0 {
		return "", 0, false
	}
	// Retain fractional curve weights rather than rounding rare kinds away.
	const resolution = 1 << 53
	roll := float64(Roll(w.Seed, w.Tick, "quantity:"+cu.ID, resolution)) / resolution * total
	for i, kind := range orderKindOrder {
		if weights[i] <= 0 {
			continue
		}
		if roll < weights[i] {
			cfg := w.orderKindsCfg[kind]
			upper := cfg.MaxSize
			if cfg.SizeByP != nil {
				upper = max(cfg.MinSize, min(upper, int(cfg.SizeByP.At(pressure))))
			}
			return kind, RollRange(w.Seed, w.Tick, "quantity-size:"+cu.ID, cfg.MinSize, upper), true
		}
		roll -= weights[i]
	}
	return "", 0, false
}

func (w *World) kindDeadlineWindow(o *Order, estimate int64) int64 {
	if cfg, ok := w.orderKindsCfg[o.EffectiveKind()]; ok {
		return max(1, int64(math.Round(float64(estimate)*cfg.DeadlineMult)))
	}
	// Pre-kinds orders still work in legacy in-memory worlds.
	return estimate
}

func (standardKindRules) onSpawn(w *World, o *Order, kitchen Kitchen, cu Customer) {
	w.scheduleKitchen(o)
	o.DeadlineTick = w.Tick + w.kindDeadlineWindow(o, w.estimateTicks(kitchen.Pos, cu.Pos, o.ReadyTick))
	cfg := w.orderKindsCfg[o.EffectiveKind()]
	o.StandardReward = w.rewardFor(o.Item, kitchen.Pos, cu.Pos, o.Boxes())
	o.Reward = int(math.Round(float64(o.StandardReward) * cfg.PayMult))
}

func (standardKindRules) canAssign(w *World, o *Order, car *Car) error {
	if cfg, ok := w.orderKindsCfg[o.EffectiveKind()]; ok && cfg.Mechanic != "" {
		if err := w.requireMechanic(cfg.Mechanic, string(o.EffectiveKind())); err != nil {
			return err
		}
	}
	if err := w.canCarryWithCold(o, car); err != nil {
		return err
	}
	if car.ID != o.AssignedCar {
		reserved := w.reservedBoxes(car.ID, o.ID)
		if car.FreeBoxes() < reserved+o.Boxes() {
			return fmt.Errorf("%s cannot take %d boxes (%d carried, %d already assigned, %d capacity)",
				car.Name, o.Boxes(), car.Load(), reserved, car.Class.Capacity)
		}
	}
	return nil
}

func (standardKindRules) onPickup(w *World, o *Order, car *Car) bool {
	if w.pickupWaitEnabled(o) && w.Tick < o.ReadyTick || !car.SpaceFor(o.Boxes()) {
		return false
	}
	if w.canCarryWithCold(o, car) != nil {
		return false
	}
	o.State = OrderPickedUp
	o.PickedUpTick = w.Tick
	car.addCargo(o.ID, o.Boxes())
	return true
}

// Standard and bulk have no cargo timer; expiry remains in phase 7. Timed kinds
// override this hook without changing movement or the shared expiry sweep.
func (standardKindRules) onTick(*World, *Order) {}

func (standardKindRules) onComplete(w *World, o *Order, car *Car, cu Customer) {
	w.settleOrder(car, o, cu)
}

// stepOrderKinds belongs after pickups/dropoffs in phase 3, before charging.
func (w *World) stepOrderKinds() {
	for _, o := range w.Orders {
		if o.State.Terminal() {
			continue
		}
		if rules := rulesForKind(o.EffectiveKind()); rules != nil {
			rules.onTick(w, o)
		}
	}
}
