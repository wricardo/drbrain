package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"

	"github.com/wricardo/drbrain/platform/account"
)

// newOwnerToken returns a fresh secret and the hash to store. The secret is 32
// random bytes (256 bits) in unpadded base64url; only its SHA-256 is persisted,
// so a leaked save cannot be replayed as a credential.
func newOwnerToken() (token, hash string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generate owner token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(b[:])
	return token, account.HashToken(token), nil
}

// tokenMatches compares an owner token with a stored hash in constant time.
func tokenMatches(token, hash string) bool {
	return token != "" && hash != "" &&
		subtle.ConstantTimeCompare([]byte(account.HashToken(token)), []byte(hash)) == 1
}

// canPlay reports whether actor may change the session's state. A session
// without a stored hash was created before owner tokens and stays open; every
// session created since is gated by its owner token or owning account.
func canPlay(ownerAccountID, ownerHash string, actor SessionActor) bool {
	if ownerHash == "" {
		return true
	}
	if ownerAccountID != "" && actor.AccountID == ownerAccountID {
		return true
	}
	return tokenMatches(actor.OwnerToken, ownerHash)
}

// AuthorizeSessionEdit reports whether actor may move or reset the session.
func (s *gameServiceImpl) AuthorizeSessionEdit(_ context.Context, sessionID string, actor SessionActor) error {
	sess, err := s.sessions.Get(sessionID)
	if err != nil {
		return fmt.Errorf("session not found: %w", err)
	}
	if canPlay(sess.OwnerAccountID, sess.OwnerHash, actor) {
		return nil
	}
	return fmt.Errorf("%w: this run belongs to whoever created it; pass its owner token or sign in to the owning account", ErrSessionForbidden)
}

// AuthorizeSessionChange reports whether actor may rename or delete the
// session. It uses the same proof as AuthorizeSessionEdit: a session has one
// creator, and only that creator may change it.
func (s *gameServiceImpl) AuthorizeSessionChange(ctx context.Context, sessionID string, actor SessionActor) error {
	return s.AuthorizeSessionEdit(ctx, sessionID, actor)
}
