package graph

import (
	"context"
	"sort"
	"strings"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
	"github.com/wricardo/drbrain/platform/mapstore"
)

// Conversion between the domain view structs (game/session) and the GraphQL
// model types generated from schema.graphqls.
//
// Why an explicit layer instead of binding the domain structs directly in
// gqlgen.yml: the domain types were shaped by the old JSON tags, so names
// differ (Class vs className) and some shapes differ (map[string]int vs a list
// of ItemCount, plain string vs enum). Both are compiler-checked here, so a
// renamed domain field is a build error rather than a silently missing GraphQL
// field. There is no reflection and no struct tags involved.

// Note on tick narrowing: the domain keeps ticks as int64, while GraphQL's Int
// is 32-bit by spec. The int(...) conversions below are therefore the correct
// mapping, not an oversight. A session would need ~2 billion ticks to overflow,
// which at 300ms/tick is over 19 years of continuous play.
//
// Snapshot.seq is narrowed the same way for the same reason: it counts state
// changes, not ticks, and two billion of them is far past any real session.

// snapshotFrom converts a full session snapshot.
//
// Every kitchen a disruption or contract names is looked up in the same shared
// index the orders use, so a strike overlay or an exclusive-kitchen offer can be
// drawn and labelled from one object instead of a bare id.
func disruptionFrom(d engine.Disruption, kitchens map[string]*model.PointView) *model.Disruption {
	tiles := make([]*model.Position, 0, len(d.Tiles))
	for _, p := range d.Tiles {
		tiles = append(tiles, &model.Position{X: p.X, Y: p.Y})
	}
	return &model.Disruption{
		ID: d.ID, Kind: string(d.Kind), AnnounceTick: int(d.AnnounceTick),
		StartTick: int(d.StartTick), EndTick: int(d.EndTick), Tiles: tiles,
		District: d.District, KitchenID: d.KitchenID,
		Kitchen: kitchenAt(kitchens, d.KitchenID),
	}
}

// contractOfferFrom converts one offer from the contract market.
func contractOfferFrom(c engine.ContractOffer, kitchens map[string]*model.PointView) *model.ContractOffer {
	return &model.ContractOffer{
		ID: c.ID, Kind: string(c.Kind), Month: c.Month,
		StartTick: int(c.StartTick), EndTick: int(c.EndTick),
		OfferUntilTick: int(c.OfferUntilTick), District: c.District,
		KitchenID: c.KitchenID, Kitchen: kitchenAt(kitchens, c.KitchenID),
		Target: c.Target, MinOnTimeRate: c.MinOnTimeRate,
		Bonus: c.Bonus, Penalty: c.Penalty, PenaltyEach: c.PenaltyEach,
	}
}

// contractFrom converts one accepted or settled contract.
func contractFrom(c engine.Contract, kitchens map[string]*model.PointView) *model.Contract {
	return &model.Contract{
		ID: c.ID, Kind: string(c.Kind), Month: c.Month,
		StartTick: int(c.StartTick), EndTick: int(c.EndTick),
		OfferUntilTick: int(c.OfferUntilTick), District: c.District,
		KitchenID: c.KitchenID, Kitchen: kitchenAt(kitchens, c.KitchenID),
		Target: c.Target, MinOnTimeRate: c.MinOnTimeRate,
		Bonus: c.Bonus, Penalty: c.Penalty, PenaltyEach: c.PenaltyEach,
		AcceptedTick: int(c.AcceptedTick), Delivered: c.Delivered,
		OnTime: c.OnTime, Outcomes: c.Outcomes, Failures: c.Failures,
		Settled: c.Settled, Succeeded: c.Succeeded, SettledTick: int(c.SettledTick),
	}
}

// kitchenAt returns the shared site for a kitchen id, or nil when the id names
// no kitchen in the snapshot — which is exactly the "does not target a kitchen"
// case a disruption and a contract both need to express as null.
func kitchenAt(kitchens map[string]*model.PointView, id string) *model.PointView {
	if id == "" {
		return nil
	}
	return kitchens[id]
}

func snapshotFrom(s session.Snapshot) *model.Snapshot {
	out := &model.Snapshot{
		ID:                  s.ID,
		CreatedAt:           s.CreatedAt,
		DisplayName:         s.DisplayName,
		Seed:                s.Seed,
		StartingMoney:       s.StartingMoney,
		Tick:                int(s.Tick),
		Seq:                 int(s.Seq),
		Speed:               s.Speed,
		Paused:              s.Paused,
		TickMs:              s.TickMS,
		DurationSeconds:     s.DurationSeconds,
		Mode:                modeFrom(s.Mode),
		RunOver:             s.RunOver,
		EndReason:           endReasonFrom(s),
		EndTick:             endTickFrom(s),
		Score:               s.Score,
		FinalScore:          s.FinalScore,
		CreditLimit:         s.CreditLimit,
		InterestDueEstimate: s.InterestDueEstimate,
		BankruptcyRisk:      s.BankruptcyRisk,
		Licenses:            make([]model.License, 0, len(s.Licenses)),
		LicenseOffers:       licenseOffersFrom(s.LicenseOffers),
		VehicleModOffers:    vehicleModOffersFrom(s.VehicleModOffers),
		LeaseOffers:         leaseOffersFrom(s.LeaseOffers),
		GigTerms:            gigTermsFrom(s.GigTerms),
		Kitchens:            kitchensFrom(s.Kitchens),
		Businesses:          businessesFrom(s.Businesses),
		MarketListings:      marketListingsFrom(s.MarketListings),
		MarketHistory:       marketHistoryFrom(s.MarketHistory),
		Risk:                riskFrom(s.Risk),
		OpenOrders:          make([]*model.OrderView, 0, len(s.Orders)),
		EventCapacity:       s.EventCapacity,
		City:                cityFrom(s.City),
		Customers:           pointsFrom(s.Customers),
		Districts:           make([]*model.DistrictView, 0, len(s.Districts)),
		Cars:                make([]*model.CarView, 0, len(s.Cars)),
		Orders:              make([]*model.OrderView, 0, len(s.Orders)),
		Batches:             batchesFrom(s.Batches),
		Modifiers:           modifiersFrom(s.Modifiers),
		Ledger:              ledgerFromWithStatement(s.Ledger),
		CarClasses:          make([]*model.CarClassView, 0, len(s.CarClasses)),
		Tier:                s.Tier,
		Pressure:            s.Pressure,
		Tiers:               make([]*model.TierView, 0, len(s.Tiers)),
		Events:              make([]*model.EventView, 0, len(s.Events)),
	}
	for _, license := range s.Licenses {
		out.Licenses = append(out.Licenses, model.License(strings.ToUpper(license)))
	}
	for _, d := range s.Districts {
		out.Districts = append(out.Districts, &model.DistrictView{
			Name: d.Name, Rate: d.Rate, Outcomes: d.Outcomes,
			PayMultiplier: d.PayMultiplier, Customers: nonNil(d.Customers),
		})
	}
	if c := s.Calendar; c != nil {
		out.Calendar = &model.CalendarView{
			Day: c.Day, TimeOfDay: c.TimeOfDay, Multiplier: c.Multiplier,
			IsPeak: c.IsPeak, NextPeakTick: int(c.NextPeakTick), Curve: c.Curve,
		}
	}
	if e := s.Economy; e != nil {
		out.Economy = &model.EconomyView{
			DailyCostEstimate: e.DailyCostEstimate, MonthlyCostEstimate: e.MonthlyCostEstimate,
			WagePerDay: e.WagePerDay, MaintenancePerDay: e.MaintenancePerDay,
			RentPerMonth: e.RentPerMonth, AutomationPerDay: e.AutomationPerDay, DaysPerMonth: e.DaysPerMonth,
			RunwayMonths: e.RunwayMonths, NextBillingTick: int(e.NextBillingTick),
			CarCosts: make([]*model.CarCostView, 0, len(e.CarCosts)),
		}
		for _, c := range e.CarCosts {
			out.Economy.CarCosts = append(out.Economy.CarCosts, &model.CarCostView{
				CarID: c.CarID, Name: c.Name, WagePerDay: c.WagePerDay, MaintenancePerDay: c.MaintenancePerDay,
				Odometer: c.Odometer, SaleValue: c.SaleValue,
			})
		}
	}
	for _, c := range s.Cars {
		out.Cars = append(out.Cars, carFrom(c))
	}
	customers := customerSites(s)
	kitchens := kitchenSites(s)
	// cars/id and byID link the three passes: orders need the fleet to bind
	// `car`, and each car's `cargoOrders` needs the order rows, so the fleet is
	// converted first and the cargo list is filled after the orders exist.
	cars := make(map[string]*model.CarView, len(out.Cars))
	for _, c := range out.Cars {
		cars[c.ID] = c
	}
	byID := make(map[string]*model.OrderView, len(s.Orders))
	for _, o := range s.Orders {
		view := bindCustomer(bindKitchen(orderFrom(o), o, kitchens), o, customers)
		if o.AssignedCar != "" {
			view.SetCar(cars[o.AssignedCar])
		}
		out.Orders = append(out.Orders, view)
		byID[o.ID] = view
		if !engine.OrderState(o.State).Terminal() {
			out.OpenOrders = append(out.OpenOrders, view)
		}
	}
	for _, c := range out.Cars {
		if len(c.Cargo) == 0 {
			continue
		}
		held := make([]*model.OrderView, 0, len(c.Cargo))
		for _, id := range c.Cargo {
			if o, ok := byID[id]; ok {
				held = append(held, o)
			}
		}
		c.SetCargoOrders(held)
	}
	for _, c := range s.CarClasses {
		out.CarClasses = append(out.CarClasses, &model.CarClassView{
			ClassName:  c.Class,
			Price:      c.Price,
			Capacity:   c.Capacity,
			MaxBattery: c.MaxBattery,
			StepCost:   c.StepCost,
			Unlocked:   c.Unlocked,
			Affordable: c.Affordable,
		})
	}
	for _, t := range s.Tiers {
		tv := &model.TierView{
			ID: t.ID, Index: t.Index, Title: t.Title, Description: t.Description,
			Applied: t.Applied, AppliedTick: int(t.AppliedTick),
			Eligible: t.Eligible,
			Unmet:    nonNil(t.Unmet), Unlocks: nonNil(t.Unlocks),
		}
		out.Tiers = append(out.Tiers, tv)
	}
	for _, e := range s.Events {
		out.Events = append(out.Events, eventFrom(e))
	}

	out.Infrastructure = &model.InfrastructureView{Prices: &model.InfrastructurePrices{}, Limits: &model.InfrastructureLimits{}, AllowedKinds: []model.BuildKind{}}
	for _, v := range s.Infrastructure {
		if v.Kind == engine.BuildRoad {
			out.Infrastructure.Enabled = v.Enabled
		}
		if v.Enabled && v.Unlocked {
			out.Infrastructure.AllowedKinds = append(out.Infrastructure.AllowedKinds, model.BuildKind(strings.ToUpper(string(v.Kind))))
		}
		switch v.Kind {
		case engine.BuildCharger:
			out.Infrastructure.Prices.Charger = v.Price
		case engine.BuildRoad:
			out.Infrastructure.Prices.RoadGround = v.Price
			out.Infrastructure.Prices.RoadDemolish = v.DemolishPrice
		case engine.BuildBridge:
			out.Infrastructure.Prices.Bridge = v.Price
		case engine.BuildDepot:
			out.Infrastructure.Prices.Depot = v.Price
		case engine.BuildChargingHub:
			out.Infrastructure.Prices.ChargingHub = v.Price
			out.Infrastructure.Limits.HubLevels = v.Limit
		}
	}
	out.Forecast = make([]*model.Disruption, 0, len(s.Forecast))
	out.ActiveDisruptions = make([]*model.Disruption, 0, len(s.ActiveDisruptions))
	for _, d := range s.Forecast {
		out.Forecast = append(out.Forecast, disruptionFrom(d, kitchens))
	}
	for _, d := range s.ActiveDisruptions {
		out.ActiveDisruptions = append(out.ActiveDisruptions, disruptionFrom(d, kitchens))
	}
	out.ContractOffers = make([]*model.ContractOffer, 0, len(s.ContractOffers))
	for _, c := range s.ContractOffers {
		out.ContractOffers = append(out.ContractOffers, contractOfferFrom(c, kitchens))
	}
	out.ActiveContracts = make([]*model.Contract, 0, len(s.ActiveContracts))
	for _, c := range s.ActiveContracts {
		out.ActiveContracts = append(out.ActiveContracts, contractFrom(c, kitchens))
	}
	out.ContractHistory = make([]*model.Contract, 0, len(s.ContractHistory))
	for _, c := range s.ContractHistory {
		out.ContractHistory = append(out.ContractHistory, contractFrom(c, kitchens))
	}
	out.Builds = make([]*model.Build, 0, len(s.Builds))
	for _, b := range s.Builds {
		out.Builds = append(out.Builds, &model.Build{Kind: model.BuildKind(strings.ToUpper(string(b.Kind))), X: b.Pos.X, Y: b.Pos.Y, Tick: int(b.Tick), ID: b.ID, Capacity: b.Capacity, Rate: b.Rate, PricePerTick: b.PricePerTick})
	}
	return out
}

// cityFrom converts terrain and entities. The session snapshot has no city
// ownership metadata, so its status is PUBLISHED, ownedByMe false, and both
// builtin/ownerless false; catalogue queries overwrite those fields.
func cityFrom(c session.CityView) *model.CityView {
	return &model.CityView{
		ID:          c.ID,
		Name:        c.Name,
		Width:       c.Width,
		Height:      c.Height,
		Status:      model.CityStatusPublished,
		OwnedByMe:   false,
		Builtin:     false,
		Ownerless:   false,
		Rows:        nonNil(c.Rows),
		HiddenTiles: c.Hidden,
		Kitchens:    pointsFrom(c.Kitchens),
		Customers:   pointsFrom(c.Customers),
		Depots:      pointsFrom(c.Depots),
		Chargers:    pointsFrom(c.Chargers),
		Charging: &model.ChargingView{
			DepotRate:           c.Charging.DepotRate,
			ChargerRate:         c.Charging.ChargerRate,
			ChargerPricePerTick: c.Charging.ChargerPricePerTick,
			DepotPricePerTick:   c.Charging.DepotPricePerTick,
		},
	}
}

// cityStatusFrom maps the catalogue lifecycle to the GraphQL enum. Unknown
// states cannot reach here (mapstore validates them), and PUBLISHED is the
// safe default for a builtin.
func cityStatusFrom(s mapstore.Status) model.CityStatus {
	if s == mapstore.StatusDraft {
		return model.CityStatusDraft
	}
	return model.CityStatusPublished
}

// cityInfoFrom converts one catalogue row for the cities list.
func cityInfoFrom(e cityconfig.Entry, viewerID string) *model.CityInfo {
	return &model.CityInfo{
		ID:        e.ID,
		Name:      e.Name,
		Width:     e.Config.Width,
		Height:    e.Config.Height,
		Status:    cityStatusFrom(e.Status),
		OwnedByMe: e.OwnerID != "" && e.OwnerID == viewerID,
		Builtin:   e.Builtin,
		Ownerless: !e.Builtin && e.OwnerID == "",
	}
}

// cityModelFrom builds the full static map for one catalogue row. A DRAFT is
// rendered through the structural builder so an unplayable work-in-progress is
// still authorable; PUBLISHED rows keep the full startup validation.
func cityModelFrom(e cityconfig.Entry, viewerID string) (*model.CityView, error) {
	var (
		city *engine.City
		err  error
	)
	if e.Status == mapstore.StatusDraft {
		city, err = engine.CityFromConfigStructural(e.Config)
	} else {
		city, err = engine.CityFromConfig(e.Config)
	}
	if err != nil {
		return nil, err
	}
	out := cityFrom(session.CityOnlyView(city))
	out.ID = e.ID
	out.Name = e.Name
	out.Status = cityStatusFrom(e.Status)
	out.OwnedByMe = e.OwnerID != "" && e.OwnerID == viewerID
	out.Builtin = e.Builtin
	out.Ownerless = !e.Builtin && e.OwnerID == ""
	return out, nil
}

// pointsFrom converts entity positions.
func pointsFrom(ps []session.PointView) []*model.PointView {
	out := make([]*model.PointView, 0, len(ps))
	for _, p := range ps {
		out = append(out, pointFrom(p))
	}
	return out
}

// pointFrom converts one named site.
func pointFrom(p session.PointView) *model.PointView {
	view := &model.PointView{
		ID: p.ID, Name: p.Name, X: p.X, Y: p.Y, ChargeSlots: p.ChargeSlots,
		Satisfaction: p.Satisfaction, Churned: p.Churned,
		QueueLength: p.QueueLength, Slots: p.Slots,
	}
	if p.ChurnedUntil != nil {
		until := int(*p.ChurnedUntil)
		view.ChurnedUntil = &until
	}
	view.SetDistrict(p.District)
	return view
}

// customerSites indexes the dropoff sites a snapshot carries: the revealed
// relationships first, then any live map marker missing from that list. Every
// order shares one PointView per customer, so a snapshot with a thousand orders
// on twenty sites converts twenty points, not a thousand name copies.
//
// An order whose site is in neither list (only possible in a hand-built
// snapshot) keeps its id and nothing else; the resolver still returns a
// non-null customer, which is what the schema promises.
func customerSites(s session.Snapshot) map[string]*model.PointView {
	sites := make(map[string]*model.PointView, len(s.Customers)+len(s.City.Customers))
	for _, p := range s.Customers {
		sites[p.ID] = pointFrom(p)
	}
	for _, p := range s.City.Customers {
		if _, ok := sites[p.ID]; !ok {
			sites[p.ID] = pointFrom(p)
		}
	}
	return sites
}

// kitchenSites indexes the pickup sites. Kitchens are fixed for a session, so
// the same index answers every order; a kitchen missing from it (again only
// reachable from a hand-built snapshot) still answers with its id.
func kitchenSites(s session.Snapshot) map[string]*model.PointView {
	sites := make(map[string]*model.PointView, len(s.City.Kitchens))
	for _, p := range s.City.Kitchens {
		sites[p.ID] = pointFrom(p)
	}
	return sites
}

// carFrom converts one vehicle, translating the engine's string states into
// the schema's enums. An unrecognised value falls back to the safe default
// rather than failing the whole query: a car with a state the schema does not
// know about should still be visible.
func carFrom(c session.CarView) *model.CarView {
	out := &model.CarView{
		ID:         c.ID,
		Name:       c.Name,
		ClassName:  c.Class,
		X:          c.X,
		Y:          c.Y,
		Battery:    c.Battery,
		MaxBattery: c.MaxBattery,
		BatteryPct: c.BatteryPct,
		Capacity:   c.Capacity,
		Load:       c.Load,
		FreeBoxes:  c.FreeBoxes,
		Cargo:      nonNil(c.Cargo),
		State:      carStateFrom(c.State),
		ChargeDue:  c.ChargeDue,
		Stops:      make([]*model.Point, len(c.Stops)),
		AutoRun:    c.AutoRun,

		PurchasePrice:    c.PurchasePrice,
		ResaleValue:      c.ResaleValue,
		StepCost:         c.StepCost,
		Mods:             nonNil(c.Mods),
		Gig:              c.Gig,
		GigNoShow:        c.GigNoShow,
		Overtime:         c.Overtime,
		Tows:             c.Tows,
		TowCooldownTicks: c.TowCooldownTicks,
	}
	if c.Lease != nil {
		out.Lease = &model.LeaseView{
			StartTick: int(c.Lease.StartTick), Monthly: c.Lease.Monthly,
			TermMonths: c.Lease.TermMonths, EndTick: int(c.Lease.EndTick),
			ExitFee: c.Lease.ExitFee,
		}
	}
	for i, p := range c.Stops {
		out.Stops[i] = &model.Point{X: p.X, Y: p.Y}
	}
	if c.Queued != "" {
		if d, ok := directionFrom(c.Queued); ok {
			out.QueuedMove = &d
		}
	}
	out.QueuedMoves = make([]model.Direction, 0, len(c.QueuedMoves))
	for _, q := range c.QueuedMoves {
		if d, ok := directionFrom(q); ok {
			out.QueuedMoves = append(out.QueuedMoves, d)
		}
	}
	if c.LastReject != "" {
		if rr, ok := rejectFrom(c.LastReject); ok {
			out.LastReject = &rr
		}
	}
	return out
}

// orderFrom converts one job. The dropoff site is bound by the caller through
// bindCustomer, because the site object is shared across orders.
func orderFrom(o session.OrderView) *model.OrderView {
	out := &model.OrderView{
		ID:            o.ID,
		Kind:          orderKindFrom(o.Kind),
		Item:          o.Item,
		ItemName:      o.ItemName,
		Quantity:      o.Quantity,
		KitchenID:     o.KitchenID,
		District:      o.District,
		PayMultiplier: o.PayMultiplier,
		State:         orderStateFrom(o.State),
		CreatedTick:   int(o.CreatedTick),
		ReadyTick:     int(o.ReadyTick),
		DeadlineTick:  int(o.DeadlineTick),
		BatchID:       optionalString(o.BatchID),
		DeclinedTick:  int(o.DeclinedTick),
		TicksLeft:     int(o.TicksLeft),
		Reward:        o.Reward,
		Paid:          o.Paid,
		Late:          o.Late,
	}
	if o.SpoilTick != nil {
		tick := int(*o.SpoilTick)
		out.SpoilTick = &tick
	}
	if o.AssignedCar != "" {
		car := o.AssignedCar
		out.AssignedCar = &car
	}
	return out
}

// bindCustomer attaches the order's dropoff site. A site the snapshot does not
// carry falls back to an id-only point, which keeps the non-null schema field
// answerable and still names the customer for a caller reading it as an id.
func bindCustomer(view *model.OrderView, o session.OrderView, sites map[string]*model.PointView) *model.OrderView {
	if site, ok := sites[o.CustomerID]; ok {
		view.SetCustomer(site)
		return view
	}
	view.SetCustomer(&model.PointView{ID: o.CustomerID})
	return view
}

// bindKitchen attaches the order's pickup site, with the same id-only fallback
// as bindCustomer.
func bindKitchen(view *model.OrderView, o session.OrderView, sites map[string]*model.PointView) *model.OrderView {
	if site, ok := sites[o.KitchenID]; ok {
		view.SetKitchen(site)
		return view
	}
	view.SetKitchen(&model.PointView{ID: o.KitchenID})
	return view
}

func orderKindFrom(kind string) model.OrderKind {
	if kind == "" {
		return model.OrderKindStandard
	}
	return model.OrderKind(strings.ToUpper(kind))
}

func engineLicense(license model.License) engine.License {
	return engine.License(strings.ToLower(string(license)))
}

// licenseOffersFrom converts each licence's authored terms to its GraphQL
// model. The enum is upper case in the schema and lower case in the engine.
func licenseOffersFrom(offers []session.LicenseOfferView) []*model.LicenseOffer {
	out := make([]*model.LicenseOffer, 0, len(offers))
	for _, o := range offers {
		view := &model.LicenseOffer{
			License: model.License(strings.ToUpper(o.License)),
			Price:   o.Price, PerDay: o.PerDay, Owned: o.Owned,
		}
		if o.Requires != "" {
			requires := model.License(strings.ToUpper(o.Requires))
			view.Requires = &requires
		}
		out = append(out, view)
	}
	return out
}

// vehicleModOffersFrom converts the priced modification catalogue.
func vehicleModOffersFrom(offers []engine.VehicleModInfo) []*model.VehicleModOffer {
	out := make([]*model.VehicleModOffer, 0, len(offers))
	for _, o := range offers {
		out = append(out, &model.VehicleModOffer{
			Mod: o.Mod, Name: o.Name, Description: o.Description,
			Price: o.Price, RemovalPrice: o.RemovalPrice,
			Classes:  nonNil(o.Classes),
			Excludes: nonNil(o.Excludes),
			Effects:  nonNil(o.Effects),
		})
	}
	return out
}

// leaseOffersFrom converts the priced lease catalogue.
func leaseOffersFrom(offers []engine.LeaseOffer) []*model.LeaseOffer {
	out := make([]*model.LeaseOffer, 0, len(offers))
	for _, o := range offers {
		out = append(out, &model.LeaseOffer{
			ClassName: o.ClassName, Deposit: o.Deposit, Monthly: o.Monthly,
			TermMonths: o.TermMonths, ExitFee: o.ExitFee,
			Unlocked: o.Unlocked, Affordable: o.Affordable,
		})
	}
	return out
}

// gigTermsFrom converts the gig contract; nil in, nil out.
func gigTermsFrom(t *engine.GigTerms) *model.GigTerms {
	if t == nil {
		return nil
	}
	return &model.GigTerms{PaySharePct: t.PaySharePct, NoShowChancePct: t.NoShowChancePct}
}

// kitchenEconomicsFrom converts one kitchen's derived trading history.
func kitchenEconomicsFrom(k engine.KitchenEconomics) *model.KitchenEconomics {
	return kitchensFrom([]engine.KitchenEconomics{k})[0]
}

// kitchensFrom converts each kitchen's derived trading history.
func kitchensFrom(kitchens []engine.KitchenEconomics) []*model.KitchenEconomics {
	out := make([]*model.KitchenEconomics, 0, len(kitchens))
	for _, k := range kitchens {
		view := &model.KitchenEconomics{
			KitchenID:      k.KitchenID,
			Months:         make([]*model.KitchenMonth, len(k.Months)),
			TrailingProfit: k.TrailingProfit,
		}
		for i, m := range k.Months {
			view.Months[i] = &model.KitchenMonth{
				Index: m.Index, Revenue: m.Revenue, FoodCost: m.FoodCost,
				Waste: m.Waste, Opex: m.Opex, Orders: m.Orders, Profit: m.Profit,
			}
		}
		out = append(out, view)
	}
	return out
}

// businessesFrom converts each kitchen's business offer.
func businessesFrom(offers []engine.BusinessOffer) []*model.BusinessOffer {
	out := make([]*model.BusinessOffer, 0, len(offers))
	for _, o := range offers {
		out = append(out, &model.BusinessOffer{
			KitchenID: o.KitchenID, Owned: o.Owned, Ask: o.Ask, Bid: o.Bid,
			TrailingProfit: o.TrailingProfit, MonthProfit: o.MonthProfit,
			PriceMultiplierPct: o.PriceMultiplierPct, ExtraSlots: o.ExtraSlots,
			CostBasis: o.CostBasis, UnrealisedGain: o.UnrealisedGain,
			Sector: o.Sector, Listed: o.Listed, OfferUntilTick: int(o.OfferUntilTick),
		})
	}
	return out
}

// marketListingsFrom converts the open listings.
func marketListingsFrom(listings []engine.MarketListing) []*model.MarketListing {
	out := make([]*model.MarketListing, 0, len(listings))
	for _, l := range listings {
		out = append(out, &model.MarketListing{
			KitchenID: l.KitchenID, Sector: l.Sector, Ask: l.Ask,
			OfferUntilTick: int(l.OfferUntilTick),
		})
	}
	return out
}

// marketHistoryFrom converts the published multiples.
func marketHistoryFrom(history []engine.SectorHistory) []*model.SectorHistory {
	out := make([]*model.SectorHistory, 0, len(history))
	for _, h := range history {
		out = append(out, &model.SectorHistory{
			Sector: h.Sector, FirstMonth: int(h.FirstMonth),
			Months: append([]float64(nil), h.Months...),
		})
	}
	return out
}

// riskFrom converts the lever catalogue and live state; nil in, nil out.
func riskFrom(r *engine.RiskStatus) *model.RiskView {
	if r == nil {
		return nil
	}
	view := &model.RiskView{
		Insured: r.Insured, InsurancePremium: r.Premium,
		SurgedDistricts: nonNil(r.Surged),
	}
	if r.Insurance != nil {
		view.Insurance = &model.InsuranceOffer{
			PremiumPerMonth: r.Insurance.PremiumPerMonth,
			CoversTows:      r.Insurance.CoversTows,
			CoversSpoil:     r.Insurance.CoversSpoil,
		}
	}
	if r.Guarantee != nil {
		view.Guarantee = &model.GuaranteeOffer{
			BonusPct:               r.Guarantee.BonusPct,
			FineMultiplierPct:      r.Guarantee.FineMultiplierPct,
			SatisfactionPenaltyPct: r.Guarantee.SatisfactionPenaltyPct,
		}
	}
	if r.Surge != nil {
		view.Surge = &model.SurgeOffer{
			PayBonusPct:          r.Surge.PayBonusPct,
			CooldownPct:          r.Surge.CooldownPct,
			SatisfactionDriftPct: r.Surge.SatisfactionDriftPct,
		}
	}
	if r.Overtime != nil {
		view.Overtime = &model.OvertimeOffer{WageMultiplierPct: r.Overtime.WageMultiplierPct}
	}
	return view
}

// ledgerFrom converts the counters. deliveries_by_item is a map in the domain
// and a list in the schema, sorted by item so the response is stable.
func ledgerFrom(l session.LedgerView) *model.LedgerView {
	var items []*model.ItemCount
	keys := make([]string, 0, len(l.DeliveriesByItem))
	for k := range l.DeliveriesByItem {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		items = append(items, &model.ItemCount{Item: k, Count: l.DeliveriesByItem[k]})
	}
	return &model.LedgerView{
		Money:            l.Money,
		MoneyEarned:      l.MoneyEarned,
		Reputation:       l.Reputation,
		Deliveries:       l.Deliveries,
		LateDeliveries:   l.LateDeliveries,
		ExpiredOrders:    l.ExpiredOrders,
		DeclinedOrders:   l.DeclinedOrders,
		OrdersSpoiled:    l.OrdersSpoiled,
		OrdersSpawned:    l.OrdersSpawned,
		OnTimeStreak:     l.OnTimeStreak,
		OperationsPaid:   l.OperationsPaid,
		TowFees:          l.TowFees,
		Tows:             l.Tows,
		DeliveriesByItem: items,
		CashEntries:      cashEntriesFrom(l.CashEntries),
		TicksPerMonth:    l.TicksPerMonth,
		Months:           monthsFrom(l.Months),
	}
}

// ledgerFromWithStatement converts the counters and binds the full-history
// reader, so months and cashEntries can be filtered past the bounded window.
func ledgerFromWithStatement(l session.LedgerView) *model.LedgerView {
	out := ledgerFrom(l)
	if l.Statement != nil {
		out.SetStatement(statementSource{reader: l.Statement})
	}
	return out
}

// cashEntriesFrom converts the statement. The engine kind is a lower-case
// string so the domain stays free of GraphQL names; the enum values are the
// same words upper-cased, and gqlgen's generated enum marshals them back.
func cashEntriesFrom(entries []session.CashEntryView) []*model.CashEntryView {
	out := make([]*model.CashEntryView, 0, len(entries))
	for _, e := range entries {
		out = append(out, &model.CashEntryView{
			Seq:      e.Seq,
			Tick:     int(e.Tick),
			Kind:     model.CashKind(strings.ToUpper(e.Kind)),
			Category: model.CashCategory(strings.ToUpper(e.Category)),
			Amount:   e.Amount,
			Balance:  e.Balance,
			CarID:    optionalString(e.CarID),
			CarName:  optionalString(e.CarName),
			OrderID:  optionalString(e.OrderID),
			Memo:     e.Memo,
		})
	}
	return out
}

// monthsFrom converts the monthly report in the same newest-first order the
// session view uses.
func monthsFrom(months []session.MonthView) []*model.MonthView {
	out := make([]*model.MonthView, 0, len(months))
	for _, m := range months {
		categories := make([]*model.MonthCategoryView, 0, len(m.Categories))
		for _, c := range m.Categories {
			categories = append(categories, &model.MonthCategoryView{
				Category: model.CashCategory(strings.ToUpper(c.Category)),
				Income:   c.Income,
				Expenses: c.Expenses,
			})
		}
		out = append(out, &model.MonthView{
			Index:      m.Index,
			StartTick:  int(m.StartTick),
			EndTick:    int(m.EndTick),
			Income:     m.Income,
			Expenses:   m.Expenses,
			Net:        m.Net,
			Categories: categories,
		})
	}
	return out
}

// eventFrom converts one feed entry.
func eventFrom(e session.EventView) *model.EventView {
	out := &model.EventView{
		Tick:    int(e.Tick),
		Type:    e.Type,
		Message: e.Message,
		X:       e.X,
		Y:       e.Y,
	}
	if e.CarID != "" {
		id := e.CarID
		out.CarID = &id
	}
	return out
}

// summaryFrom converts a save listing entry.
func summaryFrom(s session.Summary) *model.SessionSummary {
	return &model.SessionSummary{
		ID:          s.ID,
		CreatedAt:   s.CreatedAt,
		DisplayName: s.DisplayName,
		Tick:        int(s.Tick),
		Speed:       s.Speed,
		Money:       s.Money,
		Reputation:  s.Reputation,
		Deliveries:  s.Deliveries,
		Tier:        s.Tier,
		CarCount:    s.CarCount,
		Loaded:      s.Loaded,
		Mode:        modeFrom(s.Mode),
		RunOver:     s.RunOver,
	}
}

// modeFrom maps the engine mode to the schema enum; an empty mode (a save that
// predates modes) is standard.
func modeFrom(m engine.Mode) model.Mode {
	if m == engine.ModeRelaxed {
		return model.ModeRelaxed
	}
	return model.ModeStandard
}

// engineMode is the inverse of modeFrom.
func engineMode(m model.Mode) engine.Mode {
	if m == model.ModeRelaxed {
		return engine.ModeRelaxed
	}
	return engine.ModeStandard
}

// endReasonFrom is nil while the run is live.
func endReasonFrom(s session.Snapshot) *string {
	if !s.RunOver {
		return nil
	}
	return &s.EndReason
}

// endTickFrom is nil while the run is live.
func endTickFrom(s session.Snapshot) *int {
	if !s.RunOver {
		return nil
	}
	t := int(s.EndTick)
	return &t
}

// --- enum translation ------------------------------------------------------

func carStateFrom(s string) model.CarState {
	switch s {
	case "carrying":
		return model.CarStateCarrying
	case "charging":
		return model.CarStateCharging
	case "stranded":
		return model.CarStateStranded
	}
	return model.CarStateIdle
}

func orderStateFrom(s string) model.OrderState {
	switch s {
	case "assigned":
		return model.OrderStateAssigned
	case "picked_up":
		return model.OrderStatePickedUp
	case "done":
		return model.OrderStateDone
	case "expired":
		return model.OrderStateExpired
	case "declined":
		return model.OrderStateDeclined
	case "spoiled":
		return model.OrderStateSpoiled
	}
	return model.OrderStatePending
}

func rejectFrom(s string) (model.RejectReason, bool) {
	switch s {
	case "bad_direction":
		return model.RejectReasonBadDirection, true
	case "off_grid":
		return model.RejectReasonOffGrid, true
	case "blocked":
		return model.RejectReasonBlocked, true
	case "no_battery":
		return model.RejectReasonNoBattery, true
	case "restricted":
		return model.RejectReasonRestricted, true
	case "closed":
		// Street works reject entry just like a wall does, but for a reason the
		// player can wait out rather than route around. Mapping it to BLOCKED
		// would tell a client there is nothing to do but reroute.
		return model.RejectReasonClosed, true
	case "occupied":
		// Traffic is the third kind of refusal: not a wall (reroute) and not a
		// closure (wait), but a tile that another car holds and may vacate at any
		// tick. Folding it into BLOCKED would tell the player their car hit
		// scenery, which is the one diagnosis that makes them stop trying.
		return model.RejectReasonOccupied, true
	case "towed":
		// The car is parked after a recall. The fix is waiting, not rerouting.
		return model.RejectReasonTowed, true
	}
	return "", false
}

func directionFrom(s string) (model.Direction, bool) {
	switch strings.ToLower(s) {
	case "north", "up":
		return model.DirectionNorth, true
	case "south", "down":
		return model.DirectionSouth, true
	case "east", "right":
		return model.DirectionEast, true
	case "west", "left":
		return model.DirectionWest, true
	}
	return "", false
}

// engineDirection turns a schema enum into the engine's vocabulary.
func engineDirection(d model.Direction) string {
	switch d {
	case model.DirectionNorth:
		return "north"
	case model.DirectionSouth:
		return "south"
	case model.DirectionEast:
		return "east"
	case model.DirectionWest:
		return "west"
	}
	return ""
}

// --- small helpers ---------------------------------------------------------

// optionalString maps "" to nil so absent data is null rather than empty text.
func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func batchesFrom(batches []engine.BatchStatus) []*model.BatchView {
	out := make([]*model.BatchView, 0, len(batches))
	for _, batch := range batches {
		out = append(out, &model.BatchView{
			ID: batch.ID, Members: nonNil(batch.Members),
			Delivered: batch.Delivered, OnTime: batch.OnTime,
			Bonus: batch.Bonus,
		})
	}
	return out
}

func modifiersFrom(modifiers []engine.ModifierView) []*model.ModifierView {
	out := make([]*model.ModifierView, 0, len(modifiers))
	for _, modifier := range modifiers {
		out = append(out, &model.ModifierView{
			ID: modifier.ID, Title: modifier.Title,
			Description: modifier.Description, Stacks: modifier.Stacks,
		})
	}
	return out
}

// nonNil keeps list fields as [] rather than null, so clients can iterate
// without a nil check.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// seriesHistoryFrom converts a generic items/reputation series.
func seriesHistoryFrom(rows []session.SeriesHistory) []*model.ValueSeries {
	out := make([]*model.ValueSeries, 0, len(rows))
	for _, h := range rows {
		points := make([]*model.ValuePoint, 0, len(h.Points))
		for _, p := range h.Points {
			points = append(points, &model.ValuePoint{Tick: int(p.Tick), Value: p.Value})
		}
		out = append(out, &model.ValueSeries{
			SessionID: h.SessionID,
			CityID:    h.CityID,
			Points:    points,
		})
	}
	return out
}

// fleetSeriesFrom converts the session layer's fleet census series for the
// GraphQL type. The class is carried as a plain string: it is a catalogue key,
// not an enum, so a city with a custom class still charts.
func fleetSeriesFrom(rows []session.FleetSeries) []*model.FleetSeries {
	out := make([]*model.FleetSeries, 0, len(rows))
	for _, h := range rows {
		points := make([]*model.ValuePoint, 0, len(h.Points))
		for _, p := range h.Points {
			points = append(points, &model.ValuePoint{Tick: int(p.Tick), Value: p.Value})
		}
		out = append(out, &model.FleetSeries{
			SessionID: h.SessionID,
			CityID:    h.CityID,
			CarClass:  h.Class,
			Points:    points,
		})
	}
	return out
}

// snapshotView builds the client snapshot and fills in the city metadata a
// session view cannot know: ownership, draft status, and whether the city is
// builtin or legacy-ownerless. Without this the session's `city` would claim
// PUBLISHED for the caller's own draft while `city(id)` says DRAFT.
func (r *Resolver) snapshotView(ctx context.Context, s session.Snapshot) *model.Snapshot {
	out := snapshotFrom(s)
	r.enrichCity(ctx, out.City)
	return out
}

// clipEventsSince narrows a snapshot's event feed to events at or after since,
// matching the events query's inclusive rule. The feed is oldest first, so the
// kept tail is a suffix: it is re-sliced rather than rebuilt.
func clipEventsSince(snap *model.Snapshot, since int64) {
	if snap == nil || len(snap.Events) == 0 {
		return
	}
	keep := 0
	for keep < len(snap.Events) && int64(snap.Events[keep].Tick) < since {
		keep++
	}
	if keep == 0 {
		return
	}
	if keep == len(snap.Events) {
		snap.Events = []*model.EventView{}
		return
	}
	snap.Events = snap.Events[keep:]
}

// enrichCity overwrites a city view's catalogue metadata. A missing or
// unreadable catalogue leaves the view as built; the terrain is still valid.
func (r *Resolver) enrichCity(ctx context.Context, city *model.CityView) {
	if city == nil || city.ID == "" || r.Catalog == nil {
		return
	}
	entry, err := r.Catalog.Lookup(city.ID)
	if err != nil {
		return
	}
	city.Status = cityStatusFrom(entry.Status)
	city.Builtin = entry.Builtin
	city.Ownerless = !entry.Builtin && entry.OwnerID == ""
	city.OwnedByMe = entry.OwnerID != "" && entry.OwnerID == viewerID(ctx)
}

// assignQuoteModel is the one conversion for a single or batched quote, so the
// scalar pair and the matrix shapes cannot drift from each other.
func assignQuoteModel(q engine.AssignQuote) *model.AssignQuote {
	return &model.AssignQuote{
		OrderID: q.OrderID, CarID: q.CarID,
		Valid: q.Valid, Reason: q.Reason, Pay: q.Pay,
		DeadheadTiles: q.DeadheadTiles, RouteTiles: q.RouteTiles,
		Energy: q.Energy, EnergyUnitPrice: q.EnergyUnitPrice, EnergyCost: q.EnergyCost,
		Margin: q.Margin, BatteryAfter: q.BatteryAfter, DeadlineTick: int(q.DeadlineTick),
	}
}

// routeQuoteModel converts a class-aware route price.
func routeQuoteModel(q engine.RouteQuote) *model.RouteQuote {
	return &model.RouteQuote{
		Reachable: q.Reachable, Reason: q.Reason, Tiles: q.Tiles,
		Energy: q.Energy, EnergyUnitPrice: q.EnergyUnitPrice,
		EnergyCost: q.EnergyCost, BatteryAfter: q.BatteryAfter,
	}
}
