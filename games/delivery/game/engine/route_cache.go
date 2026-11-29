package engine

import (
	"slices"
)

// A memo belongs to one tick and topology. Its backing grids are retained across
// ticks, but results are not: peak bans and closure windows depend on the clock.
// It is derived session-local scratch space, never part of a save or City clone.
type routeMemo struct {
	city         *City
	tick         int64
	cityVersion  uint64
	worldVersion uint64
	closureStamp uint64
	tier         int
	bySource     map[routeKey]*routeTable
	tables       []*routeTable
	used         int
	profiles     []routeProfile
	profileCount int
	queue        []int32
	ground       []bool
	charging     []Position
	hasLanes     bool
	hasClosures  bool
	hasStorm     bool
}

type routeKey struct {
	from    Position
	profile int
}

type routeProfile struct {
	class   CarClassConfig
	allowed []bool
}

type routeTable struct {
	width, height int
	distance      []int32
	parent        []int32
	ground        []int32
	charging      []Position
}

func (r *routeTable) index(p Position) (int, bool) {
	if p.X < 0 || p.X >= r.width || p.Y < 0 || p.Y >= r.height {
		return 0, false
	}
	return p.Y*r.width + p.X, true
}

func (r *routeTable) steps(p Position) int {
	if i, ok := r.index(p); ok {
		return int(r.distance[i])
	}
	return -1
}

func (w *World) invalidateRoutes() { w.topoVersion++ }

// Tests and tooling can replace the derived closure slice between commands in
// one tick. Include its active footprint as well as the explicit version so
// these callers obey the same cache contract as stepDisruptions.
func (w *World) routeClosureStamp() uint64 {
	var stamp uint64 = 14695981039346656037
	for _, closure := range w.closures {
		if !closure.ActiveAt(w.Tick) {
			continue
		}
		for _, p := range closure.Tiles {
			stamp = (stamp ^ uint64(p.X)) * 1099511628211
			stamp = (stamp ^ uint64(p.Y)) * 1099511628211
		}
	}
	return stamp
}

func (w *World) prepareRoutes() *routeMemo {
	w.ensureDisruptions()
	m := &w.routeCache
	stamp := w.routeClosureStamp()
	if m.city == w.City && m.tick == w.Tick && m.cityVersion == w.City.topoVersion &&
		m.worldVersion == w.topoVersion && m.closureStamp == stamp && m.tier == w.Tier() {
		return m
	}
	m.city, m.tick = w.City, w.Tick
	m.cityVersion, m.worldVersion = w.City.topoVersion, w.topoVersion
	m.closureStamp, m.tier = stamp, w.Tier()
	if m.bySource == nil {
		m.bySource = make(map[routeKey]*routeTable)
	} else {
		clear(m.bySource)
	}
	m.used, m.profileCount = 0, 1
	n := w.City.Width * w.City.Height
	if cap(m.queue) < n {
		m.queue = make([]int32, n)
		m.ground = make([]bool, n)
	} else {
		m.queue, m.ground = m.queue[:n], m.ground[:n]
	}
	if len(m.profiles) == 0 {
		m.profiles = append(m.profiles, routeProfile{})
	}
	base := &m.profiles[0]
	base.class = CarClassConfig{}
	base.allowed = resizeRouteMask(base.allowed, n)
	m.charging = m.charging[:0]
	m.hasLanes = false
	m.hasClosures, m.hasStorm = false, false
	for _, disruption := range w.disruptions {
		if disruption.Kind == DisruptionStorm && disruption.ActiveAt(w.Tick) {
			m.hasStorm = true
			break
		}
	}
	for y, row := range w.City.Grid {
		for x, terrain := range row {
			i := y*w.City.Width + x
			p := Position{x, y}
			closed := w.ClosedAt(p)
			base.allowed[i] = !w.City.Hidden[y][x] && terrain.Passable() && !closed
			m.hasClosures = m.hasClosures || closed
			m.ground[i] = terrain == GroundTile
			m.hasLanes = m.hasLanes || terrain == LaneTile
			if terrain.Charges() && !w.ChargingOutageAt(p) {
				m.charging = append(m.charging, p)
			}
		}
	}
	return m
}

func resizeRouteMask(mask []bool, n int) []bool {
	if cap(mask) < n {
		return make([]bool, n)
	}
	return mask[:n]
}

func (w *World) routeProfile(m *routeMemo, class *CarClassConfig) int {
	if class == nil || !w.Unlocked(MechVehicleAccess) ||
		((!m.hasLanes || class.LaneAccess) && len(class.RestrictedTerrain) == 0 &&
			(!class.IgnoresClosures || !m.hasClosures) && (len(class.PeakBannedDistricts) == 0 || !w.IsPeak())) {
		return 0
	}
	for i := 1; i < m.profileCount; i++ {
		other := &m.profiles[i].class
		if other.LaneAccess == class.LaneAccess && other.IgnoresClosures == class.IgnoresClosures &&
			slices.Equal(other.RestrictedTerrain, class.RestrictedTerrain) && slices.Equal(other.PeakBannedDistricts, class.PeakBannedDistricts) {
			return i
		}
	}
	i := m.profileCount
	m.profileCount++
	if i == len(m.profiles) {
		m.profiles = append(m.profiles, routeProfile{})
	}
	profile := &m.profiles[i]
	profile.class = *class
	profile.allowed = resizeRouteMask(profile.allowed, len(m.ground))
	probe := Car{Class: *class}
	ignoreClosures := w.carIgnoresClosures(&probe)
	for y, row := range w.City.Grid {
		for x, terrain := range row {
			p := Position{x, y}
			profile.allowed[y*w.City.Width+x] = w.City.Walkable(p) &&
				(ignoreClosures || !w.ClosedAt(p)) && !w.vehicleAccessRestricted(&probe, p, terrain)
		}
	}
	return i
}

func (w *World) cachedRoutes(from Position, class *CarClassConfig) *routeTable {
	m := w.prepareRoutes()
	key := routeKey{from: from, profile: w.routeProfile(m, class)}
	if table := m.bySource[key]; table != nil {
		return table
	}
	var table *routeTable
	if m.used == len(m.tables) {
		table = &routeTable{}
		m.tables = append(m.tables, table)
	} else {
		table = m.tables[m.used]
	}
	m.used++
	table.width, table.height = w.City.Width, w.City.Height
	table.charging = m.charging
	n := len(m.ground)
	if cap(table.distance) < n {
		storage := make([]int32, 3*n)
		table.distance, table.parent, table.ground = storage[:n:n], storage[n:2*n:2*n], storage[2*n:3*n:3*n]
	} else {
		table.distance, table.parent, table.ground = table.distance[:n], table.parent[:n], table.ground[:n]
	}
	floodRoutes(w.City, from, m.profiles[key.profile].allowed, m.ground, table, m.queue)
	m.bySource[key] = table
	return table
}

// Flat row-major indices avoid position hashing at every edge. Parent order is
// still North, South, East, West, preserving the planner's shortest-path ties.
func floodRoutes(city *City, from Position, allowed, ground []bool, table *routeTable, queue []int32) {
	for i := range table.distance {
		table.distance[i] = -1
	}
	if !city.Walkable(from) {
		return
	}
	start := from.Y*city.Width + from.X
	table.distance[start] = 0
	if table.parent != nil {
		table.parent[start], table.ground[start] = int32(start), 0
	}
	queue[0] = int32(start)
	tail := 1
	width := city.Width
	for head := 0; head < tail; head++ {
		at := int(queue[head])
		x, y := at%width, at/width
		neighbors := [4]int{at - width, at + width, at + 1, at - 1}
		valid := [4]bool{y > 0, y+1 < city.Height, x+1 < width, x > 0}
		for d, next := range neighbors {
			if !valid[d] || table.distance[next] >= 0 || !allowed[next] {
				continue
			}
			table.distance[next] = table.distance[at] + 1
			if table.parent != nil {
				table.parent[next] = int32(at)
				table.ground[next] = table.ground[at]
				if ground[next] {
					table.ground[next]++
				}
			}
			queue[tail] = int32(next)
			tail++
		}
	}
}

func (w *World) cachedRouteDistance(from, to Position) int {
	if from == to {
		return 0
	}
	m := w.prepareRoutes()
	if table := m.bySource[routeKey{from: from}]; table != nil {
		return table.steps(to)
	}
	// Open streets are undirected. Reusing a kitchen's flood for every car's
	// pickup quote avoids one flood per car when a client prices candidate cars.
	// A closed endpoint breaks that symmetry because only EXIT is permitted.
	if table := m.bySource[routeKey{from: to}]; table != nil {
		if a, ok := table.index(from); ok && m.profiles[0].allowed[a] {
			if b, ok := table.index(to); ok && m.profiles[0].allowed[b] {
				return table.steps(from)
			}
		}
	}
	return w.cachedRoutes(from, nil).steps(to)
}

func (w *World) cachedNearestChargers(start Position, limit int) []Position {
	return w.City.nearestChargingTiles(w.cachedRoutes(start, nil), limit)
}

func (c *City) nearestChargingTiles(table *routeTable, limit int) []Position {
	out := make([]Position, 0, len(table.charging))
	for _, p := range table.charging {
		if table.steps(p) >= 0 {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Position) int {
		if delta := table.steps(a) - table.steps(b); delta != 0 {
			return delta
		}
		if delta := a.Y - b.Y; delta != 0 {
			return delta
		}
		return a.X - b.X
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// InvalidateRoutesForTest drops the derived route memo, as a topology change
// does. It exists for callers outside the package that mutate the grid through
// GrowGridForTest.
func (w *World) InvalidateRoutesForTest() { w.invalidateRoutes() }
