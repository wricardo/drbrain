package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// plan.go is the contract between the LLM and the harness: one action plan per
// turn, as a strict JSON schema whose enums are the ids that exist right now.
// The plan is the decision. The harness only refuses what the schema or the
// engine cannot carry out, and reports every refusal back next turn.

// Assign hands an order to a car. Car may be "new_<class>": the car this turn's
// purchase of that class creates.
type Assign struct {
	Order string `json:"order"`
	Car   string `json:"car"`
}

type BuildAction struct {
	Kind string `json:"kind"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

var buildKinds = []string{"CHARGER", "ROAD", "BRIDGE", "DEPOT", "CHARGING_HUB"}

type Plan struct {
	Read     string        `json:"read"`
	Assign   []Assign      `json:"assign"`
	Unassign []string      `json:"unassign"`
	Buy      []string      `json:"buy"`
	Sell     []string      `json:"sell"`
	Build    []BuildAction `json:"build"`
	BuyTier  bool          `json:"buy_tier"`
	WakeIn   int           `json:"wake_in_ticks"`
	WakeOn   []string      `json:"wake_on"`
	Notebook string        `json:"notebook"`
}

// wakeChoices are the sleep lengths the LLM may pick. A short list keeps the
// schema strict without numeric bounds, which not every provider enforces.
var wakeChoices = []int{5, 10, 15, 20, 30, 45, 60, 90, 120}

// Wake events the LLM may subscribe to. A stranded car always wakes it.
const (
	evNewOrder   = "new_order"   // a customer raised an order
	evDelivery   = "delivery"    // an order was delivered
	evExpiry     = "expiry"      // an order expired
	evCarFree    = "car_free"    // a car finished its last order
	evLowBattery = "low_battery" // a car fell below 25% battery
	evLateRisk   = "late_risk"   // an assigned order is now estimated late
	evClosure    = "closure"     // street works started
	evTier       = "tier"        // a tier became eligible, was warned, forced or applied
	evStranded   = "stranded"    // always on: a car ran out of battery and was towed
)

var wakeEvents = []string{evNewOrder, evDelivery, evExpiry, evCarFree, evLowBattery, evLateRisk, evClosure, evTier}

// maxNotebook caps the notebook the LLM carries between turns.
const maxNotebook = 800

// planSpec holds the ids a plan may name this turn, shared by the schema and
// the parser so they cannot disagree.
type planSpec struct {
	orders   []string // pending + assigned-not-picked-up
	assigned []string // assigned, not picked up: may be unassigned
	cars     []string // existing cars + new_<class>
	classes  []string // unlocked classes
	fleet    []string // existing car ids
	build    bool     // infrastructure or charger builds are available
	kinds    []string // canonical server-allowed kinds
	tier     bool     // a next tier exists
}

func newPlanSpec(s *Snapshot, m *Menu) planSpec {
	var sp planSpec
	for _, o := range s.OpenOrders {
		members := s.ActionOrders(o)
		if len(members) == 0 || o.ID != members[0].ID {
			continue
		}
		switch o.State {
		case "PENDING":
			sp.orders = append(sp.orders, o.ID)
		case "ASSIGNED":
			sp.orders = append(sp.orders, o.ID)
			sp.assigned = append(sp.assigned, o.ID)
		}
	}
	for _, c := range s.Cars {
		sp.cars = append(sp.cars, c.ID)
		sp.fleet = append(sp.fleet, c.ID)
	}
	for _, c := range s.CarClasses {
		if c.Unlocked {
			sp.classes = append(sp.classes, c.ClassName)
			sp.cars = append(sp.cars, "new_"+c.ClassName)
		}
	}
	sp.kinds = s.Infrastructure.AllowedKinds
	sp.build = len(sp.kinds) > 0
	sp.tier = s.NextTier() != nil
	for _, l := range [][]string{sp.orders, sp.assigned, sp.cars, sp.classes, sp.fleet} {
		slices.Sort(l)
	}
	return sp
}

// schema is the strict response schema. A field whose enum would be empty is
// left out, because an empty enum is invalid JSON Schema; the prompt lists the
// same fields so the LLM never sees one it cannot use.
func (sp planSpec) schema() (map[string]any, []string) {
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	enum := func(vals []string) map[string]any { return map[string]any{"type": "string", "enum": vals} }
	arr := func(items map[string]any) map[string]any { return map[string]any{"type": "array", "items": items} }

	props := map[string]any{}
	order := []string{"read"}
	props["read"] = str("one or two sentences: the situation and what this plan does about it")
	if len(sp.orders) > 0 && len(sp.cars) > 0 {
		order = append(order, "assign")
		props["assign"] = arr(map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"order", "car"},
			"properties":           map[string]any{"order": enum(sp.orders), "car": enum(sp.cars)},
		})
	}
	if len(sp.assigned) > 0 {
		order = append(order, "unassign")
		props["unassign"] = arr(enum(sp.assigned))
	}
	if len(sp.classes) > 0 {
		order = append(order, "buy")
		props["buy"] = arr(enum(sp.classes))
	}
	if len(sp.fleet) > 0 {
		order = append(order, "sell")
		props["sell"] = arr(enum(sp.fleet))
	}
	if sp.build {
		order = append(order, "build")
		props["build"] = arr(map[string]any{
			"type": "object", "additionalProperties": false,
			"required":   []string{"kind", "x", "y"},
			"properties": map[string]any{"kind": enum(sp.kinds), "x": map[string]any{"type": "integer"}, "y": map[string]any{"type": "integer"}},
		})
	}
	if sp.tier {
		order = append(order, "buy_tier")
		props["buy_tier"] = map[string]any{"type": "boolean"}
	}
	order = append(order, "wake_in_ticks", "wake_on", "notebook")
	props["wake_in_ticks"] = map[string]any{"type": "integer", "enum": wakeChoices}
	props["wake_on"] = arr(enum(wakeEvents))
	props["notebook"] = str(fmt.Sprintf("your notes for future turns, at most %d characters; replaces the previous notebook", maxNotebook))
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             order,
		"properties":           props,
	}, order
}

// parsePlan decodes the reply. Each action is checked on its own against this
// turn's ids; one bad id drops that action, not the plan, and is reported back.
func parsePlan(content string, sp planSpec) (Plan, []string, error) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	var p Plan
	if err := json.Unmarshal([]byte(strings.TrimSpace(content)), &p); err != nil {
		return Plan{}, nil, fmt.Errorf("decoding plan %q: %w", truncate(content, 200), err)
	}
	var dropped []string
	keep := func(kind, v string, allowed []string) bool {
		if slices.Contains(allowed, v) {
			return true
		}
		dropped = append(dropped, fmt.Sprintf("%s %q: not a valid id this turn", kind, v))
		return false
	}
	var assign []Assign
	seen := map[string]bool{}
	for _, a := range p.Assign {
		switch {
		case !keep("assign order", a.Order, sp.orders), !keep("assign car", a.Car, sp.cars):
		case seen[a.Order]:
			dropped = append(dropped, fmt.Sprintf("assign %s -> %s: order already assigned earlier in this plan", a.Order, a.Car))
		default:
			seen[a.Order] = true
			assign = append(assign, a)
		}
	}
	p.Assign = assign
	p.Unassign = slices.DeleteFunc(p.Unassign, func(v string) bool { return !keep("unassign", v, sp.assigned) })
	p.Buy = slices.DeleteFunc(p.Buy, func(v string) bool { return !keep("buy", v, sp.classes) })
	p.Sell = slices.DeleteFunc(p.Sell, func(v string) bool { return !keep("sell", v, sp.fleet) })
	p.Build = slices.DeleteFunc(p.Build, func(v BuildAction) bool {
		if !sp.build {
			dropped = append(dropped, "build: infrastructure is locked")
			return true
		}
		return !keep("build kind", v.Kind, sp.kinds)
	})
	if p.BuyTier && !sp.tier {
		dropped = append(dropped, "buy_tier: there is no next tier")
		p.BuyTier = false
	}
	if !slices.Contains(wakeChoices, p.WakeIn) {
		dropped = append(dropped, fmt.Sprintf("wake_in_ticks %d: not one of %v; used %d", p.WakeIn, wakeChoices, wakeChoices[1]))
		p.WakeIn = wakeChoices[1]
	}
	p.WakeOn = slices.DeleteFunc(p.WakeOn, func(v string) bool { return !keep("wake_on", v, wakeEvents) })
	if len(p.Notebook) > maxNotebook {
		dropped = append(dropped, fmt.Sprintf("notebook: %d characters, cut to %d", len(p.Notebook), maxNotebook))
		p.Notebook = p.Notebook[:maxNotebook]
	}
	return p, dropped, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// summary is the one-line form of a plan used in logs and the turn history.
func (p Plan) summary() string {
	var parts []string
	if len(p.Assign) > 0 {
		a := make([]string, len(p.Assign))
		for i, x := range p.Assign {
			a[i] = x.Order + "->" + x.Car
		}
		parts = append(parts, "assign "+strings.Join(a, ","))
	}
	if len(p.Unassign) > 0 {
		parts = append(parts, "unassign "+strings.Join(p.Unassign, ","))
	}
	if len(p.Buy) > 0 {
		parts = append(parts, "buy "+strings.Join(p.Buy, ","))
	}
	if len(p.Sell) > 0 {
		parts = append(parts, "sell "+strings.Join(p.Sell, ","))
	}
	for _, v := range p.Build {
		parts = append(parts, fmt.Sprintf("build %s at %d,%d", v.Kind, v.X, v.Y))
	}
	if p.BuyTier {
		parts = append(parts, "buy tier")
	}
	if len(parts) == 0 {
		parts = append(parts, "no actions")
	}
	on := "nothing"
	if len(p.WakeOn) > 0 {
		on = strings.Join(p.WakeOn, ",")
	}
	return fmt.Sprintf("%s; wake in %d or on %s", strings.Join(parts, "; "), p.WakeIn, on)
}
