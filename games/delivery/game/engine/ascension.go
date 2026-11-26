package engine

import (
	"fmt"
	"math"
	"slices"
)

// AscensionConfig defines the repeating procedural-tier modifier pool.
type AscensionConfig struct {
	Pool []AscensionModifierConfig `json:"pool"`
}

// AscensionModifierConfig changes exactly one target. Curve and KindWeight use
// value*mult+add; an omitted mult is 1, while explicit zero is invalid.
type AscensionModifierConfig struct {
	ID             string    `json:"id"`
	Title          string    `json:"title,omitempty"`
	Description    string    `json:"description,omitempty"`
	Curve          string    `json:"curve,omitempty"`
	Mult           *float64  `json:"mult,omitempty"`
	Add            float64   `json:"add,omitempty"`
	KindWeight     OrderKind `json:"kind_weight,omitempty"`
	KitchenPrepAdd int       `json:"kitchen_prep_add,omitempty"`
	ChurnBelowAdd  float64   `json:"churn_below_add,omitempty"`
}

func cloneAscensionConfig(cfg *AscensionConfig) *AscensionConfig {
	if cfg == nil {
		return nil
	}
	copy := &AscensionConfig{Pool: slices.Clone(cfg.Pool)}
	for i := range copy.Pool {
		if value := copy.Pool[i].Mult; value != nil {
			copy.Pool[i].Mult = new(*value)
		}
	}
	return copy
}

func validateAscensionConfig(cfg *CityConfig) []string {
	if cfg.Ascension == nil {
		return nil
	}
	var problems []string
	if len(cfg.Ascension.Pool) > 0 && cfg.Procedural == nil {
		problems = append(problems, "ascension.pool requires procedural (suggested: configure procedural before adding modifiers)")
	}
	seen := make(map[string]bool)
	for i, mod := range cfg.Ascension.Pool {
		path := fmt.Sprintf("ascension.pool[%d]", i)
		if mod.ID == "" || seen[mod.ID] {
			problems = append(problems, path+".id must be nonempty and unique (suggested \"tight_slack\")")
		}
		seen[mod.ID] = true
		targets := 0
		if mod.Curve != "" {
			targets++
			switch mod.Curve {
			case "target_per_customer", "cooldown_scale", "deadline_slack", "reward_multiplier", "cost_multiplier", "disruption_rate":
			default:
				problems = append(problems, path+".curve must name a pressure curve (suggested \"deadline_slack\")")
			}
		}
		if mod.KindWeight != "" {
			targets++
			if _, ok := cfg.OrderKinds[mod.KindWeight]; !ok {
				problems = append(problems, path+".kind_weight must name a configured order kind (suggested \"standard\")")
			}
		}
		if mod.KitchenPrepAdd != 0 {
			targets++
		}
		if mod.ChurnBelowAdd != 0 {
			targets++
			if cfg.Satisfaction == nil {
				problems = append(problems, path+".churn_below_add requires satisfaction (suggested: configure satisfaction first)")
			}
		}
		if targets != 1 {
			problems = append(problems, path+" must select exactly one of curve, kind_weight, kitchen_prep_add or churn_below_add (suggested curve \"deadline_slack\")")
		}
		if mod.Mult != nil && (math.IsNaN(*mod.Mult) || math.IsInf(*mod.Mult, 0) || *mod.Mult <= 0) {
			problems = append(problems, path+".mult must be finite and > 0 (suggested 0.95)")
		}
		if math.IsNaN(mod.Add) || math.IsInf(mod.Add, 0) {
			problems = append(problems, path+".add must be finite (suggested 0.3)")
		}
		if mod.Curve == "" && mod.KindWeight == "" && (mod.Mult != nil || mod.Add != 0) {
			problems = append(problems, path+".mult/add require curve or kind_weight (suggested: omit mult/add for additive prep/churn targets)")
		}
		if mod.KitchenPrepAdd < 0 {
			problems = append(problems, path+".kitchen_prep_add must be >= 0 (suggested 2)")
		}
		if math.IsNaN(mod.ChurnBelowAdd) || math.IsInf(mod.ChurnBelowAdd, 0) || mod.ChurnBelowAdd < 0 {
			problems = append(problems, path+".churn_below_add must be finite and >= 0 (suggested 5)")
		}
	}
	return problems
}

// ModifierView describes the stacked ascension rules active in this run.
type ModifierView struct {
	ID          string
	Title       string
	Description string
	Stacks      int
}

type ascensionAdjustment struct {
	mult float64
	add  float64
}

func (a ascensionAdjustment) apply(value float64) float64 {
	return value*a.mult + a.add
}

func (a ascensionAdjustment) stack(mod AscensionModifierConfig) ascensionAdjustment {
	mult := 1.0
	if mod.Mult != nil {
		mult = *mod.Mult
	}
	return ascensionAdjustment{mult: a.mult * mult, add: a.add*mult + mod.Add}
}

type ascensionState struct {
	curves         map[string]ascensionAdjustment
	kindWeights    map[OrderKind]ascensionAdjustment
	kitchenPrepAdd int64
	churnBelowAdd  float64
	views          []ModifierView
}

// ascensionPermutation uses the shuffle step as the RNG tick argument: buying
// the same tier later must not change the modifier, or reloading could reroll it.
func ascensionPermutation(seed uint64, cycle, size int, order []int) {
	for i := range size {
		order[i] = i
	}
	label := fmt.Sprintf("ascension:%d", cycle)
	for i := size - 1; i > 0; i-- {
		j := Roll(seed, int64(i), label, i+1)
		order[i], order[j] = order[j], order[i]
	}
}

// rebuildAscension runs only when tier history changes. Hot pressure, spawning,
// preparation and relationship paths read aggregates instead of scanning history.
// The log remains the sole authority; no modifier state belongs in a save.
func (w *World) rebuildAscension() {
	w.ascension = ascensionState{}
	if w.ascensionCfg == nil || len(w.ascensionCfg.Pool) == 0 || w.proceduralCfg == nil {
		return
	}
	pool := w.ascensionCfg.Pool
	stacks := make([]int, len(pool))
	order := make([]int, len(pool))
	cycle := -1
	for _, entry := range w.TierLog {
		ordinal := entry.Index - w.authoredTierCount
		if ordinal < 0 || entry.Skipped {
			continue
		}
		if next := ordinal / len(pool); next != cycle {
			cycle = next
			ascensionPermutation(w.Seed, cycle, len(pool), order)
		}
		index := order[ordinal%len(pool)]
		stacks[index]++
		mod := pool[index]
		switch {
		case mod.Curve != "":
			if w.ascension.curves == nil {
				w.ascension.curves = make(map[string]ascensionAdjustment)
			}
			adjustment, ok := w.ascension.curves[mod.Curve]
			if !ok {
				adjustment.mult = 1
			}
			w.ascension.curves[mod.Curve] = adjustment.stack(mod)
		case mod.KindWeight != "":
			if w.ascension.kindWeights == nil {
				w.ascension.kindWeights = make(map[OrderKind]ascensionAdjustment)
			}
			adjustment, ok := w.ascension.kindWeights[mod.KindWeight]
			if !ok {
				adjustment.mult = 1
			}
			w.ascension.kindWeights[mod.KindWeight] = adjustment.stack(mod)
		case mod.KitchenPrepAdd != 0:
			w.ascension.kitchenPrepAdd += int64(mod.KitchenPrepAdd)
		case mod.ChurnBelowAdd != 0:
			w.ascension.churnBelowAdd += mod.ChurnBelowAdd
		}
	}
	for i, count := range stacks {
		if count > 0 {
			mod := pool[i]
			w.ascension.views = append(w.ascension.views, ModifierView{
				ID: mod.ID, Title: mod.Title, Description: mod.Description, Stacks: count,
			})
		}
	}
}

// Modifiers returns active modifiers in configuration order, not map order.
func (w *World) Modifiers() []ModifierView {
	return slices.Clone(w.ascension.views)
}

func (w *World) ascensionCurve(name string, base float64) float64 {
	if adjustment, ok := w.ascension.curves[name]; ok {
		return adjustment.apply(base)
	}
	return base
}

func (w *World) ascensionKindWeight(kind OrderKind, base float64) float64 {
	if adjustment, ok := w.ascension.kindWeights[kind]; ok {
		return max(0, adjustment.apply(base))
	}
	return base
}

func (w *World) ascensionKitchenPrep(base int64) int64 {
	return max(0, base+w.ascension.kitchenPrepAdd)
}

func (w *World) ascensionChurnBelow(base float64) float64 {
	return min(100, max(0, base+w.ascension.churnBelowAdd))
}
