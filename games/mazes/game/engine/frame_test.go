package engine

import (
	"reflect"
	"testing"
)

// Move's contract has two frame properties that only comments assert today:
// a blocked attempt "changes nothing and is not counted", and arriving on a
// stair or portal "does not trigger it — to use it you step off and back on".
// Both are compared against a deep copy of the whole state, not against a
// hand-picked field.

func TestBlockedMoveChangesNothing(t *testing.T) {
	m := mustMap(t, MapConfig{ID: "blocked", Name: "blocked", MaxMoves: 20, Levels: [][]string{{
		"o.o",
		"oS.",
		"oFo",
	}}})
	s := NewState(m)
	before := s.Clone()
	ev, err := s.Move(m, DirRight) // (2,1) is void
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Blocked || ev.Via != ViaNone || ev.Stepped != m.Start || ev.To != m.Start || ev.Move != 0 {
		t.Fatalf("blocked event = %+v", ev)
	}
	if !reflect.DeepEqual(s, before) {
		t.Fatalf("blocked move mutated the state:\n got %+v\nwant %+v", s, before)
	}
}

func TestBlockedEdgeMoveDoesNotCount(t *testing.T) {
	m := mustMap(t, MapConfig{ID: "edge", Name: "edge", MaxMoves: 20, Levels: [][]string{{
		"ooo",
		"oSo",
		"oFo",
	}}})
	s := State{Pos: Position{0, 0, 0}, Status: StatusPlaying, Moves: 3, Path: []Position{{0, 0, 0}}}
	before := s.Clone()
	ev, err := s.Move(m, DirLeft) // off the west edge
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Blocked || ev.Move != 3 {
		t.Fatalf("blocked event = %+v", ev)
	}
	if !reflect.DeepEqual(s, before) {
		t.Fatalf("blocked edge move mutated the state:\n got %+v\nwant %+v", s, before)
	}
}

func TestLockedDoorBlocksUntilTheKeyIsHeld(t *testing.T) {
	m := mustMap(t, MapConfig{ID: "locks", Name: "locks", MaxMoves: 20, Levels: [][]string{{
		"a.o",
		"oAo",
		"FSo",
	}}})
	s := NewState(m)
	before := s.Clone()
	ev, err := s.Move(m, DirUp) // (1,1) is door A and key a is not held
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Blocked || !reflect.DeepEqual(s, before) {
		t.Fatalf("locked door was not a free blocked move: event=%+v state=%+v", ev, s)
	}

	keyed := NewState(m)
	keyed.KeysHeld = []string{"a"}
	ev, err = keyed.Move(m, DirUp)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Blocked || ev.Via != ViaWalk || ev.Stepped != (Position{0, 1, 1}) || ev.To != (Position{0, 1, 1}) {
		t.Fatalf("held key did not open the door: %+v", ev)
	}
	if keyed.Pos != (Position{0, 1, 1}) || keyed.Moves != 1 {
		t.Fatalf("pos/moves = %v/%d, want (1,1)/1", keyed.Pos, keyed.Moves)
	}
}

var stairsFrame = MapConfig{ID: "stairsframe", Name: "stairs frame", MaxMoves: 20, Levels: [][]string{
	{"oUo", "oSo", "ooo"},
	{"oDo", "oFo", "ooo"},
}}

func TestStairsLandOnTheTwinAndDoNotChain(t *testing.T) {
	m := mustMap(t, stairsFrame)
	s := NewState(m)
	ev, err := s.Move(m, DirUp)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Via != ViaStairsUp || s.Pos != (Position{1, 1, 0}) {
		t.Fatalf("stairs: pos=%v via=%s, want (1,1) STAIRS_UP", s.Pos, ev.Via)
	}
	if m.TileAt(s.Pos) != TileDown {
		t.Fatalf("landing tile = %q, want the paired D", rune(m.TileAt(s.Pos)))
	}
	if s.Status != StatusPlaying {
		t.Fatalf("landing on the paired D must not win or end the game: %s", s.Status)
	}
	wantPath := []Position{{0, 1, 1}, {0, 1, 0}, {1, 1, 0}}
	if !reflect.DeepEqual(s.Path, wantPath) {
		t.Fatalf("path = %v, want %v (stepped tile then landing tile)", s.Path, wantPath)
	}

	// Stepping off the landing tile is a plain walk: arriving did not drop us.
	if _, err := s.Move(m, DirRight); err != nil {
		t.Fatal(err)
	}
	if s.Pos != (Position{1, 2, 0}) || s.Moves != 2 {
		t.Fatalf("after stepping off: pos=%v moves=%d, want (2,0)/2", s.Pos, s.Moves)
	}

	// Stepping back on to the paired D is what drops us, now onto level 0's U.
	ev, err = s.Move(m, DirLeft)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Via != ViaStairsDown || s.Pos != (Position{0, 1, 0}) {
		t.Fatalf("re-entry: pos=%v via=%s, want (1,0) STAIRS_DOWN", s.Pos, ev.Via)
	}
	if m.TileAt(s.Pos) != TileUp {
		t.Fatalf("re-entry landing tile = %q, want U", rune(m.TileAt(s.Pos)))
	}
}

var portalFrame = MapConfig{ID: "portalframe", Name: "portal frame", MaxMoves: 20, Levels: [][]string{{
	"o1o",
	"oSo",
	"1oF",
}}}

func TestPortalTeleportsOnceAndNeedsReentry(t *testing.T) {
	m := mustMap(t, portalFrame)
	s := NewState(m)
	ev, err := s.Move(m, DirUp) // (1,0) is the '1' hole
	if err != nil {
		t.Fatal(err)
	}
	if ev.Via != ViaPortal || s.Pos != (Position{0, 0, 2}) {
		t.Fatalf("portal: pos=%v via=%s, want (0,2) PORTAL", s.Pos, ev.Via)
	}
	if m.TileAt(s.Pos) != Tile('1') {
		t.Fatalf("landed on %q, want the twin hole itself", rune(m.TileAt(s.Pos)))
	}
	if s.Status != StatusPlaying {
		t.Fatalf("portal landing ended the game: %s", s.Status)
	}

	// Stepping off the twin is a plain walk: arriving did not teleport back.
	if _, err := s.Move(m, DirRight); err != nil {
		t.Fatal(err)
	}
	if s.Pos != (Position{0, 1, 2}) || s.Moves != 2 {
		t.Fatalf("after stepping off: pos=%v moves=%d, want (1,2)/2", s.Pos, s.Moves)
	}

	// Stepping back on to the twin is what teleports, to the other hole.
	ev, err = s.Move(m, DirLeft)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Via != ViaPortal || s.Pos != (Position{0, 1, 0}) {
		t.Fatalf("re-entry: pos=%v via=%s, want (1,0) PORTAL", s.Pos, ev.Via)
	}
}
