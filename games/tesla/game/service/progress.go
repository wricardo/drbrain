package service

import (
	"context"
	"errors"
	"log"
)

// This file defines the per-move progress analytics contract. The storage
// implementation lives in games/tesla/game/session/progress.go; the service
// only knows these interfaces so it never imports the session package.

// ProgressKind marks what a logged row is: an attempted move, or the reset
// that restarted the run.
type ProgressKind string

const (
	// ProgressStart is the run's opening row at move 0, so the charts start at
	// zero instead of at the first move that happened to be recorded.
	ProgressStart ProgressKind = "start"
	// ProgressMove is one attempted move (successful or rejected).
	ProgressMove ProgressKind = "move"
	// ProgressReset is a reset marker: the run restarted at this move number.
	ProgressReset ProgressKind = "reset"
)

// MoveProgress is one row of a session's progress log, taken from the engine
// state after the event.
type MoveProgress struct {
	// Move is TotalMoves: every attempt counts, exactly like the engine.
	Move int64
	// Resets is ResetCount after the event, so a reset marker already carries
	// the new count.
	Resets int
	// SegmentMoves is CurrentMovesCount, the attempts since the last reset.
	SegmentMoves int
	// Parks is Score, the parks collected since the last reset.
	Parks int
	// Kind separates the opening row, a move and a reset marker.
	Kind ProgressKind
}

// ProgressMetric names one stored series over the run's move axis. The axis is
// the total move count, which TOTAL_MOVES also exposes as data: it reads the
// same value back as a series so a chart can plot the run's growing length.
type ProgressMetric string

const (
	// ProgressTotalMoves is the cumulative attempt count at each move. It never
	// drops: a reset restarts the attempt but not the run's numbering.
	ProgressTotalMoves ProgressMetric = "TOTAL_MOVES"
	// ProgressResets is the cumulative reset count at each move.
	ProgressResets ProgressMetric = "RESETS"
	// ProgressParksSinceReset is the parks collected in the current segment.
	ProgressParksSinceReset ProgressMetric = "PARKS_SINCE_RESET"
	// ProgressMovesSinceReset is the attempts since the last reset.
	ProgressMovesSinceReset ProgressMetric = "MOVES_SINCE_RESET"
)

// ProgressPoint is one downsampled value at a move number.
type ProgressPoint struct {
	Move  int64
	Value float64
}

// ProgressSeries is one session's downsampled progress series.
type ProgressSeries struct {
	SessionID string
	Points    []ProgressPoint
}

// ProgressQuery selects sessions and a move window for the progress charts.
// FromMove and ToMove are pointers so an explicit zero is distinguishable from
// "unset".
type ProgressQuery struct {
	IDs       []string
	Metric    ProgressMetric
	FromMove  *int64
	ToMove    *int64
	MaxPoints int
}

// ProgressRecorder logs progress as the run advances. It must never block the
// caller: the game clock is a request thread and storage is derived data.
type ProgressRecorder interface {
	// Record queues a row and returns immediately. Used for per-move rows, where
	// a dropped write costs one sample and never the move.
	Record(sessionID string, p MoveProgress)
	// RecordSync writes a row and waits for it to commit. Used for a reset:
	// it is one deliberate action, and a client that refetches because the
	// reset count changed must not read the log from before it.
	RecordSync(sessionID string, p MoveProgress) error
	Delete(sessionID string) error
}

// ProgressReader answers the analytics charts from the stored log.
type ProgressReader interface {
	ProgressHistory(ctx context.Context, q ProgressQuery) ([]ProgressSeries, error)
}

// ProgressStore is the storage a game wires in when progress analytics are
// enabled. It is optional: without one, ProgressHistory returns no series and
// moves are simply not recorded.
type ProgressStore interface {
	ProgressRecorder
	ProgressReader
	// Close flushes queued rows and stops the writer.
	Close() error
}

// Errors a progress read can return. The transport maps them to GraphQL codes;
// they are sentinels so it never has to parse a message.
var (
	// ErrProgressMetric means the requested metric has no stored column.
	ErrProgressMetric = errors.New("progress: unknown metric")
	// ErrProgressLimit means too many sessions were requested at once.
	ErrProgressLimit = errors.New("progress: too many sessions")
	// ErrProgressID means a session id cannot name a save.
	ErrProgressID = errors.New("progress: invalid session id")
)

// ServiceOption configures optional service dependencies.
type ServiceOption func(*gameServiceImpl)

// WithProgress enables per-move progress recording and the progressHistory
// reader. Without it both are inert, so tools and tests that only need the
// engine keep working.
func WithProgress(store ProgressStore) ServiceOption {
	return func(s *gameServiceImpl) { s.progress = store }
}

// recordProgress logs the run's state after a move or reset. The engine state is
// read under the caller's service lock, so the row matches the mutation that
// produced it. It is best-effort: a nil store or a slow writer never affects the
// move the player already made.
//
// A reset is written through, not queued. The client refetches the log as soon
// as the reset count changes, and a queued marker would let that read return the
// previous attempt's numbers — which is exactly what a user watching the chart
// reset sees as "it did not reset".
func (s *gameServiceImpl) recordProgress(sess *Session, kind ProgressKind) {
	if s.progress == nil || sess == nil || sess.Engine == nil {
		return
	}
	state := sess.Engine.GetState()
	if state == nil {
		return
	}
	row := MoveProgress{
		Move:         int64(state.TotalMoves),
		Resets:       state.ResetCount,
		SegmentMoves: state.CurrentMovesCount,
		Parks:        state.Score,
		Kind:         kind,
	}
	if kind == ProgressReset {
		if err := s.progress.RecordSync(sess.ID, row); err != nil {
			// The gameplay state is already correct and saved; the chart will
			// catch up on the next fetch rather than failing the reset.
			log.Printf("tesla progress: record reset for %s: %v", sess.ID, err)
		}
		return
	}
	s.progress.Record(sess.ID, row)
}

// ProgressHistory answers the analytics charts from the stored per-move log.
// Unknown metrics are an error; a disabled store returns no series, so a
// feature flag cannot break a client that always asks.
func (s *gameServiceImpl) ProgressHistory(ctx context.Context, q ProgressQuery) ([]ProgressSeries, error) {
	if s.progress == nil {
		return []ProgressSeries{}, nil
	}
	return s.progress.ProgressHistory(ctx, q)
}
