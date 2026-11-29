package engine

import "fmt"

// validateFleetFinancingConfig checks the optional lease and gig blocks. Both
// are optional and independent: a city may lease vehicles without offering gig
// drivers, or the other way round.
func validateFleetFinancingConfig(cfg *CityConfig) []string {
	var problems []string
	if lease := cfg.FleetFinancing; lease != nil {
		for _, knob := range []struct {
			name string
			low  int
			high int
		}{
			{"deposit_share", 0, 100},
			{"monthly_share", 1, 100},
			{"exit_fee_share", 0, 200},
		} {
			value := map[string]int{
				"deposit_share":  lease.DepositShare,
				"monthly_share":  lease.MonthlyShare,
				"exit_fee_share": lease.ExitFeeShare,
			}[knob.name]
			if value < knob.low || value > knob.high {
				problems = append(problems, fmt.Sprintf(
					"fleet_financing.%s must be in [%d, %d] (suggested %d)",
					knob.name, knob.low, knob.high, max(knob.low, 20)))
			}
		}
		if lease.TermMonths <= 0 {
			problems = append(problems, "fleet_financing.term_months must be > 0 (suggested 3)")
		}
		// A lease whose monthly share over its term costs less than buying is
		// not a trade-off, it is a cheaper vehicle. Require the total to exceed
		// the deposit-only case so the choice keeps both sides.
		if lease.MonthlyShare*lease.TermMonths+lease.DepositShare < 100 {
			problems = append(problems, fmt.Sprintf(
				"fleet_financing must cost at least the class price over its term (deposit_share + monthly_share × term_months = %d, want >= 100)",
				lease.DepositShare+lease.MonthlyShare*lease.TermMonths))
		}
	}
	if gig := cfg.GigDriver; gig != nil {
		if gig.PaySharePct < 0 || gig.PaySharePct > 100 {
			problems = append(problems, "gig_driver.pay_share_pct must be in [0, 100] (suggested 15)")
		}
		if gig.NoShowChancePct < 0 || gig.NoShowChancePct > 100 {
			problems = append(problems, "gig_driver.no_show_chance_pct must be in [0, 100] (suggested 10)")
		}
		// A gig that costs nothing and never fails is strictly better than a
		// paid driver. Require at least one drawback to exist.
		if gig.PaySharePct == 0 && gig.NoShowChancePct == 0 {
			problems = append(problems, "gig_driver needs a cost: raise pay_share_pct or no_show_chance_pct above 0")
		}
	}
	return problems
}
