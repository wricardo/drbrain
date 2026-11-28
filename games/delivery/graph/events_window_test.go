package graph

import "testing"

// TestSnapshotEventsWindow covers the snapshot's own event feed arguments. The
// field exists so a stream can ask for the newest few events instead of the
// whole retained ring, which never shrinks and would be re-sent every frame.
func TestSnapshotEventsWindow(t *testing.T) {
	ts, mgr := newTestServerAndManager(t)
	tok := createSession(t, ts, "ew", 4)

	// Tows are events; with a gap between them the ticks are distinct.
	tow := `mutation { towCar(id: "ew", carId: "car_1", ownerToken: "` + tok + `") { id } }`
	mustQuery(t, ts, tow, nil, nil)
	advanceTicks(t, mgr, "ew", 3)
	mustQuery(t, ts, tow, nil, nil)
	advanceTicks(t, mgr, "ew", 1)

	var all struct {
		Session struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { session(id: "ew") { events { tick } } }`, nil, &all)
	if len(all.Session.Events) < 2 {
		t.Fatalf("retained feed = %v, want both tows", all.Session.Events)
	}
	full := len(all.Session.Events)
	oldest := all.Session.Events[0].Tick
	newest := all.Session.Events[full-1].Tick

	// limit keeps the newest rows, not the oldest.
	var limited struct {
		Session struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { session(id: "ew") { events(limit: 1) { tick } } }`, nil, &limited)
	if len(limited.Session.Events) != 1 {
		t.Fatalf("events(limit: 1) returned %d rows", len(limited.Session.Events))
	}
	if got := limited.Session.Events[0].Tick; got != newest {
		t.Fatalf("events(limit: 1) kept tick %d, want the newest %d", got, newest)
	}

	// sinceTick is inclusive, matching the events query.
	var since struct {
		Session struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { session(id: "ew") { events(sinceTick: `+itoa(newest)+`) { tick } } }`, nil, &since)
	if len(since.Session.Events) != 1 || since.Session.Events[0].Tick != newest {
		t.Fatalf("events(sinceTick: %d) = %v, want just tick %d", newest, since.Session.Events, newest)
	}

	// A sinceTick below the oldest row still returns everything.
	var before struct {
		Session struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { session(id: "ew") { events(sinceTick: `+itoa(oldest)+`) { tick } } }`, nil, &before)
	if len(before.Session.Events) != full {
		t.Fatalf("events(sinceTick: %d) returned %d rows, want the whole feed of %d", oldest, len(before.Session.Events), full)
	}

	// A sinceTick past every event is empty, not null.
	var past struct {
		Session struct{ Events []struct{ Tick int } }
	}
	mustQuery(t, ts, `query { session(id: "ew") { events(sinceTick: `+itoa(newest+1000)+`) { tick } } }`, nil, &past)
	if past.Session.Events == nil {
		t.Fatal("events(sinceTick) returned null, want an empty list")
	}
	if len(past.Session.Events) != 0 {
		t.Fatalf("events past the feed = %v, want none", past.Session.Events)
	}

	// Arguments are validated like the events query.
	res := query(t, ts, `query { session(id: "ew") { events(sinceTick: -1) { tick } } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("negative sinceTick code = %q, want %s", code, codeInvalidArgument)
	}
	res = query(t, ts, `query { session(id: "ew") { events(limit: 0) { tick } } }`, nil)
	if code := cityErrCode(res); code != codeInvalidArgument {
		t.Fatalf("limit 0 code = %q, want %s", code, codeInvalidArgument)
	}
}
