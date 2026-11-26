package main

import (
	"fmt"
	"strings"
)

// memory.go is what carries over between turns. The LLM gets each request
// fresh, so continuity comes from three places only: its own notebook, the
// outcomes of its recent turns, and facts the snapshot does not hold (how long
// a car has been idle, the recent order rate).

// recentTurns is how many past turns the prompt replays.
const recentTurns = 6

// TurnRecord is one finished turn: what was decided and what followed.
type TurnRecord struct {
	Turn, Tick, EndTick int
	Plan                string
	Refused             int
	Woke                string
	Delivered, Late     int
	Expired             int
	Cash                float64
	Reputation          float64
}

func (t TurnRecord) String() string {
	refused := ""
	if t.Refused > 0 {
		refused = fmt.Sprintf(" (%d refused)", t.Refused)
	}
	return fmt.Sprintf("turn %d, tick %d->%d: %s%s => delivered +%d, late +%d, expired +%d, cash %+.0f, reputation %+.2f; woke: %s",
		t.Turn, t.Tick, t.EndTick, t.Plan, refused, t.Delivered, t.Late, t.Expired, t.Cash, t.Reputation, t.Woke)
}

type demandSample struct{ tick, spawned int }

type Memory struct {
	Notebook    string
	Turns       []TurnRecord
	LastResults []Result
	lastBusy    map[string]int // car id -> last tick it held a live order
	demand      []demandSample
	// quoted holds orders seen assigned at least once: the engine re-quotes a
	// deadline on the first assignment only.
	quoted map[string]bool
}

func newMemory() *Memory { return &Memory{lastBusy: map[string]int{}, quoted: map[string]bool{}} }

// observe records which cars are working, which orders have had their one
// re-quote, and the lifetime order count.
func (m *Memory) observe(s *Snapshot) {
	for _, car := range s.Cars {
		if len(s.LiveOrdersFor(car.ID)) > 0 {
			m.lastBusy[car.ID] = s.Tick
		}
	}
	for _, o := range s.OpenOrders {
		if o.State != "PENDING" {
			m.quoted[o.ID] = true
		}
	}
	if n := len(m.demand); n == 0 || m.demand[n-1].tick != s.Tick {
		m.demand = append(m.demand, demandSample{s.Tick, s.Ledger.OrdersSpawned})
	}
}

// idleFor is the ticks since the car last held an order, or -1 when this run
// never saw it busy.
func (m *Memory) idleFor(id string, tick int) int {
	at, ok := m.lastBusy[id]
	if !ok {
		return -1
	}
	return tick - at
}

// demandLine reports the order rate over the recent window against the run so
// far, so a rising or falling demand is a fact rather than an impression.
func (m *Memory) demandLine(s *Snapshot, window int) string {
	if s.Tick <= 0 {
		return ""
	}
	life := float64(s.Ledger.OrdersSpawned) * 100 / float64(s.Tick)
	var base *demandSample
	for i := range m.demand {
		if m.demand[i].tick >= s.Tick-window {
			base = &m.demand[i]
			break
		}
	}
	if base == nil || s.Tick-base.tick < window/3 {
		return fmt.Sprintf("Demand: %d orders raised in %d ticks (%.1f per 100 ticks).", s.Ledger.OrdersSpawned, s.Tick, life)
	}
	span := s.Tick - base.tick
	recent := s.Ledger.OrdersSpawned - base.spawned
	return fmt.Sprintf("Demand: %d orders raised in the last %d ticks (%.1f per 100), %.1f per 100 over the whole run.",
		recent, span, float64(recent)*100/float64(span), life)
}

// record closes a turn with its outcome between the decision snapshot and the
// snapshot it woke on.
func (m *Memory) record(turn int, p Plan, results []Result, dropped []string, from, to *Snapshot, woke string) {
	refused := len(dropped)
	for _, r := range results {
		if !r.OK {
			refused++
		}
	}
	m.Turns = append(m.Turns, TurnRecord{
		Turn: turn, Tick: from.Tick, EndTick: to.Tick,
		Plan:       p.summary(),
		Refused:    refused,
		Woke:       woke,
		Delivered:  to.Ledger.Deliveries - from.Ledger.Deliveries,
		Late:       to.Ledger.LateDeliveries - from.Ledger.LateDeliveries,
		Expired:    to.Ledger.ExpiredOrders - from.Ledger.ExpiredOrders,
		Cash:       to.Ledger.Money - from.Ledger.Money,
		Reputation: to.Ledger.Reputation - from.Ledger.Reputation,
	})
	if len(m.Turns) > recentTurns {
		m.Turns = m.Turns[len(m.Turns)-recentTurns:]
	}
	m.LastResults = results
	for _, d := range dropped {
		m.LastResults = append(m.LastResults, Result{Action: "plan", Detail: d})
	}
	m.Notebook = strings.TrimSpace(p.Notebook)
}
