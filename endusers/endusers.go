// Package endusers manages a project's own users (the people who sign in to
// the app built on Tidepool). They live in the project database's internal
// _tp_users table. Signing in starts a session (in _tp_sessions) that hands
// out short-lived JWTs signed with the project's secret and a refresh token
// to get the next one.
package endusers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/hash"

	"app/models"
	"app/tursodb"
)

// TokenTTL is how long an end-user access token is valid.
const TokenTTL = time.Hour

var (
	ErrExists      = errors.New("a user with this email address already exists")
	ErrCredentials = errors.New("invalid login credentials")
)

// User is an end user as the APIs show it: their account (id, email, sign-in
// times, how they sign in) with the fields of their profile row in the users
// table merged in, so user.name reads like user.email. Data is the metadata
// object users had before the users table; it stays for compatibility.
type User struct {
	ID               string           `json:"id"`
	Email            string           `json:"email"`
	Data             json.RawMessage  `json:"data"`
	CreatedAt        string           `json:"created_at"`
	LastSignInAt     *string          `json:"last_sign_in_at"`
	EmailConfirmedAt *string          `json:"email_confirmed_at"`
	HasPassword      bool             `json:"has_password"`
	Identities       []LinkedIdentity `json:"identities"`

	// Profile is the user's row in the users table.
	Profile map[string]any `json:"-"`
}

// MarshalJSON puts the profile's fields beside the account's.
func (u User) MarshalJSON() ([]byte, error) {
	out := make(map[string]any, len(u.Profile)+8)
	for k, v := range u.Profile {
		out[k] = v
	}
	identities := u.Identities
	if identities == nil {
		identities = []LinkedIdentity{}
	}
	data := u.Data
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	out["id"], out["email"], out["data"], out["created_at"] = u.ID, u.Email, data, u.CreatedAt
	out["last_sign_in_at"], out["email_confirmed_at"] = u.LastSignInAt, u.EmailConfirmedAt
	out["has_password"], out["identities"] = u.HasPassword, identities
	return json.Marshal(out)
}

// NewUser is the input to sign up or create a user. Data fills the columns
// of the user's profile row in the users table.
type NewUser struct {
	Email    string         `json:"email"`
	Password string         `json:"password"`
	Data     map[string]any `json:"data"`
}

// Session is what signing up or in (or refreshing) returns: a short-lived
// access token, the refresh token for the next one, and the user.
type Session struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	ExpiresAt    int64  `json:"expires_at"`
	RefreshToken string `json:"refresh_token"`
	User         User   `json:"user"`
}

// Create adds a user with a hashed password on behalf of an admin, who may
// set any profile column but the system ones (read-only ones included).
func Create(ctx context.Context, db *tursodb.DB, in NewUser) (User, error) {
	return create(ctx, db, in, tursodb.Actor{Role: models.RoleService, Source: "admin"})
}

// SignUp adds a user who signs themselves up. Their data may only set the
// profile columns an end user can write.
func SignUp(ctx context.Context, db *tursodb.DB, in NewUser) (User, error) {
	return create(ctx, db, in, tursodb.Actor{Role: "authenticated", Source: "signup"})
}

func create(ctx context.Context, db *tursodb.DB, in NewUser, by tursodb.Actor) (User, error) {
	email, err := cleanEmail(in.Email)
	if err != nil {
		return User{}, err
	}
	if len(in.Password) < 6 || len(in.Password) > 72 {
		return User{}, fmt.Errorf("%w: the password must be 6-72 characters", tursodb.ErrInvalid)
	}
	if err := ensureTable(ctx, db); err != nil {
		return User{}, err
	}
	if _, err := byEmail(ctx, db, email); err == nil {
		return User{}, ErrExists
	}
	profiles, err := profileTable(ctx, db)
	if err != nil {
		return User{}, err
	}
	blob := map[string]any{}
	if profiles == nil {
		blob = orEmpty(in.Data)
	} else if err := tursodb.CheckWrite(profiles, by, orEmpty(in.Data)); err != nil {
		return User{}, err
	}
	raw, err := json.Marshal(blob)
	if err != nil {
		return User{}, fmt.Errorf("%w: data must be a JSON object", tursodb.ErrInvalid)
	}

	hashed, err := hash.Make(ctx, in.Password)
	if err != nil {
		return User{}, err
	}
	id := uuid.NewString()
	at := now()
	err = db.Transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO _tp_users (id, email, password_hash, data, created_at) VALUES (?, ?, ?, ?, ?)`,
			id, email, hashed, string(raw), at)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrExists
			}
			return err
		}
		return insertProfile(ctx, db, profiles, User{ID: id, Email: email, CreatedAt: at}, in.Data, by.Source)
	})
	if err != nil {
		return User{}, err
	}
	return Find(ctx, db, id)
}

// Authenticate checks an email and password and records the sign-in.
func Authenticate(ctx context.Context, db *tursodb.DB, email, password string) (User, error) {
	if err := ensureTable(ctx, db); err != nil {
		return User{}, err
	}
	email = strings.ToLower(strings.TrimSpace(email))

	var id, hashed string
	err := db.SQL.QueryRowContext(ctx, `SELECT id, password_hash FROM _tp_users WHERE email = ?`, email).Scan(&id, &hashed)
	if err != nil || hashed == "" || !hash.Check(password, hashed) {
		return User{}, ErrCredentials
	}
	return touch(ctx, db, id, now())
}

// Find returns the user with id, with their whole profile.
func Find(ctx context.Context, db *tursodb.DB, id string) (User, error) {
	if err := ensureTable(ctx, db); err != nil {
		return User{}, err
	}
	users, err := query(ctx, db, `WHERE id = ?`, id)
	if err != nil {
		return User{}, err
	}
	if len(users) == 0 {
		return User{}, fmt.Errorf("%w: user %q", tursodb.ErrNotFound, id)
	}
	return users[0], nil
}

// FindByEmail returns the user with email.
func FindByEmail(ctx context.Context, db *tursodb.DB, email string) (User, error) {
	if err := ensureTable(ctx, db); err != nil {
		return User{}, err
	}
	u, err := byEmail(ctx, db, strings.ToLower(strings.TrimSpace(email)))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, fmt.Errorf("%w: no user with email %q", tursodb.ErrNotFound, email)
	}
	return u, err
}

// List returns users, newest first.
func List(ctx context.Context, db *tursodb.DB, limit, offset int) ([]User, error) {
	if err := ensureTable(ctx, db); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	return query(ctx, db, `ORDER BY created_at DESC, id LIMIT ? OFFSET ?`, limit, max(offset, 0))
}

// Delete removes the user with id, their profile row and identities, and
// ends their sessions. The profile row's delete hooks run; a foreign key
// that still references the row (without ON DELETE CASCADE) refuses it all.
func Delete(ctx context.Context, db *tursodb.DB, id string) error {
	if err := ensureIdentities(ctx, db); err != nil {
		return err
	}
	profiles, err := profileTable(ctx, db)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM _tp_users WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("%w: user %q", tursodb.ErrNotFound, id)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM _tp_identities WHERE user_id = ?`, id); err != nil {
			return err
		}
		if profiles == nil {
			return nil
		}
		_, err = db.Delete(ctx, profiles.Name, []tursodb.Filter{{Column: "id", Op: "eq", Value: id}}, authActor(id, "admin"))
		return err
	})
	if err != nil {
		return err
	}
	_, err = SignOutEverywhere(ctx, db, id, "")
	return err
}

// CheckPasswordChange returns the error ChangePassword would refuse the
// change with, so a request that also changes the profile fails before
// writing anything.
func CheckPasswordChange(ctx context.Context, db *tursodb.DB, id, current, password string) error {
	if err := ensureTable(ctx, db); err != nil {
		return err
	}
	if len(password) < 6 || len(password) > 72 {
		return fmt.Errorf("%w: the password must be 6-72 characters", tursodb.ErrInvalid)
	}
	var hashed string
	if err := db.SQL.QueryRowContext(ctx, `SELECT password_hash FROM _tp_users WHERE id = ?`, id).Scan(&hashed); err != nil {
		return fmt.Errorf("%w: user %q", tursodb.ErrNotFound, id)
	}
	if hashed != "" && !hash.Check(current, hashed) {
		return fmt.Errorf("%w: the current password is wrong", ErrCredentials)
	}
	return nil
}

// ChangePassword sets a new password and ends all of the user's sessions.
// It checks the current password, unless the user has none yet (they sign
// in with OAuth only) and is setting their first.
func ChangePassword(ctx context.Context, db *tursodb.DB, id, current, password string) error {
	if err := CheckPasswordChange(ctx, db, id, current, password); err != nil {
		return err
	}
	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return err
	}
	if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_users SET password_hash = ? WHERE id = ?`, hashed, id); err != nil {
		return err
	}
	_, err = SignOutEverywhere(ctx, db, id, "")
	return err
}

// Count returns how many users the project has.
func Count(ctx context.Context, db *tursodb.DB) (int64, error) {
	if err := ensureTable(ctx, db); err != nil {
		return 0, err
	}
	var n int64
	err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM _tp_users`).Scan(&n)
	return n, err
}

var ensured sync.Map

func ensureTable(ctx context.Context, db *tursodb.DB) error {
	if _, ok := ensured.Load(db); ok {
		return nil
	}
	_, err := db.SQL.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS _tp_users (
  id TEXT PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  data TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  last_sign_in_at TEXT,
  email_confirmed_at TEXT
)`)
	if err != nil {
		return fmt.Errorf("create _tp_users: %w", err)
	}
	// Projects made before email confirmation lack its column.
	var n int
	if err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('_tp_users') WHERE name = 'email_confirmed_at'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := db.SQL.ExecContext(ctx, `ALTER TABLE _tp_users ADD COLUMN email_confirmed_at TEXT`); err != nil {
			return fmt.Errorf("add email_confirmed_at to _tp_users: %w", err)
		}
	}
	_, err = db.SQL.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS _tp_sessions (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL,
  generation INTEGER NOT NULL DEFAULT 0,
  token_hash TEXT NOT NULL,
  user_agent TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  last_used_at TEXT NOT NULL,
  rotated_at TEXT,
  expires_at TEXT NOT NULL
)`)
	if err == nil {
		_, err = db.SQL.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS _tp_sessions_user_id ON _tp_sessions (user_id)`)
	}
	if err != nil {
		return fmt.Errorf("create _tp_sessions: %w", err)
	}
	ensured.Store(db, true)
	return nil
}

func byEmail(ctx context.Context, db *tursodb.DB, email string) (User, error) {
	users, err := query(ctx, db, `WHERE email = ?`, email)
	if err != nil {
		return User{}, err
	}
	if len(users) == 0 {
		return User{}, sql.ErrNoRows
	}
	return users[0], nil
}

// query reads users from _tp_users with their identities and profiles.
func query(ctx context.Context, db *tursodb.DB, where string, args ...any) ([]User, error) {
	rows, err := db.SQL.QueryContext(ctx, `SELECT id, email, data, created_at, last_sign_in_at, email_confirmed_at, password_hash <> '' FROM _tp_users `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := []User{}
	for rows.Next() {
		var u User
		var data string
		var last, confirmed sql.NullString
		if err := rows.Scan(&u.ID, &u.Email, &data, &u.CreatedAt, &last, &confirmed, &u.HasPassword); err != nil {
			return nil, err
		}
		u.Data = json.RawMessage(data)
		if last.Valid {
			u.LastSignInAt = &last.String
		}
		if confirmed.Valid {
			u.EmailConfirmedAt = &confirmed.String
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := withIdentities(ctx, db, users); err != nil {
		return nil, err
	}
	return users, withProfiles(ctx, db, users)
}

func cleanEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return "", fmt.Errorf("%w: %q is not a valid email address", tursodb.ErrInvalid, email)
	}
	return email, nil
}

func now() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
