// Package regstore is the PostgreSQL store table registrations are kept in.
// It is apart from the registrar so the registrar's package holds the rules
// and this one holds the SQL.
package regstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/tablename"

	"github.com/lib/pq"
)

// postgresStore is the PostgreSQL implementation of tableregister.Store.
type postgresStore struct {
	db *sql.DB
}

// NewPostgresStore creates a registration store backed by PostgreSQL.
func NewPostgresStore(db *sql.DB) tableregister.Store {
	return &postgresStore{db: db}
}

// selectColumns is the column list every read shares, in the order scanRow
// expects them.
const selectColumns = `id, source_kind, source_id, connection_name, catalog_name,
	schema_name, table_name, location, columns, registered_by, registered_at, follow, repair, follow_error, format,
	all_varchar, headerless, columns_given, converted_key, row_count, conversion_state, conversion_read_bytes,
	conversion_total_bytes, conversion_error, conversion_at, conversion_token, columns_asked, revision, changed_by, changed_at`

// uniqueViolation is the PostgreSQL SQLSTATE for a unique-constraint breach.
const uniqueViolation = "23505"

// Insert records a registration, reporting a name collision as tableregister.ErrNameTaken.
func (s *postgresStore) Insert(ctx context.Context, r tableregister.Registration) error {
	cols, err := json.Marshal(nonNilColumns(r.Columns))
	if err != nil {
		return fmt.Errorf("encoding registration columns: %w", err)
	}
	asked, err := json.Marshal(nonNilColumns(r.Asked))
	if err != nil {
		return fmt.Errorf("encoding the columns asked for: %w", err)
	}
	const q = `INSERT INTO table_registrations
		(id, source_kind, source_id, connection_name, catalog_name, schema_name,
		 table_name, location, columns, registered_by, registered_at, follow, repair, format, all_varchar,
		 headerless, columns_given, converted_key, row_count, conversion_state, conversion_total_bytes,
		 conversion_token, conversion_at, columns_asked, revision, changed_by, changed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW(), $11, $12, $13, $14, $15, $16, $17, $18, $19, $20,
		 $21, CASE WHEN $19 = '' THEN NULL ELSE NOW() END, $22,
		 GREATEST($23, 1), $24, CASE WHEN $23 > 1 THEN NOW() END)`
	_, err = s.db.ExecContext(ctx, q,
		r.ID, r.SourceKind, r.SourceID, r.Connection, r.Catalog, r.Schema,
		r.Table, r.Location, cols, r.RegisteredBy, r.Follow, r.Repair, r.FormatOrDefault(), r.AllVarchar,
		r.Headerless, r.ColumnsGiven, r.ConvertedKey, r.Rows, r.State, r.TotalBytes, r.Token, asked, r.Revision, r.ChangedBy)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == uniqueViolation {
			return tableregister.ErrNameTaken
		}
		return fmt.Errorf("inserting registration: %w", err)
	}
	return nil
}

// nonNilColumns keeps an empty column list encoding as [] rather than null, so
// the JSONB column never holds a value the NOT NULL default was written to
// avoid.
func nonNilColumns(cols []tableregister.Column) []tableregister.Column {
	if cols == nil {
		return []tableregister.Column{}
	}
	return cols
}

// Get reads one registration by id.
func (s *postgresStore) Get(ctx context.Context, id string) (*tableregister.Registration, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+selectColumns+` FROM table_registrations WHERE id = $1`, id)
	reg, err := scanRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, tableregister.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading registration: %w", err)
	}
	return reg, nil
}

// ByName returns the registration holding a name, or nil when it is free. A
// missing row is not an error here: the caller is asking whether the name is
// taken, and "no" is an answer.
func (s *postgresStore) ByName(ctx context.Context, connection, catalog, schema, table string) (*tableregister.Registration, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+selectColumns+` FROM table_registrations
		 WHERE connection_name = $1 AND catalog_name = $2 AND schema_name = $3 AND table_name = $4`,
		connection, catalog, schema, table)
	reg, err := scanRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // the caller asked whether the name is taken; "no" is an answer
	}
	if err != nil {
		return nil, fmt.Errorf("reading registration by name: %w", err)
	}
	return reg, nil
}

// BySource returns every registration over one resource or asset.
func (s *postgresStore) BySource(ctx context.Context, kind, sourceID string) ([]tableregister.Registration, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+selectColumns+` FROM table_registrations
		 WHERE source_kind = $1 AND source_id = $2
		 ORDER BY registered_at DESC, id`, kind, sourceID)
	if err != nil {
		return nil, fmt.Errorf("listing registrations of a source: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	return collectRows(rows)
}

// ForSources returns the registrations of many sources of one kind.
func (s *postgresStore) ForSources(ctx context.Context, kind string, sourceIDs []string) (map[string][]tableregister.Registration, error) {
	if len(sourceIDs) == 0 {
		return map[string][]tableregister.Registration{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+selectColumns+` FROM table_registrations
		 WHERE source_kind = $1 AND source_id = ANY($2)
		 ORDER BY registered_at DESC, id`, kind, pq.Array(sourceIDs))
	if err != nil {
		return nil, fmt.Errorf("listing registrations of several sources: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	all, err := collectRows(rows)
	if err != nil {
		return nil, err
	}
	bySource := make(map[string][]tableregister.Registration, len(sourceIDs))
	for _, reg := range all {
		bySource[reg.SourceID] = append(bySource[reg.SourceID], reg)
	}
	return bySource, nil
}

// Delete removes one registration, reporting a miss as tableregister.ErrNotFound.
func (s *postgresStore) Delete(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM table_registrations WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("deleting registration: %w", err)
	}
	// A delete that matched nothing is reported rather than swallowed: the
	// caller asked to remove a specific registration, and silence would read
	// as success on an id that was never there.
	return oneRowOrNotFound(res)
}

// DeleteAt removes one registration unless somebody changed it since the
// revision.
func (s *postgresStore) DeleteAt(ctx context.Context, id string, revision int) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM table_registrations WHERE id = $1 AND revision = $2`, id, revision)
	if err != nil {
		return fmt.Errorf("deleting registration: %w", err)
	}
	return s.over(ctx, res, id, revision)
}

// Relocate moves a registration onto the directory a follow pointed its table
// at, with the columns, the format and the converted file read from the file
// there, and clears the record of any earlier follow that failed. A move a
// conversion made (moved.Token set) is written only while the registration
// still waits on that conversion: a later one took its place otherwise, and
// the row is not found. Any other move is written over the revision it was made
// from, with what the table does when its file changes.
func (s *postgresStore) Relocate(ctx context.Context, id string, moved tableregister.Registration) error {
	cols, err := json.Marshal(nonNilColumns(moved.Columns))
	if err != nil {
		return fmt.Errorf("encoding registration columns: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE table_registrations SET location = $2, columns = $3, format = $4, converted_key = $5, follow_error = '',
		 row_count = $6, conversion_state = '', conversion_read_bytes = 0, conversion_total_bytes = 0,
		 conversion_error = '', conversion_at = NULL, conversion_token = '',
		 headerless = $8, columns_given = $9, all_varchar = $10, columns_asked = '[]',
		 follow = CASE WHEN $7 = '' THEN $13 ELSE follow END, repair = CASE WHEN $7 = '' THEN $14 ELSE repair END,
		 revision = revision + 1, changed_by = $11, changed_at = NOW()
		 WHERE id = $1 AND CASE WHEN $7 = '' THEN revision = $12 ELSE conversion_token = $7 END`,
		id, moved.Location, cols, moved.FormatOrDefault(), moved.ConvertedKey, moved.Rows, moved.Token,
		moved.Headerless, moved.ColumnsGiven, moved.AllVarchar, moved.ChangedBy, moved.Revision, moved.Follow, moved.Repair)
	if err != nil {
		return fmt.Errorf("relocating registration: %w", err)
	}
	if moved.Token != "" {
		return oneRowOrNotFound(res)
	}
	return s.over(ctx, res, id, moved.Revision)
}

// SetFollow records what the table does when its file changes, and who said so.
func (s *postgresStore) SetFollow(ctx context.Context, id string, c tableregister.FollowChoice) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE table_registrations SET follow = $2, repair = $3,
		 revision = revision + 1, changed_by = $4, changed_at = NOW() WHERE id = $1 AND revision = $5`,
		id, c.Follow, c.Repair, c.By, c.Revision)
	if err != nil {
		return fmt.Errorf("recording what a table does when its file changes: %w", err)
	}
	return s.over(ctx, res, id, c.Revision)
}

// ClaimConversion makes a conversion the one the registration waits on, and
// records the change of the person who asked for it, if one did.
func (s *postgresStore) ClaimConversion(ctx context.Context, id string, c tableregister.Claim) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE table_registrations SET conversion_state = 'converting', conversion_token = $2,
		 conversion_read_bytes = 0, conversion_total_bytes = $3, conversion_error = '', conversion_at = NOW(),
		 follow = CASE WHEN $4 = '' THEN follow ELSE $5 END, repair = CASE WHEN $4 = '' THEN repair ELSE $6 END,
		 revision = CASE WHEN $4 = '' THEN revision ELSE revision + 1 END,
		 changed_by = CASE WHEN $4 = '' THEN changed_by ELSE $4 END,
		 changed_at = CASE WHEN $4 = '' THEN changed_at ELSE NOW() END
		 WHERE id = $1 AND revision = $7`, id, c.Token, c.Total, c.By, c.Follow, c.Repair, c.Revision)
	if err != nil {
		return fmt.Errorf("claiming the conversion: %w", err)
	}
	return s.over(ctx, res, id, c.Revision)
}

// ReportConversion records how far the conversion named by c.Token is, or that
// it failed, and reports false when the registration waits on it no more.
func (s *postgresStore) ReportConversion(ctx context.Context, id string, c tableregister.Conversion) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE table_registrations SET conversion_state = $3, conversion_read_bytes = $4,
		 conversion_total_bytes = $5, conversion_error = $6, conversion_at = NOW()
		 WHERE id = $1 AND conversion_token = $2 AND conversion_state = 'converting'`,
		id, c.Token, c.State, c.ReadBytes, c.TotalBytes, c.Error)
	if err != nil {
		return false, fmt.Errorf("reporting the conversion: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reporting the conversion: %w", err)
	}
	return n == 1, nil
}

// RecordFollowFailure keeps why a follow did not move a registration.
func (s *postgresStore) RecordFollowFailure(ctx context.Context, id, reason string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE table_registrations SET follow_error = $2 WHERE id = $1`, id, reason)
	if err != nil {
		return fmt.Errorf("recording the follow failure: %w", err)
	}
	return oneRowOrNotFound(res)
}

// over reports a write over a revision that matched no row: the registration is
// gone, or somebody changed it first.
func (s *postgresStore) over(ctx context.Context, res sql.Result, id string, revision int) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting the registrations written: %w", err)
	}
	if n > 0 {
		return nil
	}
	now, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	return &basedon.StaleError{
		By: now.ChangedBy, At: now.ChangedAt, Asked: strconv.Itoa(revision), Current: strconv.Itoa(now.Revision),
	}
}

// oneRowOrNotFound reports a write that matched no row as tableregister.ErrNotFound. Every
// write here names one registration by id, and silence on an id that was never
// there would read as success.
func oneRowOrNotFound(res sql.Result) error {
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return tableregister.ErrNotFound
	}
	return nil
}

// rowScanner is what a *sql.Row and a *sql.Rows have in common, so one scan
// serves the single-row and multi-row reads.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanRow(sc rowScanner) (*tableregister.Registration, error) {
	var (
		reg         tableregister.Registration
		cols, asked []byte
		at, changed sql.NullTime
	)
	if err := sc.Scan(&reg.ID, &reg.SourceKind, &reg.SourceID, &reg.Connection,
		&reg.Catalog, &reg.Schema, &reg.Table, &reg.Location, &cols,
		&reg.RegisteredBy, &reg.RegisteredAt, &reg.Follow, &reg.Repair, &reg.FollowError, &reg.Format,
		&reg.AllVarchar, &reg.Headerless, &reg.ColumnsGiven, &reg.ConvertedKey, &reg.Rows, &reg.State,
		&reg.ReadBytes, &reg.TotalBytes, &reg.Error, &at, &reg.Token,
		&asked, &reg.Revision, &reg.ChangedBy, &changed); err != nil {
		return nil, err
	}
	reg.At, reg.ChangedAt = at.Time, changed.Time
	if err := json.Unmarshal(asked, &reg.Asked); err != nil {
		return nil, fmt.Errorf("decoding the columns asked for: %w", err)
	}
	if len(cols) > 0 {
		if err := json.Unmarshal(cols, &reg.Columns); err != nil {
			return nil, fmt.Errorf("decoding registration columns: %w", err)
		}
	}
	return &reg, nil
}

func collectRows(rows *sql.Rows) ([]tableregister.Registration, error) {
	var out []tableregister.Registration
	for rows.Next() {
		reg, err := scanRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning registration: %w", err)
		}
		out = append(out, *reg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating registrations: %w", err)
	}
	return out, nil
}

// List returns a page of registrations across every source, with the total the
// filter matched.
//
// The count is taken under the same predicate as the page, so a pager shows
// the number of rows the caller may see rather than the number that exist. The
// connection boundary is part of that predicate rather than a pass over the
// results, because filtering a page after the fact would leave a caller paging
// through mostly-empty pages of somebody else's tables.
func (s *postgresStore) List(ctx context.Context, f tableregister.Filter) ([]tableregister.Registration, int, error) {
	where, args := listPredicate(f)

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM table_registrations`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting registrations: %w", err)
	}
	if total == 0 {
		return nil, 0, nil
	}

	limit, offset := f.EffectiveLimit(), max(f.Offset, 0)
	// #nosec G202 -- `where` is assembled by listPredicate from constant clause
	// fragments whose only computed part is a placeholder NUMBER; every value
	// the filter carries is bound as an argument and none reaches the SQL text.
	q := `SELECT ` + selectColumns + ` FROM table_registrations` + where +
		` ORDER BY registered_at DESC, id` +
		` LIMIT $` + strconv.Itoa(len(args)+1) + ` OFFSET $` + strconv.Itoa(len(args)+2)
	rows, err := s.db.QueryContext(ctx, q, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("listing registrations: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup

	page, err := collectRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return page, total, nil
}

// listPredicate renders the WHERE clause a filter asks for and the arguments
// its placeholders bind, in order.
//
// A filter that lifts the connection boundary and names nothing else yields an
// empty clause and no arguments, which is the administrator's whole-platform
// listing.
func listPredicate(f tableregister.Filter) (where string, args []any) {
	var clauses []string
	add := func(clause string, arg any) {
		args = append(args, arg)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}

	if !f.AllConnections {
		// pq.Array over an empty slice renders an empty array, which matches
		// no row. That is the answer for a persona granted no connection, and
		// it is why the boundary is a flag rather than the slice's emptiness.
		add("connection_name = ANY($%d)", pq.Array(f.Connections))
	}
	if f.SourceKind != "" {
		add("source_kind = $%d", f.SourceKind)
	}
	if f.SourceID != "" {
		add("source_id = $%d", f.SourceID)
	}
	if p := tablename.Slugify(f.Persona); p != "" {
		add(`table_name LIKE $%d ESCAPE '`+likeEscape+`'`, escapeLike(p+"_")+"%")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		// ILIKE is the case-insensitive match, so the query is bound as typed:
		// lower-casing it here would be work the operator already does.
		add(`(catalog_name || '.' || schema_name || '.' || table_name) ILIKE $%d ESCAPE '`+likeEscape+`'`,
			"%"+escapeLike(q)+"%")
	}

	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// likeEscape is the escape character the free-text filter binds its pattern
// with, so a "%" or "_" typed into the search box matches itself.
const likeEscape = `\`

// likePattern neutralizes the LIKE metacharacters in a typed query. Without it
// a lone "%" lists every registration on the platform and "sales_q1" matches
// any character where the underscore is -- and an underscore is in most table
// names here, since that is what the slugifier produces.
var likePattern = strings.NewReplacer(likeEscape, likeEscape+likeEscape,
	"%", likeEscape+"%", "_", likeEscape+"_")

// escapeLike returns q with its LIKE metacharacters neutralized.
func escapeLike(q string) string { return likePattern.Replace(q) }
