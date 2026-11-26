package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildUsesCanonicalKindsAndSessionCredentials(t *testing.T) {
	for _, kind := range []string{"CHARGER", "ROAD", "BRIDGE", "DEPOT", "CHARGING_HUB"} {
		t.Run(kind, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Query     string         `json:"query"`
					Variables map[string]any `json:"variables"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				if !strings.Contains(request.Query, "deliveryBuild(") || !strings.Contains(request.Query, "Delivery_BuildKind!") {
					t.Errorf("unexpected build mutation: %s", request.Query)
				}
				v := request.Variables
				if v["id"] != "session" || v["kind"] != kind || v["x"] != float64(2) || v["y"] != float64(3) || v["t"] != "session-secret" {
					t.Errorf("unexpected build variables: %#v", v)
				}
				if r.Header.Get("Authorization") != "" {
					t.Error("game client must not send provider credentials")
				}
				_, _ = w.Write([]byte(`{"data":{"deliveryBuild":{"tick":1}}}`))
			}))
			defer server.Close()
			if err := NewClient(server.URL, "session", "session-secret").Build(context.Background(), kind, 2, 3); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBuildRejectsUnknownKindWithoutRequest(t *testing.T) {
	client := NewClient("http://unused.invalid", "session", "secret")
	if err := client.Build(context.Background(), "unknown", 2, 3); err == nil {
		t.Fatal("unknown build kind accepted")
	}
}

func TestBuildQuestionContainsOnlyQuotedOptions(t *testing.T) {
	s := &Snapshot{BuildOptions: []BuildOption{{Kind: "ROAD", P: Point{X: 2, Y: 3}, Price: 47, Benefit: "Connects current demand."}}}
	qs, _ := questions(s, &Analysis{}, 10, newFleetLedger())
	choice, ok := qs["build"].(Choice)
	if !ok {
		t.Fatal("generic build question absent")
	}
	if len(choice.Criteria) != 2 || !strings.Contains(choice.Criteria["ROAD:2,3"], "$47") {
		t.Fatalf("unexpected build options: %#v", choice.Criteria)
	}
	if strings.Contains(choice.Instructions, "secret") {
		t.Fatal("credentials reached build instructions")
	}
}

func TestBuildOptionsDoNotExposeSessionCredentialsToProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		encoded, _ := json.Marshal(body)
		if strings.Contains(string(encoded), "session-secret") || strings.Contains(string(encoded), "ownerToken") {
			t.Error("session credentials reached provider")
		}
		if r.Header.Get("Authorization") != "Bearer provider-secret" {
			t.Error("provider did not receive its own credential")
		}
		_, _ = w.Write([]byte(`{"model":"test","answers":{}}`))
	}))
	defer server.Close()
	s := &Snapshot{BuildOptions: []BuildOption{{Kind: "DEPOT", P: Point{X: 1, Y: 2}, Price: 20}}}
	qs, _ := questions(s, &Analysis{}, 10, newFleetLedger())
	provider := &JevClient{Model: "test", Key: "provider-secret", BaseURL: server.URL, HTTP: server.Client()}
	if _, err := provider.Ask(context.Background(), "city state", qs); err != nil {
		t.Fatal(err)
	}
}

func TestBuildOptionsUseAuthoritativeQuotePricesAndValidity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if strings.Contains(request.Query, "ownerToken") || request.Variables["t"] != nil {
			t.Error("read-only quotes must not receive session credentials")
		}
		if !strings.Contains(request.Query, "buildQuote(") {
			t.Error("missing authoritative quotes")
		}
		_, _ = w.Write([]byte(`{"data":{"delivery":{"q0":{"price":47,"valid":true,"reason":""},"q1":{"price":1,"valid":false,"reason":"locked"},"q2":{"price":1001,"valid":true,"reason":""}}}}`))
	}))
	defer server.Close()
	s := &Snapshot{Ledger: Ledger{Money: 1000}, Infrastructure: &Infrastructure{AllowedKinds: []string{"CHARGER"}}}
	an := &Analysis{Spots: []ChargerSpot{
		{P: Point{X: 1, Y: 2}},
		{P: Point{X: 2, Y: 2}},
		{P: Point{X: 3, Y: 2}},
	}}
	options, err := NewClient(server.URL, "session", "session-secret").buildOptions(context.Background(), s, an)
	if err != nil {
		t.Fatal(err)
	}
	if len(options) != 1 || options[0].Price != 47 || options[0].Kind != "CHARGER" {
		t.Fatalf("options ignored quotes: %#v", options)
	}
}

func TestQuoteBuildDecodesRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"delivery":{"buildQuote":{"price":73,"valid":false,"reason":"limit reached"}}}}`))
	}))
	defer server.Close()
	quote, err := NewClient(server.URL, "session", "secret").quoteBuild(context.Background(), "DEPOT", Point{X: 1, Y: 2})
	if err != nil {
		t.Fatal(err)
	}
	if quote.Valid || quote.Price != 73 || quote.Reason != "limit reached" {
		t.Fatalf("quote lost server fields: %#v", quote)
	}
}

func TestInfrastructureSnapshotUsesCanonicalCatalogue(t *testing.T) {
	var snapshot Snapshot
	err := json.Unmarshal([]byte(`{"seed":"18446744073709551615","infrastructure":{"enabled":true,"prices":{"charger":11,"roadGround":12,"roadDemolish":13,"bridge":14,"depot":15,"chargingHub":16},"limits":{"chargers":7,"hubLevels":3},"allowedKinds":["CHARGER","ROAD","BRIDGE","DEPOT","CHARGING_HUB"]}}`), &snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Seed != "18446744073709551615" || snapshot.Infrastructure == nil {
		t.Fatal("lost exact seed or infrastructure catalogue")
	}
	infra := snapshot.Infrastructure
	if !infra.Enabled || infra.Prices.RoadDemolish != 13 || infra.Prices.ChargingHub != 16 || infra.Limits.Chargers != 7 || infra.Limits.HubLevels != 3 || !infrastructureAllows(&snapshot, "BRIDGE") {
		t.Fatalf("lost canonical catalogue fields: %#v", infra)
	}
}
