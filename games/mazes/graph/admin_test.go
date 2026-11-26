package graph

import (
	"context"
	"testing"

	"github.com/wricardo/drbrain/games/mazes/game/engine"
	"github.com/wricardo/drbrain/games/mazes/game/service"
)

// DeleteSession is the admin session delete: NOT_FOUND when the id exists in
// neither memory nor storage, so the resolver can make it idempotent.
func (f *fakeService) DeleteSession(id string) error {
	if f.err != nil {
		return f.err
	}
	if _, ok := f.sessions[id]; !ok {
		return service.Errorf(service.CodeNotFound, "session %q not found", id)
	}
	delete(f.sessions, id)
	return nil
}

func (f *fakeService) RenameSession(id, name string) (*service.Session, error) {
	s, err := f.GetSession(id)
	if err != nil {
		return nil, err
	}
	s.DisplayName = name
	if f.sessions != nil {
		f.sessions[id] = s
	}
	return s, nil
}

// TestAdminKeyArgumentGate covers the admin(key) argument path, which must use
// the same policy as the X-Admin-Key header.
func TestAdminKeyArgumentGate(t *testing.T) {
	cases := []struct {
		name     string
		key      string
		adminKey string
		wantCode string
	}{
		{"no key configured", "", "", service.CodeForbidden},
		{"key configured, wrong key", "nope", "secret", service.CodeForbidden},
		{"key configured, correct key", "secret", "secret", ""},
		{"key is prefix of configured", "secre", "secret", service.CodeForbidden},
		{"configured is prefix of key", "secret-and-more", "secret", service.CodeForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ADMIN_API_KEY", tc.adminKey)
			m := &mutationResolver{&Resolver{Service: &fakeService{}}}
			_, err := m.Admin(context.Background(), tc.key)
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("admin: unexpected error %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("admin: expected %s error, got none", tc.wantCode)
			}
			if got := codeOf(t, err); got != tc.wantCode {
				t.Fatalf("admin: code = %q, want %q", got, tc.wantCode)
			}
		})
	}
}

// TestAdminSessionActions exercises delete (idempotent) and rename through the
// admin object, with no owner token and no signed-in viewer.
func TestAdminSessionActions(t *testing.T) {
	t.Setenv("ADMIN_API_KEY", "secret")
	fs := &fakeService{
		maps: map[string]*engine.Map{"m1": mustMap(t, "m1")},
		sessions: map[string]*service.Session{
			"0000000000000001": {ID: "0000000000000001", MapID: "m1", Map: mustMap(t, "0000000000000001"), DisplayName: "one"},
			"0000000000000002": {ID: "0000000000000002", MapID: "m1", Map: mustMap(t, "0000000000000002"), DisplayName: "old"},
		},
	}
	r := &Resolver{Service: fs}
	ctx := context.Background()

	if _, err := (&mutationResolver{r}).Admin(ctx, "secret"); err != nil {
		t.Fatalf("admin: %v", err)
	}
	admin := &adminResolver{r}

	if ok, err := admin.DeleteSession(ctx, nil, "0000000000000001"); err != nil || !ok {
		t.Fatalf("delete existing = %v, %v", ok, err)
	}
	if _, ok := fs.sessions["0000000000000001"]; ok {
		t.Fatal("session s1 still present after admin delete")
	}
	// A rejected owner check does not exist here: a missing id is success.
	if ok, err := admin.DeleteSession(ctx, nil, "ffffffffffffffff"); err != nil || !ok {
		t.Fatalf("delete missing = %v, %v", ok, err)
	}
	// Malformed ids are rejected, not silently treated as missing.
	if _, err := admin.DeleteSession(ctx, nil, "bad/id"); err == nil || codeOf(t, err) != service.CodeInvalidArgument {
		t.Fatalf("delete invalid id error = %v", err)
	}

	s, err := admin.RenameSession(ctx, nil, "0000000000000002", "new name")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if s == nil || s.DisplayName != "new name" {
		t.Fatalf("rename returned %+v", s)
	}
	if fs.sessions["0000000000000002"].DisplayName != "new name" {
		t.Fatal("rename did not persist to the session")
	}
}
