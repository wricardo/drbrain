package graph

import "testing"

func TestCreateSessionRelaxedMode(t *testing.T) {
	ts := newTestServer(t)
	var out struct {
		CreateSession struct {
			Session struct {
				Mode    string
				RunOver bool
			}
		}
	}
	mustQuery(t, ts, `mutation { createSession(id: "relaxed1", seed: "1", mode: RELAXED) { session { mode runOver } } }`, nil, &out)
	if got := out.CreateSession.Session; got.Mode != "RELAXED" || got.RunOver {
		t.Fatalf("snapshot = %+v, want RELAXED and live", got)
	}

	mustQuery(t, ts, `mutation { createSession(id: "standard1", seed: "1") { session { mode } } }`, nil, &out)
	if out.CreateSession.Session.Mode != "STANDARD" {
		t.Fatalf("default mode = %q, want STANDARD", out.CreateSession.Session.Mode)
	}
}

// After retiring, every state-changing mutation answers GAME_OVER while reads
// still work and report why the run ended.
func TestRetireEndsRunAndMutationsReturnGameOver(t *testing.T) {
	ts := newTestServer(t)
	var created struct {
		CreateSession struct {
			OwnerToken string
			Session    struct{ Cars []struct{ ID string } }
		}
	}
	mustQuery(t, ts, `mutation { createSession(id: "over1", seed: "3") { ownerToken session { cars { id } } } }`, nil, &created)
	token, car := created.CreateSession.OwnerToken, created.CreateSession.Session.Cars[0].ID

	var retired struct {
		Retire struct {
			RunOver   bool
			EndReason string
			EndTick   int
			Paused    bool
		}
	}
	mustQuery(t, ts, `mutation($t: String) { retire(id: "over1", ownerToken: $t) { runOver endReason endTick paused } }`,
		map[string]any{"t": token}, &retired)
	if r := retired.Retire; !r.RunOver || r.EndReason != "retired" || !r.Paused {
		t.Fatalf("retire snapshot = %+v", r)
	}

	vars := map[string]any{"t": token, "car": car}
	for name, q := range map[string]string{
		"moveCar":    `mutation($t: String, $car: ID!) { moveCar(id: "over1", carId: $car, directions: [NORTH], ownerToken: $t) { id } }`,
		"clearMoves": `mutation($t: String, $car: ID!) { clearMoves(id: "over1", carId: $car, ownerToken: $t) { id } }`,
		"buyCar":     `mutation($t: String) { buyCar(id: "over1", className: "scooter", ownerToken: $t) { tick } }`,
		"setSpeed":   `mutation($t: String) { setSpeed(id: "over1", speed: 1, ownerToken: $t) { tick } }`,
		"towCar":     `mutation($t: String, $car: ID!) { towCar(id: "over1", carId: $car, ownerToken: $t) { tick } }`,
		"retire":     `mutation($t: String) { retire(id: "over1", ownerToken: $t) { tick } }`,
	} {
		res := gqlAs(t, ts, "", q, vars)
		if len(res.Errors) == 0 {
			t.Errorf("%s succeeded after retire: %s", name, res.Data)
			continue
		}
		if code := res.Errors[0].Extensions["code"]; code != "GAME_OVER" {
			t.Errorf("%s code = %v (%s), want GAME_OVER", name, code, res.Errors[0].Message)
		}
	}

	var read struct {
		Session struct {
			RunOver bool
			Speed   int
		}
	}
	mustQuery(t, ts, `{ session(id: "over1") { runOver speed } }`, nil, &read)
	if !read.Session.RunOver || read.Session.Speed != 0 {
		t.Fatalf("read after retire = %+v", read.Session)
	}
}
