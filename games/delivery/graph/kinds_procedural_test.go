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

func TestNextProceduralTierPurchaseAPI(t *testing.T) {
	cfg, err := engine.LoadCityConfig(deliveryCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Calendar = nil
	cfg.StartMoney = 1000000
	// Keep authored effects while removing only their timing and purchase gates.
	for i := range cfg.Tiers {
		cfg.Tiers[i].LicensePrice = 0
		cfg.Tiers[i].Requires = engine.TierRequires{}
		cfg.Tiers[i].CouncilGraceTicks = 0
	}
	cfg.Tiers[len(cfg.Tiers)-1].Unlocks = append(cfg.Tiers[len(cfg.Tiers)-1].Unlocks, string(engine.MechProcedural))
	cfg.Procedural = &engine.ProceduralConfig{
		ChunkSize: 11, ChunksPerTier: 1, LicenseBase: 40, LicenseGrowth: 1.35,
		MinTicksInTier: 1, CouncilGraceTicks: 20, ForcedFeeShare: 0.5,
		Customers: engine.ProceduralCustomersConfig{Min: 3, Max: 3, IntervalMin: 45, IntervalMax: 80, Jitter: 15},
		Kitchens:  engine.ProceduralKitchensConfig{Min: 1, Max: 1, MenuMin: 1, MenuMax: 1},
		Chargers:  engine.ProceduralChargersConfig{Min: 0, Max: 1}, WaterFromTier: 100, MaxAttempts: 8,
	}
	ts, mgr := newReputationCalendarServer(t, cfg)
	token := createSession(t, ts, "next-district", 11)
	vars := map[string]any{"t": token}
	for i := 1; i < len(cfg.Tiers); i++ {
		mustQuery(t, ts, `mutation($t: String) { buyTier(id: "next-district", ownerToken: $t) { tier } }`, vars, nil)
	}
	type tier struct {
		ID                  string
		Index, LicensePrice int
		Eligible, Applied   bool
		Unmet               []string
		CouncilDueTick      *int
	}
	type snapshot struct {
		Tier  int
		Tiers []tier
		City  struct {
			Width, Height int
			Kitchens      []struct{ ID string }
		}
	}
	fields := `tier tiers { id index licensePrice eligible applied unmet councilDueTick } city { width height kitchens { id } }`
	var before struct{ Session snapshot }
	mustQuery(t, ts, `{ session(id: "next-district") { `+fields+` } }`, nil, &before)
	if len(before.Session.Tiers) != len(cfg.Tiers)+1 {
		t.Fatalf("next generated tier absent: %+v", before.Session.Tiers)
	}
	next := before.Session.Tiers[len(cfg.Tiers)]
	if !strings.HasPrefix(next.ID, "procedural_") || next.Index != len(cfg.Tiers) || next.LicensePrice != 40 || next.Eligible || len(next.Unmet) == 0 {
		t.Fatalf("next tier quote = %+v", next)
	}
	advanceTicks(t, mgr, "next-district", 1)
	mustQuery(t, ts, `{ session(id: "next-district") { `+fields+` } }`, nil, &before)
	if next := before.Session.Tiers[len(cfg.Tiers)]; !next.Eligible || len(next.Unmet) != 0 {
		t.Fatalf("generated tier did not become eligible: %+v", next)
	}
	var bought struct{ BuyTier snapshot }
	mustQuery(t, ts, `mutation($t: String) { buyTier(id: "next-district", ownerToken: $t) { `+fields+` } }`, vars, &bought)
	got := bought.BuyTier
	if got.Tier != len(cfg.Tiers) || len(got.Tiers) != len(cfg.Tiers)+2 || !got.Tiers[len(cfg.Tiers)].Applied || got.Tiers[len(cfg.Tiers)+1].LicensePrice != 54 {
		t.Fatalf("generated tier purchase = %+v", got)
	}
	if len(got.City.Kitchens) <= len(before.Session.City.Kitchens) || got.City.Width < before.Session.City.Width || got.City.Height < before.Session.City.Height {
		t.Fatalf("generated district absent: before=%+v after=%+v", before.Session.City, got.City)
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
