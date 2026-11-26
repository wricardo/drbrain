package engine

import (
	"errors"
	"fmt"
	"slices"
	"sort"
)

var (
	ErrInvalidDispatchRule = errors.New("invalid dispatcher rule")
	ErrNoDispatchRule      = errors.New("dispatcher rule not found")
	ErrDispatchRuleLimit   = errors.New("dispatcher rule limit reached")
)

// DispatchRule is a saved first-match policy. Empty filters match every value;
// MaxBoxes zero means unlimited. Lower priorities run first, with ID as a tie.
type DispatchRule struct {
	ID                string
	Priority          int
	Enabled           bool
	Kinds             []string
	Districts         []string
	Classes           []string
	MaxBoxes          int
	MinPay            int
	Pick              string
	AutoDecline       bool
	AssignedThisMonth int `json:",omitempty"`
	DeclinedThisMonth int `json:",omitempty"`
	CounterMonth      int `json:",omitempty"`
}

func cloneDispatchRules(rules []DispatchRule) []DispatchRule {
	out := make([]DispatchRule, len(rules))
	copy(out, rules)
	for i := range out {
		out[i].Kinds = slices.Clone(rules[i].Kinds)
		out[i].Districts = slices.Clone(rules[i].Districts)
		out[i].Classes = slices.Clone(rules[i].Classes)
	}
	return out
}

func dispatchRuleBefore(a, b DispatchRule) bool {
	if a.Priority != b.Priority {
		return a.Priority < b.Priority
	}
	return a.ID < b.ID
}

func (w *World) requireDispatcher() error {
	if err := w.guard(); err != nil {
		return err
	}
	if err := w.requireMechanic(MechDispatcher, "dispatcher"); err != nil {
		return err
	}
	if w.automationCfg == nil || w.automationCfg.MaxRules <= 0 || !w.Licenses[string(LicenseDispatcher)] {
		return errLocked("dispatcher licence")
	}
	return nil
}

func invalidDispatchRule(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidDispatchRule, fmt.Sprintf(format, args...))
}

func (w *World) validateDispatchRule(rule DispatchRule) error {
	if rule.Priority < 0 || rule.MaxBoxes < 0 || rule.MinPay < 0 {
		return invalidDispatchRule("priority, maxBoxes and minPay must be non-negative")
	}
	switch rule.Pick {
	case "nearest", "least_loaded", "most_battery":
	default:
		return invalidDispatchRule("pick must be nearest, least_loaded or most_battery")
	}
	for _, filter := range []struct {
		name   string
		values []string
	}{
		{"kinds", rule.Kinds}, {"districts", rule.Districts}, {"classes", rule.Classes},
	} {
		for i, value := range filter.values {
			if slices.Contains(filter.values[:i], value) {
				return invalidDispatchRule("duplicate %s value %q", filter.name, value)
			}
			known := false
			switch filter.name {
			case "kinds":
				known = slices.Contains(orderKindOrder[:], OrderKind(value))
			case "districts":
				_, known = w.City.Districts[value]
			case "classes":
				_, known = w.carClasses[value]
			}
			if !known {
				return invalidDispatchRule("unknown %s value %q", filter.name, value)
			}
		}
	}
	return nil
}

// UpsertRule creates a generated ID when ID is empty; otherwise it edits an
// existing policy without accepting client-supplied counters.
func (w *World) UpsertRule(rule DispatchRule) error {
	if err := w.requireDispatcher(); err != nil {
		return err
	}
	if err := w.validateDispatchRule(rule); err != nil {
		return err
	}
	index := -1
	if rule.ID != "" {
		for i := range w.Rules {
			if w.Rules[i].ID == rule.ID {
				index = i
				break
			}
		}
		if index < 0 {
			return fmt.Errorf("%w %q", ErrNoDispatchRule, rule.ID)
		}
	} else {
		if len(w.Rules) >= w.automationCfg.MaxRules {
			return ErrDispatchRuleLimit
		}
		w.NextRuleSeq = max(1, w.NextRuleSeq)
		for {
			rule.ID = fmt.Sprintf("rule_%d", w.NextRuleSeq)
			w.NextRuleSeq++
			if !slices.ContainsFunc(w.Rules, func(r DispatchRule) bool { return r.ID == rule.ID }) {
				break
			}
		}
	}
	rule.AssignedThisMonth, rule.DeclinedThisMonth = 0, 0
	rule.CounterMonth = w.dispatchMonth()
	if index >= 0 {
		old := w.Rules[index]
		rule.AssignedThisMonth, rule.DeclinedThisMonth, rule.CounterMonth = old.AssignedThisMonth, old.DeclinedThisMonth, old.CounterMonth
	}
	rule.Kinds, rule.Districts, rule.Classes = slices.Clone(rule.Kinds), slices.Clone(rule.Districts), slices.Clone(rule.Classes)
	if index >= 0 {
		w.Rules[index] = rule
	} else {
		w.Rules = append(w.Rules, rule)
	}
	slices.SortFunc(w.Rules, func(a, b DispatchRule) int {
		if dispatchRuleBefore(a, b) {
			return -1
		}
		if dispatchRuleBefore(b, a) {
			return 1
		}
		return 0
	})
	w.emit(EventDispatcherRule, nil, "updated dispatcher rule "+rule.ID)
	return nil
}

// DeleteRule removes one existing policy.
func (w *World) DeleteRule(id string) error {
	if err := w.requireDispatcher(); err != nil {
		return err
	}
	for i := range w.Rules {
		if w.Rules[i].ID == id {
			w.Rules = slices.Delete(w.Rules, i, i+1)
			w.emit(EventDispatcherRule, nil, "deleted dispatcher rule "+id)
			return nil
		}
	}
	return fmt.Errorf("%w %q", ErrNoDispatchRule, id)
}

// ReorderRules requires a complete permutation, so missing/duplicate IDs never
// partially change the policy. Explicit ordering replaces numeric priorities.
func (w *World) ReorderRules(ids []string) error {
	if err := w.requireDispatcher(); err != nil {
		return err
	}
	if len(ids) != len(w.Rules) {
		return invalidDispatchRule("ids must contain every rule exactly once")
	}
	ordered := make([]DispatchRule, len(ids))
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return invalidDispatchRule("duplicate rule ID %q", id)
		}
		index := slices.IndexFunc(w.Rules, func(r DispatchRule) bool { return r.ID == id })
		if index < 0 {
			return invalidDispatchRule("unknown rule ID %q", id)
		}
		ordered[i] = w.Rules[index]
		ordered[i].Priority = i
	}
	w.Rules = ordered
	w.emit(EventDispatcherRule, nil, "reordered dispatcher rules")
	return nil
}

func (w *World) dispatchMonth() int { return int(w.Tick / int64(w.ticksPerMonth)) }

// DispatchRules is an isolated current-month view; reading a new month does not
// rewrite the save or erase the previous month's counters.
func (w *World) DispatchRules() []DispatchRule {
	out := cloneDispatchRules(w.Rules)
	for i := range out {
		if out[i].CounterMonth != w.dispatchMonth() {
			out[i].AssignedThisMonth, out[i].DeclinedThisMonth = 0, 0
			out[i].CounterMonth = w.dispatchMonth()
		}
	}
	return out
}

func (w *World) countDispatch(rule *DispatchRule, declined bool) {
	if rule.CounterMonth != w.dispatchMonth() {
		rule.CounterMonth = w.dispatchMonth()
		rule.AssignedThisMonth, rule.DeclinedThisMonth = 0, 0
	}
	if declined {
		rule.DeclinedThisMonth++
	} else {
		rule.AssignedThisMonth++
	}
}

func (w *World) dispatchMatches(rule *DispatchRule, order *Order) bool {
	return (len(rule.Kinds) == 0 || slices.Contains(rule.Kinds, string(order.EffectiveKind()))) &&
		(len(rule.Districts) == 0 || slices.Contains(rule.Districts, w.CustomerDistrict(order.CustomerID))) &&
		(rule.MaxBoxes == 0 || order.Boxes() <= rule.MaxBoxes) && order.Reward >= rule.MinPay
}

// dispatchEstimate deliberately shares the deadline quotation, including prep
// time and kind multipliers. Reachability is checked separately: the deadline
// estimator's long-haul substitute is not proof that a blocked route exists.
func (w *World) dispatchEstimate(car *Car, order *Order) (int, bool) {
	kitchen, ok := w.kitchenByID(order.KitchenID)
	if !ok {
		return 0, false
	}
	customer, ok := w.customerByID(order.CustomerID)
	if !ok {
		return 0, false
	}
	pickup := w.routeDistance(car.Pos, kitchen.Pos)
	if pickup < 0 || w.routeDistance(kitchen.Pos, customer.Pos) < 0 {
		return 0, false
	}
	estimate := w.kindDeadlineWindow(order, w.estimateFrom(car.Pos, kitchen.Pos, customer.Pos, order.ReadyTick))
	deadline := order.DeadlineTick
	if !order.DeadlineQuoted {
		deadline = max(deadline, w.Tick+estimate)
	}
	return pickup, w.Tick+estimate <= deadline
}

func (w *World) stepDispatcher() {
	if w.RunOver || len(w.Rules) == 0 || w.automationCfg == nil || !w.Unlocked(MechDispatcher) || !w.Unlocked(MechRoutePlanner) || !w.Licenses[string(LicenseDispatcher)] || !w.Licenses[string(LicenseRoutePlanner)] {
		return
	}
	pending := make([]*Order, 0)
	for _, order := range w.Orders {
		if order.State == OrderPending && !order.Expired(w.Tick) {
			pending = append(pending, order)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].DeadlineTick != pending[j].DeadlineTick {
			return pending[i].DeadlineTick < pending[j].DeadlineTick
		}
		return pending[i].ID < pending[j].ID
	})
	for _, order := range pending {
		for i := range w.Rules {
			rule := &w.Rules[i]
			if !rule.Enabled || !w.dispatchMatches(rule, order) {
				continue
			}
			var best *Car
			bestDistance, bestLoad := 0, 0
			possible := false
			rules := rulesForKind(order.EffectiveKind())
			if rules == nil {
				break
			}
			for _, car := range w.Cars {
				if !car.AutoRun || (len(rule.Classes) > 0 && !slices.Contains(rule.Classes, car.ClassName)) || car.Class.Capacity < order.Boxes() {
					continue
				}
				distance, feasible := w.dispatchEstimate(car, order)
				if !feasible {
					continue
				}
				// Full holds and reserved pickups are temporary, not evidence that
				// a job should be thrown away. They still exclude assignment now.
				possible = true
				if rules.canAssign(w, order, car) != nil {
					continue
				}
				load := car.Load() + w.reservedBoxes(car.ID, order.ID)
				better := best == nil
				if best != nil {
					switch rule.Pick {
					case "nearest":
						better = distance < bestDistance || (distance == bestDistance && car.ID < best.ID)
					case "least_loaded":
						better = load < bestLoad || (load == bestLoad && car.ID < best.ID)
					case "most_battery":
						better = car.Battery > best.Battery || (car.Battery == best.Battery && car.ID < best.ID)
					}
				}
				if better {
					best, bestDistance, bestLoad = car, distance, load
				}
			}
			if best != nil {
				if w.AssignOrder(order.ID, best.ID) == nil {
					w.countDispatch(rule, false)
				}
			} else if rule.AutoDecline && !possible {
				if w.DeclineOrder(order.ID) == nil {
					w.countDispatch(rule, true)
				}
			}
			break
		}
	}
}
