package api

import (
	"testing"

	"github.com/wricardo/drbrain/games/motor/game/service"
)

const deleteQ = `mutation($id: ID!, $t: String) { deleteSession(id: $id, ownerToken: $t) }`

// A signed-in creator's session belongs to their account automatically, so the
// browser must not offer it as a guest run to claim. mine is the signal: true
// only for the owning account, false for guests and other accounts.
func TestCreateSessionReportsAccountOwnership(t *testing.T) {
	ts := newAccountsServer(t, "")
	alice, anon, bob := newBrowser(t, ts.URL), newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	alice.signIn("alice", "/")
	bob.signIn("bob", "/")

	create := `mutation { createSession(mapID: "wide") { id mine } }`
	out := alice.gql(create, nil)
	if dig(t, out, "data", "createSession", "mine") != true {
		t.Fatalf("signed-in create is not account-owned: %v", out)
	}
	id := dig(t, out, "data", "createSession", "id").(string)

	if out := anon.gql(create, nil); dig(t, out, "data", "createSession", "mine") != false {
		t.Fatalf("guest create reports mine: %v", out)
	}

	// The same public session is never "mine" for a stranger.
	q := `query($id: ID!) { session(id: $id) { mine } }`
	for name, b := range map[string]*browser{"guest": anon, "other account": bob} {
		if out := b.gql(q, map[string]any{"id": id}); dig(t, out, "data", "session", "mine") != false {
			t.Fatalf("%s sees mine=true: %v", name, out)
		}
	}
}

// Anyone who knows a session id (it is in the public watch link) must not be able
// to delete a signed-in player's run; guest sessions stay open as before.
func TestOnlyTheOwnerCanDeleteASignedInPlayersSession(t *testing.T) {
	ts := newAccountsServer(t, "")
	alice, anon := newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	alice.signIn("alice", "/")

	out := alice.gql(createSessionQ, nil)
	id := dig(t, out, "data", "createSession", "id").(string)
	token := dig(t, out, "data", "createSession", "ownerToken").(string)

	// An anonymous caller (an agent, a spectator, a vandal) is refused, with or without a wrong token.
	for name, vars := range map[string]map[string]any{
		"no token":    {"id": id},
		"wrong token": {"id": id, "t": "not-the-token"},
		"empty token": {"id": id, "t": ""},
	} {
		if code := firstErrCode(anon.gql(deleteQ, vars)); code != service.CodeForbidden {
			t.Fatalf("delete (%s): code %q", name, code)
		}
	}
	if s := dig(t, anon.gql(`query($id: ID!) { session(id: $id) { id } }`, map[string]any{"id": id}), "data", "session"); s == nil {
		t.Fatal("a refused delete removed the session")
	}

	// A foreign Origin cannot forge a delete on its own: a browser never attaches
	// an Authorization header to another site's request. (An explicit bearer
	// token still works, which is the point of moving off cookies.)
	if _, o := anon.gqlWith(deleteQ, map[string]any{"id": id}, map[string]string{"Origin": "https://evil.example"}); firstErrCode(o) != service.CodeForbidden {
		t.Fatalf("cross-site delete without a token = %v", o)
	}

	// Another signed-in player is a stranger too.
	bob := newBrowser(t, ts.URL)
	bob.signIn("bob", "/")
	if code := firstErrCode(bob.gql(deleteQ, map[string]any{"id": id})); code != service.CodeForbidden {
		t.Fatalf("another account: code %q", code)
	}
	if code := firstErrCode(bob.gql(setProgramQ, map[string]any{"id": id, "p": winningProgram()})); code != service.CodeForbidden {
		t.Fatalf("another account playing: code %q", code)
	}

	// The secret token is the way to play someone else's session (how a run is
	// handed to a second person or an AI agent) — and so is the owner's cookie.
	if out := anon.gql(setProgramQ, map[string]any{"id": id, "p": winningProgram(), "t": token}); out["errors"] != nil {
		t.Fatalf("an agent with the owner token could not play: %v", out)
	}
	if out := alice.gql(setProgramQ, map[string]any{"id": id, "p": winningProgram()}); out["errors"] != nil {
		t.Fatalf("the owner could not play their own session: %v", out)
	}

	// The owner's cookie and the secret token both delete it.
	if out := alice.gql(deleteQ, map[string]any{"id": id}); dig(t, out, "data", "deleteSession") != true {
		t.Fatalf("delete by the owner: %v", out)
	}
	if dig(t, anon.gql(`query($id: ID!) { session(id: $id) { id } }`, map[string]any{"id": id}), "data", "session") != nil {
		t.Fatal("the session survived its owner's delete")
	}
}

// Deleting a guest session still needs nothing: agents clean up by id, and only
// editing the program is creator-only.
func TestGuestSessionsCanStillBeDeletedByAnyone(t *testing.T) {
	ts := newAccountsServer(t, "")
	guest, other := newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	out := guest.gql(createSessionQ, nil)
	id := dig(t, out, "data", "createSession", "id").(string)

	// Existing agents call deleteSession(id) with nothing else.
	if out := other.gql(`mutation($id: ID!) { deleteSession(id: $id) }`, map[string]any{"id": id}); dig(t, out, "data", "deleteSession") != true {
		t.Fatalf("delete: %v", out)
	}
	// Deleting something that does not exist is still NOT_FOUND, not FORBIDDEN.
	if code := firstErrCode(other.gql(deleteQ, map[string]any{"id": "00000000deadbeef"})); code != service.CodeNotFound {
		t.Fatalf("unknown session: code %q", code)
	}
}

// A guest (no account at all) is the creator of their session: the owner token
// is the only proof for changing its program. Anyone with the public id may
// still drive playback (the watch link), which never returns the program.
func TestOnlyTheCreatorCanEditAGuestsSession(t *testing.T) {
	ts := newAccountsServer(t, "")
	creator, stranger := newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	out := creator.gql(createSessionQ, nil)
	id := dig(t, out, "data", "createSession", "id").(string)
	token := dig(t, out, "data", "createSession", "ownerToken").(string)

	// The creator stores the program with the token it was given (this browser keeps it in localStorage).
	if out := creator.gql(setProgramQ, map[string]any{"id": id, "p": winningProgram(), "t": token}); out["errors"] != nil {
		t.Fatalf("creator could not program the session: %v", out)
	}
	if out := creator.gql(stepQ, map[string]any{"id": id, "t": token}); out["errors"] != nil {
		t.Fatalf("creator could not step: %v", out)
	}

	// A stranger holding only the public id cannot change the program.
	for name, vars := range map[string]map[string]any{
		"no token":    {"id": id},
		"wrong token": {"id": id, "t": "not-the-token"},
		"empty token": {"id": id, "t": ""},
	} {
		v := map[string]any{"p": winningProgram()}
		for k, val := range vars {
			v[k] = val
		}
		if code := firstErrCode(stranger.gql(setProgramQ, v)); code != service.CodeForbidden {
			t.Fatalf("setProgram (%s): code %q", name, code)
		}
	}

	// Playback is open: the watch link drives run, step, pause and reset, and
	// none of those responses may carry the program.
	const playbackSel = ` { vm { status steps } playing program { main subs } }`
	for _, tc := range []struct{ name, q string }{
		{"run", `mutation($id: ID!, $ms: Int) { run(sessionID: $id, speedMs: $ms)` + playbackSel + ` }`},
		{"pause", `mutation($id: ID!) { pause(sessionID: $id)` + playbackSel + ` }`},
		{"step", `mutation($id: ID!) { step(sessionID: $id)` + playbackSel + ` }`},
		{"reset", `mutation($id: ID!) { reset(sessionID: $id)` + playbackSel + ` }`},
	} {
		vars := map[string]any{"id": id}
		if tc.name == "run" {
			vars["ms"] = 5000 // slow enough that the first snapshot is still mid-run
		}
		res := stranger.gql(tc.q, vars)
		if res["errors"] != nil {
			t.Fatalf("a spectator could not %s: %v", tc.name, res)
		}
		if p := dig(t, res, "data", tc.name, "program"); p != nil {
			t.Fatalf("%s leaked the program to a spectator: %v", tc.name, p)
		}
	}
	if playing := dig(t, stranger.gql(`query($id: ID!) { session(id: $id) { playing vm { steps } program { main } } }`, map[string]any{"id": id}), "data", "session", "playing"); playing != false {
		t.Fatalf("the spectator's reset did not stop playback: %v", playing)
	}

	// Sharing the token is the way to let a second player edit, and it does not
	// stop working for the creator.
	if out := stranger.gql(setProgramQ, map[string]any{"id": id, "p": winningProgram(), "t": token}); out["errors"] != nil {
		t.Fatalf("a shared session could not be edited: %v", out)
	}

	// Watching stays open: the public id is enough to read the session.
	if s := dig(t, stranger.gql(`query($id: ID!) { session(id: $id) { id } }`, map[string]any{"id": id}), "data", "session"); s == nil {
		t.Fatal("a stranger could not spectate")
	}
}

// canPlaySession lets a play page decide between editing and a read-only view
// without provoking a FORBIDDEN on the first save. It answers for editing (and
// so reading) the program, not for driving playback, which anyone may do.
func TestCanPlaySessionReflectsOwnership(t *testing.T) {
	ts := newAccountsServer(t, "")
	creator, stranger := newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	out := creator.gql(createSessionQ, nil)
	id := dig(t, out, "data", "createSession", "id").(string)
	token := dig(t, out, "data", "createSession", "ownerToken").(string)
	q := `query($id: ID!, $t: String) { canPlaySession(id: $id, ownerToken: $t) }`

	for name, tc := range map[string]struct {
		b    *browser
		vars map[string]any
		want bool
	}{
		"creator with the token": {creator, map[string]any{"id": id, "t": token}, true},
		"creator without it":     {creator, map[string]any{"id": id}, false},
		"stranger with it":       {stranger, map[string]any{"id": id, "t": token}, true},
		"stranger without it":    {stranger, map[string]any{"id": id}, false},
		"stranger, wrong token":  {stranger, map[string]any{"id": id, "t": "nope"}, false},
		"unknown session":        {stranger, map[string]any{"id": "00000000deadbeef"}, false},
	} {
		if got := dig(t, tc.b.gql(q, tc.vars), "data", "canPlaySession"); got != tc.want {
			t.Fatalf("%s: canPlaySession = %v, want %v", name, got, tc.want)
		}
	}
}

// The signed-in player's own browser can delete a session it claimed from the guest days.
func TestClaimedSessionsBecomeProtected(t *testing.T) {
	ts := newAccountsServer(t, "")
	b, anon := newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	// A guest session is open to anyone until it is claimed.
	guestOut := b.gql(createSessionQ, nil)
	guestID := dig(t, guestOut, "data", "createSession", "id").(string)
	if code := firstErrCode(anon.gql(deleteQ, map[string]any{"id": guestID})); code != "" {
		t.Fatalf("a guest session was protected before being claimed: %q", code)
	}

	out := b.gql(createSessionQ, nil) // also created as a guest
	id := dig(t, out, "data", "createSession", "id").(string)
	token := dig(t, out, "data", "createSession", "ownerToken").(string)
	b.signIn("alice", "/")
	if res := dig(t, b.gql(claimQ, map[string]any{"c": []map[string]any{{"sessionID": id, "ownerToken": token}}}), "data", "claimSessions").([]any); res[0].(map[string]any)["status"] != "ATTACHED" {
		t.Fatalf("claim = %v", res)
	}
	if code := firstErrCode(anon.gql(deleteQ, map[string]any{"id": id})); code != service.CodeForbidden {
		t.Fatalf("claimed session not protected: %q", code)
	}
	if out := b.gql(deleteQ, map[string]any{"id": id}); dig(t, out, "data", "deleteSession") != true {
		t.Fatalf("owner delete: %v", out)
	}
}
