package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func specializedKindConfig(kind OrderKind) OrderKindConfig {
	cfg := OrderKindConfig{Weight: Curve{Base: 1, Min: 1, Max: 1}, MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1}
	switch kind {
	case KindExpress:
		cfg.Mechanic, cfg.DeadlineMult, cfg.PayMult = MechExpress, .5, 2
		cfg.MinDistrictRate, cfg.LatePenaltyExtra = .7, 4
	case KindVIP:
		cfg.Mechanic, cfg.PayMult, cfg.MinDistrictRate, cfg.MinSatisfaction = MechVIP, 3, .9, 80
		cfg.OnTimeBonus, cfg.ExpirePenalty, cfg.MaxOpen = 6, 25, 1
	case KindCold:
		cfg.Mechanic, cfg.MaxCargoTicks = MechColdChain, 25
	case KindScheduled:
		cfg.Mechanic, cfg.PayMult = MechScheduled, 1.2
		cfg.LeadMin, cfg.LeadMax, cfg.WindowTicks = 60, 180, 30
	case KindBatch:
		cfg.Mechanic, cfg.DropsMin, cfg.DropsMax, cfg.BonusShare = MechBatch, 3, 3, .3
		cfg.MinSize, cfg.MaxSize = 2, 2
	}
	return cfg
}

func specializedWorld(t *testing.T, kind OrderKind) *World {
	t.Helper()
	w := quantityWorld(t, 40, testOrderKinds())
	w.orderKindsCfg = map[OrderKind]OrderKindConfig{kind: specializedKindConfig(kind)}
	grant(w, specializedKindConfig(kind).Mechanic)
	return w
}

func spawnSpecialized(t *testing.T, w *World) *Order {
	t.Helper()
	if !w.spawnOneFor(w.City.Customers[0]) {
		t.Fatal("specialized order did not spawn")
	}
	return w.Orders[len(w.Orders)-1]
}

func TestExpressLateLosesPremiumAndExtraSatisfaction(t *testing.T) {
	w := specializedWorld(t, KindExpress)
	w.satisfactionCfg = defaultSatisfactionConfig()
	grant(w, MechSatisfaction)
	o := spawnSpecialized(t, w)
	if o.Reward != 2*o.StandardReward || o.StandardReward <= 0 {
		t.Fatalf("express quote = %d, standard = %d", o.Reward, o.StandardReward)
	}
	w.Tick = o.DeadlineTick + 1
	w.completeOrder(w.Cars[0], o, w.City.Customers[0])
	want := int(math.Round(float64(o.StandardReward) * w.ordersCfg.LatePayMultiplier))
	if o.Paid != want || !o.Late {
		t.Fatalf("late express paid %d, want standard late pay %d", o.Paid, want)
	}
	s, _ := w.CustomerSatisfaction(o.CustomerID)
	if s != w.satisfactionCfg.Start+w.satisfactionCfg.Late-4 {
		t.Fatalf("late express satisfaction = %g", s)
	}
}

func TestVIPThresholdsOpenLimitAndSatisfaction(t *testing.T) {
	w := specializedWorld(t, KindVIP)
	w.satisfactionCfg = defaultSatisfactionConfig()
	grant(w, MechSatisfaction)
	cu := w.City.Customers[0]
	cfg := w.orderKindsCfg[KindVIP]
	if w.kindEligible(KindVIP, cfg, cu) {
		t.Fatal("low-satisfaction customer offered VIP")
	}
	w.setCustomerSatisfaction(cu.ID, 80)
	window := OutcomeWindow{}
	window.add(.899, 1)
	w.districtWindows = map[string]OutcomeWindow{w.CustomerDistrict(cu.ID): window}
	if w.kindEligible(KindVIP, cfg, cu) {
		t.Fatal("low-rate district offered VIP")
	}
	window = OutcomeWindow{}
	window.add(.9, 1)
	w.districtWindows[w.CustomerDistrict(cu.ID)] = window
	if !w.kindEligible(KindVIP, cfg, cu) {
		t.Fatal("VIP thresholds should include exact boundaries")
	}
	o := spawnSpecialized(t, w)
	if w.kindEligible(KindVIP, cfg, cu) {
		t.Fatal("second open VIP was eligible")
	}
	w.completeOrder(w.Cars[0], o, cu)
	if s, _ := w.CustomerSatisfaction(cu.ID); s != 86 {
		t.Fatalf("VIP on-time satisfaction = %g, want 86", s)
	}
	if !w.kindEligible(KindVIP, cfg, cu) {
		t.Fatal("completed VIP still consumed max_open")
	}
	missed := spawnSpecialized(t, w)
	w.Tick = missed.DeadlineTick + 1
	w.expireOrders()
	if s, _ := w.CustomerSatisfaction(cu.ID); s != 61 {
		t.Fatalf("VIP expired satisfaction = %g, want 61", s)
	}
}

func pickupSpecialized(t *testing.T, w *World, o *Order) *Car {
	t.Helper()
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	car.Pos = w.City.Kitchens[0].Pos
	w.resolveTileInteractions(car)
	if o.State != OrderPickedUp {
		t.Fatalf("pickup state = %s", o.State)
	}
	return car
}

func TestColdSpoilsAfterInclusiveLimitAndRecordsOutcomeOnce(t *testing.T) {
	w := specializedWorld(t, KindCold)
	w.satisfactionCfg = defaultSatisfactionConfig()
	grant(w, MechSatisfaction)
	w.Ledger.Money = 1000
	o := spawnSpecialized(t, w)
	w.Tick = 5
	o.DeadlineTick, o.DeadlineQuoted = 1000, true
	car := pickupSpecialized(t, w, o)
	if o.PickedUpTick != 5 || o.SpoilTick != 30 {
		t.Fatalf("cargo timer = picked %d / safe %d", o.PickedUpTick, o.SpoilTick)
	}
	before := w.Ledger.Money
	var outcomes []Outcome
	w.outcomeHook = func(out Outcome) { outcomes = append(outcomes, out) }
	w.Tick = 30
	w.stepOrderKinds()
	if o.State != OrderPickedUp {
		t.Fatal("cold spoiled on its inclusive safe tick")
	}
	w.Tick = 31
	w.stepOrderKinds()
	w.stepOrderKinds()
	w.expireOrders()
	if o.State != OrderSpoiled || !o.State.Terminal() || car.Load() != 0 || len(car.Cargo) != 0 {
		t.Fatalf("spoil state/cargo = %s/%d/%v", o.State, car.Load(), car.Cargo)
	}
	if w.Ledger.Money != before-o.Penalty || w.Ledger.OrdersSpoiled != 1 || w.Ledger.TerminalOutcomes() != 1 || w.Ledger.ExpiredOrders != 0 {
		t.Fatalf("spoil accounting = %+v", w.Ledger)
	}
	if len(outcomes) != 1 || outcomes[0] != OutcomeSpoiled {
		t.Fatalf("spoil outcomes = %v", outcomes)
	}
	if s, _ := w.CustomerSatisfaction(o.CustomerID); s != w.satisfactionCfg.Start+w.satisfactionCfg.Spoiled {
		t.Fatalf("spoil satisfaction = %g", s)
	}
}

func TestColdDropoffBoundary(t *testing.T) {
	for _, after := range []int64{0, 1} {
		w := specializedWorld(t, KindCold)
		o := spawnSpecialized(t, w)
		o.DeadlineTick, o.DeadlineQuoted = 1000, true
		car := pickupSpecialized(t, w, o)
		w.Tick = o.SpoilTick + after
		car.Pos = w.City.Customers[0].Pos
		w.resolveTileInteractions(car)
		w.stepOrderKinds()
		want := OrderDone
		if after > 0 {
			want = OrderSpoiled
		}
		if o.State != want || car.Load() != 0 {
			t.Fatalf("limit+%d: state/load %s/%d, want %s/0", after, o.State, car.Load(), want)
		}
	}
}

func TestColdRejectsMixedAssignmentAndPickupBothDirections(t *testing.T) {
	w := specializedWorld(t, KindCold)
	cold := spawnSpecialized(t, w)
	standard := &Order{ID: "standard", Kind: KindStandard, Quantity: 1, KitchenID: cold.KitchenID, CustomerID: cold.CustomerID, State: OrderPending, DeadlineTick: 1000}
	w.Orders = append(w.Orders, standard)
	car := w.Cars[0]
	car.addCargo("existing", 1)
	if err := w.AssignOrder(cold.ID, car.ID); err == nil || !strings.Contains(err.Error(), "cold chain: deliver first") {
		t.Fatalf("cold into loaded car: %v", err)
	}
	car.removeCargo("existing", 1)
	if err := w.AssignOrder(cold.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.AssignOrder(standard.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	car.Pos = w.City.Kitchens[0].Pos
	w.resolveTileInteractions(car)
	if cold.State != OrderPickedUp || standard.State != OrderAssigned || car.Load() != 1 {
		t.Fatal("a cold pickup allowed another previously assigned pickup")
	}
	standard.State, standard.AssignedCar = OrderPending, ""
	if err := w.AssignOrder(standard.ID, car.ID); err == nil || !strings.Contains(err.Error(), "cold chain: deliver first") {
		t.Fatalf("assignment while carrying cold: %v", err)
	}
}

func TestScheduledWaitsWithoutKitchenPrepAndKeepsAbsoluteWindow(t *testing.T) {
	w := specializedWorld(t, KindScheduled)
	o := spawnSpecialized(t, w)
	cfg := w.orderKindsCfg[KindScheduled]
	if o.ScheduledLeadTicks < 60 || o.ScheduledLeadTicks > 180 || o.ReadyTick != o.CreatedTick+o.ScheduledLeadTicks || o.DeadlineTick != o.ReadyTick+int64(cfg.WindowTicks) {
		t.Fatalf("scheduled quote = %+v", o)
	}
	if w.Unlocked(MechKitchenPrep) {
		t.Fatal("fixture unexpectedly enabled kitchen prep")
	}
	car := w.Cars[0]
	deadline := o.DeadlineTick
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	car.Pos = w.City.Kitchens[0].Pos
	w.markKitchenArrival(car)
	w.resolveTileInteractions(car)
	if o.State != OrderAssigned || car.WaitingAt == nil || o.DeadlineTick != deadline {
		t.Fatal("scheduled order picked up early or changed its window")
	}
	w.Tick = o.ReadyTick - 1
	w.resolveWaitingKitchens()
	if o.State != OrderAssigned {
		t.Fatal("scheduled food collected before readiness")
	}
	w.Tick++
	w.resolveWaitingKitchens()
	if o.State != OrderPickedUp {
		t.Fatal("courier waiting without kitchen prep did not collect scheduled order")
	}
}

func TestScheduledTargetAccountingUsesRolledLeadDespiteKitchenDelay(t *testing.T) {
	w := specializedWorld(t, KindScheduled)
	o := spawnSpecialized(t, w)
	o.ReadyTick += 200
	boundary := o.ReadyTick - o.ScheduledLeadTicks/2
	w.Tick = boundary - 1
	if w.targetOrderCount() != 0 {
		t.Fatal("scheduled order starved the live queue before midpoint")
	}
	w.Tick++
	if w.targetOrderCount() != 1 || w.ActiveOrderCount() != 1 {
		t.Fatal("scheduled order absent from target at midpoint")
	}
}

func TestSpecializedKindsRespectMechanicLocks(t *testing.T) {
	for _, kind := range []OrderKind{KindExpress, KindVIP, KindCold, KindScheduled, KindBatch} {
		w := specializedWorld(t, kind)
		w.satisfactionCfg = defaultSatisfactionConfig()
		w.setCustomerSatisfaction(w.City.Customers[0].ID, 100)
		w.tiers, w.unlocked = []TierConfig{{}}, map[Mechanic]bool{}
		cfg := w.orderKindsCfg[kind]
		if w.kindEligible(kind, cfg, w.City.Customers[0]) {
			t.Fatalf("locked %s eligible", kind)
		}
		o := &Order{ID: "locked", Kind: kind, State: OrderPending, DeadlineTick: 1000, KitchenID: "k1", CustomerID: "c1", Quantity: 1}
		w.Orders = append(w.Orders, o)
		if err := w.AssignOrder(o.ID, w.Cars[0].ID); !errors.Is(err, ErrLocked) {
			t.Fatalf("locked %s assignment = %v", kind, err)
		}
	}
}

func TestSpecializedKindsReplayAndSavedScalars(t *testing.T) {
	for _, kind := range []OrderKind{KindExpress, KindVIP, KindCold, KindScheduled, KindBatch} {
		var previous []byte
		for replay := range 2 {
			w := specializedWorld(t, kind)
			if kind == KindBatch {
				addBatchCustomers(w)
			}
			if kind == KindVIP {
				w.satisfactionCfg = defaultSatisfactionConfig()
				grant(w, MechSatisfaction)
				w.setCustomerSatisfaction(w.City.Customers[0].ID, 80)
			}
			o := spawnSpecialized(t, w)
			if kind == KindCold {
				pickupSpecialized(t, w, o)
			}
			data, err := json.Marshal(w.ExportState())
			if err != nil {
				t.Fatal(err)
			}
			if replay > 0 && !bytes.Equal(previous, data) {
				t.Fatalf("%s replay differs", kind)
			}
			previous = data
			var saved SavedState
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			restored := specializedWorld(t, kind)
			if kind == KindBatch {
				addBatchCustomers(restored)
			}
			if kind == KindVIP {
				restored.satisfactionCfg = defaultSatisfactionConfig()
				grant(restored, MechSatisfaction)
			}
			if err := restored.ImportState(saved); err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(restored.ExportState())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(data, got) {
				t.Fatalf("%s saved fields changed after reload:\n%s\n%s", kind, data, got)
			}
		}
	}
}

func TestScheduledPromisesSurviveSameTickKitchenReservations(t *testing.T) {
	w := specializedWorld(t, KindScheduled)
	w.City.Kitchens[0].PrepTicks = map[string]int{"pizza": 200}
	w.City.Kitchens[0].Slots = 1
	w.City.Kitchens[0].Bays = 1
	grant(w, MechKitchenPrep)
	first := spawnSpecialized(t, w)
	if first.ReadyTick != 200 || first.DeadlineTick != 230 {
		t.Fatalf("scheduled quote ignored prep: %+v", first)
	}
	second := spawnSpecialized(t, w)
	if first.ReadyTick < first.CreatedTick+first.ScheduledLeadTicks || first.DeadlineTick != first.ReadyTick+30 {
		t.Fatal("later reservation changed scheduled promise")
	}
	if second.ReadyTick != 400 || second.DeadlineTick != 430 {
		t.Fatalf("scheduled queue failed to reserve prep slot: %+v", second)
	}
}
