package main

import (
	"fmt"
	"sort"
	"strings"
)

// Destination is one seen cell Jev may choose to drive to. The code knows the
// shortest route over explored road and the battery left on arrival; Jev names
// the cell. Nothing here ranks destinations — the numbers are facts, the choice
// is Jev's.
type Destination struct {
	P       point
	Cell    Cell
	Dist    int         // steps over explored road
	Path    []direction // the route the player will drive
	Arrival int         // battery on arrival, refills included
	Kind    string      // park, charger or unexplored
	Note    string      // the facts a choice needs
}

// destKey is the choice option key: the seen cell's coordinates.
func destKey(p point) string { return fmt.Sprintf("%d,%d", p.X, p.Y) }

// simulateBattery walks a route and reports the battery on arrival. It
// mirrors the engine: each step costs one, a charger refills on entry, and a
// step that would leave 0 battery off a charger is not drivable. Routes are
// over cells the car has seen, so the only unknown is the engine's response.
func simulateRoute(w *World, maxBattery, battery int, start point, path []direction) (int, bool) {
	pos := start
	for _, d := range path {
		pos = point{X: pos.X + d.Dx, Y: pos.Y + d.Dy}
		c, ok := w.Cell(pos)
		if !ok || !c.passable() {
			return 0, false
		}
		if !c.isCharger() && battery <= 1 {
			return 0, false
		}
		battery--
		if c.isCharger() {
			battery = maxBattery
		}
	}
	return battery, true
}

func simulateBattery(g *GameState, w *World, path []direction) (int, bool) {
	return simulateRoute(w, g.MaxBattery, g.Battery, g.PlayerPos.point(), path)
}

// destinations lists the seen cells worth driving to: known unvisited parks,
// the nearest charger when the battery is half or below, and the nearest
// unexplored edges. A destination whose route would strand the car is never
// listed; and when at least one destination leaves enough battery to reach a
// known charger afterwards, only those survivable destinations are listed.
// That keeps the option set honest: the car is never invited into a pocket it
// cannot leave.
func destinations(g *GameState, w *World, size int) []Destination {
	here := g.PlayerPos.point()
	visited := g.visitedParkSet()
	used := map[point]bool{here: true}

	type candidate struct {
		d        Destination
		returnOK bool
	}
	var all []candidate

	build := func(p point, kind string, noteFor func(arrival int, returnOK bool) string) {
		if used[p] {
			return
		}
		path, ok := w.Path(here, p)
		if !ok {
			return
		}
		arrival, safe := simulateBattery(g, w, path)
		if !safe {
			return
		}
		returnOK := true
		if kind != "charger" {
			// The return trip must be checked as a route, not a raw distance:
			// a charger on the way back refills the battery mid-leg, which is
			// exactly how a longer trip becomes survivable.
			returnOK = false
			if after := nearestCharger(w.Distances(p), w); after.OK {
				if back, ok := w.Path(p, after.P); ok {
					_, safe := simulateRoute(w, g.MaxBattery, arrival, p, back)
					returnOK = safe
				}
			}
		}
		used[p] = true
		d := Destination{P: p, Cell: w.mustCell(p), Dist: len(path), Path: path, Arrival: arrival, Kind: kind, Note: noteFor(arrival, returnOK)}
		d.Note = noteFor(arrival, returnOK)
		all = append(all, candidate{d: d, returnOK: returnOK})
	}

	parks := w.Targets(here, func(c Cell) bool {
		return c.isPark() && c.ID != "" && !c.Visited && !visited[c.ID]
	})
	for _, p := range parks {
		build(p.P, "park", func(arrival int, returnOK bool) string {
			if after := nearestCharger(w.Distances(p.P), w); after.OK {
				verdict := "can reach a charger after it"
				if !returnOK {
					verdict = "CANNOT reach a charger after it"
				}
				return fmt.Sprintf("arrive with %d/%d battery; charger %d steps after it (%s)", arrival, g.MaxBattery, after.Dist, verdict)
			}
			return fmt.Sprintf("arrive with %d/%d battery; no charger known from there", arrival, g.MaxBattery)
		})
	}

	// Known chargers are waypoints as well as refill stops, but only useful
	// ones: a charger must either refill a low battery or move the car closer
	// to the unexplored frontier. Otherwise two known chargers become a shuttle
	// (drive east 20, drive west 20) that never reveals new map.
	hereDist := w.Distances(here)
	hereFrontier := nearestFrontier(hereDist, w, size)
	herePark := nearestPark(hereDist, w, visited)
	if cs := w.Targets(here, func(c Cell) bool { return c.isCharger() }); len(cs) > 0 {
		added := 0
		for _, c := range cs {
			if added >= 4 {
				break
			}
			useful := g.Battery*2 <= g.MaxBattery // refill stop
			if !useful && hereFrontier.OK {
				if cf := nearestFrontier(w.Distances(c.P), w, size); cf.OK {
					useful = cf.Dist < hereFrontier.Dist
				}
			}
			if !useful && herePark.OK {
				if pf := nearestPark(w.Distances(c.P), w, visited); pf.OK && pf.Dist < herePark.Dist {
					useful = true
				}
			}
			if !useful {
				continue
			}
			before := len(all)
			build(c.P, "charger", func(arrival int, _ bool) string {
				return fmt.Sprintf("arrive with %d/%d; entering refills the battery to max", arrival, g.MaxBattery)
			})
			if len(all) > before {
				added++
			}
		}
	}

	dist := w.Distances(here)
	// One frontier target per compass sector (nearest and farthest route-safe):
	// deepest-first alone chases along a charger-lined corridor and never turns
	// into a side street, where parks often are. Offering a near and a far edge
	// in each direction lets Jev choose between depth and branching.
	sectors := map[string][]point{}
	for p := range dist {
		if p == here || used[p] || !touchesUnknown(w, p, size) {
			continue
		}
		s := sectorOf(here, p)
		sectors[s] = append(sectors[s], p)
	}
	built := 0
	for _, sector := range []string{"N", "S", "E", "W"} {
		pts := sectors[sector]
		if len(pts) == 0 {
			continue
		}
		sort.Slice(pts, func(i, j int) bool {
			if dist[pts[i]] != dist[pts[j]] {
				return dist[pts[i]] < dist[pts[j]]
			}
			return lessPoint(pts[i], pts[j])
		})
		picks := []point{pts[0]}
		if last := pts[len(pts)-1]; last != pts[0] {
			picks = append(picks, last)
		}
		for _, p := range picks {
			if built >= 8 {
				break
			}
			reveals := w.revealCount(p, g.FogRadius, size)
			before := len(all)
			build(p, "unexplored", func(arrival int, returnOK bool) string {
				verdict := "no charger known from there"
				if after := nearestCharger(w.Distances(p), w); after.OK {
					if returnOK {
						verdict = fmt.Sprintf("charger %d steps from there (can return)", after.Dist)
					} else {
						verdict = fmt.Sprintf("charger %d steps from there (CANNOT return)", after.Dist)
					}
				}
				return fmt.Sprintf("arrive with %d/%d battery; %s; reveals up to %d unknown cells", arrival, g.MaxBattery, verdict, reveals)
			})
			if len(all) > before {
				built++
			}
		}
	}

	// Survivability filter: known parks are only offered when the return leg
	// works, because a park is a known target and a doomed trip wastes the
	// run. Unexplored edges are always offered when their route itself is safe:
	// the fog may hide a charger next to the destination, and refusing to look
	// would leave the map forever unknown. The edge's note says whether it can
	// return.
	anyReturn := false
	for _, c := range all {
		if c.returnOK && c.d.Kind != "unexplored" {
			anyReturn = true
			break
		}
	}
	lastPark := g.remainingParks() <= 1
	var kept []Destination
	for _, c := range all {
		keep := c.d.Kind == "unexplored" || !anyReturn || c.returnOK
		if !keep && lastPark && c.d.Kind == "park" {
			// Collecting the last park wins immediately; a return trip is
			// irrelevant. Dropping it here could make a won position unwinnable.
			keep = true
		}
		if keep {
			kept = append(kept, c.d)
		}
	}
	if len(kept) == 0 {
		if cs := w.Targets(here, func(c Cell) bool { return c.isCharger() }); len(cs) > 0 {
			build(cs[0].P, "charger", func(arrival int, _ bool) string {
				return fmt.Sprintf("arrive with %d/%d; entering refills the battery to max", arrival, g.MaxBattery)
			})
			for _, c := range all {
				if c.d.Kind == "charger" {
					kept = append(kept, c.d)
				}
			}
		}
	}
	return kept
}

// destinationCriteria is the one-line description used as a choice criterion.
func destinationCriteria(d Destination) string {
	name := "cell"
	switch d.Kind {
	case "park":
		name = "park " + d.Cell.ID
	case "charger":
		name = "charger"
	case "unexplored":
		name = "unexplored edge"
	}
	return fmt.Sprintf("%s at %v: %d steps; %s", name, d.P, d.Dist, d.Note)
}

// BuildState renders the situation Jev reads before choosing a destination:
// the rules, the car, the explored map, and every seen cell the code can
// drive to. It never states a preference.
func BuildState(s *Session, w *World, dests []Destination, recent []string) string {
	g := s.GameState
	visited := g.visitedParkSet()
	size := 0
	if s.GameMap != nil {
		size = s.GameMap.GridSize
	}
	var b strings.Builder

	fmt.Fprintf(&b, "TESLA — fog run. Session %s, map %s.\n\n", s.ID, s.MapName)

	b.WriteString("GOAL\n")
	fmt.Fprintf(&b, "Visit every park to win. Parks collected: %d of %d (%d remaining).\n", g.Score, g.TotalParks, g.remainingParks())
	b.WriteString("The run ends on a crash (water, building or map edge), when the battery reaches 0 away from a charger,\n")
	b.WriteString("when every park is visited, or after more than 2 moves per map cell without a reset.\n\n")

	b.WriteString("RULES\n")
	b.WriteString("Each step costs 1 battery. Entering a HOME or SUPERCHARGER refills the battery to its maximum.\n")
	b.WriteString("Coordinates: x grows RIGHT, y grows DOWN; up = y-1, down = y+1, left = x-1, right = x+1.\n")
	b.WriteString("One-way cells only permit the compass directions listed in their allowedDirections field.\n\n")

	b.WriteString("CAR\n")
	fmt.Fprintf(&b, "Position %v on %s. Battery %d/%d.\n", g.PlayerPos, cellPhrase(w, g.PlayerPos.point()), g.Battery, g.MaxBattery)
	movesLine := fmt.Sprintf("Moves this attempt: %d (total %d, resets %d)", g.CurrentMovesCount, g.TotalMoves, g.ResetCount)
	if size > 0 {
		cap := 2 * size * size
		movesLine += fmt.Sprintf("; the engine ends the attempt after %d moves, so %d remain", cap, cap-g.CurrentMovesCount)
	}
	b.WriteString(movesLine + ".\n")
	if g.Message != "" {
		fmt.Fprintf(&b, "Last message: %s\n", g.Message)
	}
	if ids := g.visitedParkIDs(); len(ids) > 0 {
		fmt.Fprintf(&b, "Collected park ids: %s.\n", strings.Join(ids, ", "))
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "FOG\n")
	fmt.Fprintf(&b, "Fog radius %d: only cells within %d step(s) of the car are visible. '?' means unexplored, not empty.\n", g.FogRadius, g.FogRadius)
	if size > 0 {
		total := size * size
		fmt.Fprintf(&b, "The map is %dx%d (%d cells). Explored so far: %d cells (%d%%), %d never seen.\n",
			size, size, total, w.Len(), pct(w.Len(), total), total-w.Len())
	} else {
		fmt.Fprintf(&b, "The map below is everything the car has seen so far (%d known cells).\n", w.Len())
	}
	b.WriteString("Map knowledge survives a restart: only the driven trail is cleared.\n\n")

	b.WriteString("EXPLORED MAP\n")
	b.WriteString(w.Render(g.PlayerPos, visited))
	b.WriteString("\n\n")
	b.WriteString("Symbols: @ car, . road not driven yet, + road already driven, p unvisited park, P visited park,\n")
	b.WriteString("C supercharger, H home, ~ water, # building or map edge, ? unexplored.\n")
	if kinds := w.cellTypeList(); kinds != "" {
		fmt.Fprintf(&b, "Known cell kinds: %s.\n", kinds)
	}
	if ones := w.oneWays(); len(ones) > 0 {
		b.WriteString("\nKnown one-way cells (allowed compass directions):\n")
		limit := len(ones)
		if limit > 24 {
			limit = 24
		}
		for _, c := range ones[:limit] {
			fmt.Fprintf(&b, "  (%d,%d) %s: %s\n", c.X, c.Y, c.Type, strings.Join(c.AllowedDirections, ","))
		}
		if len(ones) > limit {
			fmt.Fprintf(&b, "  ... %d more known one-way cells\n", len(ones)-limit)
		}
	}
	b.WriteString("\n")

	here := w.Distances(g.PlayerPos.point())
	b.WriteString("KNOWN DISTANCES FROM THE CAR (over explored road, one-way rules respected)\n")
	fmt.Fprintf(&b, "  %s\n", targetPhrase("nearest known unvisited park", nearestPark(here, w, visited)))
	fmt.Fprintf(&b, "  %s\n", targetPhrase("nearest charger", nearestCharger(here, w)))
	fmt.Fprintf(&b, "  %s\n", targetPhrase("nearest unexplored edge", nearestFrontier(here, w, size)))
	knownParks := 0
	for p, c := range w.cells {
		if _, reachable := here[p]; reachable && c.isPark() && c.ID != "" && !c.Visited && !visited[c.ID] {
			knownParks++
		}
	}
	unfound := g.remainingParks() - knownParks
	if unfound < 0 {
		unfound = 0
	}
	fmt.Fprintf(&b, "  known unvisited parks: %d; parks not yet found: %d.\n", knownParks, unfound)
	if ch := nearestCharger(here, w); ch.OK {
		fmt.Fprintf(&b, "  battery budget: %d/%d now; a direct return to the nearest charger costs %d, leaving %d spare steps.\n",
			g.Battery, g.MaxBattery, ch.Dist, g.Battery-ch.Dist)
	} else {
		b.WriteString("  no charger known yet; every step away from the start is riskier.\n")
	}
	b.WriteString("\n")

	if len(recent) > 0 {
		b.WriteString("RECENT MOVES (oldest first)\n")
		for _, r := range recent {
			b.WriteString("  " + r + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("DESTINATIONS (seen cells only; pick the coordinate to drive to next)\n")
	if len(dests) == 0 {
		b.WriteString("  none — no reachable seen cell; the car is boxed in.\n")
		return b.String()
	}
	for _, d := range dests {
		fmt.Fprintf(&b, "  %s\n", destinationCriteria(d))
	}
	return b.String()
}

// mustCell returns a known cell; callers only pass points from the world.
func (w *World) mustCell(p point) Cell {
	c, _ := w.Cell(p)
	return c
}

// pct is part/whole as a rounded percentage, for the coverage line.
func pct(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return (part*100 + whole/2) / whole
}

// cellPhrase describes the cell under a position, falling back to "unknown"
// when the window has not seen it.
func cellPhrase(w *World, p point) string {
	if c, ok := w.Cell(p); ok {
		return describeCell(c)
	}
	return "unknown tile"
}

// sectorOf names the compass sector a frontier cell lies in, using the
// dominant axis. It exists so exploration can offer one target per direction.
func sectorOf(from, to point) string {
	dx, dy := to.X-from.X, to.Y-from.Y
	if abs(dx) >= abs(dy) {
		if dx >= 0 {
			return "E"
		}
		return "W"
	}
	if dy >= 0 {
		return "S"
	}
	return "N"
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
