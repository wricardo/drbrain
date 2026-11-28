package engine

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func satisfactionWorld(t *testing.T) *World {
	t.Helper()
	cfg := tierCityConfig(nil)
	cfg.Satisfaction = defaultSatisfactionConfig()
	cfg.Tiers = []TierConfig{FreeStartTier(cfg)}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func TestSatisfactionOutcomesAndClamps(t *testing.T) {
	for _, tt := range []struct {
		outcome Outcome
		want    float64
	}{
		{OutcomeOnTime, 64}, {OutcomeLate, 54}, {OutcomeExpired, 45},
		{OutcomeDeclined, 55}, {OutcomeSpoiled, 45},
	} {
		t.Run(string(tt.outcome), func(t *testing.T) {
			w := satisfactionWorld(t)
			o := &Order{CustomerID: "c1", Item: "pizza"}
			w.recordOutcome(o, tt.outcome)
			if got, enabled := w.CustomerSatisfaction("c1"); !enabled || got != tt.want {
				t.Fatalf("satisfaction = %g/%v, want %g/true", got, enabled, tt.want)
			}
		})
	}
	w := satisfactionWorld(t)
	w.setCustomerSatisfaction("c1", 99)
	w.recordOutcome(&Order{CustomerID: "c1", Item: "pizza"}, OutcomeOnTime)
	if got, _ := w.CustomerSatisfaction("c1"); got != 100 {
		t.Fatalf("upper clamp = %g", got)
	}
	w.setCustomerSatisfaction("c1", 2)
	w.recordOutcome(&Order{CustomerID: "c1"}, OutcomeExpired)
	if got, _ := w.CustomerSatisfaction("c1"); got != 0 {
		t.Fatalf("lower clamp = %g", got)
	}
}

func TestSatisfactionDriftUsesTickPhaseAndLazyStart(t *testing.T) {
	w := satisfactionWorld(t)
	cu := w.City.Customers[0]
	cu.ID = "new_customer"
	w.City.Customers = append(w.City.Customers, cu)
	if got, enabled := w.CustomerSatisfaction(cu.ID); !enabled || got != 60 {
		t.Fatalf("new customer starts at %g/%v", got, enabled)
	}
	w.setCustomerSatisfaction("c1", 80)
	w.setCustomerSatisfaction(cu.ID, 59.5)
	w.Tick = 119
	w.Advance()
	if got, _ := w.CustomerSatisfaction("c1"); got != 80 {
		t.Fatalf("drift ran off its boundary: %g", got)
	}
	w.Advance()
	if got, _ := w.CustomerSatisfaction("c1"); got != 79 {
		t.Fatalf("boundary drift = %g, want 79", got)
	}
	if got, _ := w.CustomerSatisfaction(cu.ID); got != 60 {
		t.Fatalf("drift overshot start: %g", got)
	}
	// Expiry settles before drift on the same tick: 20 - 15 + 1 = 6.
	w = satisfactionWorld(t)
	w.setCustomerSatisfaction("c1", 20)
	w.Tick = 120
	w.Orders = []*Order{{ID: "expired", CustomerID: "c1", Item: "pizza", State: OrderPending, DeadlineTick: 119}}
	w.spawn.HasSpawned = true
	w.Advance()
	if got, _ := w.CustomerSatisfaction("c1"); got != 6 {
		t.Fatalf("expiry/drift phase order = %g, want 6", got)
	}
}

func TestSatisfactionCooldownFrequency(t *testing.T) {
	w := satisfactionWorld(t)
	cu := w.City.Customers[0]
	cu.JitterTicks = 0
	w.pressureCfg.Curves.CooldownScale = Curve{Base: 1, Min: 1, Max: 1}
	for _, tt := range []struct {
		s     float64
		ticks int64
	}{{0, 32}, {30, 26}, {60, 20}, {80, 17}, {100, 14}} {
		w.setCustomerSatisfaction(cu.ID, tt.s)
		w.advanceCooldown(cu, "pizza")
		if got := w.spawn.NextEligibleTick[cu.ID] - w.Tick; got != tt.ticks {
			t.Fatalf("S=%g cooldown=%d, want %d", tt.s, got, tt.ticks)
		}
	}
}

func TestCustomerChurnAndAutomaticReturn(t *testing.T) {
	w := satisfactionWorld(t)
	w.Tick = 3
	w.setCustomerSatisfaction("c1", 20)
	o := &Order{ID: "decline", CustomerID: "c1", Item: "pizza", State: OrderPending}
	w.Orders = append(w.Orders, o)
	if err := w.DeclineOrder(o.ID); err != nil {
		t.Fatal(err)
	}
	if _, churned := w.CustomerChurnedUntil("c1"); churned {
		t.Fatal("threshold equality churned; only values below threshold should churn")
	}
	o = &Order{ID: "decline2", CustomerID: "c1", Item: "pizza", State: OrderPending}
	w.Orders = append(w.Orders, o)
	if err := w.DeclineOrder(o.ID); err != nil {
		t.Fatal(err)
	}
	until, churned := w.CustomerChurnedUntil("c1")
	if !churned || until != 1203 {
		t.Fatalf("churn = %d/%v, want 1203/true", until, churned)
	}
	w.Tick = until - 1
	delete(w.spawn.NextEligibleTick, "c1")
	if got := len(w.eligibleCustomers()); got != 0 {
		t.Fatalf("churned customer eligible: %d", got)
	}
	w.spawnOrders()
	if w.ActiveOrderCount() != 0 {
		t.Fatal("forced/anti-dead-air spawn bypassed churn")
	}
	w.stepSatisfaction()
	if _, churned := w.CustomerChurnedUntil("c1"); !churned {
		t.Fatal("returned before churn elapsed")
	}
	w.Tick = until
	w.stepSatisfaction()
	if s, _ := w.CustomerSatisfaction("c1"); s != 40 {
		t.Fatalf("return satisfaction=%g, want40", s)
	}
	if _, churned := w.CustomerChurnedUntil("c1"); churned || len(w.eligibleCustomers()) != 1 {
		t.Fatal("customer did not return to the spawn pool")
	}
}

func TestWinBackCustomerChargesOnceAndRestores(t *testing.T) {
	w := satisfactionWorld(t)
	w.setCustomerSatisfaction("c1", 0)
	w.churnedUntil = map[string]int64{"c1": 1200}
	w.Ledger.Money = 149
	before := w.ExportState()
	if err := w.WinBackCustomer("c1"); err == nil {
		t.Fatal("win-back accepted insufficient funds")
	}
	if !reflect.DeepEqual(before, w.ExportState()) {
		t.Fatal("rejected win-back changed state")
	}
	w.Ledger.Money = 200
	if err := w.WinBackCustomer("c1"); err != nil {
		t.Fatal(err)
	}
	if s, _ := w.CustomerSatisfaction("c1"); s != 40 || w.Ledger.Money != 50 {
		t.Fatalf("win-back satisfaction=%g money=%d", s, w.Ledger.Money)
	}
	entry := w.Ledger.Cash[len(w.Ledger.Cash)-1]
	if entry.Kind != CashWinBack || entry.Amount != -150 || entry.Kind.Category() != CashCategoryOther {
		t.Fatalf("win-back statement=%+v", entry)
	}
	if _, churned := w.CustomerChurnedUntil("c1"); churned {
		t.Fatal("win-back left customer churned")
	}
	if err := w.WinBackCustomer("c1"); err == nil || w.Ledger.Money != 50 {
		t.Fatal("repeat win-back charged twice")
	}
	if err := w.WinBackCustomer("missing"); err == nil {
		t.Fatal("won back an unknown customer")
	}
	w.EndRun(EndRetired)
	if err := w.WinBackCustomer("c1"); !errors.Is(err, ErrRunOver) {
		t.Fatalf("run-over win-back=%v", err)
	}
}

func TestSatisfactionTipsUsePreviousRelationshipAndOnlyOnTime(t *testing.T) {
	for _, tt := range []struct {
		name string
		s    float64
		late bool
		tip  int
	}{
		{"first", 60, false, 0}, {"unhappy", 20, false, 0}, {"half", 80, false, 13}, {"maximum", 100, false, 25}, {"late", 100, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := satisfactionWorld(t)
			w.setCustomerSatisfaction("c1", tt.s)
			w.Tick = 10
			o := &Order{ID: "tip", CustomerID: "c1", Item: "pizza", State: OrderPickedUp, Reward: 100, DeadlineTick: 10}
			if tt.late {
				o.DeadlineTick = 9
			}
			cu := w.City.Customers[0]
			money, earned := w.Ledger.Money, w.Ledger.MoneyEarned
			w.completeOrder(w.Cars[0], o, cu)
			var tip int
			for _, e := range w.Ledger.Cash {
				if e.Kind == CashTip {
					tip += e.Amount
					if e.Kind.Category() != CashCategoryDeliveryIncome {
						t.Fatal("tip not classified as income")
					}
				}
			}
			if tip != tt.tip {
				t.Fatalf("tip=%d,want%d", tip, tt.tip)
			}
			if w.Ledger.Money-money != o.Paid || w.Ledger.MoneyEarned-earned != o.Paid {
				t.Fatal("tip missing from paid/income totals")
			}
		})
	}
}

func TestSatisfactionDisabledAndTierGated(t *testing.T) {
	w := orderWorld(t)
	if _, enabled := w.CustomerSatisfaction("c1"); enabled || w.customerFrequency("c1") != 1 || w.customerTip("c1", 100) != 0 {
		t.Fatal("absent block enabled satisfaction")
	}
	if err := w.WinBackCustomer("c1"); !errors.Is(err, ErrLocked) {
		t.Fatalf("disabled win-back=%v", err)
	}
	cfg := tierCityConfig([]TierConfig{tierZero(), {ID: "t1", Title: "Relationships", Unlocks: []string{string(MechSatisfaction)}}})
	cfg.Satisfaction = defaultSatisfactionConfig()
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err = NewWorld(city, cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.recordOutcome(&Order{CustomerID: "c1"}, OutcomeExpired)
	if _, enabled := w.CustomerSatisfaction("c1"); enabled || w.customerFrequency("c1") != 1 {
		t.Fatal("locked mechanic changed relationship")
	}
	if err := w.WinBackCustomer("c1"); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked win-back=%v", err)
	}
	if err := w.ApplyNextTierForTest(); err != nil {
		t.Fatal(err)
	}
	if s, enabled := w.CustomerSatisfaction("c1"); !enabled || s != 60 {
		t.Fatalf("unlock starts at%g/%v", s, enabled)
	}
}

func TestSatisfactionSaveRoundTripAndMapIsolation(t *testing.T) {
	w := satisfactionWorld(t)
	w.Tick = 5
	w.setCustomerSatisfaction("c1", 0)
	w.churnedUntil = map[string]int64{"c1": 1205}
	saved := w.ExportState()
	saved.Satisfaction["c1"] = 10
	if s, _ := w.CustomerSatisfaction("c1"); s != 0 {
		t.Fatal("exported satisfaction aliases world")
	}
	saved.ChurnedUntil["c1"] = 9999
	if until, _ := w.CustomerChurnedUntil("c1"); until != 1205 {
		t.Fatal("exported churn map aliases world")
	}
	data, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	restored := satisfactionWorld(t)
	if err := restored.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(restored.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(got) {
		t.Fatalf("round trip changed state:\n%s\n%s", data, got)
	}
	saved.Satisfaction["c1"] = 100
	saved.ChurnedUntil["c1"] = 9999
	if s, _ := restored.CustomerSatisfaction("c1"); s != 0 {
		t.Fatal("imported satisfaction aliases input")
	}
	if until, _ := restored.CustomerChurnedUntil("c1"); until != 1205 {
		t.Fatal("imported churn map aliases input")
	}
	old := satisfactionWorld(t).ExportState()
	old.Version = 4
	if err := restored.ImportState(old); err != nil {
		t.Fatal(err)
	}
	if s, _ := restored.CustomerSatisfaction("c1"); s != 60 {
		t.Fatalf("old save defaults to%g", s)
	}
	if _, churned := restored.CustomerChurnedUntil("c1"); churned {
		t.Fatal("old save inherited a churn spell")
	}
}
