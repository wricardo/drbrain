package engine

import (
	"path/filepath"
	"testing"
)

// The new ladder keeps a standard opening and useful work for both small and
// large vehicles after bulk unlocks. Shares come from the authored curves,
// rather than from particular random draws or obsolete quantity-band gates.
func TestShippedOrderLadderKeepsVehiclesRelevant(t *testing.T) {
	const rolls = 4000
	for _, name := range []string{"city.json", "saopaulo.json", "saopaulo2.json"} {
		t.Run(name, func(t *testing.T) {
			city, cfg, err := CityFromFile(filepath.Join("..", "..", "maps", name))
			if err != nil {
				t.Fatal(err)
			}
			w, err := NewWorldSeeded(city, cfg, 1)
			if err != nil {
				t.Fatal(err)
			}
			standard, hasStandard := cfg.OrderKinds[KindStandard]
			bulk, hasBulk := cfg.OrderKinds[KindBulk]
			if !hasStandard || !hasBulk {
				t.Fatal("shipped city must configure standard and bulk work")
			}
			cu := w.City.Customers[0]
			for seed := uint64(0); seed < rolls; seed++ {
				w.Seed = seed
				kind, size, ok := w.rollOrderKind(cu)
				if !ok || kind != KindStandard || size < standard.MinSize || size > standard.MaxSize {
					t.Fatalf("opening order = %s/%d/%t, want configured standard size", kind, size, ok)
				}
			}
			w.unlocked[MechBulk] = true
			w.Tick = 20
			w.TierLog = nil
			w.pressureCfg.AlphaPerMonth = float64(w.ticksPerMonth)
			counts := map[OrderKind]int{}
			for seed := uint64(0); seed < rolls; seed++ {
				w.Seed = seed
				kind, size, ok := w.rollOrderKind(cu)
				if !ok {
					t.Fatal("unlocked city has no eligible work")
				}
				settings := cfg.OrderKinds[kind]
				upper := settings.MaxSize
				if settings.SizeByP != nil {
					upper = max(settings.MinSize, min(upper, int(settings.SizeByP.At(w.Pressure()))))
				}
				if size < settings.MinSize || size > upper {
					t.Fatalf("%s size %d outside configured %d..%d", kind, size, settings.MinSize, upper)
				}
				counts[kind]++
			}
			if counts[KindStandard] == 0 || counts[KindBulk] == 0 {
				t.Fatalf("late work lost a vehicle role: %v", counts)
			}
			totalWeight := standard.Weight.At(w.Pressure()) + bulk.Weight.At(w.Pressure())
			wantShare := bulk.Weight.At(w.Pressure()) / totalWeight
			gotShare := float64(counts[KindBulk]) / rolls
			if gotShare < wantShare-0.04 || gotShare > wantShare+0.04 {
				t.Fatalf("bulk share %.3f, want curve-weighted %.3f ±0.04", gotShare, wantShare)
			}
		})
	}
}

// TestShippedCityDemandFollowsPopulation guards queue depth on the shipped map:
// it follows the city's visible population, not the player's fleet. A constant
// pressure curve isolates the population anchor from tier and time growth.
func TestShippedCityDemandFollowsPopulation(t *testing.T) {
	city, cfg := shippedCity(t)
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 0.6, Min: 0.6, Max: 0.6}
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	visible := func() int {
		n := 0
		for _, cu := range w.City.Customers {
			if !w.City.IsHidden(cu.Pos) {
				n++
			}
		}
		return n
	}
	if got := w.TargetActive(); got != 1 {
		t.Fatalf("initial target = %d, want 1 from two old-town customers at 0.6", got)
	}
	// Customers visible once tier i has applied: the tutorial's two, then each
	// district's regulars. Tier 10 reveals nothing new.
	want := []int{2, 4, 7, 10, 12, 15, 18, 20, 22, 25, 25}
	for i, n := range want {
		if i > 0 {
			if err := w.applyTier(i, tierApplyOpts{forced: true, quiet: true}); err != nil {
				t.Fatalf("tier %d: %v", i, err)
			}
		}
		if got := visible(); got != n {
			t.Fatalf("visible customers after tier %d = %d, want %d", i, got, n)
		}
	}
}
