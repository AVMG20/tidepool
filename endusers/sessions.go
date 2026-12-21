package endusers

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"app/access"
	"app/models"
	"app/tursodb"
)

const (
	// SessionTTL is how long a session lasts without being used. Every
	// refresh extends it, so people stay signed in while they keep coming back.
	SessionTTL = 30 * 24 * time.Hour

	// RefreshGrace is how long a rotated refresh token keeps working. Tabs
	// or retries that race with a refresh get the session's current token
	// instead of being signed out; reuse after this window revokes the
	// session, since only a copied token can still be around by then.
	RefreshGrace = 30 * time.Second
)

// ErrInvalidGrant means a refresh token is unknown, expired, revoked or reused.
var ErrInvalidGrant = errors.New("invalid refresh token")

// sessionRow is a row of _tp_sessions. A refresh token encodes the session
// id, its generation and a MAC over both with the project's JWT secret; only
// the current token's hash is stored. Older generations are recognized by
// their MAC, which tells a replayed token from a forged one.
type sessionRow struct {
	ID         string
	UserID     string
	Generation uint32
	TokenHash  string
	RotatedAt  sql.NullString
	ExpiresAt  string
}

// StartSession signs the user in: it creates a session and returns its
// access and refresh tokens.
func StartSession(ctx context.Context, db *tursodb.DB, project *models.Project, u User, userAgent string) (Session, error) {
	if err := ensureTable(ctx, db); err != nil {
		return Session{}, err
	}
	u, err := ForClient(ctx, db, u)
	if err != nil {
		return Session{}, err
	}
	id := make([]byte, 16)
	rand.Read(id)
	s := sessionRow{ID: hex.EncodeToString(id), UserID: u.ID}
	token, hash := refreshToken(project, s.ID, 0)

	at := stamp(time.Now())
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO _tp_sessions (id, user_id, generation, token_hash, user_agent, created_at, last_used_at, expires_at) VALUES (?, ?, 0, ?, ?, ?, ?, ?)`,
		s.ID, u.ID, hash, truncate(userAgent, 255), at, at, stamp(time.Now().Add(SessionTTL)))
	if err != nil {
		return Session{}, err
	}
	// Sweep the project's expired sessions now and then.
	if id[0] < 16 {
		db.SQL.ExecContext(ctx, `DELETE FROM _tp_sessions WHERE expires_at < ?`, at)
	}
	return issue(project, u, s.ID, token)
}

// Refresh exchanges a refresh token for a new access token and a rotated
// refresh token, and extends the session by SessionTTL.
func Refresh(ctx context.Context, db *tursodb.DB, project *models.Project, token, userAgent string) (Session, error) {
	if err := ensureTable(ctx, db); err != nil {
		return Session{}, err
	}
	id, gen, ok := parseRefreshToken(project, token)
	if !ok {
		return Session{}, fmt.Errorf("%w: the refresh token is malformed or was not issued by this project", ErrInvalidGrant)
	}

	for range 3 {
		s, err := findSession(ctx, db, id)
		if errors.Is(err, sql.ErrNoRows) {
			return Session{}, fmt.Errorf("%w: the session has ended (signed out, revoked or expired); sign in again", ErrInvalidGrant)
		}
		if err != nil {
			return Session{}, err
		}
		now := time.Now()
		if s.ExpiresAt < stamp(now) {
			revoke(ctx, db, s.ID)
			return Session{}, fmt.Errorf("%w: the session expired after %d days without use; sign in again", ErrInvalidGrant, int(SessionTTL.Hours()/24))
		}
		u, err := Find(ctx, db, s.UserID)
		if errors.Is(err, tursodb.ErrNotFound) {
			revoke(ctx, db, s.ID)
			return Session{}, fmt.Errorf("%w: the user no longer exists", ErrInvalidGrant)
		}
		if err == nil {
			u, err = ForClient(ctx, db, u)
		}
		if err != nil {
			return Session{}, err
		}

		switch {
		case gen == s.Generation:
			if _, hash := refreshToken(project, s.ID, gen); !hmac.Equal([]byte(hash), []byte(s.TokenHash)) {
				return Session{}, fmt.Errorf("%w: the refresh token does not match its session", ErrInvalidGrant)
			}
			next, hash := refreshToken(project, s.ID, gen+1)
			res, err := db.SQL.ExecContext(ctx, `UPDATE _tp_sessions SET generation = ?, token_hash = ?, rotated_at = ?, last_used_at = ?, expires_at = ?, user_agent = COALESCE(NULLIF(?, ''), user_agent) WHERE id = ? AND generation = ?`,
				gen+1, hash, stamp(now), stamp(now), stamp(now.Add(SessionTTL)), truncate(userAgent, 255), s.ID, gen)
			if err != nil {
				return Session{}, err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				continue // a concurrent refresh rotated it first: answer as a racing request
			}
			return issue(project, u, s.ID, next)

		case gen+1 == s.Generation && s.RotatedAt.Valid && now.Sub(parseStamp(s.RotatedAt.String)) <= RefreshGrace:
			current, _ := refreshToken(project, s.ID, s.Generation)
			return issue(project, u, s.ID, current)

		default:
			revoke(ctx, db, s.ID)
			return Session{}, fmt.Errorf("%w: the refresh token was already used, so the session was revoked in case it was stolen; sign in again", ErrInvalidGrant)
		}
	}
	return Session{}, fmt.Errorf("%w: the session is being refreshed elsewhere; try again", ErrInvalidGrant)
}

// SessionOf returns the id of the session a refresh token belongs to, if the
// token is genuine.
func SessionOf(project *models.Project, token string) (string, bool) {
	id, _, ok := parseRefreshToken(project, token)
	return id, ok
}

// SignOut ends a session. scope "global" ends all of its user's sessions,
// "others" all but this one; "local" (or empty) only this one.
func SignOut(ctx context.Context, db *tursodb.DB, sessionID, scope string) error {
	if err := ensureTable(ctx, db); err != nil {
		return err
	}
	switch scope {
	case "", "local":
		return revoke(ctx, db, sessionID)
	case "global", "others":
		s, err := findSession(ctx, db, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		keep := ""
		if scope == "others" {
			keep = s.ID
		}
		_, err = SignOutEverywhere(ctx, db, s.UserID, keep)
		return err
	}
	return fmt.Errorf("%w: scope must be local, global or others", tursodb.ErrInvalid)
}

// SignOutEverywhere ends all of the user's sessions except keep (which may
// be empty) and returns how many ended. Access tokens already issued stay
// valid until they expire (at most TokenTTL).
func SignOutEverywhere(ctx context.Context, db *tursodb.DB, userID, keep string) (int64, error) {
	if err := ensureTable(ctx, db); err != nil {
		return 0, err
	}
	res, err := db.SQL.ExecContext(ctx, `DELETE FROM _tp_sessions WHERE user_id = ? AND id <> ?`, userID, keep)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CountSessions returns how many active sessions each user has.
func CountSessions(ctx context.Context, db *tursodb.DB) (map[string]int, error) {
	if err := ensureTable(ctx, db); err != nil {
		return nil, err
	}
	rows, err := db.SQL.QueryContext(ctx, `SELECT user_id, COUNT(*) FROM _tp_sessions WHERE expires_at >= ? GROUP BY user_id`, stamp(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

func issue(project *models.Project, u User, sessionID, refresh string) (Session, error) {
	token, err := access.SignJWT(project, map[string]any{"sub": u.ID, "email": u.Email, "role": "authenticated", "session_id": sessionID}, TokenTTL)
	if err != nil {
		return Session{}, err
	}
	return Session{
		AccessToken:  token,
		TokenType:    "bearer",
		ExpiresIn:    int(TokenTTL.Seconds()),
		ExpiresAt:    time.Now().Add(TokenTTL).Unix(),
		RefreshToken: refresh,
		User:         u,
	}, nil
}

func findSession(ctx context.Context, db *tursodb.DB, id string) (sessionRow, error) {
	var s sessionRow
	err := db.SQL.QueryRowContext(ctx, `SELECT id, user_id, generation, token_hash, rotated_at, expires_at FROM _tp_sessions WHERE id = ?`, id).
		Scan(&s.ID, &s.UserID, &s.Generation, &s.TokenHash, &s.RotatedAt, &s.ExpiresAt)
	return s, err
}

func revoke(ctx context.Context, db *tursodb.DB, id string) error {
	_, err := db.SQL.ExecContext(ctx, `DELETE FROM _tp_sessions WHERE id = ?`, id)
	return err
}

// refreshToken returns the token for a session's generation and its hash.
func refreshToken(project *models.Project, id string, gen uint32) (token, hash string) {
	raw, _ := hex.DecodeString(id)
	b := binary.BigEndian.AppendUint32(raw, gen)
	b = append(b, refreshMAC(project, b)...)
	token = base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:])
}

func parseRefreshToken(project *models.Project, token string) (id string, gen uint32, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 16+4+sha256.Size {
		return "", 0, false
	}
	if !hmac.Equal(b[20:], refreshMAC(project, b[:20])) {
		return "", 0, false
	}
	return hex.EncodeToString(b[:16]), binary.BigEndian.Uint32(b[16:20]), true
}

func refreshMAC(project *models.Project, data []byte) []byte {
	m := hmac.New(sha256.New, []byte(project.JWTSecret))
	m.Write([]byte("tidepool refresh token\x00"))
	m.Write(data)
	return m.Sum(nil)
}

// stamp formats times at a fixed width, so they compare as text.
func stamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

func parseStamp(s string) time.Time {
	t, _ := time.Parse("2006-01-02T15:04:05.000Z", s)
	return t
}

func truncate(s string, n int) string {
	if len(s) > n {
		return strings.ToValidUTF8(s[:n], "")
	}
	return s
}
