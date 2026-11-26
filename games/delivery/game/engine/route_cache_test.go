package engine

import (
	"reflect"
	"slices"
	"testing"
)

type referenceRouteNode struct {
	steps, ground int
	parent        Position
}

// Deliberately retain an independent position-map BFS as the property oracle.
// Sharing the flat traversal would hide indexing and shortest-path tie bugs.
func referenceRoutes(w *World, from Position, class *CarClassConfig) map[Position]referenceRouteNode {
	nodes := make(map[Position]referenceRouteNode)
	if !w.City.Walkable(from) {
		return nodes
	}
	nodes[from] = referenceRouteNode{parent: from}
	queue := []Position{from}
	for head := 0; head < len(queue); head++ {
		at := queue[head]
		for _, direction := range AllDirections {
			next, _ := at.Neighbour(direction)
			if _, seen := nodes[next]; seen || !w.City.Walkable(next) {
				continue
			}
			if class == nil {
				if w.ClosedAt(next) {
					continue
				}
			} else {
				probe := Car{Class: *class}
				terrain, _ := w.City.At(next)
				if (w.ClosedAt(next) && !w.carIgnoresClosures(&probe)) || w.vehicleAccessRestricted(&probe, next, terrain) {
					continue
				}
			}
			node := referenceRouteNode{steps: nodes[at].steps + 1, ground: nodes[at].ground, parent: at}
			if terrain, _ := w.City.At(next); terrain == GroundTile {
				node.ground++
			}
			nodes[next] = node
			queue = append(queue, next)
		}
	}
	return nodes
}

func TestCachedRoutesMatchUncachedGeneratedQueries(t *testing.T) {
	w := benchmarkAdvanceWorld(t, 10)
	w.unlocked[MechVehicleAccess] = true
	var walkable []Position
	for y, row := range w.City.Grid {
		for x := range row {
			p := Position{x, y}
			if w.City.Walkable(p) {
				walkable = append(walkable, p)
			}
		}
	}
	// Exercise lane and energy profiles, not only a uniform road lattice.
	for i := range min(12, len(walkable)) {
		terrain := LaneTile
		if i%2 == 0 {
			terrain = GroundTile
		}
		if err := w.City.SetTerrain(walkable[i], terrain); err != nil {
			t.Fatal(err)
		}
	}
	classes := []*CarClassConfig{
		nil,
		{StepCost: 2, LaneAccess: true, RestrictedTerrain: []string{string(GroundTile)}},
		{StepCost: 3, IgnoresClosures: true},
	}
	for round := range 3 {
		w.Tick = int64(round)
		w.closures = []Closure{{
			ID: "property", StartTick: 0, EndTick: 2,
			Tiles: []Position{walkable[round], walkable[len(walkable)/2]},
		}}
		for query := range 32 {
			from := walkable[Roll(w.Seed, int64(query), "perf:property:source", len(walkable))]
			if query == 0 {
				from = walkable[round] // A closed origin must still be escapable.
			}
			for profile, class := range classes {
				want := referenceRoutes(w, from, class)
				table := w.cachedRoutes(from, class)
				if again := w.cachedRoutes(from, class); again != table {
					t.Fatal("same source/profile did not reuse its flood")
				}
				for sample := range 24 {
					to := Position{
						X: Roll(w.Seed, int64(query*24+sample), "perf:property:x", w.City.Width+2) - 1,
						Y: Roll(w.Seed, int64(query*24+sample), "perf:property:y", w.City.Height+2) - 1,
					}
					if sample == 0 {
						to = from
					}
					expected, reachable := want[to]
					distance := -1
					if reachable {
						distance = expected.steps
					}
					if got := table.steps(to); got != distance {
						t.Fatalf("round %d profile %d %v -> %v: cached %d, uncached %d", round, profile, from, to, got, distance)
					}
					if class == nil {
						if got := w.RouteDistance(from, to); got != distance {
							t.Fatalf("route quote %v -> %v = %d, want %d", from, to, got, distance)
						}
					}
					if reachable {
						i, _ := table.index(to)
						parent := int(table.parent[i])
						if got := (Position{parent % table.width, parent / table.width}); got != expected.parent || int(table.ground[i]) != expected.ground {
							t.Fatalf("profile %d path at %v: parent/ground differ from uncached BFS", profile, to)
						}
					}
				}
				if class == nil {
					assertCachedChargers(t, w, from, want)
				}
			}
		}
	}
}

func assertCachedChargers(t *testing.T, w *World, from Position, routes map[Position]referenceRouteNode) {
	t.Helper()
	want := make([]Position, 0)
	for p := range routes {
		if w.City.ChargingAt(p) {
			want = append(want, p)
		}
	}
	slices.SortFunc(want, func(a, b Position) int {
		if delta := routes[a].steps - routes[b].steps; delta != 0 {
			return delta
		}
		if delta := a.Y - b.Y; delta != 0 {
			return delta
		}
		return a.X - b.X
	})
	for _, limit := range []int{0, 1, 3, -1} {
		limited := want
		if limit > 0 && len(limited) > limit {
			limited = limited[:limit]
		}
		if got := w.NearestChargers(from, limit); !reflect.DeepEqual(got, limited) {
			t.Fatalf("chargers from %v limit %d = %v, want %v", from, limit, got, limited)
		}
	}
}

func TestRouteCacheInvalidatesTopologyAndTick(t *testing.T) {
	w := automationWorld(t)
	from, to := Position{1, 1}, Position{3, 1}
	check := func() {
		t.Helper()
		want := w.City.DistanceAvoiding(from, to, w.ClosedAt)
		if got := w.RouteDistance(from, to); got != want {
			t.Fatalf("cached distance = %d, want uncached %d", got, want)
		}
	}
	check()
	w.closures = []Closure{{ID: "test", Tiles: []Position{{2, 1}}, StartTick: 0, EndTick: 2}}
	check()
	w.Tick = 2 // Expiry must invalidate even before the closure phase retires it.
	check()
	if err := w.City.SetTerrain(Position{2, 1}, BuildingTile); err != nil {
		t.Fatal(err)
	}
	check()
	w.City.HideRect(3, 1, 3, 1)
	check()
	w.City.RevealTile(to)
	check()
	w.City.HideRect(3, 1, 3, 1)
	w.City.RevealRect(3, 1, 3, 1)
	check()
	w.City.HideRect(3, 1, 3, 1)
	w.City.RevealAll()
	check()
	if err := w.City.applyEffects([]TierEffect{{Type: EffectPaveRoad, Tiles: []TileWrite{{X: 2, Y: 1, Terrain: "road"}}}}); err != nil {
		t.Fatal(err)
	}
	check()
	width, height := w.City.Width, w.City.Height
	if err := w.City.growGrid(width+1, height+1); err != nil {
		t.Fatal(err)
	}
	check()
	w.City = w.City.Clone() // Tier commits replace City, not just its revision.
	check()
	if got := w.RouteDistance(Position{-1, -1}, to); got != -1 {
		t.Fatalf("off-grid route = %d", got)
	}
	if got := w.RouteDistance(Position{-1, -1}, Position{-1, -1}); got != 0 {
		t.Fatalf("equal off-grid endpoints = %d", got)
	}
}

func TestRouteCacheReverseQuotesRespectClosedOrigin(t *testing.T) {
	w := automationWorld(t)
	from, to := Position{1, 1}, Position{3, 1}
	w.closures = []Closure{{ID: "origin", Tiles: []Position{from}, StartTick: 0, EndTick: 10}}
	if got := w.RouteDistance(to, from); got != -1 {
		t.Fatalf("entry to closed destination = %d", got)
	}
	if got, want := w.RouteDistance(from, to), w.City.DistanceAvoiding(from, to, w.ClosedAt); got != want || got < 0 {
		t.Fatalf("leaving closed origin = %d, want %d", got, want)
	}
}
