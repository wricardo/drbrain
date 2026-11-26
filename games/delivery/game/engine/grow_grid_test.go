package engine

import "testing"

// rectCity builds a deliberately non-square 7x5 city (width 7, height 5).
func rectCity(t *testing.T) *City {
	t.Helper()
	cfg := completeConfig(&CityConfig{
		Name:  "rect",
		Width: 7, Height: 5,
		Layout: []string{
			"WWWWWWW", "WDRRRRW", "WRRRRRW", "WRRRRRW", "WWWWWWW",
		},
		Legend: map[string]string{"W": "water", "R": "road", "D": "depot"},
		Depots: []DepotConfig{{ID: "d", Pos: Position{1, 1}}},
	})
	city, err := NewCity(cfg)
	if err != nil {
		t.Fatalf("NewCity: %v", err)
	}
	return city
}

func TestNonSquareCityDimensions(t *testing.T) {
	city := rectCity(t)
	if city.Width != 7 || city.Height != 5 {
		t.Fatalf("size = %dx%d, want 7x5", city.Width, city.Height)
	}
	if !city.InBounds(Position{6, 4}) {
		t.Error("(6,4) should be in bounds")
	}
	for _, p := range []Position{{7, 0}, {0, 5}, {-1, 0}, {0, -1}} {
		if city.InBounds(p) {
			t.Errorf("%v should be out of bounds", p)
		}
	}
	rows := city.RenderRows(nil)
	if len(rows) != 5 {
		t.Fatalf("rendered %d rows, want 5", len(rows))
	}
	for i, r := range rows {
		if len([]rune(r)) != 7 {
			t.Errorf("row %d has %d columns, want 7", i, len([]rune(r)))
		}
	}
}

func TestGrowGridAddsHiddenBuildingsAndKeepsExistingTiles(t *testing.T) {
	city := rectCity(t)
	before, _ := city.At(Position{3, 2})
	if err := city.growGrid(10, 8); err != nil {
		t.Fatalf("growGrid: %v", err)
	}
	if city.Width != 10 || city.Height != 8 {
		t.Fatalf("size = %dx%d, want 10x8", city.Width, city.Height)
	}
	if got, _ := city.At(Position{3, 2}); got != before {
		t.Errorf("existing tile changed: %v -> %v", before, got)
	}
	for _, p := range []Position{{9, 0}, {9, 7}, {0, 7}, {7, 5}} {
		if got, _ := city.At(p); got != BuildingTile {
			t.Errorf("new tile %v = %v, want building", p, got)
		}
		if !city.IsHidden(p) {
			t.Errorf("new tile %v should be hidden", p)
		}
	}
	for y, row := range city.Grid {
		if len(row) != 10 || len(city.Hidden[y]) != 10 {
			t.Fatalf("row %d widths grid=%d hidden=%d, want 10", y, len(row), len(city.Hidden[y]))
		}
	}
	if len(city.Grid) != 8 || len(city.Hidden) != 8 {
		t.Fatalf("heights grid=%d hidden=%d, want 8", len(city.Grid), len(city.Hidden))
	}
}

func TestGrowGridZeroKeepsAxisAndRejectsShrinkAndOversize(t *testing.T) {
	city := rectCity(t)
	if err := city.growGrid(0, 9); err != nil {
		t.Fatalf("height-only growth: %v", err)
	}
	if city.Width != 7 || city.Height != 9 {
		t.Fatalf("size = %dx%d, want 7x9", city.Width, city.Height)
	}
	if err := city.growGrid(6, 9); err == nil {
		t.Error("shrinking width was accepted")
	}
	if err := city.growGrid(7, 8); err == nil {
		t.Error("shrinking height was accepted")
	}
	if err := city.growGrid(MaxDimension+1, 9); err != nil {
		t.Fatalf("trusted runtime growth retained the authored size limit: %v", err)
	}
	if err := city.growGrid(int(^uint(0)>>1), 9); err == nil {
		t.Error("overflowing growth was accepted")
	}
	if city.Width != MaxDimension+1 || city.Height != 9 {
		t.Errorf("rejected growth changed the grid to %dx%d", city.Width, city.Height)
	}
}

func TestApplyGrowGridEffect(t *testing.T) {
	city := rectCity(t)
	if err := city.applyEffect(TierEffect{Type: EffectGrowGrid, Width: 9, Height: 6}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if city.Width != 9 || city.Height != 6 {
		t.Fatalf("size = %dx%d, want 9x6", city.Width, city.Height)
	}
}
