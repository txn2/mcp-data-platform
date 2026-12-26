// Package migrate provides database migration support using golang-migrate.
package migrate

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"log/slog"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/migrateyield"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrator defines the interface for database migrations.
// This allows for mocking in tests.
type migrator interface {
	Up() error
	Down() error
	Steps(n int) error
	Version() (uint, bool, error)
	// Close gives the connection the migrator holds back to the pool.
	Close() (source, database error)
}

// migratorFactory creates a migrator instance.
// This is overridden in tests to return a mock.
var migratorFactory = newMigrator

// newMigrator creates a real migrate.Migrate instance over one connection
// checked out of db, which its Close returns to the pool.
//
// The driver is built over one connection, not with the library's WithInstance. The
// driver WithInstance builds holds a connection of the pool for its life and
// closes the whole *sql.DB on Close, so its migrator could never be closed and
// every Run, Version and Steps kept one of the caller's connections: the
// platform's own pool lost one to its startup migration, and a test stepping
// down 130 revisions held 130 (#2249).
func newMigrator(db *sql.DB) (migrator, error) {
	driver, files, err := newDriver(db)
	if err != nil {
		return nil, err
	}
	m, err := migrate.NewWithInstance("iofs", files, "postgres", driver)
	if err != nil {
		_ = driver.Close()
		return nil, fmt.Errorf("creating migrator: %w", err)
	}
	m.LockTimeout = migrateyield.TurnWait
	return m, nil
}

// newDriver is the driver of one connection of db, with the files it applies.
func newDriver(db *sql.DB) (driver *migrateyield.Driver, files source.Driver, err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("creating postgres driver: %w", err)
	}
	files, err = iofs.New(migrations, "migrations")
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("creating migration source: %w", err)
	}
	driver, err = migrateyield.Open(ctx, conn, migrateyield.Files{Driver: files, DataOnly: dataOnly, LastWithoutNote: lastWithoutNote}, migrateyield.Patience)
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("creating postgres driver: %w", err)
	}
	return driver, files, nil
}

// release closes a migrator, giving its connection back to the pool. A close
// error is logged rather than returned: the migration's own outcome is what
// the caller acts on.
func release(m migrator) {
	if srcErr, dbErr := m.Close(); srcErr != nil || dbErr != nil {
		slog.Warn("closing the migrator",
			"source_error", logsan.SanitizeForLog(fmt.Sprint(srcErr)),
			"database_error", logsan.SanitizeForLog(fmt.Sprint(dbErr)))
	}
}

// Run executes all pending database migrations.
// It applies migrations in order and is idempotent - already applied migrations are skipped.
// An upgrade that ended in the middle of one goes on (internal/migrateyield).
func Run(db *sql.DB) error {
	m, err := migratorFactory(db)
	if err != nil {
		return err
	}
	defer release(m)

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("running migrations: %w", err)
	}

	version, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return fmt.Errorf("getting migration version: %w", err)
	}

	if dirty {
		slog.Warn("database migration state is dirty", "version", version)
	} else {
		slog.Info("database migrations complete", "version", version)
	}

	return nil
}

// Version returns the current migration version.
func Version(db *sql.DB) (version uint, dirty bool, err error) {
	m, err := migratorFactory(db)
	if err != nil {
		return 0, false, err
	}
	defer release(m)

	version, dirty, err = m.Version()
	if err != nil {
		return 0, false, fmt.Errorf("getting migration version: %w", err)
	}
	return version, dirty, nil
}

// Down rolls back all migrations.
// Use with caution - this will destroy all data.
func Down(db *sql.DB) error {
	m, err := migratorFactory(db)
	if err != nil {
		return err
	}
	defer release(m)

	if err := m.Down(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("rolling back migrations: %w", err)
	}

	return nil
}

// Steps applies n migrations (positive = up, negative = down).
func Steps(db *sql.DB, n int) error {
	m, err := migratorFactory(db)
	if err != nil {
		return err
	}
	defer release(m)

	if err := m.Steps(n); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("stepping migrations: %w", err)
	}

	return nil
}
