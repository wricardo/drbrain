package main

import (
	"fmt"
	"sort"
	"strings"
)

// point is a map coordinate.
type point struct {
	X, Y int
}

func (p point) String() string { return fmt.Sprintf("(%d,%d)", p.X, p.Y) }

// direction is one cardinal step. The enum the graph sends uses uppercase
// names; the engine and the state text use lowercase.
type direction struct {
	Name     string // up, down, left, right
	Cardinal string // north, south, west, east
	Dx, Dy   int
}

var directions = []direction{
	{Name: "up", Cardinal: "north", Dx: 0, Dy: -1},
	{Name: "down", Cardinal: "south", Dx: 0, Dy: 1},
	{Name: "left", Cardinal: "west", Dx: -1, Dy: 0},
	{Name: "right", Cardinal: "east", Dx: 1, Dy: 0},
}

// directionByName returns the step for up/down/left/right.
func directionByName(name string) (direction, bool) {
	for _, d := range directions {
		if d.Name == name {
			return d, true
		}
	}
	return direction{}, false
}

// directionAllowed mirrors the engine: an empty list means every direction.
func directionAllowed(c Cell, cardinal string) bool {
	if len(c.AllowedDirections) == 0 {
		return true
	}
	for _, d := range c.AllowedDirections {
		if d == cardinal {
			return true
		}
	}
	return false
}

// stepAllowed mirrors the engine's one-way rules: both the exit from the
// current cell and the entry into the destination must permit the step.
func stepAllowed(from, to Cell, d direction) bool {
	return directionAllowed(from, d.Cardinal) && directionAllowed(to, d.Cardinal)
}

// World is everything the run has seen so far. Fog reveals a window around
// the car on every snapshot; merging those windows over time reconstructs the
// map the car has explored, which is all Jev gets to reason about.
type World struct {
	cells                  map[point]Cell
	minX, minY, maxX, maxY int
}

// NewWorld returns an empty explored map.
func NewWorld() *World {
	return &World{cells: map[point]Cell{}}
}

// Observe merges one nearbyGrid window into the explored map. Off-map cells
// arrive as buildings with out-of-range coordinates and are kept as walls:
// they are impassable either way, and they draw the map's edge.
func (w *World) Observe(nearby [][]Cell) {
	for _, row := range nearby {
		for _, c := range row {
			w.observeCell(c)
		}
	}
}

func (w *World) observeCell(c Cell) {
	p := point{X: c.X, Y: c.Y}
	prev, seen := w.cells[p]
	if !seen {
		if len(w.cells) == 0 {
			w.minX, w.maxX, w.minY, w.maxY = p.X, p.X, p.Y, p.Y
		}
	} else if c.Type == "building" && prev.Type != "building" {
		// Never downgrade a known tile to a wall: off-map cells are also
		// buildings, and a stale window must not erase real map knowledge.
		return
	}
	w.cells[p] = c
	if p.X < w.minX {
		w.minX = p.X
	}
	if p.X > w.maxX {
		w.maxX = p.X
	}
	if p.Y < w.minY {
		w.minY = p.Y
	}
	if p.Y > w.maxY {
		w.maxY = p.Y
	}
}

// Cell returns a known cell.
func (w *World) Cell(p point) (Cell, bool) {
	c, ok := w.cells[p]
	return c, ok
}

// Len is the number of known cells.
func (w *World) Len() int { return len(w.cells) }

// ClearVisited drops the driven trail but keeps the map itself. A reset puts
// the car back at the start; the city does not become unexplored again, so the
// geometry and parks stay known while the previous attempt's trail does not.
func (w *World) ClearVisited() {
	for p, c := range w.cells {
		if c.Visited {
			c.Visited = false
			w.cells[p] = c
		}
	}
}

// Render draws the explored map, one row per y, with column rulers. Unknown
// cells are '?', so the car's knowledge is exactly what the text shows.
func (w *World) Render(player Position, visited map[string]bool) string {
	if len(w.cells) == 0 {
		return "(no cells known)"
	}
	var b strings.Builder
	width := w.maxX - w.minX + 1

	// Column ruler: the last digit of x, repeated, starting at minX.
	b.WriteString("     ")
	for x := w.minX; x <= w.maxX; x++ {
		b.WriteByte(byte('0' + ((x%10)+10)%10))
	}
	b.WriteByte('\n')
	for y := w.minY; y <= w.maxY; y++ {
		fmt.Fprintf(&b, "%4d ", y)
		for x := w.minX; x <= w.maxX; x++ {
			c, ok := w.cells[point{X: x, Y: y}]
			if !ok {
				b.WriteByte('?')
				continue
			}
			b.WriteByte(c.symbol(player.X == x && player.Y == y, visited))
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "(%d columns shown, %d known cells)", width, len(w.cells))
	return b.String()
}

// Distances is a directed breadth-first search from the car over the explored
// map. Directed, because one-way cells are part of the map's rules: a route
// that ignores them would promise steps the car cannot drive.
func (w *World) Distances(from point) map[point]int {
	dist := map[point]int{from: 0}
	queue := []point{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		fromCell, ok := w.cells[cur]
		if !ok {
			continue
		}
		for _, d := range directions {
			next := point{X: cur.X + d.Dx, Y: cur.Y + d.Dy}
			if _, done := dist[next]; done {
				continue
			}
			toCell, known := w.cells[next]
			if !known || !toCell.passable() || !stepAllowed(fromCell, toCell, d) {
				continue
			}
			dist[next] = dist[cur] + 1
			queue = append(queue, next)
		}
	}
	return dist
}

// Target is the nearest known cell matching a predicate.
type Target struct {
	P    point
	Dist int
	OK   bool
}

// nearest picks the closest reachable cell for which want returns true.
func nearest(dist map[point]int, w *World, want func(Cell) bool) Target {
	best := Target{}
	for p, d := range dist {
		c, ok := w.cells[p]
		if !ok || !want(c) {
			continue
		}
		if !best.OK || d < best.Dist || (d == best.Dist && lessPoint(p, best.P)) {
			best = Target{P: p, Dist: d, OK: true}
		}
	}
	return best
}

func lessPoint(a, b point) bool {
	if a.Y != b.Y {
		return a.Y < b.Y
	}
	return a.X < b.X
}

// nearestPark is the closest known unvisited park.
func nearestPark(dist map[point]int, w *World, visited map[string]bool) Target {
	return nearest(dist, w, func(c Cell) bool {
		return c.isPark() && c.ID != "" && !c.Visited && !visited[c.ID]
	})
}

// nearestCharger is the closest known tile that refills the battery.
func nearestCharger(dist map[point]int, w *World) Target {
	return nearest(dist, w, func(c Cell) bool { return c.isCharger() })
}

// nearestFrontier is the closest known cell that touches an unknown cell, so
// the step count to new information. An unknown cell outside the map does not
// count: it can never be revealed.
func nearestFrontier(dist map[point]int, w *World, size int) Target {
	best := Target{}
	for p, d := range dist {
		if !touchesUnknown(w, p, size) {
			continue
		}
		if !best.OK || d < best.Dist || (d == best.Dist && lessPoint(p, best.P)) {
			best = Target{P: p, Dist: d, OK: true}
		}
	}
	return best
}

func touchesUnknown(w *World, p point, size int) bool {
	for _, d := range directions {
		q := point{X: p.X + d.Dx, Y: p.Y + d.Dy}
		if size > 0 && (q.X < 0 || q.Y < 0 || q.X >= size || q.Y >= size) {
			continue
		}
		if _, known := w.cells[q]; !known {
			return true
		}
	}
	return false
}

// revealCount is how many cells in the fog window around p are still unknown,
// so a step can be compared by how much new map it would uncover. With a known
// grid size, cells outside the map are not counted: the edge cannot be
// discovered, and pretending it can would pull the car at the border.
func (w *World) revealCount(p point, radius, size int) int {
	if radius < 1 {
		radius = 1
	}
	n := 0
	for dy := -radius; dy <= radius; dy++ {
		for dx := -radius; dx <= radius; dx++ {
			q := point{X: p.X + dx, Y: p.Y + dy}
			if size > 0 && (q.X < 0 || q.Y < 0 || q.X >= size || q.Y >= size) {
				continue
			}
			if _, known := w.cells[q]; !known {
				n++
			}
		}
	}
	return n
}

// Targets lists the known cells matching want, sorted by directed distance
// from p (nearest first, then by coordinates).
func (w *World) Targets(from point, want func(Cell) bool) []Target {
	dist := w.Distances(from)
	var out []Target
	for q, d := range dist {
		c, ok := w.cells[q]
		if !ok || !want(c) {
			continue
		}
		out = append(out, Target{P: q, Dist: d, OK: true})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dist != out[j].Dist {
			return out[i].Dist < out[j].Dist
		}
		return lessPoint(out[i].P, out[j].P)
	})
	return out
}

// oneWays lists the known directional cells, sorted, for the state text.
func (w *World) oneWays() []Cell {
	var out []Cell
	for _, c := range w.cells {
		if len(c.AllowedDirections) > 0 {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return lessPoint(point{X: out[i].X, Y: out[i].Y}, point{X: out[j].X, Y: out[j].Y})
	})
	return out
}

// targetPhrase describes the nearest target for a reader.
func targetPhrase(label string, t Target) string {
	if !t.OK {
		return label + ": none known"
	}
	if t.Dist == 0 {
		return label + ": here"
	}
	return fmt.Sprintf("%s: %d steps to (%d,%d)", label, t.Dist, t.P.X, t.P.Y)
}

// Path is the shortest route from `from` to `to` over the explored map, as a
// step list. It is directed, so one-way cells constrain the route exactly like
// the engine. Jev picks `to`; this is the deterministic driving the player
// performs to get there. Only known, passable cells are ever crossed.
func (w *World) Path(from, to point) ([]direction, bool) {
	if from == to {
		return nil, true
	}
	if _, ok := w.cells[to]; !ok {
		return nil, false
	}
	type prev struct {
		p point
		d direction
	}
	seen := map[point]prev{from: {}}
	queue := []point{from}
	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		fromCell, ok := w.cells[cur]
		if !ok {
			continue
		}
		for _, d := range directions {
			next := point{X: cur.X + d.Dx, Y: cur.Y + d.Dy}
			if _, done := seen[next]; done {
				continue
			}
			c, known := w.cells[next]
			if !known || !c.passable() || !stepAllowed(fromCell, c, d) {
				continue
			}
			seen[next] = prev{p: cur, d: d}
			if next == to {
				var path []direction
				for p := to; p != from; {
					pr := seen[p]
					path = append(path, pr.d)
					p = pr.p
				}
				for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
					path[i], path[j] = path[j], path[i]
				}
				return path, true
			}
			queue = append(queue, next)
		}
	}
	return nil, false
}
