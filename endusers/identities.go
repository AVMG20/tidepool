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
	"slices"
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

var (
	// ErrEmailNotVerified means a provider didn't vouch for the user's
	// email address, so it can't start an account.
	ErrEmailNotVerified = errors.New("the provider did not return a verified email address")

	// ErrAccountExists means an OAuth sign-in's email belongs to an account
	// it may not join on its own: the account has a password, or the
	// provider isn't trusted to vouch for emails. Its owner signs in the
	// usual way and connects the provider from there (LinkIdentity).
	ErrAccountExists = errors.New("an account with this email address already exists; sign in to it, then connect this provider from your account")

	// ErrIdentityTaken means the provider account is connected to another user.
	ErrIdentityTaken = errors.New("this provider account is already connected to another user")
)

// Identity is who a provider says the user is. TrustEmail says whether the
// connection is trusted to vouch for email addresses, so a verified email
// can confirm the user's and join an OAuth-only account that has it.
type Identity struct {
	Provider       string
	ProviderUserID string
	Email          string
	EmailVerified  bool
	TrustEmail     bool
	Data           map[string]any
}

// confirmsEmail reports whether the identity confirms the email address.
func (id Identity) confirmsEmail(email string) bool {
	return id.TrustEmail && id.EmailVerified && email != "" && strings.EqualFold(strings.TrimSpace(id.Email), email)
}

// LinkedIdentity is a provider a user can sign in with.
type LinkedIdentity struct {
	Provider     string  `json:"provider"`
	Email        string  `json:"email"`
	CreatedAt    string  `json:"created_at"`
	LastSignInAt *string `json:"last_sign_in_at"`
}

// SignInWithIdentity returns the user an identity belongs to. An identity
// seen before signs in its user. A new one needs a verified email: with no
// account for it, it creates one without a password. An account that has
// the email joins the identity only when it has no password (it signs in
// with other providers only), its email was confirmed (by a trusted
// provider), and this provider is trusted with emails; otherwise it's
// ErrAccountExists. An unconfirmed account was made by a connection that
// isn't trusted with emails, so whoever made it may not own the address. A password account never gets an
// identity by email alone: Tidepool doesn't verify the emails of password
// sign-ups, so whoever registered first could be anyone. Its owner signs
// in and connects the provider with LinkIdentity.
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
		userID, err := identityOwner(ctx, db, id)
		if err == nil {
			u, err := Find(ctx, db, userID)
			if errors.Is(err, tursodb.ErrNotFound) {
				db.SQL.ExecContext(ctx, `DELETE FROM _tp_identities WHERE user_id = ?`, userID)
				continue
			}
			if err != nil {
				return User{}, err
			}
			return signInIdentity(ctx, db, u, id, raw)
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
			u, err = createPasswordless(ctx, db, email, id, raw)
			if err != nil && strings.Contains(err.Error(), "UNIQUE") {
				continue // a concurrent sign-up took the email: check that account
			}
			if err != nil {
				return User{}, err
			}
		case err != nil:
			return User{}, err
		case u.HasPassword || !id.TrustEmail || u.EmailConfirmedAt == nil:
			return User{}, ErrAccountExists
		}

		if err := addIdentity(ctx, db, u.ID, id, email, raw); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				continue // a concurrent sign-in linked it first
			}
			return User{}, err
		}
		return signInIdentity(ctx, db, u, id, raw)
	}
	return User{}, errors.New("the identity changed while signing in; try again")
}

// LinkIdentity connects a provider account to a signed-in user, whatever
// its email, so they can sign in with it too. A user connects one account
// per provider.
func LinkIdentity(ctx context.Context, db *tursodb.DB, userID string, id Identity) (User, error) {
	u, linked, err := checkLink(ctx, db, userID, id)
	if err != nil {
		return User{}, err
	}
	raw, err := json.Marshal(orEmpty(id.Data))
	if err != nil {
		return User{}, err
	}
	if !linked {
		if err := addIdentity(ctx, db, u.ID, id, strings.ToLower(strings.TrimSpace(id.Email)), raw); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return User{}, ErrIdentityTaken
			}
			return User{}, err
		}
	}
	return signInIdentity(ctx, db, u, id, raw)
}

// IssueLinkCode is IssueAuthCode for connecting a provider to a signed-in
// user. The identity is connected only when the code is exchanged with the
// verifier of the challenge, which only the app that started connecting
// holds: someone tricked into approving another user's link URL at the
// provider connects nothing.
func IssueLinkCode(ctx context.Context, db *tursodb.DB, userID, challenge string, id Identity) (string, error) {
	if _, _, err := checkLink(ctx, db, userID, id); err != nil {
		return "", err
	}
	pending, err := json.Marshal(id)
	if err != nil {
		return "", err
	}
	return issueCode(ctx, db, userID, challenge, string(pending))
}

// checkLink returns the user to connect an identity to, and whether it
// already is connected to them.
func checkLink(ctx context.Context, db *tursodb.DB, userID string, id Identity) (User, bool, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return User{}, false, err
	}
	u, err := Find(ctx, db, userID)
	if err != nil {
		return User{}, false, err
	}
	owner, err := identityOwner(ctx, db, id)
	switch {
	case err == nil && owner != userID:
		return User{}, false, ErrIdentityTaken
	case err == nil:
		return u, true, nil
	case !errors.Is(err, sql.ErrNoRows):
		return User{}, false, err
	}
	for _, linked := range u.Identities {
		if linked.Provider == id.Provider {
			return User{}, false, fmt.Errorf("%w: you already connected a %s account; disconnect it first", tursodb.ErrInvalid, id.Provider)
		}
	}
	return u, false, nil
}

// UnlinkIdentity disconnects a provider from the user. The user must keep
// a way to sign in: a password or another provider.
func UnlinkIdentity(ctx context.Context, db *tursodb.DB, userID, provider string) (User, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return User{}, err
	}
	u, err := Find(ctx, db, userID)
	if err != nil {
		return User{}, err
	}
	if !slices.ContainsFunc(u.Identities, func(l LinkedIdentity) bool { return l.Provider == provider }) {
		return User{}, fmt.Errorf("%w: %s is not connected to this user", tursodb.ErrNotFound, provider)
	}
	// One statement checks and deletes, so concurrent unlinks can't remove
	// the last two ways in.
	res, err := db.SQL.ExecContext(ctx, `DELETE FROM _tp_identities WHERE user_id = ? AND provider = ? AND (
  EXISTS (SELECT 1 FROM _tp_users WHERE id = ? AND password_hash != '') OR
  (SELECT COUNT(*) FROM _tp_identities WHERE user_id = ?) > 1)`, userID, provider, userID, userID)
	if err != nil {
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, fmt.Errorf("%w: %s is the only way this user signs in; set a password or connect another provider first", tursodb.ErrInvalid, provider)
	}
	return Find(ctx, db, userID)
}

func identityOwner(ctx context.Context, db *tursodb.DB, id Identity) (string, error) {
	var userID string
	err := db.SQL.QueryRowContext(ctx, `SELECT user_id FROM _tp_identities WHERE provider = ? AND provider_user_id = ?`, id.Provider, id.ProviderUserID).Scan(&userID)
	return userID, err
}

func addIdentity(ctx context.Context, db *tursodb.DB, userID string, id Identity, email string, raw []byte) error {
	at := now()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO _tp_identities (id, user_id, provider, provider_user_id, email, data, created_at, last_sign_in_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), userID, id.Provider, id.ProviderUserID, email, string(raw), at, at)
	return err
}

// signInIdentity records a sign-in with an identity: its latest email and
// profile, the user's sign-in time, their email's confirmation when the
// provider vouches for it, and profile columns still empty.
func signInIdentity(ctx context.Context, db *tursodb.DB, u User, id Identity, raw []byte) (User, error) {
	at := now()
	if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_identities SET email = ?, data = ?, last_sign_in_at = ? WHERE provider = ? AND provider_user_id = ?`,
		strings.ToLower(strings.TrimSpace(id.Email)), string(raw), at, id.Provider, id.ProviderUserID); err != nil {
		return User{}, err
	}
	if u.EmailConfirmedAt == nil && id.confirmsEmail(u.Email) {
		if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_users SET email_confirmed_at = ? WHERE id = ?`, at, u.ID); err != nil {
			return User{}, err
		}
		if err := syncProfile(ctx, db, u.ID, map[string]any{"email_confirmed_at": at}); err != nil {
			return User{}, err
		}
	}
	fillFromProvider(ctx, db, u.ID, id.Data)
	return touch(ctx, db, u.ID, at)
}

// withIdentities reads the users' identities.
func withIdentities(ctx context.Context, db *tursodb.DB, users []User) error {
	if len(users) == 0 {
		return nil
	}
	if err := ensureIdentities(ctx, db); err != nil {
		return err
	}
	where, args := `user_id = ?`, []any{users[0].ID}
	if len(users) > 1 {
		where, args = `1`, nil
	}
	rows, err := db.SQL.QueryContext(ctx, `SELECT user_id, provider, email, created_at, last_sign_in_at FROM _tp_identities WHERE `+where+` ORDER BY created_at`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	index := make(map[string]int, len(users))
	for i, u := range users {
		index[u.ID] = i
		users[i].Identities = []LinkedIdentity{}
	}
	for rows.Next() {
		var userID string
		var l LinkedIdentity
		var last sql.NullString
		if err := rows.Scan(&userID, &l.Provider, &l.Email, &l.CreatedAt, &last); err != nil {
			return err
		}
		if last.Valid {
			l.LastSignInAt = &last.String
		}
		if i, ok := index[userID]; ok {
			users[i].Identities = append(users[i].Identities, l)
		}
	}
	return rows.Err()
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
	return issueCode(ctx, db, userID, challenge, "")
}

// issueCode stores a one-time code, with the identity to connect to the
// user on exchange (as JSON) when it finishes connecting a provider.
func issueCode(ctx context.Context, db *tursodb.DB, userID, challenge, link string) (string, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return "", err
	}
	b := make([]byte, 32)
	rand.Read(b)
	code := base64.RawURLEncoding.EncodeToString(b)
	t := time.Now()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO _tp_auth_codes (code_hash, user_id, challenge, expires_at, link) VALUES (?, ?, ?, ?, ?)`,
		hashCode(code), userID, challenge, stamp(t.Add(AuthCodeTTL)), link)
	if err != nil {
		return "", err
	}
	if b[0] < 16 {
		db.SQL.ExecContext(ctx, `DELETE FROM _tp_auth_codes WHERE expires_at < ?`, stamp(t))
	}
	return code, nil
}

// ExchangeAuthCode signs in the user a code was issued for, first
// connecting the provider of a code from IssueLinkCode. Each code works
// once, within AuthCodeTTL, and only with the verifier of its challenge.
func ExchangeAuthCode(ctx context.Context, db *tursodb.DB, project *models.Project, code, verifier, userAgent string) (Session, error) {
	if err := ensureIdentities(ctx, db); err != nil {
		return Session{}, err
	}
	if code == "" || verifier == "" {
		return Session{}, fmt.Errorf("%w: send the auth_code from the redirect and the code_verifier you made the code_challenge from", ErrInvalidGrant)
	}
	var userID, challenge, expires, link string
	h := hashCode(code)
	err := db.SQL.QueryRowContext(ctx, `SELECT user_id, challenge, expires_at, link FROM _tp_auth_codes WHERE code_hash = ?`, h).Scan(&userID, &challenge, &expires, &link)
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
	if link != "" {
		var id Identity
		if err := json.Unmarshal([]byte(link), &id); err != nil {
			return Session{}, err
		}
		if u, err = LinkIdentity(ctx, db, userID, id); err != nil {
			return Session{}, err
		}
	}
	return StartSession(ctx, db, project, u, userAgent)
}

// Challenge is the S256 PKCE challenge of a verifier.
func Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// createPasswordless adds a user who signs in with providers only, with
// their profile row filled from the provider.
func createPasswordless(ctx context.Context, db *tursodb.DB, email string, id Identity, data []byte) (User, error) {
	if _, err := cleanEmail(email); err != nil {
		return User{}, err
	}
	profiles, err := profileTable(ctx, db)
	if err != nil {
		return User{}, err
	}
	u := User{ID: uuid.NewString(), Email: email, CreatedAt: now()}
	if id.confirmsEmail(email) {
		u.EmailConfirmedAt = &u.CreatedAt
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO _tp_users (id, email, password_hash, data, created_at, email_confirmed_at) VALUES (?, ?, '', ?, ?, ?)`,
			u.ID, email, string(data), u.CreatedAt, u.EmailConfirmedAt)
		if err != nil {
			return err
		}
		return insertProfile(ctx, db, profiles, u, nil, "oauth")
	})
	if err != nil {
		return User{}, err
	}
	return Find(ctx, db, u.ID)
}

// touch records a sign-in.
func touch(ctx context.Context, db *tursodb.DB, userID, at string) (User, error) {
	if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_users SET last_sign_in_at = ? WHERE id = ?`, at, userID); err != nil {
		return User{}, err
	}
	if err := syncProfile(ctx, db, userID, map[string]any{"last_sign_in_at": at}); err != nil {
		return User{}, err
	}
	return Find(ctx, db, userID)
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
  expires_at TEXT NOT NULL,
  link TEXT NOT NULL DEFAULT ''
)`,
	} {
		if _, err := db.SQL.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create identity tables: %w", err)
		}
	}
	// Databases made before link codes lack the column.
	var n int
	if err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('_tp_auth_codes') WHERE name = 'link'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := db.SQL.ExecContext(ctx, `ALTER TABLE _tp_auth_codes ADD COLUMN link TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add link to _tp_auth_codes: %w", err)
		}
	}
	identitiesEnsured.Store(db, true)
	return nil
}
