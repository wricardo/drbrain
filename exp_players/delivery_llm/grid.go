package main

import (
	"container/heap"
	"fmt"
)

// grid.go is the glyph grid the planner routes over: Dijkstra paths with
// battery cost, charge spots and the nearest-charger query. Tour planning is
// in route.go, execution in exec.go.

const (
	chargeAtPct   = 0.90 // top up at a charger below this fraction
	reserveLowPct = 0.50 // find a charger when idle below this fraction
	minMoveBatt   = 10   // never accept an order with less usable battery
)

type tile struct{ x, y int }

type grid struct {
	w, h      int
	tick      int
	rows      [][]byte
	occupied  map[string]bool
	cars      map[string]int // cars standing on a tile, for charging slots
	kitchens  map[string]Point
	customers map[string]Point
	depots    []Point // ChargeSlots is set on depot points
	chargers  []Point
	// hardOcc makes tiles holding other cars impassable instead of merely
	// expensive. Used to route around a car that just refused a move.
	hardOcc bool
}

func newGrid(s *Snapshot) *grid {
	g := &grid{
		tick:      s.Tick,
		occupied:  map[string]bool{},
		cars:      map[string]int{},
		kitchens:  map[string]Point{},
		customers: map[string]Point{},
		depots:    s.City.Depots,
		chargers:  s.City.Chargers,
	}
	g.h = len(s.City.Rows)
	for _, row := range s.City.Rows {
		g.rows = append(g.rows, []byte(row))
		if len(row) > g.w {
			g.w = len(row)
		}
	}
	for _, p := range s.City.Kitchens {
		g.kitchens[p.ID] = p
	}
	for _, p := range s.City.Customers {
		g.customers[p.ID] = p
	}
	for _, c := range s.Cars {
		g.occupied[key(c.X, c.Y)] = true
		g.cars[key(c.X, c.Y)]++
	}
	return g
}

func key(x, y int) string { return fmt.Sprintf("%d,%d", x, y) }

func blocked(ch byte) bool {
	switch ch {
	case '#', 'B', '?', 'X':
		return true
	}
	return false
}

func glyphCost(ch byte) int {
	if ch == ',' {
		return 2
	}
	return 1
}

func (g *grid) at(x, y int) byte {
	if y < 0 || y >= len(g.rows) || x < 0 || x >= len(g.rows[y]) {
		return '#'
	}
	return g.rows[y][x]
}

type node struct {
	cost int
	idx  int
}

type minHeap []node

func (h minHeap) Len() int           { return len(h) }
func (h minHeap) Less(i, j int) bool { return h[i].cost < h[j].cost }
func (h minHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *minHeap) Push(v any)        { *h = append(*h, v.(node)) }
func (h *minHeap) Pop() any {
	old := *h
	n := len(old)
	v := old[n-1]
	*h = old[:n-1]
	return v
}

var dirs = []struct {
	name string
	dx   int
	dy   int
}{
	{"NORTH", 0, -1}, {"SOUTH", 0, 1}, {"EAST", 1, 0}, {"WEST", -1, 0},
}

// path runs Dijkstra from (sx,sy) to (tx,ty) over the glyph grid and returns
// the step directions and the battery those steps spend. Occupied tiles add a
// routing penalty instead of being forbidden: a following car can enter a tile
// vacated on the same tick, and a hard block made tight depots unroutable. The
// penalty only steers the search; it is never battery.
func (g *grid) path(sx, sy, tx, ty int) ([]string, int, bool) {
	if sx == tx && sy == ty {
		return nil, 0, true
	}
	w, h := g.w, g.h
	idx := func(x, y int) int { return y*w + x }
	best := make([]int, w*h)
	for i := range best {
		best[i] = 1 << 30
	}
	prev := make([]int, w*h)
	for i := range prev {
		prev[i] = -1
	}
	start, goal := idx(sx, sy), idx(tx, ty)
	best[start] = 0
	hq := &minHeap{{0, start}}
	heap.Init(hq)
	for hq.Len() > 0 {
		cur := heap.Pop(hq).(node)
		if cur.cost > best[cur.idx] {
			continue
		}
		if cur.idx == goal {
			break
		}
		x, y := cur.idx%w, cur.idx/w
		for _, d := range dirs {
			nx, ny := x+d.dx, y+d.dy
			if nx < 0 || ny < 0 || nx >= g.w || ny >= g.h {
				continue
			}
			ch := g.at(nx, ny)
			if blocked(ch) {
				continue
			}
			extra := 0
			if g.occupied[key(nx, ny)] && !(nx == tx && ny == ty) && !(nx == sx && ny == sy) {
				if g.hardOcc {
					continue
				}
				extra = 6
			}
			n := idx(nx, ny)
			next := cur.cost + glyphCost(ch) + extra
			if next < best[n] {
				best[n] = next
				prev[n] = cur.idx
				heap.Push(hq, node{next, n})
			}
		}
	}
	if prev[goal] < 0 && goal != start {
		return nil, 0, false
	}
	var dirsOut []string
	battery := 0
	for cur := goal; cur != start; {
		p := prev[cur]
		if p < 0 {
			return nil, 0, false
		}
		x, y := cur%w, cur/w
		battery += glyphCost(g.at(x, y))
		px, py := p%w, p/w
		switch {
		case x > px:
			dirsOut = append(dirsOut, "EAST")
		case x < px:
			dirsOut = append(dirsOut, "WEST")
		case y > py:
			dirsOut = append(dirsOut, "SOUTH")
		default:
			dirsOut = append(dirsOut, "NORTH")
		}
		cur = p
	}
	// Reverse.
	for i, j := 0, len(dirsOut)-1; i < j; i, j = i+1, j-1 {
		dirsOut[i], dirsOut[j] = dirsOut[j], dirsOut[i]
	}
	return dirsOut, battery, true
}

func (g *grid) chargeSpots() []Point {
	out := append([]Point(nil), g.depots...)
	return append(out, g.chargers...)
}

func (g *grid) isCharger(p Point) bool {
	for _, c := range g.chargers {
		if c.X == p.X && c.Y == p.Y {
			return true
		}
	}
	return false
}

// bestDepot finds the nearest reachable depot for charging and parked wages.
// The returned cost is battery: path cost times the car's step cost.
func (g *grid) bestDepot(car Car) (Point, []string, int, bool) {
	var best Point
	var bestPath []string
	bestCost := 1 << 30
	found := false
	for _, p := range g.depots {
		path, cost, ok := g.path(car.X, car.Y, p.X, p.Y)
		if ok && cost < bestCost {
			best, bestPath, bestCost, found = p, path, cost, true
		}
	}
	return best, bestPath, bestCost * stepCostOf(car.ClassName), found
}

// bestCharge ignores a standalone charger another car stands on, because a
// charger holds one car and a queued move into it is refused. The other side of
// that rule is the bug this guards: a car with a few battery left next to an
// occupied charger has no reachable charge tile at all, so it must be towed
// rather than left to idle there for the rest of the run. canReachCharge is the
// reachability test the tow decision uses.

// canReachCharge reports whether the car has the battery to arrive on some
// charge tile it may actually enter. A depot holds any number of cars, so it
// is always a target; a standalone charger holds one, so one occupied by
// another car is not (routing treats occupied tiles as merely expensive, which
// is right for a following car and wrong for arriving on a capacity-1 tile).
func (g *grid) canReachCharge(car Car) bool {
	self := key(car.X, car.Y)
	if g.charges(Point{X: car.X, Y: car.Y}) {
		return true
	}
	for _, p := range g.chargeSpots() {
		if g.isCharger(p) && g.occupied[key(p.X, p.Y)] && key(p.X, p.Y) != self {
			continue
		}
		if _, cost, ok := g.path(car.X, car.Y, p.X, p.Y); ok && cost*stepCostOf(car.ClassName) <= car.Battery {
			return true
		}
	}
	return false
}

// bestCharge picks the nearest reachable charge spot; depots win ties because
// they sell cheaper, faster energy and hold any number of cars. The returned
// cost is battery: path cost times the car's step cost.
func (g *grid) bestCharge(car Car) (Point, []string, int, bool) {
	var best Point
	var bestPath []string
	bestCost := 1 << 30
	found := false
	self := key(car.X, car.Y)
	for _, p := range g.chargeSpots() {
		if g.isCharger(p) && g.occupied[key(p.X, p.Y)] && key(p.X, p.Y) != self {
			continue
		}
		path, cost, ok := g.path(car.X, car.Y, p.X, p.Y)
		if !ok {
			continue
		}
		if g.isCharger(p) {
			cost += 2
		}
		if cost < bestCost {
			best, bestPath, bestCost, found = p, path, cost, true
		}
	}
	return best, bestPath, bestCost * stepCostOf(car.ClassName), found
}
