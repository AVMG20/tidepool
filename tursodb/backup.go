package tursodb

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	turso "turso.tech/database/tursogo"
)

// A project database runs in Turso's MVCC mode: recent commits live in its
// -log file, and the header marks the file as MVCC (bytes 18 and 19 are
// 255), which SQLite refuses to open. A snapshot is therefore made in two
// steps: VACUUM INTO writes a compacted copy of one consistent read
// snapshot (including what is still in the log) while writers carry on, and
// the copy is then switched to WAL mode, checkpointed and marked as a
// rollback-journal database, so it is a plain SQLite file.

var sqliteMagic = []byte("SQLite format 3\x00")

// Snapshot writes a consistent copy of the database to path as a standard
// SQLite file that opens in sqlite3 and in Tidepool. Writes may continue
// while it runs.
func (d *DB) Snapshot(ctx context.Context, path string) error {
	// Turso names a database's side files after its extension (x.db-log),
	// so the copy keeps .db too.
	tmp := strings.TrimSuffix(path, ".db") + ".partial.db"
	removeDatabaseFiles(tmp)
	defer removeDatabaseFiles(tmp)

	if _, err := d.SQL.ExecContext(ctx, "VACUUM INTO "+quoteString(tmp)); err != nil {
		return fmt.Errorf("snapshot %s: %w", d.Ref, err)
	}
	if err := makePlain(ctx, tmp); err != nil {
		return fmt.Errorf("snapshot %s: %w", d.Ref, err)
	}
	return os.Rename(tmp, path)
}

// makePlain turns a database file Turso wrote in MVCC mode into a plain
// SQLite database in rollback-journal mode.
func makePlain(ctx context.Context, path string) error {
	connector, err := turso.NewConnector(path)
	if err != nil {
		return err
	}
	pool := sql.OpenDB(connector)
	pool.SetMaxOpenConns(1)
	var mode string
	err = pool.QueryRowContext(ctx, "PRAGMA journal_mode = 'wal'").Scan(&mode)
	if err == nil && mode != "wal" {
		err = fmt.Errorf("switching the copy to WAL mode left it in %q mode", mode)
	}
	if err == nil {
		var busy, frames, done int
		err = pool.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &done)
	}
	if closeErr := pool.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		return errors.New("the copy's write-ahead log was not checkpointed")
	}
	return setJournalBytes(path, 1)
}

// setJournalBytes sets the file format version bytes of the header (1 for
// a rollback journal, 2 for WAL).
func setJournalBytes(path string, version byte) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	header := make([]byte, 20)
	if _, err := io.ReadFull(f, header); err != nil || !bytes.Equal(header[:16], sqliteMagic) {
		return errors.New("the copy is not a SQLite database")
	}
	if _, err := f.WriteAt([]byte{version, version}, 18); err != nil {
		return err
	}
	return f.Sync()
}

// IsSQLiteFile reports whether path starts with the SQLite file header.
func IsSQLiteFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	header := make([]byte, 16)
	_, err = io.ReadFull(f, header)
	return err == nil && bytes.Equal(header, sqliteMagic)
}

// Restore replaces the project's database with the SQLite file at src. It
// closes the open database first (waiting for running statements), and
// opens of the project wait until the new file is in place. Take a
// snapshot first if the current data may be needed.
func (m *Manager) Restore(ctx context.Context, ref, src, source string) error {
	if !refPattern.MatchString(ref) {
		return errBadReference
	}
	if !IsSQLiteFile(src) {
		return fmt.Errorf("%w: %s is not a SQLite database", ErrInvalid, filepath.Base(src))
	}

	m.mu.Lock()
	if _, busy := m.restoring[ref]; busy {
		m.mu.Unlock()
		return fmt.Errorf("%w: the database is already being restored", ErrInvalid)
	}
	done := make(chan struct{})
	m.restoring[ref] = done
	old := m.dbs[ref]
	delete(m.dbs, ref)
	m.mu.Unlock()

	err := m.replace(ref, old, src)

	m.mu.Lock()
	delete(m.restoring, ref)
	close(done)
	m.mu.Unlock()
	if err != nil {
		return err
	}

	if _, err := m.Open(ctx, ref); err != nil {
		return fmt.Errorf("open the restored database: %w", err)
	}
	m.Bus.Publish(Change{Project: ref, Type: "SCHEMA", Source: source})
	return nil
}

func (m *Manager) replace(ref string, old *DB, src string) error {
	if old != nil {
		old.SQL.Close()
	}
	// The copy sits beside the database under a name its globs don't match,
	// so a failed copy leaves the current files alone.
	tmp := filepath.Join(m.dir, "."+ref+".restore")
	defer os.Remove(tmp)
	if err := copyFile(src, tmp); err != nil {
		return err
	}
	if err := removeDatabaseFiles(m.Path(ref)); err != nil {
		return err
	}
	return os.Rename(tmp, m.Path(ref))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// removeDatabaseFiles removes a database file and its log, WAL and shared
// memory files.
func removeDatabaseFiles(path string) error {
	var errs []error
	for _, f := range []string{path, path + "-log", path + "-wal", path + "-shm"} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func quoteString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
