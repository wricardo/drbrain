package main

import (
	"strings"
	"testing"
)

func testState() (*GameState, *World) {
	g := &GameState{
		PlayerPos:         Position{X: 1, Y: 1},
		Battery:           5,
		MaxBattery:        10,
		Score:             1,
		TotalParks:        3,
		VisitedParks:      []VisitedPark{{ID: "p1", Visited: true}},
		CurrentMovesCount: 7,
		FogEnabled:        true,
		FogRadius:         1,
		NearbyGrid: [][]Cell{
			{cell(0, 0, "road"), park(1, 0, "p2", false), cell(2, 0, "building")},
			{cell(0, 1, "road"), cell(1, 1, "road"), cell(2, 1, "supercharger")},
			{cell(0, 2, "water"), cell(1, 2, "water"), park(2, 2, "p3", false)},
		},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	return g, w
}

func TestDestinationsAreSeenAndUnique(t *testing.T) {
	g, w := testState()
	dests := destinations(g, w, 10)
	seen := map[string]Destination{}
	for _, d := range dests {
		key := destKey(d.P)
		if _, dup := seen[key]; dup {
			t.Fatalf("duplicate destination %s", key)
		}
		seen[key] = d
		if _, known := w.Cell(d.P); !known {
			t.Fatalf("destination %v is not a seen cell", d.P)
		}
		if d.P == g.PlayerPos.point() {
			t.Fatalf("car position offered as a destination")
		}
	}
	if d, ok := seen["1,0"]; !ok || d.Kind != "park" || d.Cell.ID != "p2" {
		t.Fatalf("park p2 not offered: %+v", seen["1,0"])
	}
	if d, ok := seen["2,1"]; !ok || d.Kind != "charger" {
		t.Fatalf("charger not offered: %+v", seen["2,1"])
	}
}

func TestDestinationsListUnexploredEdge(t *testing.T) {
	g := &GameState{
		PlayerPos:  Position{X: 0, Y: 0},
		Battery:    5,
		MaxBattery: 10,
		FogRadius:  1,
		NearbyGrid: [][]Cell{
			{cell(0, 0, "road"), cell(1, 0, "building")},
			{cell(0, 1, "road"), cell(1, 1, "building")},
		},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	dests := destinations(g, w, 5) // a 5x5 map leaves in-bounds unknown cells
	var edge *Destination
	for i := range dests {
		if dests[i].Kind == "unexplored" {
			edge = &dests[i]
		}
	}
	if edge == nil {
		t.Fatalf("no unexplored edge offered: %+v", dests)
	}
	if edge.P != (point{0, 1}) {
		t.Fatalf("unexplored edge = %v, want (0,1)", edge.P)
	}
}

func TestDestinationsSkipVisitedPark(t *testing.T) {
	g, w := testState()
	g.VisitedParks = append(g.VisitedParks, VisitedPark{ID: "p2", Visited: true})
	for _, d := range destinations(g, w, 3) {
		if d.Kind == "park" && d.Cell.ID == "p2" {
			t.Fatalf("visited park p2 still offered")
		}
	}
}

func TestBuildStateListsDestinations(t *testing.T) {
	g, w := testState()
	dests := destinations(g, w, 3)
	state := BuildState(&Session{ID: "s1", MapName: "test", GameState: g, GameMap: &GameMap{GridSize: 3}}, w, dests, nil)
	for _, want := range []string{
		"Session s1", "map test", "Parks collected: 1 of 3 (2 remaining)",
		"@", "Fog radius 1", "The map is 3x3",
		"DESTINATIONS", "park p2 at (1,0): 1 steps", "charger at (2,1): 1 steps", "unexplored edge",
	} {
		if !strings.Contains(state, want) {
			t.Fatalf("state missing %q:\n%s", want, state)
		}
	}
}

func TestBuildStateReportsBoxedIn(t *testing.T) {
	g := &GameState{
		PlayerPos:  Position{},
		Battery:    5,
		MaxBattery: 10,
		NearbyGrid: [][]Cell{{cell(0, 0, "road"), cell(1, 0, "building")}},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	state := BuildState(&Session{ID: "s", GameState: g}, w, destinations(g, w, 0), nil)
	if !strings.Contains(state, "boxed in") {
		t.Fatalf("state did not report the dead end:\n%s", state)
	}
}

func TestDestinationsOfferChargersAsWaypointsAtFullBattery(t *testing.T) {
	g, w := testState()
	g.Battery = g.MaxBattery
	var chargers int
	for _, d := range destinations(g, w, 10) {
		if d.Kind == "charger" {
			chargers++
		}
	}
	if chargers == 0 {
		t.Fatalf("no charger waypoint offered at full battery: %+v", destinations(g, w, 10))
	}
}

func TestDestinationsPreferDistantEdges(t *testing.T) {
	g := &GameState{
		PlayerPos:  Position{X: 0, Y: 0},
		Battery:    10,
		MaxBattery: 10,
		FogRadius:  1,
		NearbyGrid: [][]Cell{
			{cell(0, 0, "road"), Cell{X: 1, Y: 0, Type: "supercharger"}},
			{cell(0, 1, "road")},
			{cell(0, 2, "road")},
			{cell(0, 3, "road")},
		},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	var edges []Destination
	for _, d := range destinations(g, w, 5) {
		if d.Kind == "unexplored" {
			edges = append(edges, d)
		}
	}
	if len(edges) == 0 {
		t.Fatalf("no unexplored edges offered")
	}
	// Each sector offers a near and a far target: the corridor gets the deep
	// push and the near edge keeps branching possible.
	var near, far bool
	for _, d := range edges {
		if d.Dist <= 2 {
			near = true
		}
		if d.Dist >= 3 {
			far = true
		}
	}
	if !near || !far {
		t.Fatalf("sector edges = %+v, want both a near and a far option", edges)
	}
}

func TestCanMakeSafeStep(t *testing.T) {
	g, w := testState()
	g.Battery = 5
	if !canMakeSafeStep(g, w) {
		t.Fatalf("5 battery should permit a step")
	}
	g.Battery = 1
	if !canMakeSafeStep(g, w) {
		// (2,1) supercharger is adjacent and entering it refills before the
		// stranded check, so stepping onto it is safe.
		t.Fatalf("adjacent supercharger should be a safe step at 1 battery")
	}
	g.PlayerPos = Position{X: 0, Y: 0}
	if canMakeSafeStep(g, w) {
		t.Fatalf("1 battery with no adjacent charger cannot move safely")
	}
}

func TestDestinationsDropDoomedParksButKeepEdges(t *testing.T) {
	g := &GameState{
		PlayerPos:  Position{X: 0, Y: 0},
		Battery:    5,
		MaxBattery: 10,
		FogRadius:  1,
		TotalParks: 2,
		NearbyGrid: [][]Cell{
			{cell(0, 0, "road"), cell(1, 0, "road"), cell(2, 0, "road"), cell(3, 0, "road"), park(4, 0, "p1", false)},
			{Cell{X: 0, Y: 1, Type: "supercharger"}, cell(1, 1, "road")},
		},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	dests := destinations(g, w, 5)
	for _, d := range dests {
		if d.Kind == "park" {
			t.Fatalf("offered a park that cannot return to a charger: %+v", d)
		}
	}
	var edgeSeen bool
	for _, d := range dests {
		if d.Kind == "unexplored" {
			edgeSeen = true
		}
	}
	if !edgeSeen {
		t.Fatalf("unexplored edges must stay available even when risky: %+v", dests)
	}
}

func TestDestinationsEmptyWhenNothingCanReturn(t *testing.T) {
	g := &GameState{
		PlayerPos:  Position{X: 0, Y: 0},
		Battery:    1,
		MaxBattery: 10,
		FogRadius:  1,
		NearbyGrid: [][]Cell{
			{cell(0, 0, "road"), cell(1, 0, "road")},
			{cell(0, 1, "road"), cell(1, 1, "road")},
		},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	if dests := destinations(g, w, 5); len(dests) != 0 {
		t.Fatalf("offered doomed destinations at 1 battery: %+v", dests)
	}
}

func TestDestinationsOfferLastParkEvenWithoutReturn(t *testing.T) {
	// A route-safe park with no survivable return: reachable with 4 battery,
	// but leaving it for the charger four steps back is impossible.
	makeState := func() (*GameState, *World) {
		g := &GameState{
			PlayerPos:  Position{X: 0, Y: 0},
			Battery:    4,
			MaxBattery: 10,
			FogRadius:  1,
			TotalParks: 1,
			NearbyGrid: [][]Cell{
				{cell(0, 0, "road"), Cell{X: 1, Y: 0, Type: "supercharger"}},
				{cell(0, 1, "road")},
				{cell(0, 2, "road")},
				{park(0, 3, "p1", false)},
			},
		}
		w := NewWorld()
		w.Observe(g.NearbyGrid)
		return g, w
	}
	g, w := makeState()
	var seen bool
	for _, d := range destinations(g, w, 10) {
		if d.Kind == "park" && d.Cell.ID == "p1" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("last park was dropped despite winning on arrival: %+v", destinations(g, w, 10))
	}

	// With another park still to find, the same doomed trip is dropped.
	g, w = makeState()
	g.TotalParks = 2
	for _, d := range destinations(g, w, 10) {
		if d.Kind == "park" {
			t.Fatalf("doomed park offered while another park remains: %+v", d)
		}
	}
}

func TestDestinationsOfferDifferentSectors(t *testing.T) {
	g := &GameState{
		PlayerPos:  Position{X: 0, Y: 0},
		Battery:    10,
		MaxBattery: 10,
		FogRadius:  1,
		NearbyGrid: [][]Cell{
			{cell(0, 0, "road"), cell(1, 0, "road"), cell(2, 0, "road"), cell(3, 0, "road")},
			{cell(0, 1, "road")},
			{cell(0, 2, "road")},
		},
	}
	w := NewWorld()
	w.Observe(g.NearbyGrid)
	var east, south int
	for _, d := range destinations(g, w, 10) {
		if d.Kind != "unexplored" {
			continue
		}
		if d.P.X > 0 {
			east++
		}
		if d.P.Y > 0 && d.P.X == 0 {
			south++
		}
	}
	if east == 0 || south == 0 {
		t.Fatalf("sector exploration missed a direction: east=%d south=%d", east, south)
	}
}
