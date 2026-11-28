package engine

import (
	"fmt"
	"reflect"
	"testing"
)

func TestPaidDepotsDoNotChangeProceduralRecipesOrRestore(t *testing.T) {
	for seed := uint64(1); seed <= 8; seed++ {
		for _, pos := range []Position{{5, 1}, {1, 5}, {5, 5}} {
			t.Run(fmt.Sprintf("seed%d_%d_%d", seed, pos.X, pos.Y), func(t *testing.T) {
				zero := proceduralTierZero()
				zero.Unlocks = append(zero.Unlocks, string(MechInfrastructure))
				cfg := tierCityConfig([]TierConfig{zero})
				cfg.Procedural = proceduralTestConfig()
				cfg.StartMoney = 1000000
				cfg.Infrastructure = &InfrastructureConfig{Enabled: true, Prices: InfrastructurePrices{Depot: 5}, Limits: InfrastructureLimits{HubLevels: 1}}
				newRun := func() *World {
					city, err := NewCity(cfg)
					if err != nil {
						t.Fatal(err)
					}
					w, err := NewWorldSeeded(city, cfg, seed)
					if err != nil {
						t.Fatal(err)
					}
					return w
				}
				paid, control := newRun(), newRun()
				if _, err := paid.Build(pos, BuildDepot); err != nil {
					t.Fatal(err)
				}
				for _, w := range []*World{paid, control} {
					w.Tick = 10
					if err := w.ApplyNextTierForTest(); err != nil {
						t.Fatal(err)
					}
				}
				if !reflect.DeepEqual(paid.tiers[2].Effects, control.tiers[2].Effects) {
					t.Fatal("paid depot changed the next seeded district recipe")
				}
				restored := newRun()
				if err := restored.ImportState(paid.ExportState()); err != nil {
					t.Fatal(err)
				}
				if paid.City.RenderASCII(nil) != restored.City.RenderASCII(nil) || !reflect.DeepEqual(paid.City.Depots, restored.City.Depots) || !reflect.DeepEqual(paid.tiers[2].Effects, restored.tiers[2].Effects) {
					t.Fatal("paid depot or procedural district changed after restore")
				}
			})
		}
	}
}
