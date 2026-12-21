package endusers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"app/models"
	"app/tursodb"
)

// AuthCodeTTL is how long the one-time code an OAuth sign-in hands back to
// the app stays valid.
const AuthCodeTTL = 5 * time.Minute

// ErrEmailNotVerified means a provider didn't vouch for the user's email
// address, so it can neither start an account nor be linked to one.
var ErrEmailNotVerified = errors.New("the provider did not return a verified email address")

// Identity is who a provider says the user is.
type Identity struct {
	Provider       string
	ProviderUserID string
	Email          string
	EmailVerified  bool
	Data           map[string]any
}

// SignInWithIdentity returns the user an identity belongs to. An identity
// seen before signs in its user. A new one is linked to the user with the
// same email address, but only when the provider verified that address;
// since Tidepool never verified the address of a password sign-up, linking
// removes that password and ends its sessions, so whoever chose it can't keep
// using the account. Otherwise a new user is created without a password.
func SignInWithIdentity(ctx context.Context, db *tursodb.DB, id Identity) (User, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return User{}, err
	}
	raw, err := json.Marshal(orEmpty(id.Data))
	if err != nil {
		return User{}, err
	}
	email := strings.ToLower(strings.TrimSpace(id.Email))

	for range 2 {
		var userID string
		err := db.SQL.QueryRowContext(ctx, `SELECT user_id FROM _tp_identities WHERE provider = ? AND provider_user_id = ?`, id.Provider, id.ProviderUserID).Scan(&userID)
		if err == nil {
			u, err := Find(ctx, db, userID)
			if errors.Is(err, tursodb.ErrNotFound) {
				db.SQL.ExecContext(ctx, `DELETE FROM _tp_identities WHERE user_id = ?`, userID)
				continue
			}
			if err != nil {
				return User{}, err
			}
			at := now()
			if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_identities SET email = ?, data = ?, last_sign_in_at = ? WHERE provider = ? AND provider_user_id = ?`,
				email, string(raw), at, id.Provider, id.ProviderUserID); err != nil {
				return User{}, err
			}
			return touch(ctx, db, u.ID, at)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return User{}, err
		}

		if email == "" || !id.EmailVerified {
			return User{}, ErrEmailNotVerified
		}
		u, err := byEmail(ctx, db, email)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if u, err = createPasswordless(ctx, db, email, raw); err != nil {
				return User{}, err
			}
		case err != nil:
			return User{}, err
		default:
			if err := dropPassword(ctx, db, u.ID); err != nil {
				return User{}, err
			}
		}

		at := now()
		_, err = db.SQL.ExecContext(ctx, `INSERT INTO _tp_identities (id, user_id, provider, provider_user_id, email, data, created_at, last_sign_in_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			uuid.NewString(), u.ID, id.Provider, id.ProviderUserID, email, string(raw), at, at)
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			continue // a concurrent sign-in linked it first
		}
		if err != nil {
			return User{}, err
		}
		return touch(ctx, db, u.ID, at)
	}
	return User{}, errors.New("the identity changed while signing in; try again")
}

// Providers returns the providers each user has signed in with.
func Providers(ctx context.Context, db *tursodb.DB) (map[string][]string, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return nil, err
	}
	rows, err := db.SQL.QueryContext(ctx, `SELECT user_id, provider FROM _tp_identities ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var user, provider string
		if err := rows.Scan(&user, &provider); err != nil {
			return nil, err
		}
		out[user] = append(out[user], provider)
	}
	return out, rows.Err()
}

// IssueAuthCode returns a one-time code for the user that ExchangeAuthCode
// turns into a session, given the verifier of the PKCE challenge.
func IssueAuthCode(ctx context.Context, db *tursodb.DB, userID, challenge string) (string, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return "", err
	}
	b := make([]byte, 32)
	rand.Read(b)
	code := base64.RawURLEncoding.EncodeToString(b)
	t := time.Now()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO _tp_auth_codes (code_hash, user_id, challenge, expires_at) VALUES (?, ?, ?, ?)`,
		hashCode(code), userID, challenge, stamp(t.Add(AuthCodeTTL)))
	if err != nil {
		return "", err
	}
	if b[0] < 16 {
		db.SQL.ExecContext(ctx, `DELETE FROM _tp_auth_codes WHERE expires_at < ?`, stamp(t))
	}
	return code, nil
}

// ExchangeAuthCode signs in the user a code was issued for. Each code works
// once, within AuthCodeTTL, and only with the verifier of its challenge.
func ExchangeAuthCode(ctx context.Context, db *tursodb.DB, project *models.Project, code, verifier, userAgent string) (Session, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return Session{}, err
	}
	if code == "" || verifier == "" {
		return Session{}, fmt.Errorf("%w: send the auth_code from the redirect and the code_verifier you made the code_challenge from", ErrInvalidGrant)
	}
	var userID, challenge, expires string
	h := hashCode(code)
	err := db.SQL.QueryRowContext(ctx, `SELECT user_id, challenge, expires_at FROM _tp_auth_codes WHERE code_hash = ?`, h).Scan(&userID, &challenge, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, fmt.Errorf("%w: the auth code is unknown or was already used", ErrInvalidGrant)
	}
	if err != nil {
		return Session{}, err
	}
	res, err := db.SQL.ExecContext(ctx, `DELETE FROM _tp_auth_codes WHERE code_hash = ?`, h)
	if err != nil {
		return Session{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Session{}, fmt.Errorf("%w: the auth code was already used", ErrInvalidGrant)
	}
	if expires < stamp(time.Now()) {
		return Session{}, fmt.Errorf("%w: the auth code expired; sign in again", ErrInvalidGrant)
	}
	if subtle.ConstantTimeCompare([]byte(Challenge(verifier)), []byte(challenge)) != 1 {
		return Session{}, fmt.Errorf("%w: the code_verifier does not match the code_challenge", ErrInvalidGrant)
	}
	u, err := Find(ctx, db, userID)
	if errors.Is(err, tursodb.ErrNotFound) {
		return Session{}, fmt.Errorf("%w: the user no longer exists", ErrInvalidGrant)
	}
	if err != nil {
		return Session{}, err
	}
	return StartSession(ctx, db, project, u, userAgent)
}

// Challenge is the S256 PKCE challenge of a verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func createPasswordless(ctx context.Context, db *tursodb.DB, email string, data []byte) (User, error) {
	if _, err := cleanEmail(email); err != nil {
		return User{}, err
	}
	id := uuid.NewString()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO _tp_users (id, email, password_hash, data, created_at) VALUES (?, ?, '', ?, ?)`, id, email, string(data), now())
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return byEmail(ctx, db, email)
	}
	if err != nil {
		return User{}, err
	}
	return Find(ctx, db, id)
}

func dropPassword(ctx context.Context, db *tursodb.DB, userID string) error {
	res, err := db.SQL.ExecContext(ctx, `UPDATE _tp_users SET password_hash = '' WHERE id = ? AND password_hash <> ''`, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		_, err = SignOutEverywhere(ctx, db, userID, "")
	}
	return err
}

func touch(ctx context.Context, db *tursodb.DB, userID, at string) (User, error) {
	if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_users SET last_sign_in_at = ? WHERE id = ?`, at, userID); err != nil {
		return User{}, err
	}
	return Find(ctx, db, userID)
}

func deleteIdentities(ctx context.Context, db *tursodb.DB, userID string) error {
	if err := ensureIdentities(ctx, db); err != nil {
		return err
	}
	_, err := db.SQL.ExecContext(ctx, `DELETE FROM _tp_identities WHERE user_id = ?`, userID)
	return err
}

func orEmpty(data map[string]any) map[string]any {
	if data == nil {
		return map[string]any{}
	}
	return data
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

var identitiesEnsured sync.Map

func ensureIdentities(ctx context.Context, db *tursodb.DB) error {
	if _, ok := identitiesEnsured.Load(db); ok {
		return nil
	}
	if err := ensureTable(ctx, db); err != nil {
		return err
	}
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS _tp_identities (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  provider TEXT NOT NULL,
  provider_user_id TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  last_sign_in_at TEXT,
  UNIQUE (provider, provider_user_id)
)`,
		`CREATE INDEX IF NOT EXISTS _tp_identities_user_id ON _tp_identities (user_id)`,
		`CREATE TABLE IF NOT EXISTS _tp_auth_codes (
  code_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  challenge TEXT NOT NULL,
  expires_at TEXT NOT NULL
)`,
	} {
		if _, err := db.SQL.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create identity tables: %w", err)
		}
	}
	identitiesEnsured.Store(db, true)
	return nil
}
