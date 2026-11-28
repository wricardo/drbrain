package engine

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestCurveClamps(t *testing.T) {
	c := Curve{Base: 2, PerP: -0.5, Min: 1, Max: 3}
	for _, tt := range []struct{ p, want float64 }{{-10, 3}, {0, 2}, {1, 1.5}, {10, 1}} {
		if got := c.At(tt.p); got != tt.want {
			t.Fatalf("At(%g) = %g, want %g", tt.p, got, tt.want)
		}
	}
}

func TestPressureUsesTimeInCurrentTier(t *testing.T) {
	w, cfg := tierWorld(t, []TierConfig{tierZero(), paveTier(TierRequires{})})
	w.pressureCfg.AlphaPerMonth = 0.25
	w.Tick = w.ticksPerMonth
	if got := w.Pressure(); got != 0.25 {
		t.Fatalf("pressure after month = %g, want .25", got)
	}
	if err := w.ApplyNextTierForTest(); err != nil {
		t.Fatal(err)
	}
	// A licence resets time-in-tier; tier contributes exactly one.
	if got := w.Pressure(); got != 1 {
		t.Fatalf("pressure after purchase = %g, want 1", got)
	}
	w.Tick += 2 * w.ticksPerMonth
	if got := w.Pressure(); got != 1.5 {
		t.Fatalf("pressure two months later = %g, want 1.5", got)
	}
	saved := w.ExportState()
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored.pressureCfg = w.pressureCfg
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if restored.Pressure() != w.Pressure() {
		t.Fatalf("restored pressure = %g, want %g", restored.Pressure(), w.Pressure())
	}
}

func TestPressureTargetAndCooldown(t *testing.T) {
	w := orderWorld(t)
	w.pressureCfg.AlphaPerMonth = 1
	w.pressureCfg.Curves.TargetPerCustomer = Curve{Base: 1, PerP: 0.5, Min: 1, Max: 20}
	w.pressureCfg.Curves.CooldownScale = Curve{Base: 1, PerP: -0.25, Min: 0, Max: 1}
	cu := w.City.Customers[0]
	for _, tt := range []struct {
		months   int64
		target   int
		cooldown int64
	}{
		{0, 1, 20}, {2, 2, 10}, {4, 3, 1}, {10, 6, 1},
	} {
		w.Tick = tt.months * w.ticksPerMonth
		if got := w.TargetActive(); got != tt.target {
			t.Fatalf("month %d target = %d, want %d", tt.months, got, tt.target)
		}
		w.advanceCooldown(cu, "pizza")
		if got := w.spawn.NextEligibleTick[cu.ID] - w.Tick; got != tt.cooldown {
			t.Fatalf("month %d cooldown = %d, want %d", tt.months, got, tt.cooldown)
		}
	}
}

func TestMultiSpawnDistinctBoundedAndDeterministic(t *testing.T) {
	run := func(seed uint64) []byte {
		w := orderWorld(t)
		w.Seed = seed
		original := w.City.Customers[0]
		w.City.Customers = nil
		for i := range 8 {
			cu := original
			cu.ID = fmt.Sprintf("customer_%d", i)
			w.City.Customers = append(w.City.Customers, cu)
		}
		w.pressureCfg.MaxSpawnsPerTick = 3
		w.pressureCfg.Curves.TargetPerCustomer = Curve{Base: 1, Min: 1, Max: 1}
		w.spawn.HasSpawned = true
		// Avoid the deliberate single-order anti-dead-air branch.
		w.spawnOneFor(w.City.Customers[0])
		for _, want := range []int{4, 7, 8} {
			w.Tick++
			w.spawnOrders()
			if got := w.ActiveOrderCount(); got != want {
				t.Fatalf("active orders = %d, want %d", got, want)
			}
			seen := map[string]bool{}
			for _, o := range w.OpenOrders() {
				if seen[o.CustomerID] {
					t.Fatalf("duplicate live order for %s", o.CustomerID)
				}
				seen[o.CustomerID] = true
			}
		}
		data, err := json.Marshal(w.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for seed := uint64(1); seed <= 4; seed++ {
		if string(run(seed)) != string(run(seed)) {
			t.Fatalf("seed %d replay differs", seed)
		}
	}
}
