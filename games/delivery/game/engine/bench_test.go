package engine

import (
	"fmt"
	"math"
	"testing"
)

// A bounded, repeated trace prevents retained order history from turning a
// longer benchmark calibration into a different workload. All setup and replay
// are outside the timer; ordinary planning, traffic, spawning and accounting are
// measured. Re-enabling auto-run maintains 30 automated cars even after a route
// exceeds a vehicle's battery range and its planner deliberately stops.
func BenchmarkAdvance(b *testing.B) {
	for _, tiers := range []int{0, 10, 30} {
		b.Run(fmt.Sprintf("procedural_tiers_%d", tiers), func(b *testing.B) {
			w := benchmarkAdvanceWorld(b, tiers)
			b.ReportMetric(float64(w.City.Width*w.City.Height), "tiles")
			b.ReportAllocs()
			traceTicks := 0
			for b.Loop() {
				if traceTicks == 256 {
					b.StopTimer()
					w = benchmarkAdvanceWorld(b, tiers)
					traceTicks = 0
					b.StartTimer()
				}
				for _, car := range w.Cars {
					car.AutoRun = true
				}
				w.Advance()
				traceTicks++
			}
			if w.RunOver || len(w.Cars) != 30 {
				b.Fatal("benchmark did not retain a live 30-car fleet")
			}
		})
	}
}

func benchmarkAdvanceWorld(tb testing.TB, proceduralTiers int) *World {
	tb.Helper()
	city, cfg, err := CityFromFile("../../maps/city.json")
	if err != nil {
		tb.Fatal(err)
	}
	cfg.Automation = &AutomationConfig{
		RoutePlannerPrice: 1, DispatcherPrice: 1, RechargeTo: 0.9,
		ChargeMargin: 1, IdleReturnDepot: true, MaxRules: 8,
	}
	cfg.Procedural = proceduralTestConfig()
	cfg.Procedural.Kitchens.MenuMax = min(2, len(city.Items))
	if len(cfg.Tiers) > 0 {
		cfg.Tiers[0].Unlocks = append(cfg.Tiers[0].Unlocks,
			string(MechRoutePlanner), string(MechDispatcher), string(MechProcedural))
	}
	w, err := NewWorldSeeded(city, cfg, 55)
	if err != nil {
		tb.Fatal(err)
	}
	w.Mode = ModeRelaxed
	w.recordCash(CashGrant, 1_000_000_000_000, nil, "", "benchmark capital")
	if err := w.ApplyAllTiersForTest(); err != nil {
		tb.Fatal(err)
	}
	for range proceduralTiers {
		if err := w.applyTier(len(w.TierLog), tierApplyOpts{forced: true, quiet: true}); err != nil {
			tb.Fatal(err)
		}
	}
	// Each sub-benchmark measures a fixed geography, not the generator itself.
	if next := len(w.TierLog); next < len(w.tiers) {
		w.tiers[next].Requires.MinTick = math.MaxInt64
	}
	if err := w.BuyLicense(LicenseRoutePlanner); err != nil {
		tb.Fatal(err)
	}
	if err := w.BuyLicense(LicenseDispatcher); err != nil {
		tb.Fatal(err)
	}
	for len(w.Cars) < 30 {
		class := "truck"
		if len(w.Cars)%2 == 0 {
			class = "scooter"
		}
		if _, err := w.BuyCar(class, w.City.Depots[0].ID); err != nil {
			tb.Fatal(err)
		}
	}
	for _, car := range w.Cars {
		if err := w.SetAutoRun(car.ID, true); err != nil {
			tb.Fatal(err)
		}
	}
	for _, rule := range []DispatchRule{
		{Enabled: true, Priority: 0, MaxBoxes: 4, Classes: []string{"scooter"}, Pick: "nearest"},
		{Enabled: true, Priority: 1, Classes: []string{"truck"}, Pick: "least_loaded"},
	} {
		if err := w.UpsertRule(rule); err != nil {
			tb.Fatal(err)
		}
	}
	return w
}
