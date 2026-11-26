package delivery

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/session"
)

// BackfillHistory uses the same DELIVERY_* city resolution as the running game.
// Legacy unfinished saves did not embed configs, so reconstructing their score
// necessarily uses the city's current config, just like loading those sessions.
func BackfillHistory(ctx context.Context, pool *pgxpool.Pool, opts session.BackfillOptions) (int, error) {
	if opts.Catalog == nil {
		env, err := loadEnv()
		if err != nil {
			return 0, fmt.Errorf("DELIVERY_ environment: %w", err)
		}
		setup, err := resolveCities(env)
		if err != nil {
			return 0, err
		}
		catalog, err := cityconfig.Open(cityconfig.Options{
			BuiltinDir: setup.BuiltinDir, DefaultCityID: setup.DefaultID,
			Pool: pool, MaxUserCities: env.MaxUserCities,
		})
		if err != nil {
			return 0, err
		}
		opts.Catalog = catalog
	}
	return session.BackfillHistory(ctx, pool, opts)
}
