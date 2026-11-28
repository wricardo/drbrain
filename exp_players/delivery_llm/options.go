package main

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

// options.go is the planner as a calculator. It answers "what would happen if"
// for every decision the LLM can take — each car on each open order, a new car
// of each class, a charger on a candidate tile — and decides none of them. The
// LLM reads the numbers and chooses.

// maxMenuOrders caps the pending orders priced in one prompt, tightest first;
// the rest are counted. maxCarOptions caps the cars listed per order.
const (
	maxMenuOrders = 20
	maxCarOptions = 4
)

// OrderMenu is one order and every way the fleet could serve it.
type OrderMenu struct {
	Order    Order
	Members  []Order // one atomic action, including every uncollected batch member
	Boxes    int
	Current  *CarOption    // the car it is assigned to now, re-planned; nil while PENDING
	Options  []CarOption   // other cars, best first
	NewClass []ClassOption // a car of each unlocked class bought at the depot now
}

// ClassOption is a what-if purchase: a fresh car of Class at the depot.
type ClassOption struct {
	Class string
	Opt   CarOption
}

// Menu is the planner's full read of one snapshot.
type Menu struct {
	Pending      []OrderMenu
	MorePending  int // pending orders not priced (over maxMenuOrders)
	Movable      []OrderMenu
	Tours        map[string]Tour // each car's current tour
	Spots        []BuildOption
	PlacedCharge int
	// Automation carries what the plan schema needs to offer the route-planner
	// licence: the city block. Kinds, Districts and Classes remain the enums a
	// plan may name.
	Automation *AutomationRules
	Kinds      []string
	Districts  []string
	Classes    []string
}

// BuildOption is a free road tile a charger could be bought on, and what it
// would be worth.
type BuildOption struct {
	P       Point
	Near    string
	Unlocks int // pending orders with no on-time car that this charger would rescue
	// Steps is the driving saved across every kitchen and customer whose nearest
	// charge tile this spot improves, in steps (one step is one tick and one
	// unit of battery).
	Steps int
}

func spotKey(sp BuildOption) string { return strconv.Itoa(sp.P.X) + "," + strconv.Itoa(sp.P.Y) }

const placedChargerPrefix = "ch_p"

// placedChargers counts chargers the player bought. The engine names them
// ch_p1, ch_p2, ...; authored ids such as ch_paulista must not match.
func placedChargers(s *Snapshot) int {
	n := 0
	for _, c := range s.City.Chargers {
		rest, ok := strings.CutPrefix(c.ID, placedChargerPrefix)
		if !ok || rest == "" {
			continue
		}
		if _, err := strconv.Atoi(rest); err == nil {
			n++
		}
	}
	return n
}

// buildMenu prices the open orders, the fleet's tours and the charger spots.
// quoted holds the orders that have already been assigned once: the engine
// re-quotes a deadline only on an order's first assignment, so a never-
// assigned order is priced against the deadline each car would get.
func buildMenu(s *Snapshot, rules *CityRules, quoted map[string]bool) *Menu {
	g := newGrid(s)
	r := newRouter(g)
	if rules != nil {
		r.coldTicks = rules.OrderKinds["cold"].MaxCargoTicks
	}
	m := &Menu{Tours: map[string]Tour{}, PlacedCharge: placedChargers(s)}
	if rules != nil {
		m.Automation = rules.Automation
		kinds := map[string]bool{}
		for k := range rules.OrderKinds {
			kinds[strings.ToUpper(k)] = true
		}
		for _, o := range s.OpenOrders {
			kinds[o.Kind] = true
		}
		for k := range kinds {
			m.Kinds = append(m.Kinds, k)
		}
		slices.Sort(m.Kinds)
		districts := map[string]bool{"core": true}
		for d := range rules.Districts {
			districts[d] = true
		}
		for _, o := range s.OpenOrders {
			districts[o.District] = true
		}
		for d := range districts {
			m.Districts = append(m.Districts, d)
		}
		slices.Sort(m.Districts)
		for _, c := range s.CarClasses {
			m.Classes = append(m.Classes, c.ClassName)
		}
		slices.Sort(m.Classes)
	}
	for _, car := range s.Cars {
		if live := s.LiveOrdersFor(car.ID); len(live) > 0 {
			m.Tours[car.ID] = r.planTour(car, live)
		}
	}

	depot := s.Depot()
	newCars := []Car{}
	for _, cls := range s.CarClasses {
		if cls.Unlocked {
			newCars = append(newCars, Car{ID: "new_" + cls.ClassName, ClassName: cls.ClassName, X: depot.X, Y: depot.Y,
				Battery: cls.MaxBattery, MaxBattery: cls.MaxBattery, Capacity: cls.Capacity, FreeBoxes: cls.Capacity})
		}
	}
	steps := func(a, b Point) int {
		path, _, ok := g.path(a.X, a.Y, b.X, b.Y)
		if !ok {
			return -1
		}
		return len(path)
	}
	left := func(o Order, car Car) int {
		if o.Kind == "SCHEDULED" || o.State != "PENDING" || quoted[o.ID] || rules == nil {
			return o.TicksLeft
		}
		k, kok := g.kitchens[o.Kitchen.ID]
		c, cok := g.customers[o.Customer.ID]
		if !kok || !cok {
			return o.TicksLeft
		}
		return max(o.TicksLeft, rules.quote(s.Pressure, o.Kind, max(0, o.ReadyTick-s.Tick), steps, Point{X: car.X, Y: car.Y}, k, c))
	}
	price := func(o Order, skip string) OrderMenu {
		members := s.ActionOrders(o)
		om := OrderMenu{Order: o, Members: members}
		for _, member := range members {
			om.Boxes += max(1, member.Quantity)
		}
		assess := func(car Car) CarOption {
			priced := append([]Order(nil), members...)
			for i := range priced {
				priced[i].TicksLeft = left(priced[i], car)
			}
			return r.assessGroup(s, priced, car)
		}
		for _, car := range s.Cars {
			opt := assess(car)
			if car.ID == skip {
				om.Current = &opt
				continue
			}
			om.Options = append(om.Options, opt)
		}
		sortOptions(om.Options)
		for _, v := range newCars {
			om.NewClass = append(om.NewClass, ClassOption{Class: v.ClassName, Opt: assess(v)})
		}
		return om
	}

	pending := s.PendingOrders()
	seen := map[string]bool{}
	var units []Order
	for _, o := range pending {
		members := s.ActionOrders(o)
		if len(members) == 0 || seen[members[0].ID] {
			continue
		}
		seen[members[0].ID] = true
		units = append(units, members[0])
	}
	for i, o := range units {
		if i >= maxMenuOrders {
			m.MorePending = len(units) - i
			break
		}
		m.Pending = append(m.Pending, price(o, ""))
	}
	// An order still at its kitchen can move to another car; boxes already in
	// a hold cannot.
	for _, o := range s.OpenOrders {
		members := s.ActionOrders(o)
		if o.State == "ASSIGNED" && len(members) > 0 && o.ID == members[0].ID {
			m.Movable = append(m.Movable, price(o, o.AssignedCar))
		}
	}
	sort.SliceStable(m.Movable, func(i, j int) bool { return m.Movable[i].Order.TicksLeft < m.Movable[j].Order.TicksLeft })

	var stuck []Order
	for _, om := range m.Pending {
		if !anyGood(om.Options) {
			stuck = append(stuck, om.Order)
		}
	}
	m.Spots = chargerSpots(s, g, r, stuck)
	return m
}

func anyGood(opts []CarOption) bool {
	for _, o := range opts {
		if o.Good() {
			return true
		}
	}
	return false
}

// sortOptions ranks on-time options first, then late, then unplannable, then
// the ones that do not fit; earliest delivery first within a rank.
func sortOptions(opts []CarOption) {
	rank := func(o CarOption) int {
		switch {
		case o.Good():
			return 0
		case o.Fits && o.Plannable && o.OnTime:
			return 1 // on time, but makes another order late
		case o.Fits && o.Plannable:
			return 2
		case o.Fits:
			return 3
		}
		return 4
	}
	sort.SliceStable(opts, func(i, j int) bool {
		ri, rj := rank(opts[i]), rank(opts[j])
		if ri != rj {
			return ri < rj
		}
		return opts[i].ETA < opts[j].ETA
	})
}

// chargerSpots proposes road tiles for a purchased charger, best first. Two
// sources: tiles beside the stops of orders no car can make in time, and tiles
// beside the stops farthest from any charge tile. These are routing hints,
// not validity or price quotes; the engine validates every requested build.
func chargerSpots(s *Snapshot, g *grid, r *router, stuck []Order) []BuildOption {
	if !slices.Contains(s.Infrastructure.AllowedKinds, "CHARGER") {
		return nil
	}
	free := func(x, y int) bool { return g.at(x, y) == '.' && !g.occupied[key(x, y)] }
	type site struct {
		pt   Point
		name string
	}
	cand := map[string]BuildOption{}
	add := func(p site) {
		for _, d := range dirs {
			if x, y := p.pt.X+d.dx, p.pt.Y+d.dy; free(x, y) {
				if _, ok := cand[key(x, y)]; !ok {
					cand[key(x, y)] = BuildOption{P: Point{X: x, Y: y}, Near: p.name}
				}
			}
		}
	}
	for _, o := range stuck {
		add(site{g.kitchens[o.Kitchen.ID], o.Kitchen.Name})
		add(site{g.customers[o.Customer.ID], o.Customer.Name})
	}

	var sites []site
	for _, k := range g.kitchens {
		sites = append(sites, site{k, k.Name})
	}
	for _, c := range g.customers {
		sites = append(sites, site{c, c.Name})
	}
	sort.Slice(sites, func(i, j int) bool { return sites[i].name < sites[j].name })
	nearest := func(p Point) int {
		best := unreachable
		for _, c := range g.chargeSpots() {
			if d := r.cost(p, c); d < best {
				best = d
			}
		}
		return best
	}
	d0 := make([]int, len(sites))
	order := make([]int, len(sites))
	for i, st := range sites {
		d0[i], order[i] = nearest(st.pt), i
	}
	sort.SliceStable(order, func(i, j int) bool { return d0[order[i]] > d0[order[j]] })
	for _, i := range order[:min(5, len(order))] {
		if d0[i] < unreachable {
			add(sites[i])
		}
	}

	var out []BuildOption
	for _, sp := range cand {
		if len(stuck) > 0 {
			g2 := *g
			g2.chargers = append(append([]Point(nil), g.chargers...), sp.P)
			r2 := newRouter(&g2)
			for _, o := range stuck {
				if r2.assess(s, o).OK {
					sp.Unlocks++
				}
			}
		}
		for i, st := range sites {
			if d0[i] >= unreachable {
				continue
			}
			if d := r.cost(st.pt, sp.P); d < d0[i] {
				sp.Steps += d0[i] - d
			}
		}
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Unlocks != out[j].Unlocks {
			return out[i].Unlocks > out[j].Unlocks
		}
		if out[i].Steps != out[j].Steps {
			return out[i].Steps > out[j].Steps
		}
		if out[i].P.Y != out[j].P.Y {
			return out[i].P.Y < out[j].P.Y
		}
		return out[i].P.X < out[j].P.X
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}
