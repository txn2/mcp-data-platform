package migrateyield

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"regexp"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// The library marks a version dirty before its file runs and clean after it,
// each in a transaction of its own, and refuses every start in between. What a
// dirty version says of the schema depends on who left it:
//
//   - This driver keeps a row in schema_migrations_run while a file runs. The
//     file's own transaction marks the version clean, so with a row and a dirty
//     version nothing of the file happened.
//   - A release before it, up to Files.LastWithoutNote, keeps no row. PostgreSQL finishes the file of a
//     server that was killed, so the version is dirty with nothing of the file
//     or with all of it. inspect tells which.
//
// All of this is read while holding the turn to migrate, which PostgreSQL gives
// back only when nothing runs any more for whoever had it.

// maxTries is how many starts run a file that PostgreSQL refuses.
const maxTries = 3

const (
	sqlRunTable = `CREATE TABLE IF NOT EXISTS schema_migrations_run (
		version BIGINT PRIMARY KEY, was BIGINT NOT NULL, file TEXT NOT NULL DEFAULT '', tries INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '')`
	sqlRunBegins = `INSERT INTO schema_migrations_run (version, was) VALUES ($1, $2) ON CONFLICT (version) DO UPDATE SET was = EXCLUDED.was`
	sqlRunFails  = `UPDATE schema_migrations_run SET tries = CASE WHEN file = $2 THEN tries + 1 ELSE 1 END, file = $2, error = $3 WHERE version = $1`
	sqlRunOf     = `SELECT was, file, tries, error FROM schema_migrations_run WHERE version = $1`
	sqlRunEnds   = `DELETE FROM schema_migrations_run`
	sqlClean     = `UPDATE schema_migrations SET dirty = FALSE`

	// sqlUnfinished is the statement that drops an index PostgreSQL did not finish.
	sqlUnfinished = `SELECT 'DROP INDEX CONCURRENTLY IF EXISTS ' || quote_ident(c.relname) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname = $1 AND c.relnamespace = current_schema()::regnamespace AND NOT i.indisvalid`

	// sqlSchema is one value for everything the schema defines, in no order, so
	// that a column taken away and added again makes no difference.
	sqlSchema = `WITH ns AS (SELECT current_schema()::regnamespace::oid AS id), rel AS (SELECT c.* FROM pg_class c, ns WHERE c.relnamespace = ns.id)
		SELECT md5(COALESCE(string_agg(d, '|' ORDER BY d), '')) FROM (
			SELECT concat_ws(' ', 'rel', relname, relkind, relispartition, reloptions::text, obj_description(oid, 'pg_class')) AS d FROM rel
			UNION ALL SELECT concat_ws(' ', 'col', r.relname, a.attname, format_type(a.atttypid, a.atttypmod), a.attnotnull, a.attidentity, a.attgenerated,
				a.attstattarget, a.attstorage, pg_get_expr(f.adbin, f.adrelid), col_description(r.oid, a.attnum))
				FROM rel r JOIN pg_attribute a ON a.attrelid = r.oid AND a.attnum > 0 AND NOT a.attisdropped
				LEFT JOIN pg_attrdef f ON f.adrelid = a.attrelid AND f.adnum = a.attnum WHERE r.relkind IN ('r', 'p', 'v', 'm')
			UNION ALL SELECT concat_ws(' ', 'con', r.relname, c.conname, pg_get_constraintdef(c.oid)) FROM rel r JOIN pg_constraint c ON c.conrelid = r.oid
			UNION ALL SELECT concat_ws(' ', 'idx', pg_get_indexdef(i.indexrelid), i.indisvalid) FROM rel r JOIN pg_index i ON i.indexrelid = r.oid
			UNION ALL SELECT concat_ws(' ', 'view', relname, pg_get_viewdef(oid)) FROM rel WHERE relkind IN ('v', 'm')
			UNION ALL SELECT concat_ws(' ', 'trg', t.tgenabled, pg_get_triggerdef(t.oid)) FROM rel r JOIN pg_trigger t ON t.tgrelid = r.oid WHERE NOT t.tgisinternal
			UNION ALL SELECT pg_get_functiondef(p.oid) FROM pg_proc p, ns WHERE p.pronamespace = ns.id AND p.prokind IN ('f', 'p')
			UNION ALL SELECT concat_ws(' ', 'enum', t.typname, e.enumlabel) FROM pg_type t JOIN ns ON t.typnamespace = ns.id JOIN pg_enum e ON e.enumtypid = t.oid
			UNION ALL SELECT concat_ws(' ', 'ext', extname) FROM pg_extension
			UNION ALL SELECT concat_ws(' ', 'words', c.cfgname, m.maptokentype, m.mapseqno, m.mapdict::regdictionary)
				FROM pg_ts_config c JOIN ns ON c.cfgnamespace = ns.id LEFT JOIN pg_ts_config_map m ON m.mapcfg = c.oid
		) s`
)

// Files are the migrations of this release.
type Files struct {
	source.Driver
	// DataOnly are the files that leave the schema as it is, so that nothing
	// shows whether one ran, and whether each can run a second time.
	DataOnly map[uint]bool
	// LastWithoutNote is the last file of the releases that kept no note of the
	// file they ran. Nothing of a later one is there while its version is dirty,
	// also when the note is gone.
	LastWithoutNote uint
}

// after is how many files come after version.
func (f Files) after(version int) int {
	n := 0
	next, err := f.First()
	if version >= 0 {
		next, err = f.Next(uint(version))
	}
	for ; err == nil; next, err = f.Next(next) {
		n++
	}
	return n
}

// before is the version that the file of version changes.
func (f Files) before(version uint) (int, error) {
	prev, err := f.Prev(version)
	if errors.Is(err, fs.ErrNotExist) {
		return database.NilVersion, nil
	}
	if err != nil {
		return 0, fmt.Errorf("finding the migration before %d: %w", version, err)
	}
	return number(prev), nil
}

// number is the version of a file as the library writes it.
func number(version uint) int {
	if version > math.MaxInt {
		return database.NilVersion
	}
	return int(version)
}

func read(file io.ReadCloser, _ string, err error) ([]byte, error) {
	if err != nil {
		return nil, fmt.Errorf("opening a migration: %w", err)
	}
	defer func() { _ = file.Close() }()
	out, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("reading a migration: %w", err)
	}
	return out, nil
}

// SetVersion marks version as the one the schema is changed to, or has.
func (d *Driver) SetVersion(version int, dirty bool) error {
	if dirty {
		d.at = version
		if err := d.exec("noting which migration runs", sqlRunBegins, version, d.was); err != nil {
			return err
		}
	}
	if err := d.Driver.SetVersion(version, dirty); err != nil {
		return fmt.Errorf("setting the version of the database: %w", err)
	}
	if dirty {
		return nil
	}
	d.was = version
	return d.exec("noting that no migration runs", sqlRunEnds)
}

// Version is the version of the schema. With the turn to migrate it is the one
// to go on from, also when an earlier start was cut off.
func (d *Driver) Version() (version int, dirty bool, err error) {
	version, dirty, err = d.Driver.Version()
	if err != nil {
		return 0, false, fmt.Errorf("reading the version of the database: %w", err)
	}
	if !d.held {
		return version, dirty, nil
	}
	if dirty {
		if version, err = d.resume(version); err != nil {
			return 0, false, err
		}
	}
	d.was = version
	return version, false, nil
}

// resume sets the version back to what the schema has, after a start that
// ended before its file did.
func (d *Driver) resume(version int) (int, error) {
	var file []byte
	if version >= 0 {
		var err error
		if file, err = read(d.files.ReadUp(uint(version))); errors.Is(err, fs.ErrNotExist) {
			return 0, fmt.Errorf("a newer release began to change the database to version %d, which this release does not know; "+
				"start the newer release, so that it can finish: %w", version, migrate.ErrDirty{Version: version})
		} else if err != nil {
			return 0, err
		}
	}
	was, err := d.whatWas(version, file)
	if err != nil {
		return 0, fmt.Errorf("going on with a migration that was cut off: %w", err)
	}
	slog.Info("an earlier start ended during a database migration, and this one goes on", "version", version, "database_has", was)
	if err := d.Driver.SetVersion(was, false); err != nil {
		return 0, fmt.Errorf("setting the version of the database: %w", err)
	}
	// What PostgreSQL refused stays noted until the file is applied.
	return was, d.exec("taking back which migration ran", `DELETE FROM schema_migrations_run WHERE tries = 0`)
}

// whatWas is the version the schema has. file changes it to version.
func (d *Driver) whatWas(version int, file []byte) (int, error) {
	var was, tries int
	var ran, refused string
	err := d.conn.QueryRowContext(context.Background(), sqlRunOf, version).Scan(&was, &ran, &tries, &refused)
	switch {
	case errors.Is(err, sql.ErrNoRows) && version >= 0:
		return d.inspect(uint(version), file)
	case errors.Is(err, sql.ErrNoRows):
		return 0, migrate.ErrDirty{Version: version}
	case err != nil:
		return 0, fmt.Errorf("reading which migration ran: %w", err)
	case tries >= maxTries && ran == sum(file):
		return 0, fmt.Errorf("version %d failed at %d starts and is not tried again: %s; nothing of it is in the database; "+
			"the log of PostgreSQL has its full message; repair the cause, run UPDATE schema_migrations_run SET tries = 0, and start again", version, tries, refused)
	}
	return was, nil
}

// inspect is the version the schema has after an earlier release was cut off
// at the file of version: that one, or the one before. It changes nothing.
func (d *Driver) inspect(version uint, file []byte) (int, error) {
	before, err := d.files.before(version)
	if err != nil {
		return 0, err
	}
	again, dataOnly := d.files.DataOnly[version]
	if dataOnly && !again {
		return 0, fmt.Errorf("migration %d changes data only, and nothing shows whether it ran; if it did, run UPDATE schema_migrations SET dirty = FALSE, "+
			"and if not, run UPDATE schema_migrations SET version = %d, dirty = FALSE; then start again", version, before)
	}
	if version > d.files.LastWithoutNote || dataOnly || !oneTransaction(file) {
		return before, nil
	}
	if ran, err := d.isThere(version, file); err != nil || !ran {
		return before, err
	}
	return number(version), nil
}

// isThere reports whether the schema has what the file of version does.
func (d *Driver) isThere(version uint, file []byte) (bool, error) {
	ran, err := d.changesNothing(file)
	if err == nil || codeOf(err) == "" {
		return ran, err
	}
	// The file is refused: because it ran, or for what the start will show.
	down, err := read(d.files.ReadDown(version))
	if err != nil {
		return false, err
	}
	ran, err = d.changesNothing(down, file)
	if codeOf(err) != "" {
		return false, nil
	}
	return ran, err
}

// changesNothing reports whether the schema is the same after files as before.
// They are undone in any case.
func (d *Driver) changesNothing(files ...[]byte) (same bool, err error) {
	err = d.givingWay(func() error {
		tx, err := d.conn.BeginTx(context.Background(), nil)
		if err != nil {
			return fmt.Errorf("trying a migration: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		var before, after string
		if err := tx.QueryRowContext(context.Background(), sqlSchema).Scan(&before); err != nil {
			return fmt.Errorf("reading the schema: %w", err)
		}
		for _, file := range files {
			if _, err := tx.ExecContext(context.Background(), string(file)); err != nil {
				return fmt.Errorf("trying a migration: %w", err)
			}
		}
		if err := tx.QueryRowContext(context.Background(), sqlSchema).Scan(&after); err != nil {
			return fmt.Errorf("reading the schema: %w", err)
		}
		same = before == after
		return nil
	})
	return same, err
}

// finishing is file with the statements that say it is done, as one
// transaction with it.
func finishing(file []byte) []byte {
	return bytes.Join([][]byte{file, []byte(sqlClean), []byte(sqlRunEnds)}, []byte("\n;"))
}

// keepFailure keeps what PostgreSQL refuses about a file, so that starts do not
// run it without end. A lost connection, a full disk or a table in use says
// nothing about the file.
func (d *Driver) keepFailure(file []byte, failed error) error {
	code := codeOf(failed)
	if code == "" {
		return nil
	}
	switch code[:2] {
	case "08", "40", "53", "55", "57", "58":
		return nil
	}
	return d.exec("keeping why a migration failed", sqlRunFails, d.at, sum(file), d.refusal(failed))
}

// refusal is what may be kept and logged of an error of the file that runs: its
// kind, the file and the line. The library's text has the whole file, and
// PostgreSQL's a row or a value of one.
func (d *Driver) refusal(failed error) string {
	version, read, way := d.at, d.files.ReadUp, "up"
	if d.was > d.at {
		version, read, way = d.was, d.files.ReadDown, "down"
	}
	name := ""
	if version >= 0 {
		if file, title, err := read(uint(version)); err == nil {
			_ = file.Close()
			name = title
		}
	}
	said := []string{"the connection to PostgreSQL failed"}
	if refused, ok := errors.AsType[*pq.Error](cause(failed)); ok {
		said[0] = fmt.Sprintf("%s (SQLSTATE %s)", refused.Code.Name(), refused.Code)
		if refused.Constraint != "" {
			said = append(said, fmt.Sprintf("constraint %s of %s", refused.Constraint, refused.Table))
		}
	}
	said = append(said, fmt.Sprintf("in migration %d %s", version, name), way)
	if wrapped, ok := errors.AsType[database.Error](failed); ok && wrapped.Line > 0 {
		said = append(said, fmt.Sprintf("line %d", wrapped.Line))
	}
	return logsan.SanitizeForLog(strings.Join(said, ", "))
}

func sum(file []byte) string {
	h := sha256.Sum256(file)
	return hex.EncodeToString(h[:])
}

var concurrent = regexp.MustCompile(`(?i)CREATE\s+(?:UNIQUE\s+)?INDEX\s+CONCURRENTLY\s+(?:IF\s+NOT\s+EXISTS\s+)?(\w+)`)

// dropUnfinished drops the indexes that file builds CONCURRENTLY and an earlier
// start did not finish: IF NOT EXISTS would keep them, and no query uses them.
func (d *Driver) dropUnfinished(file []byte) error {
	for _, match := range concurrent.FindAllSubmatch(file, -1) {
		var drop string
		err := d.conn.QueryRowContext(context.Background(), sqlUnfinished, string(match[1])).Scan(&drop)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("looking for an unfinished index: %w", err)
		}
		if err := d.exec("dropping an unfinished index", drop); err != nil {
			return err
		}
	}
	return nil
}
