// Package tursodb is Tidepool's data plane: every project owns one Turso
// database file, opened in MVCC mode so writers run concurrently.
package tursodb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	turso "turso.tech/database/tursogo"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalid      = errors.New("invalid")
	refPattern      = regexp.MustCompile(`^[a-z0-9]{6,32}$`)
	errBadReference = fmt.Errorf("%w: project ref must be 6-32 lowercase letters or digits", ErrInvalid)
)

// Manager opens and caches one *DB per project ref.
type Manager struct {
	dir   string
	Bus   *Bus
	mu    sync.Mutex
	dbs   map[string]*DB
	hooks []Hook

	readers     []ReadHook
	renameHooks []TableRenameHook
	openHooks   []OpenHook

	// restoring holds the refs whose files Restore is replacing; Open
	// waits for the channel to close.
	restoring map[string]chan struct{}
}

func NewManager(dir string) *Manager {
	return &Manager{dir: dir, Bus: NewBus(), dbs: map[string]*DB{}, restoring: map[string]chan struct{}{}}
}

// OnWrite registers a hook that runs inside the transaction of every row
// write made through Insert, Update and Delete. Register hooks at startup.
func (m *Manager) OnWrite(h Hook) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hooks = append(m.hooks, h)
}

// OpenHook prepares a project database when it's opened, before anyone
// uses it.
type OpenHook func(ctx context.Context, db *DB) error

// OnOpen registers a hook that runs each time a project database is opened:
// on first use after startup, on creation and after a restore. Register
// hooks at startup.
func (m *Manager) OnOpen(h OpenHook) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.openHooks = append(m.openHooks, h)
}

func (m *Manager) Dir() string { return m.dir }

func (m *Manager) Path(ref string) string {
	return filepath.Join(m.dir, ref+".db")
}

// Create makes a new, empty project database.
func (m *Manager) Create(ctx context.Context, ref string) (*DB, error) {
	if !refPattern.MatchString(ref) {
		return nil, errBadReference
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(m.Path(ref)); err == nil {
		return nil, fmt.Errorf("%w: database %s already exists", ErrInvalid, ref)
	}

	return m.Open(ctx, ref)
}

// Open returns the cached database for ref, opening it on first use.
func (m *Manager) Open(ctx context.Context, ref string) (*DB, error) {
	if !refPattern.MatchString(ref) {
		return nil, errBadReference
	}

	m.mu.Lock()
	for {
		done, busy := m.restoring[ref]
		if !busy {
			break
		}
		m.mu.Unlock()
		select {
		case <-done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		m.mu.Lock()
	}
	if db, ok := m.dbs[ref]; ok {
		m.mu.Unlock()
		return db.wait(ctx)
	}
	db, err := m.connect(ctx, ref)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}
	m.dbs[ref] = db
	hooks := append([]OpenHook(nil), m.openHooks...)
	m.mu.Unlock()

	for _, h := range hooks {
		if db.openErr = h(ctx, db); db.openErr != nil {
			break
		}
	}
	if db.openErr != nil {
		m.mu.Lock()
		if m.dbs[ref] == db {
			delete(m.dbs, ref)
		}
		m.mu.Unlock()
		db.SQL.Close()
	}
	close(db.opened)
	return db.wait(ctx)
}

func (m *Manager) connect(ctx context.Context, ref string) (*DB, error) {
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return nil, err
	}
	connector, err := turso.NewConnector(m.Path(ref))
	if err != nil {
		return nil, err
	}
	pool := sql.OpenDB(foreignKeys{connector})
	pool.SetMaxOpenConns(16)
	pool.SetMaxIdleConns(4)

	var mode string
	if err := pool.QueryRowContext(ctx, "PRAGMA journal_mode = 'mvcc'").Scan(&mode); err != nil {
		pool.Close()
		return nil, fmt.Errorf("enable mvcc: %w", err)
	}
	return &DB{Ref: ref, SQL: pool, manager: m, opened: make(chan struct{})}, nil
}

// wait returns the database once its open hooks have run.
func (d *DB) wait(ctx context.Context) (*DB, error) {
	select {
	case <-d.opened:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if d.openErr != nil {
		return nil, fmt.Errorf("open project database %s: %w", d.Ref, d.openErr)
	}
	return d, nil
}

// Delete closes and removes the project's database files.
func (m *Manager) Delete(ref string) error {
	if !refPattern.MatchString(ref) {
		return errBadReference
	}

	m.mu.Lock()
	if db, ok := m.dbs[ref]; ok {
		db.SQL.Close()
		delete(m.dbs, ref)
	}
	m.mu.Unlock()

	matches, _ := filepath.Glob(m.Path(ref) + "*")
	for _, f := range matches {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}

	return nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for ref, db := range m.dbs {
		db.SQL.Close()
		delete(m.dbs, ref)
	}
}

func (m *Manager) writeHooks() []Hook {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Hook(nil), m.hooks...)
}

// DB is one project's database.
type DB struct {
	Ref     string
	SQL     *sql.DB
	manager *Manager

	metaMu    sync.Mutex
	metaReady bool

	// opened is closed once the open hooks have run, with openErr.
	opened  chan struct{}
	openErr error
}

// Size returns the database's size on disk in bytes, including its logs.
func (d *DB) Size() int64 {
	var total int64
	matches, _ := filepath.Glob(d.manager.Path(d.Ref) + "*")
	for _, f := range matches {
		if info, err := os.Stat(f); err == nil {
			total += info.Size()
		}
	}
	return total
}

// foreignKeys turns on foreign key enforcement for every new connection,
// since SQLite (and Turso) leave it off by default and it is a per-connection
// setting.
type foreignKeys struct{ driver.Connector }

func (c foreignKeys) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	exec, ok := conn.(driver.ExecerContext)
	if !ok {
		conn.Close()
		return nil, errors.New("tursodb: the driver cannot execute statements on a connection")
	}
	if _, err := exec.ExecContext(ctx, "PRAGMA foreign_keys = ON", nil); err != nil {
		conn.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	return conn, nil
}
