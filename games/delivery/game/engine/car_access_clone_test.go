package engine

import "testing"

func TestCarRestrictionsDoNotAliasCatalogOrSnapshot(t *testing.T) {
	classes := map[string]CarClassConfig{"bike": {
		Capacity: 8, MaxBattery: 30, StepCost: 1,
		RestrictedTerrain: []string{"ground"}, PeakBannedDistricts: []string{"downtown"},
	}}
	car, err := NewCar("bike1", "Bike", "bike", Position{}, classes)
	if err != nil {
		t.Fatal(err)
	}
	classes["bike"].RestrictedTerrain[0] = "water"
	classes["bike"].PeakBannedDistricts[0] = "harbour"
	snapshot := car.Clone()
	snapshot.Class.RestrictedTerrain[0] = "lane"
	snapshot.Class.PeakBannedDistricts[0] = "hills"
	if car.Class.RestrictedTerrain[0] != "ground" || car.Class.PeakBannedDistricts[0] != "downtown" {
		t.Fatalf("live car access mutated through catalog/snapshot: %+v", car.Class)
	}
}
