package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// depotID is the depot used for purchases and idle parking. Override with
// PLAY_DEPOT; the shipped city's depot is d_main.
var depotID = "d_main"

// sessionFields is everything a turn reads. The finished order history and
// cash rows are left out on purpose: lifetime per-car totals, the two newest
// months and the event feed (Events) say what they would at a fraction of the
// payload.
const sessionFields = `
    id tick seq paused speed runOver endReason mode score finalScore creditLimit interestDueEstimate bankruptcyRisk licenses pressure
    infrastructure { enabled prices { charger roadGround roadDemolish bridge depot chargingHub } limits { hubLevels } allowedKinds }
    city {
      id name width height rows
      kitchens { id name x y }
      customers { id name x y }
      depots { id name x y chargeSlots }
      chargers { id name x y }
    }
    forecast { id kind announceTick startTick endTick district kitchenID tiles { x y } }
    activeDisruptions { id kind announceTick startTick endTick district kitchenID tiles { x y } }
    customers { id name x y satisfaction churned churnedUntil }
    contractOffers { id kind month startTick endTick offerUntilTick district kitchenID target minOnTimeRate bonus penalty penaltyEach }
    activeContracts { id kind month startTick endTick offerUntilTick district kitchenID target minOnTimeRate bonus penalty penaltyEach acceptedTick delivered onTime outcomes failures settled succeeded settledTick }
    cars { id name className x y capacity load freeBoxes battery maxBattery batteryPct state queuedMove queuedMoves stops { x y } autoRun lastReject chargeDue purchasePrice resaleValue }
    openOrders { id kind itemName quantity kitchen { id name x y } customer { id name x y } state assignedCar createdTick readyTick ticksLeft reward district payMultiplier spoilTick batchId }
    batches { id members delivered onTime bonus }
    modifiers { id title description stacks }
    carClasses { className price capacity maxBattery stepCost unlocked affordable }
    tier
    tiers { id index title description applied appliedTick eligible unmet unlocks }
    ledger {
      money moneyEarned deliveries lateDeliveries expiredOrders ordersSpawned onTimeStreak tows
      operationsPaid towFees reputation ticksPerMonth
      months(limit: 2) { index startTick income expenses net categories { category income expenses } }
      cars { carId income expenses net }
    }
    economy { dailyCostEstimate monthlyCostEstimate runwayMonths nextBillingTick carCosts { carId wagePerDay maintenancePerDay odometer saleValue } }
`

// Client is a minimal delivery GraphQL client. One session per client; every
// mutation returns the full snapshot, but only reads and waitUntil are decoded.
type Client struct {
	URL   string
	ID    string
	Token string
	HTTP  *http.Client
}

func NewClient(url, id, token string) *Client {
	return &Client{URL: url, ID: id, Token: token, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type gqlError struct {
	Message string `json:"message"`
}

func (c *Client) post(ctx context.Context, query string, vars map[string]any) (json.RawMessage, error) {
	body, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var wire struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, fmt.Errorf("graphql: decoding %s response: %w", res.Status, err)
	}
	if len(wire.Errors) > 0 {
		msgs := make([]string, 0, len(wire.Errors))
		for _, e := range wire.Errors {
			msgs = append(msgs, e.Message)
		}
		return nil, fmt.Errorf("graphql: %s", strings.Join(msgs, "; "))
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("graphql: %s: %s", res.Status, strings.TrimSpace(string(payload)))
	}
	return wire.Data, nil
}

func (c *Client) mutate(ctx context.Context, query string, vars map[string]any) error {
	_, err := c.post(ctx, query, vars)
	return err
}

func (c *Client) Session(ctx context.Context) (*Snapshot, error) {
	raw, err := c.post(ctx,
		`query($id: ID!) { delivery { session(id: $id) {`+sessionFields+`} } }`,
		map[string]any{"id": c.ID})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Delivery struct {
			Session *Snapshot `json:"session"`
		} `json:"delivery"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding session: %w", err)
	}
	if wrap.Delivery.Session == nil {
		return nil, fmt.Errorf("session %s not found", c.ID)
	}
	return wrap.Delivery.Session, nil
}

func (c *Client) SetSpeed(ctx context.Context, speed int) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $s: Int!, $t: String) { deliverySetSpeed(id: $id, speed: $s, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "s": speed, "t": c.Token})
}

func (c *Client) WaitUntil(ctx context.Context, ticks int) (*Snapshot, error) {
	raw, err := c.post(ctx,
		`mutation($id: ID!, $n: Int!, $t: String) { deliveryWaitUntil(id: $id, ticks: $n, ownerToken: $t) {`+sessionFields+`} }`,
		map[string]any{"id": c.ID, "n": ticks, "t": c.Token})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		WaitUntil *Snapshot `json:"deliveryWaitUntil"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil {
		return nil, fmt.Errorf("decoding waitUntil: %w", err)
	}
	return wrap.WaitUntil, nil
}

func (c *Client) AssignOrder(ctx context.Context, orderID, carID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $o: ID!, $c: ID!, $t: String) { deliveryAssignOrder(id: $id, orderId: $o, carId: $c, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "o": orderID, "c": carID, "t": c.Token})
}

func (c *Client) UnassignOrder(ctx context.Context, orderID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $o: ID!, $t: String) { deliveryUnassignOrder(id: $id, orderId: $o, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "o": orderID, "t": c.Token})
}

func (c *Client) ClearMoves(ctx context.Context, carID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $c: ID!, $t: String) { deliveryClearMoves(id: $id, carId: $c, ownerToken: $t) { id } }`,
		map[string]any{"id": c.ID, "c": carID, "t": c.Token})
}

func (c *Client) BuyCar(ctx context.Context, className string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $cls: String!, $d: ID!, $t: String) { deliveryBuyCar(id: $id, className: $cls, depotId: $d, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "cls": className, "d": depotID, "t": c.Token})
}

func (c *Client) SellCar(ctx context.Context, carID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $c: ID!, $t: String) { deliverySellCar(id: $id, carId: $c, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "c": carID, "t": c.Token})
}

func (c *Client) TowCar(ctx context.Context, carID string) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $c: ID!, $t: String) { deliveryTowCar(id: $id, carId: $c, ownerToken: $t) { tick } }`,
		map[string]any{"id": c.ID, "c": carID, "t": c.Token})
}

func (c *Client) Save(ctx context.Context) error {
	return c.mutate(ctx,
		`mutation($id: ID!, $t: String) { deliverySaveSession(id: $id, ownerToken: $t) { id tick } }`,
		map[string]any{"id": c.ID, "t": c.Token})
}

// Move is one queued step. Directions are inlined into the document so the
// client does not depend on the merged enum's generated type name.
type Move struct {
	CarID string
	Dir   string
}

// MoveCars queues a route per car in one request per car: the whole path for a
// car goes through a single deliveryMoveCar call, so a long route does not cost
// one round trip per tile.
func (c *Client) MoveCars(ctx context.Context, moves []Move) error {
	// Preserve request order per car, and the order cars first appear.
	byCar := make([]string, 0, len(moves))
	dirs := make(map[string][]string, len(moves))
	for _, m := range moves {
		switch m.Dir {
		case "NORTH", "SOUTH", "EAST", "WEST":
		default:
			return fmt.Errorf("move %s: invalid direction %q", m.CarID, m.Dir)
		}
		if _, seen := dirs[m.CarID]; !seen {
			byCar = append(byCar, m.CarID)
		}
		dirs[m.CarID] = append(dirs[m.CarID], m.Dir)
	}
	for _, carID := range byCar {
		list := "[" + strings.Join(dirs[carID], ", ") + "]"
		q := fmt.Sprintf(
			`mutation($id: ID!, $c: ID!, $t: String) { deliveryMoveCar(id: $id, carId: $c, directions: %s, ownerToken: $t) { id } }`,
			list)
		if err := c.mutate(ctx, q, map[string]any{"id": c.ID, "c": carID, "t": c.Token}); err != nil {
			return fmt.Errorf("move %s: %w", carID, err)
		}
	}
	return nil
}
