// Package migrateyield runs the database migrations of a server that is one of
// several, of which some may still run the previous release. A migration gives
// way to their calls, and one that was cut off goes on with the next start.
package migrateyield

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
)

const (
	// lockWait is how long a migration waits for a table. PostgreSQL looks for a
	// deadlock after a second and ends whoever looked first, which is a person's
	// call as easily as the migration.
	lockWait = 100 * time.Millisecond
	// lockPause is the time the calls of the running release have between two
	// tries, and the time between two questions for the turn to migrate.
	lockPause = 200 * time.Millisecond
	// Patience is how long a migration gives way at once before it waits longer.
	Patience = time.Minute
	// longWait is how long it waits for a table after that, and the time the
	// calls then have before it asks again. Their calls to that table wait
	// behind it, so it is shorter than what they have to answer.
	longWait = 5 * time.Second
	// TurnWait is how long a start waits for the one that migrates. PostgreSQL
	// finishes the file of a server that is gone before it gives its turn back.
	TurnWait = 24 * time.Hour
	// sayEvery is how often a file that takes long, or a wait, is logged.
	sayEvery = 10 * time.Second

	codeLockNotAvailable = "55P03"
	codeDeadlock         = "40P01"
)

// sqlKeepAlive has PostgreSQL notice within about a minute that the server of
// this connection is gone without a word, and with it end its turn to migrate.
// The usual two hours are longer than a start waits.
const sqlKeepAlive = `SELECT set_config(s.name, v.value, false) FROM pg_settings s JOIN (VALUES ('tcp_keepalives_idle', '30'),
	('tcp_keepalives_interval', '10'), ('tcp_keepalives_count', '3'), ('tcp_user_timeout', '60000')) v (name, value) USING (name)`

// Driver is a driver whose migrations give way to running calls. A migration file is one transaction and keeps
// each table it changed until its end, so with a call that holds a table it
// comes to later, and waits for one it has, neither can go on. A file that
// does not get a table soon is undone as a whole and begins again.
//
// It also keeps which file it runs, in schema_migrations_run, and takes that
// back in the file's own transaction: see resume.
type Driver struct {
	database.Driver
	conn     *sql.Conn
	files    Files
	patience time.Duration
	// turn is the advisory lock of the server that migrates.
	turn string
	// held is that this connection has the turn to migrate.
	held bool
	// was and at are the version of the schema and the one it is changed to.
	was, at int
}

// Open is a driver that applies files over conn, giving way for as long as
// patience.
func Open(ctx context.Context, conn *sql.Conn, files Files, patience time.Duration) (*Driver, error) {
	d := &Driver{conn: conn, files: files, patience: patience, was: database.NilVersion, at: database.NilVersion}
	var name, schema string
	if err := conn.QueryRowContext(ctx, `SELECT current_database(), COALESCE(current_schema(), '')`).Scan(&name, &schema); err != nil {
		return nil, fmt.Errorf("reading the name of the database: %w", err)
	}
	var err error
	if d.turn, err = database.GenerateAdvisoryLockId(name, schema, postgres.DefaultMigrationsTable); err != nil {
		return nil, fmt.Errorf("naming the turn to migrate: %w", err)
	}
	if _, err := conn.ExecContext(ctx, sqlKeepAlive); err != nil {
		return nil, fmt.Errorf("setting when PostgreSQL gives a vanished server up: %w", err)
	}
	err = d.inTurn(func() error {
		// It takes the turn itself, to make the table of versions.
		own, err := postgres.WithConnection(ctx, conn, &postgres.Config{DatabaseName: name, SchemaName: schema})
		if err != nil {
			return fmt.Errorf("making the table of versions: %w", err)
		}
		d.Driver = own
		return nil
	})
	return d, err
}

// inTurn waits for the turn to migrate and calls do with it. PostgreSQL counts
// how often a connection took the turn, so do may take it once more and keep it.
//
// It asks again and again. The library waits inside one statement instead, whose
// snapshot an index built CONCURRENTLY waits for: whoever builds one would wait
// for the server that waits for it.
func (d *Driver) inTurn(do func() error) error {
	stop := every(func(since time.Duration) {
		slog.Info("waiting for another server that changes the database", "seconds", int(since.Seconds()))
	})
	defer stop()
	for mine := false; !mine; {
		// nosemgrep: semgrep.advisory-try-lock-outside-advisorylock -- the lock of the migration library, which takes it once more on this connection
		if err := d.conn.QueryRowContext(context.Background(), `SELECT pg_try_advisory_lock($1)`, d.turn).Scan(&mine); err != nil {
			return fmt.Errorf("waiting for the turn to migrate: %w", err)
		}
		if !mine {
			time.Sleep(lockPause)
		}
	}
	return both(do(), d.exec("giving the turn to migrate back", `SELECT pg_advisory_unlock($1)`, d.turn))
}

// both is err with what went wrong after it. Either may be nil.
func both(err, after error) error {
	switch {
	case err == nil:
		return after
	case after == nil:
		return err
	}
	return fmt.Errorf("changing the database: %w", errors.Join(err, after))
}

// Lock waits for the turn to migrate.
func (d *Driver) Lock() error {
	if err := d.inTurn(d.Driver.Lock); err != nil {
		return fmt.Errorf("taking the turn to migrate: %w", err)
	}
	d.held = true
	return d.exec("making the table of the migration that runs", sqlRunTable)
}

// Unlock gives the turn to the next start.
func (d *Driver) Unlock() error {
	d.held = false
	if err := d.Driver.Unlock(); err != nil {
		return fmt.Errorf("giving the turn to migrate to the next: %w", err)
	}
	return nil
}

// every calls say each time sayEvery has passed, until it is stopped.
func every(say func(since time.Duration)) (stop func()) {
	done, begun := make(chan struct{}), time.Now()
	go bgloop.Run(context.Background(), bgloop.Loop{
		Name: bgloop.NameMigrationWait, Every: sayEvery, Stop: done, Child: true,
		Body: func(context.Context) error {
			say(time.Since(begun))
			return nil
		},
	})
	return func() { close(done) }
}

// Run applies one migration file.
func (d *Driver) Run(migration io.Reader) error {
	file, err := io.ReadAll(migration)
	if err != nil {
		return fmt.Errorf("reading a migration: %w", err)
	}
	at, left := d.at, d.files.after(d.at)
	stop := every(func(since time.Duration) {
		slog.Info("a database migration is running", "version", at, "seconds", int(since.Seconds()), "left_after_it", left)
	})
	defer stop()
	if err = d.apply(file); err != nil {
		return both(errors.New(d.refusal(err)), d.keepFailure(file, err))
	}
	return nil
}

func (d *Driver) apply(file []byte) error {
	if !oneTransaction(file) {
		if err := d.dropUnfinished(file); err != nil {
			return err
		}
		return d.runFile(file)
	}
	return d.givingWay(func() error { return d.runFile(finishing(file)) })
}

// givingWay calls change until it gets every table it needs. Once its patience
// is over it waits longer for one, and never without an end: every call to a
// table waits behind whoever waits to change it.
func (d *Driver) givingWay(change func() error) error {
	said, long := false, false
	for end := time.Now().Add(d.patience); ; {
		wait, pause := lockWait, lockPause
		if time.Now().After(end) {
			wait, pause = longWait, longWait
		}
		if err := d.waitAtMost(wait); err != nil {
			return err
		}
		if err := change(); !crossed(err) {
			return both(err, d.waitAtMost(0))
		}
		if !said {
			slog.Info("a migration gives way to calls that use the same table, and begins again until it gets it", "version", d.at)
			said = true
		}
		if wait == longWait && !long {
			slog.Warn("a migration waits for somebody who uses a table for long, such as a backup, and goes on when that ends", "version", d.at)
			long = true
		}
		time.Sleep(pause)
	}
}

func (d *Driver) runFile(file []byte) error {
	if err := d.Driver.Run(bytes.NewReader(file)); err != nil {
		return fmt.Errorf("applying a migration: %w", err)
	}
	return nil
}

// waitAtMost sets how long a statement of this connection waits for a lock,
// zero for as long as it takes.
func (d *Driver) waitAtMost(wait time.Duration) error {
	return d.exec("setting how long a migration waits for a table", `SELECT set_config('lock_timeout', $1, false)`, fmt.Sprint(wait.Milliseconds()))
}

func (d *Driver) exec(doing, statement string, args ...any) error {
	if _, err := d.conn.ExecContext(context.Background(), statement, args...); err != nil {
		return fmt.Errorf(doing+": %w", err)
	}
	return nil
}

// oneTransaction reports whether PostgreSQL undoes the whole file when a part
// of it fails. An index built CONCURRENTLY stays behind unfinished.
func oneTransaction(file []byte) bool {
	for line := range strings.Lines(string(file)) {
		code, _, _ := strings.Cut(line, "--")
		if strings.Contains(strings.ToUpper(code), "CONCURRENTLY") {
			return false
		}
	}
	return true
}

// crossed reports whether a migration failed for a table that somebody else
// uses.
func crossed(err error) bool {
	code := codeOf(err)
	return code == codeLockNotAvailable || code == codeDeadlock
}

// codeOf is the code PostgreSQL refused a statement with, or "".
func codeOf(err error) string {
	if pg, ok := errors.AsType[*pq.Error](cause(err)); ok {
		return string(pg.Code)
	}
	return ""
}

// cause is the error under one of the library, which does not unwrap.
func cause(err error) error {
	if failed, ok := errors.AsType[database.Error](err); ok {
		return failed.OrigErr
	}
	return err
}
