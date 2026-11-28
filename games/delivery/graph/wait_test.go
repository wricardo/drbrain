package graph

import (
	"strings"
	"testing"
	"time"
)

// TestWaitUntilMutation covers the paused rejection, argument validation and a
// real wait on the running clock. It needs TEST_DATABASE_URL like the rest of
// the resolver suite.
func TestWaitUntilMutation(t *testing.T) {
	ts := newTestServer(t)

	var created struct {
		CreateSession struct {
			Session    struct{ ID string }
			OwnerToken string
		}
	}
	mustQuery(t, ts, `mutation { createSession(seed: "7") { session { id } ownerToken } }`, nil, &created)
	id, tok := created.CreateSession.Session.ID, created.CreateSession.OwnerToken

	// Sessions start paused: waiting for a future tick must fail, not hang.
	res := query(t, ts, `mutation { waitUntil(id: "`+id+`", tick: 1, ownerToken: "`+tok+`") { tick } }`, nil)
	if len(res.Errors) == 0 {
		t.Fatal("waitUntil succeeded on a paused session")
	}
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("paused wait code = %q, want %s", code, codeInvalidArgument)
	}

	// Exactly one of tick/ticks.
	res = query(t, ts, `mutation { waitUntil(id: "`+id+`", tick: 5, ticks: 5, ownerToken: "`+tok+`") { tick } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("both arguments code = %q, want %s", code, codeInvalidArgument)
	}

	// A target at or behind the current tick is not a wait.
	var now struct {
		Session struct{ Tick int }
	}
	mustQuery(t, ts, `query { session(id: "`+id+`") { tick } }`, nil, &now)
	res = query(t, ts, `mutation { waitUntil(id: "`+id+`", tick: `+itoa(now.Session.Tick)+`, ownerToken: "`+tok+`") { tick } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("past target code = %q, want %s", code, codeInvalidArgument)
	}

	// On a running clock the mutation returns the snapshot at or past the target.
	mustQuery(t, ts, `mutation { setSpeed(id: "`+id+`", speed: 4, ownerToken: "`+tok+`") { speed } }`, nil, nil)
	start := now.Session.Tick
	var waited struct {
		WaitUntil struct {
			Tick   int
			Paused bool
		}
	}
	mustQuery(t, ts, `mutation { waitUntil(id: "`+id+`", ticks: 2, ownerToken: "`+tok+`") { tick paused } }`, nil, &waited)
	if waited.WaitUntil.Tick < start+2 {
		t.Fatalf("tick after waiting 2 = %d, want >= %d", waited.WaitUntil.Tick, start+2)
	}
	if waited.WaitUntil.Paused {
		t.Fatal("snapshot reports paused after a successful wait on a running clock")
	}

	// A finished run can never reach a future tick. That is GAME_OVER, not a
	// pause the player is told to resume.
	mustQuery(t, ts, `mutation { retire(id: "`+id+`", ownerToken: "`+tok+`") { runOver } }`, nil, nil)
	res = query(t, ts, `mutation { waitUntil(id: "`+id+`", ticks: 1, ownerToken: "`+tok+`") { tick } }`, nil)
	if code := cityErrCode(res); code != codeGameOver {
		t.Fatalf("wait on a finished run code = %q, want %s", code, codeGameOver)
	}
}

// TestWaitUntilWallClockCap covers the per-request bound: a wait holds the
// request open for its whole span, so the tick budget is capped by how long it
// would take at the clock's current speed, not by the tick count alone. The
// test city's tick is 600 ms, so 1x allows 100 ticks in a minute and 4x allows
// 400.
func TestWaitUntilWallClockCap(t *testing.T) {
	ts := newTestServer(t)

	var created struct {
		CreateSession struct {
			Session    struct{ ID string }
			OwnerToken string
		}
	}
	mustQuery(t, ts, `mutation { createSession(seed: "13") { session { id } ownerToken } }`, nil, &created)
	id, tok := created.CreateSession.Session.ID, created.CreateSession.OwnerToken

	// 101 ticks is 60.6 s at 1x, past the cap. Rejection happens before the
	// wait starts, so it answers immediately.
	mustQuery(t, ts, `mutation { setSpeed(id: "`+id+`", speed: 1, ownerToken: "`+tok+`") { speed } }`, nil, nil)
	res := query(t, ts, `mutation { waitUntil(id: "`+id+`", ticks: 101, ownerToken: "`+tok+`") { tick } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("101 ticks at 1x code = %q, want %s", code, codeInvalidArgument)
	}
	if len(res.Errors) == 0 || !strings.Contains(res.Errors[0].Message, "one minute") {
		t.Fatalf("cap message = %q, want it to name the limit", res.Errors[0].Message)
	}

	// The cap scales with speed: the same 101 ticks needs only 15 s at 4x. The
	// arithmetic is checked on waitDuration below rather than by actually
	// waiting, which would spend a minute of wall clock per test run.
	if got := waitDuration(600*time.Millisecond, 4, 101); got > maxWaitWallClock {
		t.Fatalf("101 ticks at 4x = %s, want under the %s cap", got, maxWaitWallClock)
	}

	// An absolute target is measured the same way, not just a tick count.
	var now struct {
		Session struct{ Tick int }
	}
	mustQuery(t, ts, `query { session(id: "`+id+`") { tick } }`, nil, &now)
	res = query(t, ts, `mutation { waitUntil(id: "`+id+`", tick: `+itoa(now.Session.Tick+500)+`, ownerToken: "`+tok+`") { tick } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("500-tick absolute target at 1x code = %q, want %s", code, codeInvalidArgument)
	}
}

// TestWaitDuration pins the wall-clock estimate the cap is built on: the same
// tick count buys proportionally less time on a slower clock, and a longer
// city tick shortens the tick budget.
func TestWaitDuration(t *testing.T) {
	cases := []struct {
		interval time.Duration
		speed    int
		ticks    int64
		want     time.Duration
	}{
		{600 * time.Millisecond, 1, 100, time.Minute},
		{600 * time.Millisecond, 1, 101, 60600 * time.Millisecond},
		{600 * time.Millisecond, 4, 400, time.Minute},
		{600 * time.Millisecond, 4, 401, 60150 * time.Millisecond},
		{600 * time.Millisecond, 2, 200, time.Minute},
		{900 * time.Millisecond, 1, 100, 90 * time.Second},
		// A paused clock never reaches the target; the estimate must stay
		// finite so the resolver reports the pause instead of dividing by zero.
		{600 * time.Millisecond, 0, 1, 600 * time.Millisecond},
	}
	for _, c := range cases {
		if got := waitDuration(c.interval, c.speed, c.ticks); got != c.want {
			t.Errorf("waitDuration(%s, %d, %d) = %s, want %s", c.interval, c.speed, c.ticks, got, c.want)
		}
	}
}

// TestWaitUntilEventWindow covers the polling contract: the ring keeps every
// event, but a wait returns only the window it waited through — from the tick
// it started on to the one it reached — so a scripted loop does not re-pay for
// history it already read.
func TestWaitUntilEventWindow(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "w1", 3)

	// A tow is an event; waiting needs the clock running. Do it after a few
	// ticks so the old event lands clearly before the call's start tick.
	mustQuery(t, ts, `mutation { setSpeed(id: "w1", speed: 4, ownerToken: "`+tok+`") { speed } }`, nil, nil)
	advanceTicks(t, mgr, "w1", 3)
	tow := `mutation { towCar(id: "w1", carId: "car_1", ownerToken: "` + tok + `") { id } }`
	mustQuery(t, ts, tow, nil, nil)
	advanceTicks(t, mgr, "w1", 3)

	var before struct {
		Session struct {
			Tick   int
			Events []struct{ Tick int }
		}
	}
	mustQuery(t, ts, `query { session(id: "w1") { tick events { tick } } }`, nil, &before)
	start := before.Session.Tick
	if len(before.Session.Events) == 0 {
		t.Fatal("expected the tow event to be in the retained feed")
	}
	oldest := before.Session.Events[0].Tick
	if oldest >= start {
		t.Fatalf("oldest event tick %d should predate the call's start tick %d", oldest, start)
	}

	// Only what the wait itself covered: the old tow is left out even though
	// the full ring on `session` still reports it.
	var window struct {
		WaitUntil struct {
			Tick   int
			Events []struct{ Tick int }
		}
	}
	mustQuery(t, ts, `mutation { waitUntil(id: "w1", ticks: 1, ownerToken: "`+tok+`") { tick events { tick } } }`, nil, &window)
	if window.WaitUntil.Tick <= start {
		t.Fatalf("tick after waiting = %d, want past the call's start tick %d", window.WaitUntil.Tick, start)
	}
	for _, e := range window.WaitUntil.Events {
		if e.Tick < start {
			t.Fatalf("window returned event at tick %d, before the call's start tick %d", e.Tick, start)
		}
	}
}
