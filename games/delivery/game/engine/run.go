package engine

import "fmt"

// Mode is how a run treats failure. Standard runs can end (bankruptcy,
// retirement); relaxed runs never end by bankruptcy and exist for players who
// want the sandbox. The mode is chosen once, at tick 0.
type Mode string

const (
	ModeStandard Mode = "standard"
	ModeRelaxed  Mode = "relaxed"
)

// Valid reports whether m is a known mode.
func (m Mode) Valid() bool { return m == ModeStandard || m == ModeRelaxed }

// Why a run ended.
const (
	EndBankrupt = "bankrupt"
	EndRetired  = "retired"
)

// SetMode picks the run mode. It is only allowed before the first tick, so a
// run cannot switch to relaxed once it is failing.
func (w *World) SetMode(m Mode) error {
	if err := w.guard(); err != nil {
		return err
	}
	if !m.Valid() {
		return fmt.Errorf("unknown mode %q", m)
	}
	if w.Tick != 0 {
		return fmt.Errorf("mode can only be set at tick 0")
	}
	w.Mode = m
	return nil
}

// EndRun finishes the run: the world pauses permanently and every world
// changing method starts returning ErrRunOver. Ending twice keeps the first
// reason and the first score.
//
// The score is frozen here rather than recomputed on read: it reads the fleet
// and the ledger, and a finished run must report the number it ended with even
// if a later release changes how either is valued.
func (w *World) EndRun(reason string) {
	if w.RunOver {
		return
	}
	w.FinalScore = w.Score()
	w.RunOver = true
	w.EndReason = reason
	w.EndTick = w.Tick
	w.Paused = true
	w.emit(EventRunOver, nil, "The run is over ("+reason+").")
}

// Retire ends the run by choice, freezing the score and the run's mode.
func (w *World) Retire() error {
	if err := w.guard(); err != nil {
		return err
	}
	w.EndRun(EndRetired)
	return nil
}

// guard is the single "is the run over?" check. Every method that changes the
// world on behalf of a player must call it first; new mutations must too.
func (w *World) guard() error {
	if w.RunOver {
		return ErrRunOver
	}
	return nil
}
