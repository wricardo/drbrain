package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"testing"
)

func TestOrderKindWeightsFollowPressure(t *testing.T) {
	w := quantityWorld(t, 40, testOrderKinds())
	cu := w.City.Customers[0]
	for _, tick := range []int64{0, 9} {
		w.Tick = tick
		bulkCount := 0
		const rolls = 4000
		for seed := uint64(0); seed < rolls; seed++ {
			w.Seed = seed
			kind, _, ok := w.rollOrderKind(cu)
			if !ok {
				t.Fatal("eligible configured kinds produced no order")
			}
			if kind == KindBulk {
				bulkCount++
			}
		}
		bulk := w.orderKindsCfg[KindBulk].Weight.At(w.Pressure())
		standard := w.orderKindsCfg[KindStandard].Weight.At(w.Pressure())
		want, got := bulk/(bulk+standard), float64(bulkCount)/rolls
		if math.Abs(got-want) > .04 {
			t.Fatalf("pressure %g bulk share %.3f, want %.3f ±.04", w.Pressure(), got, want)
		}
	}
}

func TestLockedOrderKindsDoNotSpawnOrAssign(t *testing.T) {
	w := quantityWorld(t, 40, testOrderKinds())
	w.tiers = []TierConfig{{}}
	w.unlocked = map[Mechanic]bool{}
	for seed := uint64(0); seed < 1000; seed++ {
		w.Seed = seed
		kind, _, ok := w.rollOrderKind(w.City.Customers[0])
		if !ok || kind != KindStandard {
			t.Fatalf("locked bulk entered draw: %s/%t", kind, ok)
		}
	}
	w.Orders = append(w.Orders, &Order{
		ID: "bulk", Kind: KindBulk, Quantity: 5, State: OrderPending,
		KitchenID: "k1", CustomerID: "c1", DeadlineTick: 100,
	})
	if err := w.AssignOrder("bulk", w.Cars[0].ID); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked bulk assignment error = %v, want ErrLocked", err)
	}
	w.unlocked[MechBulk] = true
	if err := w.AssignOrder("bulk", w.Cars[0].ID); err != nil {
		t.Fatalf("unlocked bulk assignment: %v", err)
	}
}

func TestOrderKindRelationshipFloors(t *testing.T) {
	w := districtWorld(t)
	settings := testOrderKinds()[KindBulk]
	settings.MinDistrictRate = .8
	settings.MinSatisfaction = 70
	w.orderKindsCfg = map[OrderKind]OrderKindConfig{KindBulk: settings}
	w.satisfactionCfg = defaultSatisfactionConfig()
	grant(w, MechBulk, MechSatisfaction)
	cu := w.City.Customers[0]
	check := func(want bool) {
		t.Helper()
		_, _, got := w.rollOrderKind(cu)
		if got != want {
			t.Fatalf("kind eligibility = %t, want %t", got, want)
		}
	}
	check(false) // Initial district service is good, but the relationship is not.
	w.setCustomerSatisfaction(cu.ID, 70)
	check(true) // The boundary itself is eligible.
	w.districtWindows = map[string]OutcomeWindow{}
	window := OutcomeWindow{}
	window.add(.79, 2)
	w.districtWindows[w.CustomerDistrict(cu.ID)] = window
	check(false)
	window = OutcomeWindow{}
	window.add(.8, 2)
	w.districtWindows[w.CustomerDistrict(cu.ID)] = window
	check(true)
	w.satisfactionCfg = nil
	check(false) // A disabled relationship mechanic cannot satisfy a floor.
}

func TestNoEligibleKindDoesNotCreateAnOrder(t *testing.T) {
	w := quantityWorld(t, 40, testOrderKinds())
	w.orderKindsCfg = map[OrderKind]OrderKindConfig{
		KindStandard: {MinSize: 1, MaxSize: 3, DeadlineMult: 1, PayMult: 1},
	}
	if w.spawnOneFor(w.City.Customers[0]) || len(w.Orders) != 0 || w.Ledger.OrdersSpawned != 0 {
		t.Fatal("zero-weight kind generated a fallback order")
	}
}

func TestBulkRulesPreservePrepQuotesAndDistrictPay(t *testing.T) {
	kinds := testOrderKinds()
	bulk := kinds[KindBulk]
	bulk.MinSize, bulk.MaxSize = 5, 5
	bulk.DeadlineMult, bulk.PayMult = 1.5, 2
	kinds = map[OrderKind]OrderKindConfig{KindBulk: bulk}
	w := quantityWorld(t, 40, kinds)
	kitchen, cu := w.City.Kitchens[0], w.City.Customers[0]
	w.City.Kitchens[0].PrepTicks = map[string]int{"pizza": 8}
	w.City.Kitchens[0].Slots = 1
	w.City.Kitchens[0].Bays = 1
	w.reputationCfg = &ReputationConfig{
		Window: 2, GlobalWindow: 2, InitialRate: .5, PayFloor: .4,
		Scores: ReputationScores{OnTime: 1, Late: .5, Declined: .5},
	}
	grant(w, MechDistrictRep, MechKitchenPrep)
	if !w.spawnOneFor(cu) {
		t.Fatal("bulk did not spawn")
	}
	o := w.Orders[0]
	if o.ReadyTick != 8 {
		t.Fatalf("ready tick %d, want 8", o.ReadyTick)
	}
	wantWindow := int64(math.Round(float64(w.estimateTicks(kitchen.Pos, cu.Pos, o.ReadyTick)) * bulk.DeadlineMult))
	if o.DeadlineTick != wantWindow {
		t.Fatalf("deadline %d, want kind multiplier on travel plus prep %d", o.DeadlineTick, wantWindow)
	}
	wantReward := int(math.Round(float64(w.rewardFor(o.Item, kitchen.Pos, cu.Pos, o.Boxes())) * bulk.PayMult))
	if o.Reward != wantReward {
		t.Fatalf("reward %d, want %d", o.Reward, wantReward)
	}
	car := w.Cars[0]
	w.Tick = 1
	car.Pos = Position{1, 1}
	o.DeadlineTick = w.Tick // Force the first-assignment route quote to extend it.
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	wantDeadline := w.Tick + int64(math.Round(float64(w.estimateFrom(car.Pos, kitchen.Pos, cu.Pos, o.ReadyTick))*bulk.DeadlineMult))
	if o.DeadlineTick != wantDeadline {
		t.Fatalf("assignment deadline %d, want %d", o.DeadlineTick, wantDeadline)
	}
	car.Pos = kitchen.Pos
	w.resolveTileInteractions(car)
	if o.State != OrderAssigned || car.Load() != 0 {
		t.Fatal("bulk pickup ignored prep completion")
	}
	w.Tick = o.ReadyTick
	w.resolveTileInteractions(car)
	if o.State != OrderPickedUp || car.Load() != 5 {
		t.Fatal("ready bulk did not occupy the full load")
	}
	wantPay := int(math.Round(float64(o.Reward) * w.DistrictPayMultiplier(cu.ID)))
	car.Pos = cu.Pos
	w.resolveTileInteractions(car)
	if o.State != OrderDone || car.Load() != 0 || o.Paid != wantPay {
		t.Fatalf("bulk settlement state/load/pay = %s/%d/%d, want done/0/%d", o.State, car.Load(), o.Paid, wantPay)
	}
}

func TestOrderKindReplayAndSaveRoundTrip(t *testing.T) {
	var previous []byte
	for replay := range 2 {
		kinds := testOrderKinds()
		if replay == 1 {
			// Reverse construction order; map storage must not affect the draw.
			kinds = map[OrderKind]OrderKindConfig{KindBulk: kinds[KindBulk], KindStandard: kinds[KindStandard]}
		}
		w := quantityWorld(t, 40, kinds)
		w.Seed = 913
		for i := range 40 {
			w.Tick = int64(i * 3)
			if !w.spawnOneFor(w.City.Customers[0]) {
				t.Fatal("replay spawn failed")
			}
		}
		data, err := json.Marshal(w.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && !bytes.Equal(data, previous) {
			t.Fatal("same seed and commands produced different saves")
		}
		previous = data
		var saved SavedState
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		restored := quantityWorld(t, 40, kinds)
		if err := restored.ImportState(saved); err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(restored.ExportState())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, got) {
			t.Fatalf("kind roundtrip differs:\n%s\n%s", data, got)
		}
	}
}

func TestOldOrderKindLoadsAsStandard(t *testing.T) {
	w := quantityWorld(t, 40, testOrderKinds())
	if !w.spawnOneFor(w.City.Customers[0]) {
		t.Fatal("spawn failed")
	}
	saved := w.ExportState()
	saved.Orders[0].Kind = ""
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(`"kind"`)) {
		t.Fatal("empty legacy kind was not omitted")
	}
	var old SavedState
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatal(err)
	}
	restored := quantityWorld(t, 40, testOrderKinds())
	if err := restored.ImportState(old); err != nil {
		t.Fatal(err)
	}
	if restored.Orders[0].Kind != KindStandard || restored.Orders[0].EffectiveKind() != KindStandard {
		t.Fatalf("restored old kind = %q, want standard", restored.Orders[0].Kind)
	}
	if (&Order{}).EffectiveKind() != KindStandard {
		t.Fatal("empty in-memory kind does not use standard rules")
	}
}
