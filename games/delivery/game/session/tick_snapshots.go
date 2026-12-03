package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// Tick snapshots are the replayable per-tick log: one row per completed tick,
// written from the engine's tick hook. platform_sessions remains the
// authoritative save; these rows are derived data, so a failed or dropped write
// never affects the game.
const (
	// snapshotWriteTimeout bounds one batch write. It is generous because the
	// writer is asynchronous and a slow flush only delays snapshots, not ticks.
	snapshotWriteTimeout = 10 * time.Second
	// snapshotQueueSize is how many frames may wait for the database. A tick is
	// never blocked by storage: when the queue is full the new frame is dropped
	// and counted.
	snapshotQueueSize = 1024
	// snapshotBatchSize caps how many rows one transaction inserts.
	snapshotBatchSize = 128
	// snapshotFlushInterval is how long the first frame of a batch waits for
	// company before it is written.
	snapshotFlushInterval = 250 * time.Millisecond
)

// TickSnapshot is one stored world frame.
type TickSnapshot struct {
	SessionID  string
	Tick       int64
	RecordedAt time.Time
	// DurationSeconds is the wall-clock time from the session's first recorded
	// frame to this one, rounded down. The first frame is always 0.
	DurationSeconds int
	State           engine.SavedState
}

// TickSnapshotQuery is one page request against a session's tick log.
// Zero bounds mean "unset"; recorded ticks start at 1.
type TickSnapshotQuery struct {
	FromTick  int64
	ToTick    int64
	AfterTick int64
	Limit     int
}

// Tick snapshot page limits. The reader enforces them so every caller, not
// just GraphQL, gets a bounded response.
const (
	defaultTickSnapshotLimit = 100
	maxTickSnapshotLimit     = 500
)

// snapshotOp is one queued write or delete. Deletes travel through the same
// queue as frames so they cannot be overtaken by a batch that was recorded
// before the session was deleted.
type snapshotOp struct {
	sessionID string
	tick      int64
	state     []byte
	// Order-state gauges for this tick, feeding the analytics series.
	openOrders       int
	unassignedOrders int
	carryingOrders   int
	// netWorth and score are per-tick levels captured with the frame, so a chart
	// can show capital and progress rather than only cash movements.
	netWorth int
	score    int
	// onTimeStreak is the ledger's consecutive on-time delivery run at this
	// tick. It is a level, not a counter: a late delivery or an expiry resets
	// it, which is only visible if every tick is recorded.
	onTimeStreak int
	// tows is the ledger's paid-recall count at this tick. The cash ledger
	// cannot rebuild it because a clamped tow records no cash row.
	tows int
	// fleet is the per-car-class census at this tick, ordered by class key.
	// Fleet size and mix are levels a cash ledger cannot rebuild, so they are
	// recorded here rather than derived later.
	fleet []fleetCount
	// del removes the session's rows instead of inserting a frame.
	del bool
	// ack receives the delete's result; nil for inserts.
	ack chan error
}

// tickSnapshotRecorder buffers per-tick frames and writes them in batches.
//
// It exists as a separate, asynchronous writer because the tick clock must
// never wait on PostgreSQL: a database slower than the tick rate would stall
// the simulation. The trade-off is that a full queue drops frames, which is
// acceptable for derived replay data and is reported once per recorder.
type tickSnapshotRecorder struct {
	pool *pgxpool.Pool

	mu     sync.RWMutex
	closed bool
	ch     chan snapshotOp

	done      chan struct{}
	closeOnce sync.Once
	dropped   atomic.Int64
	// dropLogged makes the first drop the only one that logs; a saturated
	// recorder would otherwise flood the log at the tick rate.
	dropLogged atomic.Bool
	// err is the last write failure, read after done is closed.
	err error
}

// newTickSnapshotRecorder starts a recorder that keeps every completed tick
// for the life of the session: frames go to delivery_tick_snapshots and the
// order gauges to delivery_order_ticks. Rows are removed only when their
// session is deleted.
func newTickSnapshotRecorder(pool *pgxpool.Pool) *tickSnapshotRecorder {
	r := &tickSnapshotRecorder{
		pool: pool,
		ch:   make(chan snapshotOp, snapshotQueueSize),
		done: make(chan struct{}),
	}
	go r.run()
	return r
}

// Timing returns the wall-clock time of a session's first and last recorded
// frames. Both are zero when the session has no frames. It is derived data, so
// callers treat an error as "unknown" rather than failing the load.
func (r *tickSnapshotRecorder) Timing(ctx context.Context, sessionID string) (first, last time.Time, err error) {
	if r == nil {
		return time.Time{}, time.Time{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotWriteTimeout)
	defer cancel()
	var firstAt, lastAt *time.Time
	if err := r.pool.QueryRow(ctx, `
SELECT min(created_at), max(created_at)
FROM delivery_tick_snapshots
WHERE session_id = $1`, sessionID).Scan(&firstAt, &lastAt); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if firstAt != nil {
		first = *firstAt
	}
	if lastAt != nil {
		last = *lastAt
	}
	return first, last, nil
}

// Record queues one completed tick. It is called from the engine tick hook,
// with the session lock held, and never blocks: the frame is encoded here so
// the queued bytes are immutable, then dropped if the writer is behind.
func (r *tickSnapshotRecorder) Record(sessionID string, frame engine.SavedState, netWorth, score int) {
	if r == nil {
		return
	}
	open, unassigned, carrying := orderCounts(frame.Orders)
	fleet := fleetCounts(frame.Cars)
	blob, err := json.Marshal(frame)
	if err != nil {
		// The frame is engine-owned JSON; a marshal failure is a programming
		// error, and losing one snapshot must not take the session down. The
		// gauges are still queued: they do not depend on the encoded frame.
		slog.Default().Warn("delivery tick snapshot: marshal", "session", sessionID, "tick", frame.Tick, "err", err)
		blob = nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return
	}
	op := snapshotOp{
		sessionID:        sessionID,
		tick:             frame.Tick,
		state:            blob,
		openOrders:       open,
		unassignedOrders: unassigned,
		carryingOrders:   carrying,
		fleet:            fleet,
		netWorth:         netWorth,
		score:            score,
	}
	if frame.Ledger != nil {
		op.onTimeStreak = frame.Ledger.OnTimeStreak
		op.tows = frame.Ledger.Tows
	}
	select {
	case r.ch <- op:
	default:
		if r.dropped.Add(1) == 1 && !r.dropLogged.Swap(true) {
			slog.Default().Warn("delivery tick snapshot: queue full, dropping frames",
				"session", sessionID, "tick", frame.Tick)
		}
	}
}

// orderCounts is the gauge set for one completed tick: live orders, those
// still waiting for a car, and those already picked up. An order is
// "unassigned" only while pending with no car; assigning it moves it to
// OrderAssigned, which is open but neither waiting nor carried.
func orderCounts(orders []*engine.Order) (open, unassigned, carrying int) {
	for _, o := range orders {
		if o == nil || o.State.Terminal() {
			continue
		}
		open++
		switch o.State {
		case engine.OrderPending:
			if o.AssignedCar == "" {
				unassigned++
			}
		case engine.OrderPickedUp:
			carrying++
		}
	}
	return open, unassigned, carrying
}

// fleetTotalClass is the class key of the whole-fleet total row in
// delivery_fleet_ticks. The empty string cannot collide with a catalogue class
// key, and it keeps both fleet charts a single-row-per-tick read.
const fleetTotalClass = ""

// fleetCount is one class's car count at a tick.
type fleetCount struct {
	Class string
	Cars  int
}

// fleetCounts is the census for one completed tick: one entry per class present
// in the fleet, plus the total under fleetTotalClass. Classes with no cars are
// omitted so an empty hold writes one row rather than one row per class in the
// catalogue; the per-class chart then reads only classes that ever existed.
func fleetCounts(cars []*engine.Car) []fleetCount {
	byClass := map[string]int{}
	total := 0
	for _, c := range cars {
		if c == nil {
			continue
		}
		byClass[c.ClassName]++
		total++
	}
	out := make([]fleetCount, 0, len(byClass)+1)
	out = append(out, fleetCount{Class: fleetTotalClass, Cars: total})
	for class, n := range byClass {
		if class == fleetTotalClass {
			// A car with no class would otherwise land on the total row.
			class = "unknown"
		}
		out = append(out, fleetCount{Class: class, Cars: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Class < out[j].Class })
	return out
}

func (r *tickSnapshotRecorder) run() {
	defer close(r.done)
	pending := make([]snapshotOp, 0, snapshotBatchSize)
	var flush <-chan time.Time
	for {
		select {
		case op, ok := <-r.ch:
			if !ok {
				if len(pending) > 0 {
					r.flush(pending)
				}
				return
			}
			if op.del {
				// Frames queued before the delete belong to this session and
				// must land before it, otherwise they would resurrect rows the
				// delete just removed.
				if len(pending) > 0 {
					r.flush(pending)
					pending = pending[:0]
					flush = nil
				}
				op.ack <- r.deleteRows(op.sessionID)
				continue
			}
			pending = append(pending, op)
			if len(pending) == 1 {
				flush = time.After(snapshotFlushInterval)
			}
			if len(pending) >= snapshotBatchSize {
				r.flush(pending)
				pending = pending[:0]
				flush = nil
			}
		case <-flush:
			r.flush(pending)
			pending = pending[:0]
			flush = nil
		}
	}
}

// flush writes one batch of frames and order gauges in a single transaction,
// so a deleted session can never leave a partial batch behind. Nothing is
// pruned: a session keeps its whole tick history until it is deleted.
func (r *tickSnapshotRecorder) flush(batch []snapshotOp) {
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), snapshotWriteTimeout)
	defer cancel()

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		r.fail("begin", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	frames := &pgx.Batch{}
	for _, op := range batch {
		if op.state == nil {
			continue // marshal failed for this frame; the gauge still counts
		}
		frames.Queue(`
INSERT INTO delivery_tick_snapshots (session_id, tick, state)
VALUES ($1, $2, $3)
ON CONFLICT (session_id, tick) DO NOTHING`, op.sessionID, op.tick, string(op.state))
	}
	if frames.Len() > 0 {
		if err := tx.SendBatch(ctx, frames).Close(); err != nil {
			r.fail("insert", err)
			return
		}
	}

	gauges := &pgx.Batch{}
	for _, op := range batch {
		gauges.Queue(`
INSERT INTO delivery_order_ticks (session_id, tick, open_orders, unassigned_orders, carrying_orders, on_time_streak, net_worth, score, tows)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (session_id, tick) DO NOTHING`, op.sessionID, op.tick, op.openOrders, op.unassignedOrders, op.carryingOrders, op.onTimeStreak, op.netWorth, op.score, op.tows)
	}
	if err := tx.SendBatch(ctx, gauges).Close(); err != nil {
		r.fail("insert gauges", err)
		return
	}

	fleet := &pgx.Batch{}
	for _, op := range batch {
		for _, f := range op.fleet {
			fleet.Queue(`
INSERT INTO delivery_fleet_ticks (session_id, tick, car_class, cars)
VALUES ($1, $2, $3, $4)
ON CONFLICT (session_id, tick, car_class) DO NOTHING`, op.sessionID, op.tick, f.Class, f.Cars)
		}
	}
	if fleet.Len() > 0 {
		if err := tx.SendBatch(ctx, fleet).Close(); err != nil {
			r.fail("insert fleet", err)
			return
		}
	}

	if err := tx.Commit(ctx); err != nil {
		r.fail("commit", err)
	}
}

func (r *tickSnapshotRecorder) fail(op string, err error) {
	r.err = err
	slog.Default().Warn("delivery tick snapshot: write", "op", op, "err", err)
}

// deleteRows removes a session's frames. It runs on the writer goroutine, so
// it is already ordered after every frame recorded before the delete.
func (r *tickSnapshotRecorder) deleteRows(sessionID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), snapshotWriteTimeout)
	defer cancel()
	if _, err := r.pool.Exec(ctx,
		`DELETE FROM delivery_tick_snapshots WHERE session_id = $1`, sessionID); err != nil {
		slog.Default().Warn("delivery tick snapshot: delete", "session", sessionID, "err", err)
		return err
	}
	if _, err := r.pool.Exec(ctx,
		`DELETE FROM delivery_order_ticks WHERE session_id = $1`, sessionID); err != nil {
		slog.Default().Warn("delivery order ticks: delete", "session", sessionID, "err", err)
		return err
	}
	if _, err := r.pool.Exec(ctx,
		`DELETE FROM delivery_fleet_ticks WHERE session_id = $1`, sessionID); err != nil {
		slog.Default().Warn("delivery fleet ticks: delete", "session", sessionID, "err", err)
		return err
	}
	return nil
}

// deleteSession asks the writer to remove a session's frames and waits for the
// result. The table has no foreign key to platform_sessions (a session ticks
// before its first save), so deletion is explicit and lives next to the session
// delete.
func (r *tickSnapshotRecorder) deleteSession(sessionID string) error {
	if r == nil {
		return nil
	}
	op := snapshotOp{sessionID: sessionID, del: true, ack: make(chan error, 1)}
	r.mu.RLock()
	if r.closed {
		r.mu.RUnlock()
		return nil
	}
	select {
	case r.ch <- op:
		r.mu.RUnlock()
	case <-time.After(snapshotWriteTimeout):
		r.mu.RUnlock()
		return errors.New("delivery tick snapshot: delete queue is full")
	}
	select {
	case err := <-op.ack:
		return err
	case <-time.After(snapshotWriteTimeout):
		return errors.New("delivery tick snapshot: delete timed out")
	}
}

// Load returns one page of recorded frames for a session, oldest first.
//
// Bounds are inclusive; AfterTick is exclusive and wins over FromTick when it
// is higher, which is what makes keyset paging correct. The limit is normalized
// here (default 100, cap 500).
func (r *tickSnapshotRecorder) Load(ctx context.Context, sessionID string, q TickSnapshotQuery) ([]TickSnapshot, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = defaultTickSnapshotLimit
	}
	if limit > maxTickSnapshotLimit {
		limit = maxTickSnapshotLimit
	}
	from := q.FromTick
	if q.AfterTick+1 > from {
		from = q.AfterTick + 1
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotWriteTimeout)
	defer cancel()
	rows, err := r.pool.Query(ctx, `
WITH bounds AS (
	SELECT min(created_at) AS first_at
	FROM delivery_tick_snapshots
	WHERE session_id = $1
)
SELECT tick, state, created_at,
       COALESCE(EXTRACT(EPOCH FROM (created_at - bounds.first_at)), 0)::double precision
FROM delivery_tick_snapshots, bounds
WHERE session_id = $1
  AND ($2 = 0 OR tick >= $2)
  AND ($3 = 0 OR tick <= $3)
ORDER BY tick
LIMIT $4`, sessionID, from, q.ToTick, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TickSnapshot
	for rows.Next() {
		snap := TickSnapshot{SessionID: sessionID}
		var blob []byte
		var elapsed float64
		if err := rows.Scan(&snap.Tick, &blob, &snap.RecordedAt, &elapsed); err != nil {
			return nil, err
		}
		snap.DurationSeconds = int(elapsed)
		if err := json.Unmarshal(blob, &snap.State); err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	return out, rows.Err()
}

// Close stops the writer and flushes what is already queued. The session tick
// loops must be stopped first, or a late frame races the closed channel.
func (r *tickSnapshotRecorder) Close() error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		close(r.ch)
		r.mu.Unlock()
	})
	<-r.done
	return r.err
}
