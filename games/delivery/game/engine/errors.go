package engine

import "errors"

// Caller-facing lookup failures. They are sentinels so a transport can map a
// missing entity to NOT_FOUND instead of guessing from the message.
var (
	ErrNoCar         = errors.New("no car")
	ErrNoOrder       = errors.New("no order")
	ErrNoDepot       = errors.New("no depot")
	ErrNoCustomer    = errors.New("no customer")
	ErrMoveQueueFull = errors.New("move queue full")
	// ErrOffGrid reports a tile coordinate outside the city.
	ErrOffGrid = errors.New("off grid")
	// ErrRunOver is returned by every world-changing method once the run has
	// ended (bankruptcy or retirement).
	ErrRunOver = errors.New("run over")
)
