package engine

import "testing"

// TestNearestKitchenNeverSourcesFromFog pins that order sourcing obeys the fog.
// An unrevealed kitchen is not yet in play: choosing it would leak its
// coordinates through order.kitchen, and no car could legally reach it, because
// Walkable rejects a hidden tile (the same rule that makes a fog step report
// RejectBlocked).
//
// Today Walkable carries the invariant, so this guards a refactor rather than a
// live bug: a route helper that starts consulting At instead of Walkable to save
// the hidden check would still route, and orders would point into the fog.
func TestNearestKitchenNeverSourcesFromFog(t *testing.T) {
	forEachShippedMap(t, func(t *testing.T, city *City, cfg *CityConfig) {
		w := newShippedWorld(t, city, cfg, 1)

		hidden, checked := 0, 0
		for _, k := range city.Kitchens {
			if !city.IsHidden(k.Pos) {
				continue
			}
			hidden++
			for _, item := range k.Menu {
				for _, from := range revealedSample(city, 120) {
					got, ok := w.nearestKitchenFor(from, item)
					if ok && city.IsHidden(got.Pos) {
						t.Fatalf("item %q from %v sourced from unexplored kitchen %q at %v", item, from, got.ID, got.Pos)
					}
					checked++
				}
			}
		}
		if hidden == 0 {
			return // the map starts fully revealed
		}
		if checked == 0 {
			t.Fatalf("%d hidden kitchen(s) exist but no revealed tile to source from; the test proves nothing", hidden)
		}
	})
}

// revealedSample returns up to max walkable tiles the player can actually stand
// on, spread evenly across the map so a fogged kitchen's nearest neighbourhood
// is covered without routing from all ~1600 tiles.
func revealedSample(city *City, max int) []Position {
	var all []Position
	for y := 0; y < city.Height; y++ {
		for x := 0; x < city.Width; x++ {
			if p := (Position{X: x, Y: y}); city.Walkable(p) {
				all = append(all, p)
			}
		}
	}
	if len(all) <= max {
		return all
	}
	step := len(all) / max
	out := make([]Position, 0, max)
	for i := 0; i < len(all); i += step {
		out = append(out, all[i])
		if len(out) == max {
			break
		}
	}
	return out
}
