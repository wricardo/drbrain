package account

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/wricardo/drbrain/platform/errs"
)

func (s *Service) maxAccessKeys() int {
	if s.opts.MaxAccessKeys > 0 {
		return s.opts.MaxAccessKeys
	}
	return DefaultMaxAccessKeys
}

func newAccessKeyMaterial() (id, raw string, err error) {
	var idBytes [12]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		return "", "", fmt.Errorf("generate access key id: %w", err)
	}
	var tokenBytes [accessKeyBytes]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return "", "", fmt.Errorf("generate access key: %w", err)
	}
	return hex.EncodeToString(idBytes[:]), accessKeyPrefix + base64.RawURLEncoding.EncodeToString(tokenBytes[:]), nil
}

// CreateAccessKey mints an access key for accountID and returns it with the
// raw token. The raw token is never stored and cannot be retrieved again.
func (s *Service) CreateAccessKey(accountID, name string, expiresAt *time.Time) (AccessKey, string, error) {
	if accountID == "" {
		return AccessKey{}, "", errs.Errorf(errs.CodeUnauthenticated, "sign in first")
	}
	if s.keys == nil {
		return AccessKey{}, "", errAccountsOff()
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return AccessKey{}, "", errs.Errorf(errs.CodeInvalidArgument, "name is required")
	}
	if len(name) > MaxAccessKeyNameLen {
		return AccessKey{}, "", errs.Errorf(errs.CodeInvalidArgument, "name is too long")
	}
	var expiry *time.Time
	if expiresAt != nil {
		t := expiresAt.UTC()
		if !t.After(s.now()) {
			return AccessKey{}, "", errs.Errorf(errs.CodeInvalidArgument, "expiresAt must be in the future")
		}
		expiry = &t
	}
	if s.keys.CountAccessKeys(accountID) >= s.maxAccessKeys() {
		return AccessKey{}, "", errs.Errorf(errs.CodeLimit, "too many access keys")
	}
	id, raw, err := newAccessKeyMaterial()
	if err != nil {
		return AccessKey{}, "", err
	}
	k := AccessKey{
		ID:        id,
		AccountID: accountID,
		Name:      name,
		Prefix:    raw[:accessKeyPrefixLen],
		TokenHash: HashToken(raw),
		CreatedAt: s.now().UTC(),
		ExpiresAt: expiry,
	}
	if err := s.keys.CreateAccessKey(k); err != nil {
		return AccessKey{}, "", err
	}
	return k, raw, nil
}

// ListAccessKeys returns accountID's keys, newest first.
func (s *Service) ListAccessKeys(accountID string) ([]AccessKey, error) {
	if accountID == "" {
		return nil, errs.Errorf(errs.CodeUnauthenticated, "sign in first")
	}
	if s.keys == nil {
		return nil, errAccountsOff()
	}
	return s.keys.ListAccessKeys(accountID)
}

// RevokeAccessKey deletes one of accountID's keys. A key owned by another
// account is reported as not found.
func (s *Service) RevokeAccessKey(accountID, id string) error {
	if accountID == "" {
		return errs.Errorf(errs.CodeUnauthenticated, "sign in first")
	}
	if s.keys == nil {
		return errAccountsOff()
	}
	deleted, err := s.keys.DeleteAccessKey(accountID, id)
	if err != nil {
		return err
	}
	if !deleted {
		return errs.Errorf(errs.CodeNotFound, "access key not found")
	}
	return nil
}

// AuthenticateAccessKey resolves a raw access key to its account. Revoked,
// expired, unknown, and deleted-account keys all return false.
func (s *Service) AuthenticateAccessKey(raw string) (Account, bool) {
	if s.keys == nil || raw == "" || !strings.HasPrefix(raw, accessKeyPrefix) {
		return Account{}, false
	}
	key, ok := s.keys.GetAccessKey(HashToken(raw))
	if !ok {
		return Account{}, false
	}
	now := s.now()
	if key.ExpiresAt != nil && !now.Before(*key.ExpiresAt) {
		return Account{}, false
	}
	acct, ok := s.Lookup(key.AccountID)
	if !ok {
		return Account{}, false
	}
	if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= accessKeyTouchEvery {
		_ = s.keys.TouchAccessKey(key.ID, now.UTC())
	}
	return acct, true
}
