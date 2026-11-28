package session

import (
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// TestSeqOrdersSameTickChanges covers the contract a subscriber relies on: seq
// moves on every state change, including the ones that leave the clock alone,
// so two frames sharing a tick are still orderable.
func TestSeqOrdersSameTickChanges(t *testing.T) {
	city, cfg := testCity(t)
	s, err := newWithStore("seqorder", city, cfg, "city", 3, nil, "", "", nil)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	defer s.Close()

	// A fresh session starts above the zero watermark a client initialises
	// with, so the first frame is never mistaken for "nothing seen yet".
	first := s.Snapshot()
	if first.Seq == 0 {
		t.Fatal("a new session reports seq 0, which a client cannot distinguish from unseen")
	}
	if first.Tick != 0 {
		t.Fatalf("new session tick = %d, want 0", first.Tick)
	}

	// Same-tick work: three queued steps and a rename all leave tick 0 alone.
	seen := []uint64{first.Seq}
	for range 3 {
		s.Do(func(w *engine.World) { _ = w.QueueMove("car_1", engine.North) })
		seen = append(seen, s.Snapshot().Seq)
	}
	s.Rename("Renamed")
	seen = append(seen, s.Snapshot().Seq)

	if got := s.CurrentTick(); got != 0 {
		t.Fatalf("tick moved to %d; this test is about same-tick frames", got)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] <= seen[i-1] {
			t.Fatalf("seq %v did not increase at step %d", seen, i)
		}
	}

	// A real tick also bumps it, and stays strictly above every same-tick frame.
	before := s.Snapshot().Seq
	s.Do(func(w *engine.World) { w.Advance() })
	after := s.Snapshot().Seq
	if after <= before {
		t.Fatalf("advancing the clock left seq at %d", after)
	}
	if tick := s.CurrentTick(); tick != 1 {
		t.Fatalf("tick after one advance = %d, want 1", tick)
	}
}

// TestSeqSurvivesReload covers the reconnect case: a client that kept the last
// seq it rendered must not accept a stale frame from a rehydrated session, so
// the counter has to continue rather than restart.
func TestSeqSurvivesReload(t *testing.T) {
	city, cfg := testCity(t)
	store := newCountingStore()
	s, err := newWithStore("seqreload", city, cfg, "city", 5, store, "", "", nil)
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	for range 4 {
		s.Do(func(w *engine.World) { _ = w.QueueMove("car_1", engine.North) })
	}
	before := s.Snapshot().Seq
	if err := s.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	s.Close()

	mgr := &Manager{catalog: stubCatalog{cfg: cfg}, store: store, sessions: map[string]*Session{}}
	loaded, err := mgr.GetOrLoad("seqreload")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	defer loaded.Close()

	// Loading sets the speed to paused, which is itself a state change, so the
	// counter may advance by one here. The contract is that it never goes
	// backwards: a stale frame from before the reload can never look newer.
	if got := loaded.Snapshot().Seq; got < before {
		t.Fatalf("seq after reload = %d, want at least the saved %d", got, before)
	}
	resumed := loaded.Snapshot().Seq
	loaded.Do(func(w *engine.World) { _ = w.QueueMove("car_1", engine.North) })
	if got := loaded.Snapshot().Seq; got <= resumed {
		t.Fatalf("seq after a post-reload change = %d, want above %d", got, resumed)
	}
}
