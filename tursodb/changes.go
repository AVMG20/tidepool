package tursodb

import (
	"sync"
	"time"
)

// Change is one committed row or schema change, as delivered to realtime
// subscribers, webhooks and functions. Record and OldRecord are nil for
// changes made by raw SQL, where only Table, Type and Count are known.
type Change struct {
	Project         string         `json:"project"`
	Table           string         `json:"table"`
	Type            string         `json:"type"` // INSERT, UPDATE, DELETE or SCHEMA
	Record          map[string]any `json:"record"`
	OldRecord       map[string]any `json:"old_record"`
	Count           int64          `json:"count"`
	Source          string         `json:"source"` // rest, mcp, dashboard, sql, function
	CommitTimestamp time.Time      `json:"commit_timestamp"`

	// Hidden names the table's hidden columns, which realtime strips from
	// the records it sends to clients.
	Hidden []string `json:"-"`
}

// Bus fans committed changes out to in-process subscribers. Slow
// subscribers miss changes rather than blocking writers.
type Bus struct {
	mu   sync.RWMutex
	next int
	subs map[int]subscription
}

type subscription struct {
	project string // empty means every project
	ch      chan Change
}

func NewBus() *Bus {
	return &Bus{subs: map[int]subscription{}}
}

// Subscribe returns changes for one project ("" for all projects) and a
// function that ends the subscription.
func (b *Bus) Subscribe(project string) (<-chan Change, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	id := b.next
	b.next++
	ch := make(chan Change, 512)
	b.subs[id] = subscription{project: project, ch: ch}

	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, id)
			b.mu.Unlock()
			close(ch)
		})
	}
}

func (b *Bus) Publish(c Change) {
	if c.CommitTimestamp.IsZero() {
		c.CommitTimestamp = time.Now().UTC()
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, s := range b.subs {
		if s.project != "" && s.project != c.Project {
			continue
		}
		select {
		case s.ch <- c:
		default:
		}
	}
}
