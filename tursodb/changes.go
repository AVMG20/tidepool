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
	mu     sync.RWMutex
	next   int
	subs   map[int]subscription
	queues []*Queue
}

type subscription struct {
	project string
	ch      chan Change
}

// maxQueued bounds the changes a Queue holds for a consumer that has
// stopped draining it.
const maxQueued = 100_000

// Queue collects every project's changes until its consumer drains them, so
// a write of many rows reaches webhooks and hooks whole.
type Queue struct {
	mu      sync.Mutex
	changes []Change
}

// Drain takes the changes queued since the last call.
func (q *Queue) Drain() []Change {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := q.changes
	q.changes = nil
	return out
}

func (q *Queue) push(c Change) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.changes) < maxQueued {
		q.changes = append(q.changes, c)
	}
}

func NewBus() *Bus {
	return &Bus{subs: map[int]subscription{}}
}

// Queue returns a queue of every project's changes from now on.
func (b *Bus) Queue() *Queue {
	b.mu.Lock()
	defer b.mu.Unlock()
	q := &Queue{}
	b.queues = append(b.queues, q)
	return q
}

// Subscribe returns changes for one project and a function that ends the
// subscription.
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
	for _, q := range b.queues {
		q.push(c)
	}
	for _, s := range b.subs {
		if s.project != c.Project {
			continue
		}
		select {
		case s.ch <- c:
		default:
		}
	}
}
