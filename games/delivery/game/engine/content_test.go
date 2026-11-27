package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

// shippedMaps are the builtin cities. Every content rule below holds for all of
// them: São Paulo may unlock mechanics in a different order than the default
// city, but it must still deliver the whole game by tier 10.
var shippedMaps = []string{"city", "saopaulo", "saopaulo2"}

// authoredTiers is the number of hand-authored tiers (0 to 10); the city grows
// procedurally after the last one.
const authoredTiers = 11

func loadShippedMap(t *testing.T, name string) (*City, *CityConfig) {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", "maps", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	city, cfg, err := CityFromFile(path)
	if err != nil {
		t.Fatalf("load shipped map %s: %v", name, err)
	}
	return city, cfg
}

// shippedCity loads maps/city.json, the content that actually ships.
func shippedCity(t *testing.T) (*City, *CityConfig) {
	t.Helper()
	return loadShippedMap(t, "city")
}

func forEachShippedMap(t *testing.T, check func(t *testing.T, city *City, cfg *CityConfig)) {
	t.Helper()
	for _, name := range shippedMaps {
		t.Run(name, func(t *testing.T) {
			city, cfg := loadShippedMap(t, name)
			check(t, city, cfg)
		})
	}
}

func newShippedWorld(t *testing.T, city *City, cfg *CityConfig, seed uint64) *World {
	t.Helper()
	w, err := NewWorldSeeded(city, cfg, seed)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// unlockedByTier returns the mechanics tiers 0..through unlock, cumulatively.
func unlockedByTier(cfg *CityConfig, through int) map[Mechanic]bool {
	out := map[Mechanic]bool{}
	for i := 0; i <= through && i < len(cfg.Tiers); i++ {
		for _, m := range cfg.Tiers[i].Unlocks {
			out[Mechanic(m)] = true
		}
	}
	return out
}

// TestEveryGatedCarClassIsGrantable is the guard against dead content.
//
// A class declaring requires_grant is advertised in the UI at its price. If no
// tier carries a grant_car_class effect for it, that advertisement is a lie:
// clicking it always fails.
func TestEveryGatedCarClassIsGrantable(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		granted := map[string]bool{}
		for _, tier := range cfg.Tiers {
			for _, e := range tier.Effects {
				if e.Type == EffectGrantCarClass && e.Class != "" {
					granted[e.Class] = true
				}
			}
		}
		for class, cc := range cfg.CarClasses {
			if cc.RequiresGrant && !granted[class] {
				t.Errorf("car class %q requires a grant but no tier grants it: "+
					"it is advertised at $%d and can never be bought", class, cc.Price)
			}
		}
		for class := range granted {
			if cc, ok := cfg.CarClasses[class]; !ok || !cc.RequiresGrant {
				t.Errorf("a tier grants %q, which is not a requires_grant class", class)
			}
		}
	})
}

// TestShippedCarClassesCostMoney pins that the starting fleet is the only free
// car. A free class lets a player spawn an unlimited fleet for $0, which makes
// the money gate on fleet size meaningless.
func TestShippedCarClassesCostMoney(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		for class, cc := range cfg.CarClasses {
			if cc.Price <= 0 {
				t.Errorf("shipped car class %q costs $%d; every class beyond the initial fleet must cost money", class, cc.Price)
			}
		}
	})
}

// TestVehiclesJoinTheGarageWithTheirTier pins the fleet-composition arc: only
// the starting scooter class is buyable at tier 0, and every other class opens
// when a tier grants it.
func TestVehiclesJoinTheGarageWithTheirTier(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)
		w.Ledger.Money = 1_000_000
		for _, cc := range w.CarClassCatalog() {
			want := !cfg.CarClasses[cc.Class].RequiresGrant
			if cc.Unlocked != want {
				t.Errorf("tier 0: class %q unlocked = %v, want %v", cc.Class, cc.Unlocked, want)
			}
		}
		if err := w.ApplyAllTiersForTest(); err != nil {
			t.Fatal(err)
		}
		for _, cc := range w.CarClassCatalog() {
			if !cc.Unlocked {
				t.Errorf("after the ladder class %q is still locked", cc.Class)
			}
		}
		if _, err := w.BuyCar("truck", cfg.Depots[0].ID); err != nil {
			t.Errorf("buy truck after the ladder: %v", err)
		}
	})
}

// TestEveryHiddenDistrictCanBeRevealed guards the "map evolves" promise. A
// district authored hidden with no reveal stage is permanently dark.
func TestEveryHiddenDistrictCanBeRevealed(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		revealable := map[string]bool{}
		for _, tier := range cfg.Tiers {
			for _, e := range tier.Effects {
				if e.Type == EffectRevealDistrict && e.District != "" {
					revealable[e.District] = true
				}
			}
		}
		for name, d := range cfg.Districts {
			if d.Hidden && !revealable[name] {
				t.Errorf("district %q is hidden but no tier reveals it: permanently unreachable", name)
			}
		}
	})
}

// TestTierScheduleIsCoherent keeps the ladder coherent: eleven authored tiers,
// unique ids, tier 0 free and unconditional, and requirements and prices that
// never run backwards.
func TestTierScheduleIsCoherent(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		if len(cfg.Tiers) != authoredTiers {
			t.Fatalf("authored tiers = %d, want %d", len(cfg.Tiers), authoredTiers)
		}
		if t0 := cfg.Tiers[0]; t0.LicensePrice != 0 || t0.Requires != (TierRequires{}) {
			t.Errorf("tier 0 = %+v, want free with no requirements", t0)
		}
		seen := map[string]bool{}
		for i, g := range cfg.Tiers {
			if g.ID == "" || seen[g.ID] {
				t.Errorf("tier %d has an empty or duplicate id %q", i, g.ID)
			}
			seen[g.ID] = true
			if i == 0 {
				continue
			}
			prev := cfg.Tiers[i-1]
			if g.LicensePrice <= 0 {
				t.Errorf("tier %q is free: only tier 0 may be", g.ID)
			}
			if g.LicensePrice < prev.LicensePrice || g.Requires.MinTick < prev.Requires.MinTick ||
				g.Requires.MinDeliveries < prev.Requires.MinDeliveries || g.Requires.MinReputation < prev.Requires.MinReputation {
				t.Errorf("tier %q is easier than %q: price, tick, deliveries and reputation must not decrease", g.ID, prev.ID)
			}
			if g.CouncilGraceTicks <= 0 {
				t.Errorf("tier %q has no council grace: a stalled player could never be pushed on", g.ID)
			}
		}
	})
}

// TestTierDescriptionsTeachTheMechanic requires the tutorial text the tiers UI
// shows: a title and one or two sentences.
func TestTierDescriptionsTeachTheMechanic(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		for _, tier := range cfg.Tiers {
			if strings.TrimSpace(tier.Title) == "" {
				t.Errorf("tier %q has no title", tier.ID)
			}
			text := strings.TrimSpace(tier.Description)
			if text == "" {
				t.Errorf("tier %q has no description", tier.ID)
				continue
			}
			if sentences := strings.Count(text, ". ") + 1; sentences > 2 {
				t.Errorf("tier %q description has %d sentences, want at most 2: %q", tier.ID, sentences, text)
			}
		}
	})
}

// TestEveryMechanicIsUnlockedByTierTen is the completeness rule for the arc:
// whatever order a map chooses, the player owns the whole game by tier 10.
func TestEveryMechanicIsUnlockedByTierTen(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		unlocked := unlockedByTier(cfg, authoredTiers-1)
		for m := range knownMechanics {
			if !unlocked[m] {
				t.Errorf("mechanic %q is not unlocked by any of tiers 0-%d", m, authoredTiers-1)
			}
		}
		// A mechanic unlocked twice would make the second tier teach nothing.
		count := map[Mechanic]int{}
		for _, tier := range cfg.Tiers {
			for _, m := range tier.Unlocks {
				count[Mechanic(m)]++
			}
		}
		for m, n := range count {
			if n > 1 {
				t.Errorf("mechanic %q is unlocked by %d tiers", m, n)
			}
		}
	})
}

// TestDefaultCityFollowsTheEpicArc pins one new mechanic per tier in the order
// the design table promises.
func TestDefaultCityFollowsTheEpicArc(t *testing.T) {
	_, cfg := shippedCity(t)
	arc := [][]Mechanic{
		{MechEconomy, MechCredit},
		{MechChargingPurchase},
		{MechDecline, MechSatisfaction, MechDistrictRep, MechRoutePlanner},
		{MechExpress},
		{MechKitchenPrep},
		{MechBulk, MechVehicleAccess},
		{MechCalendar},
		{MechContracts},
		{MechInfrastructure, MechTransfer},
		{MechDisruptions},
		{MechDispatcher, MechColdChain, MechScheduled, MechBatch, MechVIP, MechProcedural},
	}
	for i, want := range arc {
		got := map[Mechanic]bool{}
		for _, m := range cfg.Tiers[i].Unlocks {
			got[Mechanic(m)] = true
		}
		if len(got) != len(want) {
			t.Errorf("tier %d unlocks %v, want %v", i, cfg.Tiers[i].Unlocks, want)
			continue
		}
		for _, m := range want {
			if !got[m] {
				t.Errorf("tier %d does not unlock %q (has %v)", i, m, cfg.Tiers[i].Unlocks)
			}
		}
	}
}

// TestDefaultCityTierZeroIsATutorial pins the opening: one scooter, two
// customers, one kitchen, and nothing else visible.
func TestDefaultCityTierZeroIsATutorial(t *testing.T) {
	city, cfg := shippedCity(t)
	w := newShippedWorld(t, city, cfg, 1)
	if len(w.Cars) != 1 || w.Cars[0].ClassName != "scooter" {
		t.Errorf("start fleet = %d cars, want one scooter", len(w.Cars))
	}
	visible := 0
	for _, cu := range w.City.Customers {
		if !w.City.IsHidden(cu.Pos) {
			visible++
		}
	}
	if visible != 2 || len(w.City.Kitchens) != 1 {
		t.Errorf("tier 0 has %d customers and %d kitchens, want 2 and 1", visible, len(w.City.Kitchens))
	}
	if len(w.City.Chargers) != 0 {
		t.Errorf("tier 0 has %d chargers; charging is tier 1's lesson", len(w.City.Chargers))
	}
}

// TestUnlockedMechanicsHaveTheirConfig keeps a tier from unlocking a mechanic
// whose config block was left out: it would unlock nothing.
func TestUnlockedMechanicsHaveTheirConfig(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		blocks := map[Mechanic]bool{
			MechEconomy:        cfg.Economy != nil,
			MechCredit:         cfg.Credit != nil,
			MechSatisfaction:   cfg.Satisfaction != nil,
			MechDistrictRep:    cfg.Reputation != nil,
			MechCalendar:       cfg.Calendar != nil,
			MechRoutePlanner:   cfg.Automation != nil,
			MechDispatcher:     cfg.Automation != nil && cfg.Automation.MaxRules > 0,
			MechProcedural:     cfg.Procedural != nil && cfg.Ascension != nil && len(cfg.Ascension.Pool) > 0,
			MechInfrastructure: cfg.Infrastructure != nil && cfg.Infrastructure.Enabled,
			MechContracts:      cfg.Contracts != nil,
			MechDisruptions:    cfg.Disruptions != nil,
		}
		for kind, rule := range cfg.OrderKinds {
			if rule.Mechanic != "" {
				blocks[rule.Mechanic] = true
				_ = kind
			}
		}
		for _, k := range cfg.Kitchens {
			if len(k.PrepTicks) > 0 {
				blocks[MechKitchenPrep] = true
			}
		}
		vehicle := false
		for _, cc := range cfg.CarClasses {
			if cc.LaneAccess || cc.IgnoresClosures || len(cc.RestrictedTerrain) > 0 || len(cc.PeakBannedDistricts) > 0 {
				vehicle = true
			}
		}
		blocks[MechVehicleAccess] = vehicle
		// These have no config block of their own.
		blocks[MechDecline], blocks[MechTransfer], blocks[MechChargingPurchase] = true, true, true
		for m := range unlockedByTier(cfg, authoredTiers-1) {
			if !blocks[m] {
				t.Errorf("a tier unlocks %q but the city configures nothing for it", m)
			}
		}
		if cfg.Calendar != nil && len(cfg.Calendar.DemandCurve) > 0 {
			peak := false
			for _, p := range cfg.Calendar.DemandCurve {
				if p[1] >= calendarPeakThreshold(cfg.Calendar) {
					peak = true
				}
			}
			if !peak {
				t.Error("the calendar curve never reaches the peak threshold: rush-hour rules could never fire")
			}
		}
	})
}

// TestEveryTierIsReachable walks the ladder as a player would: meet the
// requirements, pay the licence, and the tier applies and unlocks what it says.
func TestEveryTierIsReachable(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)
		for i := 1; i < len(cfg.Tiers); i++ {
			req := cfg.Tiers[i].Requires
			w.Tick = req.MinTick
			w.Ledger.Deliveries = req.MinDeliveries
			w.Ledger.Reputation = max(w.Ledger.Reputation, req.MinReputation)
			w.Ledger.Money = cfg.Tiers[i].LicensePrice + 1000
			if ok, unmet := w.Eligible(i); !ok {
				t.Fatalf("tier %d (%s) not eligible with its own requirements met: %v", i, cfg.Tiers[i].ID, unmet)
			}
			if err := w.BuyTier(); err != nil {
				t.Fatalf("buy tier %d (%s): %v", i, cfg.Tiers[i].ID, err)
			}
			if got := w.Tier(); got != i {
				t.Fatalf("tier = %d after buying tier %d", got, i)
			}
			for _, m := range cfg.Tiers[i].Unlocks {
				if !w.Unlocked(Mechanic(m)) {
					t.Errorf("tier %d did not unlock %q", i, m)
				}
			}
		}
		for m := range knownMechanics {
			if !w.Unlocked(m) {
				t.Errorf("mechanic %q is still locked at the top of the ladder", m)
			}
		}
		// Procedural tiers continue the ladder.
		w.Tick += 100000
		w.Ledger.Money = 1 << 40
		if err := w.BuyTier(); err != nil {
			t.Fatalf("first procedural tier: %v", err)
		}
		if w.Tier() != authoredTiers {
			t.Fatalf("tier = %d after the first procedural purchase, want %d", w.Tier(), authoredTiers)
		}
	})
}

// TestRevealedDistrictsBecomeReachable proves the ladder opens every district:
// after the last tier nothing is hidden and nothing is stranded.
func TestRevealedDistrictsBecomeReachable(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)
		if w.City.HiddenCount() == 0 {
			t.Fatal("precondition: some districts start hidden")
		}
		if err := w.ApplyAllTiersForTest(); err != nil {
			t.Fatal(err)
		}
		if n := w.City.HiddenCount(); n != 0 {
			t.Errorf("%d tiles remain unexplored after the whole ladder", n)
		}
		if stranded := w.City.StrandedEntities(); len(stranded) > 0 {
			t.Errorf("the tier ladder stranded: %v", stranded)
		}
		reach := w.City.Reachable(w.City.Depots[0].Pos)
		for _, k := range w.City.Kitchens {
			if !reach[k.Pos] {
				t.Errorf("kitchen %s cannot reach the main depot", k.ID)
			}
		}
		for _, cu := range w.City.Customers {
			if !reach[cu.Pos] {
				t.Errorf("customer %s cannot reach the main depot", cu.ID)
			}
		}
	})
}

// TestEveryCustomerHasASupplyingKitchen is a softer content check: a customer
// demanding an item no kitchen serves would only ever produce starving orders.
func TestEveryCustomerHasASupplyingKitchen(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)
		if err := w.ApplyAllTiersForTest(); err != nil {
			t.Fatal(err)
		}
		for _, cu := range w.City.Customers {
			for _, item := range cu.Demands {
				if !w.City.anyKitchenServes(item) {
					t.Errorf("customer %q demands %q but no kitchen serves it", cu.ID, item)
				}
			}
		}
	})
}

// TestEveryKitchenIsReachableOnAStarterCar is the distance guard.
//
// A district can be revealed and still be useless: a kitchen beyond a
// scooter's range from any depot is not serviceable even though it is
// reachable. The content has to be reachable on the cheapest car, or with a
// charger as a stepping stone (two legs).
func TestEveryKitchenIsReachableOnAStarterCar(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)
		if err := w.ApplyAllTiersForTest(); err != nil {
			t.Fatal(err)
		}
		starter := 0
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
			if !withinChargedRange(w, k.Pos, starter) {
				t.Errorf("kitchen %q at %v is unreachable within %d battery, even via a charger", k.ID, k.Pos, starter)
			}
		}
	})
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

// TestShippedProceduralConfigGeneratesValidChunks runs each map's own
// procedural block for 200 chunks (200 tiers' worth): every generated district
// must keep the city valid, reachable and free of stranded entities.
func TestShippedProceduralConfigGeneratesValidChunks(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 55)
		if err := w.ApplyAllTiersForTest(); err != nil {
			t.Fatal(err)
		}
		width, height := w.City.Width, w.City.Height
		for k := range 200 {
			effects, err := generateProceduralChunk(w.City, cfg.Procedural, w.Seed, k, authoredTiers+k, width, height)
			if err != nil {
				t.Fatalf("chunk %d: %v", k, err)
			}
			if err := w.City.applyEffects(effects); err != nil {
				t.Fatalf("chunk %d: %v", k, err)
			}
		}
		if err := validateProceduralCity(w.City); err != nil {
			t.Fatal(err)
		}
	})
}

// TestCouncilPushesAStalledPlayerThroughTheLadder plays the clock with no
// player at all: once requirements are met (granted here), the council applies
// every authored tier on its own after its grace, charging the forced fee.
func TestCouncilPushesAStalledPlayerThroughTheLadder(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 0x5eed5eed)
		w.Mode = ModeRelaxed
		var last int64
		for i := 1; i < authoredTiers; i++ {
			last += cfg.Tiers[i].CouncilGraceTicks
		}
		limit := cfg.Tiers[authoredTiers-1].Requires.MinTick + last + 100
		for w.Tick < limit && len(w.TierLog) < authoredTiers {
			// Requirements are the player's job; the council clock is under test.
			w.Ledger.Deliveries = 1 << 20
			w.Ledger.Reputation = cfg.MaxReputation
			w.AdvanceNoPause()
		}
		if len(w.TierLog) < authoredTiers {
			t.Fatalf("council applied %d tiers by tick %d, want %d", len(w.TierLog), w.Tick, authoredTiers)
		}
		for i := 1; i < authoredTiers; i++ {
			entry := w.TierLog[i]
			if !entry.Forced {
				t.Errorf("tier %d applied without the council", i)
			}
			if min := cfg.Tiers[i].Requires.MinTick + cfg.Tiers[i].CouncilGraceTicks; entry.Tick < min {
				t.Errorf("tier %d applied at tick %d, before eligibility plus grace (%d)", i, entry.Tick, min)
			}
		}
		if w.City.HiddenCount() != 0 {
			t.Errorf("%d tiles remain unexplored: the ladder never opened the whole map", w.City.HiddenCount())
		}
	})
}

// TestHiddenEntitiesAreNotStranded pins a subtle guard fix.
//
// StrandedEntities originally counted every kitchen and customer that could not
// be reached, including ones inside a hidden district. That is wrong: an entity
// in undiscovered territory is not stranded, it is simply not yet in play. It
// runs on the frozen legacy fixture, which authors entities inside hidden
// districts; the shipped maps add theirs when a tier reveals them.
func TestHiddenEntitiesAreNotStranded(t *testing.T) {
	city, cfg := loadFixtureCity(t)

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
		t.Fatal("fixture has no entities in hidden districts; nothing to check")
	}

	// With the districts hidden, the city must still report nothing stranded.
	if stranded := city.StrandedEntities(); len(stranded) > 0 {
		t.Fatalf("entities in hidden districts reported as stranded: %v", stranded)
	}

	gate, ok := tierByIDFromConfig(cfg, "g02_harbour_gate")
	if !ok {
		t.Fatal("fixture has no Harbour Gate tier")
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

	// The guard must still catch a genuinely cut-off region. The harbour build
	// also places a charger inside the district, and a charger is a
	// reachability seed, so the cut-off case needs every seed dropped and the
	// harbour revealed unbridged.
	cut, _, err := CityFromFile(fixtureCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	cut.Chargers = nil
	cut.RevealRegion(cut.DistrictTiles(district))
	if stranded := cut.StrandedEntities(); len(stranded) == 0 {
		t.Fatal("a revealed district with no road in and no charger inside should strand its entities")
	}

	// And bridging first makes it safe, which is what the real build does.
	bridged, _, err := CityFromFile(fixtureCityPath(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range gate.Effects {
		if e.Type != EffectBuildBridge {
			continue
		}
		for _, tw := range e.Tiles {
			if err := bridged.SetTerrain(Position{tw.X, tw.Y}, RoadTile); err != nil {
				t.Fatal(err)
			}
		}
	}
	bridged.RevealRegion(bridged.DistrictTiles(district))
	if stranded := bridged.StrandedEntities(); len(stranded) > 0 {
		t.Fatalf("bridged and revealed harbour should be coherent, got %v", stranded)
	}
}
