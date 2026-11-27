package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// prompt.go renders what the LLM reads. The system message is the game's rules
// and the plan contract plus the static city; it changes only when a tier
// reveals new ground, so the provider can cache it across turns. The user
// message is this turn: the ledger, what happened, the fleet, the open orders
// with the planner's estimates, and the LLM's own notebook and recent turns.

const systemRules = `You run a delivery company in a tick-based city simulation and you make every business decision: which car serves which order, when to move an order to another car, which vehicles to buy or sell, where to build infrastructure, when to buy a tier licence, and when to look at the company again.

A harness carries out your plan with manual queues: it routes each car through the orders you gave it (shortest paths, charging stops when the battery needs them), parks a car with no orders on a depot, and tows a car that runs out of battery away from any charger. The game also offers purchasable route-planner and dispatcher licences, but this player's actions do not buy or configure them. Manual queues override auto-run and clear server stops. An order you never assign is not served by this manual planner.

THE GAME
- The world advances one tick at a time. A car moves at most one tile per tick and spends its class's step cost in battery per step (ground tiles cost one more). x grows east, y grows south.
- A customer raises an order with a kind, N boxes, a kitchen readyTick and a delivery deadline. Kind weights and size limits are pressure curves in the config, not fixed quantity bands. Assign it to a car; pickup is automatic only once readyTick is reached, then dropoff is automatic at the customer. A car may hold several orders at once if all their boxes fit its capacity.
- An on-time delivery pays reward x that order's district pay multiplier. A late one pays a reduced share. An order that expires pays nothing and charges a fine.
- Reputation is the aggregate score from the city's rolling on-time delivery rate, for display only; it does not set pay. When district reputation is unlocked, each order's pay multiplier comes from its district's rolling on-time rate; otherwise its multiplier is 1. Late deliveries and expiries count as failures in those rates.
- First assignment re-quotes ordinary orders from that car's position (only extends); moving them later keeps the deadline. SCHEDULED orders are different: readyTick is a future appointment and their promised deadline is fixed, never extended by assignment. The harness waits at kitchens until ready.
- EXPRESS loses its premium when late, in addition to ordinary late-pay reduction and configured extra satisfaction loss. VIP eligibility depends on configured district rate and customer satisfaction; on-time bonuses and expiry penalties use its specialized terms.
- COLD can only be assigned to a car with no carried boxes. While carrying cold cargo the car cannot accept assignments or pick up anything else; deliver it directly first. spoilTick is the LAST SAFE delivery tick, inclusive: delivery at spoilTick succeeds; arrival strictly later SPOILS, pays nothing and incurs failure/fine. A pending cold timer starts at pickup; unknown configuration is not a promise of safety.
- BATCH members are one atomic assign/unassign action, named by the listed representative order ID. All uncollected members go to the same car and need their TOTAL boxes reserved together. After any member is collected or delivered the batch remains bound to its original car. Each member keeps its own deadline; the completion bonus requires every member on time. Do not issue separate actions for siblings.
- Active modifiers are live rules with stack counts and descriptions; include them in decisions rather than assuming the base city is unchanged.
- When economy is enabled, daily wages are reduced to the configured parked share on depots; maintenance grows with mileage and is charged on moved days. Monthly rent applies to extra depots and purchased chargers as configured. Depot charging is free (limited bays); standalone charging bills per tick. Stranded cars are towed for a fee.
- Selling pays the server's quoted sale value, with configured mileage aging when enabled (starter cars sell for $0). Cars carrying boxes or holding orders and the last car cannot be sold.
- Tiers open districts, customers, kitchens, chargers and depot bays, and raise demand, rewards and deadline pressure. Buy the next tier's licence once it is eligible, or the council applies it at its due tick (sometimes for a fee).
- With credit configured and unlocked, standard runs can spend down to the negative credit limit, owe monthly interest, and go bankrupt at a month boundary below that limit. Relaxed mode disables interest and bankruptcy. Without active credit, purchases remain cash-limited. Follow live affordability and risk quotes, not an invented spending budget.
- TRIAGE: declining is a real action. A declined order pays no fine but costs its customer satisfaction; an expired order also pays no reward, fines you, and costs the district's rolling rate more. Decline what no car can deliver on time, what pays less than the marginal cost of serving it, or what would make a committed order late. A batch declines as one atomic group.
- SATISFACTION: every outcome moves the individual customer's score. Low satisfaction slows that customer's order rate; below the churn threshold it stops ordering for a window. A churned customer can be bought back at the configured win-back price. Declines, expiries and spoiled cargo hurt more than a late delivery.
- CONTRACTS: each month a few offers appear with a short acceptance window. A contract pays its bonus only if its target is met by month end and charges a penalty otherwise (or per failure for some kinds). Accept only what your fleet and districts can actually deliver; an unfunded target is a guaranteed loss.
- RETIRING: you may end the run deliberately. The final score is banked and every later mutation fails with GAME_OVER. Retire only when the score can no longer improve, for example when bankruptcy is certain and further play only risks it.

HOW A TURN WORKS
- The clock is paused while you decide. Thinking costs no game time.
- You get the TURN: ledger and month report, what happened since your last turn, the results of your last actions, your notebook, your recent turns and their outcomes, the fleet with each car's planned tour, every open order with the planner's estimate for each car and for a freshly bought car of each class, infrastructure routing hints, and the tier ladder.
- An estimate is "ETA n": ticks until that car would deliver the order if it took it now, charging stops included. "on time" means ETA plus 2 ticks of slack beats the deadline. "makes ord_X late" means taking it would push that car's order ord_X past its deadline. Estimates ignore traffic and closures that start later.
- Reply with one JSON plan:
  read: one or two sentences on the situation and what the plan does.
  assign: [{order, car}]. Use the listed atomic action ID for a batch, once for the whole group. car may be new_<class>: the car this turn's purchase of that class creates. Moving ASSIGNED work releases its entire uncollected group first; collected cargo cannot move.
  unassign: atomic action IDs to release back to waiting (all uncollected batch members together).
  decline: atomic action IDs to settle permanently as declined (all uncollected batch members together). Declining frees the car for this turn's work, pays no fine, and costs less than an expiry.
  buy: vehicle classes to buy at the depot, in order.
  sell: cars to sell.
  build: [{kind, x, y}], or []. kind is CHARGER, ROAD, BRIDGE, DEPOT or CHARGING_HUB. Choose revealed coordinates from the city map; hints are not exhaustive. The server validates each build and computes its pressure-adjusted price. ROAD converts ground/building to road; BRIDGE crosses water with opposite passable neighbors; DEPOT uses a road tile; CHARGING_HUB upgrades an existing depot by two charging bays. Entity tiles cannot be replaced. Follow live infrastructure limits; never infer legality or cost from a routing hint.
  buy_tier: true to buy the next tier's licence now.
  win_back: churned customer IDs to recover at the configured price.
  accept_contract: contract offer IDs to accept (each offer only exists inside its acceptance window).
  retire: true to end the run now and bank the final score; irreversible.
  wake_in_ticks: how long to let the clock run before your next turn.
  wake_on: events that end the wait early.
  notebook: your notes for the next turn (plans, lessons, things to watch); it replaces the previous notebook.
  A field with nothing to name this turn is left out of the schema; reply with the fields that exist.
- Actions run in this order: sell, tier, buy, build, decline, unassign, assign, win_back, accept_contract, retire. Each one succeeds or is refused on its own; refusals come back next turn in the game's own words.
- Wake events: new_order (a customer raised an order), delivery (an order was delivered), expiry (an order expired or spoiled), car_free (a car finished its last order), low_battery (a car fell below 25%), late_risk (an assigned order is now estimated late), closure (a disruption was announced, started or ended), tier (a tier became eligible, was announced, forced or applied), contract (an offer appeared or a contract settled), churn (a customer churned or returned), bankruptcy (the run is heading below its credit limit). A car that ran out of battery always wakes you.
- Every turn is a paid model call. The game clock does not care how often you look, but the operator's budget does: wake for what you would act on.`

// staticCity is the cached part of the city: economy, classes, depots,
// kitchens, the customers on revealed ground and the tier ladder. Placed
// chargers, closures and anything else that moves during play are in the turn.
func staticCity(s *Snapshot, rules *CityRules) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CITY %s (%s), %dx%d tiles.\n", s.City.Name, s.City.ID, s.City.Width, s.City.Height)
	if rules != nil {
		o := rules.Orders
		fmt.Fprintf(&b, "Pay: on time reward x the order's district pay multiplier; late %.0f%% of that; expired: fine of the item's base reward / %d. Aggregate reputation is display-only.\n",
			o.LatePayMultiplier*100, max(o.ExpireFineDivisor, 1))
		var items []string
		for id, base := range o.RewardBase {
			name := rules.Items[id]
			if name == "" {
				name = id
			}
			items = append(items, fmt.Sprintf("%s $%d", name, base))
		}
		sort.Strings(items)
		fmt.Fprintf(&b, "Rewards before kind pay multiplier: item base %s x pressure reward multiplier x (%.3g + %.3g x quantity), plus $%d per route tile, then kind pay multiplier. Live reward already includes these factors.\n",
			strings.Join(items, ", "), o.RewardBulkBase, o.RewardBulkPerBox, o.DistanceBonusPerTile)
		f := rules.Fleet
		fmt.Fprintf(&b, "Tow: $%d per tile, at least $%d. Accounting month: %d ticks.\n", f.TowFeePerTile, f.TowFeeMin, rules.TicksPerMonth)
		if e := rules.Economy; e != nil {
			fmt.Fprintf(&b, "Configured economy (applies when snapshot economy is present): day %d ticks; parked wage share %.2f; monthly rent $%d per extra depot, $%d per purchased charger; resale share %.2f, floor %.2f, life factor %.2f. Use live sale quotes.\n", e.BillingDayTicks, e.ParkedWageShare, e.DepotRentPerMonth, e.ChargerRentPerMonth, e.ResaleShare, e.ResaleFloor, e.ResaleLifeFactor)
		}
	}
	if rules == nil {
		b.WriteString("Charging config unavailable: route calculations assume depot and standalone rates; charging fees and purchase terms are unknown.")
	} else {
		if sa := rules.Satisfaction; sa != nil && sa.WinBackPrice > 0 {
			fmt.Fprintf(&b, "Satisfaction: churn below %.0f for %d ticks; win-back $%d returns a churned customer at %d. Tipping up to %.0f%% of reward as satisfaction rises.", sa.ChurnBelow, sa.ChurnTicks, sa.WinBackPrice, sa.ReturnSatisfy, sa.TipMax*100)
			if sa.FrequencyAtZero > 0 && sa.FrequencyAt100 > 0 {
				fmt.Fprintf(&b, " Order frequency multiplier runs %.2f at satisfaction 0 to %.2f at 100.", sa.FrequencyAtZero, sa.FrequencyAt100)
			}
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "Charging: depot +%d battery/tick free; standalone charger +%d/tick at $%d/tick.", rates.Depot, rates.Charger, rates.Price)
	}

	b.WriteString("\n")
	if rules != nil && rules.Infrastructure != nil {
		i := rules.Infrastructure
		fmt.Fprintf(&b, "Infrastructure configured: enabled=%v; charger limit %d; hub levels per depot %d. Base prices before pressure (not current quotes): ", i.Enabled, i.Limits.Chargers, i.Limits.HubLevels)
		var prices []string
		for kind, price := range i.Prices {
			prices = append(prices, fmt.Sprintf("%s $%d", kind, price))
		}
		sort.Strings(prices)
		fmt.Fprintf(&b, "%s. Actual validity and cost come only from server build quotes.\n", strings.Join(prices, ", "))
	}

	b.WriteString("Vehicle classes:\n")
	for _, c := range s.CarClasses {
		cost := ""
		if rules != nil && rules.Economy != nil {
			if cls, ok := rules.CarClasses[c.ClassName]; ok {
				cost = fmt.Sprintf(", configured wage $%d/day, base maintenance $%d/moved day, aging %d steps", cls.WagePerDay, cls.MaintenancePerDay, cls.AgingSteps)
			}
		}
		fmt.Fprintf(&b, "- %s: $%.0f, %d boxes, battery %d, %d battery per step%s\n", c.ClassName, c.Price, c.Capacity, c.MaxBattery, max(c.StepCost, 1), cost)
	}
	b.WriteString("Depots (cars are bought here):\n")
	for _, d := range s.City.Depots {
		bays := "no bay limit"
		if d.ChargeSlots > 0 {
			bays = fmt.Sprintf("%d charging bays", d.ChargeSlots)
		}
		fmt.Fprintf(&b, "- %s (%d,%d), %s\n", strings.TrimSpace(d.ID+" "+d.Name), d.X, d.Y, bays)
	}
	menus := map[string][]string{}
	if rules != nil {
		for _, k := range rules.Kitchens {
			menus[k.ID] = k.Menu
		}
	}
	b.WriteString("Kitchens on the open map:\n")
	for _, k := range s.City.Kitchens {
		if !revealed(s, k.X, k.Y) {
			continue
		}
		menu := ""
		if m := menus[k.ID]; len(m) > 0 {
			menu = ", serves " + itemNames(rules, m)
		}
		fmt.Fprintf(&b, "- %s %s (%d,%d)%s\n", k.ID, k.Name, k.X, k.Y, menu)
	}
	if cs := revealedCustomers(s, rules); len(cs) > 0 {
		b.WriteString("Customers on the open map (how often each raises an order):\n")
		for _, c := range cs {
			fmt.Fprintf(&b, "- %s %s (%d,%d) wants %s about every %d±%d ticks\n",
				c.ID, c.Name, c.Pos.X, c.Pos.Y, itemNames(rules, c.Demands), c.Interval, c.Jitter)
		}
	}
	if len(s.Tiers) > 0 {
		b.WriteString("Tier ladder:\n")
		for _, t := range s.Tiers {
			fee := ""
			if share, ok := tierFeeShare[t.ID]; ok && share > 0 {
				fee = fmt.Sprintf(", council fee %.0f%% of the licence", share*100)
			}
			fmt.Fprintf(&b, "- %d %q: licence $%d%s. %s\n", t.Index, t.Title, t.LicensePrice, fee, t.Description)
		}
	}
	return b.String()
}

// revealedCustomers lists the authored customers whose tile is not hidden.
func revealedCustomers(s *Snapshot, rules *CityRules) []AuthoredCustomer {
	var out []AuthoredCustomer
	for _, c := range rules.customers() {
		if revealed(s, c.Pos.X, c.Pos.Y) {
			out = append(out, c)
		}
	}
	return out
}

// revealed reports whether a tile is on the map and not hidden ('?').
func revealed(s *Snapshot, x, y int) bool {
	return y >= 0 && y < len(s.City.Rows) && x >= 0 && x < len(s.City.Rows[y]) && s.City.Rows[y][x] != '?'
}

func itemNames(rules *CityRules, ids []string) string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = id
		if rules != nil && rules.Items[id] != "" {
			names[i] = rules.Items[id]
		}
	}
	return strings.Join(names, ", ")
}

// tierFeeShare maps tier id to the council's fee as a share of the licence.
var tierFeeShare = map[string]float64{}

// TurnInput is everything one turn's text is built from.
type TurnInput struct {
	Turn   int
	S      *Snapshot
	Menu   *Menu
	Mem    *Memory
	Events []Event
	Since  int    // tick the events start at
	Woke   string // why this turn started
	Rules  *CityRules
}

// maxEventLines caps the event digest; the rest are counted.
const maxEventLines = 15

// ignoredEvents are feed rows with nothing in them a decision needs: the
// harness's own steps and pickups (the tour shows them). Order spawns are no
// longer emitted at all, and a spawn is a snapshot fact rather than a feed row.
var ignoredEvents = map[string]bool{"car_moved": true, "car_blocked": true, "order_picked_up": true}

func turnText(in TurnInput) string {
	s, m, mem := in.S, in.Menu, in.Mem
	var b strings.Builder
	fmt.Fprintf(&b, "TURN %d, tick %d. %s\n", in.Turn, s.Tick, in.Woke)

	l := s.Ledger
	fmt.Fprintf(&b, "\nLEDGER\nCash $%.0f (earned $%.0f lifetime). Aggregate reputation %.2f (display-only; pay varies by order's district), on-time streak %d.\n",
		l.Money, l.MoneyEarned, l.Reputation, l.OnTimeStreak)
	fmt.Fprintf(&b, "Orders: %d raised, %d delivered on time, %d late, %d expired. Tows %d ($%.0f). Operations paid $%.0f.\n",
		l.OrdersSpawned, l.Deliveries, l.LateDeliveries, l.ExpiredOrders, l.Tows, l.TowFees, l.OperationsPaid)
	writeEconomy(&b, s.Economy)
	var mechanics *MechanicRules
	if in.Rules != nil {
		mechanics = &in.Rules.MechanicRules
	}
	writeMechanics(&b, s, mechanics)
	if len(s.Modifiers) > 0 {
		raw, _ := json.Marshal(s.Modifiers)
		fmt.Fprintf(&b, "Active modifiers (structured): %s\n", raw)
	}
	if len(s.Batches) > 0 {
		raw, _ := json.Marshal(s.Batches)
		fmt.Fprintf(&b, "Batch progress (structured): %s\n", raw)
	}
	if len(s.ContractOffers) > 0 {
		b.WriteString("CONTRACT OFFERS (accept inside their window; bonus only if the target is met by month end, penalty otherwise):\n")
		for _, o := range s.ContractOffers {
			fmt.Fprintf(&b, "- %s [%s] %s", o.ID, o.Kind, contractTerms(o))
			if left := o.OfferUntilTick - s.Tick; left > 0 {
				fmt.Fprintf(&b, "; accept within %d ticks", left)
			}
			b.WriteString("\n")
		}
	}
	if len(s.ActiveContracts) > 0 {
		b.WriteString("ACTIVE CONTRACTS:\n")
		for _, o := range s.ActiveContracts {
			fmt.Fprintf(&b, "- %s [%s] %s; progress delivered %d on time %d of %d outcomes, %d failure(s), settle tick %d\n",
				o.ID, o.Kind, contractTerms(o), o.Delivered, o.OnTime, o.Outcomes, o.Failures, o.EndTick)
		}
	}
	if churned := s.ChurnedCustomers(); len(churned) > 0 {
		price := -1
		if in.Rules != nil && in.Rules.Satisfaction != nil {
			price = in.Rules.Satisfaction.WinBackPrice
		}
		if price > 0 {
			fmt.Fprintf(&b, "CHURNED CUSTOMERS (win-back $%d each; cash $%.0f):", price, l.Money)
		} else {
			b.WriteString("CHURNED CUSTOMERS (win-back price unknown; configuration unavailable):")
		}
		for _, c := range churned {
			sat := "?"
			if c.Satisfaction != nil {
				sat = fmt.Sprintf("%.0f", *c.Satisfaction)
			}
			fmt.Fprintf(&b, " %s %q (satisfaction %s, until tick %d)", c.ID, c.Name, sat, c.ChurnedUntil)
		}
		b.WriteString("\n")
	}
	for i, mo := range l.Months {
		label := "This month"
		if i > 0 {
			label = "Last month"
		}
		var cats []string
		for _, c := range mo.Categories {
			if c.Income > 0 {
				cats = append(cats, fmt.Sprintf("%s +$%d", strings.ToLower(c.Category), c.Income))
			}
			if c.Expenses > 0 {
				cats = append(cats, fmt.Sprintf("%s -$%d", strings.ToLower(c.Category), c.Expenses))
			}
		}
		fmt.Fprintf(&b, "%s (month %d from tick %d): net %+d (%s).\n", label, mo.Index, mo.StartTick, mo.Net, orNone(strings.Join(cats, ", ")))
	}
	if d := mem.demandLine(s, 300); d != "" {
		b.WriteString(d + "\n")
	}

	b.WriteString("\nSINCE YOUR LAST TURN\n")
	n := 0
	for _, e := range in.Events {
		if ignoredEvents[e.Type] {
			continue
		}
		if n == maxEventLines {
			n++
			continue
		}
		if n < maxEventLines {
			fmt.Fprintf(&b, "- tick %d %s: %s\n", e.Tick, e.Type, e.Message)
		}
		n++
	}
	if n > maxEventLines {
		fmt.Fprintf(&b, "- ... %d more events\n", n-maxEventLines)
	}
	if n == 0 {
		b.WriteString("- nothing notable\n")
	}

	if len(mem.LastResults) > 0 {
		b.WriteString("\nRESULTS OF YOUR LAST ACTIONS\n")
		for _, r := range mem.LastResults {
			fmt.Fprintf(&b, "- %s\n", r)
		}
	}
	fmt.Fprintf(&b, "\nYOUR NOTEBOOK\n%s\n", orNone(mem.Notebook))
	if len(mem.Turns) > 0 {
		b.WriteString("\nYOUR RECENT TURNS (oldest first)\n")
		for _, t := range mem.Turns {
			fmt.Fprintf(&b, "- %s\n", t)
		}
	}

	pl := map[string]CarPL{}
	for _, c := range l.CarPL {
		pl[c.CarID] = c
	}
	fmt.Fprintf(&b, "\nFLEET (%d cars)\n", len(s.Cars))
	g := newGrid(s)
	for _, c := range s.Cars {
		fmt.Fprintf(&b, "- %s %s at (%d,%d): battery %d/%d, boxes %d/%d, %s%s",
			c.ID, c.ClassName, c.X, c.Y, c.Battery, c.MaxBattery, c.Load, c.Capacity, strings.ToLower(c.State), where(s, c))
		if here := (Point{X: c.X, Y: c.Y}); g.charges(here) && c.Battery < c.MaxBattery {
			fmt.Fprintf(&b, ", full in about %d ticks if it stays", ceilDiv(c.MaxBattery-c.Battery, g.rateAt(here)))
		}
		if p, ok := pl[c.ID]; ok {
			fmt.Fprintf(&b, ", lifetime net %+d", p.Net)
		}
		fmt.Fprintf(&b, ", resale $%d, server auto-run %t, stops %v (manual planner overrides these)", c.ResaleValue, c.AutoRun, c.Stops)
		if c.ChargeDue > 0 {
			fmt.Fprintf(&b, ", charging bill $%d open", c.ChargeDue)
		}
		if c.LastReject != "" {
			fmt.Fprintf(&b, ", last move refused: %s", strings.ToLower(c.LastReject))
		}
		b.WriteString(".\n")
		live := s.LiveOrdersFor(c.ID)
		if len(live) == 0 {
			if idle := mem.idleFor(c.ID, s.Tick); idle >= 0 {
				fmt.Fprintf(&b, "  no orders (idle %d ticks)\n", idle)
			} else {
				b.WriteString("  no orders\n")
			}
			continue
		}
		t := m.Tours[c.ID]
		if !t.OK {
			fmt.Fprintf(&b, "  tour cannot be planned: %s\n", t.Reason)
		}
		for _, o := range live {
			step := "pick up at " + o.KitchenName + ", then deliver to " + o.CustomerName
			if o.State == "PICKED_UP" {
				step = "carrying, deliver to " + o.CustomerName
			}
			eta := ""
			if t.OK {
				eta = fmt.Sprintf(", ETA %d, %s", t.Arrive[o.ID], lateness(t.Arrive[o.ID], o.TicksLeft))
			}
			fmt.Fprintf(&b, "  %s [%s]: %d boxes, %s; ready tick %d; district %q, %s; %d ticks left%s\n", o.ID, o.Kind, o.Quantity, step, o.ReadyTick, o.District, rewardLine(o), o.TicksLeft, eta)
			fmt.Fprintf(&b, "    timing (structured): %s\n", orderTiming(s.Tick, o))
			if t.Spoiled[o.ID] {
				b.WriteString("    WARNING: estimated delivery is strictly after last safe cargo tick; SPOILED, not a late paid delivery.\n")
			} else if o.Kind == "COLD" && t.ColdUnknown {
				b.WriteString("    Cold cargo safety is unknown; timer configuration unavailable.\n")
			}
		}
		if t.OK && t.ChargeStops > 0 {
			fmt.Fprintf(&b, "  tour needs %d charging stop(s)\n", t.ChargeStops)
		}
	}

	pending := len(s.PendingOrders())
	fmt.Fprintf(&b, "\nORDERS WAITING FOR A CAR (%d)\n", pending)
	if pending == 0 {
		b.WriteString("- none\n")
	}
	for _, om := range m.Pending {
		o := om.Order
		fmt.Fprintf(&b, "- %s [%s]: %d boxes %s, %s -> %s, ready tick %d, district %q, %s, %d ticks left, raised at tick %d\n",
			o.ID, o.Kind, o.Quantity, o.ItemName, o.KitchenName, o.CustomerName, o.ReadyTick, o.District, rewardLine(o), o.TicksLeft, o.CreatedTick)
		fmt.Fprintf(&b, "    timing (structured): %s\n", orderTiming(s.Tick, o))
		if o.BatchID != nil && *o.BatchID != "" {
			fmt.Fprintf(&b, "    ATOMIC batch %s: %d total boxes; use action %s once. Members:\n", *o.BatchID, om.Boxes, o.ID)
			for _, member := range om.Members {
				fmt.Fprintf(&b, "      %s: %d boxes -> %s, ready %d, deadline in %d, %s\n", member.ID, member.Quantity, member.CustomerName, member.ReadyTick, member.TicksLeft, rewardLine(member))
			}
		}
		fmt.Fprintf(&b, "    %s\n", optionsLine(om.Options, o.TicksLeft))
		if len(om.NewClass) > 0 {
			parts := make([]string, len(om.NewClass))
			for i, c := range om.NewClass {
				parts[i] = "new " + c.Class + ": " + optionText(c.Opt, o.TicksLeft)
			}
			fmt.Fprintf(&b, "    if bought now: %s\n", strings.Join(parts, " | "))
		}
	}
	if m.MorePending > 0 {
		fmt.Fprintf(&b, "- ... %d more waiting orders, deadlines later than the ones above\n", m.MorePending)
	}

	if len(m.Movable) > 0 {
		b.WriteString("\nASSIGNED, NOT YET PICKED UP (can move to another car)\n")
		for _, om := range m.Movable {
			o := om.Order
			cur := "?"
			if om.Current != nil {
				cur = optionText(*om.Current, o.TicksLeft)
			}
			fmt.Fprintf(&b, "- atomic action %s on %s (%d boxes, %d uncollected member(s)): %s. Others: %s\n", o.ID, o.AssignedCar, om.Boxes, len(om.Members), cur, optionsLine(om.Options, o.TicksLeft))
		}
	}

	b.WriteString("\nINFRASTRUCTURE\n")
	i := s.Infrastructure
	fmt.Fprintf(&b, "Enabled=%v; allowed kinds: %s; charger limit %d; hub levels per depot %d. Current pressure-scaled prices: charger $%d, road on ground $%d, road demolition $%d, bridge $%d, depot $%d, charging hub $%d. These catalogue prices do not establish tile validity or affordability; server buildQuote is authoritative.\n", i.Enabled, strings.Join(i.AllowedKinds, ", "), i.Limits.Chargers, i.Limits.HubLevels, i.Prices.Charger, i.Prices.RoadGround, i.Prices.RoadDemolish, i.Prices.Bridge, i.Prices.Depot, i.Prices.ChargingHub)
	fmt.Fprintf(&b, "Chargers on the map: %d (%d bought by you).", len(s.City.Chargers), m.PlacedCharge)
	if len(s.Infrastructure.AllowedKinds) == 0 {
		b.WriteString(" Building is not unlocked yet.\n")
	} else {
		b.WriteString(" Charger routing hints only (not build validity or price quotes):\n")
		for _, sp := range m.Spots {
			fmt.Fprintf(&b, "- %s beside %s: would make %d waiting orders with no on-time car deliverable; shortens the way to a charge tile by %d steps in total across kitchens and customers\n",
				spotKey(sp), sp.Near, sp.Unlocks, sp.Steps)
		}
	}
	if len(s.Disruptions) > 0 || len(s.Forecast) > 0 {
		var live []string
		for _, d := range s.Disruptions {
			if d.Kind != "closure" {
				live = append(live, fmt.Sprintf("%s in %q until tick %d", d.Kind, d.District, d.EndTick))
				continue
			}
			at := ""
			if len(d.Tiles) > 0 {
				at = fmt.Sprintf(" near (%d,%d)", d.Tiles[0].X, d.Tiles[0].Y)
			}
			live = append(live, fmt.Sprintf("street works%s: %d tiles closed until tick %d (%d more)", at, len(d.Tiles), d.EndTick, d.EndTick-s.Tick))
		}
		if len(live) > 0 {
			fmt.Fprintf(&b, "Disruptions now: %s.\n", strings.Join(live, "; "))
		}
		var soon []string
		for _, d := range s.Forecast {
			at := ""
			if len(d.Tiles) > 0 {
				at = fmt.Sprintf(" near (%d,%d)", d.Tiles[0].X, d.Tiles[0].Y)
			}
			soon = append(soon, fmt.Sprintf("%s%s in %q from tick %d to %d (%d tiles)", d.Kind, at, d.District, d.StartTick, d.EndTick, len(d.Tiles)))
		}
		if len(soon) > 0 {
			fmt.Fprintf(&b, "Announced, not yet active: %s. The map shows closure tiles as X only once they start.\n", strings.Join(soon, "; "))
		}
	}
	var classes []string
	for _, c := range s.CarClasses {
		st := "locked"
		if c.Unlocked {
			st = "can buy"
			if !c.Affordable {
				st = "unlocked, not currently affordable"
			}
		}
		classes = append(classes, fmt.Sprintf("%s $%.0f %s", c.ClassName, c.Price, st))
	}
	fmt.Fprintf(&b, "Vehicles: %s.\n", strings.Join(classes, "; "))
	b.WriteString(tierLine(s))
	return b.String()
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(empty)"
	}
	return s
}

// where says whether a car stands somewhere that matters for cost.
func where(s *Snapshot, c Car) string {
	for _, d := range s.City.Depots {
		if d.X == c.X && d.Y == c.Y {
			return " on depot " + d.ID + " (configured parked wage share)"
		}
	}
	for _, ch := range s.City.Chargers {
		if ch.X == c.X && ch.Y == c.Y {
			return " on charger " + ch.ID
		}
	}
	return ""
}

// contractTerms is the one-line promise of a contract offer or contract.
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
		terms = fmt.Sprintf("take kitchen %s orders (no declines) through tick %d", o.KitchenID, o.EndTick)
	case "zero_expiry":
		terms = fmt.Sprintf("no expiries for %d ticks", o.EndTick-o.StartTick)
	default:
		terms = fmt.Sprintf("target %d in %s at >= %.0f%% on time", o.Target, scope, o.MinOnTimeRate*100)
	}
	terms += fmt.Sprintf(" by tick %d; bonus $%d, penalty $%d", o.EndTick, o.Bonus, o.Penalty)
	if o.PenaltyEach > 0 {
		terms += fmt.Sprintf(" + $%d per failure", o.PenaltyEach)
	}
	return terms
}

func lateness(eta, left int) string {
	if eta+legSlack <= left {
		return "on time"
	}
	return fmt.Sprintf("LATE by about %d", eta-left)
}

// optionText is one car's estimate for one order whose deadline is now `left`
// ticks away. The option carries the deadline that car would get, which is
// later when the assignment would be the order's first (the engine re-quotes).
func optionText(o CarOption, left int) string {
	switch {
	case !o.Fits:
		return "cannot: " + o.Reason
	case !o.Plannable:
		return "cannot: " + o.Reason
	}
	status := "on time"
	if !o.OnTime {
		status = "LATE (one or more member deadlines missed)"
	}
	t := fmt.Sprintf("ETA %d %s", o.ETA, status)
	if o.Members != "" {
		t += " [" + o.Members + "]"
	}
	if o.Spoils {
		t += ", SPOILS: arrival strictly after last safe delivery tick"
	} else if o.ColdUnknown {
		t += ", cold safety UNKNOWN (cargo duration unavailable)"
	}
	if o.Left > left {
		t += fmt.Sprintf(" (deadline re-quoted to %d)", o.Left)
	}
	if o.ChargeStops > 0 {
		t += fmt.Sprintf(", %d charge stop(s)", o.ChargeStops)
	}
	if o.Hurts != "" {
		t += ", makes " + o.Hurts + " late"
	}
	return t
}

// optionsLine lists the best few car options and counts the rest.
func optionsLine(opts []CarOption, left int) string {
	if len(opts) == 0 {
		return "no other car"
	}
	var parts []string
	for i, o := range opts {
		if i == maxCarOptions {
			parts = append(parts, fmt.Sprintf("%d more cars no better", len(opts)-i))
			break
		}
		parts = append(parts, o.CarID+": "+optionText(o, left))
	}
	return strings.Join(parts, " | ")
}

// rewardLine quotes the on-time payout using this order's district multiplier.
// A late delivery applies its late-pay multiplier as well.
func rewardLine(o Order) string {
	if m := o.PayMultiplier; m != 1 {
		return fmt.Sprintf("reward $%.0f, pays $%.0f at district pay x%.2f", o.Reward, o.Reward*m, m)
	}
	return fmt.Sprintf("reward $%.0f", o.Reward)
}

// orderTiming keeps the inclusive cargo boundary distinct from the promise.
func orderTiming(tick int, o Order) string {
	timing := struct {
		ReadyTick            int     `json:"readyTick"`
		DeadlineTick         int     `json:"deadlineTick"`
		FixedPromise         bool    `json:"fixedPromise"`
		BatchID              *string `json:"batchId"`
		LastSafeDeliveryTick *int    `json:"lastSafeDeliveryTick"`
		SpoilsAfterTick      *int    `json:"spoilsAfterTick"`
	}{o.ReadyTick, tick + o.TicksLeft, o.Kind == "SCHEDULED", o.BatchID, o.SpoilTick, o.SpoilTick}
	raw, _ := json.Marshal(timing)
	return string(raw)
}

// tierLine is the ladder's live state: where the city is and what the next
// tier needs, costs and when the council forces it.
func tierLine(s *Snapshot) string {
	if len(s.Tiers) == 0 {
		return ""
	}
	t := s.NextTier()
	if t == nil {
		return fmt.Sprintf("Tier %d applied; no next tier currently reported (procedural growth depends on config and unlocks).\n", s.Tier)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Tier %d of %d applied. Next: %d %q, licence $%d", s.Tier, len(s.Tiers)-1, t.Index, t.Title, t.LicensePrice)
	switch {
	case t.Eligible:
		b.WriteString(", eligible now")
	case len(t.Unmet) > 0:
		fmt.Fprintf(&b, ", not yet eligible (%s)", strings.Join(t.Unmet, "; "))
	}
	if t.CouncilDueTick != nil {
		fmt.Fprintf(&b, ", council applies it at tick %d (in %d ticks)", *t.CouncilDueTick, max(0, *t.CouncilDueTick-s.Tick))
		if share, ok := tierFeeShare[t.ID]; ok {
			fmt.Fprintf(&b, " for $%.0f", float64(t.LicensePrice)*share)
		}
	}
	if len(t.Unlocks) > 0 {
		fmt.Fprintf(&b, ", unlocks %s", strings.Join(t.Unlocks, ", "))
	}
	b.WriteString(".\n")
	return b.String()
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
