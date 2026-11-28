package session

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	cityconfig "github.com/wricardo/drbrain/games/delivery/game/config"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

const (
	DefaultLeaderboardLimit = 20
	MaxLeaderboardLimit     = 100
)

// LeaderboardQuery selects one competition. SeedLabel matches a run whose
// seed label is exactly this text; nil compares all seeds. The old numeric form
// (seed_label empty, derived bigint equal) is matched too, so rows projected
// before labels existed stay reachable.
type LeaderboardQuery struct {
	CityID       string
	Mode         engine.Mode
	SeedLabel    *string
	FinishedOnly bool
	Limit        int
}

func (q LeaderboardQuery) Validate() error {
	if !cityconfig.ValidID(q.CityID) {
		return fmt.Errorf("cityId must match [a-z0-9_-]{1,64}")
	}
	if q.Mode != "" && !q.Mode.Valid() {
		return fmt.Errorf("unknown mode %q", q.Mode)
	}
	if q.Limit < 0 {
		return fmt.Errorf("limit must be at least 1")
	}
	return nil
}

// LeaderboardRow contains no private account identifiers. AccountName is only
// selected for a public profile, evaluated at read time so privacy changes apply.
type LeaderboardRow struct {
	Rank        int
	SessionID   string
	DisplayName string
	AccountName *string
	Seed        string
	Tier        int
	Score       int
	EndReason   string
	EndTick     *int64
	CreatedAt   time.Time
}

// Leaderboard reads the last successful save projection. Equal scores are
// ordered by creation time, then id, so repeated reads have deterministic ranks.
func (m *Manager) Leaderboard(ctx context.Context, q LeaderboardQuery) ([]LeaderboardRow, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	if q.Mode == "" {
		q.Mode = engine.ModeStandard
	}
	if q.Limit == 0 {
		q.Limit = DefaultLeaderboardLimit
	}
	q.Limit = min(q.Limit, MaxLeaderboardLimit)
	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	args := []any{q.CityID, string(q.Mode), q.FinishedOnly}
	var sql strings.Builder
	sql.WriteString(`SELECT s.id, s.display_name,
    CASE WHEN a.profile_public THEN a.display_name ELSE NULL END,
    s.seed, s.seed_label, s.tier, s.score, s.end_reason, s.end_tick, s.created_at
FROM delivery_sessions s
LEFT JOIN accounts a ON a.id = s.account_id
WHERE s.city_id = $1 AND s.mode = $2 AND (NOT $3 OR s.run_over)
  AND s.seed IS NOT NULL`)
	if q.SeedLabel != nil {
		// A row written before the label column existed matches by its derived
		// bigint, so an old board stays filterable by the number it always showed.
		derived := int64(engine.SeedFromLabel(*q.SeedLabel))
		args = append(args, *q.SeedLabel, derived)
		fmt.Fprintf(&sql, " AND (s.seed_label = $%d OR (s.seed_label = '' AND s.seed = $%d))",
			len(args)-1, len(args))
	}
	args = append(args, q.Limit)
	fmt.Fprintf(&sql, " ORDER BY s.score DESC, s.created_at ASC, s.id ASC LIMIT $%d", len(args))
	rows, err := m.history.pool.Query(ctx, sql.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("leaderboard: query: %w", err)
	}
	defer rows.Close()
	out := make([]LeaderboardRow, 0, q.Limit)
	for rows.Next() {
		var row LeaderboardRow
		var seed int64
		var label string
		if err := rows.Scan(&row.SessionID, &row.DisplayName, &row.AccountName, &seed, &label,
			&row.Tier, &row.Score, &row.EndReason, &row.EndTick, &row.CreatedAt); err != nil {
			return nil, fmt.Errorf("leaderboard: scan: %w", err)
		}
		row.Rank = len(out) + 1
		// A row projected before labels existed has none; its derived number is
		// the label that reproduces it.
		if label == "" {
			label = strconv.FormatUint(uint64(seed), 10)
		}
		row.Seed = label
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leaderboard: rows: %w", err)
	}
	return out, nil
}

func backfillRunScore(p persisted, catalog CityCatalog) (int, int, error) {
	if !p.SavedAt.IsZero() {
		return p.Score, p.Tier, nil
	}
	tier := 0
	if n := len(p.World.TierLog); n > 0 {
		tier = p.World.TierLog[n-1].Index
	}
	if p.World.RunOver {
		return p.World.FinalScore, tier, nil
	}
	if catalog == nil {
		return 0, 0, fmt.Errorf("legacy unfinished save requires a city catalog to reconstruct its score")
	}
	// Old payloads do not embed their city config. Match normal session load
	// compatibility exactly, including the legacy city_file/default fallback.
	mgr := Manager{catalog: catalog}
	_, cfg, err := mgr.cityForLoad(p)
	if err != nil {
		return 0, 0, err
	}
	city, err := engine.CityFromConfig(cfg)
	if err != nil {
		return 0, 0, err
	}
	world, err := engine.NewWorldRestore(city, cfg, p.World.Seed)
	if err != nil {
		return 0, 0, err
	}
	if err := world.ImportState(p.World); err != nil {
		return 0, 0, err
	}
	return world.Score(), world.Tier(), nil
}
