// Package realtime serves a project's WebSocket: committed row changes for
// the tables a client subscribes to, plus broadcast and presence channels.
package realtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/coder/websocket"

	"app/tursodb"
)

const (
	MaxSubscriptions = 100
	MaxChannels      = 20
	maxMessage       = 64 << 10
	writeTimeout     = 5 * time.Second
	pingEvery        = 30 * time.Second
	queue            = 256
)

var changeEvents = []string{"INSERT", "UPDATE", "DELETE", "SCHEMA"}

// Hub tracks the open connections' channels and presence.
type Hub struct {
	turso    *tursodb.Manager
	bus      *tursodb.Bus
	mu       sync.Mutex
	channels map[string]map[*conn]json.RawMessage
}

func NewHub(turso *tursodb.Manager) *Hub {
	return &Hub{turso: turso, bus: turso.Bus, channels: map[string]map[*conn]json.RawMessage{}}
}

// message is any client or server message; unused fields are omitted.
type message struct {
	Type     string          `json:"type"`
	ID       string          `json:"id,omitempty"`
	Table    string          `json:"table,omitempty"`
	Events   []string        `json:"events,omitempty"`
	Filter   string          `json:"filter,omitempty"`
	Channel  string          `json:"channel,omitempty"`
	Event    string          `json:"event,omitempty"`
	Payload  json.RawMessage `json:"payload,omitempty"`
	Presence json.RawMessage `json:"presence,omitempty"`
	Change   *tursodb.Change `json:"change,omitempty"`
	Members  []Member        `json:"members,omitempty"`
	Message  string          `json:"message,omitempty"`
	Token    string          `json:"access_token,omitempty"`
}

// Member is one connection present in a channel.
type Member struct {
	ID       string          `json:"id"`
	Presence json.RawMessage `json:"presence"`
}

type subscription struct {
	table  string
	events []string
	filter *filter
}

type conn struct {
	id     string
	ref    string
	hub    *Hub
	out    chan message
	cancel context.CancelFunc

	session *session // the JWT's expiry, for connections opened with one

	mu       sync.Mutex
	actor    tursodb.Actor
	client   bool                  // an anon key or end user, who doesn't see hidden columns and is read-scoped
	scopes   map[string]tableScope // read scopes by table, for clients
	identity int                   // counts authentications, so a stale scope isn't kept
	subs     map[string]subscription
	channels map[string]bool
}

// Serve upgrades the request to a WebSocket for project ref and runs it
// until the client leaves. The caller has already checked the key; actor is
// who it belongs to. Clients (anon keys and end users) don't see hidden
// columns and only get the changes of rows in their read scope.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request, ref string, actor tursodb.Actor) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxMessage)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	c := &conn{id: rand.Text()[:12], ref: ref, hub: h, out: make(chan message, queue), cancel: cancel, subs: map[string]subscription{}, channels: map[string]bool{}}
	c.authenticate(actor)
	c.session = sessionFrom(r.Context())
	changes, stop := h.bus.Subscribe(ref)
	defer stop()
	defer h.leaveAll(c)

	if c.session != nil {
		go c.expire(ctx, ws)
	}
	go c.read(ctx, ws)
	c.write(ctx, ws, changes)
	ws.Close(websocket.StatusNormalClosure, "")
}

func (c *conn) read(ctx context.Context, ws *websocket.Conn) {
	defer c.cancel()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m message
		if err := json.Unmarshal(data, &m); err != nil {
			c.send(message{Type: "error", Message: "messages must be JSON objects: " + err.Error()})
			continue
		}
		if err := c.handle(ctx, m); err != nil {
			c.send(message{Type: "error", ID: m.ID, Channel: m.Channel, Message: err.Error()})
		}
	}
}

func (c *conn) write(ctx context.Context, ws *websocket.Conn, changes <-chan tursodb.Change) {
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()

	for {
		var batch []message
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			go func() {
				pctx, cancel := context.WithTimeout(ctx, writeTimeout)
				defer cancel()
				if ws.Ping(pctx) != nil {
					c.cancel()
				}
			}()
		case m := <-c.out:
			batch = append(batch, m)
		case ch, ok := <-changes:
			if !ok {
				return
			}
			batch = c.matching(ctx, ch)
		}

		for _, m := range batch {
			data, err := json.Marshal(m)
			if err != nil {
				continue
			}
			wctx, cancel := context.WithTimeout(ctx, writeTimeout)
			err = ws.Write(wctx, websocket.MessageText, data)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// send queues a message, dropping a client that cannot keep up.
func (c *conn) send(m message) {
	select {
	case c.out <- m:
	default:
		c.cancel()
	}
}

func (c *conn) handle(ctx context.Context, m message) error {
	switch m.Type {
	case "ping":
		c.send(message{Type: "pong", ID: m.ID})
	case "access_token":
		if err := c.session.renew(m.Token); err != nil {
			return err
		}
		c.send(message{Type: "ack", ID: m.ID})
	case "subscribe":
		if err := c.subscribe(ctx, m); err != nil {
			return err
		}
		c.send(message{Type: "ack", ID: m.ID})
	case "unsubscribe":
		c.mu.Lock()
		delete(c.subs, m.ID)
		c.mu.Unlock()
		c.send(message{Type: "ack", ID: m.ID})
	case "broadcast":
		if err := checkChannel(m.Channel); err != nil {
			return err
		}
		c.hub.broadcast(c, message{Type: "broadcast", Channel: m.Channel, Event: m.Event, Payload: m.Payload})
		if m.ID != "" {
			c.send(message{Type: "ack", ID: m.ID, Channel: m.Channel})
		}
	case "join":
		if err := c.hub.join(c, m.Channel, m.Presence); err != nil {
			return err
		}
		c.send(message{Type: "ack", ID: m.ID, Channel: m.Channel})
	case "leave":
		c.hub.leave(c, m.Channel)
		c.send(message{Type: "ack", ID: m.ID, Channel: m.Channel})
	default:
		return fmt.Errorf("unknown message type %q (use subscribe, unsubscribe, broadcast, join, leave, access_token or ping)", m.Type)
	}
	return nil
}

func (c *conn) subscribe(ctx context.Context, m message) error {
	if m.ID == "" {
		return errors.New("subscribe needs an id")
	}
	if m.Table == "" {
		return errors.New(`subscribe needs a table (or "*" for every table)`)
	}
	if m.Table != "*" && !tursodb.ValidIdent(m.Table) {
		return fmt.Errorf("%q is not a valid table name", m.Table)
	}
	events := []string{"INSERT", "UPDATE", "DELETE"}
	if len(m.Events) > 0 {
		events = nil
		for _, e := range m.Events {
			if e == "*" {
				events = changeEvents
				break
			}
			if !slices.Contains(changeEvents, e) {
				return fmt.Errorf("unknown event %q (use INSERT, UPDATE, DELETE or SCHEMA)", e)
			}
			events = append(events, e)
		}
	}
	f, err := parseFilter(m.Filter)
	if err != nil {
		return err
	}
	if m.Table != "*" {
		if _, err := c.rescope(ctx, m.Table); err != nil {
			return err
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.subs[m.ID]; !ok && len(c.subs) >= MaxSubscriptions {
		return fmt.Errorf("a connection may hold at most %d subscriptions", MaxSubscriptions)
	}
	c.subs[m.ID] = subscription{table: m.Table, events: events, filter: f}
	return nil
}

func (c *conn) matching(ctx context.Context, ch tursodb.Change) []message {
	ch, ok := c.scoped(ctx, ch)
	if !ok {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	ids := make([]string, 0, len(c.subs))
	for id := range c.subs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var out []message
	for _, id := range ids {
		s := c.subs[id]
		if !slices.Contains(s.events, ch.Type) {
			continue
		}
		if s.table != "*" && s.table != ch.Table && ch.Type != "SCHEMA" {
			continue
		}
		if s.filter != nil && (c.client && slices.Contains(ch.Hidden, s.filter.column) || !s.filter.match(ch.Record) && !s.filter.match(ch.OldRecord)) {
			continue
		}
		out = append(out, message{Type: "change", ID: id, Change: &ch})
	}
	if c.client && len(ch.Hidden) > 0 && len(out) > 0 {
		shown := ch
		shown.Record = tursodb.StripRecord(ch.Record, ch.Hidden)
		shown.OldRecord = tursodb.StripRecord(ch.OldRecord, ch.Hidden)
		for i := range out {
			out[i].Change = &shown
		}
	}
	return out
}

func (h *Hub) join(c *conn, channel string, presence json.RawMessage) error {
	if err := checkChannel(channel); err != nil {
		return err
	}
	if len(presence) == 0 {
		presence = json.RawMessage("{}")
	}

	h.mu.Lock()
	c.mu.Lock()
	if !c.channels[channel] && len(c.channels) >= MaxChannels {
		c.mu.Unlock()
		h.mu.Unlock()
		return fmt.Errorf("a connection may join at most %d channels", MaxChannels)
	}
	c.channels[channel] = true
	c.mu.Unlock()

	key := c.ref + "\x00" + channel
	if h.channels[key] == nil {
		h.channels[key] = map[*conn]json.RawMessage{}
	}
	h.channels[key][c] = presence
	h.mu.Unlock()

	h.presence(c.ref, channel)
	return nil
}

func (h *Hub) leave(c *conn, channel string) {
	h.mu.Lock()
	key := c.ref + "\x00" + channel
	delete(h.channels[key], c)
	if len(h.channels[key]) == 0 {
		delete(h.channels, key)
	}
	h.mu.Unlock()

	c.mu.Lock()
	delete(c.channels, channel)
	c.mu.Unlock()

	h.presence(c.ref, channel)
}

func (h *Hub) leaveAll(c *conn) {
	c.mu.Lock()
	channels := make([]string, 0, len(c.channels))
	for ch := range c.channels {
		channels = append(channels, ch)
	}
	c.mu.Unlock()

	for _, ch := range channels {
		h.leave(c, ch)
	}
}

// presence sends the channel's member list to every member.
func (h *Hub) presence(ref, channel string) {
	h.mu.Lock()
	members := h.channels[ref+"\x00"+channel]
	list := make([]Member, 0, len(members))
	conns := make([]*conn, 0, len(members))
	for mc, p := range members {
		list = append(list, Member{ID: mc.id, Presence: p})
		conns = append(conns, mc)
	}
	h.mu.Unlock()

	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	for _, mc := range conns {
		mc.send(message{Type: "presence", Channel: channel, Members: list})
	}
}

// broadcast sends m to the channel's members other than the sender.
func (h *Hub) broadcast(from *conn, m message) {
	h.mu.Lock()
	var conns []*conn
	for mc := range h.channels[from.ref+"\x00"+m.Channel] {
		if mc != from {
			conns = append(conns, mc)
		}
	}
	h.mu.Unlock()

	for _, mc := range conns {
		mc.send(m)
	}
}

func checkChannel(name string) error {
	if name == "" || len(name) > 128 {
		return errors.New("channel names are 1-128 characters")
	}
	return nil
}
