package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInfrastructureConfigRequiresEveryAuthoredKnob(t *testing.T) {
	settings := InfrastructureConfig{
		Prices: InfrastructurePrices{Charger: 150, RoadGround: 30, RoadDemolish: 150, Bridge: 250, Depot: 1200, ChargingHub: 400},
		Limits: InfrastructureLimits{Chargers: 6, HubLevels: 3},
	}
	base, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"enabled", "prices.charger", "prices.road_ground", "prices.road_demolish", "prices.bridge", "prices.depot", "prices.charging_hub", "limits.chargers", "limits.hub_levels"} {
		for _, null := range []bool{false, true} {
			var doc map[string]any
			if err := json.Unmarshal(base, &doc); err != nil {
				t.Fatal(err)
			}
			parent, key := configFieldParent(doc, field)
			if null {
				parent[key] = nil
			} else {
				delete(parent, key)
			}
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			var decoded InfrastructureConfig
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			problems := validateInfrastructureConfig(&CityConfig{Infrastructure: &decoded})
			if !strings.Contains(strings.Join(problems, "\n"), "infrastructure."+field+" is required") {
				t.Fatalf("missing/null %s accepted: %v", field, problems)
			}
		}
	}
	var decoded InfrastructureConfig
	if err := json.Unmarshal(base, &decoded); err != nil {
		t.Fatal(err)
	}
	if problems := validateInfrastructureConfig(&CityConfig{Infrastructure: &decoded}); len(problems) != 0 {
		t.Fatal(problems)
	}
}

func TestInfrastructureConfigRejectsNegativeKnobsAndUnknownKeys(t *testing.T) {
	base, err := json.Marshal(InfrastructureConfig{})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"prices.charger", "prices.road_ground", "prices.road_demolish", "prices.bridge", "prices.depot", "prices.charging_hub", "limits.chargers", "limits.hub_levels"} {
		var doc map[string]any
		if err := json.Unmarshal(base, &doc); err != nil {
			t.Fatal(err)
		}
		parent, key := configFieldParent(doc, field)
		parent[key] = -1
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var decoded InfrastructureConfig
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		problems := validateInfrastructureConfig(&CityConfig{Infrastructure: &decoded})
		if !strings.Contains(strings.Join(problems, "\n"), "infrastructure."+field+" must be >= 0") {
			t.Fatalf("negative %s accepted: %v", field, problems)
		}
	}
	for _, raw := range []string{`{"enabled":false,"typo":1}`, `{"prices":{"typo":1}}`, `{"limits":{"typo":1}}`} {
		var decoded InfrastructureConfig
		if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
			t.Fatalf("unknown key accepted: %s", raw)
		}
	}
	if problems := validateInfrastructureConfig(&CityConfig{Infrastructure: &InfrastructureConfig{}}); len(problems) != 0 {
		t.Fatalf("explicit zero Go config rejected: %v", problems)
	}
}
