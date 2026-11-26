package engine

import (
	"fmt"
	"strings"
)

const (
	placedChargerPrefix = "ch_p"
)


// installCharger writes the charger tile and entity, the same two steps the
// add_charger growth effect performs.
func (w *World) installCharger(cfg ChargerConfig) (Charger, error) {
	charger, err := w.City.chargerFromConfig(cfg)
	if err != nil {
		return Charger{}, err
	}
	if err := w.City.SetTerrain(cfg.Pos, ChargerTile); err != nil {
		return Charger{}, fmt.Errorf("charger %q: %w", cfg.ID, err)
	}
	w.City.RevealTile(cfg.Pos)
	w.City.Chargers = append(w.City.Chargers, charger)
	return charger, nil
}

func (w *World) nextPlacedChargerID() (string, error) {
	for n := 1; ; n++ {
		id := fmt.Sprintf("%s%d", placedChargerPrefix, n)
		taken := false
		for _, ch := range w.City.Chargers {
			if ch.ID == id || strings.EqualFold(ch.ID, id) {
				taken = true
				break
			}
		}
		site, err := w.futureBuildSite(Position{-1, -1}, id)
		if err != nil {
			return "", err
		}
		if !taken && site == "" {
			return id, nil
		}
	}
}

// reachableFromDepot tests the post-build route without temporarily mutating
// terrain: the target will be passable, so an open reachable neighbour suffices.
func (w *World) reachableFromDepot(target Position) bool {
	if len(w.City.Depots) == 0 {
		return false
	}
	main := w.City.Depots[0].Pos
	routes := w.cachedRoutes(main, nil)
	if routes.steps(target) >= 0 {
		return true
	}
	for _, dir := range AllDirections {
		next, ok := target.Neighbour(dir)
		if ok && w.RouteWalkable(next) && routes.steps(next) >= 0 {
			return true
		}
	}
	return false
}
