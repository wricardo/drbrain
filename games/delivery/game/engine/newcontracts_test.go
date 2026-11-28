package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func fixedContractCurve(value float64) Curve {
	return Curve{Base: value, Min: value, Max: value}
}

func configureContractWorld(w *World) {
	w.Seed = 123
	w.ticksPerMonth = 600
	// Contracts are enabled by a config block injected after the world was
	// built, so record the unlock on tier 0 too: monthlyContractOffers decides
	// availability from the applied tier log, not from the live unlock map.
	w.tiers[0].Unlocks = append(w.tiers[0].Unlocks, string(MechContracts))
	grant(w, MechContracts)
	w.contractsCfg = &ContractsConfig{
		OffersPerMonth: 3, OfferWindowTicks: 240, MaxActive: 2,
		DistrictVolume: DistrictVolumeConfig{
			Orders: fixedContractCurve(2), MinOnTimeRate: .75,
			Bonus: fixedContractCurve(100), Penalty: fixedContractCurve(40),
		},
		KitchenExclusive: KitchenExclusiveConfig{PenaltyEach: fixedContractCurve(15)},
		ZeroExpiry: ZeroExpiryConfig{
			Ticks: fixedContractCurve(120), Bonus: fixedContractCurve(60), Penalty: fixedContractCurve(25),
		},
	}
	w.contractsBaseCity = w.City.Clone()
	w.contractOffers, w.contractOfferMonth = nil, -1
}

func contractWorld(t *testing.T) *World {
	t.Helper()
	w := orderWorld(t)
	configureContractWorld(w)
	return w
}

func contractOffer(t *testing.T, w *World, kind ContractKind) ContractOffer {
	t.Helper()
	for _, offer := range w.ContractOffers() {
		if offer.Kind == kind {
			return offer
		}
	}
	t.Fatalf("no %s offer", kind)
	return ContractOffer{}
}

func acceptContractKind(t *testing.T, w *World, kind ContractKind) *Contract {
	t.Helper()
	offer := contractOffer(t, w, kind)
	if err := w.AcceptContract(offer.ID); err != nil {
		t.Fatal(err)
	}
	return &w.Contracts[len(w.Contracts)-1]
}

func contractStateJSON(t *testing.T, w *World) []byte {
	t.Helper()
	data, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestContractOffersDeterministicAndPressureScaledAtMonthOpening(t *testing.T) {
	a, b := contractWorld(t), contractWorld(t)
	if got, want := a.ContractOffers(), b.ContractOffers(); !reflect.DeepEqual(got, want) || len(got) != 3 {
		t.Fatalf("same seed offers differ: %+v / %+v", got, want)
	}
	seen := map[ContractKind]bool{}
	for _, offer := range a.ContractOffers() {
		seen[offer.Kind] = true
		if offer.Month != 1 || offer.StartTick != 0 || offer.EndTick != 600 || offer.OfferUntilTick != 240 {
			t.Fatalf("incorrect offer boundaries: %+v", offer)
		}
	}
	if len(seen) != 3 {
		t.Fatalf("three monthly offers must cover every template: %v", seen)
	}
	for _, w := range []*World{a, b} {
		w.pressureCfg.AlphaPerMonth = 1
		w.contractsCfg.DistrictVolume.Orders = Curve{Base: 2, PerP: 3, Min: 2, Max: 20}
		w.contractsCfg.DistrictVolume.Bonus = Curve{Base: 100, PerP: 20, Min: 100, Max: 500}
		w.contractsCfg.DistrictVolume.Penalty = Curve{Base: 40, PerP: 10, Min: 40, Max: 200}
		w.contractsCfg.KitchenExclusive.PenaltyEach = Curve{Base: 15, PerP: 5, Min: 15, Max: 50}
		w.contractsCfg.ZeroExpiry.Ticks = Curve{Base: 120, PerP: 10, Min: 120, Max: 300}
		w.Tick = 600
	}
	district := contractOffer(t, a, ContractDistrictVolume)
	if district.Target != 5 || district.Bonus != 120 || district.Penalty != 50 {
		t.Fatalf("pressure-one district quote: %+v", district)
	}
	if got := contractOffer(t, a, ContractKitchenExclusive).PenaltyEach; got != 20 {
		t.Fatalf("exclusive pressure penalty = %d", got)
	}
	if got := contractOffer(t, a, ContractZeroExpiry).Target; got != 130 {
		t.Fatalf("zero-expiry pressure duration = %d", got)
	}
	if !reflect.DeepEqual(a.ContractOffers(), b.ContractOffers()) {
		t.Fatal("month-two offer generation is not deterministic")
	}
	returned := a.ContractOffers()
	returned[0].Bonus = 99999
	if a.ContractOffers()[0].Bonus == 99999 {
		t.Fatal("offer query aliases cached terms")
	}
	a.Tick = 700
	a.contractOffers, a.contractOfferMonth = nil, -1
	if got := contractOffer(t, a, ContractDistrictVolume); got != district {
		t.Fatalf("within-month pressure changed quote: %+v / %+v", got, district)
	}
}

func TestContractOffersIgnoreMidMonthTierChangesIncludingAfterCacheRebuild(t *testing.T) {
	w := contractWorld(t)
	w.tiers = []TierConfig{{Unlocks: []string{"contracts"}}, {Unlocks: []string{"contracts"}}}
	w.TierLog = []TierApplied{{Index: 0, Tick: 0}}
	w.unlocked[MechContracts] = true
	w.Tick = 600
	before := w.ContractOffers()
	w.Tick = 650
	w.TierLog = append(w.TierLog, TierApplied{Index: 1, Tick: 650})
	w.City.Kitchens = append(w.City.Kitchens, Kitchen{ID: "new_kitchen", Pos: Position{3, 1}})
	w.City.Customers = append(w.City.Customers, Customer{ID: "new_customer", Pos: Position{3, 2}})
	w.rebuildCustomerDistricts()
	w.contractOffers, w.contractOfferMonth = nil, -1
	if got := w.ContractOffers(); !reflect.DeepEqual(got, before) {
		t.Fatalf("historical offer market changed mid-month: %+v / %+v", got, before)
	}
}

func TestContractsUnlockOnlyForTheNextWholeMonth(t *testing.T) {
	w := contractWorld(t)
	w.tiers = []TierConfig{{}, {Unlocks: []string{"contracts"}}}
	w.TierLog = []TierApplied{{Index: 0, Tick: 0}, {Index: 1, Tick: 100}}
	w.unlocked[MechContracts] = true
	w.Tick = 100
	if offers := w.ContractOffers(); len(offers) != 0 {
		t.Fatalf("mid-month unlock created offers retroactively: %+v", offers)
	}
	w.Tick = 600
	if len(w.ContractOffers()) != 3 {
		t.Fatal("unlocked contracts missing at next month start")
	}
}

func TestContractAcceptanceWindowLimitDuplicateAndSlotReuse(t *testing.T) {
	w := contractWorld(t)
	first := contractOffer(t, w, ContractDistrictVolume)
	if err := w.AcceptContract(first.ID); err != nil {
		t.Fatal(err)
	}
	before := contractStateJSON(t, w)
	if err := w.AcceptContract(first.ID); err == nil || !bytes.Equal(before, contractStateJSON(t, w)) {
		t.Fatal("duplicate acceptance changed state")
	}
	acceptContractKind(t, w, ContractKitchenExclusive)
	third := contractOffer(t, w, ContractZeroExpiry)
	before = contractStateJSON(t, w)
	if err := w.AcceptContract(third.ID); err == nil || !bytes.Equal(before, contractStateJSON(t, w)) {
		t.Fatal("third active contract accepted or rejection changed state")
	}
	for _, tick := range []int64{239, 240} {
		candidate := contractWorld(t)
		offer := contractOffer(t, candidate, ContractDistrictVolume)
		candidate.Tick = tick
		err := candidate.AcceptContract(offer.ID)
		if (err == nil) != (tick == 239) {
			t.Fatalf("acceptance at tick %d: %v", tick, err)
		}
		if tick == 240 && len(candidate.ContractOffers()) != 0 {
			t.Fatal("expired offers remain available")
		}
	}
	w = contractWorld(t)
	w.contractsCfg.MaxActive = 1
	accepted := *acceptContractKind(t, w, ContractZeroExpiry)
	w.Tick = accepted.EndTick
	w.stepContracts()
	acceptContractKind(t, w, ContractDistrictVolume)
	if len(w.Contracts) != 2 || !w.Contracts[0].Settled {
		t.Fatal("finished contract did not free a slot while preserving history")
	}
	if err := w.AcceptContract(accepted.ID); err == nil {
		t.Fatal("settled offer could be accepted a second time")
	}
}

func TestContractMutationGuardsAndDisabledOutcomes(t *testing.T) {
	w := contractWorld(t)
	offer := contractOffer(t, w, ContractZeroExpiry)
	w.unlocked = map[Mechanic]bool{}
	if err := w.AcceptContract(offer.ID); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked acceptance = %v", err)
	}
	if len(w.ContractOffers()) != 0 {
		t.Fatal("locked contracts expose offers")
	}
	grant(w, MechContracts)
	w.EndRun(EndRetired)
	if err := w.AcceptContract(offer.ID); !errors.Is(err, ErrRunOver) {
		t.Fatalf("ended acceptance = %v", err)
	}
	if len(w.ContractOffers()) != 0 {
		t.Fatal("ended run exposes acceptable offers")
	}
	w = contractWorld(t)
	acceptContractKind(t, w, ContractZeroExpiry)
	w.contractsCfg = nil
	w.recordOutcome(&Order{ID: "expired", CustomerID: "c1"}, OutcomeExpired)
	w.Tick = 600
	w.stepContracts()
	if w.Contracts[0].Failures != 0 || w.Contracts[0].Settled {
		t.Fatal("disabled mechanic still changed contracts")
	}
}

func TestDistrictContractProgressAndOneTimeSettlement(t *testing.T) {
	for _, success := range []bool{true, false} {
		t.Run(itoa(boolInt(success)), func(t *testing.T) {
			w := contractWorld(t)
			w.Ledger.Money = 1000
			acceptContractKind(t, w, ContractDistrictVolume)
			w.customerDistricts["elsewhere"] = "other"
			hooks := 0
			w.outcomeHook = func(Outcome) { hooks++ }
			w.recordOutcome(&Order{ID: "ignored", CustomerID: "elsewhere"}, OutcomeExpired)
			w.recordOutcome(&Order{ID: "a", CustomerID: "c1", Item: "pizza"}, OutcomeOnTime)
			w.recordOutcome(&Order{ID: "b", CustomerID: "c1", Item: "pizza"}, OutcomeOnTime)
			w.recordOutcome(&Order{ID: "late", CustomerID: "c1", Item: "pizza"}, OutcomeLate)
			if success {
				w.recordOutcome(&Order{ID: "c", CustomerID: "c1", Item: "pizza"}, OutcomeOnTime)
			}
			c := w.Contracts[0]
			if c.Outcomes != 3+boolInt(success) || c.Delivered != c.Outcomes || c.OnTime != 2+boolInt(success) || hooks != 4+boolInt(success) {
				t.Fatalf("progress/hooks corrupted: %+v hooks=%d", c, hooks)
			}
			if w.Ledger.TerminalOutcomes() != hooks {
				t.Fatal("contract hook replaced existing terminal accounting")
			}
			before := w.Ledger.Money
			w.Tick = 599
			w.stepContracts()
			if w.Contracts[0].Settled || w.Ledger.Money != before {
				t.Fatal("settled before the month boundary")
			}
			w.Tick = 600
			w.stepContracts()
			want, kind := -40, CashContractPenalty
			if success {
				want, kind = 100, CashContractBonus
			}
			if w.Ledger.Money-before != want || !w.Contracts[0].Settled || w.Contracts[0].Succeeded != success || w.Contracts[0].SettledTick != 600 {
				t.Fatalf("settlement: money=%d contract=%+v", w.Ledger.Money-before, w.Contracts[0])
			}
			last := w.Ledger.Cash[len(w.Ledger.Cash)-1]
			if last.Kind != kind || (success && w.Ledger.MoneyEarned != 100) || (!success && w.Ledger.MoneyEarned != 0) {
				t.Fatalf("cash kind/earned wrong: %+v earned=%d", last, w.Ledger.MoneyEarned)
			}
			cash := len(w.Ledger.Cash)
			w.stepContracts()
			if len(w.Ledger.Cash) != cash {
				t.Fatal("settlement paid twice")
			}
		})
	}
}

func TestExclusiveKitchenDeclineGuardPayAndEachFailurePenalty(t *testing.T) {
	w := contractWorld(t)
	acceptContractKind(t, w, ContractKitchenExclusive)
	o := &Order{ID: "refuse", State: OrderPending, KitchenID: "k1", CustomerID: "c1", Item: "pizza"}
	w.Orders = append(w.Orders, o)
	before := contractStateJSON(t, w)
	if err := w.DeclineOrder(o.ID); err == nil || !bytes.Equal(before, contractStateJSON(t, w)) {
		t.Fatal("exclusive decline was not an atomic rejection")
	}
	car, customer := w.Cars[0], w.City.Customers[0]
	for _, tc := range []struct {
		id       string
		kitchen  string
		deadline int64
		want     int
	}{{"paid", "k1", 10, 120}, {"late", "k1", -1, 60}, {"ordinary", "other", 10, 100}} {
		delivery := &Order{ID: tc.id, KitchenID: tc.kitchen, CustomerID: customer.ID, Item: "pizza", Reward: 100, DeadlineTick: tc.deadline}
		w.settleOrder(car, delivery, customer)
		if delivery.Paid != tc.want {
			t.Fatalf("%s pay=%d, want%d", tc.id, delivery.Paid, tc.want)
		}
	}
	beforeMoney := w.Ledger.Money
	for _, tc := range []struct {
		kitchen string
		out     Outcome
	}{{"k1", OutcomeExpired}, {"k1", OutcomeDeclined}, {"other", OutcomeExpired}, {"k1", OutcomeSpoiled}} {
		w.recordOutcome(&Order{ID: "failure", KitchenID: tc.kitchen, CustomerID: "c1"}, tc.out)
	}
	if got := w.Ledger.Money - beforeMoney; got != -30 || w.Contracts[0].Failures != 2 {
		t.Fatalf("per-failure penalty=%d contract=%+v", got, w.Contracts[0])
	}
	w.Tick = 600
	if w.exclusiveKitchen("k1") {
		t.Fatal("exclusive restrictions escaped their month")
	}
	w.stepContracts()
	if w.Ledger.Money-beforeMoney != -30 || w.Contracts[0].Succeeded {
		t.Fatal("exclusive settlement charged failures twice or reported success")
	}
	if err := w.DeclineOrder(o.ID); err != nil {
		t.Fatalf("expired exclusivity still blocks decline: %v", err)
	}
}

func TestExclusiveKitchenBatchDeclineCannotPartiallyMutateMembers(t *testing.T) {
	w := batchWorld(t)
	configureContractWorld(w)
	acceptContractKind(t, w, ContractKitchenExclusive)
	before := contractStateJSON(t, w)
	if err := w.DeclineOrder(w.Orders[1].ID); err == nil || !bytes.Equal(before, contractStateJSON(t, w)) {
		t.Fatal("exclusive batch decline changed members or terminal counters")
	}
	for _, o := range w.Orders {
		w.settleOrder(w.Cars[0], o, w.City.Customers[0])
	}
	if w.Contracts[0].Delivered != len(w.Orders) || w.Ledger.Deliveries != len(w.Orders) {
		t.Fatal("batch drops must each retain their terminal outcome accounting")
	}
}

func TestZeroExpiryCountsOnlyItsAcceptedIntervalAndSettlesOnce(t *testing.T) {
	for _, expiry := range []bool{false, true} {
		t.Run(itoa(boolInt(expiry)), func(t *testing.T) {
			w := contractWorld(t)
			w.Ledger.Money = 1000
			w.recordOutcome(&Order{ID: "before", CustomerID: "c1"}, OutcomeExpired)
			w.Tick = 20
			accepted := *acceptContractKind(t, w, ContractZeroExpiry)
			if accepted.EndTick != 140 {
				t.Fatalf("duration is not relative to acceptance: %+v", accepted)
			}
			w.Tick = 139
			if expiry {
				w.recordOutcome(&Order{ID: "inside", CustomerID: "c1"}, OutcomeExpired)
			} else {
				w.recordOutcome(&Order{ID: "spoil", CustomerID: "c1"}, OutcomeSpoiled)
				w.recordOutcome(&Order{ID: "decline", CustomerID: "c1"}, OutcomeDeclined)
			}
			w.stepContracts()
			if w.Contracts[0].Settled {
				t.Fatal("settled before T complete ticks")
			}
			w.Tick = 140
			w.recordOutcome(&Order{ID: "outside", CustomerID: "c1"}, OutcomeExpired)
			w.stepContracts()
			want := 1060
			if expiry {
				want = 975
			}
			if w.Ledger.Money != want || w.Contracts[0].Succeeded == expiry || w.Contracts[0].Failures != boolInt(expiry) {
				t.Fatalf("zero-expiry settlement money=%d contract=%+v", w.Ledger.Money, w.Contracts[0])
			}
			w.Tick = 600
			w.stepContracts()
			if w.Ledger.Money != want {
				t.Fatal("month-end repeated zero-expiry settlement")
			}
		})
	}
}

func TestContractPhaseTenCanRescueOrBankruptTheRun(t *testing.T) {
	for _, success := range []bool{true, false} {
		w := contractWorld(t)
		acceptContractKind(t, w, ContractDistrictVolume)
		w.City.Customers = nil
		w.creditCfg = &CreditConfig{CreditBase: 100}
		grant(w, MechCredit)
		w.Ledger.Money = -80
		if success {
			w.Ledger.Money = -150
			w.Contracts[0].Delivered, w.Contracts[0].OnTime, w.Contracts[0].Outcomes = 2, 2, 2
		}
		w.Tick = 599
		w.AdvanceNoPause()
		if w.Contracts[0].Settled || w.RunOver {
			t.Fatal("settlement or bankruptcy ran a tick early")
		}
		w.AdvanceNoPause()
		if !w.Contracts[0].Settled || w.RunOver == success {
			t.Fatalf("phase order success=%t ended=%t settled=%t money=%d", success, w.RunOver, w.Contracts[0].Settled, w.Ledger.Money)
		}
		if !success && (w.EndReason != EndBankrupt || w.EndTick != 600) {
			t.Fatalf("penalty bankruptcy at wrong tick: %s/%d", w.EndReason, w.EndTick)
		}
	}
}

func TestAcceptedContractProgressHistoryAndOffersRoundTrip(t *testing.T) {
	w := contractWorld(t)
	acceptContractKind(t, w, ContractDistrictVolume)
	acceptContractKind(t, w, ContractZeroExpiry)
	w.recordOutcome(&Order{ID: "a", CustomerID: "c1", Item: "pizza"}, OutcomeOnTime)
	w.Tick = 120
	w.stepContracts()
	before := contractStateJSON(t, w)
	var state SavedState
	if err := json.Unmarshal(before, &state); err != nil {
		t.Fatal(err)
	}
	restored := contractWorld(t)
	if err := restored.ImportState(state); err != nil {
		t.Fatal(err)
	}
	if after := contractStateJSON(t, restored); !bytes.Equal(before, after) {
		t.Fatalf("contract save round-trip differs:\n%s\n%s", before, after)
	}
	if !reflect.DeepEqual(w.ContractOffers(), restored.ContractOffers()) {
		t.Fatal("derived offers differ after import")
	}
	state.Contracts[0].Delivered = 999
	if restored.Contracts[0].Delivered == 999 {
		t.Fatal("import aliases accepted contract state")
	}
	exported := restored.ExportState()
	exported.Contracts[0].Failures = 999
	if restored.Contracts[0].Failures == 999 {
		t.Fatal("export aliases accepted contract state")
	}
	cash := len(restored.Ledger.Cash)
	restored.stepContracts()
	if len(restored.Ledger.Cash) != cash {
		t.Fatal("save restored an already-paid bonus as unsettled")
	}
	state.Contracts = nil
	legacy := contractWorld(t)
	if err := legacy.ImportState(state); err != nil || len(legacy.Contracts) != 0 {
		t.Fatalf("save without contracts did not load: %v", err)
	}
}

func TestContractReplayHasIdenticalExportedState(t *testing.T) {
	replay := func() *World {
		w := contractWorld(t)
		acceptContractKind(t, w, ContractDistrictVolume)
		acceptContractKind(t, w, ContractKitchenExclusive)
		for tick := int64(0); tick <= 600; tick++ {
			w.Tick = tick
			if tick == 30 || tick == 50 {
				w.recordOutcome(&Order{ID: itoa(int(tick)), KitchenID: "k1", CustomerID: "c1", Item: "pizza"}, OutcomeOnTime)
			}
			w.stepContracts()
		}
		return w
	}
	if a, b := contractStateJSON(t, replay()), contractStateJSON(t, replay()); !bytes.Equal(a, b) {
		t.Fatalf("same-seed command replay differs:\n%s\n%s", a, b)
	}
}

func TestContractCashKindsUseExistingMonthlyCategories(t *testing.T) {
	if CashContractBonus.Category() != CashCategoryRewards || CashContractPenalty.Category() != CashCategoryOrderFines {
		t.Fatal("contract settlement missing from monthly categories")
	}
}

func TestContractsConfigValidatesEveryKnob(t *testing.T) {
	w := contractWorld(t)
	base := *w.contractsCfg
	if problems := validateContractsConfig(&CityConfig{TicksPerMonth: 600, Contracts: &base}); len(problems) != 0 {
		t.Fatalf("valid contracts config rejected: %v", problems)
	}
	for _, tc := range []struct {
		path   string
		change func(*ContractsConfig)
	}{
		{"offers_per_month", func(c *ContractsConfig) { c.OffersPerMonth = 0 }},
		{"offer_window_ticks", func(c *ContractsConfig) { c.OfferWindowTicks = 0 }},
		{"offer_window_ticks", func(c *ContractsConfig) { c.OfferWindowTicks = 600 }},
		{"max_active", func(c *ContractsConfig) { c.MaxActive = 0 }},
		{"district_volume.min_on_time_rate", func(c *ContractsConfig) { c.DistrictVolume.MinOnTimeRate = math.NaN() }},
		{"district_volume.min_on_time_rate", func(c *ContractsConfig) { c.DistrictVolume.MinOnTimeRate = 1.1 }},
		{"district_volume.orders.min", func(c *ContractsConfig) { c.DistrictVolume.Orders.Min = 0 }},
		{"district_volume.bonus.base", func(c *ContractsConfig) { c.DistrictVolume.Bonus.Base = math.Inf(1) }},
		{"district_volume.penalty.min", func(c *ContractsConfig) { c.DistrictVolume.Penalty.Min = -1 }},
		{"kitchen_exclusive.penalty_each.per_p", func(c *ContractsConfig) { c.KitchenExclusive.PenaltyEach.PerP = math.NaN() }},
		{"zero_expiry.ticks.min", func(c *ContractsConfig) { c.ZeroExpiry.Ticks.Min = 0 }},
		{"zero_expiry.ticks.max", func(c *ContractsConfig) { c.ZeroExpiry.Ticks.Max = 361 }},
		{"zero_expiry.bonus.max", func(c *ContractsConfig) { c.ZeroExpiry.Bonus.Max = math.Inf(1) }},
		{"zero_expiry.penalty.min", func(c *ContractsConfig) { c.ZeroExpiry.Penalty.Min = 50 }},
	} {
		t.Run(tc.path, func(t *testing.T) {
			cfg := base
			tc.change(&cfg)
			problems := validateContractsConfig(&CityConfig{TicksPerMonth: 600, Contracts: &cfg})
			if !strings.Contains(strings.Join(problems, "\n"), "contracts."+tc.path) {
				t.Fatalf("missing path %s in %v", tc.path, problems)
			}
		})
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func TestContractsJSONRequiresEveryKnobAndRejectsUnknownFields(t *testing.T) {
	w := contractWorld(t)
	raw, err := json.Marshal(w.contractsCfg)
	if err != nil {
		t.Fatal(err)
	}
	var complete ContractsConfig
	if err := json.Unmarshal(raw, &complete); err != nil {
		t.Fatal(err)
	}
	if problems := validateContractsConfig(&CityConfig{TicksPerMonth: 600, Contracts: &complete}); len(problems) != 0 {
		t.Fatalf("explicit zero slopes rejected: %v", problems)
	}
	required := []string{"offers_per_month", "offer_window_ticks", "max_active", "district_volume.min_on_time_rate"}
	for _, curve := range []string{
		"district_volume.orders", "district_volume.bonus", "district_volume.penalty",
		"kitchen_exclusive.penalty_each", "zero_expiry.ticks", "zero_expiry.bonus", "zero_expiry.penalty",
	} {
		for _, field := range []string{"base", "per_p", "min", "max"} {
			required = append(required, curve+"."+field)
		}
	}
	for _, path := range required {
		t.Run(path, func(t *testing.T) {
			var object map[string]any
			if err := json.Unmarshal(raw, &object); err != nil {
				t.Fatal(err)
			}
			current := object
			parts := strings.Split(path, ".")
			for _, part := range parts[:len(parts)-1] {
				current = current[part].(map[string]any)
			}
			delete(current, parts[len(parts)-1])
			incomplete, err := json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			var cfg ContractsConfig
			if err := json.Unmarshal(incomplete, &cfg); err != nil {
				t.Fatal(err)
			}
			problems := validateContractsConfig(&CityConfig{TicksPerMonth: 600, Contracts: &cfg})
			if !strings.Contains(strings.Join(problems, "\n"), "contracts."+path+" is required") {
				t.Fatalf("omitted knob %s accepted: %v", path, problems)
			}
		})
	}
	for _, raw := range []string{
		`{"unknown":1}`,
		`{"district_volume":{"orders":{"unknown":1}}}`,
		`{"kitchen_exclusive":{"unknown":1}}`,
		`{"zero_expiry":{"unknown":1}}`,
	} {
		var cfg ContractsConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err == nil {
			t.Fatalf("unknown contract knob accepted: %s", raw)
		}
	}
}

func TestContractOutcomeHookPreservesColdSpoilageAndTerminalStats(t *testing.T) {
	w := specializedWorld(t, KindCold)
	configureContractWorld(w)
	acceptContractKind(t, w, ContractDistrictVolume)
	acceptContractKind(t, w, ContractZeroExpiry)
	o := spawnSpecialized(t, w)
	car := w.Cars[0]
	o.State, o.AssignedCar, o.SpoilTick = OrderPickedUp, car.ID, 10
	car.Cargo, car.cargoBoxes = []string{o.ID}, o.Boxes()
	hooks := 0
	w.outcomeHook = func(out Outcome) {
		hooks++
		if out != OutcomeSpoiled {
			t.Fatalf("cold outcome became %s", out)
		}
	}
	w.Tick = 11
	w.stepOrderKinds()
	if o.State != OrderSpoiled || w.Ledger.OrdersSpoiled != 1 || w.Ledger.ExpiredOrders != 0 || w.Ledger.TerminalOutcomes() != 1 || hooks != 1 {
		t.Fatalf("cold terminal accounting changed: state=%s spoiled=%d expired=%d hooks=%d", o.State, w.Ledger.OrdersSpoiled, w.Ledger.ExpiredOrders, hooks)
	}
	if w.Contracts[0].Outcomes != 1 || w.Contracts[1].Failures != 0 || len(car.Cargo) != 0 || car.Load() != 0 {
		t.Fatalf("contract hook changed spoil/cargo semantics: %+v / %+v", w.Contracts, car.Cargo)
	}
	w.stepOrderKinds()
	if hooks != 1 || w.Contracts[0].Outcomes != 1 {
		t.Fatal("terminal cold order reported an outcome twice")
	}
}
