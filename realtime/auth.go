package realtime

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// CloseTokenExpired is the close code of a connection whose JWT expired
// before the client sent a fresh one. Clients refresh their session and
// reconnect.
const CloseTokenExpired websocket.StatusCode = 4001

// Auth describes a connection opened with a JWT, which may only stay open
// while that JWT (or a fresh one for the same user, sent as an access_token
// message) is valid. Connections opened with an API key have none.
type Auth struct {
	Subject string
	Expires time.Time
	// Verify checks a token from an access_token message and returns its
	// subject and expiry.
	Verify func(token string) (subject string, expires time.Time, err error)
}

type authKey struct{}

// WithAuth attaches a connection's JWT to the request context Serve reads.
func WithAuth(ctx context.Context, a Auth) context.Context {
	return context.WithValue(ctx, authKey{}, &a)
}

// session is a connection's current JWT expiry.
type session struct {
	auth    Auth
	mu      sync.Mutex
	expires time.Time
	renewed chan struct{}
}

func sessionFrom(ctx context.Context) *session {
	a, _ := ctx.Value(authKey{}).(*Auth)
	if a == nil {
		return nil
	}
	return &session{auth: *a, expires: a.Expires, renewed: make(chan struct{}, 1)}
}

// renew accepts a fresh JWT for the connection's user.
func (s *session) renew(token string) error {
	if s == nil {
		return errors.New("this connection was opened with an API key, which does not expire; reconnect to use a JWT")
	}
	if token == "" {
		return errors.New(`access_token needs the new JWT: {"type": "access_token", "access_token": "<jwt>"}`)
	}
	subject, expires, err := s.auth.Verify(token)
	if err != nil {
		return errors.New("invalid access token: " + err.Error())
	}
	if subject != s.auth.Subject {
		return errors.New("the access token belongs to another user; reconnect to switch users")
	}
	s.mu.Lock()
	if expires.After(s.expires) {
		s.expires = expires
	}
	s.mu.Unlock()
	select {
	case s.renewed <- struct{}{}:
	default:
	}
	return nil
}

func (s *session) deadline() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expires
}

// expire closes the connection with CloseTokenExpired once its JWT expires
// without a fresh one arriving.
func (c *conn) expire(ctx context.Context, ws *websocket.Conn) {
	for {
		timer := time.NewTimer(time.Until(c.session.deadline()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-c.session.renewed:
			timer.Stop()
			continue
		case <-timer.C:
		}
		if time.Now().Before(c.session.deadline()) {
			continue
		}
		data := []byte(`{"type":"error","message":"the access token expired: refresh the session and reconnect (send {\"type\": \"access_token\"} with a fresh JWT before it expires to stay connected)"}`)
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		ws.Write(wctx, websocket.MessageText, data)
		cancel()
		ws.Close(CloseTokenExpired, "token expired")
		c.cancel()
		return
	}
}
