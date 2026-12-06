package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// plan.go is the model's contract with the harness. One turn is one plan: a
// short reading, actions, and a note to itself. The harness executes actions
// only; it never adds one or substitutes one.

const maxActions = 8

// Action is one requested step. Kind selects which fields matter:
//
//	goto  — walk the shortest in-level route to Target and stop there
//	step  — one move in Dir (UP, RIGHT, DOWN or LEFT)
//	reset — restart the same map
type Action struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Dir    string `json:"dir"`
}

// Plan is one full turn.
type Plan struct {
	Read    string   `json:"read"`
	Note    string   `json:"note"`
	Actions []Action `json:"actions"`
}

// planSchema is the strict JSON schema sent with the request. Every property is
// required because strict mode rejects optional ones; unused fields are "".
func planSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"read": map[string]any{"type": "string"},
			"note": map[string]any{"type": "string"},
			"actions": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"kind":   map[string]any{"type": "string", "enum": []string{"goto", "step", "reset"}},
						"target": map[string]any{"type": "string"},
						"dir":    map[string]any{"type": "string", "enum": []string{"", "UP", "RIGHT", "DOWN", "LEFT"}},
					},
					"required": []string{"kind", "target", "dir"},
				},
			},
		},
		"required": []string{"read", "note", "actions"},
	}
}

// parsePlan decodes and checks one reply. A plan is all-or-nothing: a malformed
// action rejects the turn instead of running half of it.
func parsePlan(content string) (Plan, error) {
	var p Plan
	dec := json.NewDecoder(strings.NewReader(content))
	if err := dec.Decode(&p); err != nil {
		return Plan{}, fmt.Errorf("reply is not one JSON plan: %w", err)
	}
	if len(p.Actions) > maxActions {
		return Plan{}, fmt.Errorf("plan has %d actions, the limit is %d", len(p.Actions), maxActions)
	}
	for i := range p.Actions {
		a := &p.Actions[i]
		a.Dir = strings.ToUpper(strings.TrimSpace(a.Dir))
		a.Target = strings.TrimSpace(a.Target)
		// Some small models put the direction in target. It is the same fact;
		// move it to the field the executor reads.
		if a.Kind == "step" && a.Dir == "" && validDir(strings.ToUpper(a.Target)) {
			a.Dir = strings.ToUpper(a.Target)
			a.Target = ""
		}
		switch a.Kind {
		case "goto":
			if a.Target == "" {
				return Plan{}, fmt.Errorf("action %d: goto needs a target", i+1)
			}
		case "step":
			if !validDir(a.Dir) {
				return Plan{}, fmt.Errorf("action %d: step needs a direction, got %q", i+1, a.Dir)
			}
		case "reset":
		default:
			return Plan{}, fmt.Errorf("action %d: unknown kind %q", i+1, a.Kind)
		}
	}
	return p, nil
}

// validDir reports whether d is a move direction.
func validDir(d string) bool {
	switch d {
	case "UP", "RIGHT", "DOWN", "LEFT":
		return true
	}
	return false
}

// summary renders the plan for the log and for the next turn.
func (p Plan) summary() string {
	if len(p.Actions) == 0 {
		return "(no actions)"
	}
	parts := make([]string, len(p.Actions))
	for i, a := range p.Actions {
		switch a.Kind {
		case "goto":
			parts[i] = "goto " + a.Target
		case "step":
			parts[i] = "step " + a.Dir
		default:
			parts[i] = a.Kind
		}
	}
	return strings.Join(parts, "; ")
}
