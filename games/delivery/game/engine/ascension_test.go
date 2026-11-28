package engine

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
)

func installAscensionHistory(w *World, pool []AscensionModifierConfig, count int) {
	w.ascensionCfg = &AscensionConfig{Pool: pool}
	w.proceduralCfg = proceduralTestConfig()
	grant(w, MechProcedural)
	w.authoredTierCount = 1
	w.TierLog = []TierApplied{{Index: 0}}
	for i := range count {
		w.TierLog = append(w.TierLog, TierApplied{Index: i + 1, Tick: int64(i + 1)})
	}
	w.rebuildAscension()
}

func TestAscensionPermutationCyclesAndStacks(t *testing.T) {
	pool := []AscensionModifierConfig{
		{ID: "a", Curve: "cost_multiplier", Add: 1},
		{ID: "b", Curve: "cost_multiplier", Add: 2},
		{ID: "c", Curve: "cost_multiplier", Add: 3},
		{ID: "d", Curve: "cost_multiplier", Add: 4},
	}
	w := &World{Seed: 1234}
	previous := map[string]int{}
	for n := 1; n <= 3*len(pool); n++ {
		installAscensionHistory(w, pool, n)
		total, increased := 0, ""
		for _, mod := range w.Modifiers() {
			total += mod.Stacks
			if delta := mod.Stacks - previous[mod.ID]; delta != 0 {
				if delta != 1 || increased != "" {
					t.Fatalf("tier %d changed multiple stacks: %+v", n, w.Modifiers())
				}
				increased = mod.ID
			}
			if mod.Stacks > (n-1)/len(pool)+1 {
				t.Fatalf("tier %d repeated %s before pool exhaustion", n, mod.ID)
			}
			previous[mod.ID] = mod.Stacks
		}
		if total != n || increased == "" {
			t.Fatalf("tier %d modifier count = %d, increased %q", n, total, increased)
		}
		if n%len(pool) == 0 {
			for _, count := range previous {
				if count != n/len(pool) {
					t.Fatalf("cycle ending at tier %d did not visit each modifier once", n)
				}
			}
		}
	}
	// The caller cannot mutate the snapshot cache through the returned slice.
	views := w.Modifiers()
	views[0].Stacks = 999
	if w.Modifiers()[0].Stacks != 3 {
		t.Fatal("modifier views alias the derived cache")
	}
	first, second := make([]int, len(pool)), make([]int, len(pool))
	seenOrders := map[string]bool{}
	for seed := range uint64(32) {
		ascensionPermutation(seed, 0, len(pool), first)
		ascensionPermutation(seed, 0, len(pool), second)
		if !reflect.DeepEqual(first, second) {
			t.Fatalf("seed %d changed its permutation", seed)
		}
		raw, _ := json.Marshal(first)
		seenOrders[string(raw)] = true
	}
	if len(seenOrders) < 2 {
		t.Fatal("pool permutation ignores seed")
	}
}

func TestAscensionPressureTargetsAfterCurveClamp(t *testing.T) {
	for _, name := range []string{
		"target_per_customer", "cooldown_scale", "deadline_slack",
		"reward_multiplier", "cost_multiplier", "disruption_rate",
	} {
		t.Run(name, func(t *testing.T) {
			w := orderWorld(t)
			curve := Curve{Base: 100, Min: 2, Max: 2}
			w.pressureCfg.Curves = CurvesConfig{
				TargetPerCustomer: curve, CooldownScale: curve, DeadlineSlack: curve,
				RewardMultiplier: curve, CostMultiplier: curve, DisruptionRate: curve,
			}
			w.ordersCfg.RewardBase["pizza"] = 40
			w.ordersCfg.RewardBulkBase, w.ordersCfg.RewardBulkPerBox = 1, 0
			w.ordersCfg.DistanceBonusPerTile = 0
			installAscensionHistory(w, []AscensionModifierConfig{{ID: "pressure", Curve: name, Mult: new(0.5), Add: 0.25}}, 1)
			values := map[string]float64{
				"target_per_customer": w.targetPerCustomer(), "cooldown_scale": w.cooldownScale(),
				"deadline_slack": w.deadlineSlack(), "cost_multiplier": w.CostMultiplier(),
				"disruption_rate":   w.DisruptionRate(),
				"reward_multiplier": float64(w.rewardFor("pizza", w.City.Kitchens[0].Pos, w.City.Customers[0].Pos, 1)) / 40,
			}
			for target, got := range values {
				want := 2.0
				if target == name {
					want = 1.25
				}
				if got != want {
					t.Fatalf("%s modifier: %s = %g, want %g", name, target, got, want)
				}
			}
		})
	}
}

func TestAscensionChangesKindPreparationAndChurn(t *testing.T) {
	t.Run("kind", func(t *testing.T) {
		w := orderWorld(t)
		rule := w.orderKindsCfg[KindStandard]
		rule.Weight = Curve{}
		w.orderKindsCfg = map[OrderKind]OrderKindConfig{KindStandard: rule}
		if _, _, ok := w.rollOrderKind(w.City.Customers[0]); ok {
			t.Fatal("zero-weight kind unexpectedly spawned")
		}
		installAscensionHistory(w, []AscensionModifierConfig{{ID: "mix", KindWeight: KindStandard, Add: 1}}, 1)
		if kind, _, ok := w.rollOrderKind(w.City.Customers[0]); !ok || kind != KindStandard {
			t.Fatalf("modified kind = %s/%v, want standard/true", kind, ok)
		}
	})
	t.Run("preparation", func(t *testing.T) {
		w := kitchenWorld(t, 8, 1)
		installAscensionHistory(w, []AscensionModifierConfig{{ID: "prep", KitchenPrepAdd: 2}}, 1)
		if !w.spawnOneFor(w.City.Customers[0]) {
			t.Fatal("spawn failed")
		}
		if got := w.Orders[0].ReadyTick; got != 10 {
			t.Fatalf("ready tick = %d, want 10", got)
		}
	})
	t.Run("churn", func(t *testing.T) {
		w := satisfactionWorld(t)
		w.satisfactionCfg.ChurnBelow = 15
		w.satisfactionCfg.Declined = -5
		w.setCustomerSatisfaction("c1", 25)
		o := &Order{CustomerID: "c1", Item: "pizza"}
		w.recordCustomerOutcome(o, OutcomeDeclined)
		if _, churned := w.CustomerChurnedUntil("c1"); churned {
			t.Fatal("baseline churned above its threshold")
		}
		installAscensionHistory(w, []AscensionModifierConfig{{ID: "churn", ChurnBelowAdd: 10}}, 1)
		// Tiered test history must preserve the fixture's relationship unlock.
		w.unlocked[MechSatisfaction] = true
		w.setCustomerSatisfaction("c1", 25)
		w.recordCustomerOutcome(o, OutcomeDeclined)
		if _, churned := w.CustomerChurnedUntil("c1"); !churned {
			t.Fatal("ascension churn threshold did not affect the outcome")
		}
	})
}

func TestAscensionComposesInTierOrderAndSkipsFailedTiers(t *testing.T) {
	pool := []AscensionModifierConfig{
		{ID: "multiply", Curve: "cost_multiplier", Mult: new(2.0)},
		{ID: "add", Curve: "cost_multiplier", Add: 3},
	}
	w := &World{Seed: 8}
	installAscensionHistory(w, pool, 4)
	want := 1.0
	order := make([]int, len(pool))
	for cycle := range 2 {
		ascensionPermutation(w.Seed, cycle, len(pool), order)
		for _, index := range order {
			if index == 0 {
				want *= 2
			} else {
				want += 3
			}
		}
	}
	if got := w.ascensionCurve("cost_multiplier", 1); got != want {
		t.Fatalf("composed value = %g, want %g", got, want)
	}
	w.TierLog[1].Skipped = true
	w.rebuildAscension()
	stacks := 0
	for _, view := range w.Modifiers() {
		stacks += view.Stacks
	}
	if stacks != 3 {
		t.Fatalf("failed tier contributed a modifier: %+v", w.Modifiers())
	}
	w.TierLog = w.TierLog[:1]
	w.rebuildAscension()
	if len(w.Modifiers()) != 0 || w.ascensionCurve("cost_multiplier", 1) != 1 {
		t.Fatal("rebuilding shorter history retained stale ascension")
	}
}

func ascensionProceduralWorld(t *testing.T, seed uint64) (*World, *CityConfig) {
	t.Helper()
	cfg := tierCityConfig([]TierConfig{proceduralTierZero()})
	cfg.Procedural = proceduralTestConfig()
	cfg.Ascension = &AscensionConfig{Pool: []AscensionModifierConfig{
		{ID: "wages", Title: "Wage rise", Description: "Higher operating costs", Curve: "cost_multiplier", Mult: new(1.1)},
		{ID: "rush", KindWeight: KindStandard, Add: 1},
	}}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorldSeeded(city, cfg, seed)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 1000000
	return w, cfg
}

func TestAscensionProceduralReplayAndSaveRoundTrip(t *testing.T) {
	var previous []byte
	for range 2 {
		w, cfg := ascensionProceduralWorld(t, 1234)
		for i := range 5 {
			w.Tick = int64(30 + 37*i)
			if err := w.ApplyNextTierForTest(); err != nil {
				t.Fatal(err)
			}
			stacks := 0
			for _, view := range w.Modifiers() {
				stacks += view.Stacks
			}
			if stacks != i+1 {
				t.Fatalf("tier application failed to rebuild modifiers: %+v", w.Modifiers())
			}
		}
		raw, err := json.Marshal(w.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && !bytes.Equal(previous, raw) {
			t.Fatal("same seed and tier purchases changed exported state")
		}
		previous = raw
		var saved SavedState
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		city, err := NewCity(cfg)
		if err != nil {
			t.Fatal(err)
		}
		restored, err := NewWorldSeeded(city, cfg, 9876)
		if err != nil {
			t.Fatal(err)
		}
		if err := restored.ImportState(saved); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(w.Modifiers(), restored.Modifiers()) || w.CostMultiplier() != restored.CostMultiplier() {
			t.Fatal("import failed to reconstruct modifiers with the saved seed")
		}
		again, err := json.Marshal(restored.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, again) {
			t.Fatal("ascension run state changed after save round trip")
		}
		// Construction must own the pool and optional multiplier pointers.
		cfg.Ascension.Pool[0].ID = "changed"
		*cfg.Ascension.Pool[0].Mult = 99
		if w.ascensionCfg.Pool[0].ID != "wages" || *w.ascensionCfg.Pool[0].Mult != 1.1 {
			t.Fatal("world aliases the city's modifier pool")
		}
	}
}

func TestAscensionHotEvaluationDoesNotAllocate(t *testing.T) {
	w := &World{Seed: 3}
	installAscensionHistory(w, []AscensionModifierConfig{
		{ID: "cost", Curve: "cost_multiplier", Mult: new(1.1)},
		{ID: "kind", KindWeight: KindStandard, Add: 1},
		{ID: "prep", KitchenPrepAdd: 2}, {ID: "churn", ChurnBelowAdd: 5},
	}, 40)
	if got := testing.AllocsPerRun(100, func() {
		if w.ascensionCurve("cost_multiplier", 1) <= 1 || w.ascensionKindWeight(KindStandard, 1) != 11 || w.ascensionKitchenPrep(8) != 28 || w.ascensionChurnBelow(15) != 65 {
			panic("unexpected cached aggregate")
		}
	}); got != 0 {
		t.Fatalf("hot modifier evaluation allocated %g times", got)
	}
}

func TestAscensionValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		mod  AscensionModifierConfig
		path string
	}{
		{"id", AscensionModifierConfig{Curve: "cost_multiplier", Add: 1}, ".id"},
		{"unknown curve", AscensionModifierConfig{ID: "x", Curve: "absent", Add: 1}, ".curve"},
		{"unknown kind", AscensionModifierConfig{ID: "x", KindWeight: "absent", Add: 1}, ".kind_weight"},
		{"multiple targets", AscensionModifierConfig{ID: "x", Curve: "cost_multiplier", KitchenPrepAdd: 2}, "exactly one"},
		{"no target", AscensionModifierConfig{ID: "x", Add: 1}, "exactly one"},
		{"zero multiplier", AscensionModifierConfig{ID: "x", Curve: "cost_multiplier", Mult: new(0.0)}, ".mult"},
		{"infinite multiplier", AscensionModifierConfig{ID: "x", Curve: "cost_multiplier", Mult: new(math.Inf(1))}, ".mult"},
		{"nan add", AscensionModifierConfig{ID: "x", Curve: "cost_multiplier", Add: math.NaN()}, ".add"},
		{"prep arithmetic", AscensionModifierConfig{ID: "x", KitchenPrepAdd: 2, Add: 1}, ".mult/add"},
		{"negative prep", AscensionModifierConfig{ID: "x", KitchenPrepAdd: -1}, ".kitchen_prep_add"},
		{"invalid churn", AscensionModifierConfig{ID: "x", ChurnBelowAdd: math.Inf(1)}, ".churn_below_add"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := featureConfig()
			cfg.Ascension = &AscensionConfig{Pool: []AscensionModifierConfig{tc.mod}}
			if problems := strings.Join(validateAscensionConfig(cfg), "; "); !strings.Contains(problems, tc.path) || !strings.Contains(problems, "ascension.pool[0]") {
				t.Fatalf("validation = %q, want target path %q", problems, tc.path)
			}
		})
	}
	cfg := featureConfig()
	cfg.Ascension = &AscensionConfig{Pool: []AscensionModifierConfig{{ID: "x", Curve: "deadline_slack", Mult: new(0.95)}}}
	if problems := validateAscensionConfig(cfg); len(problems) != 0 {
		t.Fatalf("valid modifier rejected: %v", problems)
	}
	cfg.Ascension.Pool = append(cfg.Ascension.Pool, cfg.Ascension.Pool[0])
	if problems := strings.Join(validateAscensionConfig(cfg), "; "); !strings.Contains(problems, "ascension.pool[1].id") {
		t.Fatalf("duplicate modifier accepted: %q", problems)
	}
	cfg.Procedural = nil
	if problems := strings.Join(validateAscensionConfig(cfg), "; "); !strings.Contains(problems, "requires procedural") {
		t.Fatalf("ascension without procedural tiers accepted: %q", problems)
	}
}

func TestAscensionStrictDecode(t *testing.T) {
	doc := featureDocument(t)
	doc["satisfaction"] = defaultSatisfactionConfig()
	doc["ascension"] = map[string]any{"pool": []any{
		map[string]any{"id": "tight_slack", "title": "Impatient city", "description": "Deadlines 5% tighter", "curve": "deadline_slack", "mult": 0.95},
		map[string]any{"id": "standard_rush", "kind_weight": "standard", "add": 1.0},
		map[string]any{"id": "wage_rise", "curve": "cost_multiplier", "mult": 1.1},
		map[string]any{"id": "storm_season", "curve": "disruption_rate", "add": 0.3},
		map[string]any{"id": "slow_kitchens", "kitchen_prep_add": 2},
		map[string]any{"id": "fickle_customers", "churn_below_add": 5},
	}}
	cfg, err := decodeFeatureDocument(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Ascension.Pool) != 6 || cfg.Ascension.Pool[0].Mult == nil || *cfg.Ascension.Pool[0].Mult != 0.95 || cfg.Ascension.Pool[1].Mult != nil {
		t.Fatalf("modifier configuration changed during decode: %+v", cfg.Ascension)
	}
	pool := doc["ascension"].(map[string]any)["pool"].([]any)
	pool[0].(map[string]any)["curve"] = "missing"
	if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), "ascension.pool[0].curve") {
		t.Fatalf("invalid target passed strict config validation: %v", err)
	}
	pool[0].(map[string]any)["curve"] = "deadline_slack"
	pool[0].(map[string]any)["unknown_knob"] = 1
	if _, err := decodeFeatureDocument(t, doc); err == nil || !strings.Contains(err.Error(), "unknown_knob") {
		t.Fatalf("unknown modifier field passed strict decoding: %v", err)
	}
	delete(doc, "ascension")
	if cfg, err := decodeFeatureDocument(t, doc); err != nil || cfg.Ascension != nil {
		t.Fatalf("absent ascension is not backward compatible: %v", err)
	}
}
