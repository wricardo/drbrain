package graph

import (
	"strings"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
)

func TestConfiguredOrderKindAndSizeAPI(t *testing.T) {
	cfg := reputationCalendarConfig(t)
	cfg.Calendar = nil
	cfg.OrderKinds = map[engine.OrderKind]engine.OrderKindConfig{
		engine.KindStandard: {Weight: engine.Curve{Base: 1, Min: 1, Max: 1}, MinSize: 3, MaxSize: 3, DeadlineMult: 1, PayMult: 1},
	}
	ts, mgr := newReputationCalendarServer(t, cfg)
	createSession(t, ts, "kind-size", 7)
	advanceTicks(t, mgr, "kind-size", 2)
	var out struct {
		Session struct {
			OpenOrders []struct {
				Kind                             string
				Quantity, ReadyTick, CreatedTick int
			}
		}
	}
	mustQuery(t, ts, `{ session(id: "kind-size") { openOrders { kind quantity createdTick readyTick } } }`, nil, &out)
	if len(out.Session.OpenOrders) == 0 {
		t.Fatal("no orders spawned")
	}
	for _, order := range out.Session.OpenOrders {
		if order.Kind != "STANDARD" || order.Quantity != 3 {
			t.Fatalf("configured order = %+v", order)
		}
	}
}

// TestNextProceduralTierAppliesAPI pins how a generated district reaches a
// player: the ladder is climbed by playing, so a procedural tier appears beside
// the authored ones, waits min_ticks_in_tier, and then applies itself for free.
// There is nothing to buy and no licence price to quote.
func TestNextProceduralTierAppliesAPI(t *testing.T) {
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Calendar = nil
	cfg.StartMoney = 1000000
	// Keep the authored effects while removing only their timing gates, so the
	// ladder can be walked without simulating hours of deliveries.
	for i := range cfg.Tiers {
		cfg.Tiers[i].Requires = engine.TierRequires{}
	}
	cfg.Tiers[len(cfg.Tiers)-1].Unlocks = append(cfg.Tiers[len(cfg.Tiers)-1].Unlocks, string(engine.MechProcedural))
	cfg.Procedural = &engine.ProceduralConfig{
		ChunkSize: 11, ChunksPerTier: 1, MinTicksInTier: 1,
		Customers: engine.ProceduralCustomersConfig{Min: 3, Max: 3, IntervalMin: 45, IntervalMax: 80, Jitter: 15},
		Kitchens:  engine.ProceduralKitchensConfig{Min: 1, Max: 1, MenuMin: 1, MenuMax: 1},
		Chargers:  engine.ProceduralChargersConfig{Min: 0, Max: 1}, WaterFromTier: 100, MaxAttempts: 8,
	}
	ts, mgr := newReputationCalendarServer(t, cfg)
	createSession(t, ts, "next-district", 11)

	// Apply the authored ladder. That is what unlocks `procedural` and makes the
	// engine prepare the next generated district, exactly as play would.
	sess, ok := mgr.Get("next-district")
	if !ok {
		t.Fatal("session is not live")
	}
	var applyErr error
	sess.Do(func(w *engine.World) { applyErr = w.ApplyAllTiersForTest() })
	if applyErr != nil {
		t.Fatalf("apply authored tiers: %v", applyErr)
	}

	type tier struct {
		ID                string
		Index             int
		Eligible, Applied bool
		Unmet             []string
	}
	type snapshot struct {
		Tier  int
		Tiers []tier
		City  struct {
			Width, Height int
			Kitchens      []struct{ ID string }
		}
	}
	fields := `tier tiers { id index eligible applied unmet } city { width height kitchens { id } }`
	var before struct{ Session snapshot }
	mustQuery(t, ts, `{ session(id: "next-district") { `+fields+` } }`, nil, &before)
	if len(before.Session.Tiers) != len(cfg.Tiers)+1 {
		t.Fatalf("next generated tier absent: %+v", before.Session.Tiers)
	}
	next := before.Session.Tiers[len(cfg.Tiers)]
	if !strings.HasPrefix(next.ID, "procedural_") || next.Index != len(cfg.Tiers) || next.Eligible || next.Applied || len(next.Unmet) == 0 {
		t.Fatalf("next tier before its wait = %+v, want pending with unmet requirements", next)
	}

	// It applies itself once min_ticks_in_tier has elapsed: no mutation, just
	// the clock.
	applied := false
	for range 5 {
		advanceTicks(t, mgr, "next-district", 1)
		mustQuery(t, ts, `{ session(id: "next-district") { `+fields+` } }`, nil, &before)
		if applied = before.Session.Tiers[len(cfg.Tiers)].Applied; applied {
			break
		}
	}
	if !applied {
		t.Fatalf("generated tier never applied: %+v", before.Session.Tiers[len(cfg.Tiers)])
	}
	if got := before.Session.Tier; got != len(cfg.Tiers) {
		t.Fatalf("tier = %d after the generated district applied, want %d", got, len(cfg.Tiers))
	}
	if before.Session.City.Width <= 0 || len(before.Session.City.Kitchens) == 0 {
		t.Fatalf("generated district absent: %+v", before.Session.City)
	}
}

func TestSpecializedOrderSnapshotConversion(t *testing.T) {
	spoilTick := int64(42)
	got := snapshotFrom(session.Snapshot{
		Orders: []session.OrderView{
			{ID: "cold", Kind: "cold", State: "spoiled", SpoilTick: &spoilTick},
			{ID: "batch", Kind: "batch", State: "pending", BatchID: "b1"},
		},
		Batches: []engine.BatchStatus{{ID: "b1", Members: []string{"batch"}, Delivered: 1, OnTime: 1, Bonus: 30}},
		Ledger:  session.LedgerView{OrdersSpoiled: 2},
	})
	if got.Orders[0].State != model.OrderStateSpoiled || got.Orders[0].SpoilTick == nil || *got.Orders[0].SpoilTick != 42 {
		t.Fatalf("cold conversion = %+v", got.Orders[0])
	}
	if got.Orders[0].BatchID != nil || got.Orders[1].SpoilTick != nil || got.Orders[1].BatchID == nil || *got.Orders[1].BatchID != "b1" {
		t.Fatalf("nullable order fields = %+v / %+v", got.Orders[0], got.Orders[1])
	}
	if len(got.OpenOrders) != 1 || got.OpenOrders[0].ID != "batch" || got.Ledger.OrdersSpoiled != 2 {
		t.Fatalf("spoiled terminal/counter conversion = %+v", got)
	}
	if len(got.Batches) != 1 || got.Batches[0].OnTime != 1 || got.Batches[0].Members[0] != "batch" || got.Batches[0].Bonus != 30 {
		t.Fatalf("batch conversion = %+v", got.Batches)
	}
	if empty := snapshotFrom(session.Snapshot{}); empty.Batches == nil {
		t.Fatal("empty batches must be a non-null list")
	}
	if reason, ok := rejectFrom(string(engine.RejectRestricted)); !ok || !reason.IsValid() || reason != model.RejectReasonRestricted {
		t.Fatalf("restricted conversion = %q, %v", reason, ok)
	}
	if kind := model.CashKind(strings.ToUpper(string(engine.CashBatchBonus))); !kind.IsValid() {
		t.Fatalf("batch cash kind %q absent from schema", kind)
	}
	if !model.AnalyticsMetric(session.MetricOrdersSpoiled).IsValid() {
		t.Fatal("spoiled analytics metric absent from schema")
	}
}

func TestModifierSnapshotConversion(t *testing.T) {
	got := snapshotFrom(session.Snapshot{
		Modifiers: []engine.ModifierView{{ID: "m1", Title: "Rush", Description: "More demand", Stacks: 3}},
	})
	if len(got.Modifiers) != 1 {
		t.Fatalf("modifiers = %+v", got.Modifiers)
	}
	modifier := got.Modifiers[0]
	if modifier.ID != "m1" || modifier.Title != "Rush" || modifier.Description != "More demand" || modifier.Stacks != 3 {
		t.Fatalf("modifier conversion = %+v", modifier)
	}
	if empty := snapshotFrom(session.Snapshot{}); empty.Modifiers == nil {
		t.Fatal("empty modifiers must be a non-null list")
	}
}

// TestKitchenObjectsOnDisruptionsAndContracts pins the three kitchen references
// that are not an order: a strike's kitchen, an offer's exclusive kitchen and an
// active contract's. Each must be a resolved object naming the site, so no client
// has to print an id like "k_market" or scan the city to place a strike on the
// map — and each must stay null when the kind targets no kitchen at all.
func TestKitchenObjectsOnDisruptionsAndContracts(t *testing.T) {
	kitchens := []session.PointView{{ID: "k_market", Name: "Market Kitchen", X: 3, Y: 0}}
	got := snapshotFrom(session.Snapshot{
		City: session.CityView{Kitchens: kitchens},
		Forecast: []engine.Disruption{
			{ID: "storm", Kind: engine.DisruptionStorm},
			{ID: "strike", Kind: engine.DisruptionStrike, KitchenID: "k_market"},
		},
		ActiveDisruptions: []engine.Disruption{
			{ID: "strike-now", Kind: engine.DisruptionStrike, KitchenID: "k_market"},
		},
		ContractOffers: []engine.ContractOffer{
			{ID: "district", Kind: engine.ContractDistrictVolume},
			{ID: "exclusive", Kind: engine.ContractKitchenExclusive, KitchenID: "k_market"},
		},
		ActiveContracts: []engine.Contract{
			{ID: "live", Kind: engine.ContractKitchenExclusive, KitchenID: "k_market"},
		},
		ContractHistory: []engine.Contract{
			{ID: "past", Kind: engine.ContractKitchenExclusive, KitchenID: "gone"},
		},
	})

	if storm := got.Forecast[0]; storm.Kitchen != nil {
		t.Fatalf("storm kitchen = %+v, want null", storm.Kitchen)
	}
	// One shared site object per kitchen, not a copy per row.
	strike := got.Forecast[1].Kitchen
	if strike == nil || strike.Name != "Market Kitchen" || strike.X != 3 || strike.Y != 0 {
		t.Fatalf("strike kitchen = %+v", strike)
	}
	if active := got.ActiveDisruptions[0].Kitchen; active != strike {
		t.Fatalf("active strike reused a different point: %+v vs %+v", active, strike)
	}
	if offer := got.ContractOffers[0]; offer.Kitchen != nil {
		t.Fatalf("district offer kitchen = %+v, want null", offer.Kitchen)
	}
	if offer := got.ContractOffers[1].Kitchen; offer != strike {
		t.Fatalf("exclusive offer kitchen = %+v, want the shared site", offer)
	}
	if live := got.ActiveContracts[0].Kitchen; live != strike {
		t.Fatalf("active contract kitchen = %+v, want the shared site", live)
	}
	// A contract for a kitchen that has left the city answers null; kitchenID
	// remains the id that outlives it.
	if past := got.ContractHistory[0]; past.Kitchen != nil || past.KitchenID != "gone" {
		t.Fatalf("settled contract for a departed kitchen = %+v", past)
	}
}

// TestCarCostCarriesTheFleetName pins the other half of the same defect: the
// cost table must not need the fleet to label a row, and the name has to survive
// every hop from the engine to GraphQL.
func TestCarCostCarriesTheFleetName(t *testing.T) {
	got := snapshotFrom(session.Snapshot{
		Economy: &session.EconomyView{
			CarCosts: []session.CarCostView{{CarID: "car_1", Name: "Scooter One", WagePerDay: 1}},
		},
	})
	if len(got.Economy.CarCosts) != 1 {
		t.Fatalf("car costs = %+v", got.Economy.CarCosts)
	}
	if cost := got.Economy.CarCosts[0]; cost.Name != "Scooter One" || cost.CarID != "car_1" {
		t.Fatalf("car cost = %+v, want the fleet name carried through", cost)
	}
}

// TestCarViewCarriesItsStepCost pins the hop that has no other guard: the class
// step cost must survive both conversions (engine car -> session view -> GraphQL
// model), because a client quoting an assignment reads it off the car it is
// holding rather than joining carClasses by class name.
//
// The city is the shipped fixture with one class's step cost raised, so this
// exercises the real defaulting and validation path rather than a hand-built
// config that City would reject.
func TestCarViewCarriesItsStepCost(t *testing.T) {
	cfg, w := worldWithStepCost(t, 3)
	car, err := engine.NewCar("car_1", "Van", "van", engine.Position{X: 1, Y: 2}, cfg.CarClasses)
	if err != nil {
		t.Fatal(err)
	}
	if car.Class.StepCost != 3 {
		t.Fatalf("engine class step cost = %d, want 3", car.Class.StepCost)
	}

	// BuildCarView is the hop that has been missed before: it rebuilds the car
	// field by field, so a model-only field would read as zero.
	view := session.BuildCarView(car, w)
	if view.StepCost != 3 {
		t.Fatalf("session car view step cost = %d, want 3", view.StepCost)
	}
	if got := carFrom(view).StepCost; got != 3 {
		t.Fatalf("graphql car step cost = %d, want 3", got)
	}
}

// worldWithStepCost loads the shipped fixture city, sets the van's step cost and
// builds a live world from it.
func worldWithStepCost(t *testing.T, stepCost int) (*engine.CityConfig, *engine.World) {
	t.Helper()
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	van := cfg.CarClasses["van"]
	van.StepCost = stepCost
	cfg.CarClasses["van"] = van
	city, err := engine.NewCity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w, err := engine.NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, w
}
