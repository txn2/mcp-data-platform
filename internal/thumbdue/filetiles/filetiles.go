// Package filetiles is which files of the library are owed a preview image
// (#1787): the rule as SQL, in the statements the renderer's work is claimed,
// cleared and counted with, and as Skipped for a file already read.
package filetiles

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/thumbdue"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

// Skipped is why no preview is drawn of a file of this type and size, and the
// size limit when that is the reason; empty for one that is drawn.
func Skipped(mimeType string, size int64) (reason string, limit int64) {
	return thumbtypes.Skipped(mimeType, size)
}

// Sweep marks every file due once per owed rule (#2084) and returns how many
// it marked.
func Sweep(ctx context.Context, db *sql.DB, renderer int) (int64, error) {
	n, err := thumbdue.Sweep(ctx, db, thumbdue.Resources, rule(renderer))
	if err != nil {
		return n, fmt.Errorf("marking the files owed a preview: %w", err)
	}
	return n, nil
}

// Claim leases up to limit due files the renderer owes a tile and returns their
// columns and the attempts each has been charged.
//
// Only due rows are read (#2084): thumbnail_due_at is set by a trigger on
// every write the renderer did not make, and the partial index on it holds
// nothing else, so a library with nothing owed costs an empty index probe.
// The lease is written to thumbnail_due_at as well, so a row whose replica
// died mid-render comes due again when the lease passes.
//
// Owed is: a type the renderer draws, within its family's source bound, not
// leased by another replica, not failed on the file as it stands, and carrying
// a tile that is missing, older than the file, or drawn by a renderer
// generation older than renderer. The dark variant is asked only of the types
// that carry one: an SVG, a PDF or a raster image stores a single image and
// serves it in both modes, and a type is judged by the first family it
// matches, so image/svg+xml is an SVG and not the XML its name also contains.
// Scope is not part of it -- the renderer is the platform, drawing every
// library's files, not a person reading one.
func Claim(columns string, renderer int, lease time.Duration, limit int) (query string, args []any) {
	query = dueTypes() + `
		UPDATE resources SET thumbnail_claimed_until = now() + make_interval(secs => $1),
		       thumbnail_due_at = now() + make_interval(secs => $1),
		       thumbnail_attempts = thumbnail_attempts + 1
		WHERE id IN (
			SELECT id FROM resources
			WHERE thumbnail_due_at <= now()
			  AND (thumbnail_claimed_until IS NULL OR thumbnail_claimed_until < now())
			  AND ` + owedWhere(owedParams{capturable: "$2", large: "$3", renderer: "$4", themeable: "$5", shadows: "$7"}, thumbdue.TypeIs) + `
			ORDER BY thumbnail_due_at DESC
			LIMIT $6
			FOR UPDATE SKIP LOCKED
		)
		RETURNING ` + columns + `, thumbnail_attempts`
	args = []any{
		lease.Seconds(),
		pq.Array(thumbtypes.Patterns(thumbtypes.Capturable)),
		pq.Array(thumbtypes.Patterns(thumbtypes.LargeSourceFamilies)),
		renderer,
		pq.Array(thumbtypes.Patterns(thumbtypes.Themeable)),
		limit,
		pq.Array(thumbtypes.Patterns(thumbtypes.ThemeableShadows())),
	}
	return query, args
}

// Clear takes up to limit due files the rule says are owed nothing out of the
// due set. A row
// another statement holds is skipped, and read on the next pass.
func Clear(renderer, limit int) (query string, args []any) {
	query = dueTypes() + `
		UPDATE resources SET thumbnail_due_at = NULL
		WHERE id IN (
			SELECT id FROM resources
			WHERE thumbnail_due_at <= now()
			  AND ` + thumbdue.TypeKnown(typeColumn) + `
			  AND NOT COALESCE((` + owedWhere(countedParams, thumbdue.TypeIs) + `), FALSE)
			ORDER BY thumbnail_due_at
			LIMIT $6
			FOR UPDATE SKIP LOCKED
		)`
	args = append(owedArgs(renderer), limit)
	return query, args
}

// owedArgs are the values the owed predicate is bound to, numbered $1 to $5.
func owedArgs(renderer int) []any {
	return []any{
		pq.Array(thumbtypes.Patterns(thumbtypes.Capturable)),
		pq.Array(thumbtypes.Patterns(thumbtypes.LargeSourceFamilies)),
		renderer,
		pq.Array(thumbtypes.Patterns(thumbtypes.Themeable)),
		pq.Array(thumbtypes.Patterns(thumbtypes.ThemeableShadows())),
	}
}

// rule is the fingerprint of the owed rule as it stands, which a sweep is
// recorded under.
func rule(renderer int) string {
	return thumbdue.Rule(owedWhere(countedParams, thumbtypes.TypeILike), owedArgs(renderer)...)
}

// owedParams names the placeholder each value of the owed predicate is bound
// to, so the claim and the backlog count number them each their own way.
type owedParams struct {
	capturable, large, renderer, themeable, shadows string
}

// countedParams numbers the predicate as owedArgs binds it.
var countedParams = owedParams{capturable: "$1", large: "$2", renderer: "$3", themeable: "$4", shadows: "$5"}

// typeColumn is the column a file's type is in.
const typeColumn = "mime_type"

// dueTypes opens a statement that tests a due file's type.
func dueTypes() string { return thumbdue.Resources.DueTypes(typeColumn) }

// owedWhere is when a resource is owed a tile, whoever holds it: the
// claim's predicate, without the lease. A sweep is recorded under its text with
// thumbtypes.TypeILike, so a statement that tests the type another way (is) does
// not read as a changed rule.
func owedWhere(p owedParams, is thumbtypes.TypeTest) string {
	return is(typeColumn, p.capturable) + `
			  AND ` + thumbtypes.SourceLimitWhen("size_bytes", is(typeColumn, p.large)) + `
			  AND (thumbnail_failed_at IS NULL OR thumbnail_failed_at < updated_at)
			  AND (
			        thumbnail_s3_key = ''
			     OR thumbnail_captured_at IS NULL
			     OR thumbnail_captured_at < updated_at
			     OR thumbnail_renderer < ` + p.renderer + `
			     OR (
			          ` + is(typeColumn, p.themeable) + `
			          AND NOT (` + is(typeColumn, p.shadows) + `)
			          AND (
			                thumbnail_dark_s3_key = ''
			             OR thumbnail_dark_captured_at IS NULL
			             OR thumbnail_dark_captured_at < updated_at
			          )
			        )
			  )`
}

// Backlog counts the files owed a tile, split by
// whether a replica holds the lease (#1897), with the claim's own predicate.
// Only due rows are counted: a row owed a tile is due until it is drawn.
func Backlog(renderer int) (query string, args []any) {
	query = dueTypes() + `SELECT
		COUNT(*) FILTER (WHERE thumbnail_claimed_until IS NULL OR thumbnail_claimed_until < now()),
		COUNT(*) FILTER (WHERE thumbnail_claimed_until >= now())
		FROM resources
		WHERE thumbnail_due_at IS NOT NULL
		  AND ` + owedWhere(countedParams, thumbdue.TypeIs)
	return query, owedArgs(renderer)
}
