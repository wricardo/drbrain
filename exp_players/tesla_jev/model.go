package main

import (
	"fmt"
	"sort"
	"strings"
)

// Snapshot types: the subset of the tesla session the player reasons about.
// Field names match the GraphQL selection in graphql.go.

// Cell is one tile as GraphQL returns it. In fog sessions only the cells in
// the nearby window are visible, but every tile carries its absolute x/y.
type Cell struct {
	X                 int      `json:"x"`
	Y                 int      `json:"y"`
	Type              string   `json:"type"`
	Visited           bool     `json:"visited"`
	ID                string   `json:"id"`
	AllowedDirections []string `json:"allowedDirections"`
}

// Position is the car's tile. x = column (RIGHT = x+1), y = row (DOWN = y+1).
type Position struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func (p Position) String() string { return fmt.Sprintf("(%d,%d)", p.X, p.Y) }

func (p Position) point() point { return point{X: p.X, Y: p.Y} }

// VisitedPark is one collected park. The engine only lists parks that were
// actually visited, so every entry has Visited true; the unvisited ids stay
// hidden in fog runs.
type VisitedPark struct {
	ID      string `json:"id"`
	Visited bool   `json:"visited"`
}

// GameState mirrors Tesla_GameState, minus the grid: this player only plays
// fog sessions, where the full grid is withheld and only nearbyGrid is public.
type GameState struct {
	PlayerPos         Position      `json:"playerPos"`
	Battery           int           `json:"battery"`
	MaxBattery        int           `json:"maxBattery"`
	Score             int           `json:"score"`
	TotalParks        int           `json:"totalParks"`
	VisitedParks      []VisitedPark `json:"visitedParks"`
	Message           string        `json:"message"`
	GameOver          bool          `json:"gameOver"`
	Victory           bool          `json:"victory"`
	MapName           string        `json:"mapName"`
	TotalMoves        int           `json:"totalMoves"`
	ResetCount        int           `json:"resetCount"`
	CurrentMovesCount int           `json:"currentMovesCount"`
	BatteryRisk       string        `json:"batteryRisk"`
	FogEnabled        bool          `json:"fogEnabled"`
	FogRadius         int           `json:"fogRadius"`
	MoveDelayMs       int           `json:"moveDelayMs"`
	NearbyGrid        [][]Cell      `json:"nearbyGrid"`
}

// GameMap is the public map metadata. In fog sessions layout is withheld, but
// the grid size is public and tells the player how much map exists in total.
type GameMap struct {
	GridSize int `json:"gridSize"`
}

// Session is one play-through: metadata plus the current state.
type Session struct {
	ID          string     `json:"id"`
	DisplayName string     `json:"displayName"`
	MapName     string     `json:"mapName"`
	GameState   *GameState `json:"gameState"`
	GameMap     *GameMap   `json:"gameMap"`
}

// MoveResult is one accepted or rejected step.
type MoveResult struct {
	Success   bool       `json:"success"`
	Message   string     `json:"message"`
	GameState *GameState `json:"gameState"`
}

// remainingParks is how many parks are still uncollected. Unvisited park ids
// are never disclosed in fog runs, so only the count is known.
func (g *GameState) remainingParks() int {
	n := g.TotalParks - g.Score
	if n < 0 {
		return 0
	}
	return n
}

// visitedParkIDs returns the collected park ids, sorted.
func (g *GameState) visitedParkIDs() []string {
	ids := make([]string, 0, len(g.VisitedParks))
	for _, p := range g.VisitedParks {
		if p.Visited {
			ids = append(ids, p.ID)
		}
	}
	sort.Strings(ids)
	return ids
}

// visitedParkSet is the lookup form used by the map and state builders.
func (g *GameState) visitedParkSet() map[string]bool {
	set := make(map[string]bool, len(g.VisitedParks))
	for _, p := range g.VisitedParks {
		set[p.ID] = p.Visited
	}
	return set
}

// isPark reports whether a cell is a park, independently of the map glyphs.
func (c Cell) isPark() bool { return c.Type == "park" }

// isCharger reports whether entering the cell refills the battery.
func (c Cell) isCharger() bool { return c.Type == "home" || c.Type == "supercharger" }

// passable reports whether the car may enter the cell at all. Water and
// buildings (including off-map boundary cells) end the run on contact, so they
// are never candidates.
func (c Cell) passable() bool { return c.Type != "water" && c.Type != "building" }

// symbol is the one-character map glyph the state text prints for a cell.
func (c Cell) symbol(player bool, visited map[string]bool) byte {
	if player {
		return '@'
	}
	switch c.Type {
	case "park":
		if c.Visited || (c.ID != "" && visited[c.ID]) {
			return 'P'
		}
		return 'p'
	case "supercharger":
		return 'C'
	case "home":
		return 'H'
	case "water":
		return '~'
	case "building":
		return '#'
	case "road":
		if c.Visited {
			return '+'
		}
		return '.'
	}
	return 'o'
}

// describeCell is the human phrase used in the move options and state text.
func describeCell(c Cell) string {
	s := c.Type
	if c.isPark() && c.ID != "" {
		s += " " + c.ID
	}
	return s
}

// cellTypeList renders the known non-road types on the map, so a reader can
// see what the glyphs stand for without re-reading the grid.
func (w *World) cellTypeList() string {
	seen := map[string]bool{}
	var kinds []string
	for _, c := range w.cells {
		if c.Type == "road" || seen[c.Type] {
			continue
		}
		seen[c.Type] = true
		kinds = append(kinds, c.Type)
	}
	sort.Strings(kinds)
	return strings.Join(kinds, ", ")
}
