package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

func proceduralTestConfig() *ProceduralConfig {
	return &ProceduralConfig{
		ChunkSize: 11, ChunksPerTier: 1, LicenseBase: 40, LicenseGrowth: 1.35,
		MinTicksInTier: 10, CouncilGraceTicks: 20, ForcedFeeShare: 0.5,
		Customers: ProceduralCustomersConfig{Min: 3, Max: 6, IntervalMin: 45, IntervalMax: 80, Jitter: 15},
		Kitchens:  ProceduralKitchensConfig{Min: 1, Max: 2, MenuMin: 1, MenuMax: 1},
		Chargers:  ProceduralChargersConfig{Min: 0, Max: 1}, WaterFromTier: 3, MaxAttempts: 8,
	}
}

func proceduralTierZero() TierConfig {
	t := tierZero()
	t.Unlocks = append(t.Unlocks, string(MechProcedural))
	return t
}

func proceduralTestWorld(t *testing.T) (*World, *CityConfig) {
	t.Helper()
	cfg := tierCityConfig([]TierConfig{proceduralTierZero()})
	cfg.Procedural = proceduralTestConfig()
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorldSeeded(city, cfg, 1234)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 1000000
	return w, cfg
}

func TestProceduralShellPlacement(t *testing.T) {
	// A rectangular authored footprint reserves 3x2 chunks, not its square
	// bounding box. Partial chunks remain reserved, too.
	want := []Position{{0, 22}, {11, 22}, {22, 22}, {33, 0}, {33, 11}, {33, 22}, {0, 33}}
	for k, pos := range want {
		if got := proceduralChunkPosition(23, 20, 11, k); got != pos {
			t.Fatalf("chunk %d = %+v, want %+v", k, got, pos)
		}
	}
}

func TestProceduralEffectsAreDeterministicAndAtomic(t *testing.T) {
	w, _ := proceduralTestWorld(t)
	before := w.City.RenderASCII(nil)
	a, err := generateProceduralChunk(w.City, w.proceduralCfg, w.Seed, 0, 1, 7, 7)
	if err != nil {
		t.Fatal(err)
	}
	w.Tick = 99999
	b, err := generateProceduralChunk(w.City, w.proceduralCfg, w.Seed, 0, 1, 7, 7)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same seed/chunk changed with current tick")
	}
	c, err := generateProceduralChunk(w.City, w.proceduralCfg, w.Seed, 1, 1, 7, 7)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(a, c) {
		t.Fatal("different chunk indices generated identical effects")
	}
	if got := w.City.RenderASCII(nil); got != before {
		t.Fatal("generation mutated the source city")
	}
}

func TestProceduralTwoHundredChunksValidate(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 55)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ApplyAllTiersForTest(); err != nil {
		t.Fatal(err)
	}
	width, height := w.City.Width, w.City.Height
	p := proceduralTestConfig()
	p.Kitchens.MenuMax = min(2, len(w.City.Items))
	for k := range 200 {
		effects, err := generateProceduralChunk(w.City, p, w.Seed, k, k+11, width, height)
		if err != nil {
			t.Fatalf("chunk %d: %v", k, err)
		}
		if err := w.City.applyEffects(effects); err != nil {
			t.Fatalf("chunk %d: %v", k, err)
		}
	}
	if err := validateProceduralCity(w.City); err != nil {
		t.Fatal(err)
	}
}

func TestProceduralFallbackAlwaysValidates(t *testing.T) {
	w, _ := proceduralTestWorld(t)
	p := *w.proceduralCfg
	p.MaxAttempts = 0
	p.WaterFromTier = 0
	for k := range 20 {
		effects, err := generateProceduralChunk(w.City, &p, w.Seed, k, k+1, 7, 7)
		if err != nil {
			t.Fatalf("fallback chunk %d: %v", k, err)
		}
		if err := w.City.applyEffects(effects); err != nil {
			t.Fatal(err)
		}
		if err := validateProceduralCity(w.City); err != nil {
			t.Fatalf("fallback chunk %d: %v", k, err)
		}
	}
}

func TestFiveProceduralPurchasesGrowAndSpawn(t *testing.T) {
	w, _ := proceduralTestWorld(t)
	width, height := w.City.Width, w.City.Height
	for ordinal := range 5 {
		next := len(w.TierLog)
		if len(w.Tiers()) != next+1 {
			t.Fatal("next procedural tier missing from read-only view")
		}
		price := int(math.Round(40 * math.Pow(1.35, float64(ordinal))))
		if w.tiers[next].LicensePrice != price {
			t.Fatalf("tier %d price = %d, want %d", next, w.tiers[next].LicensePrice, price)
		}
		prior := w.TierLog[next-1].Tick
		if w.tiers[next].Requires.MinTick != prior+10 {
			t.Fatal("procedural tick requirement is not relative to prior application")
		}
		w.Tick = prior + 10
		if err := w.BuyTier(); err != nil {
			t.Fatal(err)
		}
	}
	if w.City.Width <= width || w.City.Height <= height {
		t.Fatal("five purchases did not grow both grid dimensions")
	}
	w.pressureCfg.MaxSpawnsPerTick = len(w.City.Customers)
	w.spawnOrders()
	w.Tick++
	w.spawnOrders()
	chunks := map[int]bool{}
	for _, order := range w.Orders {
		for k := range 5 {
			if strings.HasPrefix(order.CustomerID, fmt.Sprintf("proc_%d_", k)) {
				chunks[k] = true
			}
		}
	}
	if len(chunks) != 5 {
		t.Fatalf("orders reached %d of five new chunks", len(chunks))
	}
}

func TestProceduralSaveReplayIsExact(t *testing.T) {
	w, cfg := proceduralTestWorld(t)
	for i := range 5 {
		w.Tick = int64(30 + i*37)
		if err := w.BuyTier(); err != nil {
			t.Fatal(err)
		}
	}
	w.Tick = 10000
	raw, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := NewWorldSeeded(city, cfg, w.Seed+1)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if got := restored.City.RenderASCII(nil); got != w.City.RenderASCII(nil) {
		t.Fatal("procedural RenderASCII differs after tier log replay")
	}
	if !reflect.DeepEqual(restored.tiers, w.tiers) {
		t.Fatal("replay generated different tiers or used current tick for relative requirements")
	}
	again, err := json.Marshal(restored.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != string(again) {
		t.Fatal("procedural saved state did not round-trip exactly")
	}
}

func TestProceduralKitchenInheritsExplicitPreparation(t *testing.T) {
	w, _ := proceduralTestWorld(t)
	w.City.Kitchens[0].PrepTicks = map[string]int{"pizza": 9}
	w.City.Kitchens[0].Slots, w.City.Kitchens[0].Bays = 3, 2
	k := proceduralKitchen(w.City, "generated", Position{1, 1}, []string{"pizza", "unserved"})
	if k.PrepTicks["pizza"] != 9 || k.Slots != 3 || k.Bays != 2 || k.PrepTicks["unserved"] != 1 {
		t.Fatalf("generated recipe = %+v", k)
	}
	if len(w.City.Kitchens[0].PrepTicks) != 1 {
		t.Fatal("generated recipe changed its template")
	}
}

func TestProceduralFailureDoesNotRevealHiddenAuthoredRing(t *testing.T) {
	w, _ := proceduralTestWorld(t)
	for x := range 7 {
		w.City.Hidden[0][x], w.City.Hidden[6][x] = true, true
	}
	for y := range 7 {
		w.City.Hidden[y][0], w.City.Hidden[y][6] = true, true
	}
	before := w.City.RenderASCII(nil)
	p := *w.proceduralCfg
	p.MaxAttempts = 0
	if _, err := generateProceduralChunk(w.City, &p, w.Seed, 0, 1, 7, 7); err == nil {
		t.Fatal("generator silently revealed an authored hidden ring")
	}
	if w.City.RenderASCII(nil) != before {
		t.Fatal("failed generation mutated the authored city")
	}
}

func TestProceduralAuthoredHelperRemainsFinite(t *testing.T) {
	last := paveTier(0, TierRequires{}, 0, 0)
	last.Unlocks = append(last.Unlocks, string(MechProcedural))
	cfg := tierCityConfig([]TierConfig{tierZero(), last})
	cfg.Procedural = proceduralTestConfig()
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.Tick = 123
	if err := w.ApplyAllTiersForTest(); err != nil {
		t.Fatal(err)
	}
	if len(w.TierLog) != len(cfg.Tiers) || len(w.tiers) != len(cfg.Tiers)+1 {
		t.Fatal("authored helper consumed procedural tiers or failed to prepare the next tier")
	}
	next := len(w.TierLog)
	if got := w.tiers[next].Requires.MinTick; got != 133 {
		t.Fatalf("next relative min tick = %d, want 133", got)
	}
	before := len(w.tiers)
	for range 5 {
		w.Tiers()
	}
	if len(w.tiers) != before {
		t.Fatal("tier view mutated the ladder")
	}
	w.Tick = 132
	if ok, _ := w.Eligible(next); ok {
		t.Fatal("procedural tier eligible before the relative minimum tick")
	}
	w.Tick = 133
	w.stepCouncil()
	if due := w.Tiers()[next].CouncilDueTick; due != 153 {
		t.Fatalf("council due = %d, want 153", due)
	}
	w.Tick = 153
	w.stepCouncil()
	if len(w.TierLog) != next+1 || !w.TierLog[next].Forced {
		t.Fatal("council did not force the next procedural tier")
	}
	if got := w.tiers[len(w.TierLog)].Requires.MinTick; got != 163 {
		t.Fatalf("forced tier next minimum tick = %d, want 163", got)
	}
}

func TestProceduralMultipleChunksAndFailedTierAreAtomic(t *testing.T) {
	cfg := tierCityConfig([]TierConfig{proceduralTierZero()})
	cfg.Procedural = proceduralTestConfig()
	cfg.Procedural.ChunksPerTier = 2
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 10000
	w.Tick = 10
	if err := w.BuyTier(); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{"proc_0_", "proc_1_"} {
		found := false
		for _, customer := range w.City.Customers {
			found = found || strings.HasPrefix(customer.ID, prefix)
		}
		if !found {
			t.Fatalf("purchased tier omitted chunk %s", prefix)
		}
	}
	if err := validateProceduralCity(w.City); err != nil {
		t.Fatal(err)
	}
	w.Tick = 20
	before := w.City.RenderASCII(nil)
	money, applied, ladder := w.Ledger.Money, len(w.TierLog), len(w.tiers)
	// Force the next-tier probe to fail even its fallback, after the current
	// tier's effects have succeeded on the disposable city.
	w.proceduralCfg.Kitchens.Min = 10000
	w.proceduralCfg.Kitchens.Max = 10000
	w.proceduralCfg.MaxAttempts = 0
	if err := w.BuyTier(); err == nil {
		t.Fatal("an invalid next generated tier was accepted")
	}
	if w.City.RenderASCII(nil) != before || w.Ledger.Money != money || len(w.TierLog) != applied || len(w.tiers) != ladder {
		t.Fatal("generator failure partially committed city, money, tier log or ladder")
	}
}

func TestProceduralConfiguredButLockedDoesNotExtend(t *testing.T) {
	cfg := tierCityConfig([]TierConfig{tierZero()})
	cfg.Procedural = proceduralTestConfig()
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if w.Unlocked(MechProcedural) || len(w.tiers) != len(cfg.Tiers) {
		t.Fatal("configured but locked generation extended the tier ladder")
	}
	if err := w.ensureNextProceduralTier(); err != nil {
		t.Fatal(err)
	}
	if len(w.tiers) != len(cfg.Tiers) {
		t.Fatal("locked procedural mutation generated a tier")
	}
}
