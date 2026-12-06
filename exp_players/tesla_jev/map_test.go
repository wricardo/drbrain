package main

import (
	"strings"
	"testing"
)

func cell(x, y int, typ string) Cell { return Cell{X: x, Y: y, Type: typ} }

func park(x, y int, id string, visited bool) Cell {
	return Cell{X: x, Y: y, Type: "park", ID: id, Visited: visited}
}

func TestWorldMergesWindowsAndKeepsKnowledge(t *testing.T) {
	w := NewWorld()
	w.Observe([][]Cell{
		{cell(0, 0, "road"), cell(1, 0, "park")},
		{cell(0, 1, "building"), cell(1, 1, "road")},
	})
	w.Observe([][]Cell{
		{cell(1, 0, "building"), cell(2, 0, "water")},
		{cell(1, 1, "road"), cell(2, 1, "road")},
	})
	if w.Len() != 6 {
		t.Fatalf("known cells = %d, want 6", w.Len())
	}
	// The second window moved past (0,0); the first observation must survive.
	if c, ok := w.Cell(point{0, 0}); !ok || c.Type != "road" {
		t.Fatalf("(0,0) = %+v, ok=%v; want the earlier road", c, ok)
	}
	// A park seen again as an off-map building (empty id) must not be downgraded.
	w.Observe([][]Cell{{cell(1, 0, "building")}})
	if c, _ := w.Cell(point{1, 0}); c.Type != "park" {
		t.Fatalf("(1,0) = %s, want park (no downgrade to wall)", c.Type)
	}
}

func TestWorldRenderSymbols(t *testing.T) {
	w := NewWorld()
	w.Observe([][]Cell{
		{park(0, 0, "p1", false), cell(1, 0, "road")},
		{cell(0, 1, "supercharger"), cell(1, 1, "water")},
	})
	out := w.Render(Position{X: 1, Y: 0}, map[string]bool{})
	for _, want := range []string{"01", "p@", "C~"} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestDirectedDistancesRespectOneWay(t *testing.T) {
	w := NewWorld()
	oneWayEast := Cell{X: 1, Y: 0, Type: "road", AllowedDirections: []string{"east"}}
	w.Observe([][]Cell{{cell(0, 0, "road"), oneWayEast, cell(2, 0, "road")}})

	from := w.Distances(point{0, 0})
	if got := from[point{2, 0}]; got != 2 {
		t.Fatalf("distance to (2,0) = %d, want 2", got)
	}
	back := w.Distances(point{1, 0})
	if _, ok := back[point{0, 0}]; ok {
		t.Fatalf("(1,0) is east-only, but it found a west route: %+v", back)
	}
}

func TestNearestIgnoresVisitedParksAndWalls(t *testing.T) {
	w := NewWorld()
	w.Observe([][]Cell{
		{cell(0, 0, "road"), park(1, 0, "p1", true), park(2, 0, "p2", false)},
		{cell(0, 1, "road"), cell(1, 1, "water"), cell(2, 1, "road")},
	})
	dist := w.Distances(point{0, 0})
	target := nearestPark(dist, w, map[string]bool{"p1": true})
	if !target.OK || target.Dist != 2 || target.P != (point{2, 0}) {
		t.Fatalf("nearest park = %+v, want (2,0) at 2 steps", target)
	}
	if got := nearestCharger(dist, w); got.OK {
		t.Fatalf("nearest charger = %+v, want none", got)
	}
}

func TestClearVisitedKeepsMapGeometry(t *testing.T) {
	w := NewWorld()
	driven := Cell{X: 1, Y: 0, Type: "road", Visited: true}
	w.Observe([][]Cell{{cell(0, 0, "road"), driven, park(2, 0, "p1", false)}})
	w.ClearVisited()
	if w.Len() != 3 {
		t.Fatalf("clear visited dropped cells: %d known", w.Len())
	}
	if c, _ := w.Cell(point{1, 0}); c.Visited {
		t.Fatalf("driven trail survived ClearVisited: %+v", c)
	}
	if c, _ := w.Cell(point{2, 0}); c.ID != "p1" {
		t.Fatalf("park knowledge lost: %+v", c)
	}
}

func TestRevealAndFrontierIgnoreOutsideTheMap(t *testing.T) {
	w := NewWorld()
	// A 3x3 map; the car sits in the top-left corner.
	w.Observe([][]Cell{{cell(0, 0, "road"), cell(1, 0, "road"), cell(2, 0, "road")}})
	// Without a size, the 3x3 window says 6 unknown; with size 3, only the two
	// in-bounds rows below the car are unknown.
	if got := w.revealCount(point{0, 0}, 1, 0); got != 7 {
		t.Fatalf("unclamped revealCount = %d, want 7", got)
	}
	if got := w.revealCount(point{0, 0}, 1, 3); got != 2 {
		t.Fatalf("clamped revealCount = %d, want 2", got)
	}
	dist := w.Distances(point{0, 0})
	// In a 2x2 map with the top row and (0,1) known, (1,0)'s only unknown
	// neighbours are outside the map, so it is not a frontier; without a size
	// the same cell looks like it touches unexplored map.
	small := NewWorld()
	small.Observe([][]Cell{{cell(0, 0, "road"), cell(1, 0, "road")}, {cell(0, 1, "road"), cell(1, 1, "road")}})
	smallDist := small.Distances(point{1, 0})
	if target := nearestFrontier(smallDist, small, 2); target.OK {
		t.Fatalf("frontier with size = %+v, want none", target)
	}
	if target := nearestFrontier(smallDist, small, 0); !target.OK {
		t.Fatalf("frontier without size = %+v, want the edge cell", target)
	}
	_ = dist
}

func TestPathFollowsOneWayRules(t *testing.T) {
	w := NewWorld()
	oneWayEast := Cell{X: 1, Y: 0, Type: "road", AllowedDirections: []string{"east"}}
	w.Observe([][]Cell{{cell(0, 0, "road"), oneWayEast, cell(2, 0, "road")}})

	path, ok := w.Path(point{0, 0}, point{2, 0})
	if !ok || len(path) != 2 || path[0].Name != "right" || path[1].Name != "right" {
		t.Fatalf("path = %+v ok=%v, want right,right", path, ok)
	}
	if _, ok := w.Path(point{2, 0}, point{0, 0}); ok {
		t.Fatalf("found a westbound path through an east-only cell")
	}
}

func TestPathRejectsUnknownTarget(t *testing.T) {
	w := NewWorld()
	w.Observe([][]Cell{{cell(0, 0, "road")}})
	if _, ok := w.Path(point{0, 0}, point{5, 5}); ok {
		t.Fatalf("routed to a cell that has never been seen")
	}
}
