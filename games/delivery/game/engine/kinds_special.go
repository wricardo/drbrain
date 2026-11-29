package engine

import (
	"errors"
	"fmt"
	"math"
)

// kindLateReward removes the express premium without re-pricing an old quote
// against today's pressure or district conditions.
func (w *World) kindLateReward(o *Order) int {
	if rules := rulesForKind(o.EffectiveKind()); rules != nil {
		return rules.lateReward(w, o)
	}
	return o.Reward
}

func (standardKindRules) lateReward(_ *World, o *Order) int { return o.Reward }

func (expressKindRules) lateReward(_ *World, o *Order) int { return o.StandardReward }

func (w *World) kindSatisfactionDelta(o *Order, outcome Outcome, base float64) float64 {
	if rules := rulesForKind(o.EffectiveKind()); rules != nil {
		return rules.satisfactionDelta(w, o, outcome, base)
	}
	return base
}

func (standardKindRules) satisfactionDelta(_ *World, _ *Order, _ Outcome, base float64) float64 {
	return base
}

func (expressKindRules) satisfactionDelta(w *World, _ *Order, outcome Outcome, base float64) float64 {
	if outcome == OutcomeLate {
		return base - w.orderKindsCfg[KindExpress].LatePenaltyExtra
	}
	return base
}

func (vipKindRules) satisfactionDelta(w *World, _ *Order, outcome Outcome, base float64) float64 {
	cfg := w.orderKindsCfg[KindVIP]
	switch outcome {
	case OutcomeOnTime:
		return cfg.OnTimeBonus
	case OutcomeExpired:
		return -cfg.ExpirePenalty
	}
	return base
}

func (w *World) pickupWaitEnabled(o *Order) bool {
	return w.Unlocked(MechKitchenPrep) || o.EffectiveKind() == KindScheduled && w.Unlocked(MechScheduled)
}

func (scheduledKindRules) onSpawn(w *World, o *Order, kitchen Kitchen, cu Customer) {
	cfg := w.orderKindsCfg[KindScheduled]
	lead := RollRange(w.Seed, w.Tick, "scheduled-lead:"+cu.ID, cfg.LeadMin, cfg.LeadMax)
	o.ScheduledLeadTicks = int64(lead)
	standardKindRules{}.onSpawn(w, o, kitchen, cu)
	o.ReadyTick = max(o.ReadyTick, w.Tick+int64(lead))
	o.DeadlineTick = o.ReadyTick + int64(cfg.WindowTicks)
	// A scheduled promise is an absolute window, not a travel-time quote.
	o.DeadlineQuoted = true
}

// The scheduled lead is retained separately because kitchen congestion can
// postpone readiness beyond the initially announced lead interval.
func (w *World) targetOrderCount() int {
	count := 0
	for _, o := range w.Orders {
		if o.State.Terminal() {
			continue
		}
		if o.EffectiveKind() == KindScheduled && w.Tick < o.ReadyTick-o.ScheduledLeadTicks/2 {
			continue
		}
		count++
	}
	return count
}

var errColdChain = errors.New("cold chain: deliver first")

func (w *World) canCarryWithCold(o *Order, car *Car) error {
	// An insulated box lets cold cargo share a hold with other orders. Without
	// one the rule is absolute, which is what makes the box a purchase: it is
	// the only way to turn a cold pickup into a second job on the same trip.
	if car.Class.MixedCold {
		return nil
	}
	for _, id := range car.Cargo {
		carried, ok := w.Order(id)
		if ok && carried.State == OrderPickedUp && carried.EffectiveKind() == KindCold {
			return errColdChain
		}
	}
	if o.EffectiveKind() == KindCold && car.Load() > 0 {
		return errColdChain
	}
	return nil
}

func (coldKindRules) onPickup(w *World, o *Order, car *Car) bool {
	if !w.Unlocked(MechColdChain) || !(standardKindRules{}).onPickup(w, o, car) {
		return false
	}
	o.SpoilTick = o.PickedUpTick + int64(w.orderKindsCfg[KindCold].MaxCargoTicks)
	return true
}

func (coldKindRules) onTick(w *World, o *Order) {
	// Dropoffs already ran: delivery on SpoilTick is good, and an arrival on
	// the following tick spoils only if the courier still has the order.
	if !w.Unlocked(MechColdChain) || o.State != OrderPickedUp || w.Tick <= o.SpoilTick {
		return
	}
	car, _ := w.Car(o.AssignedCar)
	if car != nil {
		car.removeCargo(o.ID, o.Boxes())
	}
	o.State = OrderSpoiled
	fine := w.guaranteeFine(o, o.Penalty)
	if fine > 0 {
		w.recordCash(CashOrderFine, -fine, car, o.ID, w.itemLabel(o.Item)+" spoiled")
		if w.insuredCovers(CashOrderFine) {
			w.recordCash(CashInsuranceCovered, fine, car, o.ID, "insurance covered the spoilage fine")
		}
	}
	w.recordOutcome(o, OutcomeSpoiled)
	if cu, ok := w.customerByID(o.CustomerID); ok {
		w.advanceCooldown(cu, o.Item)
	}
	w.emit(EventSpoiled, car, fmt.Sprintf("%s for %s spoiled -$%d", w.itemLabel(o.Item), o.CustomerID, o.Penalty))
}

func (batchKindRules) onComplete(w *World, o *Order, car *Car, cu Customer) {
	w.settleOrder(car, o, cu)
	if o.BatchID == "" || o.Late || !w.Unlocked(MechBatch) {
		return
	}
	total := 0
	for _, member := range w.Orders {
		if member.BatchID != o.BatchID {
			continue
		}
		if member.State != OrderDone || member.Late {
			return
		}
		total += member.Reward
	}
	bonus := batchBonus(total, o.BatchBonusShare)
	w.recordCash(CashBatchBonus, bonus, car, o.ID, "batch "+o.BatchID+" all on time")
	w.Ledger.MoneyEarned += bonus
	w.emit(EventBatchBonus, car, fmt.Sprintf("Batch %s completed on time +$%d", o.BatchID, bonus))
}

func batchBonus(rewards int, share float64) int {
	return int(math.Round(float64(rewards) * share))
}
