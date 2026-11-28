package session

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/wricardo/drbrain/games/delivery/game/engine"
)

func TestLeaderboardSaveAndReprojection(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("score-save", math.MaxUint64, "", "city", engine.ModeRelaxed, "My run")
	if err != nil {
		t.Fatal(err)
	}
	s.Do(func(w *engine.World) {
		w.Tick = 10
		w.Ledger.Money += 1000
	})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	q := LeaderboardQuery{CityID: "city", Mode: engine.ModeRelaxed}
	rows, err := mgr.Leaderboard(ctx, q)
	if err != nil || len(rows) != 1 {
		t.Fatalf("running rows = %v, %v", rows, err)
	}
	if rows[0].Score != s.Snapshot().Score || rows[0].Seed != "18446744073709551615" || rows[0].DisplayName != "My run" || rows[0].EndTick != nil {
		t.Fatalf("running projection = %+v", rows[0])
	}
	q.FinishedOnly = true
	rows, err = mgr.Leaderboard(ctx, q)
	if err != nil || len(rows) != 0 {
		t.Fatalf("finished rows = %v, %v", rows, err)
	}
	s.Do(func(w *engine.World) { w.EndRun(engine.EndRetired) })
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	want, err := mgr.Leaderboard(ctx, q)
	if err != nil || len(want) != 1 {
		t.Fatalf("retired rows = %v, %v", want, err)
	}
	if want[0].EndTick == nil || *want[0].EndTick != 10 || want[0].EndReason != engine.EndRetired {
		t.Fatalf("end state = %+v", want[0])
	}
	if _, err := mgr.history.pool.Exec(ctx, `DELETE FROM delivery_sessions WHERE id = $1`, s.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := BackfillHistory(ctx, mgr.history.pool, BackfillOptions{}); err != nil {
			t.Fatal(err)
		}
		got, err := mgr.Leaderboard(ctx, q)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("reprojection = %+v, %v; want %+v", got, err, want)
		}
	}
}

func TestLeaderboardOrderingFiltersAndPrivacy(t *testing.T) {
	mgr := newTestManager(t)
	ctx := context.Background()
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, a := range []struct {
		id     string
		public bool
	}{{"public-account", true}, {"private-account", false}} {
		_, err := mgr.history.pool.Exec(ctx, `INSERT INTO accounts
(id, provider, provider_user_id, handle, display_name, profile_public, created_at)
VALUES ($1, 'test', $1, $1, $2, $3, $4)`, a.id, a.id+" display", a.public, created)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range []struct {
		id, account, city string
		mode              engine.Mode
		seed              uint64
		score             int
		finished          bool
		created           time.Time
	}{
		{"score-a", "public-account", "city", engine.ModeStandard, math.MaxUint64, 100, true, created},
		{"score-b", "private-account", "city", engine.ModeStandard, math.MaxUint64, 100, true, created},
		{"score-c", "", "city", engine.ModeStandard, 1, 200, true, created.Add(time.Second)},
		{"score-live", "", "city", engine.ModeStandard, 1, 300, false, created},
		{"score-relaxed", "", "city", engine.ModeRelaxed, 1, 400, true, created},
		{"score-other", "", "other-city", engine.ModeStandard, 1, 500, true, created},
	} {
		s, _, err := mgr.Create(fixture.id, fixture.seed, "", "city", fixture.mode, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
		_, err = mgr.history.pool.Exec(ctx, `UPDATE delivery_sessions SET city_id=$2, mode=$3, seed=$4,
score=$5, run_over=$6, account_id=$7, created_at=$8 WHERE id=$1`,
			fixture.id, fixture.city, string(fixture.mode), int64(fixture.seed), fixture.score, fixture.finished, fixture.account, fixture.created)
		if err != nil {
			t.Fatal(err)
		}
	}
	q := LeaderboardQuery{CityID: "city", FinishedOnly: true}
	rows, err := mgr.Leaderboard(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].SessionID != "score-c" || rows[1].SessionID != "score-a" || rows[2].SessionID != "score-b" {
		t.Fatalf("ordered rows = %+v", rows)
	}
	for i, row := range rows {
		if row.Rank != i+1 {
			t.Fatalf("rank = %d", row.Rank)
		}
	}
	if rows[1].AccountName == nil || *rows[1].AccountName != "public-account display" || rows[2].AccountName != nil || rows[0].AccountName != nil {
		t.Fatalf("account privacy = %+v", rows)
	}
	seed := "18446744073709551615"
	q.SeedLabel, q.Limit = &seed, 1
	rows, err = mgr.Leaderboard(ctx, q)
	if err != nil || len(rows) != 1 || rows[0].SessionID != "score-a" || rows[0].Seed != "18446744073709551615" {
		t.Fatalf("seed/limit rows = %+v, %v", rows, err)
	}
	q.SeedLabel, q.Limit, q.FinishedOnly = nil, 200, false
	rows, err = mgr.Leaderboard(ctx, q)
	if err != nil || len(rows) != 4 || rows[0].SessionID != "score-live" {
		t.Fatalf("running rows = %+v, %v", rows, err)
	}
	q.Mode, q.FinishedOnly = engine.ModeRelaxed, true
	rows, err = mgr.Leaderboard(ctx, q)
	if err != nil || len(rows) != 1 || rows[0].SessionID != "score-relaxed" {
		t.Fatalf("relaxed rows = %+v, %v", rows, err)
	}
	if _, err := mgr.history.pool.Exec(ctx, `UPDATE accounts SET profile_public=false WHERE id='public-account'`); err != nil {
		t.Fatal(err)
	}
	q.Mode = engine.ModeStandard
	rows, err = mgr.Leaderboard(ctx, q)
	if err != nil || rows[1].AccountName != nil {
		t.Fatalf("privacy change rows = %+v, %v", rows, err)
	}
}

func TestLeaderboardConcurrentSameTickProjectionDoesNotRegress(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("score-race", 1, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(time.Hour)
	old := historySnapshot{ID: s.ID, CityID: "city", CreatedAt: s.CreatedAt, Tick: 10, SavedAt: now, Seed: 1, Score: 500, DisplayName: "old"}
	newer := old
	newer.SavedAt = now.Add(time.Nanosecond)
	newer.Score, newer.DisplayName, newer.Mode = 100, "new", engine.ModeRelaxed
	// A running score can decrease after a same-tick purchase. MAX(score)
	// would preserve the wrong value even before the run has ended.
	for range 8 {
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for _, snapshot := range []historySnapshot{old, newer} {
			wg.Add(1)
			go func() { defer wg.Done(); errs <- mgr.history.Project(context.Background(), snapshot) }()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	q := LeaderboardQuery{CityID: "city", Mode: engine.ModeRelaxed}
	rows, err := mgr.Leaderboard(context.Background(), q)
	if err != nil || len(rows) != 1 || rows[0].Score != 100 || rows[0].DisplayName != "new" {
		t.Fatalf("latest running projection = %+v, %v", rows, err)
	}
	finished := newer
	finished.SavedAt, finished.RunOver, finished.EndReason, finished.EndTick = now.Add(2*time.Nanosecond), true, engine.EndRetired, 10
	if err := mgr.history.Project(context.Background(), finished); err != nil {
		t.Fatal(err)
	}
	if err := mgr.history.Project(context.Background(), newer); err != nil {
		t.Fatal(err)
	}
	q.FinishedOnly = true
	rows, err = mgr.Leaderboard(context.Background(), q)
	if err != nil || len(rows) != 1 || rows[0].EndReason != engine.EndRetired {
		t.Fatalf("latest end state = %+v, %v", rows, err)
	}
}

func TestLegacyLeaderboardScoreReconstruction(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("legacy-score", 7, "", "city", engine.ModeStandard, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	s.Do(func(w *engine.World) { w.Tick = 20; w.Ledger.Money += 1000 })
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	want := s.Snapshot().Score
	// Remove the additive captured-score fields to model a genuine old payload.
	var payload []byte
	if err := mgr.history.pool.QueryRow(context.Background(), `SELECT payload FROM platform_sessions WHERE id=$1`, s.ID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p persisted
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatal(err)
	}
	p.SavedAt, p.Score, p.Tier = time.Time{}, 0, 0
	payload, err = json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.history.pool.Exec(context.Background(), `UPDATE platform_sessions SET payload=$2 WHERE id=$1`, s.ID, payload); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.history.pool.Exec(context.Background(), `DELETE FROM delivery_sessions WHERE id=$1`, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := BackfillHistory(context.Background(), mgr.history.pool, BackfillOptions{}); err == nil {
		t.Fatal("missing legacy catalog accepted")
	}
	for range 2 {
		if _, err := BackfillHistory(context.Background(), mgr.history.pool, BackfillOptions{Catalog: mgr.catalog}); err != nil {
			t.Fatal(err)
		}
		rows, err := mgr.Leaderboard(context.Background(), LeaderboardQuery{CityID: "city"})
		if err != nil || len(rows) != 1 || rows[0].Score != want {
			t.Fatalf("legacy score = %+v, %v; want %d", rows, err, want)
		}
	}
	p.World.RunOver, p.World.FinalScore = true, 12345
	score, _, err := backfillRunScore(p, nil)
	if err != nil || score != 12345 {
		t.Fatalf("frozen legacy score = %d, %v", score, err)
	}
}

func TestLeaderboardReaderCapsLimit(t *testing.T) {
	mgr := newTestManager(t)
	s, _, err := mgr.Create("score-limit", 1, "", "city", engine.ModeStandard, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	// Share one real saved payload across distinct durable ids; the projection
	// reader must enforce its cap even without GraphQL argument handling.
	if _, err := mgr.history.pool.Exec(ctx, `INSERT INTO platform_sessions (id, meta, payload)
SELECT 'score-limit-' || n, meta, payload FROM platform_sessions
CROSS JOIN generate_series(1, 105) n WHERE id = $1`, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.history.pool.Exec(ctx, `INSERT INTO delivery_sessions
(id, city_id, created_at, mode, seed, score, run_over)
SELECT 'score-limit-' || n, 'city', now(), 'standard', 1, n, true
FROM generate_series(1, 105) n`); err != nil {
		t.Fatal(err)
	}
	rows, err := mgr.Leaderboard(ctx, LeaderboardQuery{CityID: "city", FinishedOnly: true, Limit: 1000})
	if err != nil || len(rows) != 100 || rows[0].Score != 105 || rows[99].Score != 6 {
		t.Fatalf("capped leaderboard = %d rows, %v", len(rows), err)
	}
	rows, err = mgr.Leaderboard(ctx, LeaderboardQuery{CityID: "city", FinishedOnly: true})
	if err != nil || len(rows) != 20 {
		t.Fatalf("default leaderboard = %d rows, %v", len(rows), err)
	}
}
