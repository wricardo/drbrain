package account

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wricardo/drbrain/platform/errs"
)

func wantAccessKeyCode(t *testing.T, err error, code string) {
	t.Helper()
	var se *errs.Error
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestCreateAccessKeyAndAuthenticate(t *testing.T) {
	repo := newFakeRepo(acct(id1, "otter", "google", "u1"))
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := New(Options{Store: repo, Now: func() time.Time { return now }})

	k, raw, err := s.CreateAccessKey(id1, "laptop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "drb_ak_") || len(raw) != 50 {
		t.Fatalf("raw key = %q (len %d), want drb_ak_ + 43 chars", raw, len(raw))
	}
	if k.Prefix != raw[:13] {
		t.Errorf("Prefix = %q, want %q", k.Prefix, raw[:13])
	}
	if k.TokenHash != HashToken(raw) {
		t.Errorf("TokenHash = %q, want %q", k.TokenHash, HashToken(raw))
	}
	if k.AccountID != id1 || k.Name != "laptop" || !k.CreatedAt.Equal(now) || k.ExpiresAt != nil {
		t.Errorf("key = %+v", k)
	}
	stored, ok := repo.GetAccessKey(HashToken(raw))
	if !ok || stored.TokenHash != HashToken(raw) {
		t.Fatalf("stored key = %+v, %v", stored, ok)
	}
	if strings.Contains(stored.TokenHash, raw) {
		t.Error("raw key was stored")
	}
	list, err := s.ListAccessKeys(id1)
	if err != nil || len(list) != 1 || list[0].ID != k.ID {
		t.Fatalf("ListAccessKeys = %+v, %v", list, err)
	}
	got, ok := s.AuthenticateAccessKey(raw)
	if !ok || got.ID != id1 {
		t.Fatalf("AuthenticateAccessKey = %+v, %v", got, ok)
	}
	updated, _ := repo.GetAccessKey(HashToken(raw))
	if updated.LastUsedAt == nil || !updated.LastUsedAt.Equal(now) {
		t.Errorf("LastUsedAt = %v, want %v", updated.LastUsedAt, now)
	}
	if _, ok := s.AuthenticateAccessKey("drb_ak_unknown"); ok {
		t.Error("unknown key authenticated")
	}
	if _, ok := s.AuthenticateAccessKey("not-a-key"); ok {
		t.Error("wrong-prefix key authenticated")
	}
}

func TestCreateAccessKeyExpiry(t *testing.T) {
	repo := newFakeRepo(acct(id1, "otter", "google", "u1"))
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := New(Options{Store: repo, Now: func() time.Time { return now }})

	expires := now.Add(time.Hour)
	k, raw, err := s.CreateAccessKey(id1, "temporary", &expires)
	if err != nil {
		t.Fatal(err)
	}
	if k.ExpiresAt == nil || !k.ExpiresAt.Equal(expires) {
		t.Fatalf("ExpiresAt = %v, want %v", k.ExpiresAt, expires)
	}
	if _, ok := s.AuthenticateAccessKey(raw); !ok {
		t.Fatal("key rejected before expiry")
	}
	now = expires
	if _, ok := s.AuthenticateAccessKey(raw); ok {
		t.Error("key accepted at expiry")
	}

	past := now.Add(-time.Hour)
	before := len(repo.keys)
	if _, _, err := s.CreateAccessKey(id1, "past", &past); err == nil {
		t.Fatal("past expiry accepted")
	} else {
		wantAccessKeyCode(t, err, errs.CodeInvalidArgument)
	}
	if len(repo.keys) != before {
		t.Error("rejected key was stored")
	}
}

func TestCreateAccessKeyValidationAndLimit(t *testing.T) {
	repo := newFakeRepo(acct(id1, "otter", "google", "u1"))
	s := New(Options{Store: repo, MaxAccessKeys: 1})

	for _, name := range []string{"", "   ", strings.Repeat("a", MaxAccessKeyNameLen+1)} {
		if _, _, err := s.CreateAccessKey(id1, name, nil); err == nil {
			t.Errorf("name %q accepted", name)
		} else {
			wantAccessKeyCode(t, err, errs.CodeInvalidArgument)
		}
	}
	if _, _, err := s.CreateAccessKey(id1, "first", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateAccessKey(id1, "second", nil); err == nil {
		t.Fatal("second key accepted past limit")
	} else {
		wantAccessKeyCode(t, err, errs.CodeLimit)
	}
}

func TestRevokeAccessKeyOwnership(t *testing.T) {
	repo := newFakeRepo(
		acct(id1, "otter", "google", "u1"),
		acct(id2, "fox", "github", "u2"),
	)
	s := New(Options{Store: repo})
	k, raw, err := s.CreateAccessKey(id1, "laptop", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RevokeAccessKey(id2, k.ID); err == nil {
		t.Fatal("other account revoked key")
	} else {
		wantAccessKeyCode(t, err, errs.CodeNotFound)
	}
	if _, ok := s.AuthenticateAccessKey(raw); !ok {
		t.Fatal("key stopped working after failed revoke")
	}
	if err := s.RevokeAccessKey(id1, k.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.AuthenticateAccessKey(raw); ok {
		t.Error("revoked key authenticated")
	}
	if err := s.RevokeAccessKey(id1, k.ID); err == nil {
		t.Fatal("revoke succeeded twice")
	} else {
		wantAccessKeyCode(t, err, errs.CodeNotFound)
	}
}
