package engine

import "errors"

// ErrTerminal is returned by Move when the game already finished.
var ErrTerminal = errors.New("engine: game is in a terminal state")

// NewState returns the initial state for m.
func NewState(m *Map) State {
	return State{Pos: m.Start, Status: StatusReady, Path: []Position{m.Start}}
}

// resolve applies the tile effect of stepping onto q: stairs lift or drop,
// portals teleport, everything else stays. Effects never chain: you land on
// the paired stairs tile (NewMap guarantees U pairs with D one level up) or on
// the twin portal hole, and arriving does not trigger it. To use it you step
// off and back on.
func (m *Map) resolve(q Position) (Position, Via) {
	switch t := m.TileAt(q); {
	case t == TileUp:
		return Position{q.Level + 1, q.X, q.Y}, ViaStairsUp
	case t == TileDown:
		return Position{q.Level - 1, q.X, q.Y}, ViaStairsDown
	case t.IsPortal():
		return m.partner[q], ViaPortal
	}
	return q, ViaWalk
}

// lockedDoor reports whether t is a door whose key is not in keys. Doors are
// never travel-free decor: a door with no key bit at all reads as closed.
func (m *Map) lockedDoor(keys uint8, t Tile) bool {
	if !t.IsDoor() {
		return false
	}
	b, ok := m.keyBit[t.LockLetter()]
	return !ok || keys&b == 0
}

// walkable reports whether a step onto q is allowed with the keys held: void
// and out-of-bounds are walls, and so is a door whose key is missing.
func (m *Map) walkable(keys uint8, q Position) bool {
	t := m.TileAt(q)
	return t.Walkable() && !m.lockedDoor(keys, t)
}

// ClosedDoor reports whether p holds a door whose key the player has not
// collected. It is false for every other tile.
func (m *Map) ClosedDoor(held []string, p Position) bool {
	return m.lockedDoor(m.mask(held), m.TileAt(p))
}

// target returns the tile a move in direction d from p enters, and whether it
// is walkable with the keys held.
func (m *Map) target(keys uint8, p Position, d Direction) (Position, bool) {
	q := Position{p.Level, p.X + dirDelta[d][0], p.Y + dirDelta[d][1]}
	return q, m.walkable(keys, q)
}

// mask maps held key letters to the bit set searches use.
func (m *Map) mask(held []string) uint8 {
	var keys uint8
	for _, l := range held {
		if len(l) != 1 {
			continue
		}
		keys |= m.keyBit[Tile(l[0])]
	}
	return keys
}

// maskCount is the number of key sets a full search visits.
func (m *Map) maskCount() int { return 1 << uint(len(m.KeyLetters)) }

// keyMaskAt returns the bit of the key lying on p, or 0.
func (m *Map) keyMaskAt(p Position) uint8 {
	t := m.TileAt(p)
	if !t.IsKey() {
		return 0
	}
	return m.keyBit[t]
}

// collect records the key on p (if any) in held and returns its letter. It
// keeps held sorted so saved states are canonical.
func (m *Map) collect(held *[]string, p Position) string {
	t := m.TileAt(p)
	if !t.IsKey() {
		return ""
	}
	l := string(rune(t))
	i := 0
	for i < len(*held) && (*held)[i] < l {
		i++
	}
	if i < len(*held) && (*held)[i] == l {
		return ""
	}
	*held = append(*held, "")
	copy((*held)[i+1:], (*held)[i:])
	(*held)[i] = l
	return l
}

// lockPos is one search node: a position plus the keys collected on the way.
type lockPos struct {
	p    Position
	keys uint8
}

// stateIndex maps a search node to a dense index.
func (m *Map) stateIndex(p Position, keys uint8) int {
	return int(keys)*len(m.tiles) + (p.Level*m.Height+p.Y)*m.Width + p.X
}

// Move attempts one move. A blocked attempt (void, edge or a locked door)
// changes nothing and is not counted. It returns ErrTerminal if the game
// already finished. The caller owns s.
func (s *State) Move(m *Map, d Direction) (MoveEvent, error) {
	if s.Status.Terminal() {
		return MoveEvent{}, ErrTerminal
	}
	ev := MoveEvent{Move: s.Moves, Direction: d, From: s.Pos, Stepped: s.Pos, To: s.Pos, Via: ViaNone, Status: s.Status}
	if d < 0 || int(d) >= len(dirDelta) {
		ev.Blocked = true
		return ev, nil
	}
	q, ok := m.target(m.mask(s.KeysHeld), s.Pos, d)
	if !ok {
		ev.Blocked = true
		return ev, nil
	}
	to, via := m.resolve(q)
	s.Moves++
	s.Pos = to
	s.Path = append(s.Path, q)
	if to != q {
		s.Path = append(s.Path, to)
	}
	ev.CollectedKey = m.collect(&s.KeysHeld, to)
	s.Status = StatusPlaying
	switch {
	case m.TileAt(to) == TileFinish:
		s.Status = StatusWon
	case s.Moves >= m.MaxMoves:
		s.Status = StatusLost
		s.LossReason = LossMoveLimit
	}
	ev.Move, ev.Stepped, ev.To, ev.Via = s.Moves, q, to, via
	ev.Status, ev.LossReason = s.Status, s.LossReason
	return ev, nil
}

// Simulate applies dirs from a fresh state until the game ends or dirs run
// out. Directions after a terminal state are ignored. With withEvents false no
// events are allocated.
func Simulate(m *Map, dirs []Direction, withEvents bool) ([]MoveEvent, State) {
	s := NewState(m)
	var evs []MoveEvent
	for _, d := range dirs {
		ev, err := s.Move(m, d)
		if err != nil {
			break
		}
		if withEvents {
			evs = append(evs, ev)
		}
	}
	return evs, s
}

// Shortest returns a shortest sequence of directions from the start to the
// finish (BFS over (position, keys held); every non-blocked move costs 1). ok
// is false if the finish is unreachable. Move limits are ignored.
func (m *Map) Shortest() (path []Direction, ok bool) {
	n := len(m.tiles) * m.maskCount()
	prev := make([]int32, n)
	via := make([]int8, n)
	for i := range prev {
		prev[i] = -2
	}
	prev[m.stateIndex(m.Start, 0)] = -1
	queue := []lockPos{{m.Start, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		p, keys := cur.p, cur.keys
		if p == m.Finish {
			for i := m.stateIndex(p, keys); prev[i] != -1; i = int(prev[i]) {
				path = append(path, Direction(via[i]))
			}
			for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
				path[l], path[r] = path[r], path[l]
			}
			return path, true
		}
		for d := Direction(0); d < 4; d++ {
			q, walk := m.target(keys, p, d)
			if !walk {
				continue
			}
			to, _ := m.resolve(q)
			nk := keys | m.keyMaskAt(to)
			if i := m.stateIndex(to, nk); prev[i] == -2 {
				prev[i] = int32(m.stateIndex(p, keys))
				via[i] = int8(d)
				queue = append(queue, lockPos{to, nk})
			}
		}
	}
	return nil, false
}

// UnreachableKeys lists the key letters no route from the start can collect, so
// their doors can never open. Structural problems (a door without its key) are
// NewMap errors; this is the reachability question the validate package reports.
func (m *Map) UnreachableKeys() []string {
	seen := make([]bool, len(m.tiles)*m.maskCount())
	reached := uint8(0)
	seen[m.stateIndex(m.Start, 0)] = true
	queue := []lockPos{{m.Start, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		reached |= cur.keys
		for d := Direction(0); d < 4; d++ {
			q, walk := m.target(cur.keys, cur.p, d)
			if !walk {
				continue
			}
			to, _ := m.resolve(q)
			nk := cur.keys | m.keyMaskAt(to)
			if i := m.stateIndex(to, nk); !seen[i] {
				seen[i] = true
				queue = append(queue, lockPos{to, nk})
			}
		}
	}
	var out []string
	for _, l := range m.KeyLetters {
		if b := m.keyBit[Tile(l[0])]; reached&b == 0 {
			out = append(out, l)
		}
	}
	return out
}

// navWalkable reports whether navigation may enter t. Stairs and portal holes
// force a level change or a teleport when stepped on, which navigation never
// does, so they are walls here.
func navWalkable(t Tile) bool { return t.Walkable() && t != TileUp && t != TileDown && !t.IsPortal() }

// PathWithinLevel returns a shortest sequence of directions from from to the
// plain-floor tile to on a single level. Portals and stairs are walls: the
// route never changes level or teleports, so ok is false when no such route
// exists. Doors are passable only with their key, and a key picked up on the
// way opens a matching door later in the same route, so the search runs over
// (cell, keys held). from == to yields an empty path. from may be a stair
// landing or a portal twin (effects never retrigger); only the destination must
// be plain floor — stepping on a stair or portal hole would not end on that
// coordinate.
func (m *Map) PathWithinLevel(held []string, from, to Position) (path []Direction, ok bool) {
	if from.Level != to.Level || !m.InBounds(from) {
		return nil, false
	}
	if from == to {
		return nil, true
	}
	// A door is never a navigation destination: it is a gateway you pass, and a
	// closed one cannot be entered at all.
	if dt := m.TileAt(to); !m.InBounds(to) || !navWalkable(dt) || dt.IsDoor() {
		return nil, false
	}
	cells := m.Width * m.Height
	masks := m.maskCount()
	idx := func(p Position, keys uint8) int { return int(keys)*cells + p.Y*m.Width + p.X }
	prev := make([]int32, cells*masks)
	for i := range prev {
		prev[i] = -2
	}
	via := make([]int8, len(prev))
	prev[idx(from, m.mask(held))] = -1
	queue := []lockPos{{from, m.mask(held)}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.p == to {
			for i := idx(cur.p, cur.keys); prev[i] != -1; i = int(prev[i]) {
				path = append(path, Direction(via[i]))
			}
			for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
				path[l], path[r] = path[r], path[l]
			}
			return path, true
		}
		for d := Direction(0); d < 4; d++ {
			q := Position{cur.p.Level, cur.p.X + dirDelta[d][0], cur.p.Y + dirDelta[d][1]}
			if !m.InBounds(q) || !navWalkable(m.TileAt(q)) || !m.walkable(cur.keys, q) {
				continue
			}
			nk := cur.keys | m.keyMaskAt(q)
			if i := idx(q, nk); prev[i] == -2 {
				prev[i] = int32(idx(cur.p, cur.keys))
				via[i] = int8(d)
				queue = append(queue, lockPos{q, nk})
			}
		}
	}
	return nil, false
}

// MinLevelChanges is the fewest stairs any winning route takes, or -1 if the
// finish is unreachable.
func (m *Map) MinLevelChanges() int {
	if m.ForcedDescents < 0 {
		return -1
	}
	return m.LevelCount() - 1 + 2*m.ForcedDescents
}

// fewestDescents is a layered BFS where only D stairs cost 1: layer k holds
// every state reachable with exactly k descents and no fewer. It returns -1 if
// the finish is unreachable.
func (m *Map) fewestDescents() int {
	seen := make([]bool, len(m.tiles)*m.maskCount())
	seen[m.stateIndex(m.Start, 0)] = true
	layer := []lockPos{{m.Start, 0}}
	for k := 0; len(layer) > 0; k++ {
		var next []lockPos
		for i := 0; i < len(layer); i++ {
			cur := layer[i]
			if cur.p == m.Finish {
				return k
			}
			for d := Direction(0); d < 4; d++ {
				q, walk := m.target(cur.keys, cur.p, d)
				if !walk {
					continue
				}
				to, via := m.resolve(q)
				nk := cur.keys | m.keyMaskAt(to)
				if seen[m.stateIndex(to, nk)] {
					continue
				}
				if via == ViaStairsDown {
					next = append(next, lockPos{to, nk})
					continue
				}
				seen[m.stateIndex(to, nk)] = true
				layer = append(layer, lockPos{to, nk})
			}
		}
		// A state first found across a descent may have been reached for free
		// later in the same layer; only the rest open the next layer.
		layer = layer[:0]
		for _, cur := range next {
			if i := m.stateIndex(cur.p, cur.keys); !seen[i] {
				seen[i] = true
				layer = append(layer, cur)
			}
		}
	}
	return -1
}

// Reachable returns every position a player can stand on, starting from the
// start tile, with any set of keys.
func (m *Map) Reachable() []Position {
	seen := make(map[lockPos]bool)
	queue := []lockPos{{m.Start, 0}}
	seen[lockPos{m.Start, 0}] = true
	var out []Position
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		out = append(out, cur.p)
		for d := Direction(0); d < 4; d++ {
			q, walk := m.target(cur.keys, cur.p, d)
			if !walk {
				continue
			}
			to, _ := m.resolve(q)
			nk := cur.keys | m.keyMaskAt(to)
			if n := (lockPos{to, nk}); !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return out
}
