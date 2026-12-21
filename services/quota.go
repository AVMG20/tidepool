package services

import (
	"sync"
	"time"
)

// UsageTTL is how long a user's measured storage usage is trusted.
const UsageTTL = 30 * time.Second

// Quota is the default per-user limits (users may have overrides) and a
// short-lived cache of each user's measured storage usage.
type Quota struct {
	Bytes    int64
	Projects int

	mu    sync.Mutex
	usage map[int64]measured
}

type measured struct {
	bytes int64
	at    time.Time
}

func NewQuota(bytes int64, projects int) *Quota {
	return &Quota{Bytes: bytes, Projects: projects, usage: map[int64]measured{}}
}

// Cached returns the user's measured usage while it is fresh.
func (q *Quota) Cached(userID int64) (int64, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	m, ok := q.usage[userID]
	return m.bytes, ok && time.Since(m.at) < UsageTTL
}

func (q *Quota) Remember(userID, bytes int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.usage[userID] = measured{bytes, time.Now()}
}

// Forget drops the user's measured usage, so the next check measures again.
func (q *Quota) Forget(userID int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.usage, userID)
}
