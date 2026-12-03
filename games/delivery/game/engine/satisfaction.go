package engine

import (
	"fmt"
	"math"
)

func (w *World) satisfactionEnabled() bool {
	return w.satisfactionCfg != nil && w.Unlocked(MechSatisfaction)
}

// CustomerSatisfaction reads a known customer's relationship without creating
// state. Customers added by tiers begin at Start when first observed.
// The boolean is false while this mechanic is absent or locked.
func (w *World) CustomerSatisfaction(customerID string) (float64, bool) {
	if !w.satisfactionEnabled() {
		return 0, false
	}
	if s, ok := w.satisfaction[customerID]; ok {
		return s, true
	}
	return w.satisfactionCfg.Start, true
}

// CustomerChurnedUntil reports an active churn spell. Expired spells are
// cleared in phase 7, before the customer can raise work on the following tick.
func (w *World) CustomerChurnedUntil(customerID string) (int64, bool) {
	if !w.satisfactionEnabled() {
		return 0, false
	}
	until, churned := w.churnedUntil[customerID]
	return until, churned
}

func (w *World) setCustomerSatisfaction(id string, value float64) {
	if w.satisfaction == nil {
		w.satisfaction = make(map[string]float64)
	}
	w.satisfaction[id] = min(100, max(0, value))
}

func (w *World) recordCustomerOutcome(o *Order, out Outcome) {
	s, enabled := w.CustomerSatisfaction(o.CustomerID)
	if !enabled {
		return
	}
	cfg := w.satisfactionCfg
	var delta float64
	switch out {
	case OutcomeOnTime:
		delta = cfg.OnTime
	case OutcomeLate:
		delta = cfg.Late
	case OutcomeExpired:
		delta = cfg.Expired
	case OutcomeDeclined:
		delta = cfg.Declined
	case OutcomeSpoiled:
		delta = cfg.Spoiled
	default:
		return
	}
	delta = w.kindSatisfactionDelta(o, out, delta)
	if delta < 0 {
		delta = w.guaranteeSatisfactionDelta(o, delta)
	}
	s = min(100, max(0, s+delta))
	w.setCustomerSatisfaction(o.CustomerID, s)
	w.churnIfBelow(o.CustomerID)
}

// guaranteeSatisfactionDelta scales a negative relationship change when the
// order was promised under the guarantee lever. The promise doubles its
// downside; a positive outcome is never dampened.
func (w *World) guaranteeSatisfactionDelta(o *Order, delta float64) float64 {
	if !o.Guaranteed || !w.GuaranteeOffered() {
		return delta
	}
	return delta * float64(w.riskCfg.Guarantee.SatisfactionPenaltyPct) / 100
}

// churnIfBelow is the single place a customer enters churn: the threshold and
// the spell are identical whether an outcome or a monthly surge drift pushed
// the score down.
func (w *World) churnIfBelow(customerID string) {
	s, enabled := w.CustomerSatisfaction(customerID)
	if !enabled {
		return
	}
	if s >= w.ascensionChurnBelow(w.satisfactionCfg.ChurnBelow) {
		return
	}
	if _, churned := w.churnedUntil[customerID]; churned {
		return
	}
	if w.churnedUntil == nil {
		w.churnedUntil = make(map[string]int64)
	}
	w.churnedUntil[customerID] = w.Tick + w.satisfactionCfg.ChurnTicks
	w.emit(EventCustomerChurned, nil, fmt.Sprintf("Customer %s stopped ordering until tick %d", customerID, w.churnedUntil[customerID]))
}

func (w *World) customerFrequency(customerID string) float64 {
	s, enabled := w.CustomerSatisfaction(customerID)
	if !enabled {
		return 1
	}
	cfg := w.satisfactionCfg
	if s <= cfg.Start {
		return cfg.FrequencyAtZero + (1-cfg.FrequencyAtZero)*s/cfg.Start
	}
	return 1 + (cfg.FrequencyAt100-1)*(s-cfg.Start)/(100-cfg.Start)
}

func (w *World) customerTip(customerID string, reward int) int {
	s, enabled := w.CustomerSatisfaction(customerID)
	if !enabled || s <= w.satisfactionCfg.Start {
		return 0
	}
	cfg := w.satisfactionCfg
	return int(math.Round(float64(reward) * cfg.TipMax * (s - cfg.Start) / (100 - cfg.Start)))
}

func (w *World) stepSatisfaction() {
	if !w.satisfactionEnabled() {
		return
	}
	cfg := w.satisfactionCfg
	drift := w.Tick%cfg.DriftEveryTicks == 0
	// Surge costs relationship once per accounting month. It is a slow drift,
	// not an outcome: a whole percentage of the configured expiry loss.
	monthly := w.Tick > 0 && w.ticksPerMonth > 0 && w.Tick%w.ticksPerMonth == 0
	loss := 0.0
	if monthly {
		loss = w.surgeMonthlySatisfactionLoss()
	}
	if !drift && !monthly && len(w.churnedUntil) == 0 {
		return
	}
	// City order is deterministic, unlike map iteration, including event order
	// when several customers return on the same tick.
	for _, cu := range w.City.Customers {
		if until, churned := w.churnedUntil[cu.ID]; churned && w.Tick >= until {
			w.returnCustomer(cu.ID)
			w.emit(EventCustomerReturned, nil, fmt.Sprintf("Customer %s is ordering again", cu.ID))
			continue
		}
		if drift {
			if s, exists := w.satisfaction[cu.ID]; exists {
				if s < cfg.Start {
					s = min(cfg.Start, s+1)
				} else if s > cfg.Start {
					s = max(cfg.Start, s-1)
				}
				w.satisfaction[cu.ID] = s
			}
		}
		if _, churned := w.churnedUntil[cu.ID]; loss > 0 && !churned && !w.City.IsHidden(cu.Pos) && w.surged[w.CustomerDistrict(cu.ID)] {
			s, _ := w.CustomerSatisfaction(cu.ID)
			w.setCustomerSatisfaction(cu.ID, s-loss)
			w.churnIfBelow(cu.ID)
		}
	}
}

// surgeMonthlySatisfactionLoss is the relationship cost of one surged
// accounting month: satisfaction_drift_pct percent of the configured expiry
// loss (|satisfaction.expired|). Validation refuses a city that sells surge
// without a non-zero expiry loss, so a live lever cannot compute to zero.
func (w *World) surgeMonthlySatisfactionLoss() float64 {
	if !w.SurgeOffered() {
		return 0
	}
	pct := w.riskCfg.Surge.SatisfactionDriftPct
	base := math.Abs(w.satisfactionCfg.Expired)
	if pct <= 0 || base <= 0 {
		return 0
	}
	return float64(pct) / 100 * base
}

func (w *World) returnCustomer(id string) {
	w.setCustomerSatisfaction(id, w.satisfactionCfg.ReturnSatisfaction)
	delete(w.churnedUntil, id)
	// Returning means eligible again; a pre-churn cooldown must not defer the
	// paid win-back or the automatic return beyond the promised interval.
	delete(w.spawn.NextEligibleTick, id)
}

// WinBackCustomer pays to end a customer's churn spell immediately.
func (w *World) WinBackCustomer(customerID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !w.satisfactionEnabled() {
		return errLocked("satisfaction")
	}
	cu, exists := w.customerByID(customerID)
	if !exists {
		return fmt.Errorf("%w %q", ErrNoCustomer, customerID)
	}
	if w.City.IsHidden(cu.Pos) {
		return fmt.Errorf("customer %q is in an unexplored district", customerID)
	}
	if _, churned := w.CustomerChurnedUntil(customerID); !churned {
		return fmt.Errorf("customer %q has not churned", customerID)
	}
	price := w.satisfactionCfg.WinBackPrice
	if !w.canSpend(price) {
		return fmt.Errorf("winning back %s costs $%d, you have $%d", cu.Name, price, w.Ledger.Money)
	}
	w.recordCash(CashWinBack, -price, nil, "", "won back "+cu.Name)
	w.returnCustomer(customerID)
	w.emit(EventCustomerWonBack, nil, fmt.Sprintf("Won back %s for $%d", cu.Name, price))
	return nil
}
