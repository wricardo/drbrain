package graph

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

type createdSession struct {
	ID         string `json:"id"`
	OwnerToken string `json:"ownerToken"`
}

func createOwnedSession(t *testing.T, url string) createdSession {
	t.Helper()
	create := gqlPost(t, url, `mutation { createSession(mapID:"easy", fogEnabled:false) { id ownerToken } }`, nil)
	if len(create.Errors) > 0 {
		t.Fatalf("createSession errors: %+v", create.Errors)
	}
	var out struct {
		CreateSession createdSession `json:"createSession"`
	}
	decodeData(t, create.Data, &out)
	if out.CreateSession.ID == "" || out.CreateSession.OwnerToken == "" {
		t.Fatalf("createSession = %+v, want id and ownerToken", out.CreateSession)
	}
	return out.CreateSession
}

// Only the creator may drive: writes need the owner token, while reading stays
// public so a session link can be shared with spectators.
func TestGraphQL_OnlyTheCreatorCanDrive(t *testing.T) {
	ts := newTestGraphQLServer(t)
	defer ts.Close()
	s := createOwnedSession(t, ts.URL)

	// Watching needs no token.
	if got := gqlPost(t, ts.URL, `query($id: ID!) { session(id:$id) { id } gameState(sessionID:$id) { battery } }`, map[string]any{"id": s.ID}); len(got.Errors) > 0 {
		t.Fatalf("spectator read errors: %+v", got.Errors)
	}

	// A stranger without the token cannot drive.
	denied := gqlPost(t, ts.URL, `mutation($id: ID!) { move(sessionID:$id, direction:UP) { success } }`, map[string]any{"id": s.ID})
	if len(denied.Errors) == 0 || denied.Errors[0].Extensions["code"] != "FORBIDDEN" {
		t.Fatalf("move without token = %+v, want FORBIDDEN", denied)
	}
	denied = gqlPost(t, ts.URL, `mutation($id: ID!) { deleteSession(id:$id) { message } }`, map[string]any{"id": s.ID})
	if len(denied.Errors) == 0 || denied.Errors[0].Extensions["code"] != "FORBIDDEN" {
		t.Fatalf("delete without token = %+v, want FORBIDDEN", denied)
	}

	// The creator's token authorizes the same calls.
	allowed := gqlPost(t, ts.URL, `mutation($id: ID!, $tok: String!) { move(sessionID:$id, ownerToken:$tok, direction:UP) { success } }`, map[string]any{"id": s.ID, "tok": s.OwnerToken})
	if len(allowed.Errors) > 0 {
		t.Fatalf("move with token errors: %+v", allowed.Errors)
	}
	canPlay := gqlPost(t, ts.URL, `query($id: ID!, $tok: String) { canPlaySession(id:$id, ownerToken:$tok) }`, map[string]any{"id": s.ID, "tok": s.OwnerToken})
	var play struct {
		CanPlaySession bool `json:"canPlaySession"`
	}
	decodeData(t, canPlay.Data, &play)
	if !play.CanPlaySession {
		t.Fatal("canPlaySession with the creator's token = false, want true")
	}
	canPlay = gqlPost(t, ts.URL, `query($id: ID!) { canPlaySession(id:$id) }`, map[string]any{"id": s.ID})
	decodeData(t, canPlay.Data, &play)
	if play.CanPlaySession {
		t.Fatal("canPlaySession without a token = true, want false")
	}

	deleted := gqlPost(t, ts.URL, `mutation($id: ID!, $tok: String!) { deleteSession(id:$id, ownerToken:$tok) { message } }`, map[string]any{"id": s.ID, "tok": s.OwnerToken})
	if len(deleted.Errors) > 0 {
		t.Fatalf("delete with token errors: %+v", deleted.Errors)
	}
}

// A signed-in creator drives with their login alone, and another signed-in
// player still cannot.
func TestGraphQL_SignedInCreatorNeedsNoToken(t *testing.T) {
	url := newTestGraphQLServerAt(t, "../maps", "")
	postAs := func(accountID, query string, vars map[string]any) gqlResp {
		body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
		req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if accountID != "" {
			req.Header.Set("Authorization", "Bearer "+accountID)
		}
		return doGQL(t, req)
	}

	create := postAs("alice", `mutation { createSession(mapID:"easy", fogEnabled:false) { id ownerToken } }`, nil)
	if len(create.Errors) > 0 {
		t.Fatalf("create errors: %+v", create.Errors)
	}
	var out struct {
		CreateSession createdSession `json:"createSession"`
	}
	decodeData(t, create.Data, &out)
	sid := out.CreateSession.ID

	if got := postAs("alice", `mutation($id: ID!) { move(sessionID:$id, direction:UP) { success } }`, map[string]any{"id": sid}); len(got.Errors) > 0 {
		t.Fatalf("owner move errors: %+v", got.Errors)
	}
	got := postAs("bob", `mutation($id: ID!) { move(sessionID:$id, direction:UP) { success } }`, map[string]any{"id": sid})
	if len(got.Errors) == 0 || got.Errors[0].Extensions["code"] != "FORBIDDEN" {
		t.Fatalf("another account's move = %+v, want FORBIDDEN", got)
	}
}
