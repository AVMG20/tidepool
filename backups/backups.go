// Package backups keeps snapshots of project databases on disk, under
// TIDEPOOL_STORAGE_DIR/backups/<ref>/, and restores them. Each backup is a
// plain SQLite file named <id>.db, where the id holds its time and kind.
package backups

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"app/tursodb"
)

// Kinds of backup: made by the daily schedule, by hand, or automatically
// just before a restore replaced the database.
const (
	Auto       = "auto"
	Manual     = "manual"
	PreRestore = "pre_restore"
)

// How many backups of each kind a project keeps; automatic ones follow the
// install's retention setting.
const (
	MaxManual     = 10
	MaxPreRestore = 3
)

const stamp = "20060102-150405.000"

var idPattern = regexp.MustCompile(`^(\d{8}-\d{6}\.\d{3})-(auto|manual|pre_restore)$`)

// Backup is one stored snapshot.
type Backup struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	CreatedAt time.Time `json:"created_at"`
	SizeBytes int64     `json:"size_bytes"`
}

// Filename is the name a download of the backup is saved under.
func (b Backup) Filename(ref string) string {
	return Filename(ref, b.CreatedAt)
}

// Filename is <ref>-<timestamp>.db, the name of a database download.
func Filename(ref string, at time.Time) string {
	return ref + "-" + at.UTC().Format("20060102-150405") + ".db"
}

// Store keeps the backups of every project.
type Store struct {
	dir   string
	turso *tursodb.Manager

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewStore keeps backups under dir/<ref>.
func NewStore(dir string, turso *tursodb.Manager) *Store {
	return &Store{dir: dir, turso: turso, locks: map[string]*sync.Mutex{}}
}

// Dir is where the backups are kept.
func (s *Store) Dir() string { return s.dir }

// lock serialises the backups, restores and deletes of one project.
func (s *Store) lock(ref string) func() {
	s.mu.Lock()
	l, ok := s.locks[ref]
	if !ok {
		l = &sync.Mutex{}
		s.locks[ref] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (s *Store) projectDir(ref string) (string, error) {
	if !filepath.IsLocal(ref) || strings.ContainsAny(ref, `/\.`) || ref == "" {
		return "", fmt.Errorf("%w: bad project ref", tursodb.ErrInvalid)
	}
	return filepath.Join(s.dir, ref), nil
}

// List returns the project's backups, newest first.
func (s *Store) List(ref string) ([]Backup, error) {
	dir, err := s.projectDir(ref)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".db")
		if !ok || e.IsDir() {
			continue
		}
		b, ok := parse(id)
		if !ok {
			continue
		}
		if info, err := e.Info(); err == nil {
			b.SizeBytes = info.Size()
		}
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b Backup) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, nil
}

func parse(id string) (Backup, bool) {
	m := idPattern.FindStringSubmatch(id)
	if m == nil {
		return Backup{}, false
	}
	at, err := time.ParseInLocation(stamp, m[1], time.UTC)
	if err != nil {
		return Backup{}, false
	}
	return Backup{ID: id, Kind: m[2], CreatedAt: at}, true
}

// Latest returns the newest backup of a kind, if there is one.
func (s *Store) Latest(ref, kind string) (Backup, bool) {
	list, _ := s.List(ref)
	for _, b := range list {
		if b.Kind == kind {
			return b, true
		}
	}
	return Backup{}, false
}

// Create snapshots the project's database and then keeps only the newest
// keep backups of the kind.
func (s *Store) Create(ctx context.Context, ref, kind string, keep int) (Backup, error) {
	defer s.lock(ref)()
	b, err := s.create(ctx, ref, kind)
	if err != nil {
		return b, err
	}
	return b, s.prune(ref, kind, keep)
}

func (s *Store) create(ctx context.Context, ref, kind string) (Backup, error) {
	dir, err := s.projectDir(ref)
	if err != nil {
		return Backup{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Backup{}, err
	}
	db, err := s.turso.Open(ctx, ref)
	if err != nil {
		return Backup{}, err
	}

	at := time.Now().UTC().Truncate(time.Millisecond)
	if latest, err := s.List(ref); err == nil && len(latest) > 0 && !at.After(latest[0].CreatedAt) {
		at = latest[0].CreatedAt.Add(time.Millisecond)
	}
	id := at.Format(stamp) + "-" + kind
	path := filepath.Join(dir, id+".db")
	if err := db.Snapshot(ctx, path); err != nil {
		return Backup{}, err
	}
	b, _ := parse(id)
	if info, err := os.Stat(path); err == nil {
		b.SizeBytes = info.Size()
	}
	return b, nil
}

func (s *Store) prune(ref, kind string, keep int) error {
	list, err := s.List(ref)
	if err != nil {
		return err
	}
	var errs []error
	n := 0
	for _, b := range list {
		if b.Kind != kind {
			continue
		}
		if n++; n > keep {
			errs = append(errs, s.remove(ref, b.ID))
		}
	}
	return errors.Join(errs...)
}

// File returns the path of a backup.
func (s *Store) File(ref, id string) (string, Backup, error) {
	b, ok := parse(id)
	dir, err := s.projectDir(ref)
	if err != nil {
		return "", b, err
	}
	path := filepath.Join(dir, id+".db")
	info, statErr := os.Stat(path)
	if !ok || statErr != nil {
		return "", b, fmt.Errorf("%w: backup %q does not exist (list the backups to see their ids)", tursodb.ErrNotFound, id)
	}
	b.SizeBytes = info.Size()
	return path, b, nil
}

// Delete removes a backup.
func (s *Store) Delete(ref, id string) error {
	defer s.lock(ref)()
	if _, _, err := s.File(ref, id); err != nil {
		return err
	}
	return s.remove(ref, id)
}

func (s *Store) remove(ref, id string) error {
	dir, err := s.projectDir(ref)
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, id+".db"))
}

// Restore replaces the project's database with a backup. It first backs up
// the current database (kind pre_restore), which it returns, so a restore
// can itself be undone.
func (s *Store) Restore(ctx context.Context, ref, id, source string) (Backup, error) {
	defer s.lock(ref)()
	path, _, err := s.File(ref, id)
	if err != nil {
		return Backup{}, err
	}
	safety, err := s.create(ctx, ref, PreRestore)
	if err != nil {
		return Backup{}, fmt.Errorf("back up the current database before restoring: %w", err)
	}
	if err := s.turso.Restore(ctx, ref, path, source); err != nil {
		return safety, err
	}
	// Pruned only now, so the backup being restored can't be the one that goes.
	return safety, s.prune(ref, PreRestore, MaxPreRestore)
}

// Download writes a fresh snapshot of the project's database to a
// temporary file and returns its path and a function that removes it.
func (s *Store) Download(ctx context.Context, ref string) (string, func(), error) {
	db, err := s.turso.Open(ctx, ref)
	if err != nil {
		return "", nil, err
	}
	tmp := filepath.Join(s.dir, ".downloads")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", nil, err
	}
	suffix := make([]byte, 8)
	rand.Read(suffix)
	path := filepath.Join(tmp, ref+"-"+hex.EncodeToString(suffix)+".db")
	if err := db.Snapshot(ctx, path); err != nil {
		return "", nil, err
	}
	return path, func() { os.Remove(path) }, nil
}

// RemoveProject deletes every backup of a project.
func (s *Store) RemoveProject(ref string) error {
	dir, err := s.projectDir(ref)
	if err != nil {
		return err
	}
	defer s.lock(ref)()
	return os.RemoveAll(dir)
}

// Usage is how many backups the install keeps and their size on disk.
type Usage struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

func (s *Store) Usage() Usage {
	var u Usage
	filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") && path != s.dir {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".db") {
			if info, err := d.Info(); err == nil {
				u.Count++
				u.Bytes += info.Size()
			}
		}
		return nil
	})
	return u
}
