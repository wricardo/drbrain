package engine

import (
	"math/rand/v2"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// Par is derived from Shortest, so a non-minimal result is silent: every map's
// par would simply be wrong, and no hand-written expectation covers the maps a
// content author has not written yet. This test measures the same distance with
// a second implementation that shares no search code with Map.Shortest: its own
// direction table, its own state key (a struct, not the densely indexed array),
// its own visit set, and its own step/resolve rules read straight off the
// glyphs.

var oracleDelta = [4][2]int{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}

type oracleState struct {
	level, x, y int
	keys        uint8
}

type oracleResult struct {
	depth int
	won   bool
	keys  map[string]bool
}

// oracleRun explores the whole (position, keys) graph and reports the shortest
// winning distance plus every key letter some reachable state carries. The
// whole graph, not an early exit: UnreachableKeys needs the reachable set.
func oracleRun(m *Map) oracleResult {
	bit := make(map[Tile]uint8, len(m.KeyLetters))
	for i, l := range m.KeyLetters {
		bit[Tile(l[0])] = 1 << uint(i)
	}
	res := oracleResult{keys: map[string]bool{}}
	start := oracleState{m.Start.Level, m.Start.X, m.Start.Y, 0}
	dist := map[oracleState]int{start: 0}
	queue := []oracleState{start}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for l, b := range bit {
			if cur.keys&b != 0 {
				res.keys[string(rune(l))] = true
			}
		}
		if !res.won && (Position{cur.level, cur.x, cur.y}) == m.Finish {
			res.won, res.depth = true, dist[cur]
		}
		for d := range 4 {
			next, ok := oracleStep(m, cur, d, bit)
			if !ok {
				continue
			}
			if _, seen := dist[next]; seen {
				continue
			}
			dist[next] = dist[cur] + 1
			queue = append(queue, next)
		}
	}
	return res
}

// oracleStep applies one direction from st: walls, doors-before-keys, then the
// single landing effect (stairs or portal) and the key collected on the
// landing tile. Effects never chain, exactly as the engine documents.
func oracleStep(m *Map, st oracleState, d int, bit map[Tile]uint8) (oracleState, bool) {
	nx, ny := st.x+oracleDelta[d][0], st.y+oracleDelta[d][1]
	p := Position{st.level, nx, ny}
	if !m.InBounds(p) {
		return st, false
	}
	t := m.TileAt(p)
	if t == TileVoid {
		return st, false
	}
	if t.IsDoor() {
		b, ok := bit[t.LockLetter()]
		if !ok || st.keys&b == 0 {
			return st, false
		}
	}
	land := p
	switch {
	case t == TileUp:
		land = Position{st.level + 1, nx, ny}
	case t == TileDown:
		land = Position{st.level - 1, nx, ny}
	case t.IsPortal():
		q, ok := m.Partner(p)
		if !ok {
			return st, false
		}
		land = q
	}
	next := oracleState{land.Level, land.X, land.Y, st.keys}
	if lt := m.TileAt(land); lt.IsKey() {
		if b, ok := bit[lt]; ok {
			next.keys |= b
		}
	}
	return next, true
}

// propMapConfig builds a small tower with the structural pieces a real map
// uses: one or two levels, paired stairs, a portal pair, a key and its door,
// and a mixture of floor and void. Placement order is deliberate: start and
// finish first, then stairs (which need the same cell on both levels), then
// portals (same level), then the key pair.
func propMapConfig(r *rand.Rand) (MapConfig, bool) {
	levels := 1 + r.IntN(2)
	const w, h = 5, 5
	grid := make([][][]Tile, levels)
	free := make([][]Position, levels)
	occupied := map[Position]bool{}
	for l := range levels {
		grid[l] = make([][]Tile, h)
		for y := range h {
			grid[l][y] = make([]Tile, w)
			for x := range w {
				grid[l][y][x] = TileVoid
				if r.IntN(4) != 0 {
					grid[l][y][x] = TileStone
				}
				free[l] = append(free[l], Position{l, x, y})
			}
		}
		r.Shuffle(len(free[l]), func(i, j int) { free[l][i], free[l][j] = free[l][j], free[l][i] })
	}
	take := func(level int) (Position, bool) {
		for len(free[level]) > 0 {
			p := free[level][0]
			free[level] = free[level][1:]
			if occupied[p] || grid[p.Level][p.Y][p.X] == TileVoid {
				continue
			}
			occupied[p] = true
			return p, true
		}
		return Position{}, false
	}

	s, ok := take(0)
	if !ok {
		return MapConfig{}, false
	}
	grid[0][s.Y][s.X] = TileStart
	top := levels - 1
	f, ok := take(top)
	if !ok {
		return MapConfig{}, false
	}
	grid[top][f.Y][f.X] = TileFinish

	if levels == 2 {
		for pairs, tries := 1+r.IntN(2), 0; pairs > 0 && tries < 12; tries++ {
			x, y := r.IntN(w), r.IntN(h)
			lo, hi := Position{0, x, y}, Position{1, x, y}
			if occupied[lo] || occupied[hi] || grid[0][y][x] == TileVoid || grid[1][y][x] == TileVoid {
				continue
			}
			grid[0][y][x], grid[1][y][x] = TileUp, TileDown
			occupied[lo], occupied[hi] = true, true
			pairs--
		}
	}

	if r.IntN(2) == 0 {
		level := r.IntN(levels)
		a, okA := take(level)
		b, okB := take(level)
		if okA && okB {
			grid[a.Level][a.Y][a.X] = '1'
			grid[b.Level][b.Y][b.X] = '1'
		}
	}

	if r.IntN(2) == 0 {
		k, okK := take(r.IntN(levels))
		d, okD := take(r.IntN(levels))
		if okK && okD {
			grid[k.Level][k.Y][k.X] = TileKeyA
			grid[d.Level][d.Y][d.X] = TileDoorA
		}
	}

	out := make([][]string, levels)
	for l := range levels {
		rows := make([]string, h)
		for y := range h {
			var b strings.Builder
			for x := range w {
				b.WriteByte(byte(grid[l][y][x]))
			}
			rows[y] = b.String()
		}
		out[l] = rows
	}
	// A huge move limit keeps Simulate from reporting a move-limit loss on a
	// path the search already proved winning; limits are not what is under test.
	return MapConfig{ID: "prop", Name: "prop", MaxMoves: MaxMaxMoves, Levels: out}, true
}

func TestShortestMatchesIndependentSearch(t *testing.T) {
	r := rand.New(rand.NewPCG(20261207, 20261207))
	const trials = 500
	accepted, reachable, unreachable := 0, 0, 0
	for i := range trials {
		cfg, ok := propMapConfig(r)
		if !ok {
			continue
		}
		m, err := NewMap(cfg)
		if err != nil {
			t.Fatalf("trial %d: generated map is invalid: %v\nlevels=%v", i, err, cfg.Levels)
		}
		accepted++
		want := oracleRun(m)

		path, gotOK := m.Shortest()
		if gotOK != want.won {
			t.Fatalf("trial %d: Shortest ok=%v, independent search says won=%v\nlevels=%v",
				i, gotOK, want.won, cfg.Levels)
		}
		if gotOK {
			reachable++
			if len(path) != want.depth {
				t.Fatalf("trial %d: Shortest=%d moves, independent search=%d\nlevels=%v",
					i, len(path), want.depth, cfg.Levels)
			}
			_, st := Simulate(m, path, false)
			if st.Status != StatusWon {
				t.Fatalf("trial %d: replaying Shortest did not win: status=%s moves=%d\nlevels=%v",
					i, st.Status, st.Moves, cfg.Levels)
			}
			if st.Moves != len(path) {
				t.Fatalf("trial %d: replay counted %d moves for a %d-move path", i, st.Moves, len(path))
			}
		} else {
			unreachable++
		}

		var wantUnreachable []string
		for _, l := range m.KeyLetters {
			if !want.keys[l] {
				wantUnreachable = append(wantUnreachable, l)
			}
		}
		gotUnreachable := m.UnreachableKeys()
		sort.Strings(wantUnreachable)
		sort.Strings(gotUnreachable)
		if !reflect.DeepEqual(gotUnreachable, wantUnreachable) {
			t.Fatalf("trial %d: UnreachableKeys=%v, independent reachable keys=%v\nlevels=%v",
				i, gotUnreachable, wantUnreachable, cfg.Levels)
		}
	}
	if accepted < trials*3/4 {
		t.Fatalf("only %d of %d generated maps were accepted; the generator is off", accepted, trials)
	}
	if reachable < 50 || unreachable < 50 {
		t.Fatalf("coverage too narrow: %d reachable and %d unreachable maps; both branches must run", reachable, unreachable)
	}
}
