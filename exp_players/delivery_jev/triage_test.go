package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// An order nobody can carry is declined instead of left to expire; a servable
// one is left for the normal take loop.
func TestExecuteDeclinesOnlyUnservableOrders(t *testing.T) {
	s := corridor([]Car{scooter("car_a", 0)}, []Order{
		{ID: "ord_ok", Quantity: 1, KitchenID: "k1", CustomerID: "c1", State: "PENDING", TicksLeft: 100, PayMultiplier: 1},
		{ID: "ord_big", Quantity: 99, KitchenID: "k1", CustomerID: "c1", State: "PENDING", TicksLeft: 100, PayMultiplier: 1},
	})
	snap, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var declined []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		switch {
		case contains(body.Query, "deliveryDeclineOrder("):
			declined = append(declined, fmt.Sprint(body.Variables["order"]))
			_, _ = w.Write([]byte(`{"data":{"deliveryDeclineOrder":{"tick":100}}}`))
		case contains(body.Query, "session(id:"):
			_, _ = w.Write([]byte(`{"data":{"delivery":{"session":` + string(snap) + `}}}`))
		case contains(body.Query, "deliveryMoveCar("), contains(body.Query, "deliveryClearMoves("):
			_, _ = w.Write([]byte(`{"data":{}}`))
		default:
			t.Errorf("unexpected request: %s", body.Query)
			_, _ = w.Write([]byte(`{"data":{}}`))
		}
	}))
	defer srv.Close()

	res, err := Execute(context.Background(), NewClient(srv.URL, "session", "owner"), s, &Decision{FleetTarget: 1}, newFleetLedger())
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(declined) != "[ord_big]" {
		t.Fatalf("declined=%v logs=%v", declined, res.Logs)
	}
}

// Contracts and win-backs are only asked when the turn has something to name,
// and every named id is described in its criteria.
func TestQuestionsOfferContractsAndWinBacks(t *testing.T) {
	old := winBackPrice
	winBackPrice = 150
	t.Cleanup(func() { winBackPrice = old })

	s := corridor([]Car{scooter("car_a", 0)}, nil)
	s.Tick = 100
	s.Ledger.Money = 900
	s.Offers = []Contract{
		{ID: "off_now", Kind: "district_volume", District: "core", Target: 5, MinOnTimeRate: 0.9, Bonus: 300, Penalty: 150, OfferUntilTick: 300, EndTick: 1000},
		{ID: "off_past", Kind: "district_volume", District: "core", Target: 5, OfferUntilTick: 50, EndTick: 1000},
	}
	s.Contracts = []Contract{{ID: "c_live", Kind: "zero_expiry", Bonus: 100, EndTick: 900}}
	s.Customers = []Point{{ID: "c1", Name: "C", Churned: true, ChurnedUntil: 400}}

	qs, _ := questions(s, analyze(s), 150, newFleetLedger())
	contract, ok := qs["contract"].(Choice)
	if !ok {
		t.Fatalf("no contract question: %v", qs)
	}
	if _, ok := contract.Criteria["off_now"]; !ok {
		t.Error("open offer missing from criteria")
	}
	if _, ok := contract.Criteria["off_past"]; ok {
		t.Error("expired offer offered")
	}
	wb, ok := qs["win_back"].(Choice)
	if !ok {
		t.Fatalf("no win_back question: %v", qs)
	}
	if _, ok := wb.Criteria["c1"]; !ok {
		t.Error("churned customer missing from criteria")
	}
	if _, ok := wb.Criteria["none"]; !ok {
		t.Error("win_back question has no none option")
	}

	s.Customers = nil
	s.Offers = nil
	qs, _ = questions(s, analyze(s), 150, newFleetLedger())
	if _, ok := qs["contract"]; ok {
		t.Error("contract question asked with no offers")
	}
	if _, ok := qs["win_back"]; ok {
		t.Error("win_back question asked with no churned customers")
	}
}
