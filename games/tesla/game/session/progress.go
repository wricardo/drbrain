package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/wricardo/drbrain/games/tesla/game/service"
)

// Per-move progress log. Tesla has no clock, so the analytics axis is the
// move number: one row per attempted move plus a marker row per reset, written
// from the service mutation path. platform_sessions stays authoritative; these
// rows are derived and are deleted with their session.
const (
	// progressWriteTimeout bounds one batch insert.
	progressWriteTimeout = 10 * time.Second
	// progressQueueSize is how many rows may wait for the database. A move is
	// never blocked by storage: when the queue is full the row is dropped and
	// counted.
	progressQueueSize = 4096
	// progressBatchSize caps how many rows one transaction inserts.
	progressBatchSize = 256
	// progressFlushInterval is how long the first row of a batch waits for
	// company before it is written.
	progressFlushInterval = 250 * time.Millisecond

	// MaxProgressSessions bounds one analytics query so a client cannot ask for
	// an unbounded overlay. It matches the frontend's overlay cap.
	MaxProgressSessions = 6
	// maxProgressPoints bounds one session's downsampled series.
	maxProgressPoints = 2000
)

// progressOp is one queued write or delete. Deletes travel through the same
// queue as rows so they cannot be overtaken by a batch recorded before the
// session was deleted.
type progressOp struct {
	sessionID string
	row       service.MoveProgress
	del       bool
	ack       chan error
}

// progressStore records and reads per-move progress. It satisfies
// service.ProgressStore.
type progressStore struct {
	pool *pgxpool.Pool

	mu     sync.RWMutex
	closed bool
	ch     chan progressOp
	done   chan struct{}

	closeOnce sync.Once
	dropped   atomic.Int64
	logged    atomic.Bool
}

// NewProgressStore starts the asynchronous writer over an already migrated
// pool. Rows are committed in batches by one goroutine, so neither a single
// move nor a 50-move bulk call ever waits on PostgreSQL.
func NewProgressStore(pool *pgxpool.Pool) service.ProgressStore {
	p := &progressStore{
		pool: pool,
		ch:   make(chan progressOp, progressQueueSize),
		done: make(chan struct{}),
	}
	go p.run()
	return p
}

// Record queues one row. It never blocks: the row is dropped when the writer is
// behind, because progress is derived data and the move already happened.
func (p *progressStore) Record(sessionID string, row service.MoveProgress) {
	if p == nil || sessionID == "" {
		return
	}
	p.enqueue(sessionID, row, nil)
}

// RecordSync writes one row on the writer goroutine and waits for it to commit,
// so the row is readable the moment it returns. Used for a reset marker: the
// client refetches on the new reset count, and it must not read the previous
// attempt's numbers.
func (p *progressStore) RecordSync(sessionID string, row service.MoveProgress) error {
	if p == nil || sessionID == "" {
		return nil
	}
	ack := make(chan error, 1)
	if !p.enqueue(sessionID, row, ack) {
		return errors.New("tesla progress: writer is closed")
	}
	select {
	case err := <-ack:
		return err
	case <-time.After(progressWriteTimeout):
		return errors.New("tesla progress: write timed out")
	}
}

// enqueue hands one row to the writer. It reports false when the row could not
// be queued (closed writer, or a full queue for a row without an ack).
func (p *progressStore) enqueue(sessionID string, row service.MoveProgress, ack chan error) bool {
	if row.Kind == "" {
		row.Kind = service.ProgressMove
	}
	p.mu.RLock()
	if p.closed {
		p.mu.RUnlock()
		return false
	}
	defer p.mu.RUnlock()
	if ack == nil {
		select {
		case p.ch <- progressOp{sessionID: sessionID, row: row}:
		default:
			if p.dropped.Add(1) == 1 && !p.logged.Swap(true) {
				slog.Default().Warn("tesla progress: queue full, dropping rows", "session", sessionID)
			}
		}
		return true
	}
	select {
	case p.ch <- progressOp{sessionID: sessionID, row: row, ack: ack}:
		return true
	case <-time.After(progressWriteTimeout):
		return false
	}
}

// Close stops the writer after the rows already queued are flushed. Tests use
// it to read a deterministic log; production closes it on game shutdown.
func (p *progressStore) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		close(p.ch)
		<-p.done
	})
	return nil
}

// Delete removes a session's rows and waits for the result.
func (p *progressStore) Delete(sessionID string) error {
	if p == nil || sessionID == "" {
		return nil
	}
	op := progressOp{sessionID: sessionID, del: true, ack: make(chan error, 1)}
	p.mu.RLock()
	if p.closed {
		p.mu.RUnlock()
		return nil
	}
	select {
	case p.ch <- op:
		p.mu.RUnlock()
	case <-time.After(progressWriteTimeout):
		p.mu.RUnlock()
		return errors.New("tesla progress: delete queue is full")
	}
	select {
	case err := <-op.ack:
		return err
	case <-time.After(progressWriteTimeout):
		return errors.New("tesla progress: delete timed out")
	}
}

func (p *progressStore) run() {
	defer close(p.done)
	pending := make([]progressOp, 0, progressBatchSize)
	var flush <-chan time.Time
	for {
		select {
		case op, ok := <-p.ch:
			if !ok {
				if len(pending) > 0 {
					p.flush(pending)
				}
				return
			}
			if op.del {
				// Rows queued before the delete belong to this session and must
				// land first, otherwise they would resurrect a deleted session.
				if len(pending) > 0 {
					p.flush(pending)
					pending = pending[:0]
					flush = nil
				}
				op.ack <- p.deleteRows(op.sessionID)
				continue
			}
			if op.ack != nil {
				// An awaited row is ordered: flush everything queued before it so
				// the caller's read cannot observe an older state, then write it
				// and report the result.
				if len(pending) > 0 {
					p.flush(pending)
					pending = pending[:0]
					flush = nil
				}
				op.ack <- p.write([]progressOp{op})
				continue
			}
			pending = append(pending, op)
			if len(pending) == 1 {
				flush = time.After(progressFlushInterval)
			}
			if len(pending) >= progressBatchSize {
				p.flush(pending)
				pending = pending[:0]
				flush = nil
			}
		case <-flush:
			p.flush(pending)
			pending = pending[:0]
			flush = nil
		}
	}
}

func (p *progressStore) flush(batch []progressOp) {
	if err := p.write(batch); err != nil {
		slog.Default().Warn("tesla progress: insert", "err", err)
	}
}

// write inserts one batch and returns the first error, so an awaited row can
// report it and a queued batch can log it.
func (p *progressStore) write(batch []progressOp) error {
	if len(batch) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), progressWriteTimeout)
	defer cancel()
	rows := &pgx.Batch{}
	for _, op := range batch {
		rows.Queue(`
INSERT INTO tesla_session_progress
    (session_id, move_number, reset_count, segment_moves, parks, kind)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (session_id, move_number, reset_count) DO UPDATE SET
    segment_moves = EXCLUDED.segment_moves,
    parks         = EXCLUDED.parks,
    kind          = EXCLUDED.kind`,
			op.sessionID, op.row.Move, op.row.Resets, op.row.SegmentMoves, op.row.Parks,
			string(op.row.Kind))
	}
	return p.pool.SendBatch(ctx, rows).Close()
}

func (p *progressStore) deleteRows(sessionID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), progressWriteTimeout)
	defer cancel()
	if _, err := p.pool.Exec(ctx,
		`DELETE FROM tesla_session_progress WHERE session_id = $1`, sessionID); err != nil {
		slog.Default().Warn("tesla progress: delete", "session", sessionID, "err", err)
		return err
	}
	return nil
}

// progressValue maps a metric to its stored column. Only package constants
// reach the SQL, never caller input.
func progressValue(metric service.ProgressMetric) (string, bool) {
	switch metric {
	case service.ProgressTotalMoves:
		// The stored move number is the cumulative count; the series exposes it
		// as a value so it can be charted beside the per-attempt counters.
		return "move_number::double precision", true
	case service.ProgressResets:
		return "reset_count::double precision", true
	case service.ProgressParksSinceReset:
		return "parks::double precision", true
	case service.ProgressMovesSinceReset:
		return "segment_moves::double precision", true
	}
	return "", false
}

// ProgressHistory returns each requested session's series for one metric,
// downsampled onto a shared move axis.
//
// Every metric is a level, so a bucket keeps the last row in it: resets climb,
// while parks and moves since the last reset drop back to zero at a reset
// marker. A window starting mid-run is anchored at the level in force at
// fromMove, so the line enters the window at the right height.
func (p *progressStore) ProgressHistory(ctx context.Context, q service.ProgressQuery) ([]service.ProgressSeries, error) {
	if p == nil {
		return nil, nil
	}
	if p.pool == nil {
		return nil, fmt.Errorf("progress history: store is unavailable")
	}
	expr, ok := progressValue(q.Metric)
	if !ok {
		return nil, fmt.Errorf("%w: %q", service.ErrProgressMetric, q.Metric)
	}
	ids, err := validProgressIDs(q.IDs)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []service.ProgressSeries{}, nil
	}
	maxPoints := q.MaxPoints
	if maxPoints <= 0 {
		maxPoints = 500
	}
	if maxPoints < 10 {
		maxPoints = 10
	}
	if maxPoints > maxProgressPoints {
		maxPoints = maxProgressPoints
	}

	var toMove *int64
	if q.ToMove != nil {
		v := *q.ToMove
		if v < 0 {
			v = 0
		}
		toMove = &v
	}

	ctx, cancel := context.WithTimeout(ctx, progressWriteTimeout)
	defer cancel()

	// The window's top is the newest recorded row inside the requested bound.
	rows, err := p.pool.Query(ctx, `
SELECT session_id, max(move_number)
FROM tesla_session_progress
WHERE session_id = ANY($1)
  AND ($2::bigint IS NULL OR move_number <= $2)
GROUP BY session_id`, ids, toMove)
	if err != nil {
		return nil, fmt.Errorf("progress history: select bounds: %w", err)
	}
	last := map[string]int64{}
	var hi int64
	for rows.Next() {
		var id string
		var top int64
		if err := rows.Scan(&id, &top); err != nil {
			rows.Close()
			return nil, fmt.Errorf("progress history: scan bounds: %w", err)
		}
		last[id] = top
		if top > hi {
			hi = top
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("progress history: select bounds: %w", err)
	}
	rows.Close()
	if len(last) == 0 {
		return []service.ProgressSeries{}, nil
	}

	var lo int64
	if q.FromMove != nil && *q.FromMove > 0 {
		lo = *q.FromMove
	}
	if hi < lo {
		return []service.ProgressSeries{}, nil
	}
	span := hi - lo
	width := int64(1)
	if span > int64(maxPoints) {
		width = (span + int64(maxPoints) - 1) / int64(maxPoints)
	}
	lo = (lo / width) * width

	anchors := map[string]float64{}
	rows, err = p.pool.Query(ctx, fmt.Sprintf(`
SELECT DISTINCT ON (session_id) session_id, %s
FROM tesla_session_progress
WHERE session_id = ANY($1)
  AND move_number <= $2
ORDER BY session_id, move_number DESC, reset_count DESC`, expr), ids, lo)
	if err != nil {
		return nil, fmt.Errorf("progress history: select anchors: %w", err)
	}
	for rows.Next() {
		var id string
		var value float64
		if err := rows.Scan(&id, &value); err != nil {
			rows.Close()
			return nil, fmt.Errorf("progress history: scan anchor: %w", err)
		}
		anchors[id] = value
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("progress history: select anchors: %w", err)
	}
	rows.Close()

	points := map[string][]service.ProgressPoint{}
	rows, err = p.pool.Query(ctx, fmt.Sprintf(`
SELECT session_id, (move_number / $2::bigint) * $2::bigint AS bucket,
       (array_agg(%s ORDER BY move_number DESC, reset_count DESC))[1]::double precision
FROM tesla_session_progress
WHERE session_id = ANY($1)
  AND move_number >= $3
  AND move_number <= $4
GROUP BY session_id, bucket
ORDER BY session_id, bucket`, expr), ids, width, lo, hi)
	if err != nil {
		return nil, fmt.Errorf("progress history: select points: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var bucket int64
		var value float64
		if err := rows.Scan(&id, &bucket, &value); err != nil {
			return nil, fmt.Errorf("progress history: scan point: %w", err)
		}
		points[id] = append(points[id], service.ProgressPoint{Move: bucket, Value: value})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("progress history: read points: %w", err)
	}

	out := make([]service.ProgressSeries, 0, len(ids))
	for _, id := range ids {
		series := points[id]
		if anchor, ok := anchors[id]; ok && (len(series) == 0 || series[0].Move > lo) {
			series = append([]service.ProgressPoint{{Move: lo, Value: anchor}}, series...)
		}
		if len(series) == 0 {
			continue
		}
		out = append(out, service.ProgressSeries{SessionID: id, Points: series})
	}
	return out, nil
}

// validProgressIDs bounds and de-duplicates a query's session ids, keeping the
// caller's order so the response is stable.
func validProgressIDs(ids []string) ([]string, error) {
	if len(ids) > MaxProgressSessions {
		return nil, fmt.Errorf("%w: at most %d per query", service.ErrProgressLimit, MaxProgressSessions)
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if err := validateSessionID(id); err != nil {
			return nil, fmt.Errorf("%w: %q", service.ErrProgressID, id)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}
