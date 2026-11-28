package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// towedCars runs one execution pass against a fake server and returns how many
// tows were requested.
func towedCars(t *testing.T, s *Snapshot) int {
	t.Helper()
	snap, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	tows := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case contains(body.Query, "deliveryTowCar("):
			tows++
			_, _ = w.Write([]byte(`{"data":{"deliveryTowCar":{"tick":100}}}`))
		case contains(body.Query, "session(id:"):
			_, _ = w.Write([]byte(`{"data":{"delivery":{"session":` + string(snap) + `}}}`))
		default:
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "session", "owner")
	if _, err := Execute(context.Background(), client, s, &Decision{Stance: "serve"}, newFleetLedger(), 10); err != nil {
		t.Fatal(err)
	}
	return tows
}

// The tow reflex is a reachability test, not "battery is almost zero": a car
// with a little charge that cannot reach any charging tile idles forever, and
// nothing else will ever move it.
func TestTowsCarWithSomeBatteryThatCannotReachACharger(t *testing.T) {
	car := scooter("car_a", 6)
	car.Battery = 2
	if n := towedCars(t, corridor([]Car{car}, nil)); n != 1 {
		t.Fatalf("tows = %d, want 1: car_a is 6 steps from the depot with battery 2", n)
	}
}

func TestDoesNotTowCarThatCanStillReachACharger(t *testing.T) {
	car := scooter("car_a", 2)
	car.Battery = 2
	if n := towedCars(t, corridor([]Car{car}, nil)); n != 0 {
		t.Fatalf("tows = %d, want 0: car_a reaches the depot in 2 steps", n)
	}
}

// The server caps a query at complexity 1000, and every aliased quote costs
// something, so a city with many customers must be quoted in several requests
// rather than one.
func TestBuildQuotesAreBatchedUnderTheComplexityLimit(t *testing.T) {
	const perRequest = 40
	var customers []Point
	for i := 0; i < 30; i++ {
		customers = append(customers, Point{ID: "c", Name: "C", X: i, Y: 5})
	}
	s := &Snapshot{
		City:           City{Width: 40, Height: 11, Customers: customers},
		Infrastructure: &Infrastructure{AllowedKinds: []string{"ROAD_GROUND", "BRIDGE"}},
		Ledger:         Ledger{Money: 1000},
	}
	requests, quotes := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		requests++
		n := 0
		for i := 0; i+len("buildQuote(") <= len(body.Query); i++ {
			if body.Query[i:i+len("buildQuote(")] == "buildQuote(" {
				n++
			}
		}
		quotes += n
		if n > perRequest {
			_, _ = w.Write([]byte(`{"errors":[{"message":"operation has complexity too high"}]}`))
			return
		}
		out := map[string]any{}
		for i := 0; i < n; i++ {
			out["q"+itoa(i)] = map[string]any{"price": 1, "valid": true, "reason": ""}
		}
		raw, _ := json.Marshal(map[string]any{"data": map[string]any{"delivery": out}})
		_, _ = w.Write(raw)
	}))
	defer srv.Close()
	client := NewClient(srv.URL, "session", "owner")
	if _, err := client.buildOptions(context.Background(), s, &Analysis{}); err != nil {
		t.Fatalf("buildOptions: %v (requests=%d quotes=%d)", err, requests, quotes)
	}
	if requests < 2 {
		t.Fatalf("requests = %d, want the %d quotes split across several", requests, quotes)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
