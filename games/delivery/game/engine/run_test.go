package engine

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestRetireFreezesTheWorld(t *testing.T) {
	w := orderWorld(t)
	for range 5 {
		w.Advance()
	}
	tick := w.Tick
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	if !w.RunOver || w.EndReason != EndRetired || w.EndTick != tick || !w.Paused {
		t.Fatalf("after retire: over=%v reason=%q tick=%d paused=%v", w.RunOver, w.EndReason, w.EndTick, w.Paused)
	}
	if evs := w.Advance(); evs != nil || w.Tick != tick {
		t.Fatalf("Advance moved a finished world: tick %d -> %d", tick, w.Tick)
	}
	if evs := w.AdvanceNoPause(); evs != nil || w.Tick != tick {
		t.Fatalf("AdvanceNoPause moved a finished world: tick %d -> %d", tick, w.Tick)
	}
	if err := w.Retire(); !errors.Is(err, ErrRunOver) {
		t.Fatalf("second Retire = %v, want ErrRunOver", err)
	}
}

// Every method a player can call must refuse once the run is over; a new
// mutation that forgets guard() belongs in this table.
func TestEveryMutationRefusesAfterRetire(t *testing.T) {
	w := orderWorld(t)
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	car := w.Cars[0].ID
	calls := map[string]func() error{
		"QueueMove":     func() error { return w.QueueMove(car, North) },
		"ClearMoves":    func() error { return w.ClearMoves(car) },
		"AssignOrder":   func() error { return w.AssignOrder("ord_1", car) },
		"UnassignOrder": func() error { return w.UnassignOrder("ord_1") },
		"BuyCar":        func() error { _, err := w.BuyCar("scooter", "d1"); return err },
		"SellCar":       func() error { _, _, err := w.SellCar(car); return err },
		"Build":         func() error { _, err := w.Build(Position{X: 1, Y: 1}, BuildCharger); return err },
		"Tow":           func() error { return w.Tow(car) },
		"BuyCarClass":   func() error { return w.BuyCarClass("scooter") },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrRunOver) {
			t.Errorf("%s after retire = %v, want ErrRunOver", name, err)
		}
	}
}

func TestSetModeOnlyAtTickZero(t *testing.T) {
	w := orderWorld(t)
	if w.Mode != ModeStandard {
		t.Fatalf("default mode = %q", w.Mode)
	}
	if err := w.SetMode("bogus"); err == nil {
		t.Fatal("unknown mode accepted")
	}
	if err := w.SetMode(ModeRelaxed); err != nil || w.Mode != ModeRelaxed {
		t.Fatalf("SetMode relaxed at tick 0: %v (mode %q)", err, w.Mode)
	}
	w.Advance()
	if err := w.SetMode(ModeStandard); err == nil {
		t.Fatal("mode changed after the first tick")
	}
}

func TestRunStateRoundTripsThroughSave(t *testing.T) {
	w := orderWorld(t)
	if err := w.SetMode(ModeRelaxed); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		w.Advance()
	}
	if err := w.Retire(); err != nil {
		t.Fatal(err)
	}
	blob, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(blob, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Version != SavedStateVersion {
		t.Fatalf("saved version = %d, want %d", saved.Version, SavedStateVersion)
	}
	fresh := orderWorld(t)
	if err := fresh.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if fresh.Mode != ModeRelaxed || !fresh.RunOver || fresh.EndReason != EndRetired || fresh.EndTick != w.EndTick || !fresh.Paused {
		t.Fatalf("restored run state wrong: %+v", fresh)
	}
}

// A save written before run state existed has no version, mode or run keys.
func TestVersionOneSaveImportsAsLiveStandardRun(t *testing.T) {
	w := orderWorld(t)
	blob, err := json.Marshal(w.ExportState())
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(blob, &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"version", "mode", "run_over", "end_reason", "end_tick"} {
		delete(raw, k)
	}
	old, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	var saved SavedState
	if err := json.Unmarshal(old, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Version != 0 {
		t.Fatalf("v1 save decoded as version %d", saved.Version)
	}
	fresh := orderWorld(t)
	if err := fresh.ImportState(saved); err != nil {
		t.Fatal(err)
	}
	if fresh.Mode != ModeStandard || fresh.RunOver {
		t.Fatalf("v1 save imported as mode %q over=%v", fresh.Mode, fresh.RunOver)
	}
	saved.Version = SavedStateVersion + 1
	if err := orderWorld(t).ImportState(saved); err == nil {
		t.Fatal("a save from the future was accepted")
	}
}
