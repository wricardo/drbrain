package engine

import "testing"

// completeConfig fills every required knob with its suggested value so a test
// that is not about config validation can state only the fields it exercises.
// Fields whose zero is meaningful (distance bonus, force_first_order_at_tick,
// charge slots) and optional mechanic blocks are left untouched.
//
// Tests for validate itself must call validate directly instead of going
// through this helper.
func completeConfig(cfg *CityConfig) *CityConfig {
	if cfg.TickMS == 0 {
		cfg.TickMS = 300
	}
	if cfg.GroundExtraStepCost == 0 {
		cfg.GroundExtraStepCost = 1
	}
	if cfg.TicksPerMonth == 0 {
		cfg.TicksPerMonth = 600
	}
	if cfg.MaxEvents == 0 {
		cfg.MaxEvents = 500
	}
	if cfg.MaxReputation == 0 {
		cfg.MaxReputation = 5
	}
	if cfg.AutosaveTicks == 0 {
		cfg.AutosaveTicks = 60
	}
	if cfg.Charging.DepotRate == 0 {
		cfg.Charging.DepotRate = 6
	}
	if cfg.Charging.ChargerRate == 0 {
		cfg.Charging.ChargerRate = 2
	}
	if cfg.Fleet == nil {
		cfg.Fleet = &FleetConfig{}
	}

	p := &cfg.Pressure
	if *p == (PressureConfig{}) {
		p.AlphaPerMonth = 0.15
	}
	if p.MaxSpawnsPerTick == 0 {
		p.MaxSpawnsPerTick = 3
	}
	for _, entry := range []struct {
		curve     *Curve
		suggested Curve
	}{
		{&p.Curves.TargetPerCustomer, Curve{Base: 0.5, PerP: 0.03, Min: 0.3, Max: 1.5}},
		{&p.Curves.CooldownScale, Curve{Base: 1, PerP: -0.04, Min: 0.25, Max: 1}},
		{&p.Curves.DeadlineSlack, Curve{Base: 3, PerP: -0.08, Min: 1.4, Max: 3}},
		{&p.Curves.RewardMultiplier, Curve{Base: 1, PerP: 0.08, Min: 1, Max: 4}},
		{&p.Curves.CostMultiplier, Curve{Base: 1, PerP: 0.06, Min: 1, Max: 5}},
		{&p.Curves.DisruptionRate, Curve{PerP: 0.1, Max: 3}},
	} {
		if *entry.curve == (Curve{}) {
			*entry.curve = entry.suggested
		}
	}

	if cfg.OrderKinds == nil {
		cfg.OrderKinds = map[OrderKind]OrderKindConfig{
			"standard": {Weight: Curve{Base: 1, Min: 1, Max: 1}, MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1},
		}
	}
	o := &cfg.Orders
	if o.MinSpawnGapTicks == 0 {
		o.MinSpawnGapTicks = 12
	}
	if o.RewardBulkBase == 0 {
		o.RewardBulkBase = 0.6
	}
	if o.RewardBulkPerBox == 0 {
		o.RewardBulkPerBox = 0.4
	}
	if o.ExpireFineDivisor == 0 {
		o.ExpireFineDivisor = 4
	}
	if o.MinRouteTicks == 0 {
		o.MinRouteTicks = 5
	}
	if o.MinDeadlineTicks == 0 {
		o.MinDeadlineTicks = 10
	}
	if o.UnreachableLegTicks == 0 {
		o.UnreachableLegTicks = 20
	}
	if o.LatePayMultiplier == 0 {
		o.LatePayMultiplier = 0.6
	}
	if o.RewardBase == nil {
		o.RewardBase = map[string]int{}
	}
	for id := range cfg.Items {
		if o.RewardBase[id] == 0 {
			o.RewardBase[id] = 40
		}
	}

	for i := range cfg.Chargers {
		if cfg.Chargers[i].Capacity == 0 {
			cfg.Chargers[i].Capacity = 1
		}
	}
	for class, cc := range cfg.CarClasses {
		if cc.Capacity == 0 {
			cc.Capacity = 4
		}
		if cc.MaxBattery == 0 {
			cc.MaxBattery = 24
		}
		if cc.StepCost == 0 {
			cc.StepCost = 1
		}
		if cfg.Economy != nil && cc.AgingSteps == 0 {
			cc.AgingSteps = 5000
		}
		cfg.CarClasses[class] = cc
	}
	// Every city needs a ladder, and nothing is unlocked until a tier lists it,
	// so a synthetic config gets a tier 0 that unlocks what it configures. That
	// keeps these fixtures about the mechanic under test rather than about
	// progression.
	if len(cfg.Tiers) == 0 {
		cfg.Tiers = []TierConfig{FreeStartTier(cfg)}
	}
	return cfg
}

// defaultEconomyConfig is opt-in so unrelated fixtures do not acquire bills.
func defaultEconomyConfig() *EconomyConfig {
	return &EconomyConfig{
		ParkedWageShare:     0.25,
		DepotRentPerMonth:   10,
		ChargerRentPerMonth: 5,
		ResaleShare:         0.7,
		ResaleFloor:         0.2,
		ResaleLifeFactor:    4,
		BillingDayTicks:     120,
	}
}

// defaultSatisfactionConfig is opt-in so unrelated synthetic cities retain
// legacy demand and pay.
func defaultSatisfactionConfig() *SatisfactionConfig {
	return &SatisfactionConfig{
		Start:              60,
		OnTime:             4,
		Late:               -6,
		Expired:            -15,
		Declined:           -5,
		Spoiled:            -15,
		DriftEveryTicks:    120,
		FrequencyAtZero:    1.6,
		FrequencyAt100:     0.7,
		TipMax:             0.25,
		ChurnBelow:         15,
		ChurnTicks:         1200,
		ReturnSatisfaction: 40,
		WinBackPrice:       150,
	}
}

// setTier pretends n tiers beyond the first have applied, for tests that only
// need World.Tier() to read n (pressure and closure gates).
func setTier(w *World, n int) { w.TierLog = make([]TierApplied, n+1) }

// grant unlocks a mechanic on a world whose config block was injected after
// construction. Such a block never passed through a tier, and nothing is
// unlocked until a tier lists it, so a fixture that enables a mechanic by
// assignment has to say so.
func grant(w *World, mechanics ...Mechanic) {
	if w.unlocked == nil {
		w.unlocked = map[Mechanic]bool{}
	}
	for _, m := range mechanics {
		w.unlocked[m] = true
	}
}

// applyDueTiers applies, in order, every tier whose min_tick plus council
// grace has been reached by w.Tick: exactly the stages the old fixed growth
// schedule would have applied by that tick.
func applyDueTiers(w *World) {
	for next := len(w.TierLog); next < len(w.tiers); next++ {
		t := w.tiers[next]
		if t.Requires.MinTick > w.Tick {
			return
		}
		_ = w.applyTier(next, tierApplyOpts{quiet: true})
	}
}

// lastTierTick is the tick at which the whole ladder has been applied.
func lastTierTick(cfg *CityConfig) int64 {
	return cfg.Tiers[len(cfg.Tiers)-1].Requires.MinTick
}

// applyAllTiers runs the whole ladder at its last tick.
func applyAllTiers(t *testing.T, w *World, cfg *CityConfig) {
	t.Helper()
	w.Tick = lastTierTick(cfg)
	applyDueTiers(w)
	if len(w.TierLog) != len(cfg.Tiers) {
		t.Fatalf("tiers applied = %d, want %d", len(w.TierLog), len(cfg.Tiers))
	}
}
