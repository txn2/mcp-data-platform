package scriptevents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// DataHandler is one data event handler (#2439): each new version of the file
// it watches starts one run of the script while it is enabled.
type DataHandler struct {
	ID       string
	ScriptID string
	// FileKind and FileID are the file, and File what it is called: "" once
	// it is deleted.
	FileKind, FileID string
	File             string
	// Approvers are who a version is put to when the script requires its
	// approval and names nobody; none is the administrators.
	Approvers   []string
	Environment string
	Enabled     bool
	// Last is the newest version it started a run for, nil for none.
	Last *DataRun
	// NotRun is the versions it started no run for since, nil for none.
	NotRun    *VersionsNotRun
	CreatedBy string
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Reference is the file's reference.
func (h *DataHandler) Reference() string { return reference(h.FileKind, h.FileID) }

// reference is a file's reference by its kind and id.
func reference(kind, id string) string {
	if kind == approval.FileAsset {
		return refscheme.Asset + id
	}
	return refscheme.Resource + id
}

// DataRun is the last run a data event handler started.
type DataRun struct {
	Version int       `json:"version" example:"7"`
	RunID   string    `json:"run_id" example:"sr_5d21a7"`
	At      time.Time `json:"at"`
}

// VersionsNotRun is the versions a data event handler started no run for since
// the last run it did start: how many, and the last one. Its reason is the
// platform's own sentence, as NotRun's is.
type VersionsNotRun struct {
	Count   int       `json:"count" example:"2"`
	Version int       `json:"version" example:"9"`
	At      time.Time `json:"at"`
	Reason  string    `json:"reason" example:"the script is disabled"`
}

// StoredFile is a file a data event handler may watch.
type StoredFile struct {
	Kind, ID, Name, Owner string
}

// Reference is the file's reference.
func (f *StoredFile) Reference() string { return reference(f.Kind, f.ID) }

const (
	storedFileSQL = `SELECT kind, file_id, name, owner_email FROM stored_files WHERE kind = $1 AND file_id = $2`
	addressedSQL  = `SELECT kind, file_id, name, owner_email FROM stored_files WHERE kind = 'resource' AND address = ANY($1) LIMIT 1`

	dataColumns = `h.id, h.script_id, h.file_kind, h.file_id, COALESCE(f.name, ''), h.approvers, h.environment, h.enabled,
	h.last_version, h.last_run_id, h.last_run_at, h.not_run_count, h.not_run_version, h.not_run_at, h.not_run_reason,
	h.created_by, h.updated_by, h.created_at, h.updated_at`
	dataSelect = `SELECT ` + dataColumns + `
	  FROM script_data_handlers h LEFT JOIN stored_files f ON f.kind = h.file_kind AND f.file_id = h.file_id`

	// headSQL is the version a handler begins after: the newest there is, so it
	// answers what comes next and nothing that is already there.
	headSQL = `COALESCE((SELECT f.version FROM stored_files f WHERE f.kind = h.file_kind AND f.file_id = h.file_id), 0)`

	addDataSQL = `INSERT INTO script_data_handlers AS h (script_id, file_kind, file_id, approvers, environment, seen_version, created_by, updated_by, enabled)
	SELECT $1, $2, $3, $4, $5, COALESCE((SELECT f.version FROM stored_files f WHERE f.kind = $2 AND f.file_id = $3), 0), $6, $6, COALESCE($7, TRUE)
	ON CONFLICT (script_id, file_kind, file_id) DO UPDATE
	   SET approvers = EXCLUDED.approvers, updated_by = EXCLUDED.updated_by, updated_at = NOW(),
	       environment = CASE WHEN EXCLUDED.environment = '' THEN h.environment ELSE EXCLUDED.environment END,
	       seen_version = CASE WHEN h.enabled THEN h.seen_version ELSE EXCLUDED.seen_version END, enabled = COALESCE($7, h.enabled)
	RETURNING h.id, (xmax = 0)`
	enableDataSQL = `UPDATE script_data_handlers h
	   SET enabled = $2, updated_by = $3, updated_at = NOW(),
	       seen_version = CASE WHEN $2 AND NOT h.enabled THEN ` + headSQL + ` ELSE h.seen_version END
	 WHERE h.id = $1`
	changeDataSQL = `UPDATE script_data_handlers h
	   SET approvers = $2, environment = $3, updated_by = $4, updated_at = NOW(), enabled = COALESCE($5, h.enabled),
	       seen_version = CASE WHEN $5 AND NOT h.enabled THEN ` + headSQL + ` ELSE h.seen_version END
	 WHERE h.id = $1`
	deleteDataSQL = `DELETE FROM script_data_handlers WHERE id = $1`
)

// StoredFile is the file ref names, by its reference or a resource's address,
// ok false when there is none.
func (s *PostgresStore) StoredFile(ctx context.Context, ref string) (f StoredFile, ok bool, err error) {
	name := refscheme.Canon(strings.TrimSpace(ref))
	kind, id, ok := approval.FileOf(name)
	query, args := storedFileSQL, []any{kind, id}
	switch {
	case ok:
	case refscheme.IsResourceAddress(name):
		_, rest, _ := strings.Cut(name, "://")
		query, args = addressedSQL, []any{pq.Array([]string{name, refscheme.StoredResourceScheme() + "://" + rest})}
	default:
		return StoredFile{}, false, nil
	}
	err = s.db.QueryRowContext(ctx, query, args...).Scan(&f.Kind, &f.ID, &f.Name, &f.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		return StoredFile{}, false, nil
	}
	if err != nil {
		return StoredFile{}, false, fmt.Errorf("finding the file: %w", err)
	}
	return f, true, nil
}

func scanData(row interface{ Scan(...any) error }) (DataHandler, error) {
	var (
		h               DataHandler
		last            DataRun
		missed          VersionsNotRun
		lastAt, notRunA sql.NullTime
	)
	if err := row.Scan(&h.ID, &h.ScriptID, &h.FileKind, &h.FileID, &h.File, pq.Array(&h.Approvers), &h.Environment, &h.Enabled,
		&last.Version, &last.RunID, &lastAt, &missed.Count, &missed.Version, &notRunA, &missed.Reason,
		&h.CreatedBy, &h.UpdatedBy, &h.CreatedAt, &h.UpdatedAt); err != nil {
		return DataHandler{}, fmt.Errorf("reading a data event handler: %w", err)
	}
	if last.Version > 0 {
		last.At, h.Last = lastAt.Time, &last
	}
	if missed.Count > 0 {
		missed.At, h.NotRun = notRunA.Time, &missed
	}
	return h, nil
}

// named are a handler's approvers as they are stored: none is an empty list.
func named(approvers []string) any { return pq.Array(append([]string{}, approvers...)) }

// AddDataHandler has h's script run for each new version of h's file, or
// changes the handler that already does: its approvers, its environment when h
// names one. enabled turns it on or off: nil leaves one that is there as it is,
// and a new one is on (#3688). created reports a new handler.
func (s *PostgresStore) AddDataHandler(ctx context.Context, h *DataHandler, actor string, enabled *bool) (added DataHandler, created bool, err error) {
	var id string
	if err := s.db.QueryRowContext(ctx, addDataSQL, h.ScriptID, h.FileKind, h.FileID, named(h.Approvers), h.Environment, actor, enabled).
		Scan(&id, &created); err != nil {
		return DataHandler{}, false, fmt.Errorf("adding a data event handler: %w", err)
	}
	added, err = s.DataHandlerByID(ctx, id)
	return added, created, err
}

// DataHandlerByID is one data event handler.
func (s *PostgresStore) DataHandlerByID(ctx context.Context, id string) (DataHandler, error) {
	h, err := scanData(s.db.QueryRowContext(ctx, dataSelect+` WHERE h.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return DataHandler{}, ErrHandlerNotFound
	}
	return h, err
}

// DataHandlers are a script's data event handlers, by file.
func (s *PostgresStore) DataHandlers(ctx context.Context, scriptID string) ([]DataHandler, error) {
	rows, err := s.db.QueryContext(ctx, dataSelect+` WHERE h.script_id = $1 ORDER BY f.name, h.created_at`, scriptID)
	if err != nil {
		return nil, fmt.Errorf("listing data event handlers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DataHandler{}
	for rows.Next() {
		h, err := scanData(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing data event handlers: %w", err)
	}
	return out, nil
}

// EnableDataHandler turns one data event handler on or off. One turned on
// begins with the next version: those saved while it was off start nothing.
func (s *PostgresStore) EnableDataHandler(ctx context.Context, id string, enabled bool, actor string) error {
	return s.changeData(ctx, enableDataSQL, id, enabled, actor)
}

// ChangeDataHandler sets a data event handler's approvers and environment to
// h's, and turns it on or off as enabled says; nil leaves it. One turned on
// begins with the next version, as EnableDataHandler has it.
func (s *PostgresStore) ChangeDataHandler(ctx context.Context, h *DataHandler, actor string, enabled *bool) error {
	return s.changeData(ctx, changeDataSQL, h.ID, named(h.Approvers), h.Environment, actor, enabled)
}

// DeleteDataHandler removes one data event handler. The runs it started keep
// what they were started for.
func (s *PostgresStore) DeleteDataHandler(ctx context.Context, id string) error {
	return s.changeData(ctx, deleteDataSQL, id)
}

func (s *PostgresStore) changeData(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("changing a data event handler: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrHandlerNotFound
	}
	return nil
}
