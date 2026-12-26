package itemlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// The facts of a row the item's own reader does not give, each kind read in one
// statement for all of its rows.
const (
	collectionFacts = `
		SELECT s.collection_id, jsonb_build_object('items', COUNT(DISTINCT i.asset_id))
		  FROM portal_collection_sections s
		  JOIN portal_collection_items i ON i.section_id = s.id
		  JOIN portal_assets a ON a.id = i.asset_id AND a.deleted_at IS NULL
		 WHERE s.collection_id = ANY($1) GROUP BY s.collection_id`

	siteFacts = `
		SELECT s.name, jsonb_strip_nulls(jsonb_build_object(
		         'team_access', (SELECT jsonb_object_agg(g.project_id, jsonb_build_object('level', g.level, 'environments', g.environments))
		                           FROM site_project_grants g WHERE g.site_id = s.id AND g.project_id = ANY($2))))
		  FROM sites s WHERE s.name = ANY($1)`

	automationFacts = `
		SELECT s.id::text, jsonb_strip_nulls(jsonb_build_object(
		         'cron_spec', c.cron_spec, 'timezone', c.timezone,
		         'failing', NULLIF(COALESCE(lf.status = 'failed' AND s.enabled, FALSE), FALSE)))
		  FROM scripts s
		  LEFT JOIN LATERAL (SELECT c.cron_spec, c.timezone FROM script_schedules c
		                      WHERE c.script_id = s.id AND c.enabled ORDER BY c.next_run_at LIMIT 1) c ON TRUE
		  LEFT JOIN LATERAL (SELECT r.status FROM script_runs r
		                      WHERE r.script_id = s.id AND r.status IN ('succeeded', 'failed')
		                      ORDER BY r.created_at DESC, r.id DESC LIMIT 1) lf ON TRUE
		 WHERE s.id::text = ANY($1)`

	resourceFacts = `
		SELECT r.id, jsonb_build_object('changed_by', ` + changedBy + `) FROM resources r WHERE r.id = ANY($1)`

	// changedBy is who saved the newest version of the file r.
	changedBy = `COALESCE((SELECT v.uploader_email FROM resource_versions v WHERE v.resource_id = r.id ORDER BY v.version DESC LIMIT 1), r.uploader_email)`

	// The files are added up by their own folder first: comparing each file of a
	// large library with each folder asked for took seconds (#3628).
	folderFacts = `
		WITH f AS (
			SELECT id, split_part(id, '/', 1) AS scope,
			       CASE WHEN split_part(id, '/', 1) = 'global' THEN '' ELSE split_part(id, '/', 2) END AS scope_id,
			       CASE WHEN split_part(id, '/', 1) = 'global' THEN substr(id, 8)
			            ELSE substr(id, length(split_part(id, '/', 1)) + length(split_part(id, '/', 2)) + 3) END AS path
			  FROM unnest($1::text[]) id
		), held AS (
			SELECT scope, COALESCE(scope_id, '') AS scope_id, path, COUNT(*) AS files, SUM(size_bytes) AS size_bytes, MAX(updated_at) AS updated_at
			  FROM resources WHERE deleted_at IS NULL AND (scope, COALESCE(scope_id, '')) IN (SELECT scope, scope_id FROM f) GROUP BY 1, 2, 3
		), added AS (
			SELECT f.id, f.scope, f.scope_id, f.path, COALESCE(SUM(held.files), 0) AS files, COALESCE(SUM(held.size_bytes), 0) AS size_bytes, MAX(held.updated_at) AS updated_at
			  FROM f LEFT JOIN held ON held.scope = f.scope AND held.scope_id = f.scope_id AND (f.path = '' OR held.path = f.path OR starts_with(held.path, f.path || '/'))
			 GROUP BY 1, 2, 3, 4
		)
		SELECT added.id, jsonb_build_object('files', added.files, 'size_bytes', added.size_bytes, 'updated_at', added.updated_at, 'changed_by', COALESCE((
		       SELECT ` + changedBy + ` FROM resources r
		        WHERE r.updated_at = added.updated_at AND r.deleted_at IS NULL AND r.scope = added.scope AND COALESCE(r.scope_id, '') = added.scope_id
		          AND (added.path = '' OR r.path = added.path OR starts_with(r.path, added.path || '/'))
		        ORDER BY r.id LIMIT 1), ''))
		  FROM added`
)

// Facts adds to rows what their kinds' readers leave out: how much a collection
// and a folder hold, who changed a file last, what each of projects lets its
// team do with a site, and when an automation runs and whether it fails.
func Facts(ctx context.Context, db *sql.DB, projects []string, rows []Row) error {
	reads := []struct {
		kind, query string
		more        []any
	}{
		{project.KindCollection, collectionFacts, nil},
		{project.KindSite, siteFacts, []any{pq.Array(projects)}},
		{project.KindAutomation, automationFacts, nil},
		{project.KindResourceFolder, folderFacts, nil},
		{project.KindResource, resourceFacts, nil},
	}
	found := make([]map[string]map[string]any, len(reads))
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return keptFiles(gctx, db, rows) })
	for i, read := range reads {
		ids := []string{}
		for _, r := range rows {
			if r.Kind == read.kind {
				ids = append(ids, r.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		g.Go(func() (err error) {
			found[i], err = factsOf(gctx, db, read.query, append([]any{pq.Array(ids)}, read.more...))
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("reading what the items hold: %w", err)
	}
	for i, read := range reads {
		add(rows, read.kind, found[i])
	}
	return nil
}

// keptFiles adds to each webhook source what its folder holds: how many files,
// their size and the day of the newest (#3326). A source says its folder only to
// a reader of the library it is in.
func keptFiles(ctx context.Context, db *sql.DB, rows []Row) error {
	of := map[string]Row{}
	for _, r := range rows {
		if folder := text(r.Item, "files_folder"); r.Kind == project.KindWebhookSource && folder != "" {
			of[folder] = r
		}
	}
	if len(of) == 0 {
		return nil
	}
	found, err := factsOf(ctx, db, folderFacts, []any{pq.Array(slices.Collect(maps.Keys(of)))})
	if err != nil {
		return err
	}
	for folder, kept := range found {
		of[folder].Facts["kept"] = kept
	}
	return nil
}

// readingFacts is the error of facts that could not be read.
const readingFacts = "reading item facts: %w"

// factsOf is what query answers for each id: its facts as one JSON object.
func factsOf(ctx context.Context, db *sql.DB, query string, args []any) (map[string]map[string]any, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf(readingFacts, err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]map[string]any{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, fmt.Errorf(readingFacts, err)
		}
		var f map[string]any
		if err := json.Unmarshal(raw, &f); err != nil {
			return nil, fmt.Errorf(readingFacts, err)
		}
		if at, ok := f[factChanged].(string); ok {
			if t, err := time.Parse(time.RFC3339, at); err == nil {
				f[factChanged] = t
			}
		}
		out[id] = f
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(readingFacts, err)
	}
	return out, nil
}

// teamAccess is what a project lets its team do with a site it links.
const teamAccess = "team_access"

func add(rows []Row, kind string, found map[string]map[string]any) {
	for _, r := range rows {
		if r.Kind != kind {
			continue
		}
		for name, v := range found[r.ID] {
			if by, ok := v.(map[string]any); ok && name == teamAccess {
				if v = by[r.Project]; v == nil {
					continue
				}
			}
			r.Facts[name] = v
		}
	}
}
