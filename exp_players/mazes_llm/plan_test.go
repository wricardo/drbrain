package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParsePlanAcceptsTheThreeKinds(t *testing.T) {
	p, err := parsePlan(`{"read":"climb","note":"U(3,1) is a trap","actions":[
		{"kind":"goto","target":"U(1,3)","dir":""},
		{"kind":"step","target":"","dir":"right"},
		{"kind":"reset","target":"","dir":""}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Actions) != 3 || p.Actions[1].Dir != "RIGHT" {
		t.Fatalf("plan = %+v", p)
	}
	if got := p.summary(); got != "goto U(1,3); step RIGHT; reset" {
		t.Fatalf("summary = %q", got)
	}
}

func TestParsePlanRejectsMalformedPlans(t *testing.T) {
	for _, tc := range []struct{ name, reply string }{
		{"not json", "go up"},
		{"goto without target", `{"read":"","note":"","actions":[{"kind":"goto","target":"","dir":""}]}`},
		{"step without direction", `{"read":"","note":"","actions":[{"kind":"step","target":"","dir":""}]}`},
		{"unknown kind", `{"read":"","note":"","actions":[{"kind":"fly","target":"","dir":""}]}`},
		{"too many actions", `{"read":"","note":"","actions":[` + strings.Repeat(`{"kind":"step","target":"","dir":"UP"},`, maxActions) + `{"kind":"step","target":"","dir":"UP"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parsePlan(tc.reply); err == nil {
				t.Fatalf("expected an error for %s", tc.name)
			}
		})
	}
}

func TestPlanSchemaIsStrict(t *testing.T) {
	schema := planSchema()
	if schema["additionalProperties"] != false {
		t.Fatal("schema must reject additional properties")
	}
	req, _ := schema["required"].([]string)
	if len(req) != 3 {
		t.Fatalf("required = %v", req)
	}
	// Round-trips as JSON so the provider receives a valid schema.
	if _, err := json.Marshal(schema); err != nil {
		t.Fatal(err)
	}
}

func TestParsePlanMovesAStepDirectionFromTarget(t *testing.T) {
	p, err := parsePlan(`{"read":"","note":"","actions":[{"kind":"step","target":"right","dir":""}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Actions[0].Dir != "RIGHT" || p.Actions[0].Target != "" {
		t.Fatalf("action = %+v", p.Actions[0])
	}
}
