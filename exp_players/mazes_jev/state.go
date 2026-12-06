package main

import (
	"fmt"
	"sort"
	"strings"
)

// state.go builds facts. It never ranks a step and never computes a route to
// execute: the fogged level view, the remembered levels and every legal step
// with its consequences are what Jev reads before deciding.

// Memory is the player's map knowledge across the fog. The server sends one
// level at a time; a level stays known here after the player leaves it.
type Memory struct {
	levels map[int]LevelView
}

// NewMemory returns empty know-ledge.
func NewMemory() *Memory { return &Memory{levels: map[int]LevelView{}} }

// Observe remembers the level view it was given. The latest view wins: rows
// never change within a session, so this is a plain copy.
func (m *Memory) Observe(v LevelView) {
	if len(v.Rows) == 0 {
		return
	}
	rows := append([]string(nil), v.Rows...)
	portals := append([]Portal(nil), v.Portals...)
	m.levels[v.Level] = LevelView{Level: v.Level, LevelCount: v.LevelCount, Rows: rows, Portals: portals}
}

// View returns a remembered level.
func (m *Memory) View(level int) (LevelView, bool) {
	v, ok := m.levels[level]
	return v, ok
}

// Known reports whether the level has been seen.
func (m *Memory) Known(level int) bool {
	_, ok := m.levels[level]
	return ok
}

// Levels lists the seen levels in ascending order.
func (m *Memory) Levels() []int { return sortedLevels(m.levels) }

// Len is how many levels are known.
func (m *Memory) Len() int { return len(m.levels) }

// direction is one cardinal step. The GraphQL enum is uppercase; the state
// text and the Jev options use lowercase names.
type direction struct {
	Name     string // up, right, down, left
	Cardinal string // north, east, south, west
	Dx, Dy   int
}

var directions = []direction{
	{Name: "up", Cardinal: "north", Dx: 0, Dy: -1},
	{Name: "right", Cardinal: "east", Dx: 1, Dy: 0},
	{Name: "down", Cardinal: "south", Dx: 0, Dy: 1},
	{Name: "left", Cardinal: "west", Dx: -1, Dy: 0},
}

// via names what stepping onto a tile does, in the engine's vocabulary.
const (
	viaWalk       = "WALK"
	viaStairsUp   = "STAIRS_UP"
	viaStairsDown = "STAIRS_DOWN"
	viaPortal     = "PORTAL"
)

// Target is one destination on the current level that Jev may pursue. Jev
// picks the target; the per-step question is then only about how to approach
// it. Nothing in this file picks or ranks targets.
type Target struct {
	Glyph byte // 'F', 'U', 'D' or a portal digit '1'..'9'
	Pos   Position
	Steps int // from the current position, in steps on this level
	Tried int // times this stair/portal tile has already been entered
	// LandingKnown/LandingTargets/LandingUntried describe the remembered
	// landing: whether it is known, how many targets are reachable from it, and
	// how many of those have not been taken yet.
	LandingKnown   bool
	LandingTargets int
	LandingUntried int
	// DeadEnd is true when the remembered landing offers no other target.
	DeadEnd bool
}

// Name is the choice key and the human label.
func (t Target) Name() string {
	if t.Glyph >= '1' && t.Glyph <= '9' {
		return "portal" + string(t.Glyph)
	}
	return string(t.Glyph) + fmt.Sprintf("(%d,%d)", t.Pos.X, t.Pos.Y)
}

// visibleTargets lists every reachable F, U, D and portal end on the current
// level, so Jev can pick a subgoal. Stairs under the player's feet are not
// listed: standing on one is not a climb.
func visibleTargets(s *Session, mem *Memory) []Target {
	uses := tileUses(s.State.Path, mem)
	out := targetsAt(s.View, s.State.Pos, mem, uses)
	for i := range out {
		known, total, untried := landingInfo(s.View, out[i], mem, uses)
		out[i].LandingKnown, out[i].LandingTargets, out[i].LandingUntried = known, total, untried
		out[i].DeadEnd = known && total == 0
	}
	return out
}

// targetsAt lists every reachable F, U, D and portal end on v from pos.
// Stairs under pos are excluded: standing on one is not a climb.
func targetsAt(v LevelView, pos Position, mem *Memory, uses map[Position]int) []Target {
	here := pos.local()
	dist := levelDistances(v, here)
	var out []Target
	add := func(g byte, p local, d int) {
		out = append(out, Target{Glyph: g, Pos: Position{Level: v.Level, X: p.X, Y: p.Y}, Steps: d, Tried: uses[Position{Level: v.Level, X: p.X, Y: p.Y}]})
	}
	for p, d := range dist {
		g := tileOf(v.Rows, p.X, p.Y)
		switch {
		case g == 'F':
			add(g, p, d)
		case g == 'U' || g == 'D':
			if d > 0 { // the paired stair underfoot is not a climb
				add(g, p, d)
			}
		}
	}
	for _, po := range v.Portals {
		if d, ok := dist[po.A.local()]; ok && d > 0 { // underfoot is not usable
			add([]byte(po.Glyph)[0], po.A.local(), d)
		} else if po.B != nil {
			if d, ok := dist[po.B.local()]; ok && d > 0 {
				add([]byte(po.Glyph)[0], po.B.local(), d)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := targetRank(out[i].Glyph), targetRank(out[j].Glyph)
		if ri != rj {
			return ri < rj
		}
		if out[i].Steps != out[j].Steps {
			return out[i].Steps < out[j].Steps
		}
		if out[i].Pos.Y != out[j].Pos.Y {
			return out[i].Pos.Y < out[j].Pos.Y
		}
		return out[i].Pos.X < out[j].Pos.X
	})
	return out
}

// targetRank orders the target list for stable presentation: F, stairs up,
// stairs down, portals.
func targetRank(g byte) int {
	switch {
	case g == 'F':
		return 0
	case g == 'U':
		return 1
	case g == 'D':
		return 2
	}
	return 3
}

// landingOf is where a target puts the player: stairs move one level at the
// same x,y, a portal to its twin on the same level.
func landingOf(v LevelView, t Target) (Position, bool) {
	switch {
	case t.Glyph == 'U':
		return Position{Level: t.Pos.Level + 1, X: t.Pos.X, Y: t.Pos.Y}, true
	case t.Glyph == 'D':
		return Position{Level: t.Pos.Level - 1, X: t.Pos.X, Y: t.Pos.Y}, true
	case t.Glyph >= '1' && t.Glyph <= '9':
		if po, ok := v.portalAt(t.Pos); ok && po.B != nil {
			if po.A == t.Pos {
				return *po.B, true
			}
			return po.A, true
		}
	}
	return Position{}, false
}

// landingInfo reports what the remembered landing offers: whether the level is
// known, how many targets are reachable from it, and how many are untried.
func landingInfo(v LevelView, t Target, mem *Memory, uses map[Position]int) (known bool, total, untried int) {
	land, ok := landingOf(v, t)
	if !ok {
		return false, 0, 0
	}
	lv, ok := mem.View(land.Level)
	if !ok || len(lv.Rows) == 0 {
		return false, 0, 0
	}
	ts := targetsAt(lv, land, mem, uses)
	for _, x := range ts {
		if x.Tried == 0 {
			untried++
		}
	}
	return true, len(ts), untried
}

// targetSteps is the distance from the current position to a target tile.
func targetSteps(s *Session, t *Target) int {
	if t == nil || t.Pos.Level != s.View.Level {
		return -1
	}
	if d, ok := levelDistances(s.View, s.State.Pos.local())[t.Pos.local()]; ok {
		return d
	}
	return -1
}

// levelDistances is a walk-only BFS inside one level, in steps. Portals are
// not edges: the script may route up to an entity but never through it, so a
// portal, U or D is a destination only and never an intermediate tile.
func levelDistances(v LevelView, from local) map[local]int {
	dist := map[local]int{from: 0}
	queue := []local{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		d := dist[cur]
		for _, step := range directions {
			next := local{X: cur.X + step.Dx, Y: cur.Y + step.Dy}
			g := tileOf(v.Rows, next.X, next.Y)
			if !walkable(g) {
				continue
			}
			if _, seen := dist[next]; seen {
				continue
			}
			dist[next] = d + 1
			if g == 'U' || g == 'D' || (g >= '1' && g <= '9') {
				continue // entering it takes you elsewhere: destination only
			}
			queue = append(queue, next)
		}
	}
	return dist
}

// routeTo returns the walk directions from the current position to the target
// on the same level, using only plain stone tiles: the route stops when it
// reaches the target entity (F, U, D or a portal hole) and never chains
// effects. Empty when the target is already under the player or unreachable.
func routeTo(s *Session, t *Target) []direction {
	if t == nil || t.Pos.Level != s.View.Level {
		return nil
	}
	start := s.State.Pos.local()
	goal := t.Pos.local()
	if start == goal {
		return nil
	}
	type step struct {
		from local
		dir  direction
	}
	prev := map[local]step{}
	seen := map[local]bool{start: true}
	queue := []local{start}
	for len(queue) > 0 && !seen[goal] {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range directions {
			next := local{X: cur.X + d.Dx, Y: cur.Y + d.Dy}
			g := tileOf(s.View.Rows, next.X, next.Y)
			if !walkable(g) || seen[next] {
				continue
			}
			seen[next] = true
			prev[next] = step{from: cur, dir: d}
			if g == 'U' || g == 'D' || (g >= '1' && g <= '9') {
				continue // entering it ends the walk
			}
			queue = append(queue, next)
		}
	}
	if !seen[goal] {
		return nil
	}
	var rev []direction
	for cur := goal; cur != start; {
		st := prev[cur]
		rev = append(rev, st.dir)
		cur = st.from
	}
	out := make([]direction, len(rev))
	for i := range rev {
		out[i] = rev[len(rev)-1-i]
	}
	return out
}

// nearestGlyphPos is the BFS distance and tile of the closest glyph g, or
// ok=false when the level has none reachable.
func nearestGlyphPos(dist map[local]int, rows []string, g byte) (pos local, steps int, ok bool) {
	for p, d := range dist {
		if tileOf(rows, p.X, p.Y) != g {
			continue
		}
		if (g == 'U' || g == 'D') && d == 0 {
			continue
		}
		if !ok || d < steps {
			pos, steps, ok = p, d, true
		}
	}
	return pos, steps, ok
}

// renderLevel draws one level's rows, marking the player and the tiles the run
// has entered on that level.
func renderLevel(v LevelView, here *Position, visited map[Position]bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "  x: %s\n", columnRuler(len(v.Rows)))
	for y, row := range v.Rows {
		var cells []byte
		for x := range len(row) {
			ch := row[x]
			p := Position{Level: v.Level, X: x, Y: y}
			switch {
			case here != nil && *here == p:
				ch = '@'
			case ch != '.' && visited[p]:
				ch = '*'
			}
			cells = append(cells, ch)
		}
		fmt.Fprintf(&b, "  y=%2d %s\n", y, string(cells))
	}
	return b.String()
}

// columnRuler labels columns 0..n-1 so a reader can name a tile.
func columnRuler(n int) string {
	var b strings.Builder
	for x := range n {
		b.WriteString(fmt.Sprintf("%d", x%10))
	}
	return b.String()
}

// portalList describes the portals visible on a level.
func portalList(v LevelView) string {
	if len(v.Portals) == 0 {
		return "none on this level\n"
	}
	lines := make([]string, 0, len(v.Portals))
	for _, po := range v.Portals {
		if po.B == nil {
			lines = append(lines, fmt.Sprintf("glyph %s at %v (twin hidden)", po.Glyph, po.A.local()))
			continue
		}
		lines = append(lines, fmt.Sprintf("glyph %s: %v <-> %v", po.Glyph, po.A.local(), po.B.local()))
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

// stairList lists the stairs seen on a level.
func stairList(v LevelView) string {
	var ups, downs []string
	for y, row := range v.Rows {
		for x := range len(row) {
			switch row[x] {
			case 'U':
				ups = append(ups, fmt.Sprintf("(%d,%d)", x, y))
			case 'D':
				downs = append(downs, fmt.Sprintf("(%d,%d)", x, y))
			}
		}
	}
	if len(ups) == 0 && len(downs) == 0 {
		return ""
	}
	var parts []string
	if len(ups) > 0 {
		parts = append(parts, "U up at "+strings.Join(ups, " "))
	}
	if len(downs) > 0 {
		parts = append(parts, "D down at "+strings.Join(downs, " "))
	}
	return strings.Join(parts, "; ") + "\n"
}

// BuildState renders what Jev reads: the goal, the rules, the current level,
// the levels already seen, the run counters, recent moves, and every target on
// this level with its step count. It never proposes a route.
func BuildState(s *Session, mem *Memory, targets []Target, chosen *Target, recent []string) string {
	var b strings.Builder
	visited := s.visitedSet()

	fmt.Fprintf(&b, "MAZES — fogged tower maze. Session %s, map %s.\n\n", s.ID, s.Map.Name)

	b.WriteString("GOAL\n")
	fmt.Fprintf(&b, "Reach F, the finish, on level %d (the top level) within %d counted moves.\n", s.goalLevel(), s.Map.MaxMoves)
	fmt.Fprintf(&b, "You start on level 0 at S. Levels are only connected by stairs; the finish is always on the top level.\n")
	fmt.Fprintf(&b, "Par (shortest known route): %s moves. Your best won attempt: %s. Attempts so far: %d.\n", s.Map.par(), s.best(), s.Attempts)
	fmt.Fprintf(&b, "Moves used this attempt: %d of %d (%d left).\n\n", s.State.Moves, s.Map.MaxMoves, max(0, s.Map.MaxMoves-s.State.Moves))

	b.WriteString("RULES\n")
	b.WriteString("A move steps one tile up, right, down or left on the current level; each successful move counts.\n")
	b.WriteString("A move into void or off the level edge is blocked: nothing happens and it does not count.\n")
	b.WriteString("Stepping on U lifts you to the same x,y one level up; stepping on D drops you one level down.\n")
	b.WriteString("Stepping on a digit teleports you to that portal's twin on the same level.\n")
	b.WriteString("Effects never chain: landing on the paired stairs or the twin hole does not trigger it again.\n")
	b.WriteString("Stepping on F wins. Using all allowed moves without winning loses.\n")
	b.WriteString("The map is fogged: you see the whole level you stand on, and remember every level you have seen.\n\n")

	fmt.Fprintf(&b, "TOWER\nLevels 0..%d; start level 0, finish level %d. Seen levels: %v", s.goalLevel(), s.goalLevel(), mem.Levels())
	if s.Map.ForcedDescents != nil {
		fmt.Fprintf(&b, "; fewest down stairs on any winning route: %d", *s.Map.ForcedDescents)
	}
	b.WriteString(".\n\n")

	fmt.Fprintf(&b, "CURRENT LEVEL %d — you stand at %v on tile '%c'.\n", s.View.Level, s.State.Pos.local(), tileOf(s.View.Rows, s.State.Pos.X, s.State.Pos.Y))
	b.WriteString(renderLevel(s.View, &s.State.Pos, visited))
	b.WriteString("  glyphs: o stone, S start, F finish, U stairs up, D stairs down, 1-9 portal, . void\n")
	fmt.Fprintf(&b, "  portals: %s", portalList(s.View))
	if stairs := stairList(s.View); stairs != "" {
		fmt.Fprintf(&b, "  stairs: %s", stairs)
	}
	here := levelDistances(s.View, s.State.Pos.local())
	targetLine(&b, here, s.View, 'F', "finish F")
	targetLine(&b, here, s.View, 'U', "up-stairs U")
	targetLine(&b, here, s.View, 'D', "down-stairs D")
	fmt.Fprintf(&b, "  records spent on this level since entering it: %d\n\n", s.recordsOnLevel())

	b.WriteString("KNOWN LEVELS (remembered from earlier; * = a tile entered this attempt)\n")
	for _, lvl := range mem.Levels() {
		if lvl == s.View.Level {
			continue // already printed as CURRENT LEVEL above
		}
		v, _ := mem.View(lvl)
		fmt.Fprintf(&b, "level %d:\n", lvl)
		b.WriteString(renderLevel(v, nil, visited))
		if stairs := stairList(v); stairs != "" {
			fmt.Fprintf(&b, "  stairs: %s", stairs)
		}
		if len(v.Portals) > 0 {
			fmt.Fprintf(&b, "  portals: %s", portalList(v))
		}
	}
	b.WriteString("\n")

	if len(recent) > 0 {
		b.WriteString("RECENT MOVES (oldest first)\n")
		for _, r := range recent {
			b.WriteString("  " + r + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("TARGETS ON THIS LEVEL (every reachable F, U, D and portal end; choose one)\n")
	if len(targets) == 0 {
		b.WriteString("  none: no F, U, D or portal is reachable from here.\n")
	} else {
		for _, t := range targets {
			mark := " "
			if chosen != nil && chosen.Pos == t.Pos && chosen.Glyph == t.Glyph {
				mark = "*"
			}
			fmt.Fprintf(&b, "  %s %-12s %d steps; %s\n", mark, t.Name(), t.Steps, targetEffect(t))
		}
	}
	return b.String()
}

// targetEffect describes what reaching a target does.
func targetEffect(t Target) string {
	var what string
	switch {
	case t.Glyph == 'F':
		what = "the finish; reaching it wins the run"
	case t.Glyph == 'U':
		what = "stairs up: takes you one level up"
	case t.Glyph == 'D':
		what = "stairs down: takes you one level down"
	default:
		what = "portal: teleports you to its twin on this level"
	}
	if t.Tried > 0 {
		what += fmt.Sprintf("; already taken %d time(s) and it has not moved you past this level", t.Tried)
	} else if t.Glyph != 'F' {
		what += "; not taken yet"
	}
	switch {
	case t.DeadEnd:
		what += "; the remembered landing has no other exit — taking it strands you"
	case t.LandingKnown:
		what += fmt.Sprintf("; the remembered landing has %d untried target(s)", t.LandingUntried)
	}
	return what
}

// targetLine prints the nearest tile of one glyph with coordinates and steps.
func targetLine(b *strings.Builder, dist map[local]int, v LevelView, glyph byte, name string) {
	p, d, ok := nearestGlyphPos(dist, v.Rows, glyph)
	if !ok {
		fmt.Fprintf(b, "  nearest %s: none on this level\n", name)
		return
	}
	fmt.Fprintf(b, "  nearest %s: %v, %d steps\n", name, p, d)
}
