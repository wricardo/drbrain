package graph

import (
	"context"
	"testing"

	"github.com/wricardo/drbrain/games/motor/game/engine"
	"github.com/wricardo/drbrain/games/motor/game/service"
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

func (f *fakeService) Pause(id string) (*service.Session, error) {
	s, err := f.GetSession(id)
	if err != nil {
		return nil, err
	}
	s.Playing = false
	if f.sessions != nil {
		f.sessions[id] = s
	}
	return s, nil
}

// TestAdminKeyArgumentGate covers the admin(key) argument path against the
// Resolver.AdminPolicy the header gate uses.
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
			r := &Resolver{AdminPolicy: Admin{Key: tc.adminKey}}
			m := &mutationResolver{r}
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

// TestAdminSessionActions exercises delete (idempotent) and pause through the
// admin object, with no owner token and no signed-in viewer.
func TestAdminSessionActions(t *testing.T) {
	fs := &fakeService{
		maps: map[string]*engine.Map{"m1": mustMap(t, "m1")},
		sessions: map[string]*service.Session{
			"0000000000000001": {ID: "0000000000000001", MapID: "m1", Playing: true},
			"0000000000000002": {ID: "0000000000000002", MapID: "m1", Playing: true},
		},
	}
	r := &Resolver{Service: fs, AdminPolicy: Admin{Key: "secret"}}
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
	if ok, err := admin.DeleteSession(ctx, nil, "ffffffffffffffff"); err != nil || !ok {
		t.Fatalf("delete missing = %v, %v", ok, err)
	}
	// Malformed ids are rejected, not silently treated as missing.
	if _, err := admin.DeleteSession(ctx, nil, "bad/id"); err == nil || codeOf(t, err) != service.CodeInvalidArgument {
		t.Fatalf("delete invalid id error = %v", err)
	}

	s, err := admin.PauseSession(ctx, nil, "0000000000000002")
	if err != nil {
		t.Fatalf("pause: %v", err)
	}
	if s == nil || s.Playing {
		t.Fatalf("pause returned %+v", s)
	}
	if fs.sessions["0000000000000002"].Playing {
		t.Fatal("pause did not stop the session")
	}
	// Pausing a missing session is NOT_FOUND, unlike delete's idempotency.
	if _, err := admin.PauseSession(ctx, nil, "ffffffffffffffff"); err == nil || codeOf(t, err) != service.CodeNotFound {
		t.Fatalf("pause missing error = %v", err)
	}
}
