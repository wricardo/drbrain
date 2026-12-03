package engine

import "testing"

func vehicleAccessWorld(t *testing.T) *World {
	t.Helper()
	w := tinyWorld(t)
	w.tiers = []TierConfig{{ID: "access"}}
	w.unlocked = map[Mechanic]bool{MechVehicleAccess: true, MechCalendar: true}
	w.calendarCfg = &CalendarConfig{
		DayTicks:      100,
		DemandCurve:   [][2]float64{{0, 1}, {0.5, 3}, {1, 1}},
		PeakThreshold: 2,
	}
	w.City.Districts = map[string]District{
		"downtown": {Name: "downtown", Rects: [][4]int{{3, 2, 4, 4}}},
		"harbour":  {Name: "harbour", Rects: [][4]int{{4, 3, 5, 5}}},
	}
	w.Cars[0].Pos = Position{2, 3}
	return w
}

func TestVehicleAccessMovementRules(t *testing.T) {
	cases := []struct {
		name       string
		terrain    CellType
		laneAccess bool
		restricted []string
		bans       []string
		tick       int64
		locked     bool
		want       RejectReason
	}{
		{name: "ordinary road", terrain: RoadTile},
		{name: "lane denied", terrain: LaneTile, want: RejectRestricted},
		{name: "lane allowed", terrain: LaneTile, laneAccess: true},
		{name: "lane rule locked", terrain: LaneTile, locked: true},
		{name: "ground denied", terrain: GroundTile, restricted: []string{"ground"}, want: RejectRestricted},
		{name: "other terrain allowed", terrain: RoadTile, restricted: []string{"ground"}},
		{name: "terrain rule locked", terrain: GroundTile, restricted: []string{"ground"}, locked: true},
		{name: "lane access does not override ban", terrain: LaneTile, laneAccess: true, restricted: []string{"lane"}, want: RejectRestricted},
		{name: "off peak allowed", terrain: RoadTile, bans: []string{"downtown"}},
		{name: "peak denied", terrain: RoadTile, bans: []string{"downtown"}, tick: 50, want: RejectRestricted},
		{name: "peak threshold inclusive", terrain: RoadTile, bans: []string{"downtown"}, tick: 25, want: RejectRestricted},
		{name: "before peak allowed", terrain: RoadTile, bans: []string{"downtown"}, tick: 24},
		{name: "after peak allowed", terrain: RoadTile, bans: []string{"downtown"}, tick: 76},
		{name: "other district allowed", terrain: RoadTile, bans: []string{"harbour"}, tick: 50},
		{name: "peak rule locked", terrain: RoadTile, bans: []string{"downtown"}, tick: 50, locked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := vehicleAccessWorld(t)
			w.Tick = tc.tick
			w.unlocked[MechVehicleAccess] = !tc.locked
			car := w.Cars[0]
			car.Class.LaneAccess = tc.laneAccess
			car.Class.RestrictedTerrain = tc.restricted
			car.Class.PeakBannedDistricts = tc.bans
			start, destination := car.Pos, (Position{3, 3})
			w.City.Grid[destination.Y][destination.X] = tc.terrain
			battery := car.Battery
			if err := w.QueueMove(car.ID, East); err != nil {
				t.Fatal(err)
			}
			moved := w.stepCar(car)
			if car.LastReject != tc.want {
				t.Fatalf("reject = %q, want %q", car.LastReject, tc.want)
			}
			if tc.want != RejectNone {
				if moved || car.Pos != start || car.Battery != battery {
					t.Fatalf("rejection moved or charged car: moved=%v position=%v battery=%d", moved, car.Pos, car.Battery)
				}
			} else if !moved || car.Pos != destination || car.Battery != battery-w.City.WalkCost(destination, car.Class) {
				t.Fatalf("permitted step failed: moved=%v position=%v battery=%d", moved, car.Pos, car.Battery)
			}
			if len(car.PendingMoves()) != 0 {
				t.Fatal("attempted step was not consumed")
			}
		})
	}
}

func TestVehicleAccessClosureExemption(t *testing.T) {
	cases := []struct {
		name    string
		ignores bool
		locked  bool
		terrain CellType
		want    RejectReason
	}{
		{name: "ordinary car stopped", terrain: RoadTile, want: RejectClosed},
		{name: "exempt car passes", ignores: true, terrain: RoadTile},
		{name: "exemption locked", ignores: true, locked: true, terrain: RoadTile, want: RejectClosed},
		{name: "exemption not terrain access", ignores: true, terrain: WaterTile, want: RejectBlocked},
		{name: "exemption not lane access", ignores: true, terrain: LaneTile, want: RejectRestricted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := vehicleAccessWorld(t)
			w.unlocked[MechVehicleAccess] = !tc.locked
			car := w.Cars[0]
			car.Class.IgnoresClosures = tc.ignores
			destination := Position{3, 3}
			w.City.Grid[destination.Y][destination.X] = tc.terrain
			w.closures = []Closure{{ID: "works", Tiles: []Position{destination}, StartTick: 0, EndTick: 100}}
			if err := w.QueueMove(car.ID, East); err != nil {
				t.Fatal(err)
			}
			moved := w.stepCar(car)
			if car.LastReject != tc.want || moved != (tc.want == RejectNone) {
				t.Fatalf("moved=%v reject=%q, want reject=%q", moved, car.LastReject, tc.want)
			}
		})
	}
}

func TestVehicleAccessPeakDistrictBoundariesAndEscape(t *testing.T) {
	w := vehicleAccessWorld(t)
	w.Tick = 50
	car := w.Cars[0]
	car.Class.PeakBannedDistricts = []string{"downtown"}
	for _, p := range []Position{{3, 2}, {4, 4}, {4, 3}} {
		if !w.vehicleAccessRestricted(car, p, RoadTile) {
			t.Errorf("district boundary/overlap %v permitted during peak", p)
		}
	}
	for _, p := range []Position{{2, 2}, {5, 4}, {3, 1}, {4, 5}} {
		if w.vehicleAccessRestricted(car, p, RoadTile) {
			t.Errorf("outside district %v restricted", p)
		}
	}
	car.Pos = Position{3, 3}
	w.City.Grid[3][3] = GroundTile
	car.Class.RestrictedTerrain = []string{"ground"}
	w.closures = []Closure{{ID: "works", Tiles: []Position{car.Pos}, StartTick: 0, EndTick: 100}}
	if err := w.QueueMove(car.ID, West); err != nil {
		t.Fatal(err)
	}
	if !w.stepCar(car) || car.Pos != (Position{2, 3}) {
		t.Fatalf("car could not leave restricted/closed peak district: %v, %q", car.Pos, car.LastReject)
	}
	w.unlocked[MechCalendar] = false
	if w.vehicleAccessRestricted(car, Position{3, 3}, RoadTile) {
		t.Fatal("locked calendar activated peak ban")
	}
}

func TestVehicleAccessBlockReasons(t *testing.T) {
	w := vehicleAccessWorld(t)
	car := w.Cars[0]
	p := Position{3, 3}
	w.City.Grid[p.Y][p.X] = LaneTile
	if got := w.blockReasonForCar(p, LaneTile, car); got != "lane requires lane_access" {
		t.Fatalf("lane reason = %q", got)
	}
	car.Class.LaneAccess = true
	car.Class.RestrictedTerrain = []string{"lane"}
	if got := w.blockReasonForCar(p, LaneTile, car); got != "terrain restricted for this class" {
		t.Fatalf("terrain reason = %q", got)
	}
	car.Class.RestrictedTerrain = nil
	car.Class.PeakBannedDistricts = []string{"downtown"}
	w.Tick = 50
	if got := w.blockReasonForCar(p, LaneTile, car); got != "district banned during peak" {
		t.Fatalf("peak reason = %q", got)
	}
	w.closures = []Closure{{ID: "works", Tiles: []Position{p}, StartTick: 0, EndTick: 100}}
	if got := w.blockReasonForCar(p, LaneTile, car); got != "closed for works" {
		t.Fatalf("closure reason = %q", got)
	}
	car.Class.IgnoresClosures = true
	if got := w.blockReasonForCar(p, LaneTile, car); got != "district banned during peak" {
		t.Fatalf("closure exemption reason = %q", got)
	}
	w.City.Hidden[p.Y][p.X] = true
	if got := w.blockReasonForCar(p, LaneTile, car); got != "unexplored" {
		t.Fatalf("hidden tile leaked access rule: %q", got)
	}
	w.City.Hidden[p.Y][p.X] = false
	w.closures = nil
	if got := w.blockReasonForCar(p, LaneTile, nil); got != "unreachable" {
		t.Fatalf("class-agnostic reason = %q", got)
	}
}

func TestVehicleAccessDeadlineDistanceRemainsClassAgnostic(t *testing.T) {
	w := vehicleAccessWorld(t)
	w.Tick = 50
	w.ordersCfg.MinRouteTicks = 1
	w.ordersCfg.MinDeadlineTicks = 1
	car := w.Cars[0]
	goal := Position{4, 3}
	w.City.Grid[3][3] = LaneTile
	before := w.routeDistance(car.Pos, goal)
	estimate := w.estimateFrom(car.Pos, car.Pos, goal, 0, 0)
	car.Class.RestrictedTerrain = []string{"road", "lane"}
	car.Class.PeakBannedDistricts = []string{"downtown"}
	car.Class.IgnoresClosures = true
	if got := w.routeDistance(car.Pos, goal); got != before || got != 2 {
		t.Fatalf("access/peak changed customer route: got %d, before %d", got, before)
	}
	if got := w.estimateFrom(car.Pos, car.Pos, goal, 0, 0); got != estimate {
		t.Fatalf("access/peak changed deadline estimate: got %d, before %d", got, estimate)
	}
}

func TestVehicleAccessGate(t *testing.T) {
	w := tinyWorld(t)
	grant(w, MechVehicleAccess)
	if !w.Unlocked(MechVehicleAccess) {
		t.Fatal("fixture did not unlock vehicle access")
	}
	class := w.carClasses["scooter"]
	class.LaneAccess = true
	w.carClasses["scooter"] = class
	car := w.Cars[0]
	if !w.vehicleAccessRestricted(car, Position{3, 3}, LaneTile) {
		t.Fatal("lane access rule did not apply to other classes")
	}
	car.Class.LaneAccess = true
	if w.vehicleAccessRestricted(car, Position{3, 3}, LaneTile) {
		t.Fatal("lane_access class denied")
	}
	w.unlocked = map[Mechanic]bool{}
	if w.vehicleAccessRestricted(car, Position{3, 3}, LaneTile) ||
		w.vehicleAccessRestricted(w.Cars[0], Position{3, 3}, LaneTile) {
		t.Fatal("locked vehicle access still restricted movement")
	}
}
