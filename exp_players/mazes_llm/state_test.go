package main

import (
	"strings"
	"testing"
)

func at(level, x, y int) Position { return Position{Level: level, X: x, Y: y} }

func sessionWith(rows []string, pos Position, path []Position) *Session {
	return &Session{
		ID:    "s",
		Map:   MapMeta{Name: "Test Tower", LevelCount: 1, MaxMoves: 50},
		View:  LevelView{Level: pos.Level, LevelCount: 1, Rows: rows},
		State: GameState{Pos: pos, Status: "PLAYING", Path: path},
	}
}

func TestVisibleTargetsListsReachableFeatures(t *testing.T) {
	s := sessionWith([]string{"SoF", "oUo"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	ts := visibleTargets(s, NewMemory())
	if len(ts) != 2 {
		t.Fatalf("targets = %+v, want F and U", ts)
	}
	if ts[0].Glyph != 'F' || ts[0].Steps != 2 || ts[0].Name() != "F(2,0)" {
		t.Fatalf("first target = %+v, want F(2,0) in 2 steps", ts[0])
	}
	if ts[1].Glyph != 'U' || ts[1].Name() != "U(1,1)" {
		t.Fatalf("second target = %+v, want U(1,1)", ts[1])
	}
}

func TestStairUnderfootIsNotATarget(t *testing.T) {
	v := LevelView{Level: 0, LevelCount: 2, Rows: []string{"oUoU", "oooo"}}
	s := &Session{
		ID:    "under",
		Map:   MapMeta{Name: "U", LevelCount: 2, MaxMoves: 30},
		View:  v,
		State: GameState{Pos: at(0, 1, 0), Status: "PLAYING", Path: []Position{at(0, 1, 0)}},
	}
	ts := visibleTargets(s, NewMemory())
	for _, tg := range ts {
		if tg.Glyph == 'U' && tg.Pos == at(0, 1, 0) {
			t.Fatalf("stair underfoot listed as a target: %+v", tg)
		}
	}
	if state := BuildState(s, NewMemory(), ts, nil); !strings.Contains(state, "nearest up-stairs U: (3,0), 2 steps") {
		t.Fatalf("state reports the wrong nearest stair:\n%s", state)
	}
}

func TestPassableDoors(t *testing.T) {
	if passable(nil, 'A') {
		t.Fatal("a shut door must be a wall")
	}
	if !passable([]string{"a"}, 'A') {
		t.Fatal("key a must open door A")
	}
	if passable([]string{"b"}, 'A') {
		t.Fatal("key b must not open door A")
	}
	if !passable(nil, 'a') || !passable([]string{"a"}, 'a') {
		t.Fatal("a key tile is floor whether or not it is held")
	}
}

func TestKeyOnThisLevelOpensItsDoor(t *testing.T) {
	// F(3,0) sits behind door A(2,0) and the key lies down a side branch, so the
	// only route walks to the key, comes back and passes: exactly what the
	// engine allows, and what a static (mask-less) search would miss.
	rows := []string{"SoAF.", "o...o", "oa..o"}
	s := sessionWith(rows, at(0, 0, 0), []Position{at(0, 0, 0)})
	ts := visibleTargets(s, NewMemory())
	var key, finish *Target
	for i := range ts {
		switch ts[i].Glyph {
		case 'a':
			key = &ts[i]
		case 'F':
			finish = &ts[i]
		}
	}
	if key == nil || key.Steps != 3 || key.Name() != "key a(1,2)" {
		t.Fatalf("loose key not offered as 3 steps away: %+v", ts)
	}
	if finish == nil || finish.Steps != 9 {
		t.Fatalf("F must be offered through the key in 9 steps: %+v", ts)
	}
	if route := routeTo(s, &Target{Glyph: 'F', Pos: at(0, 3, 0)}); len(route) != 9 {
		t.Fatalf("route = %v, want 9 steps via the key", route)
	}
	state := BuildState(s, NewMemory(), ts, nil)
	if !strings.Contains(state, "on this level: keys a(1,2); doors A(2,0) shut") {
		t.Fatalf("state does not name the shut door:\n%s", state)
	}

	// Holding the key: the door is floor, the route shortens, the spent key is
	// no longer offered.
	s.State.KeysHeld = []string{"a"}
	ts = visibleTargets(s, NewMemory())
	for _, tg := range ts {
		if tg.Glyph == 'a' {
			t.Fatalf("a held key is still offered: %+v", tg)
		}
	}
	if route := routeTo(s, &Target{Glyph: 'F', Pos: at(0, 3, 0)}); len(route) != 3 {
		t.Fatalf("route with the key = %v, want 3 steps", route)
	}
	state = BuildState(s, NewMemory(), ts, nil)
	if !strings.Contains(state, "keys held: a") || !strings.Contains(state, "doors A(2,0) open") {
		t.Fatalf("state does not report the opened door:\n%s", state)
	}
}

func TestDoorWhoseKeyIsElsewhereIsAWall(t *testing.T) {
	// The key is on another level, so on this level the door cannot open.
	rows := []string{"SoAF.", "o...o", "o...o"}
	s := sessionWith(rows, at(0, 0, 0), []Position{at(0, 0, 0)})
	for _, tg := range visibleTargets(s, NewMemory()) {
		if tg.Glyph == 'F' {
			t.Fatalf("F behind a door whose key is elsewhere was offered: %+v", tg)
		}
	}
	if route := routeTo(s, &Target{Glyph: 'F', Pos: at(0, 3, 0)}); route != nil {
		t.Fatalf("route through a shut door: %v", route)
	}
}

func TestRouteCollectsAKeyMidway(t *testing.T) {
	// One corridor: the key comes before the door it opens, so the route may
	// pick it up and still pass, exactly as the engine allows.
	s := sessionWith([]string{"SoaoAF"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	route := routeTo(s, &Target{Glyph: 'F', Pos: at(0, 5, 0)})
	if len(route) != 5 {
		t.Fatalf("route = %v, want 5 steps through the key and the door", route)
	}
}

func TestRouteToTargetWalksOnlyInsideTheLevel(t *testing.T) {
	s := sessionWith([]string{"Sooo", "oooo", "oooF"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	route := routeTo(s, &Target{Glyph: 'F', Pos: at(0, 3, 2), Steps: 5})
	if len(route) != 5 {
		t.Fatalf("route = %v, want 5 steps", route)
	}
	// Replay the route on a copy of the map and land on F.
	x, y := 0, 0
	for _, d := range route {
		x, y = x+d.Dx, y+d.Dy
		if s.View.Rows[y][x] == '.' {
			t.Fatalf("route entered void at (%d,%d)", x, y)
		}
	}
	if x != 3 || y != 2 {
		t.Fatalf("route ended at (%d,%d), want (3,2)", x, y)
	}
}

func TestRouteNeverChainsThroughAPortal(t *testing.T) {
	// The only way from S to F crosses the portal 1, which this player must
	// not chain: F is not a reachable target, and no route is produced.
	v := LevelView{Level: 0, LevelCount: 1, Rows: []string{"So1", "...", "1oF"}, Portals: []Portal{
		{Glyph: "1", A: at(0, 2, 0), B: new(at(0, 0, 2))},
	}}
	s := &Session{
		ID:    "chain",
		Map:   MapMeta{Name: "Chain", LevelCount: 1, MaxMoves: 30},
		View:  v,
		State: GameState{Pos: at(0, 0, 0), Status: "PLAYING", Path: []Position{at(0, 0, 0)}},
	}
	for _, tg := range visibleTargets(s, NewMemory()) {
		if tg.Glyph == 'F' {
			t.Fatalf("F offered although reaching it needs portal chaining: %+v", tg)
		}
	}
	if route := routeTo(s, &Target{Glyph: 'F', Pos: at(0, 2, 2)}); route != nil {
		t.Fatalf("route to F = %v, want none (no chaining)", route)
	}
	// The portal hole itself is a legal target, and the route stops on it.
	route := routeTo(s, &Target{Glyph: '1', Pos: at(0, 2, 0)})
	if len(route) != 2 || route[0].Name != "right" || route[1].Name != "right" {
		t.Fatalf("route to portal = %v, want right,right", route)
	}
}

func TestTriedTargetsAreReported(t *testing.T) {
	v := LevelView{Level: 0, LevelCount: 2, Rows: []string{"ooU", "ooo"}}
	mem := NewMemory()
	mem.Observe(v)
	s := &Session{
		ID:   "tried",
		Map:  MapMeta{Name: "T", LevelCount: 2, MaxMoves: 20},
		View: v,
		State: GameState{Pos: at(0, 2, 1), Status: "PLAYING", Path: []Position{
			at(0, 2, 1), at(0, 2, 0), at(0, 2, 1), at(0, 2, 0),
		}},
	}
	var up *Target
	ts := visibleTargets(s, mem)
	for i := range ts {
		if ts[i].Glyph == 'U' {
			up = &ts[i]
		}
	}
	if up == nil || up.Tried != 2 {
		t.Fatalf("tried target = %+v, want the U with Tried=2", up)
	}
	if note := targetEffect(*up); !strings.Contains(note, "already taken 2") || !strings.Contains(note, "not moved you past this level") {
		t.Fatalf("effect = %q, want a tried-target note", note)
	}
}

func TestMemoryRemembersEverySeenLevel(t *testing.T) {
	mem := NewMemory()
	mem.Observe(LevelView{Level: 0, Rows: []string{"S"}})
	mem.Observe(LevelView{Level: 2, Rows: []string{"..F"}})
	if got := mem.Levels(); len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatalf("levels = %v, want [0 2]", got)
	}
	if !mem.Known(2) || mem.Known(1) {
		t.Fatalf("Known wrong: %v", mem.Levels())
	}
}

func TestBuildStateCarriesTheFacts(t *testing.T) {
	s := sessionWith([]string{"Soo", "oUo"}, at(0, 0, 0), []Position{at(0, 0, 0)})
	mem := NewMemory()
	mem.Observe(s.View)
	ts := visibleTargets(s, mem)
	state := BuildState(s, mem, ts, []string{"move 1 right (0,0) -> (1,0) via walk"})
	for _, want := range []string{
		"MAZES — fogged tower maze",
		"CURRENT LEVEL 0",
		"KNOWN LEVELS",
		"RECENT MOVES",
		"TARGETS ON THIS LEVEL",
		"U(1,1)",
		"steps",
	} {
		if !strings.Contains(state, want) {
			t.Fatalf("state missing %q:\n%s", want, state)
		}
	}
}

func TestTargetLeadingToADeadEndIsFlagged(t *testing.T) {
	mem := NewMemory()
	mem.Observe(LevelView{Level: 0, LevelCount: 2, Rows: []string{"oU"}})
	mem.Observe(LevelView{Level: 1, LevelCount: 2, Rows: []string{"oD"}})
	s := &Session{
		ID:    "dead",
		Map:   MapMeta{Name: "D", LevelCount: 2, MaxMoves: 40},
		View:  LevelView{Level: 0, LevelCount: 2, Rows: []string{"oU"}},
		State: GameState{Pos: at(0, 0, 0), Status: "PLAYING", Path: []Position{at(0, 0, 0)}},
	}
	var up *Target
	ts := visibleTargets(s, mem)
	for i := range ts {
		if ts[i].Glyph == 'U' {
			up = &ts[i]
		}
	}
	if up == nil {
		t.Fatal("no U target")
	}
	if !up.DeadEnd {
		t.Fatalf("U target not flagged as a dead end: %+v", *up)
	}
	if note := targetEffect(*up); !strings.Contains(note, "no other exit") || !strings.Contains(note, "strands you") {
		t.Fatalf("effect = %q", note)
	}
}

func TestPortalUnderfootIsNotATarget(t *testing.T) {
	v := LevelView{Level: 0, LevelCount: 1, Rows: []string{"1o1"}, Portals: []Portal{
		{Glyph: "1", A: at(0, 0, 0), B: new(at(0, 2, 0))},
	}}
	s := &Session{
		ID:    "onport",
		Map:   MapMeta{Name: "P", LevelCount: 1, MaxMoves: 20},
		View:  v,
		State: GameState{Pos: at(0, 0, 0), Status: "PLAYING", Path: []Position{at(0, 0, 0)}},
	}
	for _, tg := range visibleTargets(s, NewMemory()) {
		if tg.Glyph == '1' && tg.Pos == at(0, 0, 0) {
			t.Fatalf("portal underfoot offered as a target: %+v", tg)
		}
	}
}
