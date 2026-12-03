package engine

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// orderWorld builds a small city with one kitchen and one customer close
// enough that a scooter can complete the round trip.
func orderWorld(t *testing.T) *World {
	t.Helper()

	rows := []string{
		"WWWWWWW",
		"WDKRRRW",
		"WRRRRRW",
		"WRHRRRW",
		"WRRRRRW",
		"WRRRRRW",
		"WWWWWWW",
	}
	cfg := completeConfig(&CityConfig{
		Name:  "orders",
		Width: 7, Height: 7,
		TickMS: 100,
		Layout: rows,
		Legend: map[string]string{
			"W": "water", "R": "road", "D": "depot", "K": "kitchen", "H": "house",
		},
		Items:  map[string]string{"pizza": "Pizza"},
		Depots: []DepotConfig{{ID: "d1", Pos: Position{1, 1}, ChargeSlots: 2}},
		Kitchens: []KitchenConfig{
			{ID: "k1", Name: "Kitchen", Pos: Position{2, 1}, Menu: []string{"pizza"}},
		},
		Customers: []CustomerConfig{
			{ID: "c1", Name: "Cust", Pos: Position{2, 3}, Demands: []string{"pizza"},
				OrderIntervalTicks: 20, JitterTicks: 0},
		},
		CarClasses: map[string]CarClassConfig{
			"scooter": {Capacity: 2, MaxBattery: 20, StepCost: 1, Price: 0},
		},
		InitialCars: []InitialCarConfig{{Class: "scooter", Name: "S1", Pos: Position{1, 1}}},
		Orders: OrdersConfig{
			MinSpawnGapTicks:     1,
			RewardBase:           map[string]int{"pizza": 50},
			DistanceBonusPerTile: 2,
			LatePayMultiplier:    0.5,
		},
		Charging: ChargingConfig{DepotRate: 5, ChargerRate: 2},
	})
	cfg.Pressure.Curves.TargetPerCustomer = Curve{Base: 1, Min: 1, Max: 1}
	cfg.Pressure.Curves.DeadlineSlack = Curve{Base: 3, Min: 3, Max: 3}
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatalf("city: %v", err)
	}
	w, err := NewWorld(city, cfg)
	if err != nil {
		t.Fatalf("world: %v", err)
	}
	return w
}

// firstOrder returns the only open order, failing the test if there is none.
func firstOrder(t *testing.T, w *World) *Order {
	t.Helper()
	open := w.OpenOrders()
	if len(open) == 0 {
		t.Fatal("no open order")
	}
	return open[0]
}

// driveTo walks a car to a target using the world's own move rules.
func driveTo(t *testing.T, w *World, car *Car, target Position) {
	t.Helper()
	for range 200 {
		if car.Pos == target {
			return
		}
		dir := firstStepToward(w, car.Pos, target)
		if dir == "" {
			t.Fatalf("no route from %s to %s", car.Pos, target)
		}
		if err := w.QueueMove(car.ID, dir); err != nil {
			t.Fatalf("queue: %v", err)
		}
		w.Advance()
	}
	t.Fatalf("car did not reach %s", target)
}

// firstStepToward is a test-local BFS so the test does not depend on the CLI's
// copy.
func firstStepToward(w *World, from, to Position) Direction {
	type qe struct {
		p     Position
		first Direction
	}
	queue := []qe{{p: from}}
	seen := map[Position]bool{from: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range AllDirections {
			n, ok := cur.p.Neighbour(d)
			if !ok || seen[n] || !w.City.Walkable(n) {
				continue
			}
			f := cur.first
			if cur.p == from {
				f = d
			}
			if n == to {
				return f
			}
			seen[n] = true
			queue = append(queue, qe{p: n, first: f})
		}
	}
	return ""
}

func TestOrderSpawnsOnFirstTick(t *testing.T) {
	w := orderWorld(t)
	w.Advance()

	if got := w.ActiveOrderCount(); got != 1 {
		t.Fatalf("active orders = %d, want 1 (forced first order)", got)
	}
	o := firstOrder(t, w)
	if o.Item != "pizza" {
		t.Errorf("item = %q, want pizza", o.Item)
	}
	if o.KitchenID != "k1" || o.CustomerID != "c1" {
		t.Errorf("order points at %s/%s, want k1/c1", o.KitchenID, o.CustomerID)
	}
	if o.DeadlineTick <= 0 {
		t.Error("deadline not set")
	}
}

func TestPickupOnKitchenAndDeliverOnCustomer(t *testing.T) {
	w := orderWorld(t)
	w.Ledger.Reputation = w.maxReputation // full standing pays the full reward
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if o.State != OrderAssigned {
		t.Fatalf("state after assign = %s, want assigned", o.State)
	}

	// Drive to the kitchen: pickup is automatic on arrival.
	driveTo(t, w, car, Position{2, 1})
	if o.State != OrderPickedUp {
		t.Fatalf("state after reaching kitchen = %s, want picked_up", o.State)
	}
	if len(car.Cargo) != 1 || car.Cargo[0] != o.ID {
		t.Fatalf("cargo = %v, want [%s]", car.Cargo, o.ID)
	}

	// Drive to the customer: delivery completes on arrival.
	driveTo(t, w, car, Position{2, 3})
	if o.State != OrderDone {
		t.Fatalf("state after reaching customer = %s, want done", o.State)
	}
	if len(car.Cargo) != 0 {
		t.Fatalf("cargo not emptied: %v", car.Cargo)
	}
	if w.Ledger.Deliveries != 1 {
		t.Errorf("deliveries = %d, want 1", w.Ledger.Deliveries)
	}
	if w.Ledger.Money != o.Reward {
		t.Errorf("money = %d, want the full reward %d", w.Ledger.Money, o.Reward)
	}
	if w.Ledger.MoneyEarned != o.Reward {
		t.Errorf("moneyEarned = %d, want %d", w.Ledger.MoneyEarned, o.Reward)
	}
}

func TestUnassignedOrderCannotBePickedUp(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	// Drive to the kitchen WITHOUT assigning.
	driveTo(t, w, car, Position{2, 1})
	if o.State != OrderPending {
		t.Fatalf("unassigned order changed state to %s", o.State)
	}
	if len(car.Cargo) != 0 {
		t.Fatalf("unassigned order was collected: %v", car.Cargo)
	}
}

func TestAssignToFullCarIsRejected(t *testing.T) {
	w := orderWorld(t)
	// Force a full cargo hold. Capacity is measured in boxes, so a fake order
	// id alone is not enough: the load has to actually fill the hold.
	car := w.Cars[0]
	car.Cargo = []string{"fake1", "fake2"}
	car.cargoBoxes = car.Class.Capacity

	w.Advance()
	// Find an order that the full car cannot take.
	for _, o := range w.OpenOrders() {
		if err := w.AssignOrder(o.ID, car.ID); err == nil {
			t.Fatal("expected assignment to a full car to fail")
		}
	}
}

// TestAssignToStrandedCarIsRejected pins that a car out of battery away from a
// charger cannot be promised work: it cannot drive, so the assignment would
// only surface as a refusal at pickup. A flat car parked on a charger is
// CHARGING rather than stranded, because it can recover on its own, and that
// one must still accept work.
func TestAssignToStrandedCarIsRejected(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	// A plain road tile, so nothing recharges it.
	car.Pos = Position{3, 1}
	car.Battery = 0
	if got := car.State(w.City); got != CarStranded {
		t.Fatalf("state at %s with no battery = %q, want %q", car.Pos, got, CarStranded)
	}

	err := w.AssignOrder(o.ID, car.ID)
	if err == nil {
		t.Fatal("assigned an order to a stranded car")
	}
	if !strings.Contains(err.Error(), "stranded") {
		t.Fatalf("refusal = %q, want it to name the stranding", err)
	}
	if o.State != OrderPending || o.AssignedCar != "" {
		t.Fatalf("refused assignment changed the order: state=%s car=%q", o.State, o.AssignedCar)
	}
	if car.AutoRun {
		t.Fatal("refused assignment enabled auto-run on a stranded car")
	}

	quote, err := w.AssignQuote(o.ID, car.ID)
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	if quote.Valid {
		t.Fatal("quote called a stranded car a valid target")
	}
	if !strings.Contains(quote.Reason, "stranded") {
		t.Fatalf("quote reason = %q, want it to name the stranding", quote.Reason)
	}

	// Back onto the depot charger: still flat, but recovering, so it is
	// charging rather than stranded and the order may be promised to it.
	car.Pos = Position{1, 1}
	if got := car.State(w.City); got != CarCharging {
		t.Fatalf("state on the depot charger with no battery = %q, want %q", got, CarCharging)
	}
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatalf("assign to a charging car: %v", err)
	}
}

// TestAssignReservesBoxesForEarlierAssignments pins that capacity committed by
// one assignOrder counts against the next: a car may be given several orders
// only while their total fits, even though none has been picked up yet.
func TestAssignReservesBoxesForEarlierAssignments(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	car := w.Cars[0]
	car.Class.Capacity = 5

	pendingOrder := func(id string, boxes int) *Order {
		o := &Order{
			ID: id, Item: "pizza", KitchenID: "k1", CustomerID: "c1",
			Quantity: boxes, CreatedTick: w.Tick, DeadlineTick: w.Tick + 1000,
			Reward: 50, State: OrderPending,
		}
		w.Orders = append(w.Orders, o)
		return o
	}

	first := firstOrder(t, w)
	first.Quantity = 3
	second := pendingOrder("o2", 3)
	third := pendingOrder("o3", 2)

	if err := w.AssignOrder(first.ID, car.ID); err != nil {
		t.Fatalf("assign first: %v", err)
	}
	err := w.AssignOrder(second.ID, car.ID)
	if err == nil {
		t.Fatalf("%d boxes accepted with %d already assigned to a %d-box car",
			second.Boxes(), first.Boxes(), car.Class.Capacity)
	}
	if second.State != OrderPending || second.AssignedCar != "" {
		t.Fatalf("rejected assignment changed the order: state=%s car=%q", second.State, second.AssignedCar)
	}
	if err := w.AssignOrder(third.ID, car.ID); err != nil {
		t.Fatalf("assign third (exactly fills the hold): %v", err)
	}

	// Re-assigning the same order to the same car is a no-op, not an overbook.
	if err := w.AssignOrder(first.ID, car.ID); err != nil {
		t.Fatalf("re-assign first to the same car: %v", err)
	}

	// Released capacity can be claimed.
	if err := w.UnassignOrder(first.ID); err != nil {
		t.Fatalf("unassign first: %v", err)
	}
	if err := w.AssignOrder(second.ID, car.ID); err != nil {
		t.Fatalf("assign second after freeing 3 boxes: %v", err)
	}
}

// TestAssignRejectsOrderBiggerThanHold is the size gate. It is the rule that
// makes a truck a decision rather than a stat: forty boxes are refused by a
// scooter, and the refusal is an error the player sees rather than a silent
// no-op at the kitchen.
func TestAssignRejectsOrderBiggerThanHold(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]
	o.Quantity = car.Class.Capacity + 1

	err := w.AssignOrder(o.ID, car.ID)
	if err == nil {
		t.Fatalf("%d boxes accepted by a %d-box car", o.Quantity, car.Class.Capacity)
	}
	if o.State != OrderPending {
		t.Errorf("rejected assignment still changed state to %s", o.State)
	}
	if o.AssignedCar != "" {
		t.Errorf("rejected assignment still named a car: %q", o.AssignedCar)
	}
}

// TestOversizeOrderIsNotPickedUp pins the failure mode that a size gate can
// otherwise hide: an order assigned somehow and too big must not be silently
// skipped forever. It is not collected, and the car's load stays untouched.
func TestOversizeOrderIsNotPickedUp(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	o.Quantity = car.Class.Capacity + 1 // shrink the car out from under it
	driveTo(t, w, car, Position{2, 1})

	if o.State != OrderAssigned {
		t.Fatalf("oversize order state = %s, want still assigned", o.State)
	}
	if car.Load() != 0 {
		t.Errorf("car load = %d after refusing an oversize order, want 0", car.Load())
	}
}

// TestAssignRejectsOverdueOrder pins that the assignment gate is the deadline,
// not just the state. expireOrders sweeps inside Advance, so an order that has
// passed its deadline is still PENDING for the first tick after the sweep. It
// must not be claimable there: the assignment would also refresh the deadline
// and revive an order the player already missed.
func TestAssignRejectsOverdueOrder(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	deadline := o.DeadlineTick
	w.Tick = deadline + 1 // overdue, not yet swept
	if !o.Expired(w.Tick) {
		t.Fatalf("setup: order not overdue at tick %d (deadline %d)", w.Tick, deadline)
	}

	err := w.AssignOrder(o.ID, car.ID)
	if err == nil {
		t.Fatalf("assigned an order whose deadline (%d) passed at tick %d", deadline, w.Tick)
	}
	if o.State != OrderPending || o.AssignedCar != "" {
		t.Fatalf("rejected assignment changed the order: state=%s car=%q", o.State, o.AssignedCar)
	}
	if o.DeadlineTick != deadline {
		t.Errorf("deadline moved %d -> %d on a rejected assignment", deadline, o.DeadlineTick)
	}
}

// TestAssignOnDeadlineTickIsAllowed pins the boundary the gate must keep: the
// deadline tick itself is still on time (Order.Expired is strictly greater),
// so the last-chance assignment is legal.
func TestAssignOnDeadlineTickIsAllowed(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	w.Tick = o.DeadlineTick
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatalf("assign on the deadline tick: %v", err)
	}
}

// TestAssignTreadmillCannotKeepOrderAlive pins the fix for the deadline
// treadmill: re-assigning an order every tick used to re-quote the deadline
// from the current tick, so a client that never drove kept it alive forever.
// The quote happens once, so the order expires on schedule no matter how often
// it is re-assigned.
func TestAssignTreadmillCannotKeepOrderAlive(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	quoted := o.DeadlineTick
	if !o.DeadlineQuoted {
		t.Fatal("first assignment did not record the deadline quote")
	}

	for range 1000 {
		w.Advance()
		if o.State.Terminal() {
			break
		}
		if err := w.AssignOrder(o.ID, car.ID); err != nil {
			// Once the deadline passes, the assignment gate refuses; the next
			// tick is the one that sweeps it.
			continue
		}
		if o.DeadlineTick != quoted {
			t.Fatalf("tick %d: re-assign moved the deadline %d -> %d", w.Tick, quoted, o.DeadlineTick)
		}
	}
	if o.State != OrderExpired {
		t.Fatalf("state = %s at tick %d (deadline %d), want expired despite the re-assign loop",
			o.State, w.Tick, quoted)
	}
	if w.Ledger.ExpiredOrders != 1 {
		t.Errorf("expired orders = %d, want 1", w.Ledger.ExpiredOrders)
	}
}

// TestUnassignReassignKeepsDeadline closes the second half of the treadmill:
// unassign then assign again must not buy a fresh window either.
func TestUnassignReassignKeepsDeadline(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	quoted := o.DeadlineTick
	if err := w.UnassignOrder(o.ID); err != nil {
		t.Fatal(err)
	}

	w.Advance()
	if o.State.Terminal() {
		t.Fatalf("order expired before the reassignment could be checked: state=%s deadline=%d tick=%d",
			o.State, quoted, w.Tick)
	}
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	if o.DeadlineTick != quoted {
		t.Fatalf("unassign/reassign moved the deadline %d -> %d", quoted, o.DeadlineTick)
	}
}

func TestExpiredOrderAppliesPenaltyAndClearsCargo(t *testing.T) {
	w := orderWorld(t)
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w, car, Position{2, 1}) // pick up
	if o.State != OrderPickedUp {
		t.Fatalf("expected picked_up, got %s", o.State)
	}

	// Jump past the deadline and let a tick expire it.
	w.Tick = o.DeadlineTick + 1
	w.Advance()

	if o.State != OrderExpired {
		t.Fatalf("state = %s, want expired", o.State)
	}
	if len(car.Cargo) != 0 {
		t.Fatalf("cargo should be cleared on expiry, got %v", car.Cargo)
	}
	if w.Ledger.ExpiredOrders != 1 {
		t.Errorf("expired counter = %d, want 1", w.Ledger.ExpiredOrders)
	}
	if w.Ledger.ExpiredInTransit != 1 {
		t.Errorf("in-transit expiry diagnostic = %d, want 1", w.Ledger.ExpiredInTransit)
	}
	if want := 0.0; math.Abs(w.Ledger.Reputation-want) > 1e-9 {
		t.Errorf("reputation = %f, want the aggregate of one expiry (%f)", w.Ledger.Reputation, want)
	}
	// The customer leaves on expiry, so its next appearance is a full interval
	// after the expiry tick, not after the tick it originally ordered.
	expiredAt := o.DeadlineTick + 1
	if got, want := w.spawn.NextEligibleTick["c1"], expiredAt+20; got != want {
		t.Errorf("next eligible tick = %d, want %d (expiry tick %d + interval 20)", got, want, expiredAt)
	}
}

func TestLateDeliveryPaysReducedButCounts(t *testing.T) {
	w := orderWorld(t)
	// Set the knobs explicitly so this test does not depend on defaults.
	w.ordersCfg.LatePayMultiplier = 0.5
	w.Advance()
	o := firstOrder(t, w)
	car := w.Cars[0]

	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatal(err)
	}
	driveTo(t, w, car, Position{2, 1}) // pick up
	if o.State != OrderPickedUp {
		t.Fatalf("expected picked_up, got %s", o.State)
	}

	// Push the deadline so the NEXT tick makes it late rather than expired:
	// expiry is checked against Tick > Deadline, delivery against the same, so
	// driving onto the customer on the same tick is the "late but delivered"
	// case. Set the deadline exactly at the current tick and deliver now.
	o.DeadlineTick = w.Tick - 2
	// Deliver by driving, but expiry runs first in a tick, so bypass by
	// completing through the public path used by the tick.
	car.Pos = Position{2, 3}
	w.resolveTileInteractions(car)

	if o.State != OrderDone {
		t.Fatalf("state = %s, want done", o.State)
	}
	if !o.Late {
		t.Error("order not marked late")
	}
	if o.Paid >= o.Reward {
		t.Errorf("late pay %d should be below full reward %d", o.Paid, o.Reward)
	}
	if w.Ledger.Deliveries != 0 {
		t.Errorf("late delivery counted as on-time (deliveries=%d)", w.Ledger.Deliveries)
	}
	if w.Ledger.LateDeliveries != 1 {
		t.Errorf("late counter = %d, want 1", w.Ledger.LateDeliveries)
	}
}

func TestReputationIsClampedToScale(t *testing.T) {
	w := orderWorld(t)
	w.Ledger.Reputation = 99
	w.clampReputation()
	if w.Ledger.Reputation != w.maxReputation {
		t.Fatalf("reputation = %f, want clamped to %f", w.Ledger.Reputation, w.maxReputation)
	}
	w.Ledger.Reputation = -99
	w.clampReputation()
	if w.Ledger.Reputation != 0 {
		t.Fatalf("reputation = %f, want clamped to 0", w.Ledger.Reputation)
	}
}

func TestTargetActiveScalesWithCustomersNotFleet(t *testing.T) {
	w := orderWorld(t)
	// One visible customer and ratio 1.0 => target 1. Buying more cars must
	// not raise the target: demand is the world's population, not the fleet.
	if got := w.targetActive(); got != 1 {
		t.Fatalf("targetActive = %d, want 1", got)
	}
	for i := range 2 {
		car, err := w.BuyCar("scooter", "d1")
		if err != nil {
			t.Fatalf("buy car %d: %v", i, err)
		}
		_ = car
	}
	if got := w.targetActive(); got != 1 {
		t.Fatalf("targetActive with 3 cars = %d, want still 1", got)
	}

	// A second visible site raises demand independently of the fleet.
	w.City.Customers = append(w.City.Customers, Customer{
		ID: "c2", Name: "Second", Pos: Position{4, 3}, Demands: []string{"pizza"},
		OrderIntervalTicks: 20,
	})
	w.City.Grid[3][4] = HouseTile
	if got := w.targetActive(); got != 2 {
		t.Fatalf("targetActive with 2 customers = %d, want 2", got)
	}
}

func TestSpawnRespectsPopulationTarget(t *testing.T) {
	w := orderWorld(t)
	// More sites than the target keep the population governor, not customer
	// availability, responsible for stopping ordinary spawns.
	w.City.Customers = append(w.City.Customers, Customer{
		ID: "c2", Name: "Second", Pos: Position{4, 3}, Demands: []string{"pizza"},
		OrderIntervalTicks: 20,
	})
	w.City.Grid[3][4] = HouseTile
	w.pressureCfg.Curves.TargetPerCustomer = Curve{Base: 0.5, Min: 0.5, Max: 0.5}
	for range 40 {
		w.Advance()
		if got, target := w.ActiveOrderCount(), w.TargetActive(); got > target {
			t.Fatalf("active orders %d exceeds population target %d", got, target)
		}
	}
	if w.Ledger.OrdersSpawned == 0 {
		t.Fatal("nothing spawned at all")
	}
}

func TestSpawnIsDeterministicForSeed(t *testing.T) {
	run := func() []string {
		w := orderWorld(t)
		for range 60 {
			w.Advance()
		}
		var ids []string
		for _, o := range w.Orders {
			ids = append(ids, o.ID+":"+o.Item+":"+o.CustomerID)
		}
		return ids
	}
	a, b := run(), run()
	if len(a) != len(b) {
		t.Fatalf("spawn counts differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("spawn %d differs: %q vs %q", i, a[i], b[i])
		}
	}
}

func TestNoSpawnForItemWithNoKitchen(t *testing.T) {
	// A customer demanding sushi with no sushi kitchen must not produce orders,
	// and must not crash: the spawner reports it via events instead.
	w := orderWorld(t)
	w.City.Customers = append(w.City.Customers, Customer{
		ID: "c_sushi", Name: "Sushi Fan", Pos: Position{4, 5},
		Demands: []string{"sushi"}, OrderIntervalTicks: 5,
	})
	w.City.Items["sushi"] = "Sushi"

	for range 50 {
		w.Advance()
	}
	for _, o := range w.Orders {
		if o.Item == "sushi" {
			t.Fatalf("spawned an unfulfillable sushi order: %+v", o)
		}
	}
}

// TestTierAppliesExactlyOnce pins the one-shot rule: a tier whose clock has run
// out does not re-run on later ticks, and its effects land atomically on the
// first tick that reaches it.
func TestTierAppliesExactlyOnce(t *testing.T) {
	w := orderWorld(t)
	raw := json.RawMessage(`{"id":"ch_growth","pos":{"x":5,"y":1},"capacity":1}`)
	w.tiers = append(w.tiers, TierConfig{
		ID: "g1", Title: "Charger", Requires: TierRequires{MinTick: 1},
		Effects: []TierEffect{{Type: EffectAddCharger, Entities: []json.RawMessage{raw}}},
	})
	// Tier 0 applies at construction, so the ladder starts with one entry.
	applied := len(w.TierLog)

	w.Advance()
	if len(w.TierLog) != applied {
		t.Fatal("tier applied before its tick")
	}
	for range 5 {
		w.Advance()
	}
	if len(w.TierLog) != applied+1 {
		t.Fatalf("tiers applied = %d, want %d", len(w.TierLog), applied+1)
	}
	chargers := 0
	for _, ch := range w.City.Chargers {
		if ch.ID == "ch_growth" {
			chargers++
		}
	}
	if chargers != 1 {
		t.Fatalf("tier added %d chargers, want exactly 1", chargers)
	}
}

// TestTierLicensesCarClass covers the grant half of a tier: a class that
// requires a grant becomes buyable when the tier licenses it.
func TestTierLicensesCarClass(t *testing.T) {
	w := orderWorld(t)
	w.carClasses["van"] = CarClassConfig{
		Capacity: 3, MaxBattery: 30, StepCost: 1, Price: 100, RequiresGrant: true,
	}
	if err := w.BuyCarClass("van"); err == nil {
		t.Fatal("class buyable before its tier licensed it")
	}
	w.tiers = append(w.tiers, TierConfig{
		ID: "g1", Title: "Fleet licence",
		Effects: []TierEffect{{Type: EffectGrantCarClass, Class: "van"}},
	})
	if err := w.ApplyNextTierForTest(); err != nil {
		t.Fatalf("apply tier: %v", err)
	}
	if err := w.BuyCarClass("van"); err != nil {
		t.Fatalf("class still locked after its tier applied: %v", err)
	}
}

func TestBuyCarSpendsMoneyAndRequiresClass(t *testing.T) {
	w := orderWorld(t)
	w.carClasses["van"] = CarClassConfig{
		Capacity: 3, MaxBattery: 30, StepCost: 1, Price: 500,
	}

	if _, err := w.BuyCar("van", "d1"); err == nil {
		t.Fatal("expected unaffordable van to be rejected")
	}
	// A priced class that requires a grant needs its tier to license it.
	w.GrantClasses([]string{"van"})
	if _, err := w.BuyCar("van", "d1"); err == nil {
		t.Fatal("expected van to still be unaffordable at $0")
	}
	w.Ledger.Money = 600
	car, err := w.BuyCar("van", "d1")
	if err != nil {
		t.Fatalf("buy van: %v", err)
	}
	if car.Class.Capacity != 3 {
		t.Errorf("van capacity = %d, want 3", car.Class.Capacity)
	}
	if w.Ledger.Money != 100 {
		t.Errorf("money after purchase = %d, want 100", w.Ledger.Money)
	}
}

// intPtr was removed in favour of new(1) at the call sites (Go 1.27 allocates
// an addressable value directly, with no helper frame).

// TestCustomerIsPresentOnlyWhileWaiting pins the pop-in/pop-out rule: a site
// appears on the map (and in the client's customer list) when it raises an
// order, and leaves as soon as that order is delivered.
func TestCustomerIsPresentOnlyWhileWaiting(t *testing.T) {
	w := orderWorld(t)
	w.Advance()

	present := w.PresentCustomers()
	if len(present) != 1 || present[0].ID != "c1" {
		t.Fatalf("present after spawn = %+v, want [c1]", present)
	}
	if rows := w.City.RenderRowsAtHome(nil, nil, present); rows[3][2] != 'H' {
		t.Fatalf("waiting customer rendered %q, want 'H'", string(rows[3][2]))
	}

	o := firstOrder(t, w)
	car := w.Cars[0]
	if err := w.AssignOrder(o.ID, car.ID); err != nil {
		t.Fatalf("assign: %v", err)
	}
	driveTo(t, w, car, w.City.Kitchens[0].Pos)
	driveTo(t, w, car, w.City.Customers[0].Pos)

	if o.State != OrderDone {
		t.Fatalf("order state = %s, want done", o.State)
	}
	if got := w.PresentCustomers(); len(got) != 0 {
		t.Fatalf("present after delivery = %+v, want none", got)
	}
	if got, want := w.spawn.NextEligibleTick["c1"], o.DeliveredTick+20; got != want {
		t.Fatalf("next eligible tick = %d, want %d (delivered %d + interval 20)", got, want, o.DeliveredTick)
	}
	if rows := w.City.RenderRowsAtHome(nil, nil, w.PresentCustomers()); rows[3][2] != 'h' {
		t.Fatalf("dormant house rendered %q, want 'h'", string(rows[3][2]))
	}
}

// TestHiddenCustomersJoinOnlyAfterReveal is the shipped-map guard for the
// reveal rule: a customer inside a hidden district is never eligible to raise an
// order, and becomes eligible once its district is revealed.
func TestHiddenCustomersJoinOnlyAfterReveal(t *testing.T) {
	city, cfg := loadFixtureCity(t)
	w, err := NewWorldSeeded(city, cfg, canarySeed)
	if err != nil {
		t.Fatal(err)
	}

	hidden := map[string]bool{}
	for _, cu := range w.City.Customers {
		if w.City.IsHidden(cu.Pos) {
			hidden[cu.ID] = true
		}
	}
	if len(hidden) == 0 {
		t.Fatal("no customer starts hidden; the shipped map no longer gates customers")
	}
	for _, cu := range w.eligibleCustomers() {
		if hidden[cu.ID] {
			t.Fatalf("hidden customer %s is eligible before its district is revealed", cu.ID)
		}
	}

	w.City.RevealAll()
	eligible := map[string]bool{}
	for _, cu := range w.eligibleCustomers() {
		eligible[cu.ID] = true
	}
	for id := range hidden {
		if !eligible[id] {
			t.Fatalf("customer %s still ineligible after its district was revealed", id)
		}
	}
}

// TestBuiltChargerIsOnChargerTerrain guards the build effect's whole point: a
// charger added by a build must write ChargerTile, because charging is decided
// by the terrain, not by the entity list. Selling a "C" that is really road is
// a promise the player cannot keep — they park, wait, and never recharge.
func TestBuiltChargerIsOnChargerTerrain(t *testing.T) {
	w := orderWorld(t)
	raw := json.RawMessage(`{"id":"ch1","pos":{"x":4,"y":2},"capacity":1}`)
	if err := w.City.applyEffects([]TierEffect{{Type: EffectAddCharger, Entities: []json.RawMessage{raw}}}); err != nil {
		t.Fatalf("apply charger effect: %v", err)
	}

	p := Position{4, 2}
	if tile, ok := w.City.At(p); !ok || tile != ChargerTile {
		t.Fatalf("built charger tile = %q (ok=%v), want %q", tile, ok, ChargerTile)
	}
	if !w.City.ChargingAt(p) {
		t.Fatal("built charger does not count as a charging tile")
	}

	car := w.Cars[0]
	car.Pos = p
	car.Battery = 1
	w.Advance()
	if car.Battery <= 1 {
		t.Fatalf("car on built charger has battery %d after a tick, want more than 1", car.Battery)
	}
}
