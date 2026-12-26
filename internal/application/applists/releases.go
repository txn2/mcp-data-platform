// Package applists reads the releases of one application in Postgres, and the
// names a preview of the next one shows (#3370).
package applists

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Release is a release in the history of an application.
type Release struct {
	Number int    `json:"number" example:"14"`
	Action string `json:"action" enums:"release,rollback,import,pin" example:"release"`
	// Restored is the release a rollback went back to.
	Restored  int       `json:"restored,omitempty" example:"13"`
	Note      string    `json:"note" example:"Delivery notes on the order page"`
	CreatedBy string    `json:"created_by" example:"dana@example.com"`
	CreatedAt time.Time `json:"created_at"`
	// ByAgent is a release an assistant prepared, and DecidedBy how the person
	// allowed it, "" when nobody had to.
	ByAgent   bool   `json:"by_agent"`
	DecidedBy string `json:"decided_by,omitempty"`
	// Environments are the ones that run this release now.
	Environments     []string            `json:"environments" example:"prod"`
	MigrationVersion int                 `json:"migration_version" example:"54"`
	Changes          application.Changes `json:"changes"`
}

const (
	// releaseNumber is the column of a release's number.
	releaseNumber = "r.number"
	errListing    = "listing releases: %w"
)

const releaseWho = `COALESCE((SELECT trim(concat_ws(' ', u.first_name, u.last_name)) FROM users u WHERE u.email = lower(r.created_by)), '')`

// releaseList is the releases of one application. The history is readable by
// whoever reads the application, which its caller has checked.
func releaseList(applicationID string) listquery.SQL {
	runs := `ARRAY(SELECT e.name FROM application_environments e WHERE e.application_id = r.application_id AND e.release = r.number ORDER BY e.position)`
	return listquery.SQL{
		From:  "application_releases r",
		Reach: sq.Eq{"r.application_id": applicationID},
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, "'release ' || r.number", "r.note", "r.created_by", releaseWho)
		},
		Filters: map[string]listquery.Filter{
			"action":      {Column: "r.action"},
			"by":          {Column: "r.created_by"},
			"environment": {Column: runs, Array: true},
			"assistant":   {Column: "CASE WHEN r.by_agent THEN 'yes' ELSE 'no' END"},
			"released":    {Time: "r.created_at"},
		},
		Sorts:   map[string]string{"number": releaseNumber},
		Default: "r.number DESC",
		Tie:     releaseNumber,
	}
}

// releaseColumns are what a release reads.
var releaseColumns = []string{
	releaseNumber, "r.action", "r.restored", "r.note", "r.created_by", "r.created_at", "r.by_agent",
	"r.migration_version", "r.changes",
	`COALESCE((SELECT json_agg(e.name ORDER BY e.position) FROM application_environments e WHERE e.application_id = r.application_id AND e.release = r.number), '[]'::json)`,
}

// ReleaseFields are the filters and orders of the history.
func ReleaseFields() listquery.Fields { return releaseList("").Fields() }

// Releases is one page of an application's releases, newest first.
func Releases(ctx context.Context, db *sql.DB, applicationID string, req listquery.Request) ([]Release, listquery.Counts, error) {
	list := releaseList(applicationID)
	q, err := list.Rows(req, releaseColumns...)
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	rows, err := q.RunWith(db).QueryContext(ctx)
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	out, err := scanReleases(rows)
	if err != nil {
		return nil, listquery.Counts{}, err
	}
	counts, err := list.Count(ctx, db, req)
	if err != nil {
		return nil, listquery.Counts{}, fmt.Errorf(errListing, err)
	}
	return out, counts, nil
}

func scanReleases(rows *sql.Rows) ([]Release, error) {
	defer func() { _ = rows.Close() }()
	out := []Release{}
	for rows.Next() {
		var r Release
		var changes, envs []byte
		if err := rows.Scan(&r.Number, &r.Action, &r.Restored, &r.Note, &r.CreatedBy, &r.CreatedAt, &r.ByAgent,
			&r.MigrationVersion, &changes, &envs); err != nil {
			return nil, fmt.Errorf("reading a release: %w", err)
		}
		if err := json.Unmarshal(changes, &r.Changes); err != nil {
			return nil, fmt.Errorf("reading what release %d changed: %w", r.Number, err)
		}
		if err := json.Unmarshal(envs, &r.Environments); err != nil {
			return nil, fmt.Errorf("reading where release %d runs: %w", r.Number, err)
		}
		r.DecidedBy = r.Changes.DecidedBy
		r.Changes.Normalize()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errListing, err)
	}
	return out, nil
}

// Next is the number the application's next release gets.
func Next(ctx context.Context, db *sql.DB, applicationID string) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) + 1 FROM application_releases WHERE application_id = $1`, applicationID).Scan(&n); err != nil {
		return 0, fmt.Errorf("reading the number of the next release: %w", err)
	}
	return n, nil
}

// Names is the name of each of the automations, as their pages show it.
func Names(ctx context.Context, db *sql.DB, scriptIDs []string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT id::text, COALESCE(NULLIF(display_name, ''), name) FROM scripts WHERE id::text = ANY($1)`, pq.Array(scriptIDs))
	if err != nil {
		return nil, fmt.Errorf("reading the names of automations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]string, len(scriptIDs))
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("reading the name of an automation: %w", err)
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the names of automations: %w", err)
	}
	return out, nil
}
