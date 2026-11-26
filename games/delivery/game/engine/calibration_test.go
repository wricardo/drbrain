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
// it follows the scheduled city population, not the player's fleet. A constant
// pressure curve isolates the population anchor from tier and time growth.
func TestShippedCityDemandFollowsPopulation(t *testing.T) {
	city, cfg := shippedCity(t)
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 0.6, Min: 0.6, Max: 0.6}
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	// The downtown starts with two sites; the early tiers add three
	// more, the harbour adds two, and the hills add two.
	if got := w.TargetActive(); got != 1 {
		t.Fatalf("initial target = %d, want 1 from two downtown customers at 0.6", got)
	}
	wantCustomers := []struct {
		tick int64
		next int
	}{
		{180, 3},   // Corner Cafe
		{420, 5},   // harbour reveal: Dockside + Lighthouse
		{720, 6},   // Market Flats in the harbour
		{1200, 9},  // hills reveal + Office Block
		{1680, 10}, // Ridge House
		{2400, 11}, // Night Flat
	}
	for _, step := range wantCustomers {
		w.Tick = step.tick
		applyDueTiers(w)
		visible := 0
		for _, cu := range w.City.Customers {
			if !w.City.IsHidden(cu.Pos) {
				visible++
			}
		}
		if visible != step.next {
			t.Fatalf("visible customers after tick %d = %d, want %d", step.tick, visible, step.next)
		}
	}
	if got := w.TargetActive(); got != 7 {
		t.Fatalf("late-game target = %d, want 7 from eleven customers at 0.6", got)
	}
}
