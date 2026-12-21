package scriptgate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/producedby"
)

// Held is one version a run is held to.
type Held struct {
	Kind, ID string
	At       producedby.HeldVersion
}

// Row is a kept version as its row records it.
type Row struct {
	At producedby.HeldVersion
	// Name is what the file is called where people see it: an asset's title,
	// which is not the name its contents are downloaded under.
	Name    string
	SHA256  string
	SavedBy string
	SavedAt time.Time
}

// Store keeps the versions runs are held to (script_run_files). A version kept
// for a run is not pruned until the run ends.
type Store interface {
	// Held are the versions a run was approved to read, or asked to.
	Held(ctx context.Context, runID string) ([]Held, error)
	// Hold keeps a version for a run.
	Hold(ctx context.Context, runID, kind, id string, version int) error
	// Version is a version's row, and whether it is kept.
	Version(ctx context.Context, kind, id string, version int) (row Row, kept bool, err error)
}

// PostgresStore implements Store.
type PostgresStore struct{ db *sql.DB }

// NewStore is the store over db.
func NewStore(db *sql.DB) *PostgresStore { return &PostgresStore{db: db} }

const (
	heldSQL = `SELECT f.file_kind, f.file_id, f.version, v.size_bytes, v.mime_type, v.bucket, v.object_key
	  FROM script_run_files f
	  LEFT JOIN file_versions v ON v.kind = f.file_kind AND v.file_id = f.file_id AND v.version = f.version
	 WHERE f.run_id = $1 AND f.gated`
	holdSQL = `INSERT INTO script_run_files (run_id, file_kind, file_id, version, gated) VALUES ($1, $2, $3, $4, TRUE)
	ON CONFLICT (run_id, file_kind, file_id) DO UPDATE SET version = EXCLUDED.version, gated = TRUE`
	versionSQL = `SELECT v.version, v.size_bytes, v.mime_type, v.bucket, v.object_key, v.sha256, v.saved_by, v.saved_at, f.name
	  FROM file_versions v JOIN stored_files f ON f.kind = v.kind AND f.file_id = v.file_id
	 WHERE v.kind = $1 AND v.file_id = $2 AND v.version = $3`
)

// Held implements Store. A version whose row is gone, its file deleted while
// the run waited, fails the run rather than let it read another.
func (s *PostgresStore) Held(ctx context.Context, runID string) ([]Held, error) {
	rows, err := s.db.QueryContext(ctx, heldSQL, runID)
	if err != nil {
		return nil, fmt.Errorf("reading the versions the run is held to: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Held
	for rows.Next() {
		var (
			h                 Held
			size              sql.NullInt64
			mime, bucket, key sql.NullString
		)
		if err := rows.Scan(&h.Kind, &h.ID, &h.At.Version, &size, &mime, &bucket, &key); err != nil {
			return nil, fmt.Errorf("reading the versions the run is held to: %w", err)
		}
		if !key.Valid {
			return nil, &GoneError{Version: h.At.Version, Kind: h.Kind}
		}
		h.At.SizeBytes, h.At.ContentType, h.At.Bucket, h.At.Key = size.Int64, mime.String, bucket.String, key.String
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the versions the run is held to: %w", err)
	}
	return out, nil
}

// GoneError is a version a run was held to that is no longer there.
type GoneError struct {
	Version int
	Kind    string
}

func (e *GoneError) Error() string {
	return fmt.Sprintf("version %d of the %s this run was to read is gone: the %s was deleted while the run waited", e.Version, e.Kind, e.Kind)
}

// Hold implements Store.
func (s *PostgresStore) Hold(ctx context.Context, runID, kind, id string, version int) error {
	if _, err := s.db.ExecContext(ctx, holdSQL, runID, kind, id, version); err != nil {
		return fmt.Errorf("keeping the version the run reads: %w", err)
	}
	return nil
}

// Version implements Store.
func (s *PostgresStore) Version(ctx context.Context, kind, id string, version int) (row Row, kept bool, err error) {
	err = s.db.QueryRowContext(ctx, versionSQL, kind, id, version).
		Scan(&row.At.Version, &row.At.SizeBytes, &row.At.ContentType, &row.At.Bucket, &row.At.Key, &row.SHA256, &row.SavedBy, &row.SavedAt, &row.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, false, nil
	}
	if err != nil {
		return Row{}, false, fmt.Errorf("reading the version: %w", err)
	}
	return row, true, nil
}
