package account

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/wricardo/drbrain/platform/errs"
	"github.com/wricardo/drbrain/platform/pgdb"
)

// PostgresStore implements Repository on the accounts table. The database
// enforces what the file store enforces in Go:
//
//   - handles are unique ignoring case (unique index on lower(handle));
//   - a provider identity belongs to one account (unique index);
//   - deleting an account leaves its sessions as guest rows (ON DELETE SET NULL
//     on sessions.account_id).
type PostgresStore struct {
	pool *pgxpool.Pool
}

var (
	_ Repository          = (*PostgresStore)(nil)
	_ AccessKeyRepository = (*PostgresStore)(nil)
)

// NewPostgresStore uses an already opened and migrated pool (pgdb.Open).
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

// Index names from migrations/001_init.sql.
const (
	handleIndex   = "accounts_handle_key"
	identityIndex = "accounts_identity_key"
)

func queryCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), pgdb.QueryTimeout)
}

const accountColumns = `id, provider, provider_user_id, handle, display_name, profile_public,
       created_at, handle_changed_at, password_hash`

func scanAccount(row pgx.Row) (Account, error) {
	var a Account
	var changed *time.Time
	if err := row.Scan(&a.ID, &a.Provider, &a.ProviderUserID, &a.Handle, &a.DisplayName, &a.ProfilePublic,
		&a.CreatedAt, &changed, &a.PasswordHash); err != nil {
		return Account{}, err
	}
	// The driver returns local time; the file format and the API use UTC.
	a.CreatedAt = a.CreatedAt.UTC()
	if changed != nil {
		a.HandleChangedAt = changed.UTC()
	}
	if strings.TrimSpace(a.DisplayName) == "" {
		a.DisplayName = a.Handle
	}
	return a, nil
}

// nullTime stores the zero time as NULL.
func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// uniqueErr maps a unique violation to the service's sentinel errors.
func uniqueErr(err error) error {
	switch pgdb.Constraint(err) {
	case handleIndex:
		return ErrHandleTaken
	case identityIndex:
		return ErrIdentityExists
	}
	return err
}

// Create stores a new account. The handle and the provider identity must both be unused.
func (s *PostgresStore) Create(a Account) error {
	if !idRE.MatchString(a.ID) {
		return ErrInvalidID
	}
	a.Handle = strings.ToLower(a.Handle)
	if !handleRE.MatchString(a.Handle) || !providerRE.MatchString(a.Provider) || a.ProviderUserID == "" {
		return errors.New("account: invalid handle or identity")
	}
	c, cancel := queryCtx()
	defer cancel()
	_, err := s.pool.Exec(c, `
INSERT INTO accounts (id, provider, provider_user_id, handle, display_name, profile_public, created_at, handle_changed_at, password_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		a.ID, a.Provider, a.ProviderUserID, a.Handle, a.DisplayName, a.ProfilePublic, a.CreatedAt, nullTime(a.HandleChangedAt), a.PasswordHash)
	if err != nil {
		if mapped := uniqueErr(err); mapped != err {
			return mapped
		}
		if pgdb.Constraint(err) != "" {
			return fmt.Errorf("account %s already exists", a.ID)
		}
		return fmt.Errorf("create account: %w", err)
	}
	return nil
}

func (s *PostgresStore) one(where string, args ...any) (Account, bool) {
	c, cancel := queryCtx()
	defer cancel()
	a, err := scanAccount(s.pool.QueryRow(c, `SELECT `+accountColumns+` FROM accounts WHERE `+where, args...))
	if err != nil {
		return Account{}, false
	}
	return a, true
}

// Get returns an account by id.
func (s *PostgresStore) Get(id string) (Account, bool) {
	if !idRE.MatchString(id) {
		return Account{}, false
	}
	return s.one(`id = $1`, id)
}

// ByIdentity returns the account of a provider identity.
func (s *PostgresStore) ByIdentity(provider, providerUserID string) (Account, bool) {
	return s.one(`provider = $1 AND provider_user_id = $2`, provider, providerUserID)
}

// ByHandle returns the account with the handle (compared case-insensitively).
func (s *PostgresStore) ByHandle(handle string) (Account, bool) {
	return s.one(`lower(handle) = $1`, strings.ToLower(handle))
}

// Count returns the number of accounts.
func (s *PostgresStore) Count() int {
	c, cancel := queryCtx()
	defer cancel()
	var n int
	if err := s.pool.QueryRow(c, `SELECT count(*) FROM accounts`).Scan(&n); err != nil {
		return 0
	}
	return n
}

// Update applies fn to a copy of the account and stores the result. The row is
// locked for the read-modify-write, so two updates of one account never lose
// each other's changes. The identity and id cannot be changed.
func (s *PostgresStore) Update(id string, fn func(*Account) error) (Account, error) {
	c, cancel := queryCtx()
	defer cancel()
	tx, err := s.pool.Begin(c)
	if err != nil {
		return Account{}, fmt.Errorf("update account: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	cur, err := scanAccount(tx.QueryRow(c, `SELECT `+accountColumns+` FROM accounts WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		if pgdb.IsNoRows(err) {
			return Account{}, errs.Errorf(errs.CodeNotFound, "account not found")
		}
		return Account{}, fmt.Errorf("update account: %w", err)
	}
	next := cur
	if err := fn(&next); err != nil {
		return Account{}, err
	}
	next.ID, next.Provider, next.ProviderUserID, next.CreatedAt = cur.ID, cur.Provider, cur.ProviderUserID, cur.CreatedAt
	next.Handle = strings.ToLower(next.Handle)
	if !handleRE.MatchString(next.Handle) {
		return Account{}, errors.New("account: invalid handle")
	}
	if _, err := tx.Exec(c, `
UPDATE accounts SET handle = $2, display_name = $3, profile_public = $4, handle_changed_at = $5, password_hash = $6
WHERE id = $1`, id, next.Handle, next.DisplayName, next.ProfilePublic, nullTime(next.HandleChangedAt), next.PasswordHash); err != nil {
		if mapped := uniqueErr(err); mapped != err {
			return Account{}, mapped
		}
		return Account{}, fmt.Errorf("update account: %w", err)
	}
	if err := tx.Commit(c); err != nil {
		return Account{}, fmt.Errorf("update account: %w", err)
	}
	return next, nil
}

// Delete removes the account; its logins go with it and its sessions become guest rows.
func (s *PostgresStore) Delete(id string) error {
	if !idRE.MatchString(id) {
		return ErrInvalidID
	}
	c, cancel := queryCtx()
	defer cancel()
	tag, err := s.pool.Exec(c, `DELETE FROM accounts WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errs.Errorf(errs.CodeNotFound, "account not found")
	}
	return nil
}

const accessKeyColumns = `id, account_id, name, prefix, token_hash, created_at, expires_at, last_used_at`

func scanAccessKey(row pgx.Row) (AccessKey, error) {
	var k AccessKey
	var expires, lastUsed *time.Time
	if err := row.Scan(&k.ID, &k.AccountID, &k.Name, &k.Prefix, &k.TokenHash,
		&k.CreatedAt, &expires, &lastUsed); err != nil {
		return AccessKey{}, err
	}
	k.CreatedAt = k.CreatedAt.UTC()
	if expires != nil {
		t := expires.UTC()
		k.ExpiresAt = &t
	}
	if lastUsed != nil {
		t := lastUsed.UTC()
		k.LastUsedAt = &t
	}
	return k, nil
}

// CreateAccessKey stores a new access key.
func (s *PostgresStore) CreateAccessKey(k AccessKey) error {
	c, cancel := queryCtx()
	defer cancel()
	var expires, lastUsed any
	if k.ExpiresAt != nil {
		expires = *k.ExpiresAt
	}
	if k.LastUsedAt != nil {
		lastUsed = *k.LastUsedAt
	}
	_, err := s.pool.Exec(c, `
INSERT INTO account_access_keys (id, account_id, name, prefix, token_hash, created_at, expires_at, last_used_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		k.ID, k.AccountID, k.Name, k.Prefix, k.TokenHash, k.CreatedAt, expires, lastUsed)
	if err != nil {
		return fmt.Errorf("create access key: %w", err)
	}
	return nil
}

// GetAccessKey looks up an access key by its token hash.
func (s *PostgresStore) GetAccessKey(tokenHash string) (AccessKey, bool) {
	c, cancel := queryCtx()
	defer cancel()
	k, err := scanAccessKey(s.pool.QueryRow(c, `SELECT `+accessKeyColumns+` FROM account_access_keys WHERE token_hash = $1`, tokenHash))
	if err != nil {
		if pgdb.IsNoRows(err) {
			return AccessKey{}, false
		}
		return AccessKey{}, false
	}
	return k, true
}

// ListAccessKeys returns an account's access keys, newest first.
func (s *PostgresStore) ListAccessKeys(accountID string) ([]AccessKey, error) {
	c, cancel := queryCtx()
	defer cancel()
	rows, err := s.pool.Query(c, `SELECT `+accessKeyColumns+` FROM account_access_keys WHERE account_id = $1 ORDER BY created_at DESC, id DESC`, accountID)
	if err != nil {
		return nil, fmt.Errorf("list access keys: %w", err)
	}
	defer rows.Close()
	out := []AccessKey{}
	for rows.Next() {
		k, err := scanAccessKey(rows)
		if err != nil {
			return nil, fmt.Errorf("list access keys: %w", err)
		}
		out = append(out, k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list access keys: %w", err)
	}
	return out, nil
}

// TouchAccessKey records when a key was last used for authentication.
func (s *PostgresStore) TouchAccessKey(id string, at time.Time) error {
	c, cancel := queryCtx()
	defer cancel()
	if _, err := s.pool.Exec(c, `UPDATE account_access_keys SET last_used_at = $2 WHERE id = $1`, id, at); err != nil {
		return fmt.Errorf("touch access key: %w", err)
	}
	return nil
}

// DeleteAccessKey removes one of the account's access keys.
func (s *PostgresStore) DeleteAccessKey(accountID, id string) (bool, error) {
	c, cancel := queryCtx()
	defer cancel()
	tag, err := s.pool.Exec(c, `DELETE FROM account_access_keys WHERE id = $1 AND account_id = $2`, id, accountID)
	if err != nil {
		return false, fmt.Errorf("delete access key: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// CountAccessKeys returns how many access keys an account has.
func (s *PostgresStore) CountAccessKeys(accountID string) int {
	c, cancel := queryCtx()
	defer cancel()
	var n int
	if err := s.pool.QueryRow(c, `SELECT count(*) FROM account_access_keys WHERE account_id = $1`, accountID).Scan(&n); err != nil {
		return 0
	}
	return n
}

// Accounts returns every account (with password hashes), oldest first. It is
// for the JSON export; the service never calls it.
func (s *PostgresStore) Accounts() ([]Account, error) {
	c, cancel := queryCtx()
	defer cancel()
	rows, err := s.pool.Query(c, `SELECT `+accountColumns+` FROM accounts ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("list accounts: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
