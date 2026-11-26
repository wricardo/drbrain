package engine

import "testing"

func TestLegacyDeliveryPayIgnoresGlobalStanding(t *testing.T) {
	for _, rep := range []float64{0, 0.2, 3, 5} {
		w := orderWorld(t)
		w.Ledger.Reputation = rep
		beforeRows := len(w.Ledger.ReputationEntries)
		w.Advance()
		o := firstOrder(t, w)
		car := w.Cars[0]
		if err := w.AssignOrder(o.ID, car.ID); err != nil {
			t.Fatal(err)
		}
		driveTo(t, w, car, Position{2, 1})
		driveTo(t, w, car, Position{2, 3})
		if o.Paid != o.Reward || w.Ledger.MoneyEarned != o.Reward {
			t.Fatalf("standing %g: paid/earned = %d/%d, want %d", rep, o.Paid, w.Ledger.MoneyEarned, o.Reward)
		}
		if w.Ledger.Deliveries != 1 || w.Ledger.Reputation != w.maxReputation {
			t.Fatalf("delivery did not update aggregate: %+v", w.Ledger)
		}
		wantRows := beforeRows
		if rep != w.maxReputation {
			wantRows++
		}
		if len(w.Ledger.Cash) != 1 || len(w.Ledger.ReputationEntries) != wantRows {
			t.Fatalf("cash/reputation rows = %d/%d, want 1/%d", len(w.Ledger.Cash), len(w.Ledger.ReputationEntries), wantRows)
		}
	}
}

func TestNewWorldStartsAtInitialAggregate(t *testing.T) {
	w := orderWorld(t)
	if want := 0.9 * w.maxReputation; w.Ledger.Reputation != want {
		t.Fatalf("starting reputation = %g, want %g", w.Ledger.Reputation, want)
	}
	if got := w.DistrictPayMultiplier("c1"); got != 1 {
		t.Fatalf("disabled district pay = %g, want 1", got)
	}
}
