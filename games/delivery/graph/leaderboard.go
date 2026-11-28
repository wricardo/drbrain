package graph

import (
	"context"
	"log/slog"
	"strings"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
)

func leaderboardQuery(cityID string, mode *model.Mode, seed *string, finishedOnly *bool, limit *int) (session.LeaderboardQuery, error) {
	q := session.LeaderboardQuery{
		CityID: cityID, Mode: engine.ModeStandard,
		FinishedOnly: true, Limit: session.DefaultLeaderboardLimit,
	}
	if mode != nil {
		q.Mode = engine.Mode(strings.ToLower(string(*mode)))
		if !q.Mode.Valid() {
			return q, errBadInput("unknown mode")
		}
	}
	if seed != nil {
		normalised, err := seedLabel(*seed)
		if err != nil {
			return q, err
		}
		q.SeedLabel = &normalised
	}
	if finishedOnly != nil {
		q.FinishedOnly = *finishedOnly
	}
	if limit != nil {
		if *limit < 1 {
			return q, errBadInput("limit must be at least 1")
		}
		q.Limit = min(*limit, session.MaxLeaderboardLimit)
	}
	if err := q.Validate(); err != nil {
		return q, errBadInput(err.Error())
	}
	return q, nil
}

func (r *Resolver) leaderboard(ctx context.Context, cityID string, mode *model.Mode, seed *string, finishedOnly *bool, limit *int) ([]*model.LeaderboardRow, error) {
	q, err := leaderboardQuery(cityID, mode, seed, finishedOnly, limit)
	if err != nil {
		return nil, err
	}
	visible, err := r.sessionCityVisible(ctx, cityID)
	if err != nil {
		return nil, err
	}
	if !visible {
		return nil, errNotFound("city not found")
	}
	rows, err := r.Mgr.Leaderboard(ctx, q)
	if err != nil {
		slog.Error("delivery leaderboard", "city", cityID, "err", err)
		return nil, codedErr(codeInternal, "leaderboard is unavailable")
	}
	out := make([]*model.LeaderboardRow, 0, len(rows))
	for _, row := range rows {
		var endTick *int
		if row.EndTick != nil {
			value := int(*row.EndTick)
			endTick = &value
		}
		out = append(out, &model.LeaderboardRow{
			Rank: row.Rank, SessionID: row.SessionID, DisplayName: row.DisplayName,
			AccountName: row.AccountName, Seed: row.Seed, Tier: row.Tier,
			Score: row.Score, EndReason: row.EndReason, EndTick: endTick,
			CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}
