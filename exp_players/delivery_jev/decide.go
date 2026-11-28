package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Decision is the typed output of one Jev call, already reduced to game
// actions. Jev never emits free-form instructions: each field is an answer to
// a typed question or the default when the answer was missing or too unsure.
type Decision struct {
	Stance          string         // expand | serve | conserve | recover
	FleetTargets    map[string]int // class -> desired count; absent keeps the current count
	TakeOrders      []string       // orders Jev accepted, most confident first
	BuildOption     *BuildOption   // quoted infrastructure kind and coordinates
	BuyLicense      string         // "" , ROUTE_PLANNER or AUTOPILOT
	AutoRunPolicy   string         // "" (no change), none, all or a car id
	DriveTarget     string         // "" or "<car>@<x>,<y>" engine destination
	Transfer        string         // "" or "<order>>><car>" picked cargo to move
	Retire          bool           // end the run and bank the score
	AcceptContract  string         // contract offer id, "" for none
	WinBackCustomer string         // churned customer id, "" for none
	Urgent          bool
	Bottleneck      bool
	LossIsExpiry    bool
	Notes           []string

	Model        string
	InputTokens  int
	OutputTokens int
	Cost         float64
}

func (d Decision) String() string {
	or := func(s string) string {
		if s == "" {
			return "none"
		}
		return s
	}
	spot := "none"
	if d.BuildOption != nil {
		spot = d.BuildOption.key()
	}
	var targets []string
	for class, n := range d.FleetTargets {
		targets = append(targets, fmt.Sprintf("%s=%d", class, n))
	}
	sort.Strings(targets)
	return fmt.Sprintf("stance=%s fleet={%s} take=%s build=%s licence=%s autorun=%s drive=%s transfer=%s retire=%t contract=%s winback=%s urgent=%t bottleneck=%t",
		d.Stance, strings.Join(targets, ","), or(strings.Join(d.TakeOrders, ",")), spot,
		or(d.BuyLicense), or(d.AutoRunPolicy), or(d.DriveTarget), or(d.Transfer), d.Retire,
		or(d.AcceptContract), or(d.WinBackCustomer), d.Urgent, d.Bottleneck)
}

const maxTakeQuestions = 16

// Decide turns the current snapshot (plus the previous one for deltas) into
// typed Jev questions and maps the answers to actions. The planner supplies
// facts (what is servable, what a charger would unlock); Jev makes the calls.
func (j *JevClient) Decide(ctx context.Context, game *Client, s, prev *Snapshot, cycle, nextTicks int, fleet *fleetLedger) (*Decision, error) {
	an := analyze(s)
	options, err := game.buildOptions(ctx, s, an)
	if err != nil {
		return nil, fmt.Errorf("quoting infrastructure: %w", err)
	}
	s.BuildOptions = options
	state := BuildState(s, prev, an, cycle, nextTicks)
	qs, takes := questions(s, an, nextTicks, fleet)
	// The state is the biggest thing Jev sees and only matters when inspecting
	// an answer or a failed call: log it before asking, so a 429 still shows
	// what the player was about to send.
	debugf("state for jev (cycle %d, tick %d):\n%s", cycle, s.Tick, strings.TrimRight(state, "\n"))
	res, err := j.Ask(ctx, state, qs)
	if err != nil {
		return nil, err
	}
	// The questions and answers themselves are info.
	logQuestions(qs, takes, res)
	d := &Decision{Stance: "serve"}

	if c, err := ChoiceOf(res, "stance"); err == nil {
		switch c.Choice {
		case "expand", "serve", "conserve", "recover":
			d.Stance = c.Choice
		}
		d.Notes = append(d.Notes, fmt.Sprintf("stance=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}

	type taken struct {
		id string
		p  float64
	}
	var accepted []taken
	for _, id := range takes {
		v, p, err := NoulOf(res, "take_"+id)
		if err != nil {
			continue
		}
		d.Notes = append(d.Notes, fmt.Sprintf("take %s p=%.2f", id, p))
		if v {
			accepted = append(accepted, taken{id, p})
		}
	}
	sort.SliceStable(accepted, func(i, j int) bool { return accepted[i].p > accepted[j].p })
	for _, t := range accepted {
		d.TakeOrders = append(d.TakeOrders, t.id)
	}

	// One quantity answer per class. The harness trades only the difference, so
	// a steady target produces no trades and a change moves the fleet once.
	d.FleetTargets = map[string]int{}
	for _, cls := range s.CarClasses {
		if !cls.Unlocked {
			continue
		}
		c, err := ChoiceOf(res, "fleet_"+cls.ClassName)
		if err != nil || c.Choice == "keep" {
			continue
		}
		n, perr := strconv.Atoi(c.Choice)
		switch {
		case perr != nil || n < 0:
			d.Notes = append(d.Notes, fmt.Sprintf("fleet %s=%s ignored (not a count)", cls.ClassName, c.Choice))
		case d.Stance == "recover" && n > classCount(s, cls.ClassName):
			d.Notes = append(d.Notes, fmt.Sprintf("fleet %s=%d dropped: no growth while recovering", cls.ClassName, n))
		default:
			d.FleetTargets[cls.ClassName] = n
			d.Notes = append(d.Notes, fmt.Sprintf("fleet %s=%d p=%.2f", cls.ClassName, n, c.Prob(c.Choice)))
		}
	}

	// Only quoted options are offered; recover stance avoids permanent spending.
	if c, err := ChoiceOf(res, "build"); err == nil && c.Choice != "none" {
		for i := range s.BuildOptions {
			if s.BuildOptions[i].key() == c.Choice && d.Stance != "recover" {
				d.BuildOption = &s.BuildOptions[i]
				d.Notes = append(d.Notes, fmt.Sprintf("build=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
				break
			}
		}
	}

	// Automation is permanent spending with a daily fee: the answer stands, and
	// execution rechecks the mechanic unlock, owned licences and cash.
	if c, err := ChoiceOf(res, "buy_license"); err == nil && c.Choice != "none" && d.Stance != "recover" {
		d.BuyLicense = c.Choice
		d.Notes = append(d.Notes, fmt.Sprintf("licence=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}
	if c, err := ChoiceOf(res, "auto_run"); err == nil {
		switch c.Choice {
		case "keep":
		case "none", "all":
			d.AutoRunPolicy = c.Choice
			d.Notes = append(d.Notes, fmt.Sprintf("auto_run=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
		default:
			if s.CarByID(c.Choice) != nil {
				d.AutoRunPolicy = c.Choice
				d.Notes = append(d.Notes, fmt.Sprintf("auto_run=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
			}
		}
	}
	if c, err := ChoiceOf(res, "reposition"); err == nil && c.Choice != "none" {
		d.DriveTarget = c.Choice
		d.Notes = append(d.Notes, fmt.Sprintf("reposition=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}
	if c, err := ChoiceOf(res, "transfer"); err == nil && c.Choice != "none" {
		d.Transfer = c.Choice
		d.Notes = append(d.Notes, fmt.Sprintf("transfer=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}
	if v, p, err := NoulOf(res, "retire"); err == nil && v && d.Stance != "expand" {
		d.Retire = true
		d.Notes = append(d.Notes, fmt.Sprintf("retire=yes p=%.2f", p))
	}

	// Contracts and win-backs are opt-in spending with a penalty attached: the
	// answer stands, and execution rechecks the window, cash and churn state.
	if c, err := ChoiceOf(res, "contract"); err == nil && c.Choice != "none" && d.Stance != "recover" {
		d.AcceptContract = c.Choice
		d.Notes = append(d.Notes, fmt.Sprintf("contract=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}
	if c, err := ChoiceOf(res, "win_back"); err == nil && c.Choice != "none" && d.Stance != "recover" {
		d.WinBackCustomer = c.Choice
		d.Notes = append(d.Notes, fmt.Sprintf("win_back=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}

	if v, p, err := NoulOf(res, "urgent"); err == nil {
		d.Urgent = v
		d.Notes = append(d.Notes, fmt.Sprintf("urgent=%.2f", p))
	}
	if v, p, err := NoulOf(res, "bottleneck"); err == nil {
		d.Bottleneck = v
		d.Notes = append(d.Notes, fmt.Sprintf("bottleneck=%.2f", p))
	}
	if v, p, err := NoulOf(res, "loss_is_expiry"); err == nil {
		d.LossIsExpiry = v
		d.Notes = append(d.Notes, fmt.Sprintf("loss_is_expiry=%.2f", p))
	}

	d.Model = res.Model
	d.InputTokens = res.Usage.InputTokens
	d.OutputTokens = res.Usage.OutputTokens
	d.Cost = res.Usage.Cost
	return d, nil
}

// depotBays is how many cars the purchase depot can recharge per tick. Zero
// means the map authored no limit.
func depotBays(s *Snapshot) int { return s.Depot().ChargeSlots }

// classCount is the number of cars of one class in the current fleet.
func classCount(s *Snapshot, class string) int {
	n := 0
	for _, car := range s.Cars {
		if car.ClassName == class {
			n++
		}
	}
	return n
}

// maxFleetChoice bounds the count menu, not the fleet: a larger fleet can be
// reached over several cycles, and the harness never refuses a target for size.
const maxFleetChoice = 20

// fleetTargetQuestion is the single quantity decision for one class. The
// harness trades only the difference toward the answer, so a steady target
// produces no trades and the buy-one/sell-one churn cannot happen.
func fleetTargetQuestion(s *Snapshot, fleet *fleetLedger, cls Class) Choice {
	current := classCount(s, cls.ClassName)
	limit := max(maxFleetChoice, current)
	crit := map[string]string{"keep": fmt.Sprintf("Keep %d %s.", current, cls.ClassName)}
	for n := 0; n <= limit; n++ {
		if n == current {
			continue
		}
		if n > current {
			crit[strconv.Itoa(n)] = fmt.Sprintf("%d %s: buy %d more at $%.0f each while cash/credit allows; about %d boxes and %d spare now",
				n, cls.ClassName, n-current, cls.Price, n*cls.Capacity, (n-current)*cls.Capacity)
			continue
		}
		refund := 0
		counted := current - n
		for _, car := range s.Cars {
			if counted == 0 {
				break
			}
			if car.ClassName != cls.ClassName || car.Load > 0 || len(s.LiveOrdersFor(car.ID)) > 0 {
				continue
			}
			refund += car.ResaleValue
			counted--
		}
		crit[strconv.Itoa(n)] = fmt.Sprintf("%d %s: sell %d redundant car(s), about $%d back at current quotes",
			n, cls.ClassName, current-n, refund)
	}
	idle := 0
	for _, car := range s.Cars {
		if car.ClassName == cls.ClassName && len(s.LiveOrdersFor(car.ID)) == 0 && car.Load == 0 {
			idle++
		}
	}
	return Choice{
		Instructions: fmt.Sprintf("How many %s cars should the fleet hold after this cycle? This is the only fleet-quantity decision: pick a count and the harness sells redundant cars and buys the difference at the depot, while cash/credit allows. Current %d %s (%d idle and free), cash $%.0f. Choose keep while the count is right; a changed target trades only the difference once.",
			cls.ClassName, current, cls.ClassName, idle, s.Ledger.Money),
		Criteria: crit,
	}
}

// questions builds the typed questions and returns, alongside them, the order
// ids that got a take_<id> question.
func questions(s *Snapshot, an *Analysis, nextTicks int, fleet *fleetLedger) (map[string]Question, []string) {
	qs := map[string]Question{
		"stance": Choice{
			Instructions: "Choose the operating stance for the next planning cycle. expand = orders are going unserved because of vehicle capacity or range and cash can fix it; serve = route the existing fleet and spend little; conserve = protect cash and limit operating costs; recover = fix stranded cars, low batteries and missed deadlines. Judge only from the state text.",
			Criteria: map[string]string{
				"expand":   "Orders expire unserved because no car can carry or reach them, and cash is available to fix that.",
				"serve":    "The fleet can clear the servable queue; no purchase or sale is justified.",
				"conserve": "Operating costs matter more than growth right now; avoid spending.",
				"recover":  "Cars are stranded, batteries are critically low, or reputational damage is accumulating.",
			},
		},
		"urgent": Noul{
			Instructions: "At least one servable order will expire before a car can deliver it unless it is assigned right now.",
		},
		"bottleneck": Noul{
			Instructions: "Fleet capacity or range, rather than order supply, is the limiting factor: pending orders exist that no car can take or reach, and the capacity line shows the idle fleet lacks the free boxes to fix that. A car already carrying cargo or driving a queued route is committed: its boxes are not spare capacity, and a car bought in the last few cycles is already counting toward it. Answer no when no pending orders are blocked, or when the idle cars hold enough free boxes for the blocked ones.",
		},
		"loss_is_expiry": Noul{
			Instructions: "Missed deadlines are a bigger preventable loss right now than wages, maintenance, rent, towing or charging.",
		},
	}
	var takes []string
	for _, f := range an.Takeable(maxTakeQuestions) {
		o := f.Order
		id := o.ID
		takes = append(takes, id)
		pressure := ""
		if o.TicksLeft-f.A.Ticks < nextTicks+legSlack {
			pressure = fmt.Sprintf(" It expires before the next decision unless assigned now (%d ticks left, %d needed).", o.TicksLeft, f.A.Ticks)
		}
		qs["take_"+id] = Noul{
			Instructions: fmt.Sprintf("Should order %s (%d boxes of %s from %s to %s, district %q, %s, %d ticks left; %s) be assigned to a car now? The planner says the complete reservation is servable by %s (all drops in about %d ticks including %d charging stops) without making that car's other orders late.%s Answer yes unless the car is clearly better used on a different order: an order nobody takes expires and costs reputation.",
				id, o.Quantity, o.ItemName, o.Kitchen.Name, o.Customer.Name, o.District, rewardLine(o), o.TicksLeft, orderTerms(s, o), f.A.CarID, f.A.Ticks, f.A.ChargeStops, pressure),
		}
	}
	// One quantity decision per unlocked class. A steady answer means no trades;
	// the harness moves the fleet only by the difference.
	for _, cls := range s.CarClasses {
		if !cls.Unlocked {
			continue
		}
		qs["fleet_"+cls.ClassName] = fleetTargetQuestion(s, fleet, cls)
	}
	if len(s.BuildOptions) > 0 {
		crit := map[string]string{"none": "Do not build infrastructure this cycle."}
		for _, option := range s.BuildOptions {
			crit[option.key()] = fmt.Sprintf("Build %s at (%d,%d) for the server-quoted $%d. %s",
				option.Kind, option.P.X, option.P.Y, option.Price, option.Benefit)
		}
		qs["build"] = Choice{
			Instructions: fmt.Sprintf("Which infrastructure should be built now, if any? Choose a quoted kind and coordinate only when its benefit justifies the upfront price and configured monthly rent. Roads and bridges connect routes; depots add charging bays with the cheapest energy; charging hubs serve multiple cars. Charger charging costs $%d per tick, depot charging $%d per tick; the purchase depot has %d bays. Cash is $%.0f. Never build speculatively while recovering.",
				rates.Price, rates.DepotPrice, depotBays(s), s.Ledger.Money),
			Criteria: crit,
		}
	}
	var offers []Contract
	for _, o := range s.Offers {
		if o.OfferUntilTick > s.Tick {
			offers = append(offers, o)
		}
	}
	if len(offers) > 0 {
		crit := map[string]string{"none": "Accept no contract this cycle."}
		for _, o := range offers {
			crit[o.ID] = contractTerms(o) + fmt.Sprintf("; acceptance window ends tick %d (in %d ticks)", o.OfferUntilTick, o.OfferUntilTick-s.Tick)
		}
		qs["contract"] = Choice{
			Instructions: "Which monthly contract offer, if any, should be accepted now? A contract pays its bonus only if the target is met by month end and charges its penalty otherwise; accepting one you cannot serve is a guaranteed loss. Consider the fleet, the district's live service rate and how much of the month already remains.",
			Criteria:     crit,
		}
	}
	if churned := s.ChurnedCustomers(); len(churned) > 0 && winBackPrice > 0 {
		crit := map[string]string{"none": "Do not buy a churned customer back this cycle."}
		for _, c := range churned {
			sat := "unknown"
			if c.Satisfaction != nil {
				sat = fmt.Sprintf("%.0f", *c.Satisfaction)
			}
			crit[c.ID] = fmt.Sprintf("Win back %s %q (satisfaction %s, stopped ordering until tick %d) for $%d. Cash is $%.0f.",
				c.ID, c.Name, sat, c.ChurnedUntil, winBackPrice, s.Ledger.Money)
		}
		qs["win_back"] = Choice{
			Instructions: fmt.Sprintf("Which churned customer, if any, should be won back now for $%d each? A recovered customer starts ordering again at the configured return satisfaction; weigh the price against the demand it restores and current cash.", winBackPrice),
			Criteria:     crit,
		}
	}
	if a := automationRules(); a != nil {
		crit := map[string]string{"none": "Buy no automation licence this cycle."}
		if s.Unlocked("route_planner") && !s.OwnsLicense("ROUTE_PLANNER") {
			crit["ROUTE_PLANNER"] = fmt.Sprintf("Buy the route-planner licence for $%d, then $%d per billing day. Enables drive-to destinations for every car (repositioning idle cars) but does NOT deliver assigned orders. It is also the prerequisite of the autopilot licence, so buying it first is not wasted when you plan to buy both. The engine plans closure-aware routes but ignores traffic and forecast, and never assigns work.", a.RoutePlannerPrice, a.RoutePlannerPerDay)
		}
		if s.Unlocked("route_planner") && s.OwnsLicense("ROUTE_PLANNER") && !s.OwnsLicense("AUTOPILOT") {
			crit["AUTOPILOT"] = fmt.Sprintf("Buy the autopilot licence for $%d, then $%d per billing day. Enables engine auto-run for every car: assigning an order is then the whole instruction and the engine drives the pickup and delivery and charges; it ignores traffic and forecast, and never assigns work. It requires the route planner licence, which you own. This is the licence that pays for itself: it removes the per-step driving and charging work for every assigned order.", a.AutopilotPrice, a.AutopilotPerDay)
		}
		if len(crit) > 1 {
			qs["buy_license"] = Choice{
				Instructions: fmt.Sprintf("Which automation licence, if any, should be bought now? Licence fees are billed every billing day while owned, whether used or not. Cash is $%.0f (credit limit $%d).", s.Ledger.Money, s.CreditLimit),
				Criteria:     crit,
			}
		}
		if s.OwnsLicense("AUTOPILOT") {
			run := map[string]string{
				"keep": "Leave every car's current auto-run setting unchanged.",
				"none": "Drive every car manually (the planner in this player takes over).",
				"all":  "Hand every car to engine auto-run; the engine drives assigned work and charges.",
			}
			for _, c := range s.Cars {
				state, action := "manual", "turn auto-run ON"
				if c.AutoRun {
					state, action = "engine auto-run", "turn auto-run OFF (manual planner takes over)"
				}
				run[c.ID] = fmt.Sprintf("%s %s at (%d,%d), battery %d/%d, load %d/%d, currently %s: choosing it %s.", c.ID, c.ClassName, c.X, c.Y, c.Battery, c.MaxBattery, c.Load, c.Capacity, state, action)
			}
			qs["auto_run"] = Choice{
				Instructions: "Should any car be driven by the engine autopilot rather than this player's manual planner? Choosing a car TOGGLES it (manual becomes auto-run, auto-run becomes manual); `all` switches every car to auto-run and `none` switches every car to manual. Note that assigning an order to a manual car while the autopilot licence is owned turns auto-run on automatically; answer `none` to reclaim the whole fleet. Auto-run follows assigned pickups/dropoffs and charging but ignores traffic and forecasts; the manual planner is better on a known map, the engine scales better with many cars.",
				Criteria:     run,
			}
		}
		if s.OwnsLicense("ROUTE_PLANNER") {
			// Engine destinations are the planner's positioning tool for an idle
			// car: wait where the next order is likely to start.
			reposition := map[string]string{"none": "Leave every idle car where it is."}
			type target struct {
				p    Point
				name string
				cost int
			}
			for _, c := range s.Cars {
				if c.AutoRun || len(c.Stops) > 0 || len(s.LiveOrdersFor(c.ID)) > 0 {
					continue
				}
				from := Point{X: c.X, Y: c.Y}
				var ts []target
				for _, k := range s.City.Kitchens {
					ts = append(ts, target{k, "kitchen " + k.Name, an.R.cost(from, k)})
				}
				for _, cu := range s.City.Customers {
					ts = append(ts, target{cu, "customer " + cu.Name, an.R.cost(from, cu)})
				}
				sort.Slice(ts, func(i, j int) bool { return ts[i].cost < ts[j].cost })
				for _, t := range ts[:min(3, len(ts))] {
					reposition[fmt.Sprintf("%s@%d,%d", c.ID, t.p.X, t.p.Y)] = fmt.Sprintf("Send %s (%s, battery %d/%d) to %s at (%d,%d), about %d battery units of travel. The engine plans the route; a manual plan resumes when it arrives.",
						c.ID, c.ClassName, c.Battery, c.MaxBattery, t.name, t.p.X, t.p.Y, t.cost)
				}
				if len(reposition) >= 9 {
					break
				}
			}
			if len(reposition) > 1 {
				qs["reposition"] = Choice{
					Instructions: "Should an idle car be sent to a likely next pickup with the engine route planner? Repositioning trades a few empty steps now for a shorter first leg when demand arrives; do it around known rush hours or before a strike/closure changes the map.",
					Criteria:     reposition,
				}
			}
		}
	}
	if s.Unlocked("transfer") {
		crit := map[string]string{"none": "Do not transfer cargo this cycle."}
		for _, o := range s.OpenOrders {
			if o.State != "PICKED_UP" {
				continue
			}
			from := s.CarByID(o.AssignedCar)
			if from == nil || !atDepot(s, from.X, from.Y) {
				continue
			}
			for _, to := range s.Cars {
				if to.ID == from.ID || to.X != from.X || to.Y != from.Y || to.FreeBoxes < o.Quantity {
					continue
				}
				crit[o.ID+">"+to.ID] = fmt.Sprintf("Move %s (%d boxes, %s, district %q, %d ticks left) from %s to %s on depot %s; gives %s free boxes and %s the cargo.",
					o.ID, o.Quantity, o.ItemName, o.District, o.TicksLeft, from.ID, to.ID, depotAt(s, from.X, from.Y), to.ID, from.ID)
			}
			if len(crit) >= 9 {
				break
			}
		}
		if len(crit) > 1 {
			qs["transfer"] = Choice{
				Instructions: "Should carried cargo move between two cars standing on the same depot? Cargo transfer is how a hub consolidates work: hand boxes to a car with a better route or battery, or free a car for another job. Only picked-up orders move and both cars must share the depot tile.",
				Criteria:     crit,
			}
		}
	}
	if s.BankruptcyRisk {
		qs["retire"] = Noul{
			Instructions: fmt.Sprintf("The run is heading below its credit limit at a month boundary (cash $%.0f, credit limit $%d, interest estimate $%d). Should the run be retired now, banking the score while it is still positive? Answer no while the business can still recover.", s.Ledger.Money, s.CreditLimit, s.InterestDueEstimate),
		}
	}
	return qs, takes
}

// autoRunCars lists the cars the engine drives, for the state text.
func autoRunCars(s *Snapshot) string {
	var ids []string
	for _, c := range s.Cars {
		if c.AutoRun {
			ids = append(ids, c.ID)
		}
	}
	return strings.Join(ids, ", ")
}

// automationRules is the configured automation block, or nil.
func automationRules() *AutomationRules {
	if cityRules == nil {
		return nil
	}
	return cityRules.Automation
}

func atDepot(s *Snapshot, x, y int) bool {
	for _, d := range s.City.Depots {
		if d.X == x && d.Y == y {
			return true
		}
	}
	return false
}

func depotAt(s *Snapshot, x, y int) string {
	for _, d := range s.City.Depots {
		if d.X == x && d.Y == y {
			return d.ID
		}
	}
	return fmt.Sprintf("%d,%d", x, y)
}

// contractTerms renders a contract's promise in one line.
func contractTerms(o Contract) string {
	scope := o.District
	if o.KitchenID != "" {
		scope = "kitchen " + o.KitchenID
	}
	var terms string
	switch o.Kind {
	case "district_volume":
		terms = fmt.Sprintf("deliver %d orders in %s at >= %.0f%% on time", o.Target, scope, o.MinOnTimeRate*100)
	case "kitchen_exclusive":
		terms = fmt.Sprintf("kitchen %s orders only, no declines, through tick %d", o.KitchenID, o.EndTick)
	case "zero_expiry":
		terms = fmt.Sprintf("no expired orders for %d ticks", o.EndTick-o.StartTick)
	default:
		terms = fmt.Sprintf("target %d in %s at >= %.0f%% on time", o.Target, scope, o.MinOnTimeRate*100)
	}
	terms += fmt.Sprintf(" by tick %d; bonus $%d, penalty $%d", o.EndTick, o.Bonus, o.Penalty)
	if o.PenaltyEach > 0 {
		terms += fmt.Sprintf(" plus $%d per failure", o.PenaltyEach)
	}
	return terms
}

// BuildState renders the compact text Jev classifies. Everything the questions
// reference must appear here: cash, fleet, idle cars, pending orders, classes.
func BuildState(s, prev *Snapshot, an *Analysis, cycle, nextTicks int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "DELIVERY SESSION %s — seed %s, live game state at tick %d, decision cycle %d.\n", s.ID, s.Seed, s.Tick, cycle)
	fmt.Fprintf(&b, "Clock: %s. Next chunk planned: %d ticks.\n", pausedWord(s.Paused), nextTicks)
	fmt.Fprintf(&b, "Ledger: cash $%.0f, aggregate reputation %.2f (display-only; each order has district pay), deliveries %d, late %d, expired %d, spoiled %d, tows %d, operations paid $%.0f, tow fees $%.0f.\n",
		s.Ledger.Money, s.Ledger.Reputation, s.Ledger.Deliveries,
		s.Ledger.LateDeliveries, s.Ledger.ExpiredOrders, s.Ledger.OrdersSpoiled, s.Ledger.Tows, s.Ledger.OperationsPaid, s.Ledger.TowFees)
	writeEconomy(&b, s.Economy)
	writeMechanics(&b, s, cityRules)
	if prev != nil {
		fmt.Fprintf(&b, "Since the previous decision (tick %d->%d): deliveries +%d, expired +%d, spoiled +%d, cash %+0.f, reputation %+.2f, tows +%d.\n",
			prev.Tick, s.Tick, s.Ledger.Deliveries-prev.Ledger.Deliveries,
			s.Ledger.ExpiredOrders-prev.Ledger.ExpiredOrders,
			s.Ledger.OrdersSpoiled-prev.Ledger.OrdersSpoiled,
			s.Ledger.Money-prev.Ledger.Money,
			s.Ledger.Reputation-prev.Ledger.Reputation,
			s.Ledger.Tows-prev.Ledger.Tows)
	}

	// Fleet summary by class, plus every car's current job.
	byClass := map[string]int{}
	free := 0
	for _, c := range s.Cars {
		byClass[c.ClassName]++
		if len(s.LiveOrdersFor(c.ID)) == 0 {
			free++
		}
	}
	classes := make([]string, 0, len(byClass))
	for k, v := range byClass {
		classes = append(classes, fmt.Sprintf("%d %s", v, k))
	}
	sort.Strings(classes)
	fmt.Fprintf(&b, "Fleet: %d cars (%s); %d cars have no assignment.\n", len(s.Cars), strings.Join(classes, ", "), free)
	fmt.Fprintf(&b, "Capacity now: %d cars idle and free to take work (%d free boxes); %d cars committed to a route or already carrying.\n",
		an.IdleCars, an.IdleBoxes, an.CommittedCars)
	for _, c := range s.Cars {
		job := "idle"
		if live := s.LiveOrdersFor(c.ID); len(live) > 0 {
			parts := make([]string, 0, len(live))
			for _, o := range live {
				parts = append(parts, fmt.Sprintf("%s(%d boxes,%s,%d ticks,district %q,%s;%s)", o.ID, o.Quantity, o.State, o.TicksLeft, o.District, rewardLine(o), orderTerms(s, o)))
			}
			job = "jobs: " + strings.Join(parts, " ")
		}
		pct := 0.0
		if c.MaxBattery > 0 {
			pct = 100 * float64(c.Battery) / float64(c.MaxBattery)
		}
		fmt.Fprintf(&b, "- %s %s at (%d,%d): battery %d/%d (%.0f%%), load %d/%d free %d, queue %d, %s, last rejection %q, server auto-run %t, stops %v (manual planner overrides these); %s.\n",
			c.ID, c.ClassName, c.X, c.Y, c.Battery, c.MaxBattery, pct,
			c.Load, c.Capacity, c.FreeBoxes, len(c.QueuedMoves), c.State, c.LastReject, c.AutoRun, c.Stops, job)
	}

	if len(s.Licenses) > 0 {
		fmt.Fprintf(&b, "Automation: owned licences %v; engine auto-run cars %s. Assignment is always yours; auto-run only drives what you assigned.\n", s.Licenses, orNone(autoRunCars(s)))
	}

	pending := s.PendingOrders()
	inFlight := 0
	for _, o := range s.OpenOrders {
		if o.State == "ASSIGNED" || o.State == "PICKED_UP" {
			inFlight++
		}
	}
	fmt.Fprintf(&b, "Orders: %d pending, %d in flight.\n", len(pending), inFlight)
	if len(pending) == 0 {
		b.WriteString("Pending orders: none.\n")
	} else {
		servable, byCap, byRange := 0, 0, 0
		for _, f := range an.Facts {
			switch {
			case f.A.OK:
				servable++
			case f.A.Range:
				byRange++
			default:
				byCap++
			}
		}
		fmt.Fprintf(&b, "Planner facts: %d of %d pending reservations are servable now by a free or busy car (routes may use charge stops); %d are blocked by battery range or time; %d by capacity, cargo exclusivity or batch ownership. Each batch appears once.\n",
			servable, len(an.Facts), byRange, byCap)
		b.WriteString("Pending reservations (most urgent first), each with the planner's verdict:\n")
		for i, f := range an.Facts {
			o := f.Order
			if i >= 12 {
				fmt.Fprintf(&b, "- ... %d more pending\n", len(an.Facts)-i)
				break
			}
			verdict := fmt.Sprintf("SERVABLE by %s in about %d ticks (%d charging stops)", f.A.CarID, f.A.Ticks, f.A.ChargeStops)
			if !f.A.OK {
				verdict = "NOT servable: " + f.A.Reason
				if !f.A.Range {
					boxes := 0
					for _, member := range s.assignmentOrders(o) {
						boxes += member.Quantity
					}
					verdict += bigEnoughClasses(s, boxes)
				}
			}
			fmt.Fprintf(&b, "- %s: %d boxes, %s -> %s, district %q, %s, %d ticks left; %s. %s.\n",
				o.ID, o.Quantity, o.Kitchen.Name, o.Customer.Name, o.District, rewardLine(o), o.TicksLeft, orderTerms(s, o), verdict)
		}
	}
	if len(an.ClassUnlocks) > 0 {
		var parts []string
		for _, c := range s.CarClasses {
			if n := an.ClassUnlocks[c.ClassName]; n > 0 {
				parts = append(parts, fmt.Sprintf("a new %s could deliver %d currently unservable pending orders in time", c.ClassName, n))
			}
		}
		if len(parts) > 0 {
			b.WriteString("Planner facts on purchases: " + strings.Join(parts, "; ") + ".\n")
		}
	}
	if an.BlockedBoxes > 0 && an.IdleBoxes >= an.BlockedBoxes {
		fmt.Fprintf(&b, "Capacity check: the blocked orders need %d boxes and %d cars holding %d free boxes can take work now, so a purchase adds no capacity the fleet lacks.\n",
			an.BlockedBoxes, an.IdleCars, an.IdleBoxes)
	}
	depot := s.Depot()
	carsAtDepot := 0
	for _, c := range s.Cars {
		if c.X == depot.X && c.Y == depot.Y {
			carsAtDepot++
		}
	}
	bays := ""
	if depot.ChargeSlots > 0 {
		waiting := max(carsAtDepot-depot.ChargeSlots, 0)
		bays = fmt.Sprintf(", %d bays with %d cars there (%d wait for a bay each tick)", depot.ChargeSlots, carsAtDepot, waiting)
	}
	if cityRules == nil {
		fmt.Fprintf(&b, "Charging config unavailable: route calculations assume depot %d / charger %d battery per tick; charging fees are unknown. %d chargers on the map.\n", rates.Depot, rates.Charger, len(s.City.Chargers))
	} else {
		fmt.Fprintf(&b, "Charging (every unit paid by energy delivered): depot %d battery/tick at $%d/tick%s; standalone chargers %d battery/tick at $%d/tick; %d chargers on the map. Every tile driven burns the class's battery per step and must be bought back, so far cars and big vehicles cost more to run.\n",
			rates.Depot, rates.DepotPrice, bays, rates.Charger, rates.Price, len(s.City.Chargers))
	}
	b.WriteString(tierNote(s))
	if infra := s.Infrastructure; infra != nil {
		fmt.Fprintf(&b, "Infrastructure: enabled=%t; allowed kinds %s; current scaled prices charger $%d, road ground $%d, road demolition $%d, bridge $%d, depot $%d, charging hub $%d; hub levels per depot %d; the number of chargers is not capped. Exact tile price and validity come from build quotes.\n",
			infra.Enabled, strings.Join(infra.AllowedKinds, ", "), infra.Prices.Charger, infra.Prices.RoadGround,
			infra.Prices.RoadDemolish, infra.Prices.Bridge, infra.Prices.Depot, infra.Prices.ChargingHub,
			infra.Limits.HubLevels)
	}

	if len(s.CarClasses) > 0 {
		b.WriteString("Car classes: ")
		parts := make([]string, 0, len(s.CarClasses))
		for _, c := range s.CarClasses {
			state := "locked"
			if c.Unlocked {
				state = "unlocked"
				if c.Affordable || s.Ledger.Money >= c.Price {
					state += ", affordable"
				} else {
					state += ", not affordable"
				}
			}
			parts = append(parts, fmt.Sprintf("%s $%.0f cap %d batt %d %s", c.ClassName, c.Price, c.Capacity, c.MaxBattery, state))
		}
		b.WriteString(strings.Join(parts, "; ") + ".\n")
	}

	if closures := s.ActiveClosures(); len(closures) > 0 {
		n := 0
		for _, cl := range closures {
			n += len(cl.Tiles)
		}
		fmt.Fprintf(&b, "Street closures: %d zones, %d blocked tiles.\n", len(closures), n)
	}
	if len(s.Disruptions) > 0 || len(s.Forecast) > 0 {
		var live, ahead []string
		for _, d := range s.Disruptions {
			live = append(live, fmt.Sprintf("%s until tick %d", d.Kind, d.EndTick))
		}
		for _, d := range s.Forecast {
			ahead = append(ahead, fmt.Sprintf("%s starts tick %d, ends %d", d.Kind, d.StartTick, d.EndTick))
		}
		fmt.Fprintf(&b, "Disruptions active: %s. Forecast: %s. A storm raises ground step cost and battery drain, an outage stops charging in its district, a festival raises one district's demand, a strike stops one kitchen.\n", orNone(strings.Join(live, ", ")), orNone(strings.Join(ahead, ", ")))
	}
	if len(s.Offers) > 0 {
		b.WriteString("Contract offers (bonus only if the target is met by month end, penalty otherwise):\n")
		for _, o := range s.Offers {
			fmt.Fprintf(&b, "- %s %s; window ends tick %d\n", o.ID, contractTerms(o), o.OfferUntilTick)
		}
	}
	if len(s.Contracts) > 0 {
		b.WriteString("Active contracts:\n")
		for _, o := range s.Contracts {
			fmt.Fprintf(&b, "- %s %s; delivered %d, on time %d, outcomes %d, failures %d, settles tick %d\n",
				o.ID, contractTerms(o), o.Delivered, o.OnTime, o.Outcomes, o.Failures, o.EndTick)
		}
	}
	if churned := s.ChurnedCustomers(); len(churned) > 0 {
		price := "unknown"
		if winBackPrice > 0 {
			price = fmt.Sprintf("$%d", winBackPrice)
		}
		fmt.Fprintf(&b, "Churned customers (win-back price %s; cash $%.0f):", price, s.Ledger.Money)
		for _, c := range churned {
			sat := "?"
			if c.Satisfaction != nil {
				sat = fmt.Sprintf("%.0f", *c.Satisfaction)
			}
			fmt.Fprintf(&b, " %s %q (satisfaction %s, no orders until tick %d)", c.ID, c.Name, sat, c.ChurnedUntil)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func orderTerms(s *Snapshot, o Order) string {
	terms := fmt.Sprintf("kind %s, ready tick %d", o.Kind, o.ReadyTick)
	if o.SpoilTick != nil {
		terms += fmt.Sprintf(", last safe cold delivery tick %d (%d ticks)", *o.SpoilTick, *o.SpoilTick-s.Tick)
	}
	if o.BatchID != nil && *o.BatchID != "" {
		var ids []string
		boxes := 0
		for _, member := range s.assignmentOrders(o) {
			ids = append(ids, member.ID)
			boxes += member.Quantity
		}
		terms += fmt.Sprintf(", atomic batch %s: reserve %d boxes for members %v", *o.BatchID, boxes, ids)
	}
	return terms
}

// rewardLine quotes the on-time payout using this order's district multiplier.
// A late delivery applies its late-pay multiplier as well.
func rewardLine(o Order) string {
	if m := o.PayMultiplier; m != 1 {
		return fmt.Sprintf("reward $%.0f, pays $%.0f at district pay x%.2f", o.Reward, o.Reward*m, m)
	}
	return fmt.Sprintf("reward $%.0f", o.Reward)
}

func pausedWord(paused bool) string {
	if paused {
		return "paused (planning is free)"
	}
	return "running"
}

func writeEconomy(b *strings.Builder, e *Economy) {
	if e == nil {
		b.WriteString("Economy inactive: no operating-cost estimates; use each car's server resale quote.\n")
		return
	}
	fmt.Fprintf(b, "Economy: estimated daily $%.0f, monthly $%.0f; next billing tick %d.", e.DailyCostEstimate, e.MonthlyCostEstimate, e.NextBillingTick)
	if e.RunwayMonths != nil {
		fmt.Fprintf(b, " Cash runway %.2f months.", *e.RunwayMonths)
	}
	b.WriteString("\n")
	for _, c := range e.CarCosts {
		fmt.Fprintf(b, "  %s: wage $%.0f/day, maintenance $%.0f/moved day, odometer %d, quoted sale $%d.\n", c.CarID, c.WagePerDay, c.MaintenancePerDay, c.Odometer, c.SaleValue)
	}
}

// orNone keeps the prose readable when a section has no live entries.
func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
