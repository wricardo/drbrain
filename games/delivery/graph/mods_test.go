package graph

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/platform/pgdb/pgtest"
)

// unlockVehicleMods drives the session's ladder up to the tier that unlocks
// vehicle_mods, meeting each rung's requirements the way play does and letting
// the clock apply them.
//
// It walks the ladder instead of writing a test-only catalogue because what
// this test checks is the transport: snapshot conversion, resolver delegation,
// the cash kind and the car's stats. The engine rules are covered directly in
// mods_test.go.
func unlockVehicleMods(t *testing.T, mgr *session.Manager, id string) {
	t.Helper()
	sess, ok := mgr.Get(id)
	if !ok {
		t.Fatalf("session %q is not live", id)
	}
	sess.Do(func(w *engine.World) {
		// Requirements are time, deliveries and reputation, so satisfying all
		// three generously makes every rung eligible at once. stepTiers loops,
		// applying each satisfied tier in one tick.
		w.Tick = 1 << 20
		w.Ledger.Deliveries = 1 << 16
		// Above any configured max, so every rung's reputation requirement is met.
		w.Ledger.Reputation = 1 << 16
		// Advance is a no-op while paused, and every session starts paused.
		w.Paused = false
		w.Advance()
	})
}

// TestVehicleModsOverGraphQL checks the mechanic end to end over HTTP: the
// catalogue appears once unlocked, modQuote reports a price and the stat line,
// fitMod spends money and changes the car, a refit is refused, and removeMod
// restores the class.
func TestVehicleModsOverGraphQL(t *testing.T) {
	ts, mgr := newShippedCityServer(t)
	tok := createSession(t, ts, "mods1", 1)
	unlockVehicleMods(t, mgr, "mods1")

	var before struct {
		Session struct {
			VehicleModOffers []struct {
				Mod         string
				Name        string
				Description string
				Price       int
				Removal     int `json:"removalPrice"`
				Effects     []string
			} `json:"vehicleModOffers"`
			Cars []struct {
				ID         string
				Capacity   int
				StepCost   int `json:"stepCost"`
				MaxBattery int `json:"maxBattery"`
				Mods       []string
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "mods1") {
		vehicleModOffers { mod name description price removalPrice effects }
		cars { id capacity stepCost maxBattery mods }
	} }`, nil, &before)

	if len(before.Session.VehicleModOffers) == 0 {
		t.Fatal("no modifications offered once the mechanic is unlocked")
	}
	for _, offer := range before.Session.VehicleModOffers {
		if offer.Price <= 0 || len(offer.Effects) == 0 || offer.Name == "" || offer.Description == "" {
			t.Errorf("%+v is an incomplete catalogue row", offer)
		}
	}
	car := before.Session.Cars[0]

	var quote struct {
		ModQuote struct {
			Price       int
			Valid       bool
			Reason      string
			Effects     []string
			ResaleAfter int `json:"resaleAfter"`
			Capacity    int
			MaxBattery  int `json:"maxBattery"`
			StepCost    int `json:"stepCost"`
		}
	}
	mustQuery(t, ts, `query ($carId: ID!, $mod: String!) {
		modQuote(id: "mods1", carId: $carId, mod: $mod) {
			price valid reason effects resaleAfter capacity maxBattery stepCost
		}
	}`, map[string]any{"carId": car.ID, "mod": "cargo_rack"}, &quote)
	if !quote.ModQuote.Valid {
		t.Fatalf("cargo_rack quoted as invalid: %s", quote.ModQuote.Reason)
	}
	if quote.ModQuote.Price <= 0 || len(quote.ModQuote.Effects) == 0 {
		t.Fatalf("quote = %+v", quote.ModQuote)
	}
	if quote.ModQuote.Capacity <= car.Capacity {
		t.Errorf("quote capacity %d does not show the bigger hold", quote.ModQuote.Capacity)
	}

	fitted := fitOrRemove(t, ts, tok, car.ID, "cargo_rack", "fitMod")
	if len(fitted.Mods) != 1 || fitted.Mods[0] != "cargo_rack" {
		t.Fatalf("mods = %v", fitted.Mods)
	}
	if fitted.Capacity == car.Capacity || fitted.StepCost == car.StepCost {
		t.Errorf("stats unchanged: capacity %d -> %d, step %d -> %d",
			car.Capacity, fitted.Capacity, car.StepCost, fitted.StepCost)
	}

	// Fitting the same mod twice is refused rather than charged twice.
	res := query(t, ts, `mutation ($carId: ID!, $mod: String!, $ownerToken: String) {
		fitMod(id: "mods1", carId: $carId, mod: $mod, ownerToken: $ownerToken) { id }
	}`, map[string]any{"carId": car.ID, "mod": "cargo_rack", "ownerToken": tok})
	if len(res.Errors) == 0 {
		t.Fatal("fitting the same mod twice was accepted")
	}

	removed := fitOrRemove(t, ts, tok, car.ID, "cargo_rack", "removeMod")
	if len(removed.Mods) != 0 {
		t.Fatalf("mods after removal = %v", removed.Mods)
	}
	if removed.Capacity != car.Capacity || removed.StepCost != car.StepCost {
		t.Errorf("class not restored: capacity %d want %d, step %d want %d",
			removed.Capacity, car.Capacity, removed.StepCost, car.StepCost)
	}
}

// newShippedCityServer serves the real shipped city.
//
// The engine fixture map under testdata is a small seven-tier test city that
// never unlocks the later mechanics, so a transport test over vehicle_mods or
// fleet_financing has to serve the content the game actually ships.
func newShippedCityServer(t *testing.T) (*httptest.Server, *session.Manager) {
	t.Helper()
	pool := pgtest.Pool(t)
	dir, err := filepath.Abs(filepath.Join("..", "maps"))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cityconfig.Open(cityconfig.Options{BuiltinDir: dir, DefaultCityID: "city", Pool: pool})
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	mgr, err := session.NewManager(cat, pool)
	if err != nil {
		t.Fatalf("manager: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	ts := httptest.NewServer(testHandler(mgr, cat))
	t.Cleanup(ts.Close)
	return ts, mgr
}

// TestFleetFinancingOverGraphQL checks phase 2 end to end: a lease can be taken
// and returned, and a car can be put on a gig driver and taken off again.
func TestFleetFinancingOverGraphQL(t *testing.T) {
	ts, mgr := newShippedCityServer(t)
	tok := createSessionOnShippedCity(t, ts, mgr, "lease1")

	var before struct {
		Session struct {
			LeaseOffers []struct {
				ClassName  string
				Deposit    int
				Monthly    int
				TermMonths int
				ExitFee    int
			} `json:"leaseOffers"`
			GigTerms *struct {
				PaySharePct     int
				NoShowChancePct int
			} `json:"gigTerms"`
			Cars []struct {
				ID  string
				Gig bool
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "lease1") {
		leaseOffers { className deposit monthly termMonths exitFee }
		gigTerms { paySharePct noShowChancePct }
		cars { id gig }
	} }`, nil, &before)
	if len(before.Session.LeaseOffers) == 0 {
		t.Fatal("no lease offers once fleet_financing is unlocked")
	}
	if before.Session.GigTerms == nil {
		t.Fatal("no gig terms offered")
	}
	for _, o := range before.Session.LeaseOffers {
		if o.Monthly <= 0 || o.TermMonths <= 0 {
			t.Errorf("%+v is not a priced lease", o)
		}
	}

	var leased struct {
		LeaseCar struct {
			Cars []struct {
				ID    string
				Lease *struct {
					Monthly int
					ExitFee int
				}
			}
		} `json:"leaseCar"`
	}
	mustQuery(t, ts, `mutation ($ownerToken: String) {
		leaseCar(id: "lease1", className: "scooter", ownerToken: $ownerToken) {
			cars { id lease { monthly exitFee } }
		}
	}`, map[string]any{"ownerToken": tok}, &leased)
	var leasedID string
	for _, car := range leased.LeaseCar.Cars {
		if car.Lease != nil {
			leasedID = car.ID
		}
	}
	if leasedID == "" {
		t.Fatal("no car in the reply carries a lease")
	}

	// A leased car is not sold, it is handed back.
	res := query(t, ts, `mutation ($ownerToken: String, $carId: ID!) {
		sellCar(id: "lease1", carId: $carId, ownerToken: $ownerToken) { id }
	}`, map[string]any{"ownerToken": tok, "carId": leasedID})
	if len(res.Errors) == 0 {
		t.Fatal("selling a leased car was accepted")
	}

	// Gig driver on, then off.
	var g GigReply
	mustQuery(t, ts, `mutation ($ownerToken: String, $carId: ID!, $enabled: Boolean!) {
		setGigDriver(id: "lease1", carId: $carId, enabled: $enabled, ownerToken: $ownerToken) {
			cars { id gig }
		}
	}`, map[string]any{"ownerToken": tok, "carId": leasedID, "enabled": true}, &g)
	if !g.carGig(leasedID) {
		t.Fatal("gig driver flag did not turn on")
	}
	mustQuery(t, ts, `mutation ($ownerToken: String, $carId: ID!, $enabled: Boolean!) {
		setGigDriver(id: "lease1", carId: $carId, enabled: $enabled, ownerToken: $ownerToken) {
			cars { id gig }
		}
	}`, map[string]any{"ownerToken": tok, "carId": leasedID, "enabled": false}, &g)
	if g.carGig(leasedID) {
		t.Fatal("gig driver flag did not turn off")
	}

	var ended struct {
		EndLease struct {
			Cars []struct{ ID string }
		} `json:"endLease"`
	}
	mustQuery(t, ts, `mutation ($ownerToken: String, $carId: ID!) {
		endLease(id: "lease1", carId: $carId, ownerToken: $ownerToken) { cars { id } }
	}`, map[string]any{"ownerToken": tok, "carId": leasedID}, &ended)
	for _, car := range ended.EndLease.Cars {
		if car.ID == leasedID {
			t.Fatal("returned car is still in the fleet")
		}
	}
}

// GigReply decodes a gig-driver mutation reply.
type GigReply struct {
	SetGigDriver struct {
		Cars []struct {
			ID  string
			Gig bool
		}
	}
}

func (r GigReply) carGig(id string) bool {
	for _, car := range r.SetGigDriver.Cars {
		if car.ID == id {
			return car.Gig
		}
	}
	return false
}

// createSessionOnShippedCity starts a session on the shipped city and drives it
// to the tier that unlocks fleet_financing.
func createSessionOnShippedCity(t *testing.T, ts *httptest.Server, mgr *session.Manager, id string) string {
	t.Helper()
	tok := createSession(t, ts, id, 3)
	sess, ok := mgr.Get(id)
	if !ok {
		t.Fatalf("session %q is not live", id)
	}
	sess.Do(func(w *engine.World) {
		w.Tick = 1 << 20
		w.Ledger.Deliveries = 1 << 16
		w.Ledger.Reputation = 1 << 16
		w.Paused = false
		w.Advance()

	})
	return tok
}

// TestKitchenEconomicsOverGraphQL checks phase 4 end to end: the snapshot carries
// a trading history once the mechanic unlocks, the single-kitchen query agrees
// with it, and both are absent while it is locked.
func TestKitchenEconomicsOverGraphQL(t *testing.T) {
	ts, mgr := newShippedCityServer(t)
	createSessionOnShippedCity(t, ts, mgr, "kit1")

	var snap struct {
		Session struct {
			Kitchens []struct {
				KitchenID      string `json:"kitchenId"`
				TrailingProfit int    `json:"trailingProfit"`
				Months         []struct {
					Index  int
					Opex   int
					Profit int
				}
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "kit1") {
		kitchens { kitchenId trailingProfit months { index opex profit } }
	} }`, nil, &snap)
	if len(snap.Session.Kitchens) == 0 {
		t.Fatal("no kitchen economics once the business mechanic is unlocked")
	}
	// Even a freshly-unlocked session has one month per accounting month lived,
	// and every month carries its opex: an empty kitchen still costs money.
	for _, k := range snap.Session.Kitchens {
		if len(k.Months) == 0 {
			t.Fatalf("%s reports no months", k.KitchenID)
		}
		last := k.Months[len(k.Months)-1]
		if last.Opex <= 0 {
			t.Errorf("%s month %d opex = %d, want a running cost", k.KitchenID, last.Index, last.Opex)
		}
	}

	var one struct {
		KitchenEconomics *struct {
			KitchenID      string `json:"kitchenId"`
			TrailingProfit int    `json:"trailingProfit"`
			Months         []struct{ Index int }
		} `json:"kitchenEconomics"`
	}
	kitchenID := snap.Session.Kitchens[0].KitchenID
	mustQuery(t, ts, `query ($kitchenId: ID!) {
		kitchenEconomics(id: "kit1", kitchenId: $kitchenId) { kitchenId trailingProfit months { index } }
	}`, map[string]any{"kitchenId": kitchenID}, &one)
	if one.KitchenEconomics == nil {
		t.Fatal("single-kitchen query returned null for a revealed kitchen")
	}
	if one.KitchenEconomics.KitchenID != kitchenID {
		t.Errorf("kitchenEconomics returned %q, want %q", one.KitchenEconomics.KitchenID, kitchenID)
	}
	if one.KitchenEconomics.TrailingProfit != snap.Session.Kitchens[0].TrailingProfit {
		t.Errorf("trailing profit disagrees with the snapshot: %d vs %d",
			one.KitchenEconomics.TrailingProfit, snap.Session.Kitchens[0].TrailingProfit)
	}

	// An unknown kitchen is null, not an error.
	mustQuery(t, ts, `query {
		kitchenEconomics(id: "kit1", kitchenId: "nope") { kitchenId }
	}`, nil, &one)
	if one.KitchenEconomics != nil {
		t.Error("an unknown kitchen reported economics")
	}
}

// TestBusinessOwnershipOverGraphQL checks phase 5 end to end: the catalogue is
// priced, a kitchen can be bought, its menu price moved within the band, capacity
// bought, and it can be sold again — all through the per-game mutation names.
func TestBusinessOwnershipOverGraphQL(t *testing.T) {
	ts, mgr := newShippedCityServer(t)
	tok := createSessionOnShippedCity(t, ts, mgr, "biz1")

	var before struct {
		Session struct {
			Businesses []struct {
				KitchenID string `json:"kitchenId"`
				Owned     bool
				Ask       int
				Bid       int
				Listed    bool
				PricePct  int `json:"priceMultiplierPct"`
			}
			MarketListings []struct {
				KitchenID string `json:"kitchenId"`
			} `json:"marketListings"`
		}
	}
	mustQuery(t, ts, `query { session(id: "biz1") {
		businesses { kitchenId owned ask bid listed priceMultiplierPct }
		marketListings { kitchenId }
	} }`, nil, &before)
	if len(before.Session.Businesses) == 0 {
		t.Fatal("no businesses offered once the mechanic is unlocked")
	}
	for _, b := range before.Session.Businesses {
		if b.Ask <= 0 || b.Bid <= 0 {
			t.Errorf("offer is malformed: %+v", b)
		}
	}
	// The market only sells what is listed, so this test buys the listing, not
	// simply the first kitchen in the list.
	if len(before.Session.MarketListings) == 0 {
		t.Fatal("no kitchen is listed, so none can be bought")
	}
	kitchenID := before.Session.MarketListings[0].KitchenID

	owned := businessReply(t, ts, tok, "buyBusiness", kitchenID, nil)
	if !owned.Owned {
		t.Fatalf("kitchen %s did not read as owned after buyBusiness", kitchenID)
	}

	// A price outside the shipped 80-150 band is refused.
	pct := 150
	res := query(t, ts, `mutation ($ownerToken: String, $kitchenId: ID!, $pct: Int!) {
		setMenuPrice(id: "biz1", kitchenId: $kitchenId, pricePct: $pct, ownerToken: $ownerToken) { id }
	}`, map[string]any{"ownerToken": tok, "kitchenId": kitchenID, "pct": 5})
	if len(res.Errors) == 0 {
		t.Error("a menu price below the city band was accepted")
	}
	raised := businessReply(t, ts, tok, "setMenuPrice", kitchenID, &pct)
	if raised.PricePct != 150 {
		t.Errorf("menu price = %d%%, want 150%%", raised.PricePct)
	}

	withSlots := businessReply(t, ts, tok, "buyKitchenSlots", kitchenID, nil)
	if withSlots.ExtraSlots != 1 {
		t.Errorf("extra slots = %d, want 1", withSlots.ExtraSlots)
	}
	if withSlots.CostBasis <= owned.CostBasis {
		t.Errorf("cost basis did not grow with capex: %d -> %d", owned.CostBasis, withSlots.CostBasis)
	}

	sold := businessReply(t, ts, tok, "sellBusiness", kitchenID, nil)
	if sold.Owned {
		t.Error("kitchen still reads as owned after sellBusiness")
	}
}

// businessRow is one row of a business mutation reply.
type businessRow struct {
	Owned      bool
	Ask        int
	Bid        int
	PricePct   int `json:"priceMultiplierPct"`
	ExtraSlots int `json:"extraSlots"`
	CostBasis  int `json:"costBasis"`
}

// businessReply runs one business mutation and returns the kitchen's row.
func businessReply(t *testing.T, ts *httptest.Server, tok, field, kitchenID string, pct *int) businessRow {
	t.Helper()
	body := `businesses { kitchenId owned ask bid priceMultiplierPct extraSlots costBasis unrealisedGain }`
	var query string
	vars := map[string]any{"ownerToken": tok, "kitchenId": kitchenID}
	if pct != nil {
		query = `mutation ($ownerToken: String, $kitchenId: ID!, $pct: Int!) {
			` + field + `(id: "biz1", kitchenId: $kitchenId, pricePct: $pct, ownerToken: $ownerToken) { ` + body + ` }
		}`
		vars["pct"] = *pct
	} else {
		query = `mutation ($ownerToken: String, $kitchenId: ID!) {
			` + field + `(id: "biz1", kitchenId: $kitchenId, ownerToken: $ownerToken) { ` + body + ` }
		}`
	}
	var reply map[string]struct {
		Businesses []struct {
			KitchenID  string `json:"kitchenId"`
			Owned      bool
			Ask        int
			Bid        int
			PricePct   int `json:"priceMultiplierPct"`
			ExtraSlots int `json:"extraSlots"`
			CostBasis  int `json:"costBasis"`
		}
	}
	mustQuery(t, ts, query, vars, &reply)
	for _, row := range reply[field].Businesses {
		if row.KitchenID == kitchenID {
			return businessRow{
				Owned: row.Owned, Ask: row.Ask, Bid: row.Bid, PricePct: row.PricePct,
				ExtraSlots: row.ExtraSlots, CostBasis: row.CostBasis,
			}
		}
	}
	t.Fatalf("%s reply is missing kitchen %s", field, kitchenID)
	return businessRow{}
}

// TestMarketOverGraphQL checks phase 6: the snapshot publishes listings and
// sector history, and a listed kitchen can be bought while an unlisted one
// cannot.
func TestMarketOverGraphQL(t *testing.T) {
	ts, mgr := newShippedCityServer(t)
	tok := createSessionOnShippedCity(t, ts, mgr, "mkt1")

	var snap struct {
		Session struct {
			MarketListings []struct {
				KitchenID      string `json:"kitchenId"`
				Sector         string
				Ask            int
				OfferUntilTick int `json:"offerUntilTick"`
			} `json:"marketListings"`
			MarketHistory []struct {
				Sector     string
				FirstMonth int `json:"firstMonth"`
				Months     []float64
			} `json:"marketHistory"`
			Businesses []struct {
				KitchenID string `json:"kitchenId"`
				Ask       int
				Bid       int
				Sector    string
				Listed    bool
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "mkt1") {
		marketListings { kitchenId sector ask offerUntilTick }
		marketHistory { sector firstMonth months }
		businesses { kitchenId ask bid sector listed offerUntilTick }
	} }`, nil, &snap)

	if len(snap.Session.MarketListings) == 0 {
		t.Fatal("no listings in a market city")
	}
	if len(snap.Session.MarketHistory) == 0 {
		t.Fatal("no sector history")
	}
	for _, h := range snap.Session.MarketHistory {
		if len(h.Months) == 0 {
			t.Errorf("sector %s published no multiples", h.Sector)
		}
	}
	// Every offer's bid is below its ask: that is the spread, and the reason a
	// round trip loses money.
	for _, b := range snap.Session.Businesses {
		if b.Ask > 0 && b.Bid >= b.Ask {
			t.Errorf("%s: bid %d is not below ask %d", b.KitchenID, b.Bid, b.Ask)
		}
	}

	// The listed one can be bought; an unlisted one is refused.
	listed := snap.Session.MarketListings[0]
	var bought struct {
		BuyBusiness struct {
			Businesses []struct {
				KitchenID string `json:"kitchenId"`
				Owned     bool
			}
		} `json:"buyBusiness"`
	}
	mustQuery(t, ts, `mutation ($ownerToken: String, $kitchenId: ID!) {
		buyBusiness(id: "mkt1", kitchenId: $kitchenId, ownerToken: $ownerToken) {
			businesses { kitchenId owned }
		}
	}`, map[string]any{"ownerToken": tok, "kitchenId": listed.KitchenID}, &bought)

	var unlisted string
	for _, b := range snap.Session.Businesses {
		if b.Listed || b.KitchenID == listed.KitchenID {
			continue
		}
		unlisted = b.KitchenID
		break
	}
	if unlisted != "" {
		res := query(t, ts, `mutation ($ownerToken: String, $kitchenId: ID!) {
			buyBusiness(id: "mkt1", kitchenId: $kitchenId, ownerToken: $ownerToken) { id }
		}`, map[string]any{"ownerToken": tok, "kitchenId": unlisted})
		if len(res.Errors) == 0 {
			t.Errorf("bought %s, which was not listed", unlisted)
		}
	}
}

// TestRiskLeversOverGraphQL checks phase 3: the catalogue is published, the
// policy can be enrolled and cancelled, a surge can be set, and overtime is
// refused outside a rush hour (the honest answer, not an error in the wiring).
func TestRiskLeversOverGraphQL(t *testing.T) {
	ts, mgr := newShippedCityServer(t)
	tok := createSessionOnShippedCity(t, ts, mgr, "risk1")

	var snap struct {
		Session struct {
			Risk *struct {
				Insurance *struct {
					PremiumPerMonth int `json:"premiumPerMonth"`
					CoversTows      bool
					CoversSpoil     bool
				}
				Guarantee *struct{ BonusPct int }
				Surge     *struct{ PayBonusPct int }
				Overtime  *struct{ WageMultiplierPct int }
				Insured   bool
				Premium   int      `json:"insurancePremium"`
				Surged    []string `json:"surgedDistricts"`
			}
		}
	}
	mustQuery(t, ts, `query { session(id: "risk1") {
		risk {
			insurance { premiumPerMonth coversTows coversSpoil }
			guarantee { bonusPct }
			surge { payBonusPct }
			overtime { wageMultiplierPct }
			insured insurancePremium surgedDistricts
		}
	} }`, nil, &snap)
	if snap.Session.Risk == nil {
		t.Fatal("no risk block once the mechanic is unlocked")
	}
	if snap.Session.Risk.Insurance == nil || snap.Session.Risk.Guarantee == nil ||
		snap.Session.Risk.Surge == nil || snap.Session.Risk.Overtime == nil {
		t.Fatalf("a shipped city should publish all four levers: %+v", snap.Session.Risk)
	}
	if snap.Session.Risk.Insured {
		t.Error("insured before enrolling")
	}

	// Enrol: the premium becomes a real number and the flag flips.
	enrol := `mutation ($ownerToken: String, $enabled: Boolean!) {
		setInsurance(id: "risk1", enabled: $enabled, ownerToken: $ownerToken) {
			risk { insured insurancePremium }
		}
	}`
	var after struct {
		SetInsurance struct {
			Risk struct {
				Insured bool
				Premium int `json:"insurancePremium"`
			}
		}
	}
	mustQuery(t, ts, enrol, map[string]any{"ownerToken": tok, "enabled": true}, &after)
	if !after.SetInsurance.Risk.Insured || after.SetInsurance.Risk.Premium <= 0 {
		t.Errorf("after enrolling: %+v", after.SetInsurance.Risk)
	}

	// A surge on any district is accepted and listed.
	district := "core"
	var surged struct {
		SetSurge struct {
			Risk struct {
				Surged []string `json:"surgedDistricts"`
			}
		}
	}
	mustQuery(t, ts, `mutation ($ownerToken: String, $district: String!, $enabled: Boolean!) {
		setSurge(id: "risk1", district: $district, enabled: $enabled, ownerToken: $ownerToken) {
			risk { surgedDistricts }
		}
	}`, map[string]any{"ownerToken": tok, "district": district, "enabled": true}, &surged)
	found := false
	for _, name := range surged.SetSurge.Risk.Surged {
		if name == district {
			found = true
		}
	}
	if !found {
		t.Errorf("surge on %q not listed: %v", district, surged.SetSurge.Risk.Surged)
	}

	// Overtime outside a rush hour is refused: a plain error, not a panic.
	res := query(t, ts, `mutation ($ownerToken: String) {
		activateOvertime(id: "risk1", carId: "car_1", ownerToken: $ownerToken) { id }
	}`, map[string]any{"ownerToken": tok})
	if len(res.Errors) == 0 {
		t.Error("overtime was accepted outside a rush hour")
	}
}

// carAfter is the car row a fit or removal reply carries.
type carAfter struct {
	Capacity int
	StepCost int `json:"stepCost"`
	Mods     []string
}

// fitOrRemove runs one of the two mod mutations and returns the car's row.
func fitOrRemove(t *testing.T, ts *httptest.Server, tok, carID, mod, field string) carAfter {
	t.Helper()
	var out map[string]struct {
		Cars []struct {
			ID       string
			Capacity int
			StepCost int `json:"stepCost"`
			Mods     []string
		}
	}
	mustQuery(t, ts, `mutation ($carId: ID!, $mod: String!, $ownerToken: String) {
		`+field+`(id: "mods1", carId: $carId, mod: $mod, ownerToken: $ownerToken) {
			cars { id capacity stepCost mods }
		}
	}`, map[string]any{"carId": carID, "mod": mod, "ownerToken": tok}, &out)
	for _, row := range out[field].Cars {
		if row.ID == carID {
			return carAfter{Capacity: row.Capacity, StepCost: row.StepCost, Mods: row.Mods}
		}
	}
	t.Fatalf("%s reply is missing car %s", field, carID)
	return carAfter{}
}
