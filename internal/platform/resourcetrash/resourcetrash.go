// Package resourcetrash keeps deleted files (#3349, #3353). A deleted file
// stays where it is stored, with its versions, shares, attributes and project
// links, in a library nobody has; it is restored to the address it had, or
// removed for good with its stored content.
//
// What stops at once: its address, every link to it, the sites that serve it
// and the tables over it. A new file may take the address meanwhile, and the
// deleted one is then restored only once that one is moved or renamed.
package resourcetrash

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Refusals of a restore or a purge.
var (
	// ErrNotInTrash is a file that is not in Trash, or that the caller cannot
	// restore: one answer for both.
	ErrNotInTrash = errors.New("not in Trash")
	// ErrAddressTaken is another file at the address the deleted one had.
	ErrAddressTaken = errors.New("another file is at this address now: rename or move it, then restore this one")
	// ErrLibraryGone is a file of a project that was deleted since.
	ErrLibraryGone = errors.New("the project this file was in no longer exists, so there is nowhere to restore it to")
)

// parkedURI opens the address of a file in Trash. No resource address holds a
// unit separator.
const parkedURI = "\x1ftrash:"

// Store puts files into Trash and takes them out.
type Store struct {
	db    *sql.DB
	files resource.Deps
}

// New returns the Trash over db. objects holds the files' content in bucket;
// without it, removing a file for good removes its record alone.
func New(db *sql.DB, objects resource.S3Client, bucket string) *Store {
	if db == nil {
		return nil
	}
	files := resource.NewPostgresStore(db)
	versions, _ := files.(resource.VersionStore)
	return &Store{db: db, files: resource.Deps{S3Client: objects, S3Bucket: bucket, Versions: versions}}
}

const putSQL = `
	UPDATE resources SET
	       deleted_at = NOW(), deleted_by = $2,
	       deleted_from_scope = scope, deleted_from_scope_id = COALESCE(scope_id, ''), deleted_from_uri = uri,
	       scope = 'user', scope_id = $3, uri = $4 || id,
	       thumbnail_due_at = NULL, thumbnail_claimed_until = NULL
	 WHERE id = $1 AND deleted_at IS NULL`

// Put moves res to Trash. The caller has decided that by may delete it.
func (s *Store) Put(ctx context.Context, res *resource.Resource, by resource.Claims) error {
	out, err := s.db.ExecContext(ctx, putSQL, res.ID, resource.PersonAddress(by), libscope.Trash, parkedURI)
	if err != nil {
		return fmt.Errorf("moving a file to Trash: %w", err)
	}
	n, err := out.RowsAffected()
	if err != nil {
		return fmt.Errorf("moving a file to Trash: %w", err)
	}
	if n == 0 {
		return resource.ErrNoSuchResource
	}
	return nil
}

const heldColumns = `id, deleted_from_scope, deleted_from_scope_id, path, filename, display_name, description, mime_type, size_bytes,
	s3_key, thumbnail_s3_key, thumbnail_dark_s3_key, deleted_from_uri, uploader_sub, uploader_email, created_at, updated_at`

const heldSQL = `SELECT ` + heldColumns + ` FROM resources WHERE id = $1 AND deleted_at IS NOT NULL`

const forUpdate = " FOR UPDATE"

// Get reads a file in Trash as it was, at the place it was deleted from, so
// the rules that decide about a file decide about this one.
func (s *Store) Get(ctx context.Context, id string) (*resource.Resource, error) {
	return get(ctx, s.db, id, "")
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func get(ctx context.Context, db querier, id, lock string) (*resource.Resource, error) {
	var r resource.Resource
	err := db.QueryRowContext(ctx, heldSQL+lock, id).Scan(
		&r.ID, &r.Scope, &r.ScopeID, &r.Path, &r.Filename, &r.DisplayName, &r.Description, &r.MIMEType, &r.SizeBytes,
		&r.S3Key, &r.ThumbnailS3Key, &r.ThumbnailDarkS3Key, &r.URI, &r.UploaderSub, &r.UploaderEmail, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotInTrash
	}
	if err != nil {
		return nil, fmt.Errorf("reading a file in Trash: %w", err)
	}
	return &r, nil
}

// May is whether the caller may restore or remove a file in Trash: they could
// open and change it where it was.
func May(claims resource.Claims, was *resource.Resource) bool {
	return resource.CanAccessResource(claims, was) && resource.CanModifyResource(claims, was)
}

const (
	restoreSQL = `
	UPDATE resources SET
	       scope = deleted_from_scope, scope_id = NULLIF(deleted_from_scope_id, ''), uri = deleted_from_uri,
	       deleted_at = NULL, deleted_by = '', deleted_from_scope = '', deleted_from_scope_id = '', deleted_from_uri = '',
	       thumbnail_due_at = NOW()
	 WHERE id = $1`
	// The address is a file's own again, so it stops being another's former one.
	clearAliasSQL = `DELETE FROM resource_uri_aliases WHERE uri = $1`
	// The folders may have been deleted meanwhile, empty.
	foldersSQL = `
	INSERT INTO resource_folders (scope, scope_id, path, created_by)
	SELECT $1, NULLIF($2, ''), array_to_string(p.parts[1:i], '/'), $4
	  FROM (SELECT string_to_array($3, '/') AS parts) p, generate_subscripts(p.parts, 1) i
	    ON CONFLICT DO NOTHING`
)

// Restore puts a file back where it was, with everything it had except the
// tables over it, which were dropped when it was deleted. The caller has
// decided that the person may.
func (s *Store) Restore(ctx context.Context, id string) (*resource.Resource, error) {
	was, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	switch err := libscope.CheckExists(ctx, string(was.Scope), was.ScopeID); {
	case errors.Is(err, libscope.ErrNoProject):
		return nil, ErrLibraryGone
	case err != nil:
		return nil, fmt.Errorf("restoring a file: %w", err)
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if was, err = get(ctx, tx, id, forUpdate); err != nil {
			return err
		}
		return restore(ctx, tx, was)
	})
	if err != nil {
		return nil, err
	}
	return was, nil
}

func restore(ctx context.Context, tx *sql.Tx, was *resource.Resource) error {
	if _, err := tx.ExecContext(ctx, restoreSQL, was.ID); err != nil {
		if pqErr, ok := errors.AsType[*pq.Error](err); ok && pqErr.Code == "23505" {
			return ErrAddressTaken
		}
		return fmt.Errorf("restoring a file: %w", err)
	}
	if _, err := tx.ExecContext(ctx, clearAliasSQL, was.URI); err != nil {
		return fmt.Errorf("restoring a file's address: %w", err)
	}
	if _, err := tx.ExecContext(ctx, foldersSQL, string(was.Scope), was.ScopeID, was.Path, was.UploaderEmail); err != nil {
		return fmt.Errorf("restoring a file's folder: %w", err)
	}
	return nil
}

// Purge removes a file in Trash for good: its content first, then its record
// with its versions, shares and links. A content that cannot be removed keeps
// the record, so that the next try finds it.
func (s *Store) Purge(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		// Held, so that a restore waits and then finds the file gone, rather
		// than bringing back a record without its content.
		was, err := get(ctx, tx, id, forUpdate)
		if err != nil {
			return err
		}
		if err := s.files.DeleteContent(ctx, was); err != nil {
			return fmt.Errorf("removing a file's content: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM resources WHERE id = $1`, id); err != nil {
			return fmt.Errorf("removing a file: %w", err)
		}
		return nil
	})
}

// Erase is Purge by somebody: there is false when by may not delete the file,
// or it is not in Trash, so that neither answer tells which.
func (s *Store) Erase(ctx context.Context, id string, by resource.Claims) (gone *resource.Resource, there bool, err error) {
	was, err := s.Get(ctx, id)
	if errors.Is(err, ErrNotInTrash) || err == nil && !May(by, was) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := s.Purge(ctx, id); err != nil {
		return nil, true, err
	}
	return was, true, nil
}

// sweepBatch bounds one pass, so a large Trash is emptied over several.
const sweepBatch = 500

// Sweep removes for good the files deleted before before, and answers how
// many. One that cannot be removed stays for the next pass.
func (s *Store) Sweep(ctx context.Context, before time.Time) (int64, error) {
	ids, err := s.expired(ctx, before)
	if err != nil {
		return 0, err
	}
	var gone int64
	for _, id := range ids {
		switch err := s.Purge(ctx, id); {
		case err == nil:
			gone++
		case ctx.Err() != nil:
			return gone, fmt.Errorf("sweeping the files in Trash: %w", ctx.Err())
		case !errors.Is(err, ErrNotInTrash):
			slog.WarnContext(ctx, "a file in Trash was not removed", "resource_id", id, "error", logsan.SanitizeForLog(err.Error()))
		}
	}
	return gone, nil
}

func (s *Store) expired(ctx context.Context, before time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM resources WHERE deleted_at < $1 ORDER BY deleted_at LIMIT $2`, before, sweepBatch)
	if err != nil {
		return nil, fmt.Errorf("reading the files to remove: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading the files to remove: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the files to remove: %w", err)
	}
	return ids, nil
}

func (s *Store) inTx(ctx context.Context, do func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning a change in Trash: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing a change in Trash: %w", err)
	}
	return nil
}
