package graph

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/wricardo/drbrain/games/delivery/game/engine"
	"github.com/wricardo/drbrain/games/delivery/game/session"
	"github.com/wricardo/drbrain/games/delivery/graph/model"
)

func TestLeaderboardArgumentValidation(t *testing.T) {
	q, err := leaderboardQuery("city", nil, nil, nil, nil)
	if err != nil || q.Mode != engine.ModeStandard || !q.FinishedOnly || q.Limit != 20 || q.SeedLabel != nil {
		t.Fatalf("defaults = %+v, %v", q, err)
	}
	for _, city := range []string{"", "../city", "not a city", strings.Repeat("x", 65)} {
		_, err := leaderboardQuery(city, nil, nil, nil, nil)
		var gql *gqlerror.Error
		if !errors.As(err, &gql) || gql.Extensions["code"] != codeInvalidArgument {
			t.Fatalf("city %q error = %v", city, err)
		}
	}
	for _, limit := range []int{-1, 0} {
		_, err := leaderboardQuery("city", nil, nil, nil, &limit)
		var gql *gqlerror.Error
		if !errors.As(err, &gql) || gql.Extensions["code"] != codeInvalidArgument {
			t.Fatalf("limit %d error = %v", limit, err)
		}
	}
	for _, mode := range []model.Mode{"", "UNKNOWN"} {
		if _, err := leaderboardQuery("city", &mode, nil, nil, nil); err == nil {
			t.Fatalf("mode %q accepted", mode)
		}
	}
	mode, finished, limit := model.ModeRelaxed, false, 101
	seed := "18446744073709551615"
	q, err = leaderboardQuery("city", &mode, &seed, &finished, &limit)
	if err != nil || q.Mode != engine.ModeRelaxed || q.FinishedOnly || q.Limit != 100 || q.SeedLabel == nil || *q.SeedLabel != seed {
		t.Fatalf("explicit filters = %+v, %v", q, err)
	}
}

func TestLeaderboardPublicQueryAndExactSeed(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	s, _, err := mgr.Create("gql-score", math.MaxUint64, "", "city", engine.ModeStandard, "Public run")
	if err != nil {
		t.Fatal(err)
	}
	s.Do(func(w *engine.World) { w.EndRun(engine.EndRetired) })
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	res := query(t, ts, `query { leaderboard(cityId:"city", seed:"18446744073709551615") {
rank sessionId displayName accountName seed tier score endReason endTick createdAt
} }`, nil)
	if len(res.Errors) > 0 {
		t.Fatalf("public query: %v", res.Errors)
	}
	var data struct {
		Leaderboard []struct {
			Rank        int
			SessionID   string
			DisplayName string
			AccountName *string
			Seed        string
			EndReason   string
			EndTick     *int
		}
	}
	if err := json.Unmarshal(res.Data, &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Leaderboard) != 1 {
		t.Fatalf("rows = %+v", data.Leaderboard)
	}
	row := data.Leaderboard[0]
	if row.Rank != 1 || row.SessionID != s.ID || row.DisplayName != "Public run" || row.AccountName != nil || row.Seed != "18446744073709551615" || row.EndReason != engine.EndRetired || row.EndTick == nil || *row.EndTick != 0 {
		t.Fatalf("row = %+v", row)
	}
	for _, invalid := range []string{`leaderboard(cityId:"",limit:20)`, `leaderboard(cityId:"city",limit:0)`, `leaderboard(cityId:"city",limit:-1)`} {
		res := query(t, ts, `query { `+invalid+` { rank } }`, nil)
		if len(res.Errors) == 0 {
			t.Fatalf("invalid query accepted: %s", invalid)
		}
	}
}

func TestLeaderboardHidesDraftCity(t *testing.T) {
	env := newTestCityEnv(t, "")
	createCityAs(t, env, env.alice, "leaderboard-draft", cityJSON("Private scores", true))
	sid, _ := createSessionOnCity(t, env, env.alice, "leaderboard-draft")
	s, ok := env.resolver.Mgr.Get(sid)
	if !ok {
		t.Fatal("missing session")
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	queryText := `query { leaderboard(cityId:"leaderboard-draft",finishedOnly:false) { sessionId } }`
	for _, viewer := range []string{"", env.bob} {
		if res := gqlAs(t, env.ts, viewer, queryText, nil); len(res.Errors) == 0 {
			t.Fatalf("draft standings visible to %q", viewer)
		}
	}
	res := gqlAs(t, env.ts, env.alice, queryText, nil)
	if len(res.Errors) > 0 || !strings.Contains(string(res.Data), sid) {
		t.Fatalf("owner standings = %s, %v", res.Data, res.Errors)
	}
}

func TestLeaderboardReaderValidation(t *testing.T) {
	for _, q := range []session.LeaderboardQuery{
		{CityID: ""}, {CityID: "city", Mode: "unknown"}, {CityID: "city", Limit: -1},
	} {
		if err := q.Validate(); err == nil {
			t.Fatalf("invalid reader args accepted: %+v", q)
		}
	}
}
