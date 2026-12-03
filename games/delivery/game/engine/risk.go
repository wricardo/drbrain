package engine

import (
	"fmt"
	"math"
	"sort"
)

// Risk levers.
//
// Four optional purchases that each trade a known cost for an uncertain one, so
// the player has something to decide with the money the rest of the epic earns:
//
//   - Insurance: a monthly premium against tow fees and spoil fines. Worth it
//     before an announced storm or outage, wasted in a quiet month.
//   - Guaranteed delivery: a per-order promise. More pay, double the fine and
//     double the satisfaction loss if it slips.
//   - District surge: a per-district price rise. More pay per order out of it,
//     fewer orders and a slow satisfaction drift.
//   - Rush-hour overtime: pay a multiplier to wake parked cars during a peak.
//
// Every one is opt-in, saved as a decision, and refused when the city does not
// price it or the mechanic is locked. None of them changes a rule that already
// exists: they scale payments and fines that were already being charged.

// RiskConfig prices the levers. Each block is independent; a city may offer one,
// several, or none.
type RiskConfig struct {
	// Insurance, when present, sells a monthly policy.
	Insurance *InsuranceConfig `json:"insurance,omitempty"`
	// Guarantee, when present, sells a per-order promise at assignment.
	Guarantee *GuaranteeConfig `json:"guarantee,omitempty"`
	// Surge, when present, sells a per-district price rise.
	Surge *SurgeConfig `json:"surge,omitempty"`
	// Overtime, when present, sells peak-hour activation of parked cars.
	Overtime *OvertimeConfig `json:"overtime,omitempty"`
}

// InsuranceConfig is the monthly policy.
type InsuranceConfig struct {
	// PremiumPerMonth is billed at every accounting month boundary while the
	// policy is active, before the pressure cost multiplier. Required: positive.
	PremiumPerMonth int `json:"premium_per_month"`
	// CoversTows and CoversSpoil decide what the policy pays for. At least one
	// must be true, or the policy insures nothing.
	CoversTows  bool `json:"covers_tows"`
	CoversSpoil bool `json:"covers_spoil"`
}

// GuaranteeConfig is the per-order promise.
type GuaranteeConfig struct {
	// BonusPct is the extra share of pay on an on-time delivery, as whole
	// percent. Required: positive.
	BonusPct int `json:"bonus_pct"`
	// FineMultiplierPct and SatisfactionPenaltyPct scale the existing expiry fine
	// and relationship loss, as whole percent of their normal values. Both must
	// exceed 100 or the promise has no downside.
	FineMultiplierPct      int `json:"fine_multiplier_pct"`
	SatisfactionPenaltyPct int `json:"satisfaction_penalty_pct"`
}

// SurgeConfig is the per-district price rise.
type SurgeConfig struct {
	// PayBonusPct is the extra share of pay for orders out of a surged district,
	// as whole percent. Required: positive.
	PayBonusPct int `json:"pay_bonus_pct"`
	// CooldownPct scales the district's customer cooldowns while surged, as whole
	// percent above 100: fewer orders, which is the cost of the bonus.
	CooldownPct int `json:"cooldown_pct"`
	// SatisfactionDriftPct is the relationship loss per accounting month in a
	// surged district, as a whole percent of the configured expiry loss
	// (|satisfaction.expired|). Validation requires a non-zero expiry loss so
	// the lever cannot compute to zero.
	SatisfactionDriftPct int `json:"satisfaction_drift_pct"`
}

// OvertimeConfig is the peak-hour activation.
type OvertimeConfig struct {
	// WageMultiplierPct is what a car activated during a peak pays for that day,
	// as whole percent of its normal wage. Required: above 100, or it would be a
	// discount rather than a cost.
	WageMultiplierPct int `json:"wage_multiplier_pct"`
}

// riskEnabled reports whether any lever is priced and unlocked. The mechanic is
// one gate for all four: they are the same decision (buy certainty, sell upside)
// at different scales.
func (w *World) riskEnabled() bool { return w.riskCfg != nil && w.Unlocked(MechRisk) }

// InsuranceOffered, GuaranteeOffered, SurgeOffered and OvertimeOffered keep each
// lever independent: a city that prices one does not have to price the others.
func (w *World) InsuranceOffered() bool {
	return w.riskEnabled() && w.riskCfg.Insurance != nil
}
func (w *World) GuaranteeOffered() bool {
	return w.riskEnabled() && w.riskCfg.Guarantee != nil
}
func (w *World) SurgeOffered() bool { return w.riskEnabled() && w.riskCfg.Surge != nil }
func (w *World) OvertimeOffered() bool {
	return w.riskEnabled() && w.riskCfg.Overtime != nil
}

// InsurancePremium is this month's premium at current pressure.
func (w *World) InsurancePremium() int {
	if !w.InsuranceOffered() {
		return 0
	}
	return int(math.Ceil(float64(w.riskCfg.Insurance.PremiumPerMonth) * w.CostMultiplier()))
}

// SetInsurance enrols or cancels the policy. A policy bills every month it is
// active, so cancelling is a decision about the next month rather than a refund.
func (w *World) SetInsurance(enabled bool) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !w.InsuranceOffered() {
		return errLocked("insurance")
	}
	if w.Insured == enabled {
		return nil
	}
	w.Insured = enabled
	if enabled {
		w.emit(EventInsuranceEnrolled, nil, fmt.Sprintf("insurance active at $%d/month", w.InsurancePremium()))
	} else {
		w.emit(EventInsuranceCancelled, nil, "insurance cancelled")
	}
	return nil
}

// insuredCovers reports whether a charge of the given kind is paid by the policy.
func (w *World) insuredCovers(kind CashEntryKind) bool {
	if !w.Insured || !w.InsuranceOffered() {
		return false
	}
	cfg := w.riskCfg.Insurance
	switch kind {
	case CashTow:
		return cfg.CoversTows
	case CashOrderFine:
		return cfg.CoversSpoil
	}
	return false
}

// billInsurance charges the monthly premium. It runs with the other recurring
// bills, so a premium stays owed when the treasury cannot cover it.
func (w *World) billInsurance() int {
	if !w.Insured || !w.InsuranceOffered() {
		return 0
	}
	return -w.recordCash(CashInsurance, -w.InsurancePremium(), nil, "", "insurance premium")
}

// SetOrderGuarantee marks an order as promised. Only a pending or assigned order
// can be promised: a delivered one has nothing left to guarantee.
func (w *World) SetOrderGuarantee(orderID string, enabled bool) error {
	if err := w.guard(); err != nil {
		return err
	}
	o, ok := w.Order(orderID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoOrder, orderID)
	}
	if enabled && !w.GuaranteeOffered() {
		return errLocked("guaranteed delivery")
	}
	if o.State.Terminal() || o.State == OrderPickedUp {
		return fmt.Errorf("order %q is already %s; a guarantee must be set before pickup", o.ID, o.State)
	}
	o.Guaranteed = enabled
	return nil
}

// guaranteeBonus is the extra pay a guaranteed order earns on time.
func (w *World) guaranteeBonus(pay int) int {
	if !w.GuaranteeOffered() {
		return 0
	}
	return pctOf(pay, w.riskCfg.Guarantee.BonusPct)
}

// guaranteeFine is an expired guaranteed order's fine, scaled up.
func (w *World) guaranteeFine(o *Order, fine int) int {
	if !o.Guaranteed || !w.GuaranteeOffered() {
		return fine
	}
	return pctOf(fine, w.riskCfg.Guarantee.FineMultiplierPct)
}

// SetSurge turns surge pricing on or off for a district.
func (w *World) SetSurge(district string, enabled bool) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !w.SurgeOffered() {
		return errLocked("district surge pricing")
	}
	if w.surged == nil {
		w.surged = map[string]bool{}
	}
	if enabled {
		w.surged[district] = true
	} else {
		delete(w.surged, district)
	}
	return nil
}

// SurgedDistricts lists the districts currently surged, sorted so a client shows
// a stable list.
func (w *World) SurgedDistricts() []string {
	if !w.SurgeOffered() || len(w.surged) == 0 {
		return nil
	}
	out := make([]string, 0, len(w.surged))
	for name, on := range w.surged {
		if on {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// surgeBonus is the extra share of pay for an order out of a surged district.
func (w *World) surgeBonus(o *Order, pay int) int {
	if !w.SurgeOffered() || !w.surged[w.CustomerDistrict(o.CustomerID)] {
		return 0
	}
	return pctOf(pay, w.riskCfg.Surge.PayBonusPct)
}

// surgeCooldownScale multiplies a customer's cooldown by surge, so a surged
// district raises fewer orders: the cost side of the bonus.
func (w *World) surgeCooldownScale(customerID string) float64 {
	if !w.SurgeOffered() || !w.surged[w.CustomerDistrict(customerID)] {
		return 1
	}
	return float64(max(100, w.riskCfg.Surge.CooldownPct)) / 100
}

// ActivateOvertime puts a parked car to work for the current day. Only during a
// peak, and only on a car already parked at a depot, where a wage is already
// being paid: overtime is buying the car's day back, not buying a driver.
func (w *World) ActivateOvertime(carID string) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !w.OvertimeOffered() {
		return errLocked("rush-hour overtime")
	}
	car, ok := w.Car(carID)
	if !ok {
		return fmt.Errorf("%w %q", ErrNoCar, carID)
	}
	if !w.IsPeak() {
		return fmt.Errorf("overtime is only available during a rush hour")
	}
	if !w.Parked(car) {
		return fmt.Errorf("%s must be at a depot to be activated for overtime", car.Name)
	}
	if car.OvertimeDay == w.overtimeDay() {
		return nil
	}
	car.OvertimeDay = w.overtimeDay()
	w.emit(EventOvertimeStarted, car, car.Name+" on overtime")
	return nil
}

// CarOnOvertime exposes carOnOvertime for the snapshot.
func (w *World) CarOnOvertime(car *Car) bool { return w.carOnOvertime(car) }

// overtimeDay is the 1-based day an overtime activation is stamped with.
//
// It must not collide with the zero value: OvertimeDay is omitempty and 0 means
// "never activated", so the first day of the run has to be day 1 rather than
// day 0, or an activation at tick 0 would read as no activation at all.
func (w *World) overtimeDay() int64 { return w.gigDay() + 1 }

// carOnOvertime reports whether a car is being paid overtime today.
func (w *World) carOnOvertime(car *Car) bool {
	return car.OvertimeDay != 0 && car.OvertimeDay == w.overtimeDay()
}

// overtimeWage is the wage a car pays today, with overtime applied.
func (w *World) overtimeWage(car *Car, wage int) int {
	if !w.OvertimeOffered() || !w.carOnOvertime(car) {
		return wage
	}
	return pctOf(wage, w.riskCfg.Overtime.WageMultiplierPct)
}

// cloneSurged returns a deep copy, or nil for "no district surged" — the field is
// omitempty, so an empty map would come back nil and a save would compare
// unequal to itself after a round trip.
func cloneSurged(in map[string]bool) map[string]bool {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]bool, len(in))
	for name, on := range in {
		out[name] = on
	}
	return out
}

// RiskStatus is the lever catalogue and live state, for the snapshot.
type RiskStatus struct {
	Insurance *InsuranceConfig
	Guarantee *GuaranteeConfig
	Surge     *SurgeConfig
	Overtime  *OvertimeConfig
	Insured   bool
	// Premium is this month's premium at current pressure.
	Premium int
	// Surged lists the districts under surge pricing, sorted.
	Surged []string
}

// Risk reports the levers this city sells and their live state, or nil when it
// sells none.
func (w *World) Risk() *RiskStatus {
	if !w.riskEnabled() {
		return nil
	}
	return &RiskStatus{
		Insurance: w.riskCfg.Insurance,
		Guarantee: w.riskCfg.Guarantee,
		Surge:     w.riskCfg.Surge,
		Overtime:  w.riskCfg.Overtime,
		Insured:   w.Insured,
		Premium:   w.InsurancePremium(),
		Surged:    w.SurgedDistricts(),
	}
}

// validateRiskConfig checks the levers. Each block must have a real downside, or
// it would be a free upgrade: insurance must cover something and cost something,
// a guarantee must raise the fine, surge must raise cooldowns, and overtime must
// cost more than the normal wage.
func validateRiskConfig(cfg *CityConfig) []string {
	if cfg.Risk == nil {
		return nil
	}
	var problems []string
	r := cfg.Risk
	if ins := r.Insurance; ins != nil {
		if ins.PremiumPerMonth <= 0 {
			problems = append(problems, "risk.insurance.premium_per_month must be > 0 (suggested 120)")
		}
		if !ins.CoversTows && !ins.CoversSpoil {
			problems = append(problems, "risk.insurance must cover tows, spoil, or both; a policy that covers nothing is a donation")
		}
	}
	if g := r.Guarantee; g != nil {
		if g.BonusPct <= 0 {
			problems = append(problems, "risk.guarantee.bonus_pct must be > 0 (suggested 30)")
		}
		if g.FineMultiplierPct <= 100 || g.SatisfactionPenaltyPct <= 100 {
			problems = append(problems, "risk.guarantee must scale the fine and the satisfaction loss above 100%, or the promise has no downside")
		}
	}
	if s := r.Surge; s != nil {
		if s.PayBonusPct <= 0 {
			problems = append(problems, "risk.surge.pay_bonus_pct must be > 0 (suggested 25)")
		}
		if s.CooldownPct <= 100 {
			problems = append(problems, "risk.surge.cooldown_pct must be > 100, so a surge really does raise fewer orders")
		}
		if s.SatisfactionDriftPct <= 0 {
			problems = append(problems, "risk.surge.satisfaction_drift_pct must be > 0, so a surge costs relationship")
		} else if cfg.Satisfaction != nil && cfg.Satisfaction.Expired >= 0 {
			problems = append(problems, "risk.surge.satisfaction_drift_pct needs a negative satisfaction.expired: the monthly loss is that percentage of the expiry loss")
		}
	}
	if o := r.Overtime; o != nil {
		if o.WageMultiplierPct <= 100 {
			problems = append(problems, "risk.overtime.wage_multiplier_pct must be > 100, or overtime is cheaper than the normal day")
		}
	}
	return problems
}
