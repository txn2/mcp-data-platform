package resource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/libscope"
)

// ErrFolderEmpty is returned when the library holds no folder at the path:
// no resource is filed under it and none is stored there (#1872).
var ErrFolderEmpty = errors.New("no resources are filed under that folder")

// FolderRename names a folder of one library and where it is going: another
// path there, or a path in another library (#3570).
//
// The library is part of it rather than derived from the folder, because a path
// is only unique inside one: "data/weekly" names a different folder in every
// library that has one.
type FolderRename struct {
	Library ScopeFilter
	From    string
	To      string
	// ToLibrary is the library the folder moves to; unset is its own.
	ToLibrary ScopeFilter
}

// Target is the library the folder is in after the move.
func (f FolderRename) Target() ScopeFilter {
	if f.ToLibrary.Scope == "" {
		return f.Library
	}
	return f.ToLibrary
}

// ErrFolderChanged is returned when a file was added to, taken out of or moved
// within a folder while it was being moved. Nothing was moved.
var ErrFolderChanged = errors.New("the folder changed while it was being moved; nothing was moved, so try again")

// moveFiles relocates every file of a folder move in one batch of statements,
// whatever their number (#3570): thousands of files are the same six statements
// as one. A file no longer at the address its move was checked against, and one
// added to the folder since, refuse the move.
func moveFiles(ctx context.Context, tx *sql.Tx, tree FolderRename, moves []Move) error {
	ids, paths, uris, was := make([]string, len(moves)), make([]string, len(moves)), make([]string, len(moves)), make([]string, len(moves))
	for i, m := range moves {
		ids[i], paths[i], uris[i], was[i] = m.ID, m.Path, m.URI, m.FromURI
	}
	// Every address is vacated before one is taken, for the reason
	// parkAddresses gives.
	parked, err := tx.ExecContext(ctx, `UPDATE resources r SET uri = $1 || r.id
		FROM unnest($2::text[], $3::text[]) AS m(id, uri) WHERE r.id = m.id AND r.uri = m.uri`,
		parkedURIPrefix, pq.Array(ids), pq.Array(was))
	if err != nil {
		return fmt.Errorf("vacating resource addresses: %w", err)
	}
	if n, _ := parked.RowsAffected(); n != int64(len(moves)) {
		return ErrFolderChanged
	}
	to := tree.Target()
	if _, err := tx.ExecContext(ctx, `UPDATE resources r SET
			scope = $1, scope_id = $2, path = m.path, uri = m.uri, updated_at = now(),
			embedding           = CASE WHEN r.path = m.path THEN r.embedding           ELSE NULL END,
			embedding_model     = CASE WHEN r.path = m.path THEN r.embedding_model     ELSE '' END,
			embedding_text_hash = CASE WHEN r.path = m.path THEN r.embedding_text_hash ELSE NULL END
		FROM unnest($3::text[], $4::text[], $5::text[]) AS m(id, path, uri) WHERE r.id = m.id`,
		string(to.Scope), nullID(to), pq.Array(ids), pq.Array(paths), pq.Array(uris)); err != nil {
		if isUniqueViolation(err) {
			return ErrURIConflict
		}
		return fmt.Errorf("moving the folder's files: %w", err)
	}
	if err := noneLeft(ctx, tx, tree, ids); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO resource_uri_aliases (uri, resource_id)
		SELECT was, id FROM unnest($1::text[], $2::text[], $3::text[]) AS m(was, id, uri) WHERE was <> uri
		ON CONFLICT (uri) DO UPDATE SET resource_id = EXCLUDED.resource_id, created_at = NOW()`,
		pq.Array(was), pq.Array(ids), pq.Array(uris)); err != nil {
		return fmt.Errorf("recording previous resource uris: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM resource_uri_aliases WHERE uri = ANY($1)`, pq.Array(uris)); err != nil {
		return fmt.Errorf("clearing resource uri aliases: %w", err)
	}
	return nil
}

// nullID is a library's id as the tables hold it: NULL for Global.
func nullID(lib ScopeFilter) sql.NullString {
	return sql.NullString{String: lib.ScopeID, Valid: lib.ScopeID != ""}
}

// noneLeft refuses a move that would leave a file behind: one added to the
// folder after its files were read.
func noneLeft(ctx context.Context, tx *sql.Tx, tree FolderRename, ids []string) error {
	query, args := buildFolderRowsUnder("resources", tree.Library, tree.From)
	var left int
	query += fmt.Sprintf(" AND NOT (id = ANY($%d))", len(args)+1)
	if err := tx.QueryRowContext(ctx, query, append(args, pq.Array(ids))...).Scan(&left); err != nil {
		return fmt.Errorf("counting what is left in the folder: %w", err)
	}
	if left > 0 {
		return ErrFolderChanged
	}
	return nil
}

// recordFolders records each folder the moved files are in, and its ancestors.
func recordFolders(ctx context.Context, tx *sql.Tx, lib ScopeFilter, moves []Move) error {
	seen := map[string]bool{}
	chain := []string{}
	for _, m := range moves {
		for _, p := range folderChain(m.Path) {
			if !seen[p] {
				seen[p] = true
				chain = append(chain, p)
			}
		}
	}
	if len(chain) == 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO resource_folders (scope, scope_id, path, created_by, created_at)
		SELECT $1, $2, p, '', now() FROM unnest($3::text[]) AS p ON CONFLICT DO NOTHING`,
		string(lib.Scope), nullID(lib), pq.Array(chain)); err != nil {
		return fmt.Errorf("recording folders: %w", err)
	}
	return nil
}

// FiledAt is the files whose own address is one of uris, and none an address
// only used to name.
func (s *postgresStore) FiledAt(ctx context.Context, uris []string) ([]Resource, error) {
	return s.readFiles(ctx, selectResource+` FROM resources WHERE uri = ANY($1) ORDER BY uri`, pq.Array(uris))
}

// FilesUnder is up to limit files of a folder and every folder beneath it, by
// address.
func (s *postgresStore) FilesUnder(ctx context.Context, lib ScopeFilter, path string, limit int) ([]Resource, error) {
	where, args := folderLibraryWhere(lib, 1)
	n := len(args)
	// #nosec G202 -- the predicate's values are bound as parameters.
	query := selectResource + ` FROM resources WHERE ` + where +
		fmt.Sprintf(" AND (path = $%d OR path LIKE $%d) ORDER BY path, filename, id LIMIT $%d", n+1, n+2, n+3)
	return s.readFiles(ctx, query, append(args, path, likePrefix(path)+"/%", limit)...)
}

// readFiles runs one read of whole rows.
func (s *postgresStore) readFiles(ctx context.Context, query string, args ...any) ([]Resource, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	found := []Resource{}
	for rows.Next() {
		r, err := s.scanRow(ctx, rows)
		if err != nil {
			return nil, err
		}
		found = append(found, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading files: %w", err)
	}
	return found, nil
}

// FoldersUnder is how many stored folders a library holds at and beneath path.
func (s *postgresStore) FoldersUnder(ctx context.Context, lib ScopeFilter, path string) (int, error) {
	return s.countUnder(ctx, "resource_folders", lib, path)
}

// NewFolder names a folder to create in one library.
type NewFolder struct {
	Library ScopeFilter
	Path    string
}

// CreateFolder records an empty folder (#1872). The caller must be able to add
// to the folder it is made in, which is what a folder is for: the library, or
// in Global a folder a write grant covers (#2684).
func CreateFolder(ctx context.Context, deps Deps, claims *Claims, f NewFolder) error {
	if deps.Folders == nil {
		return ErrFoldersUnsupported
	}
	if err := validateFolderTarget(f.Library, f.Path, ValidatePath); err != nil {
		return err
	}
	if !claims.CanWriteFolder(f.Library.Scope, f.Library.ScopeID, ParentFolder(f.Path)) {
		return ErrMoveForbidden
	}
	if err := libscope.CheckExists(ctx, string(f.Library.Scope), f.Library.ScopeID); err != nil {
		return err
	}
	if err := deps.Folders.CreateFolder(ctx, f.Library, f.Path, PersonAddress(*claims)); err != nil {
		return fmt.Errorf("creating folder: %w", err)
	}
	return nil
}

// DeleteFolder removes an empty folder and the empty folders beneath it
// (#1872). A folder holding files is refused: each file is deleted through the
// route that removes its stored object and its versions first. The caller
// must be able to write the folder holding it, so a folder grant's own folder
// is deleted by an administrator only (#2684).
func DeleteFolder(ctx context.Context, deps Deps, claims *Claims, f NewFolder) error {
	if deps.Folders == nil {
		return ErrFoldersUnsupported
	}
	if err := validateFolderTarget(f.Library, f.Path, validateStoredPath); err != nil {
		return err
	}
	if !claims.CanWriteFolder(f.Library.Scope, f.Library.ScopeID, ParentFolder(f.Path)) {
		return ErrMoveForbidden
	}
	if err := deps.Folders.DeleteFolder(ctx, f.Library, f.Path); err != nil {
		return fmt.Errorf("deleting folder: %w", err)
	}
	return nil
}

// ErrFoldersUnsupported is returned by the folder routes on a store that keeps
// no folders.
var ErrFoldersUnsupported = errors.New("this deployment does not store folders")

// validateFolderTarget checks the library and path a folder route names, the
// path by rule.
func validateFolderTarget(lib ScopeFilter, path string, rule func(string) error) error {
	if err := ValidateScope(lib.Scope, lib.ScopeID); err != nil {
		return err
	}
	if err := rule(path); err != nil {
		return &invalidPathError{msg: err.Error()}
	}
	return nil
}
