package engine

import (
	"reflect"
	"strings"
	"testing"
)

// lockDetour is a single-level map whose finish sits behind a door (2,0) and
// whose key hides down a side corridor. Walking through the door is 4 moves;
// going for the key and coming back costs 10, so a door-blind BFS would report
// a par far below the real one.
var lockDetour = MapConfig{ID: "lock_detour", Name: "l", Levels: [][]string{
	{
		"SoAoF",
		"o...o",
		"oa..o",
	},
}}

// keyGarden hides the key one level down from its door: the level-0 door is a
// dead end that only proves the key is tower-wide, the level-1 door gates the
// finish.
var keyGarden = MapConfig{ID: "key_garden", Name: "k", Levels: [][]string{
	{
		"SoA",
		"ao.",
		"ooU",
	},
	{
		"oAF",
		"o..",
		"ooD",
	},
}}

func TestLockedDoorBlocksAndIsFree(t *testing.T) {
	m := mustMap(t, lockDetour)
	s := NewState(m)
	// S -> o: plain floor.
	for _, d := range []Direction{DirRight} {
		ev, err := s.Move(m, d)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Blocked {
			t.Fatalf("step %s onto plain floor must not be blocked", d)
		}
	}
	before := s.Moves
	ev, err := s.Move(m, DirRight)
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Blocked || ev.Via != ViaNone || ev.To != ev.From {
		t.Fatalf("locked door: %+v, want a blocked no-op", ev)
	}
	if s.Moves != before || s.Pos != ev.From {
		t.Fatalf("a blocked door must not count: moves %d -> %d", before, s.Moves)
	}
	if ev.CollectedKey != "" {
		t.Fatalf("blocked move collected %q", ev.CollectedKey)
	}
}

func TestKeyOpensEveryMatchingDoorInTheTower(t *testing.T) {
	m := mustMap(t, keyGarden)
	doors := []Position{{0, 2, 0}, {1, 1, 0}}
	for _, p := range doors {
		if !m.ClosedDoor(nil, p) {
			t.Fatalf("%v: door must be closed with no keys", p)
		}
		if m.ClosedDoor([]string{"a"}, p) {
			t.Fatalf("%v: key a must open the door wherever it is", p)
		}
	}
	if m.ClosedDoor(nil, Position{0, 1, 0}) || m.ClosedDoor([]string{"a"}, Position{0, 2, 1}) {
		t.Fatal("ClosedDoor must be false for non-door tiles")
	}
	// The level-0 door is a dead end: blocked before the key, open after it.
	s := NewState(m)
	if _, err := s.Move(m, DirRight); err != nil { // o(1,0)
		t.Fatal(err)
	}
	if ev, _ := s.Move(m, DirRight); !ev.Blocked {
		t.Fatal("the level-0 door must be blocked without its key")
	}
	_, st := Simulate(m, dirs("DDRRLLUURR"), true)
	if st.Status != StatusWon {
		t.Fatalf("status=%s key=%v pos=%v, want WON", st.Status, st.KeysHeld, st.Pos)
	}
	if got := st.KeysHeld; !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("keys held = %v, want [a]", got)
	}
}

func TestCollectedKeyEvent(t *testing.T) {
	m := mustMap(t, keyGarden)
	evs, _ := Simulate(m, dirs("D"), true)
	if len(evs) != 1 || evs[0].CollectedKey != "a" {
		t.Fatalf("events = %+v, want one collecting key a", evs)
	}
	if evs[0].Blocked || evs[0].Via != ViaWalk {
		t.Fatalf("a key is plain floor: %+v", evs[0])
	}
}

func TestParChargesTheKeyDetour(t *testing.T) {
	m := mustMap(t, lockDetour)
	// Straight through the closed door is 4 moves; the real route fetches the
	// key first and comes back.
	if m.Par != 10 {
		t.Fatalf("par = %d, want 10 (the key detour)", m.Par)
	}
	path, ok := m.Shortest()
	if !ok || len(path) != m.Par {
		t.Fatalf("shortest = %v ok=%v, want %d moves", path, ok, m.Par)
	}
	_, st := Simulate(m, path, false)
	if st.Status != StatusWon || st.Moves != m.Par {
		t.Fatalf("replay: status=%s moves=%d par=%d", st.Status, st.Moves, m.Par)
	}
	if !reflect.DeepEqual(st.KeysHeld, []string{"a"}) {
		t.Fatalf("the winning route must collect the key, got %v", st.KeysHeld)
	}
}

func TestKeyGardenPar(t *testing.T) {
	m := mustMap(t, keyGarden)
	if m.Par != 10 {
		t.Fatalf("par = %d, want 10", m.Par)
	}
	if m.ForcedDescents != 0 || m.MinLevelChanges() != 1 {
		t.Fatalf("descents=%d changes=%d, want 0/1", m.ForcedDescents, m.MinLevelChanges())
	}
	if got := m.UnreachableKeys(); len(got) != 0 {
		t.Fatalf("unreachable keys = %v, want none", got)
	}
}

func TestUnreachableKeyBehindItsOwnDoor(t *testing.T) {
	// The key sits behind its own door: the door can never open and the finish
	// behind it can never be reached.
	m := mustMap(t, MapConfig{ID: "selflock", Name: "s", Levels: [][]string{
		{
			"SoAaoF",
			"o....o",
			"o....o",
		},
	}})
	if m.Par != -1 {
		t.Fatalf("par = %d, want -1", m.Par)
	}
	if got := m.UnreachableKeys(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("unreachable keys = %v, want [a]", got)
	}
	if _, ok := m.Shortest(); ok {
		t.Fatal("a run through a door that can never open must be unreachable")
	}
}

func TestLockPairing(t *testing.T) {
	cases := []struct {
		name string
		row  string
		want string
	}{
		{"door without key", "SoAoF", `door "A" has no matching key "a"`},
		{"key without door", "SoaoF", `key "a" has no matching door "A"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := NewMap(MapConfig{ID: "pair", Name: "p", Levels: [][]string{
				{c.row, "o...o", "o...o"},
			}})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestPathWithinLevelRespectsLocks(t *testing.T) {
	m := mustMap(t, lockDetour)
	start := Position{0, 0, 0}
	// A door is a gateway, not a destination: navigation never ends on one.
	if _, ok := m.PathWithinLevel(nil, start, Position{0, 2, 0}); ok {
		t.Fatal("a door must not be a navigation destination")
	}
	// Behind the door is reachable only by collecting the key on the way: the
	// search carries the key mask, so it opens the door mid-route.
	p, ok := m.PathWithinLevel(nil, start, Position{0, 3, 0})
	if !ok || len(p) != 9 {
		t.Fatalf("route to (3,0) = %v (%d moves), want 9", p, len(p))
	}
	// Already holding the key, the direct route wins.
	p, ok = m.PathWithinLevel([]string{"a"}, start, Position{0, 3, 0})
	if !ok || len(p) != 3 {
		t.Fatalf("route with the key = %v (%d moves), want 3", p, len(p))
	}
	// Leaving the pocket behind the door needs the matching key: b does not
	// open A, and a is on the far side with no other way round.
	if _, ok := m.PathWithinLevel([]string{"b"}, Position{0, 3, 0}, start); ok {
		t.Fatal("key b must not open door A")
	}
	if p, ok := m.PathWithinLevel([]string{"a"}, Position{0, 3, 0}, start); !ok || len(p) != 3 {
		t.Fatalf("route back with the key = %v (%d moves), want 3", p, len(p))
	}
}

func TestKeysHeldSurvivesClone(t *testing.T) {
	m := mustMap(t, keyGarden)
	s := NewState(m)
	if _, err := s.Move(m, DirDown); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.KeysHeld, []string{"a"}) {
		t.Fatalf("keys = %v, want [a]", s.KeysHeld)
	}
	c := s.Clone()
	c.KeysHeld[0] = "c"
	if s.KeysHeld[0] != "a" {
		t.Fatal("Clone must not share the key list with the original")
	}
	// Standing on the same key again reports nothing new.
	if _, err := s.Move(m, DirUp); err != nil { // back to S
		t.Fatal(err)
	}
	ev, err := s.Move(m, DirDown) // the same key tile again
	if err != nil {
		t.Fatal(err)
	}
	if ev.CollectedKey != "" {
		t.Fatalf("re-entering the same key collected %q again", ev.CollectedKey)
	}
}
