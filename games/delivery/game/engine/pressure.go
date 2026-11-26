package engine

// Pressure combines purchased progression with time spent in the current tier.
// It is derived from the saved tier log, so loading a run preserves its pace.
func (w *World) Pressure() float64 {
	var start int64
	if n := len(w.TierLog); n > 0 {
		start = w.TierLog[n-1].Tick
	}
	return float64(w.Tier()) + w.pressureCfg.AlphaPerMonth*float64(w.Tick-start)/float64(w.ticksPerMonth)
}

func (w *World) targetPerCustomer() float64 {
	return w.ascensionCurve("target_per_customer", w.pressureCfg.Curves.TargetPerCustomer.At(w.Pressure()))
}

func (w *World) cooldownScale() float64 {
	return w.ascensionCurve("cooldown_scale", w.pressureCfg.Curves.CooldownScale.At(w.Pressure()))
}

// CostMultiplier is the pressure scale for operating costs.
func (w *World) CostMultiplier() float64 {
	return w.ascensionCurve("cost_multiplier", w.pressureCfg.Curves.CostMultiplier.At(w.Pressure()))
}

// DisruptionRate is the pressure scale for future disruption scheduling.
// Existing street works retain their configured tick cadence.
func (w *World) DisruptionRate() float64 {
	return w.ascensionCurve("disruption_rate", w.pressureCfg.Curves.DisruptionRate.At(w.Pressure()))
}
