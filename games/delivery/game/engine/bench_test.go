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
				assignBenchOrders(w)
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
		RoutePlannerPrice: 1, AutopilotPrice: 1, RechargeTo: 0.9,
		ChargeMargin: 1, IdleReturnDepot: true,
	}
	cfg.Procedural = proceduralTestConfig()
	cfg.Procedural.Kitchens.MenuMax = min(2, len(city.Items))
	cfg.Tiers[0].Unlocks = append(cfg.Tiers[0].Unlocks,
		string(MechRoutePlanner), string(MechProcedural))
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
		if err := w.applyTier(len(w.TierLog), tierApplyOpts{quiet: true}); err != nil {
			tb.Fatal(err)
		}
	}
	// Each sub-benchmark measures a fixed geography, not the generator itself.
	if next := len(w.TierLog); next < len(w.tiers) {
		w.tiers[next].Requires.MinTick = math.MaxInt64
	}
	for _, l := range []License{LicenseRoutePlanner, LicenseAutopilot} {
		if err := w.BuyLicense(l); err != nil {
			tb.Fatal(err)
		}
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
	return w
}

// assignBenchOrders stands in for the client's manual dispatch so the benchmark
// measures a fleet under load rather than 30 idle cars: every unclaimed order
// goes to the first auto-run car that can physically take it.
func assignBenchOrders(w *World) {
	for _, order := range w.Orders {
		if order.State != OrderPending || order.Expired(w.Tick) {
			continue
		}
		for _, car := range w.Cars {
			if !car.AutoRun || car.Class.Capacity < order.Boxes() {
				continue
			}
			if w.AssignOrder(order.ID, car.ID) == nil {
				break
			}
		}
	}
}
