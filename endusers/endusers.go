// Package endusers manages a project's own users (the people who sign in to
// the app built on Tidepool). They live in the project database's internal
// _tp_users table and receive JWTs signed with the project's secret.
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

	"app/access"
	"app/models"
	"app/tursodb"
)

// TokenTTL is how long an end-user access token is valid.
const TokenTTL = time.Hour

var (
	ErrExists      = errors.New("a user with this email address already exists")
	ErrCredentials = errors.New("invalid login credentials")
)

// User is an end user as the APIs show it.
type User struct {
	ID           string          `json:"id"`
	Email        string          `json:"email"`
	Data         json.RawMessage `json:"data"`
	CreatedAt    string          `json:"created_at"`
	LastSignInAt *string         `json:"last_sign_in_at"`
}

// NewUser is the input to sign up or create a user.
type NewUser struct {
	Email    string         `json:"email"`
	Password string         `json:"password"`
	Data     map[string]any `json:"data"`
}

// Session is what signing up or in returns: an access token and the user.
type Session struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	User        User   `json:"user"`
}

// Create adds a user with a hashed password.
func Create(ctx context.Context, db *tursodb.DB, in NewUser) (User, error) {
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

	hashed, err := hash.Make(ctx, in.Password)
	if err != nil {
		return User{}, err
	}
	data := in.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return User{}, fmt.Errorf("%w: data must be a JSON object", tursodb.ErrInvalid)
	}

	id := uuid.NewString()
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO _tp_users (id, email, password_hash, data, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, email, hashed, string(raw), now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, ErrExists
		}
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
	if err != nil || !hash.Check(password, hashed) {
		return User{}, ErrCredentials
	}
	if _, err := db.SQL.ExecContext(ctx, `UPDATE _tp_users SET last_sign_in_at = ? WHERE id = ?`, now(), id); err != nil {
		return User{}, err
	}
	return Find(ctx, db, id)
}

// Find returns the user with id.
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

// Delete removes the user with id.
func Delete(ctx context.Context, db *tursodb.DB, id string) error {
	if err := ensureTable(ctx, db); err != nil {
		return err
	}
	res, err := db.SQL.ExecContext(ctx, `DELETE FROM _tp_users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: user %q", tursodb.ErrNotFound, id)
	}
	return nil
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

// Issue signs an access token for the user.
func Issue(project *models.Project, u User) (Session, error) {
	token, err := access.SignJWT(project, map[string]any{"sub": u.ID, "email": u.Email, "role": "authenticated"}, TokenTTL)
	if err != nil {
		return Session{}, err
	}
	return Session{AccessToken: token, TokenType: "bearer", ExpiresIn: int(TokenTTL.Seconds()), User: u}, nil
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
  last_sign_in_at TEXT
)`)
	if err != nil {
		return fmt.Errorf("create _tp_users: %w", err)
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

func query(ctx context.Context, db *tursodb.DB, where string, args ...any) ([]User, error) {
	rows, err := db.SQL.QueryContext(ctx, `SELECT id, email, data, created_at, last_sign_in_at FROM _tp_users `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := []User{}
	for rows.Next() {
		var u User
		var data string
		var last sql.NullString
		if err := rows.Scan(&u.ID, &u.Email, &data, &u.CreatedAt, &last); err != nil {
			return nil, err
		}
		u.Data = json.RawMessage(data)
		if last.Valid {
			u.LastSignInAt = &last.String
		}
		users = append(users, u)
	}
	return users, rows.Err()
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
