package session

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

// TestCityViewHidesFacilitiesInUnexploredDistricts pins the fog contract the
// snapshot advertises. Rows render '?' for unexplored tiles and the engine
// refuses to step onto one (RejectBlocked), so every entity the snapshot exposes
// must be on a tile the player has already revealed. A point inside the fog is a
// map leak: the client can plan a route it can never drive, and an agent reading
// the API learns the layout the fog is supposed to withhold.
//
// It walks the whole tier ladder, because districts arrive with tiers: a point
// can be legal at one tier and a leak at the next.
func TestCityViewHidesFacilitiesInUnexploredDistricts(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "maps", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no shipped maps found")
	}
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		t.Run(name, func(t *testing.T) {
			city, cfg, err := engine.CityFromFile(path)
			if err != nil {
				t.Fatalf("load %s: %v", name, err)
			}
			w, err := engine.NewWorldSeeded(city, cfg, 1)
			if err != nil {
				t.Fatal(err)
			}
			for tier := 0; ; tier++ {
				snap := BuildSnapshot(w)
				lists := map[string][]PointView{
					"kitchen":  snap.City.Kitchens,
					"customer": snap.City.Customers,
					"depot":    snap.City.Depots,
					"charger":  snap.City.Chargers,
				}
				for kind, points := range lists {
					for _, p := range points {
						if w.City.IsHidden(engine.Position{X: p.X, Y: p.Y}) {
							t.Fatalf("tier %d: %s %q at (%d,%d) is unexplored but listed in the city view", tier, kind, p.ID, p.X, p.Y)
						}
					}
				}
				if tier >= len(cfg.Tiers) {
					break
				}
				if err := w.ApplyNextTierForTest(); err != nil {
					t.Fatalf("tier %d: %v", tier, err)
				}
			}
		})
	}
}
