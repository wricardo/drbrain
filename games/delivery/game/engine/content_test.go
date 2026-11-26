package engine

import (
	"path/filepath"
	"testing"
)

// shippedCity loads maps/city.json, the content that actually ships.
func shippedCity(t *testing.T) (*City, *CityConfig) {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "maps", "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	city, cfg, err := CityFromFile(path)
	if err != nil {
		t.Fatalf("load shipped city: %v", err)
	}
	return city, cfg
}

// TestEveryGatedCarClassIsGrantable is the guard against dead content.
//
// A class declaring requires_grant is advertised in the UI at its price. If no
// build in the city carries a grant_car_class effect for it, that advertisement
// is a lie: clicking it always fails. This test is what turns "multi-car is
// supported" from a claim into something the shipped map can actually deliver.
func TestEveryGatedCarClassIsGrantable(t *testing.T) {
	_, cfg := shippedCity(t)

	granted := map[string]bool{}
	for _, g := range cfg.Tiers {
		for _, e := range g.Effects {
			if e.Type == EffectGrantCarClass && e.Class != "" {
				granted[e.Class] = true
			}
		}
	}

	for class, cc := range cfg.CarClasses {
		if !cc.RequiresGrant {
			continue
		}
		if !granted[class] {
			t.Errorf("car class %q requires a grant but no tier grants it: "+
				"it is advertised at $%d and can never be bought", class, cc.Price)
		}
	}
}

// TestShippedCarClassesAreMoneyOnly pins the current product decision: every
// shipped vehicle, including the truck, is purchasable with money alone. The
// grant mechanism still exists for custom maps, but no shipped class should
// depend on it.
func TestShippedCarClassesAreMoneyOnly(t *testing.T) {
	_, cfg := shippedCity(t)
	for class, cc := range cfg.CarClasses {
		if cc.RequiresGrant {
			t.Errorf("shipped car class %q is grant-gated; want money-only", class)
		}
	}
}

// TestShippedCarClassesCostMoney pins that the starting fleet is the only free
// car. A free class lets a player spawn an unlimited fleet for $0, which makes
// the money gate on fleet size meaningless and skips the whole "buy a second
// vehicle" decision.
func TestShippedCarClassesCostMoney(t *testing.T) {
	_, cfg := shippedCity(t)
	for class, cc := range cfg.CarClasses {
		if cc.Price <= 0 {
			t.Errorf("shipped car class %q costs $%d; every class beyond the initial fleet must cost money",
				class, cc.Price)
		}
	}
}

// TestShippedTruckIsBuyableFromTheStart pins the no-gate decision: the truck
// costs money and depot space, not a license. It must be purchasable before any
// tier has applied.
func TestShippedTruckIsBuyableFromTheStart(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 4000
	car, err := w.BuyCar("truck", "d_main")
	if err != nil {
		t.Fatalf("buy truck before any tier: %v", err)
	}
	if car.ClassName != "truck" || car.Class.Capacity != 40 {
		t.Fatalf("bought %q with capacity %d, want truck/40", car.ClassName, car.Class.Capacity)
	}
}

// TestAtLeastOneCarIsBuyable keeps the multi-car promise honest: the player must
// be able to reach a second vehicle, or the fleet mechanics are unreachable.
func TestAtLeastOneCarIsBuyable(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Ledger.Money = 100000

	buyable := 0
	for _, cc := range w.CarClassCatalog() {
		if cc.Price > 0 && cc.Unlocked {
			buyable++
		}
	}
	if buyable == 0 {
		t.Fatal("no paid car class is purchasable: the player can never scale past one car")
	}
}

// TestEveryHiddenDistrictCanBeRevealed guards the other half of the "map
// evolves" promise. A district authored hidden with no reveal stage is
// permanently dark: 23% of the map that no amount of play can reach.
func TestEveryHiddenDistrictCanBeRevealed(t *testing.T) {
	_, cfg := shippedCity(t)

	revealable := map[string]bool{}
	for _, g := range cfg.Tiers {
		for _, e := range g.Effects {
			if e.Type == EffectRevealDistrict && e.District != "" {
				revealable[e.District] = true
			}
		}
	}

	for name, d := range cfg.Districts {
		if !d.Hidden {
			continue
		}
		if !revealable[name] {
			tiles := 0
			for _, r := range d.Rects {
				tiles += (r[2] - r[0] + 1) * (r[3] - r[1] + 1)
			}
			t.Errorf("district %q is hidden (%d tiles) but no tier reveals it: "+
				"permanently unreachable", name, tiles)
		}
	}
}

// TestTierScheduleIsCoherent keeps the ladder coherent: ids exist and are
// unique, tier 0 is free and unconditional, and the migrated schedule never
// runs backwards in time.
func TestTierScheduleIsCoherent(t *testing.T) {
	_, cfg := shippedCity(t)
	if len(cfg.Tiers) == 0 {
		t.Fatal("shipped city has no tiers: nothing ever expands")
	}
	seen := map[string]bool{}
	var last int64
	for i, g := range cfg.Tiers {
		if g.ID == "" {
			t.Errorf("tier %d has no id", i)
			continue
		}
		if seen[g.ID] {
			t.Errorf("duplicate tier id %q", g.ID)
		}
		seen[g.ID] = true
		at := g.Requires.MinTick + g.CouncilGraceTicks
		if i > 0 && at < last {
			t.Errorf("tier %q applies at tick %d, before the previous tier's %d", g.ID, at, last)
		}
		last = at
	}
	if t0 := cfg.Tiers[0]; t0.LicensePrice != 0 || t0.Requires != (TierRequires{}) {
		t.Errorf("tier 0 = %+v, want free with no requirements", t0)
	}
}

// TestRevealedDistrictBecomesReachable proves the reveal actually opens the
// region: after the stage applies, the tiles must be walkable and nothing
// stranded.
func TestRevealedDistrictBecomesReachable(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}

	target := Position{17, 3} // harbour charger tile
	if w.City.Walkable(target) {
		t.Fatal("precondition: harbour should start hidden")
	}

	applyAllTiers(t, w, cfg)

	if !w.City.Walkable(target) {
		t.Error("harbour still unreachable after the whole tier ladder")
	}
	if stranded := w.City.StrandedEntities(); len(stranded) > 0 {
		t.Errorf("the tier ladder stranded: %v", stranded)
	}
}

// TestEveryCustomerHasASupplyingKitchen is a softer content check: a customer
// demanding an item no kitchen serves would only ever produce starving orders.
func TestEveryCustomerHasASupplyingKitchen(t *testing.T) {
	city, _ := shippedCity(t)
	// Hidden districts make entities unreachable by design, so evaluate the
	// fully revealed city: the question is whether supply exists at all.
	city.RevealAll()
	for _, cu := range city.Customers {
		for _, item := range cu.Demands {
			if !city.anyKitchenServes(item) {
				t.Errorf("customer %q demands %q but no kitchen serves it", cu.ID, item)
			}
		}
	}
}

// TestHiddenEntitiesAreNotStranded pins a subtle guard fix.
//
// StrandedEntities originally counted every kitchen and customer that could not
// be reached, including ones inside a hidden district. That is wrong: an entity
// in undiscovered territory is not stranded, it is simply not yet in play. The
// bug made every build fail as soon as a map authored content for a district it
// had not revealed yet, which is exactly how a map is meant to be authored.
func TestHiddenEntitiesAreNotStranded(t *testing.T) {
	city, cfg := shippedCity(t)

	hidden := 0
	for _, k := range city.Kitchens {
		if city.IsHidden(k.Pos) {
			hidden++
		}
	}
	for _, c := range city.Customers {
		if city.IsHidden(c.Pos) {
			hidden++
		}
	}
	if hidden == 0 {
		t.Skip("shipped city has no entities in hidden districts; nothing to check")
	}

	// With the districts hidden, the city must still report nothing stranded.
	if stranded := city.StrandedEntities(); len(stranded) > 0 {
		t.Fatalf("entities in hidden districts reported as stranded: %v", stranded)
	}

	bridge, ok := tierByIDFromConfig(cfg, "g02_harbour_gate")
	if !ok {
		t.Fatal("shipped city has no East Bridge tier")
	}
	gate, ok := tierByIDFromConfig(cfg, "g02_harbour_gate")
	if !ok {
		t.Fatal("shipped city has no Harbour Gate tier")
	}
	var district string
	for _, e := range gate.Effects {
		if e.Type == EffectRevealDistrict {
			district = e.District
		}
	}
	if district == "" {
		t.Fatal("Harbour Gate reveals no district")
	}

	// The guard must still catch a genuinely cut-off region. Note that the
	// harbour build also places a charger inside the district, and a charger is
	// a reachability seed, so the harbour reaches itself. That is correct: the
	// player can always drive within a district once inside. The cut-off case
	// worth catching is a district with no seed of its own and no road in, so
	// build one to prove the guard still fires.
	cut, _, err := CityFromFile(filepath.Join("..", "..", "maps", "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Drop every charger/depot seed, leaving only the depot as a seed outside
	// the harbour, then reveal the harbour unbridged: its entities must be
	// reported because nothing reaches them.
	cut.Chargers = nil
	cut.RevealRegion(cut.DistrictTiles(district))
	if stranded := cut.StrandedEntities(); len(stranded) == 0 {
		t.Fatal("a revealed district with no road in and no charger inside should strand its entities")
	}

	// And bridging first makes it safe, which is what the real build does.
	fresh2, _, err := CityFromFile(filepath.Join("..", "..", "maps", "city.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range bridge.Effects {
		if e.Type != EffectBuildBridge {
			continue
		}
		for _, tw := range e.Tiles {
			if err := fresh2.SetTerrain(Position{tw.X, tw.Y}, RoadTile); err != nil {
				t.Fatal(err)
			}
		}
	}
	fresh2.RevealRegion(fresh2.DistrictTiles(district))
	if stranded := fresh2.StrandedEntities(); len(stranded) > 0 {
		t.Fatalf("bridged and revealed harbour should be coherent, got %v", stranded)
	}
}

// TestEveryKitchenIsReachableOnAStarterCar is the distance guard.
//
// A district can be revealed and still be useless: the harbour kitchen sat 30
// steps from the depot, beyond a scooter's 24-battery range, so a player who
// bought access still could not service it. Reachability is not enough — the
// content has to be reachable on the cheapest car, or with a charger as a
// stepping stone.
//
// This models a two-leg trip: depot -> nearest charger, then charger -> kitchen.
func TestEveryKitchenIsReachableOnAStarterCar(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Evaluate the finished city: apply the whole ladder, as a progressed
	// player has by the last tier.
	applyAllTiers(t, w, cfg)

	var starter int
	for _, ic := range cfg.InitialCars {
		if cc, ok := cfg.CarClasses[ic.Class]; ok {
			starter = cc.MaxBattery
			break
		}
	}
	if starter == 0 {
		t.Skip("initial_cars names no known car class")
	}

	for _, k := range w.City.Kitchens {
		if withinChargedRange(w, k.Pos, starter) {
			continue
		}
		t.Errorf("kitchen %q at %v is unreachable within %d battery, even via a charger",
			k.ID, k.Pos, starter)
	}
}

// withinChargedRange reports whether a car with the given battery can reach
// target directly, or by charging at some depot/charger on the way (two legs).
func withinChargedRange(w *World, target Position, battery int) bool {
	for _, d := range w.City.Depots {
		if w.City.Distance(d.Pos, target) <= battery {
			return true
		}
	}
	for _, ch := range w.City.Chargers {
		// Leg 1: depot/charger -> this charger. Leg 2: charger -> target.
		if w.City.Distance(ch.Pos, target) > battery {
			continue
		}
		for _, d := range w.City.Depots {
			if w.City.Distance(d.Pos, ch.Pos) <= battery {
				return true
			}
		}
	}
	return false
}

// TestTierLadderCompletesInPlay is the end-to-end content guard for the
// shipped city. It plays the map forward with the same simple driver the upkeep
// tests use and asserts the whole ladder applies by itself (the council, with
// the migrated one-tick grace): every district opens and the map is fully
// visible by the last tier.
func TestTierLadderCompletesInPlay(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 0x5eed5eed)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Tiers) == 0 {
		t.Fatal("shipped city has no tiers")
	}
	runSim(t, w, int(lastTierTick(cfg))+20)

	if got, want := len(w.TierLog), len(cfg.Tiers); got != want {
		t.Fatalf("tiers applied = %d, want %d after %d ticks", got, want, w.Tick)
	}
	if w.City.HiddenCount() != 0 {
		t.Errorf("%d tiles remain unexplored: the ladder never opened the whole map", w.City.HiddenCount())
	}
	if got, want := w.Tier(), len(cfg.Tiers)-1; got != want {
		t.Errorf("tier = %d, want %d once every tier has applied", got, want)
	}
}

// TestMigratedTiersFireOnTheOldStageTicks pins the pacing guarantee of the
// growth->tier migration: the council applies each shipped tier at exactly the
// tick its tier used to fire, not one earlier and not one later.
func TestMigratedTiersFireOnTheOldStageTicks(t *testing.T) {
	city, cfg := shippedCity(t)
	w, err := NewWorldSeeded(city, cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Tiers) < 2 {
		t.Fatal("shipped city has no tiers beyond the first")
	}
	for i := 1; i < len(cfg.Tiers); i++ {
		tr := cfg.Tiers[i]
		at := tr.Requires.MinTick + tr.CouncilGraceTicks
		for w.Tick < at {
			w.AdvanceNoPause()
			if len(w.TierLog) > i {
				t.Fatalf("tier %q applied at tick %d, before its scheduled %d", tr.ID, w.Tick, at)
			}
		}
		w.AdvanceNoPause()
		if len(w.TierLog) != i+1 {
			t.Fatalf("tier %q did not apply at its scheduled tick %d", tr.ID, at)
		}
		if got := w.TierLog[i]; got.Tick != at || !got.Forced || got.Fee != 0 {
			t.Fatalf("tier log entry = %+v, want a free forced entry at tick %d", got, at)
		}
	}
}
