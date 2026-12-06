package main

import (
	"fmt"
	"sort"
)

// model.go mirrors the subset of the mazes GraphQL session the player reads.
// The fog rule is the important part: `view` is the layout of the single level
// the player stands on, and every other level is hidden until it is stood on.
// The player keeps what it has seen in Memory (state.go); the server never
// sends more than one level.

// Position is one tile in the tower. Level 0 is the bottom; x = column
// (RIGHT = x+1); y = row with row 0 on top (DOWN = y+1).
type Position struct {
	Level int `json:"level"`
	X     int `json:"x"`
	Y     int `json:"y"`
}

func (p Position) String() string { return fmt.Sprintf("(L%d %d,%d)", p.Level, p.X, p.Y) }

// local is the level-local coordinate used by grid and BFS code.
type local struct{ X, Y int }

func (p Position) local() local { return local{X: p.X, Y: p.Y} }

func (l local) String() string { return fmt.Sprintf("(%d,%d)", l.X, l.Y) }

// Portal is one numbered hole as seen from the current level. Both ends are on
// the same level, so B is set whenever the portal itself is visible.
type Portal struct {
	Glyph string    `json:"glyph"`
	A     Position  `json:"a"`
	B     *Position `json:"b"`
}

// LevelView is everything the player may see about one level: its whole grid
// and its portals. Portals from other levels are not listed.
type LevelView struct {
	Level      int      `json:"level"`
	LevelCount int      `json:"levelCount"`
	Rows       []string `json:"rows"`
	Portals    []Portal `json:"portals"`
}

// GameState is the run state. Path is every tile entered, starting at the
// start tile; it survives resets? No: reset returns a fresh state, so Path
// starts over.
type GameState struct {
	Pos    Position   `json:"pos"`
	Moves  int        `json:"moves"`
	Status string     `json:"status"`
	Path   []Position `json:"path"`
	// KeysHeld lists the key letters the run holds ('a'..'c'). A key opens every
	// matching door anywhere in the tower for the rest of the run.
	KeysHeld []string `json:"keysHeld"`
}

// terminal reports whether the run is over.
func (g *GameState) terminal() bool { return g.Status == "WON" || g.Status == "LOST" }

// MoveEvent is the last attempted move, blocked attempts included.
type MoveEvent struct {
	Move      int      `json:"move"`
	Direction string   `json:"direction"`
	From      Position `json:"from"`
	Stepped   Position `json:"stepped"`
	To        Position `json:"to"`
	Blocked   bool     `json:"blocked"`
	Via       string   `json:"via"`
	// CollectedKey is the letter of the key picked up by this move, or nil.
	CollectedKey *string `json:"collectedKey"`
	Status       string  `json:"status"`
	LossReason   *string `json:"lossReason"`
}

// MapMeta is the public catalog entry for the map the session plays. It never
// contains another level's layout, the finish position or portal twins.
type MapMeta struct {
	Name           string `json:"name"`
	LevelCount     int    `json:"levelCount"`
	MaxMoves       int    `json:"maxMoves"`
	ParMoves       *int   `json:"parMoves"`
	ForcedDescents *int   `json:"forcedDescents"`
	// Keys and Doors are the lock letters the map uses ('a'..'c', 'A'..'C'):
	// public catalog facts that say a lock exists, never where it is.
	Keys  []string `json:"keys"`
	Doors []string `json:"doors"`
}

func (m MapMeta) par() string {
	if m.ParMoves == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d", *m.ParMoves)
}

// Session is one play-through: its map, current view, run state and counters.
type Session struct {
	ID        string     `json:"id"`
	Attempts  int        `json:"attempts"`
	BestMoves *int       `json:"bestMoves"`
	Map       MapMeta    `json:"map"`
	State     GameState  `json:"state"`
	View      LevelView  `json:"view"`
	LastEvent *MoveEvent `json:"lastEvent"`
}

// goalLevel is the level the finish is on: always the top level.
func (s *Session) goalLevel() int { return s.Map.LevelCount - 1 }

// best is the fewest moves in a won attempt, or "none".
func (s *Session) best() string {
	if s.BestMoves == nil {
		return "none"
	}
	return fmt.Sprintf("%d", *s.BestMoves)
}

// tileUses counts how many times each stair or portal tile has been entered,
// using the remembered glyphs: a stair tried twice is a dead end in practice.
// A nil path yields an empty map.
func tileUses(path []Position, mem *Memory) map[Position]int {
	uses := map[Position]int{}
	for _, p := range path {
		v, ok := mem.View(p.Level)
		if !ok {
			continue
		}
		switch g := tileOf(v.Rows, p.X, p.Y); {
		case g == 'U' || g == 'D', g >= '1' && g <= '9':
			uses[p]++
		}
	}
	return uses
}

// recordsOnLevel is how many records the player has spent on the current level
// since entering it, counting the landing and every tile entered since.
func (s *Session) recordsOnLevel() int {
	level := s.State.Pos.Level
	n := 0
	for i := len(s.State.Path) - 2; i >= 0; i-- {
		if s.State.Path[i].Level != level {
			break
		}
		n++
	}
	return n
}

// visitedSet is every tile the run has entered so far, on every level.
func (s *Session) visitedSet() map[Position]bool {
	set := make(map[Position]bool, len(s.State.Path))
	for _, p := range s.State.Path {
		set[p] = true
	}
	return set
}

// tile is one glyph of a view; '?' is outside the grid.
func tileOf(rows []string, x, y int) byte {
	if y < 0 || y >= len(rows) {
		return '?'
	}
	if x < 0 || x >= len(rows[y]) {
		return '?'
	}
	return rows[y][x]
}

// walkable reports whether g is a floor glyph. A door reads as floor here:
// whether a step may enter it depends on the keys held, so use passable.
func walkable(g byte) bool {
	switch g {
	case '.', '?':
		return false
	}
	return true
}

// passable reports whether a step may enter g with these keys held: void and a
// shut door are walls; a key and an open door are floor.
func passable(held []string, g byte) bool {
	if !walkable(g) {
		return false
	}
	if g >= 'A' && g <= 'C' {
		return openDoor(held, g)
	}
	return true
}

// openDoor reports whether the held keys open door glyph g ('A'..'C').
func openDoor(held []string, g byte) bool {
	if g < 'A' || g > 'C' {
		return false
	}
	want := g - 'A' + 'a'
	for _, h := range held {
		if len(h) == 1 && h[0] == want {
			return true
		}
	}
	return false
}

// heldKey reports whether the run already holds key glyph g ('a'..'c').
func heldKey(held []string, g byte) bool {
	for _, h := range held {
		if len(h) == 1 && h[0] == g {
			return true
		}
	}
	return false
}

// keyBit is the mask bit of a key letter ('a'=1, 'b'=2, 'c'=4), 0 otherwise.
func keyBit(g byte) uint8 {
	if g < 'a' || g > 'c' {
		return 0
	}
	return 1 << (g - 'a')
}

// heldMask turns the run's keys into the mask an in-level search carries.
func heldMask(held []string) uint8 {
	var m uint8
	for _, h := range held {
		if len(h) == 1 {
			m |= keyBit(h[0])
		}
	}
	return m
}

// doorPassable reports whether the key mask opens door glyph g ('A'..'C').
func doorPassable(mask uint8, g byte) bool {
	if g < 'A' || g > 'C' {
		return true
	}
	return mask&keyBit(g-'A'+'a') != 0
}

// portalAt returns the portal whose visible end is at p.
func (v LevelView) portalAt(p Position) (Portal, bool) {
	for _, po := range v.Portals {
		if po.A.Level == p.Level && po.A.X == p.X && po.A.Y == p.Y {
			return po, true
		}
	}
	// The twin end is listed as b, so look there too.
	for _, po := range v.Portals {
		if po.B != nil && po.B.Level == p.Level && po.B.X == p.X && po.B.Y == p.Y {
			return po, true
		}
	}
	return Portal{}, false
}

// sortedLevels lists the known levels in ascending order.
func sortedLevels(levels map[int]LevelView) []int {
	out := make([]int, 0, len(levels))
	for l := range levels {
		out = append(out, l)
	}
	sort.Ints(out)
	return out
}
