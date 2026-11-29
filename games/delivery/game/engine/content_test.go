package engine

import (
	"path/filepath"
	"strings"
	"testing"
)

// shippedMaps are the builtin cities. Every content rule below holds for all of
// them: São Paulo may unlock mechanics in a different order than the default
// city, but it must still deliver the whole game by tier 10.
var shippedMaps = []string{"city", "saopaulo", "saopaulo2", "sandbox"}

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
		if t0 := cfg.Tiers[0]; t0.Requires != (TierRequires{}) {
			t.Errorf("tier 0 = %+v, want no requirements", t0)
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
			if g.Requires.MinTick < prev.Requires.MinTick ||
				g.Requires.MinDeliveries < prev.Requires.MinDeliveries || g.Requires.MinReputation < prev.Requires.MinReputation {
				t.Errorf("tier %q is easier than %q: tick, deliveries and reputation must not decrease", g.ID, prev.ID)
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

// TestShippedMapsSellVehicleMods checks the content the mechanic needs: every
// shipped city prices a catalogue, unlocks the mechanic by tier 10, and every
// mod trades something away.
//
// The drawback check is the design rule, not decoration: a mod with a benefit
// and no cost would be a free upgrade and remove the decision it exists to
// create, so a new mod that only helps fails here.
func TestShippedMapsSellVehicleMods(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		if cfg.VehicleMods == nil || len(cfg.VehicleMods.Mods) == 0 {
			t.Fatal("city prices no vehicle modifications")
		}
		if !unlockedByTier(cfg, authoredTiers-1)[MechVehicleMods] {
			t.Error("vehicle_mods is not unlocked by tier 10")
		}
		for id, mod := range cfg.VehicleMods.Mods {
			effects := mod.Effects
			benefit := effects.CapacityPct > 0 || effects.MaxBatteryPct > 0 ||
				effects.ChargeRatePct > 0 || effects.NoGroundSurcharge || effects.MixedCold ||
				(effects.LaneAccess != nil && *effects.LaneAccess) ||
				len(effects.RestrictedTerrainRemove) > 0
			drawback := effects.CapacityPct < 0 || effects.MaxBatteryPct < 0 ||
				effects.StepCostDelta > 0 || effects.WagePct > 0 || effects.MaintenancePct > 0 ||
				effects.AgingStepsPct < 0 || effects.ChargePricePct > 0 ||
				(effects.LaneAccess != nil && !*effects.LaneAccess) ||
				len(effects.RestrictedTerrainAdd) > 0
			if !benefit {
				t.Errorf("%s has no benefit", id)
			}
			if !drawback {
				t.Errorf("%s has no drawback, so it is a free upgrade", id)
			}
			if mod.Price <= 0 {
				t.Errorf("%s costs nothing", id)
			}
			for _, class := range mod.Classes {
				if _, ok := cfg.CarClasses[class]; !ok {
					t.Errorf("%s names unknown class %q", id, class)
				}
			}
		}
	})
}

// TestShippedMapsOfferFleetFinancing checks the content the financing mechanic
// needs: every shipped city prices leasing and gig drivers, unlocks it by tier
// 10, and neither half is a free lunch.
func TestShippedMapsOfferFleetFinancing(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		if cfg.FleetFinancing == nil && cfg.GigDriver == nil {
			t.Fatal("city prices neither a lease nor a gig driver")
		}
		if !unlockedByTier(cfg, authoredTiers-1)[MechFleetFinancing] {
			t.Error("fleet_financing is not unlocked by tier 10")
		}
		if lease := cfg.FleetFinancing; lease != nil {
			// Leasing must cost at least the class price over its term, or it
			// would simply be a cheaper way to buy the same vehicle.
			if lease.DepositShare+lease.MonthlyShare*lease.TermMonths < 100 {
				t.Errorf("lease costs less than buying over its term: %+v", *lease)
			}
			if lease.ExitFeeShare <= 0 {
				t.Errorf("lease has no exit fee, so a month can be dodged for free: %+v", *lease)
			}
		}
		if gig := cfg.GigDriver; gig != nil {
			if gig.PaySharePct == 0 && gig.NoShowChancePct == 0 {
				t.Errorf("gig driver is strictly better than a salaried one: %+v", *gig)
			}
		}
	})
}

// TestShippedMapsPriceKitchens checks the content kitchen economics needs: every
// shipped city prices every item it declares, and unlocks the mechanic by tier
// 10. A missing item price would make a kitchen's revenue silently zero.
func TestShippedMapsPriceKitchens(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		if cfg.KitchenEconomics == nil {
			t.Fatal("city prices no kitchen economics")
		}
		if !unlockedByTier(cfg, authoredTiers-1)[MechBusiness] {
			t.Error("business is not unlocked by tier 10")
		}
		for item := range cfg.Items {
			if cfg.KitchenEconomics.ItemPrice[item] <= 0 {
				t.Errorf("item %q has no price", item)
			}
		}
		if cfg.KitchenEconomics.FoodCostPct <= 0 {
			t.Error("food costs nothing, so a kitchen can never lose money on food")
		}
		if cfg.KitchenEconomics.OpexPerMonth <= 0 {
			t.Error("a kitchen has no running cost, so it can never be a bad business")
		}
	})
}

// TestShippedMapsSellBusinesses checks the ownership content: every shipped city
// prices businesses, and the menu lever has both sides, so buying a kitchen is a
// decision rather than a free upgrade.
func TestShippedMapsSellBusinesses(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		if cfg.Business == nil {
			t.Fatal("city sells no businesses")
		}
		b := cfg.Business
		if b.ProfitMultiplePct <= 0 || b.MinPrice <= 0 {
			t.Errorf("a kitchen has no valuation: %+v", *b)
		}
		// A price band that cannot go up, or a rise that costs nothing, would
		// make the menu lever one-sided.
		if b.MaxPricePct <= 100 {
			t.Errorf("the menu price cannot go above base: max_price_pct %d", b.MaxPricePct)
		}
		if b.PricePenaltyPerPct <= 0 {
			t.Errorf("a higher price costs nothing: price_penalty_per_pct %g", b.PricePenaltyPerPct)
		}
		if b.MinPricePct >= 100 {
			t.Errorf("the menu price cannot go below base: min_price_pct %d", b.MinPricePct)
		}
		if cfg.KitchenEconomics == nil {
			t.Error("businesses are sold without kitchen economics, so nothing to value")
		}
	})
}

// TestShippedMapsRunAMarket checks the market content: every shipped city runs
// cycles, prices a spread so a round trip loses money, and lists something.
func TestShippedMapsRunAMarket(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		if cfg.Market == nil {
			t.Fatal("city runs no market, so a kitchen has one price for the whole run")
		}
		m := cfg.Market
		if m.CycleMonths <= 0 || m.AmplitudePct <= 0 {
			t.Errorf("the multiple never moves: %+v", *m)
		}
		if m.SpreadPct <= 0 {
			t.Errorf("no spread, so buying and selling in one month is free: %+v", *m)
		}
		if m.ListingsPerMonth <= 0 {
			t.Errorf("nothing is ever listed, so nothing can be bought: %+v", *m)
		}
		// Listings draw from REVEALED kitchens, and tier 0 reveals one, so the
		// count has to stay within what the opening map can supply.
		revealed := 0
		for _, k := range city.Kitchens {
			if !city.IsHidden(k.Pos) {
				revealed++
			}
		}
		if revealed < m.ListingsPerMonth {
			t.Errorf("%d revealed kitchens cannot supply %d listings", revealed, m.ListingsPerMonth)
		}
		if cfg.Business == nil {
			t.Error("a market without a business block has nothing to price")
		}
	})
}

// TestShippedMapsSellRiskLevers checks the lever content: every shipped city
// prices all four, and none is a free upgrade.
func TestShippedMapsSellRiskLevers(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, _ *City, cfg *CityConfig) {
		if cfg.Risk == nil {
			t.Fatal("city sells no risk levers")
		}
		r := cfg.Risk
		if r.Insurance == nil || r.Guarantee == nil || r.Surge == nil || r.Overtime == nil {
			t.Fatalf("a shipped city should price all four levers: %+v", *r)
		}
		if r.Insurance.PremiumPerMonth <= 0 || (!r.Insurance.CoversTows && !r.Insurance.CoversSpoil) {
			t.Errorf("insurance is a free donation: %+v", *r.Insurance)
		}
		if r.Guarantee.FineMultiplierPct <= 100 || r.Guarantee.SatisfactionPenaltyPct <= 100 {
			t.Errorf("a guarantee with no downside: %+v", *r.Guarantee)
		}
		if r.Surge.CooldownPct <= 100 || r.Surge.SatisfactionDriftPct <= 0 {
			t.Errorf("surge with no cost: %+v", *r.Surge)
		}
		if r.Overtime.WageMultiplierPct <= 100 {
			t.Errorf("overtime is cheaper than the day: %+v", *r.Overtime)
		}
		if !unlockedByTier(cfg, authoredTiers-1)[MechRisk] {
			t.Error("risk is not unlocked by tier 10")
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
		// (The sandbox city is the exception it always has been: it opens the
		// route planner and vehicle mods at tier 0 so they can be tried at once,
		// which the epic-arc test below does not apply to it.)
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
		{MechDecline, MechSatisfaction, MechDistrictRep, MechRoutePlanner, MechFleetFinancing},
		{MechExpress, MechVehicleMods},
		{MechKitchenPrep},
		{MechBulk, MechVehicleAccess},
		{MechCalendar, MechRisk},
		{MechContracts, MechBusiness},
		{MechInfrastructure, MechTransfer},
		{MechDisruptions},
		{MechColdChain, MechScheduled, MechBatch, MechVIP, MechProcedural},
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
			MechProcedural:     cfg.Procedural != nil && cfg.Ascension != nil && len(cfg.Ascension.Pool) > 0,
			MechInfrastructure: cfg.Infrastructure != nil && cfg.Infrastructure.Enabled,
			MechContracts:      cfg.Contracts != nil,
			MechDisruptions:    cfg.Disruptions != nil,
			MechVehicleMods:    cfg.VehicleMods != nil && len(cfg.VehicleMods.Mods) > 0,
			// Financing needs at least one of its two halves to be priced.
			MechFleetFinancing: cfg.FleetFinancing != nil || cfg.GigDriver != nil,
			MechBusiness:       cfg.KitchenEconomics != nil,
			MechRisk:           cfg.Risk != nil,
			// Ownership pricing is optional; the mechanic only needs economics.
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
// requirements and the tier applies itself, unlocking what it says.
func TestEveryTierIsReachable(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)
		for i := 1; i < len(cfg.Tiers); i++ {
			req := cfg.Tiers[i].Requires
			w.Tick = req.MinTick
			w.Ledger.Deliveries = req.MinDeliveries
			w.Ledger.Reputation = max(w.Ledger.Reputation, req.MinReputation)
			if ok, unmet := w.Eligible(i); !ok {
				t.Fatalf("tier %d (%s) not eligible with its own requirements met: %v", i, cfg.Tiers[i].ID, unmet)
			}
			if err := w.ApplyNextTierForTest(); err != nil {
				t.Fatalf("apply tier %d (%s): %v", i, cfg.Tiers[i].ID, err)
			}
			if got := w.Tier(); got != i {
				t.Fatalf("tier = %d after applying tier %d", got, i)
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
		if err := w.ApplyNextTierForTest(); err != nil {
			t.Fatalf("first procedural tier: %v", err)
		}
		if w.Tier() != authoredTiers {
			t.Fatalf("tier = %d after the first procedural tier, want %d", w.Tier(), authoredTiers)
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

// TestClockAloneWalksTheWholeLadder plays the clock with no player input at
// all beyond the requirements: each tier applies itself the tick its min_tick
// is reached, so the map opens completely without anything being bought.
func TestClockAloneWalksTheWholeLadder(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 0x5eed5eed)
		w.Mode = ModeRelaxed
		limit := cfg.Tiers[authoredTiers-1].Requires.MinTick + 100
		for w.Tick < limit && len(w.TierLog) < authoredTiers {
			// Requirements are the player's job; the clock is under test.
			w.Ledger.Deliveries = 1 << 20
			w.Ledger.Reputation = cfg.MaxReputation
			w.AdvanceNoPause()
		}
		if len(w.TierLog) < authoredTiers {
			t.Fatalf("only %d tiers applied by tick %d, want %d", len(w.TierLog), w.Tick, authoredTiers)
		}
		for i := 1; i < authoredTiers; i++ {
			entry := w.TierLog[i]
			if min := cfg.Tiers[i].Requires.MinTick; entry.Tick < min {
				t.Errorf("tier %d applied at tick %d, before its min_tick %d", i, entry.Tick, min)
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
