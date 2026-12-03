package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
	"github.com/wricardo/drbrain/platform/sessionstore"
)

// Account ids are 24 lower-case hex in production; the manager sanitizes
// anything else to the guest id, so tests must use the real shape when they
// mean to be a distinct owner.
const (
	ownerA = "aaaaaaaaaaaaaaaaaaaaaaaa"
	ownerB = "bbbbbbbbbbbbbbbbbbbbbbbb"
)

// multiCityConfig is a minimal playable 5x5 city with a display name. The name
// is the observable snapshot marker in these tests.
func multiCityConfig(name string) *engine.CityConfig {
	return &engine.CityConfig{
		Name:  name,
		Width: 5, Height: 5,
		TickMS:              300,
		GroundExtraStepCost: 1,
		TicksPerMonth:       600,
		MaxEvents:           500,
		MaxReputation:       5,
		AutosaveTicks:       60,
		Layout: []string{
			".....",
			"#####",
			"##D##",
			"#####",
			".....",
		},
		Legend: map[string]string{
			".": "road",
			"#": "building",
			"D": "depot",
		},
		Depots: []engine.DepotConfig{
			{ID: "home", Pos: engine.Position{X: 2, Y: 2}},
		},
		Pressure: engine.PressureConfig{
			AlphaPerMonth:    0.25,
			MaxSpawnsPerTick: 1,
			Curves: engine.CurvesConfig{
				TargetPerCustomer: engine.Curve{Base: 0.75, PerP: 0, Min: 0.75, Max: 0.75},
				CooldownScale:     engine.Curve{Base: 1, PerP: -0.5, Min: 0.5, Max: 1},
				DeadlineSlack:     engine.Curve{Base: 2, PerP: 0, Min: 2, Max: 2},
				RewardMultiplier:  engine.Curve{Base: 1, PerP: 0, Min: 1, Max: 1},
				CostMultiplier:    engine.Curve{Base: 1, PerP: 0, Min: 1, Max: 1},
				DisruptionRate:    engine.Curve{Base: 1, PerP: 0, Min: 1, Max: 1},
			},
		},
		OrderKinds: map[engine.OrderKind]engine.OrderKindConfig{
			"standard": {Weight: engine.Curve{Base: 1, Min: 1, Max: 1}, MinSize: 1, MaxSize: 1, DeadlineMult: 1, PayMult: 1},
		},
		Orders: engine.OrdersConfig{
			MinSpawnGapTicks:    12,
			RewardBulkBase:      0.6,
			RewardBulkPerBox:    0.4,
			ExpireFineDivisor:   4,
			MinRouteTicks:       5,
			MinDeadlineTicks:    10,
			UnreachableLegTicks: 20,
			LatePayMultiplier:   0.6,
		},
		Charging: engine.ChargingConfig{DepotRate: 6, ChargerRate: 2},
		Fleet:    &engine.FleetConfig{},
		// Validation requires a ladder; these tests are about the city
		// catalogue and session persistence, not progression.
		Tiers: []engine.TierConfig{{ID: "t0", Title: "Start"}},
	}
}

func writeCityFile(t *testing.T, dir, id string, cfg *engine.CityConfig) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func openCityCatalog(t *testing.T, dir string, pool *pgxpool.Pool) *cityconfig.Manager {
	t.Helper()
	cat, err := cityconfig.Open(cityconfig.Options{
		BuiltinDir:    dir,
		DefaultCityID: "city",
		Pool:          pool,
	})
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	return cat
}

func memoryManager(t *testing.T, cat CityCatalog) *Manager {
	t.Helper()
	mgr := &Manager{
		catalog:  cat,
		store:    sessionstore.NewMemory(sessionstore.Options{}),
		sessions: map[string]*Session{},
	}
	t.Cleanup(func() { _ = mgr.Close() })
	return mgr
}

func TestBuiltinCitiesCoexist(t *testing.T) {
	dir := t.TempDir()
	writeCityFile(t, dir, "city", multiCityConfig("Default City"))
	writeCityFile(t, dir, "alpha", multiCityConfig("Alpha"))
	mgr := memoryManager(t, openCityCatalog(t, dir, nil))

	alpha, _, err := mgr.Create("alpha-session", 1, "", "alpha", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	def, _, err := mgr.Create("default-session", 2, "", "", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := alpha.Snapshot().City.Name; got != "Alpha" {
		t.Fatalf("alpha city = %q", got)
	}
	if got := def.Snapshot().City.Name; got != "Default City" {
		t.Fatalf("default city = %q", got)
	}
	if got := def.Summary().CityID; got != "city" {
		t.Fatalf("default summary city = %q, want city", got)
	}
	if got := alpha.Summary().CityID; got != "alpha" {
		t.Fatalf("alpha summary city = %q", got)
	}
}

func TestUnknownAndHiddenCityRejectedAtCreate(t *testing.T) {
	pool := pgtest.Pool(t)
	dir := t.TempDir()
	writeCityFile(t, dir, "city", multiCityConfig("Default City"))
	cat := openCityCatalog(t, dir, pool)
	mgr := memoryManager(t, cat)

	if _, _, err := mgr.Create("nope", 1, "", "missing", engine.ModeStandard, ""); !errors.Is(err, ErrCityNotFound) {
		t.Fatalf("unknown city = %v, want ErrCityNotFound", err)
	}
	if err := cat.CreateDraft("draft", multiCityConfig("Draft"), ownerA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mgr.Create("hidden", 1, ownerB, "draft", engine.ModeStandard, ""); !errors.Is(err, ErrCityNotFound) {
		t.Fatalf("other player's draft = %v, want ErrCityNotFound", err)
	}
	if _, _, err := mgr.Create("mine", 1, ownerA, "draft", engine.ModeStandard, ""); err != nil {
		t.Fatalf("owner could not play their draft: %v", err)
	}
}

func TestCustomCitySessionSnapshotAndPersistence(t *testing.T) {
	pool := pgtest.Pool(t)
	dir := t.TempDir()
	writeCityFile(t, dir, "city", multiCityConfig("Default City"))
	cat := openCityCatalog(t, dir, pool)

	if err := cat.CreateDraft("bravo", multiCityConfig("Bravo"), ownerA); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.Publish("bravo", cityconfig.Actor{AccountID: ownerA}); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(cat, pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mgr.Close() })

	b, _, err := mgr.Create("on-b", 7, ownerA, "bravo", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := mgr.Create("on-a", 8, ownerA, "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := b.Snapshot().City.Name; got != "Bravo" {
		t.Fatalf("b city = %q", got)
	}
	if got := a.Snapshot().City.Name; got != "Default City" {
		t.Fatalf("a city = %q", got)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}

	var p persisted
	if err := json.Unmarshal(storedPayload(t, mgr, "on-b"), &p); err != nil {
		t.Fatal(err)
	}
	if p.CityID != "bravo" || p.CityFile != "" {
		t.Fatalf("persisted city id/file = %q/%q", p.CityID, p.CityFile)
	}

	mgr.Evict("on-b")
	reloaded, err := mgr.GetOrLoad("on-b")
	if err != nil {
		t.Fatalf("reload b: %v", err)
	}
	if got := reloaded.Snapshot().City.Name; got != "Bravo" {
		t.Fatalf("reloaded b city = %q", got)
	}

	// Editing b changes what a NEW session gets, never a snapshot.
	if _, err := cat.SaveOwned("bravo", multiCityConfig("Bravo Edited"), cityconfig.Actor{AccountID: ownerA}); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Snapshot().City.Name; got != "Bravo" {
		t.Fatalf("live session changed with its city: %q", got)
	}
	// Saving a published city as its owner puts it back in DRAFT and changes
	// what a NEW session gets. A save freezes the city document it started
	// from, so an edit to the catalogue never rewrites a reloaded run.
	mgr.Evict("on-b")
	reloaded, err = mgr.GetOrLoad("on-b")
	if err != nil {
		t.Fatalf("owner could not reload a session on their draft city: %v", err)
	}
	if got := reloaded.Snapshot().City.Name; got != "Bravo" {
		t.Fatalf("reloaded draft-city session = %q, want the frozen content", got)
	}
	newB, _, err := mgr.Create("new-b", 9, ownerA, "bravo", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := newB.Snapshot().City.Name; got != "Bravo Edited" {
		t.Fatalf("new session city = %q", got)
	}
	if got := a.Snapshot().City.Name; got != "Default City" {
		t.Fatalf("editing b changed a: %q", got)
	}

	// Deleting b cannot break a reload: the save carries its own city. It also
	// leaves the live session and a's (builtin) city untouched.
	if err := cat.DeleteOwned("bravo", cityconfig.Actor{AccountID: ownerA}); err != nil {
		t.Fatal(err)
	}
	reloaded.Do(func(w *engine.World) { w.Advance() })
	if got := reloaded.Snapshot().City.Name; got != "Bravo" {
		t.Fatalf("live session broke on city deletion: %q", got)
	}
	if err := reloaded.Save(); err != nil {
		t.Fatal(err)
	}
	mgr.Evict("on-b")
	reloaded, err = mgr.GetOrLoad("on-b")
	if err != nil {
		t.Fatalf("reload of a saved deleted city should use the frozen document: %v", err)
	}
	if got := reloaded.Snapshot().City.Name; got != "Bravo" {
		t.Fatalf("frozen city after deletion = %q", got)
	}
	// Listing a save whose city was deleted must still work for a save picker.
	var listed bool
	for _, sum := range mgr.List(ListOptions{}) {
		if sum.ID == "on-b" {
			listed = true
			if sum.CityID != "bravo" {
				t.Fatalf("listed city id = %q, want bravo", sum.CityID)
			}
		}
	}
	if !listed {
		t.Fatal("save with a deleted city disappeared from List")
	}
	if got := a.Snapshot().City.Name; got != "Default City" {
		t.Fatalf("deleting b changed a: %q", got)
	}
	if err := a.Save(); err != nil {
		t.Fatal(err)
	}
	mgr.Evict("on-a")
	if _, err := mgr.GetOrLoad("on-a"); err != nil {
		t.Fatalf("reload a after b deletion: %v", err)
	}
}

func TestLegacyPayloadWithoutCityIDLoadsDefault(t *testing.T) {
	dir := t.TempDir()
	writeCityFile(t, dir, "city", multiCityConfig("Default City"))
	mgr := memoryManager(t, openCityCatalog(t, dir, nil))

	sess, _, err := mgr.Create("legacy", 3, "", "", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := sess.Save(); err != nil {
		t.Fatal(err)
	}
	mgr.Evict("legacy")

	rewritePayload(t, mgr, "legacy", func(doc map[string]any) {
		delete(doc, "city_id")
		doc["city_file"] = "city.json"
	})
	reloaded, err := mgr.GetOrLoad("legacy")
	if err != nil {
		t.Fatalf("legacy city_file payload: %v", err)
	}
	if got := reloaded.Summary().CityID; got != "city" {
		t.Fatalf("city id = %q, want city", got)
	}

	// A legacy file base that no longer resolves falls back to the default.
	mgr.Evict("legacy")
	rewritePayload(t, mgr, "legacy", func(doc map[string]any) {
		delete(doc, "city_id")
		doc["city_file"] = "retired.json"
	})
	reloaded, err = mgr.GetOrLoad("legacy")
	if err != nil {
		t.Fatalf("legacy fallback: %v", err)
	}
	if got := reloaded.Snapshot().City.Name; got != "Default City" {
		t.Fatalf("fallback city = %q", got)
	}

	// No city information at all is the oldest shape and means the default.
	mgr.Evict("legacy")
	rewritePayload(t, mgr, "legacy", func(doc map[string]any) {
		delete(doc, "city_id")
		delete(doc, "city_file")
	})
	reloaded, err = mgr.GetOrLoad("legacy")
	if err != nil {
		t.Fatalf("legacy empty city: %v", err)
	}
	if got := reloaded.Summary().CityID; got != "city" {
		t.Fatalf("city id = %q, want city", got)
	}
}
