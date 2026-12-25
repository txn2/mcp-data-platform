package scriptrename

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptindex"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore/saving"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Loader is one version that can still run and loads a library.
type Loader struct {
	ScriptID string `json:"script_id"`
	Script   string `json:"script" example:"sync-invoices"`
	Owner    string `json:"owner" example:"sam@example.com"`
	Version  int    `json:"version" example:"12"`
	// Why is why the version can run: latest (the latest saved version),
	// release (an application release pins it, Application names which),
	// approved (approved for a form or a handler) or run (a run queued or
	// running executes it).
	Why         string `json:"why" example:"release"`
	Application string `json:"application,omitempty" example:"orders-portal"`
}

// The reasons a version can run.
const (
	WhyLatest   = "latest"
	WhyRelease  = "release"
	WhyApproved = "approved"
	WhyRun      = "run"
)

// PostgresStore renames scripts in the platform's database.
type PostgresStore struct {
	*scriptstore.Store
	db *sql.DB
}

// NewStore is the store over db.
func NewStore(db *sql.DB) *PostgresStore { return &PostgresStore{Store: scriptstore.New(db), db: db} }

const nameHeldQuery = `SELECT EXISTS (SELECT 1 FROM scripts WHERE name = $1 AND id <> $2::uuid)`

const runningQuery = `SELECT EXISTS (SELECT 1 FROM script_runs WHERE script_id = $1::uuid AND status = 'running')`

// releasedInQuery is the application whose release pins the script.
const releasedInQuery = `
	SELECT a.name FROM application_parts p JOIN applications a ON a.id = p.application_id
	 WHERE p.kind = 'script' AND p.part_id = $1 AND a.current_release > 0
	 LIMIT 1`

// outputsQuery counts the files a script created that its principal ($2)
// owns: an output it names (platform.export, publish_data, an export tool
// inside a run) carries the script's id in its idempotency key
// (script.OutputIdentityKey, $3), and the producer relation records every file
// it created. moveAssetsStmt and moveCollectionsStmt move the same rows,
// deleted ones included, to the new principal ($4, and $3 for collections).
// The three repeat the predicate as text so each is one literal statement.
const outputsQuery = `
	SELECT (SELECT count(*) FROM portal_assets a
	         WHERE a.deleted_at IS NULL AND a.owner_id = $2 AND (a.idempotency_key LIKE $3 OR EXISTS (
	               SELECT 1 FROM content_producers cp WHERE cp.target_kind = 'asset' AND cp.target_id = a.id
	                  AND cp.producer_kind = 'script' AND cp.producer_id = $1 AND cp.created)))
	     + (SELECT count(*) FROM portal_collections c
	         WHERE c.deleted_at IS NULL AND c.owner_id = $2 AND EXISTS (
	               SELECT 1 FROM content_producers cp WHERE cp.target_kind = 'collection' AND cp.target_id = c.id
	                  AND cp.producer_kind = 'script' AND cp.producer_id = $1 AND cp.created))`

// renameStmt renames a script still named $2.
const renameStmt = `UPDATE scripts SET name = $3, index_text_hash = $4, updated_at = NOW() WHERE id = $1::uuid AND name = $2`

const moveAssetsStmt = `
	UPDATE portal_assets a SET owner_id = $4
	 WHERE a.owner_id = $2 AND (a.idempotency_key LIKE $3 OR EXISTS (
	       SELECT 1 FROM content_producers cp WHERE cp.target_kind = 'asset' AND cp.target_id = a.id
	          AND cp.producer_kind = 'script' AND cp.producer_id = $1 AND cp.created))`

const moveCollectionsStmt = `
	UPDATE portal_collections c SET owner_id = $3
	 WHERE c.owner_id = $2 AND EXISTS (
	       SELECT 1 FROM content_producers cp WHERE cp.target_kind = 'collection' AND cp.target_id = c.id
	          AND cp.producer_kind = 'script' AND cp.producer_id = $1 AND cp.created)`

// loadersQuery is every version of another script that can still run whose
// source may load the library $1: the latest saved, the one a release pins,
// the latest approved for each purpose, and the one each queued or running run
// executes. A source naming the library in a comment or a string matches
// too, so each is read again in Go.
const loadersQuery = `
	WITH runnable AS (
		SELECT s.id, s.version AS version, 'latest' AS why, '' AS app FROM scripts s WHERE s.id <> $2::uuid
		UNION ALL
		SELECT s.id, s.released_version, 'release', COALESCE(a.name, '')
		  FROM scripts s
		  LEFT JOIN application_parts p ON p.kind = 'script' AND p.part_id = s.id::text
		  LEFT JOIN applications a ON a.id = p.application_id
		 WHERE s.released_version IS NOT NULL AND s.id <> $2::uuid
		UNION ALL
		(SELECT DISTINCT ON (r.script_id, r.purpose) r.script_id, r.version, 'approved', ''
		   FROM approval_requests r
		  WHERE r.subject_kind = 'script_version' AND r.status = 'approved' AND r.script_id <> $2::uuid
		  ORDER BY r.script_id, r.purpose, r.version DESC)

		UNION ALL
		SELECT r.script_id, v.version, 'run', '' FROM script_runs r JOIN script_versions v ON v.id = r.script_version_id
		 WHERE r.status IN ('pending', 'running', 'waiting') AND r.script_id <> $2::uuid
	)
	SELECT DISTINCT x.id::text, s.name, s.owner_email, x.version, x.why, x.app, v.source_code
	  FROM runnable x
	  JOIN scripts s ON s.id = x.id
	  JOIN script_versions v ON v.script_id = x.id AND v.version = x.version
	 WHERE strpos(v.source_code, 'lib:' || $1 || '@') > 0
	 ORDER BY s.name, x.version`

// pgUniqueViolation is the SQLSTATE of a name another script holds.
const pgUniqueViolation = "23505"

// NameHeld reports whether a script other than exceptID holds name.
func (s *PostgresStore) NameHeld(ctx context.Context, name, exceptID string) (bool, error) {
	var held bool
	if err := s.db.QueryRowContext(ctx, nameHeldQuery, name, exceptID).Scan(&held); err != nil {
		return false, fmt.Errorf("reading the names in use: %w", err)
	}
	return held, nil
}

// Running reports whether a run of the script is running.
func (s *PostgresStore) Running(ctx context.Context, scriptID string) (bool, error) {
	var running bool
	if err := s.db.QueryRowContext(ctx, runningQuery, scriptID).Scan(&running); err != nil {
		return false, fmt.Errorf("reading the script's runs: %w", err)
	}
	return running, nil
}

// ReleasedIn is the application whose release pins the script, "" for none.
func (s *PostgresStore) ReleasedIn(ctx context.Context, scriptID string) (string, error) {
	var app string
	err := s.db.QueryRowContext(ctx, releasedInQuery, scriptID).Scan(&app)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the script's application: %w", err)
	}
	return app, nil
}

// Outputs counts the files the script created that its principal owns.
func (s *PostgresStore) Outputs(ctx context.Context, scriptID, principal string) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, outputsQuery, scriptID, principal, outputKeys(scriptID)).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting the script's files: %w", err)
	}
	return n, nil
}

// outputKeys is the LIKE pattern of the idempotency keys of a script's named
// outputs.
func outputKeys(scriptID string) string { return script.OutputIdentityKey(scriptID, "") + "%" }

// Loaders is every version of a script other than exceptID that can still run
// and loads the library.
func (s *PostgresStore) Loaders(ctx context.Context, library, exceptID string) ([]Loader, error) {
	rows, err := s.db.QueryContext(ctx, loadersQuery, library, exceptID)
	if err != nil {
		return nil, fmt.Errorf("reading what loads the library: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Loader{}
	for rows.Next() {
		var (
			l      Loader
			source string
		)
		if err := rows.Scan(&l.ScriptID, &l.Script, &l.Owner, &l.Version, &l.Why, &l.Application, &source); err != nil {
			return nil, fmt.Errorf("reading what loads the library: %w", err)
		}
		if loads(source, library) {
			out = append(out, l)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading what loads the library: %w", err)
	}
	return out, nil
}

// loads reports whether source loads the library by name, at any version.
func loads(source, library string) bool {
	for _, key := range scriptlib.LoadKeys(source) {
		if name, _, _ := strings.Cut(key, "@"); name == library {
			return true
		}
	}
	return false
}

// Rename renames the script and moves the files it created to its new
// principal, in one transaction.
func (s *PostgresStore) Rename(ctx context.Context, sc *script.Script, to string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("renaming the script: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := rename(ctx, tx, sc, to); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("renaming the script: %w", err)
	}
	return nil
}

// conflictError is a rename that is refused within a save, which the save
// answers as a conflict of versions.
type conflictError struct{ refused error }

// Error implements the error interface.
func (e *conflictError) Error() string {
	return script.ErrVersionConflict.Error() + ": " + e.refused.Error()
}

// Unwrap makes it both the conflict and the refusal.
func (e *conflictError) Unwrap() []error { return []error{script.ErrVersionConflict, e.refused} }

// WithSave is ctx whose save of a script also renames it to to, in the save's
// transaction. A name taken meanwhile fails the save as a conflict.
func (*PostgresStore) WithSave(ctx context.Context, to string) context.Context {
	return saving.With(ctx, func(ctx context.Context, tx *sql.Tx, saved *script.Script) error {
		err := rename(ctx, tx, saved, to)
		if _, refused := errors.AsType[*RefusedError](err); refused {
			return &conflictError{err}
		}
		if err != nil {
			return err
		}
		saved.Name = to
		return nil
	})
}

func rename(ctx context.Context, tx *sql.Tx, sc *script.Script, to string) error {
	renamed := *sc
	renamed.Name = to
	res, err := tx.ExecContext(ctx, renameStmt, sc.ID, sc.Name, to, indexjobs.TextHash(scriptindex.Corpus(&renamed)))
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == pgUniqueViolation {
		return &RefusedError{Msg: fmt.Sprintf("Another automation is named %s. Choose a name no other automation uses: runs are recorded under their automation's name.", to)}
	}
	if err != nil {
		return fmt.Errorf("renaming the script: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return &RefusedError{Msg: fmt.Sprintf("the automation is no longer named %s: it was renamed or removed meanwhile; read it again", sc.Name)}
	}
	if _, err := tx.ExecContext(ctx, moveAssetsStmt, sc.ID, sc.Principal(), outputKeys(sc.ID), renamed.Principal()); err != nil {
		return fmt.Errorf("moving the script's files to its new name: %w", err)
	}
	if _, err := tx.ExecContext(ctx, moveCollectionsStmt, sc.ID, sc.Principal(), renamed.Principal()); err != nil {
		return fmt.Errorf("moving the script's collections to its new name: %w", err)
	}
	return nil
}
