package engine

import (
	"reflect"
	"testing"
)

func TestInfrastructureOptionsReportPricesLimitsAndPaidLevels(t *testing.T) {
	w, _ := infrastructureWorld(t)
	for _, build := range []Build{
		{Kind: BuildCharger, Pos: Position{3, 3}},
		{Kind: BuildRoad, Pos: Position{3, 2}},
		{Kind: BuildDepot, Pos: Position{4, 4}},
		{Kind: BuildChargingHub, Pos: Position{4, 4}},
		{Kind: BuildChargingHub, Pos: Position{1, 1}},
	} {
		if _, err := w.Build(build.Pos, build.Kind); err != nil {
			t.Fatal(err)
		}
	}
	w.pressureCfg.Curves.CostMultiplier = Curve{Base: 1.25, Min: 1.25, Max: 1.25}
	before := w.ExportState()
	options := w.InfrastructureOptions()
	if len(options) != 5 {
		t.Fatalf("option count=%d", len(options))
	}
	counts := []int{1, 1, 0, 1, 2}
	prices := []int{13, 25, 75, 125, 50}
	for i, option := range options {
		if !option.Enabled || !option.Unlocked || option.Count != counts[i] || option.Price != prices[i] {
			t.Fatalf("option%d=%+v", i, option)
		}
	}
	if options[0].BasePrice != 10 || options[0].Limited || options[0].LimitPerDepot {
		t.Fatalf("charger option=%+v", options[0])
	}
	if options[1].BasePrice != 20 || options[1].BaseDemolishPrice != 50 || options[1].DemolishPrice != 63 || options[1].Limited {
		t.Fatalf("road option=%+v", options[1])
	}
	hub := options[4]
	if !hub.Limited || !hub.LimitPerDepot || hub.Limit != 2 || len(hub.DepotLevels) != 2 {
		t.Fatalf("hub option=%+v", hub)
	}
	for _, level := range hub.DepotLevels {
		if level.Levels != 1 {
			t.Fatalf("hub level=%+v", level)
		}
	}
	options[4].DepotLevels[0].Levels = 100
	if w.InfrastructureOptions()[4].DepotLevels[0].Levels != 1 || !reflect.DeepEqual(before, w.ExportState()) {
		t.Fatal("catalogue aliases or changes gameplay state")
	}
}

func TestInfrastructureOptionsKeepLegacyChargersSeparateFromNetworkBuilds(t *testing.T) {
	w, _ := infrastructureWorld(t)
	w.infrastructureCfg.Enabled = false
	w.unlocked[MechInfrastructure] = false
	options := w.InfrastructureOptions()
	if !options[0].Enabled || !options[0].Unlocked {
		t.Fatalf("legacy chargers disabled: %+v", options[0])
	}
	for _, option := range options[1:] {
		if option.Enabled || option.Unlocked {
			t.Fatalf("migration enabled network build: %+v", option)
		}
	}
	w.infrastructureCfg = nil
	if options := w.InfrastructureOptions(); options != nil {
		t.Fatalf("absent config catalogue=%+v", options)
	}
}
