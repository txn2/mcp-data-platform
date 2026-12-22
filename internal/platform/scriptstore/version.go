package scriptstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/libraryuse"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/testreport"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// versionColumns is the column list read by every script_versions SELECT,
// mirrored by scanVersion so the scan order cannot drift from the query.
const versionColumns = `id, script_id, version, display_name, description,
	category, source_code, params, tags, author, author_roles, status,
	created_at, change_summary, change_agreed_by, change_agreed_at, tests,
	predates_statement_cap, author_subject`

// savedTogether is the change that saved a version and other scripts' in one
// call (#3200), null for a version saved alone: each script still here, the
// version's own first, and a count of the ones since deleted.
const savedTogether = `CASE WHEN change_id IS NULL THEN NULL ELSE (
	SELECT jsonb_build_object('others', script_versions.change_scripts - COUNT(*), 'scripts',
	           jsonb_agg(jsonb_build_object('id', s.id, 'name', s.name, 'version', o.version)
	                     ORDER BY o.script_id <> script_versions.script_id, s.name, s.id))
	  FROM script_versions o JOIN scripts s ON s.id = o.script_id
	 WHERE o.change_id = script_versions.change_id) END`

// versionSelect is the base SELECT for the version columns.
const versionSelect = "SELECT " + versionColumns + " FROM script_versions"

// scanVersion reads one row in versionColumns order, and any columns after
// them into extra, into a Version.
func scanVersion(sc rowScanner, extra ...any) (*script.Version, error) {
	v := &script.Version{}
	var paramsJSON, testsJSON []byte
	err := sc.Scan(append([]any{
		&v.ID, &v.ScriptID, &v.Version, &v.DisplayName, &v.Description,
		&v.Category, &v.Source, &paramsJSON, pq.Array(&v.Tags), &v.Author,
		pq.Array(&v.AuthorRoles), &v.Status, &v.CreatedAt,
		&v.ChangeSummary, &v.ChangeAgreedBy, &v.ChangeAgreedAt, &testsJSON,
		&v.PredatesStatementCap, &v.AuthorSubject,
	}, extra...)...)
	if err != nil {
		return nil, fmt.Errorf("scanning script version row: %w", err)
	}
	if len(testsJSON) > 0 {
		if err := json.Unmarshal(testsJSON, &v.Tests); err != nil {
			return nil, fmt.Errorf("unmarshal version tests: %w", err)
		}
	}
	if err := json.Unmarshal(paramsJSON, &v.Params); err != nil {
		return nil, fmt.Errorf("unmarshal version params: %w", err)
	}
	if v.Params == nil {
		v.Params = []script.Param{}
	}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	if v.AuthorRoles == nil {
		v.AuthorRoles = []string{}
	}
	return v, nil
}

// versionInsert carries one script_versions INSERT: the snapshot source, its
// author, and the row status.
type versionInsert struct {
	ScriptID string
	Version  int
	Snapshot *script.Script
	Author   script.Author
	Status   string
	Change   change
}

// change is what saves several scripts' versions together (#3200): its id and
// how many scripts it saves. Zero for a save of one script.
type change struct {
	ID      sql.NullString
	Scripts sql.NullInt64
}

// changeOf is the change edits make: one only when it saves versions of more
// than one script.
func changeOf(edits []script.Edit) change {
	var n int64
	for _, e := range edits {
		if script.SnapshotChanged(e.Before, e.After) {
			n++
		}
	}
	if n <= 1 {
		return change{}
	}
	return change{ID: sql.NullString{String: uuid.NewString(), Valid: true}, Scripts: sql.NullInt64{Int64: n, Valid: true}}
}

// insertVersionRow snapshots the versioned fields of ins.Snapshot as one
// immutable script_versions row within the caller's transaction.
//
// The author's roles are part of the snapshot, not metadata about it: they are
// the authority a run of this version presents (script.Author).
func insertVersionRow(ctx context.Context, tx *sql.Tx, ins versionInsert) error {
	paramsJSON, err := json.Marshal(ins.Snapshot.Params)
	if err != nil {
		return fmt.Errorf("marshal version params: %w", err)
	}
	tags := ins.Snapshot.Tags
	if tags == nil {
		tags = []string{}
	}
	roles := ins.Author.Roles
	if roles == nil {
		roles = []string{}
	}
	testsJSON, err := testsColumn(ins.Snapshot.Tests)
	if err != nil {
		return err
	}
	// change_agreed_at is the time of the save, and only for a save that
	// carried a change. A version written without running the tests (an
	// owner transfer, a description edit) keeps the report of the latest
	// version with the same source: the tests are part of the source, so
	// they found the same thing. It keeps predates_statement_cap the same way
	// (#2085): the source is what was saved before the ceiling, so a version
	// that only moves the owner or the description still runs as it did.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO script_versions (script_id, version, display_name, description,
		                             category, source_code, params, tags, author,
		                             author_roles, status, change_summary,
		                             change_agreed_by, change_agreed_at, tests,
		                             predates_statement_cap, author_subject, by_agent,
		                             change_id, change_scripts)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::text, $13::text,
		        CASE WHEN $12::text = '' THEN NULL ELSE NOW() END,
		        COALESCE($14::jsonb, (SELECT prior.tests FROM script_versions prior
		                               WHERE prior.script_id = $1 AND prior.source_code = $6
		                                 AND prior.tests IS NOT NULL
		                               ORDER BY prior.version DESC LIMIT 1)),
		        COALESCE((SELECT prior.predates_statement_cap FROM script_versions prior
		                   WHERE prior.script_id = $1 AND prior.source_code = $6
		                   ORDER BY prior.version DESC LIMIT 1), FALSE), $15, $16, $17, $18)`,
		ins.ScriptID, ins.Version, ins.Snapshot.DisplayName, ins.Snapshot.Description,
		ins.Snapshot.Category, ins.Snapshot.Source, paramsJSON, pq.Array(tags),
		ins.Author.Email, pq.Array(roles), ins.Status, ins.Snapshot.ChangeSummary, ins.Snapshot.ChangeAgreedBy,
		testsJSON, ins.Author.Subject, producedby.ByAgent(ctx), ins.Change.ID, ins.Change.Scripts)
	if err != nil {
		return fmt.Errorf("insert script version: %w", err)
	}
	return insertPins(ctx, tx, ins)
}

// insertPins records the resource versions the new version loads (#2113). A
// snapshot that carries none -- an owner transfer, a description edit --
// keeps the pins of the latest version with the same source, as it keeps that
// version's test report: the source is what was pinned.
func insertPins(ctx context.Context, tx *sql.Tx, ins versionInsert) error {
	if ins.Snapshot.ResourcePins == nil {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO script_resource_pins (version_id, module, resource_id, resource_version)
			SELECT nv.id, p.module, p.resource_id, p.resource_version
			FROM script_versions nv
			JOIN script_versions prior ON prior.script_id = nv.script_id AND prior.source_code = nv.source_code
			                          AND prior.version < nv.version
			JOIN script_resource_pins p ON p.version_id = prior.id
			WHERE nv.script_id = $1 AND nv.version = $2
			  AND prior.version = (SELECT MAX(v.version) FROM script_versions v
			                       WHERE v.script_id = $1 AND v.version < $2 AND v.source_code = nv.source_code)`,
			ins.ScriptID, ins.Version)
		if err != nil {
			return fmt.Errorf("carry script resource pins: %w", err)
		}
		return nil
	}
	for module, pin := range ins.Snapshot.ResourcePins {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO script_resource_pins (version_id, module, resource_id, resource_version)
			SELECT id, $3, $4, $5 FROM script_versions WHERE script_id = $1 AND version = $2`,
			ins.ScriptID, ins.Version, module, pin.ResourceID, pin.Version); err != nil {
			return fmt.Errorf("insert script resource pin: %w", err)
		}
	}
	return nil
}

// ResourcePins reads the resource versions a script version loads (#2113),
// keyed by module. A version that loads none has none.
func (s *Store) ResourcePins(ctx context.Context, versionID string) (map[string]script.ResourcePin, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT module, resource_id, resource_version
		FROM script_resource_pins WHERE version_id = $1`, versionID)
	if err != nil {
		return nil, fmt.Errorf("reading script resource pins: %w", err)
	}
	defer rows.Close() //nolint:errcheck // close error on read-only iteration is not actionable
	out := map[string]script.ResourcePin{}
	for rows.Next() {
		var module string
		var pin script.ResourcePin
		if err := rows.Scan(&module, &pin.ResourceID, &pin.Version); err != nil {
			return nil, fmt.Errorf("scanning script resource pin: %w", err)
		}
		out[module] = pin
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating script resource pins: %w", err)
	}
	return out, nil
}

// testsColumn is a version's test report as the tests column stores it: NULL
// when the save carried none.
func testsColumn(r *testreport.Report) (sql.NullString, error) {
	if r == nil {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal version tests: %w", err)
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

// lockScript locks and returns the full script row for the transaction, or an
// error when the script does not exist.
func lockScript(ctx context.Context, tx *sql.Tx, id string) (*script.Script, error) {
	sc, err := scanScript(tx.QueryRowContext(ctx, scriptSelect+` WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("script %s not found: %w", id, sql.ErrNoRows)
	}
	if err != nil {
		return nil, fmt.Errorf("lock script: %w", err)
	}
	return sc, nil
}

// nextVersionNumber allocates the next version number for a script. Callers
// hold the script row lock, which serializes allocation. GREATEST guards a row
// whose live version somehow exceeds its history.
func nextVersionNumber(ctx context.Context, tx *sql.Tx, scriptID string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `
		SELECT GREATEST(COALESCE(MAX(sv.version), 0),
		                (SELECT version FROM scripts WHERE id = $1)) + 1
		  FROM script_versions sv WHERE sv.script_id = $1`, scriptID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("next version number: %w", err)
	}
	return n, nil
}

// UpdateWithVersion persists sc like Update and, when any versioned snapshot
// field changed against the stored row, records a new applied version authored
// by author and advances sc.Version to it.
func (s *Store) UpdateWithVersion(ctx context.Context, sc *script.Script, author script.Author) error {
	normalizeSlices(sc)
	var indexed bool
	if err := s.withTx(ctx, "update script with version", func(tx *sql.Tx) error {
		before, err := lockScript(ctx, tx, sc.ID)
		if err != nil {
			return err
		}
		indexed, err = saveTx(ctx, tx, script.Edit{Before: before, After: sc, Author: author}, change{})
		return err
	}); err != nil {
		return err
	}
	if indexed {
		s.index.NotifyWrite(ctx, sc.ID)
	}
	return nil
}

// UpdateTogether saves the edits of several scripts as one change (#3200):
// every one, each as UpdateWithVersion saves one, or none. A script that
// differs from its Before fails them all with ErrVersionConflict. The rows are
// locked in id order, so two calls over a script in common wait for each other
// rather than deadlock, and the second finds the script changed.
func (s *Store) UpdateTogether(ctx context.Context, edits []script.Edit) error {
	ordered := slices.SortedFunc(slices.Values(edits), func(a, b script.Edit) int { return strings.Compare(a.After.ID, b.After.ID) })
	shared := changeOf(ordered)
	var indexed []string
	if err := s.withTx(ctx, "update scripts together", func(tx *sql.Tx) error {
		for _, e := range ordered {
			normalizeSlices(e.After)
			if err := lockUnchanged(ctx, tx, e.Before); err != nil {
				return err
			}
			moved, err := saveTx(ctx, tx, e, shared)
			if err != nil {
				return err
			}
			if moved {
				indexed = append(indexed, e.After.ID)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	for _, id := range indexed {
		s.index.NotifyWrite(ctx, id)
	}
	return nil
}

// lockUnchanged locks the row of a script read as before, and fails with
// ErrVersionConflict when it has changed since, or is gone.
func lockUnchanged(ctx context.Context, tx *sql.Tx, before *script.Script) error {
	saved, err := lockScript(ctx, tx, before.ID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !saved.UpdatedAt.Equal(before.UpdatedAt)) {
		return fmt.Errorf("script %q changed after this call read it: %w", before.Name, script.ErrVersionConflict)
	}
	return err
}

// saveTx writes one edit of a script whose row the transaction holds: its
// version, when a versioned field moved, and its live row. It reports whether
// the text the scripts index is built from moved.
func saveTx(ctx context.Context, tx *sql.Tx, e script.Edit, with change) (bool, error) {
	if err := snapshotIfMoved(ctx, tx, e, with); err != nil {
		return false, err
	}
	return updateTx(ctx, tx, e.After)
}

// snapshotIfMoved records a new applied version when the edit moved a versioned
// field, advancing sc.Version to it. An edit that moved nothing a snapshot
// carries writes no history: the version number is what the funnel reads back to
// know whether this edit produced a version at all.
func snapshotIfMoved(ctx context.Context, tx *sql.Tx, e script.Edit, with change) error {
	if !script.SnapshotChanged(e.Before, e.After) {
		return nil
	}
	sc := e.After
	n, err := nextVersionNumber(ctx, tx, sc.ID)
	if err != nil {
		return err
	}
	sc.Version = n
	return insertVersionRow(ctx, tx, versionInsert{
		ScriptID: sc.ID, Version: n, Snapshot: sc,
		Author: e.Author, Status: script.VersionStatusApplied, Change: with,
	})
}

// ListVersions returns every version of the script, newest first, each with
// the other scripts the same change saved.
func (s *Store) ListVersions(ctx context.Context, scriptID string) ([]script.Version, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+versionColumns+", by_agent, "+savedTogether+" FROM script_versions WHERE script_id = $1 ORDER BY version DESC", scriptID)
	if err != nil {
		return nil, fmt.Errorf("list script versions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []script.Version{}
	for rows.Next() {
		var byAgent bool
		var together []byte
		v, err := scanVersion(rows, &byAgent, &together)
		if err != nil {
			return nil, err
		}
		v.ByAgent = byAgent
		if len(together) > 0 {
			if err := json.Unmarshal(together, &v.SavedTogether); err != nil {
				return nil, fmt.Errorf("reading the scripts a version was saved with: %w", err)
			}
		}
		out = append(out, *v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate script versions: %w", err)
	}
	return out, nil
}

// GetVersion returns one version with its full source, or nil, nil when the
// script has no such version.
func (s *Store) GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx,
		versionSelect+` WHERE script_id = $1 AND version = $2`, scriptID, version))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // VersionStore contract: nil, nil means not found
	}
	if err != nil {
		return nil, fmt.Errorf("get script version: %w", err)
	}
	return v, nil
}

// GetVersionByID returns one version by id, or nil, nil when no such version
// exists. It is the runner's read: the execution gate stores an id, and only an
// id identifies one immutable snapshot for the life of the script.
func (s *Store) GetVersionByID(ctx context.Context, id string) (*script.Version, error) {
	v, err := scanVersion(s.db.QueryRowContext(ctx, versionSelect+` WHERE id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // VersionStore contract: nil, nil means not found
	}
	if err != nil {
		return nil, fmt.Errorf("get script version by id: %w", err)
	}
	return v, nil
}

// LibrarySource reads the source of one saved version of a library (#1941),
// answering scriptlib.ErrNotFound when there is no library of that name or it
// has no such version.
func (s *Store) LibrarySource(ctx context.Context, name string, version int) (string, error) {
	var source string
	err := s.db.QueryRowContext(ctx, `
		SELECT v.source_code
		  FROM script_versions v
		  JOIN scripts s ON s.id = v.script_id
		 WHERE s.library AND s.name = $1 AND v.version = $2`, name, version).Scan(&source)
	if errors.Is(err, sql.ErrNoRows) {
		return "", scriptlib.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read library %s@%d: %w", name, version, err)
	}
	return source, nil
}

// usedByStmt is every script whose current source loads the library $1 names,
// with the version it loads.
const usedByStmt = `
	SELECT s.id, s.name, s.display_name, s.owner_email, split_part(l, '@', 2)::int,
	       COALESCE((SELECT lib.version FROM scripts lib WHERE lib.library AND lib.name = $1 LIMIT 1), 0)
	  FROM scripts s, unnest(s.library_loads) AS l
	 WHERE split_part(l, '@', 1) = $1
	 ORDER BY s.name, s.owner_email`

// UsedBy lists the scripts whose current source loads the named library.
func (s *Store) UsedBy(ctx context.Context, library string) ([]libraryuse.Use, error) {
	rows, err := s.db.QueryContext(ctx, usedByStmt, library)
	if err != nil {
		return nil, fmt.Errorf("list the scripts loading %s: %w", library, err)
	}
	defer func() { _ = rows.Close() }()
	out := []libraryuse.Use{}
	for rows.Next() {
		var u libraryuse.Use
		if err := rows.Scan(&u.ScriptID, &u.Name, &u.DisplayName, &u.OwnerEmail, &u.Version, &u.Latest); err != nil {
			return nil, fmt.Errorf("scan a script loading %s: %w", library, err)
		}
		u.Behind = u.Version < u.Latest
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list the scripts loading %s: %w", library, err)
	}
	return out, nil
}

// LibraryPins is what each library loads names says beside its newest version (#3252).
func (s *Store) LibraryPins(ctx context.Context, loads []string) []scriptlib.Pin {
	return scriptlib.Pins(ctx, s.db, loads)
}

// refuseLibraryInUse refuses deleting a library another script's current
// source loads: that script would fail at its next run.
func refuseLibraryInUse(ctx context.Context, tx *sql.Tx, id string) error {
	var users []string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(array_agg(DISTINCT u.name ORDER BY u.name), '{}')
		  FROM scripts lib, scripts u, unnest(u.library_loads) AS l
		 WHERE lib.id = $1 AND lib.library AND u.id <> lib.id
		   AND split_part(l, '@', 1) = lib.name`, id).Scan(pq.Array(&users))
	if err != nil {
		return fmt.Errorf("read the scripts loading a library: %w", err)
	}
	if len(users) > 0 {
		return &libraryuse.InUseError{Users: users}
	}
	return nil
}
