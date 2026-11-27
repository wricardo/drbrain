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
	Stance          string       // expand | serve | conserve | recover
	FleetTarget     int          // fleet size to hold; 0 keeps the current size
	BuyClass        string       // "" or scooter|van|truck
	TakeOrders      []string     // orders Jev accepted, most confident first
	SellCar         string       // "" or car id
	BuildOption     *BuildOption // quoted infrastructure kind and coordinates
	BuyTier         bool         // buy the next tier's licence
	AcceptContract  string       // contract offer id, "" for none
	WinBackCustomer string       // churned customer id, "" for none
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
	fleet := "keep"
	if d.FleetTarget > 0 {
		fleet = strconv.Itoa(d.FleetTarget)
	}
	return fmt.Sprintf("stance=%s fleet=%s buy=%s take=%s sell=%s build=%s tier=%t contract=%s winback=%s urgent=%t bottleneck=%t",
		d.Stance, fleet, or(d.BuyClass), or(strings.Join(d.TakeOrders, ",")), or(d.SellCar), spot, d.BuyTier, or(d.AcceptContract), or(d.WinBackCustomer), d.Urgent, d.Bottleneck)
}

const maxTakeQuestions = 16
const maxSellChoices = 8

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
	d := &Decision{Stance: "serve", FleetTarget: len(s.Cars)}

	if c, err := ChoiceOf(res, "stance"); err == nil {
		switch c.Choice {
		case "expand", "serve", "conserve", "recover":
			d.Stance = c.Choice
		}
		d.Notes = append(d.Notes, fmt.Sprintf("stance=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
	}

	// The fleet target is the only answer with memory: it is read before the
	// buy and sell questions, and a trade that does not move the fleet toward
	// it is dropped. Without it the two answers oscillate — a car between jobs
	// reads as surplus on one snapshot and as a shortage on the next — and the
	// player pays 30% on every flip.
	if c, err := ChoiceOf(res, "fleet_target"); err == nil {
		switch {
		case c.Choice == "keep":
			d.Notes = append(d.Notes, fmt.Sprintf("fleet target keep(%d) p=%.2f", len(s.Cars), c.Prob(c.Choice)))
		default:
			if n, perr := strconv.Atoi(c.Choice); perr == nil && n > 0 {
				d.FleetTarget = n
				d.Notes = append(d.Notes, fmt.Sprintf("fleet target %d p=%.2f", n, c.Prob(c.Choice)))
			}
		}
	}
	fleet.setTarget(d.FleetTarget)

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

	// The answer is the decision. Jev's probability is a diagnostic, not a
	// veto: only an impossible answer (locked class, recover stance) is
	// dropped, and execution re-checks what the game can actually refuse.
	if c, err := ChoiceOf(res, "buy_class"); err == nil && c.Choice != "none" {
		cls := s.ClassByName(c.Choice)
		switch {
		case cls == nil || !cls.Unlocked:
			d.Notes = append(d.Notes, fmt.Sprintf("buy=%s ignored (locked/unknown)", c.Choice))
		case d.Stance == "recover":
			d.Notes = append(d.Notes, "buy dropped: recover stance")
		default:
			d.BuyClass = c.Choice
			d.Notes = append(d.Notes, fmt.Sprintf("buy=%s p=%.2f", c.Choice, c.Prob(c.Choice)))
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

	// A tier licence is permanent and makes the city harder: same bar as a
	// purchase, and never while recovering. A tier the council is about to
	// force at no lower a price is bought regardless of the answer.
	switch {
	case councilImminent(s, nextTicks):
		if _, ok := tierAllowed(s, d.Stance); ok {
			d.BuyTier = true
			d.Notes = append(d.Notes, "tier: council applies it this chunk at no lower a price, buying first")
		}
	default:
		if v, p, err := NoulOf(res, "buy_tier"); err == nil {
			switch {
			case !v:
				d.Notes = append(d.Notes, fmt.Sprintf("tier=no p=%.2f", p))
			case d.Stance == "recover":
				d.Notes = append(d.Notes, fmt.Sprintf("tier=yes dropped: recover stance p=%.2f", p))
			default:
				d.BuyTier = true
				d.Notes = append(d.Notes, fmt.Sprintf("tier=yes p=%.2f", p))
			}
		}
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

	// A sale is irreversible: the answer stands, and the planner still refuses
	// cargo, assignments and the last car.
	if c, err := ChoiceOf(res, "sell_car"); err == nil && c.Choice != "none" {
		ok, note := resolveSell(c.Choice, d.BuyClass, s)
		d.Notes = append(d.Notes, note)
		if ok {
			d.SellCar = c.Choice
		}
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

// resolveSell decides whether Jev's sale answer stands, returning the reason
// for the note. The answer is the decision: only an unknown car or a
// contradicting same-cycle purchase drops it. The remaining planner refusals
// (cargo, live assignment, last car, cooldowns) are rechecked at execution time.
func resolveSell(choice, buyClass string, s *Snapshot) (bool, string) {
	switch {
	case s.CarByID(choice) == nil:
		return false, fmt.Sprintf("sell=%s ignored (unknown car)", choice)
	case buyClass != "":
		return false, fmt.Sprintf("sell=%s dropped: buy=%s this cycle", choice, buyClass)
	}
	return true, fmt.Sprintf("sell=%s", choice)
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
		"fleet_target": Choice{
			Instructions: "How many cars should the fleet hold over the next ~150 ticks? The fleet moves at most one car per cycle toward your target. When economy is active, holding incurs wages (reduced by the configured parked share at depots), maintenance on moved days, and configured rents. Sales use the quoted value, including configured mileage aging. Choose keep unless a shortage or surplus will last.",
			Criteria:     targetCriteria(s, an),
		},
		"buy_class": Choice{
			Instructions: "Which vehicle class, if any, should be bought at the depot right now? Only used when the fleet target is above the current size. Buy when pending orders cannot be carried by any current car (boxes) or when idle orders exceed what the fleet can serve, and cash above a small reserve covers the price. Truck capacity is only useful when large orders exist.",
			Criteria:     buyCriteria(s, an),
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
				id, o.Quantity, o.ItemName, o.KitchenName, o.CustomerName, o.District, rewardLine(o), o.TicksLeft, orderTerms(s, o), f.A.CarID, f.A.Ticks, f.A.ChargeStops, pressure),
		}
	}
	// A sale is offered only while the fleet is above the target Jev set last
	// cycle. The target is a ~150-tick commitment answered in the same request,
	// so this cycle's answer cannot gate this cycle's question; the one-cycle
	// lag is the price of not asking Jev twice per decision.
	if fleet.wantsFewer(len(s.Cars)) {
		qs["sell_car"] = Choice{
			Instructions: "Which car, if any, should be sold now? You set the fleet target below its current size. Use the quoted sale value and operating costs, not a fixed resale percentage. Never sell a car carrying cargo or holding an order; prefer sustained low utilization. Choose none when the fleet is fully used.",
			Criteria:     sellCriteria(s, fleet, an),
		}
	}
	if q, ok := tierQuestion(s); ok {
		qs["buy_tier"] = q
	}
	if len(s.BuildOptions) > 0 {
		crit := map[string]string{"none": "Do not build infrastructure this cycle."}
		for _, option := range s.BuildOptions {
			crit[option.key()] = fmt.Sprintf("Build %s at (%d,%d) for the server-quoted $%d. %s",
				option.Kind, option.P.X, option.P.Y, option.Price, option.Benefit)
		}
		qs["build"] = Choice{
			Instructions: fmt.Sprintf("Which infrastructure should be built now, if any? Choose a quoted kind and coordinate only when its benefit justifies the upfront price and configured monthly rent. Roads and bridges connect routes; depots add free charging bays; charging hubs serve multiple cars. Charger charging costs $%d per tick; the purchase depot has %d bays. Cash is $%.0f. Never build speculatively while recovering.",
				rates.Price, depotBays(s), s.Ledger.Money),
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
	return qs, takes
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

// maxFleetTarget caps the fleet sizes offered to Jev.
const maxFleetTarget = 10

// targetCriteria offers fleet sizes as a value to hold rather than a per-cycle
// reaction. Churn came from answering buy and sell independently: a car that
// just delivered has no live order yet and reads as surplus, while the next
// snapshot reads as short. A target survives that gap.
func targetCriteria(s *Snapshot, an *Analysis) map[string]string {
	pending, inFlight, blocked := len(s.PendingOrders()), 0, 0
	for _, o := range s.OpenOrders {
		if o.State == "ASSIGNED" || o.State == "PICKED_UP" {
			inFlight++
		}
	}
	for _, f := range an.Facts {
		if !f.A.OK {
			blocked++
		}
	}
	cap := 0
	for _, c := range s.Cars {
		cap += c.Capacity
	}
	avg := 0
	if len(s.Cars) > 0 {
		avg = cap / len(s.Cars)
	}
	out := map[string]string{
		"keep": fmt.Sprintf("Hold the fleet at %d cars (current size, %d boxes): %d in flight, %d pending, %d unservable as the fleet stands.",
			len(s.Cars), cap, inFlight, pending, blocked),
	}
	for n := 1; n <= maxFleetTarget; n++ {
		if n == len(s.Cars) {
			continue
		}
		verb := "buy one car and hold there"
		if n < len(s.Cars) {
			verb = "sell one car and hold there"
		}
		out[strconv.Itoa(n)] = fmt.Sprintf("%d cars: %s; about %d boxes at the current mix; %d in flight, %d pending, %d unservable now.",
			n, verb, avg*n, inFlight, pending, blocked)
	}
	return out
}

func buyCriteria(s *Snapshot, an *Analysis) map[string]string {
	out := map[string]string{"none": "Do not buy a vehicle this cycle."}
	classes := append([]Class(nil), s.CarClasses...)
	sort.SliceStable(classes, func(i, j int) bool { return classes[i].Price < classes[j].Price })
	for _, c := range classes {
		if !c.Unlocked {
			continue
		}
		afford := "not affordable"
		if c.Affordable || s.Ledger.Money >= c.Price {
			afford = "affordable"
		}
		out[c.ClassName] = fmt.Sprintf("%s: $%.0f, carries %d boxes, battery %d, %s (cash $%.0f); would make %d currently unservable pending orders servable",
			c.ClassName, c.Price, c.Capacity, c.MaxBattery, afford, s.Ledger.Money, an.ClassUnlocks[c.ClassName])
	}
	return out
}

// sellCriteria offers every car a sale could legally take. Cars carrying cargo
// or holding a live order are omitted because the engine refuses to sell them;
// everything else is Jev's to sell, annotated with the facts that make the call
// — age, idle time, and whether the rest of the fleet could still serve a
// pending order without it. The planner states the warning; it does not refuse
// the answer.
func sellCriteria(s *Snapshot, fleet *fleetLedger, an *Analysis) map[string]string {
	out := map[string]string{"none": "Do not sell a vehicle this cycle."}
	if len(s.Cars) <= 1 {
		return map[string]string{"none": "Only one car exists; selling it would leave no fleet."}
	}
	n := 0
	for _, car := range s.Cars {
		if n >= maxSellChoices {
			break
		}
		if car.Load > 0 || len(s.LiveOrdersFor(car.ID)) > 0 {
			continue
		}
		age := ""
		if at, ok := fleet.bought[car.ID]; ok {
			age = fmt.Sprintf(", owned %d ticks", s.Tick-at)
		}
		idleNote := ""
		if idle := fleet.idleFor(car.ID, s.Tick); idle >= 0 {
			idleNote = fmt.Sprintf(", idle %d ticks", idle)
		}
		refund := fmt.Sprintf(", quoted sale $%d", car.ResaleValue)
		if s.Economy != nil {
			for _, cost := range s.Economy.CarCosts {
				if cost.CarID == car.ID {
					refund = fmt.Sprintf(", quoted sale $%d, wage $%.0f/day, maintenance $%.0f/moved day, odometer %d", cost.SaleValue, cost.WagePerDay, cost.MaintenancePerDay, cost.Odometer)
					break
				}
			}
		}
		warn := ""
		if why, harms := an.sellHarms(s, car.ID); harms {
			warn = ", warning: " + why
		}
		out[car.ID] = fmt.Sprintf("%s %s at (%d,%d), battery %d/%d, state %s%s%s%s%s",
			car.ID, car.ClassName, car.X, car.Y, car.Battery, car.MaxBattery, car.State, age, idleNote, refund, warn)
		n++
	}
	if len(out) == 1 {
		out["none"] = "No car can be sold: every car is carrying cargo or holds a live order."
	}
	return out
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
				o.ID, o.Quantity, o.KitchenName, o.CustomerName, o.District, rewardLine(o), o.TicksLeft, orderTerms(s, o), verdict)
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
		fmt.Fprintf(&b, "Charging: depot %d battery/tick, free%s; standalone chargers %d battery/tick at $%d/tick; %d chargers on the map.\n",
			rates.Depot, bays, rates.Charger, rates.Price, len(s.City.Chargers))
	}
	b.WriteString(tierState(s))
	if infra := s.Infrastructure; infra != nil {
		fmt.Fprintf(&b, "Infrastructure: enabled=%t; allowed kinds %s; current scaled prices charger $%d, road ground $%d, road demolition $%d, bridge $%d, depot $%d, charging hub $%d; charger limit %d, hub levels per depot %d. Exact tile price and validity come from build quotes.\n",
			infra.Enabled, strings.Join(infra.AllowedKinds, ", "), infra.Prices.Charger, infra.Prices.RoadGround,
			infra.Prices.RoadDemolish, infra.Prices.Bridge, infra.Prices.Depot, infra.Prices.ChargingHub,
			infra.Limits.Chargers, infra.Limits.HubLevels)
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
