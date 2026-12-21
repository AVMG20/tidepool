package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"app/access"
	"app/handlers/realtimesockets"
	"app/realtime"
	"app/services"
	"app/tursodb"
)

func TestRealtimeNeedsAKeyWithTheRealtimeScope(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)

	client.Get("/realtime/v1/" + f.project.Ref).AssertUnauthorized()
	client.Get("/realtime/v1/" + f.project.Ref + "?apikey=tp_sk_wrong").AssertUnauthorized()
	client.Get("/realtime/v1/nosuchproject").AssertNotFound()
}

func TestRealtimeStreamsSubscribedChanges(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	pdb := blogTables(t, client, f)
	ws := realtimeSocket(t, client, f)

	send(t, ws, map[string]any{"type": "subscribe", "id": "all-posts", "table": "posts", "events": []string{"INSERT"}})
	expect(t, ws, "ack", func(m map[string]any) bool { return m["id"] == "all-posts" })
	send(t, ws, map[string]any{"type": "subscribe", "id": "public", "table": "posts", "filter": "public=eq.true"})
	expect(t, ws, "ack", func(m map[string]any) bool { return m["id"] == "public" })
	send(t, ws, map[string]any{"type": "subscribe", "id": "bad", "table": "posts", "filter": "public=like.x"})
	expect(t, ws, "error", func(m map[string]any) bool { return m["id"] == "bad" })

	actor := tursodb.Actor{Role: "service", Source: "rest"}
	if _, err := pdb.Insert(client.Context(), "posts", []map[string]any{{"title": "Hidden", "public": false}}, actor); err != nil {
		t.Fatal(err)
	}
	got := expect(t, ws, "change", nil)
	change := got["change"].(map[string]any)
	if got["id"] != "all-posts" || change["type"] != "INSERT" || change["table"] != "posts" || change["record"].(map[string]any)["title"] != "Hidden" {
		t.Fatalf("unexpected change %v", got)
	}

	if _, err := pdb.Insert(client.Context(), "posts", []map[string]any{{"title": "Shown", "public": true}}, actor); err != nil {
		t.Fatal(err)
	}
	ids := map[any]bool{}
	for range 2 {
		m := expect(t, ws, "change", nil)
		ids[m["id"]] = true
	}
	if !ids["all-posts"] || !ids["public"] {
		t.Fatalf("both subscriptions should see the public post, got %v", ids)
	}

	send(t, ws, map[string]any{"type": "ping"})
	expect(t, ws, "pong", nil)
}

func TestRealtimeChannelsBroadcastAndTrackPresence(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	ada := realtimeSocket(t, client, f)
	bob := realtimeSocket(t, client, f)

	send(t, ada, map[string]any{"type": "join", "channel": "room1", "presence": map[string]any{"name": "Ada"}})
	expect(t, ada, "ack", nil)
	send(t, bob, map[string]any{"type": "join", "channel": "room1", "presence": map[string]any{"name": "Bob"}})
	expect(t, bob, "ack", nil)
	expect(t, ada, "presence", func(m map[string]any) bool { return len(m["members"].([]any)) == 2 })

	send(t, bob, map[string]any{"type": "broadcast", "channel": "room1", "event": "cursor", "payload": map[string]any{"x": 3}})
	got := expect(t, ada, "broadcast", nil)
	if got["event"] != "cursor" || got["payload"].(map[string]any)["x"] != float64(3) {
		t.Fatalf("unexpected broadcast %v", got)
	}

	bob.Close(websocket.StatusNormalClosure, "")
	expect(t, ada, "presence", func(m map[string]any) bool { return len(m["members"].([]any)) == 1 })
}

// realtimeSocket connects to the project's realtime hub through a test
// server, as the service role or, when asClient is true, the anon key.
func realtimeSocket(t *testing.T, client interface{ Context() context.Context }, f fixture, asClient ...bool) *websocket.Conn {
	t.Helper()
	actor := tursodb.Actor{Role: "service", Source: "realtime"}
	if len(asClient) > 0 && asClient[0] {
		actor.Role = "anon"
	}
	return realtimeSocketAs(t, client, f, actor)
}

// realtimeSocketAs connects to the project's realtime hub as actor.
func realtimeSocketAs(t *testing.T, client interface{ Context() context.Context }, f fixture, actor tursodb.Actor) *websocket.Conn {
	t.Helper()
	hub := services.From(client.Context()).Realtime
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read scopes query the control plane, which needs the app's context.
		hub.Serve(w, r.WithContext(client.Context()), f.project.Ref, actor)
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	return ws
}

func send(t *testing.T, ws *websocket.Conn, msg map[string]any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, ws, msg); err != nil {
		t.Fatal(err)
	}
}

// expect reads messages until one of type typ (matching check, if given) arrives.
func expect(t *testing.T, ws *websocket.Conn, typ string, check func(map[string]any) bool) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("waiting for a %s message: %v", typ, err)
		}
		var m map[string]any
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if m["type"] == typ && (check == nil || check(m)) {
			return m
		}
	}
}

// userSocket connects as the end user of jwt, the way the realtime route does.
func userSocket(t *testing.T, client interface{ Context() context.Context }, f fixture, jwt string) *websocket.Conn {
	t.Helper()
	eu, err := access.VerifyJWT(&f.project, jwt)
	if err != nil {
		t.Fatal(err)
	}
	p := &access.Principal{EndUser: eu, Project: &f.project}
	auth, _ := realtimesockets.AuthOf(p)
	hub := services.From(client.Context()).Realtime
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Serve(w, r.WithContext(realtime.WithAuth(client.Context(), auth)), f.project.Ref, p.Actor("realtime"))
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	return ws
}

func TestRealtimeClosesConnectionsWhoseTokenExpires(t *testing.T) {
	client := platform(t)
	f := newProject(t, client)
	jwt := func(sub string, ttl time.Duration) string {
		token, err := access.SignJWT(&f.project, map[string]any{"sub": sub, "role": "authenticated"}, ttl)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	stale := userSocket(t, client, f, jwt("ada", 2*time.Second))
	renewed := userSocket(t, client, f, jwt("ada", 2*time.Second))

	send(t, stale, map[string]any{"type": "access_token", "id": "a", "access_token": jwt("bob", time.Hour)})
	expect(t, stale, "error", func(m map[string]any) bool { return strings.Contains(m["message"].(string), "another user") })
	send(t, stale, map[string]any{"type": "access_token", "id": "b", "access_token": "nope"})
	expect(t, stale, "error", func(m map[string]any) bool { return strings.Contains(m["message"].(string), "invalid access token") })
	send(t, renewed, map[string]any{"type": "access_token", "id": "c", "access_token": jwt("ada", time.Hour)})
	expect(t, renewed, "ack", func(m map[string]any) bool { return m["id"] == "c" })

	expect(t, stale, "error", func(m map[string]any) bool { return strings.Contains(m["message"].(string), "expired") })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := stale.Read(ctx); websocket.CloseStatus(err) != realtime.CloseTokenExpired {
		t.Fatalf("want close code 4001, got %v", err)
	}

	send(t, renewed, map[string]any{"type": "ping"})
	expect(t, renewed, "pong", nil)

	key := realtimeSocket(t, client, f, true)
	send(t, key, map[string]any{"type": "access_token", "access_token": jwt("ada", time.Hour)})
	expect(t, key, "error", func(m map[string]any) bool { return strings.Contains(m["message"].(string), "API key") })
}
