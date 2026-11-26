package engine

import (
	"encoding/json"
	"math"
	"testing"
)

func addBatchCustomers(w *World) {
	for i, pos := range []Position{{1, 1}, {2, 1}, {3, 1}} {
		cu := w.City.Customers[0]
		cu.ID = "batch_customer_" + itoa(i)
		cu.Pos = pos
		w.City.Customers = append(w.City.Customers, cu)
	}
}

func batchWorld(t *testing.T) *World {
	t.Helper()
	w := specializedWorld(t, KindBatch)
	addBatchCustomers(w)
	spawnSpecialized(t, w)
	return w
}

func TestBatchSpawnLinksDistinctEligibleCustomers(t *testing.T) {
	w := batchWorld(t)
	if len(w.Orders) != 3 || w.Ledger.OrdersSpawned != 3 || w.targetOrderCount() != 3 {
		t.Fatalf("batch spawn counts orders/ledger/target = %d/%d/%d", len(w.Orders), w.Ledger.OrdersSpawned, w.targetOrderCount())
	}
	seen := make(map[string]bool)
	for _, o := range w.Orders {
		if o.BatchID == "" || o.BatchID != w.Orders[0].BatchID || o.KitchenID != "k1" || seen[o.CustomerID] {
			t.Fatalf("bad linked member: %+v", o)
		}
		seen[o.CustomerID] = true
	}
	if w.spawnOneFor(w.City.Customers[0]) {
		t.Fatal("created another batch without enough eligible distinct drops")
	}
	if len(w.Orders) != 3 {
		t.Fatal("ineligible batch partially spawned")
	}
}

func TestBatchAssignmentReservesSummedCapacityAtomically(t *testing.T) {
	w := batchWorld(t)
	car := w.Cars[0]
	car.Class.Capacity = 5
	if err := w.AssignOrder(w.Orders[1].ID, car.ID); err == nil {
		t.Fatal("batch exceeded summed capacity")
	}
	for _, o := range w.Orders {
		if o.State != OrderPending || o.AssignedCar != "" || o.DeadlineQuoted {
			t.Fatalf("capacity rejection partially assigned: %+v", o)
		}
	}
	car.Class.Capacity = 6
	if err := w.AssignOrder(w.Orders[1].ID, car.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.AssignOrder(w.Orders[0].ID, car.ID); err != nil {
		t.Fatalf("idempotent batch assignment: %v", err)
	}
	for _, o := range w.Orders {
		if o.State != OrderAssigned || o.AssignedCar != car.ID {
			t.Fatalf("batch not assigned together: %+v", o)
		}
	}
	if err := w.UnassignOrder(w.Orders[2].ID); err != nil {
		t.Fatal(err)
	}
	for _, o := range w.Orders {
		if o.State != OrderPending || o.AssignedCar != "" || !o.DeadlineQuoted {
			t.Fatalf("unassign did not release whole batch/retain quote: %+v", o)
		}
	}
	w.Orders[2].DeadlineTick = -1
	if err := w.AssignOrder(w.Orders[0].ID, car.ID); err == nil {
		t.Fatal("batch assignment accepted overdue member")
	}
	for _, o := range w.Orders {
		if o.State != OrderPending {
			t.Fatal("overdue-member rejection partially assigned")
		}
	}
}

func TestBatchDeclineAffectsAllUncollectedMembers(t *testing.T) {
	w := batchWorld(t)
	if err := w.AssignOrder(w.Orders[0].ID, w.Cars[0].ID); err != nil {
		t.Fatal(err)
	}
	before := w.Ledger.Money
	if err := w.DeclineOrder(w.Orders[2].ID); err != nil {
		t.Fatal(err)
	}
	for _, o := range w.Orders {
		if o.State != OrderDeclined || o.AssignedCar != w.Cars[0].ID {
			t.Fatalf("batch decline/history = %+v", o)
		}
	}
	if w.Ledger.DeclinedOrders != 3 || w.Ledger.Money != before || w.reservedBoxes(w.Cars[0].ID, "") != 0 {
		t.Fatal("decline did not release all reservations without a fine")
	}
	if err := w.DeclineOrder(w.Orders[0].ID); err == nil || w.Ledger.DeclinedOrders != 3 {
		t.Fatal("repeat decline changed terminal batch")
	}
}

func TestBatchCannotSplitAcrossCarsAfterPickup(t *testing.T) {
	w := batchWorld(t)
	car := w.Cars[0]
	if err := w.AssignOrder(w.Orders[0].ID, car.ID); err != nil {
		t.Fatal(err)
	}
	first := w.Orders[0]
	if !(batchKindRules{}).onPickup(w, first, car) {
		t.Fatal("first pickup failed")
	}
	if err := w.UnassignOrder(first.ID); err != nil {
		t.Fatal(err)
	}
	other := *car
	other.ID, other.Cargo, other.cargoBoxes = "other", nil, 0
	w.Cars = append(w.Cars, &other)
	if err := w.AssignOrder(w.Orders[1].ID, other.ID); err == nil {
		t.Fatal("split batch onto another vehicle after pickup")
	}
	if err := w.AssignOrder(w.Orders[1].ID, car.ID); err != nil {
		t.Fatalf("original vehicle could not resume remaining pickups: %v", err)
	}
	if err := w.DeclineOrder(first.ID); err != nil {
		t.Fatal(err)
	}
	if first.State != OrderPickedUp || w.Ledger.DeclinedOrders != 2 || car.Load() != first.Boxes() {
		t.Fatal("declining uncollected batch members changed carried cargo")
	}
}

func TestBatchBonusOnlyForEveryDropOnTime(t *testing.T) {
	for _, failure := range []string{"", "late", "expired", "declined"} {
		w := batchWorld(t)
		car := pickupSpecialized(t, w, w.Orders[0])
		total := 0
		for _, o := range w.Orders {
			total += o.Reward
		}
		for i, o := range w.Orders {
			if i == len(w.Orders)-1 {
				switch failure {
				case "late":
					o.DeadlineTick = w.Tick - 1
				case "expired":
					o.DeadlineTick = w.Tick - 1
					w.expireOrders()
					continue
				case "declined":
					// Partial cancellation is possible while kitchen prep leaves
					// another linked pickup waiting; no full-batch bonus remains.
					car.removeCargo(o.ID, o.Boxes())
					o.State = OrderAssigned
					if err := w.DeclineOrder(o.ID); err != nil {
						t.Fatal(err)
					}
					continue
				}
			}
			cu, _ := w.customerByID(o.CustomerID)
			car.Pos = cu.Pos
			w.resolveTileInteractions(car)
		}
		entries, amount := 0, 0
		for _, entry := range w.Ledger.Cash {
			if entry.Kind == CashBatchBonus {
				entries++
				amount += entry.Amount
			}
		}
		want := int(math.Round(float64(total) * .3))
		if failure != "" {
			want = 0
		}
		if amount != want || (failure == "" && entries != 1) || (failure != "" && entries != 0) {
			t.Fatalf("%q: bonus entries/amount = %d/%d, want %d", failure, entries, amount, want)
		}
		if CashBatchBonus.Category() != CashCategoryDeliveryIncome {
			t.Fatal("batch bonus omitted from delivery income")
		}
		batches := w.Batches()
		if len(batches) != 1 || len(batches[0].Members) != 3 || batches[0].Bonus != batchBonus(total, .3) || (failure == "" && (batches[0].Delivered != 3 || batches[0].OnTime != 3)) {
			t.Fatalf("batch summary = %+v", batches)
		}
	}
}

func TestBatchSummaryHistoricalNilOrdersAndStableJSON(t *testing.T) {
	w := &World{Orders: []*Order{
		nil,
		{ID: "z", BatchID: "b", State: OrderDone},
		{ID: "b", BatchID: "a", State: OrderDone, Late: true},
		{ID: "a", BatchID: "a", State: OrderPending},
	}}
	data, err := json.Marshal(w.Batches())
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"a","members":["a","b"],"delivered":1,"on_time":0,"bonus":0},{"id":"b","members":["z"],"delivered":1,"on_time":1,"bonus":0}]`
	if string(data) != want {
		t.Fatalf("batch JSON = %s, want %s", data, want)
	}
}
