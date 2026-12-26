// Package tablelist is the list of scratch tables, a table's page and what uses
// it (#3430, #3432).
//
// Who may see a table is decided by its connection, as in a query: every
// statement carries the caller's connections, the numbers beside the filters
// included. The name of the file a table was made from is shown to everyone who
// can query the table.
package tablelist

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
)

// The states of a table.
const (
	// StateOK follows its file and shows the newest version.
	StateOK = "ok"
	// StatePinned keeps the version it shows, which is the newest one.
	StatePinned = "pinned"
	// StateOlder shows a version that is older than its file.
	StateOlder = "older"
	// StateStuck could not be updated and shows what it did before.
	StateStuck = "stuck"
	// StateMaking is being made and cannot be used yet.
	StateMaking = "making"
	// StateUpdating is being made again and shows what it did before.
	StateUpdating = "updating"
	// StateFailed could not be made.
	StateFailed = "failed"
	// StateFileGone is a table whose file was deleted.
	StateFileGone = "file_gone"
	// StateLive is the table of a webhook.
	StateLive = "live"
)

// states in the order the filter shows them.
var states = []string{
	StateOK, StateLive, StatePinned, StateOlder, StateStuck, StateMaking, StateUpdating, StateFailed, StateFileGone,
}

// ownerName is the name a person is shown by, or their address.
const ownerName = "COALESCE(NULLIF(TRIM(concat_ws(' ', own.first_name, own.last_name)), ''), t.registered_by)"

// Columns of the list that more than one statement names.
const (
	tableID    = "t.id"
	tableState = "s.state"
)

// fileName is what the file of a table is called.
const fileName = "COALESCE(NULLIF(res.display_name, ''), res.filename, ast.name, CASE WHEN t.source_kind = 'webhook' THEN t.source_id END, '')"

// Registrations reads the record of a table.
type Registrations interface {
	Get(ctx context.Context, id string) (*tableregister.Registration, error)
}

// Store reads the list.
type Store struct {
	DB            *sql.DB
	Registrations Registrations
	// ResourceBucket is where the files of resources are kept.
	ResourceBucket string
}

// from reads each table with its file, the directory of the file's newest
// version (h.head) and the state (s.state). A conversion that was silent for
// longer than regrecord.StaleAfter stopped with the server that ran it.
func (s Store) from() string {
	return `table_registrations t
	LEFT JOIN resources res ON t.source_kind = 'resource' AND res.id = t.source_id AND res.deleted_at IS NULL
	LEFT JOIN portal_assets ast ON t.source_kind = 'asset' AND ast.id = t.source_id AND ast.deleted_at IS NULL
	LEFT JOIN users own ON own.email = LOWER(t.registered_by)
	CROSS JOIN LATERAL (SELECT CASE
		WHEN res.id IS NOT NULL THEN ` + directory(pq.QuoteLiteral(s.ResourceBucket), "res.s3_key") + `
		WHEN ast.id IS NOT NULL THEN ` + directory("ast.s3_bucket", "ast.s3_key") + ` END AS head) h
	CROSS JOIN LATERAL (SELECT CASE
		WHEN t.source_kind = 'webhook' THEN '` + StateLive + `'
		WHEN h.head IS NULL THEN '` + StateFileGone + `'
		WHEN t.conversion_state = 'converting' AND t.conversion_at > NOW() - ` + staleAfter + `
			THEN CASE WHEN t.columns = '[]'::jsonb THEN '` + StateMaking + `' ELSE '` + StateUpdating + `' END
		WHEN t.conversion_state <> '' THEN CASE WHEN t.columns = '[]'::jsonb THEN '` + StateFailed + `' ELSE '` + StateStuck + `' END
		WHEN t.follow_error <> '' THEN '` + StateStuck + `'
		WHEN NOT (` + reads("h.head") + `) THEN '` + StateOlder + `'
		WHEN t.follow THEN '` + StateOK + `' ELSE '` + StatePinned + `' END AS state) s`
}

// staleAfter is regrecord.StaleAfter as an interval.
var staleAfter = fmt.Sprintf("INTERVAL '%d seconds'", int(regrecord.StaleAfter/time.Second))

// directory is the address of the directory a stored file is in.
func directory(bucket, key string) string {
	return "'s3://' || " + bucket + " || '/' || regexp_replace(" + key + ", '[^/]*$', '')"
}

// reads is the condition that a table reads the file in a directory: the file
// itself, or the copy that was converted from it, which is kept beneath it.
func reads(dir string) string {
	return "t.location = " + dir + " OR starts_with(t.location, " + dir + " || '_tables/')"
}

// version is the version of the file a table shows, 0 when no version it has
// is in that place any more.
func (s Store) version() string {
	return `COALESCE(CASE t.source_kind
	WHEN 'resource' THEN (SELECT v.version FROM resource_versions v WHERE v.resource_id = t.source_id
		AND (` + reads(directory(pq.QuoteLiteral(s.ResourceBucket), "v.s3_key")) + `) ORDER BY v.version DESC LIMIT 1)
	WHEN 'asset' THEN (SELECT v.version FROM portal_asset_versions v WHERE v.asset_id = t.source_id
		AND (` + reads(directory("v.s3_bucket", "v.s3_key")) + `) ORDER BY v.version DESC LIMIT 1)
	END, 0)`
}

// newest is the newest version of the file, 0 when it is gone.
const newest = `COALESCE(CASE WHEN res.id IS NOT NULL THEN (SELECT max(v.version) FROM resource_versions v WHERE v.resource_id = res.id)
	ELSE ast.current_version END, 0)`

// Viewer is who asks, and the connections they reach.
type Viewer struct {
	Caller tableregister.Caller
	// Connections are those the caller's persona has; Everything lifts the
	// boundary for an administrator.
	Connections []string
	Everything  bool
	// OpensAutomations and OpensPrompts are whether they have those sections of
	// the portal.
	OpensAutomations, OpensPrompts bool
}

func (v Viewer) reach() sq.Sqlizer {
	if v.Everything {
		return sq.Expr("TRUE")
	}
	return sq.Expr("t.connection_name = ANY(?)", pq.Array(v.Connections))
}

// mayChange is the rule of the registrar: the person who made the table and
// administrators, and nobody for the table of a webhook.
func (v Viewer) mayChange(kind, madeBy string) bool {
	return kind != tableregister.KindWebhook && v.Caller.Email != "" && (v.Caller.IsAdmin || v.Caller.Email == madeBy)
}

// Source is the file or the webhook a table was made from.
type Source struct {
	Kind string `json:"kind" enums:"resource,asset,webhook" example:"resource"`
	ID   string `json:"id" example:"res_7c1f"`
	Name string `json:"name" example:"Store targets"`
	// Missing is a file that was deleted.
	Missing bool `json:"missing"`
	// MayOpen is whether the caller may open the file or the webhook itself.
	MayOpen bool `json:"may_open"`
}

// Row is a table in the list.
type Row struct {
	ID         string `json:"id" example:"reg_0a4f"`
	Name       string `json:"name" example:"analyst_store_targets"`
	FullName   string `json:"full_name" example:"scratch.uploads.analyst_store_targets"`
	Connection string `json:"connection" example:"warehouse"`
	Source     Source `json:"source"`
	State      string `json:"state" enums:"ok,live,pinned,older,stuck,making,updating,failed,file_gone" example:"older"`
	// Version is the version of the file the table shows, 0 when that is not
	// known, and NewestVersion the newest one the file has.
	Version       int `json:"version" example:"3"`
	NewestVersion int `json:"newest_version" example:"5"`
	// Follows is whether the table moves to each new version.
	Follows bool `json:"follows"`
	// Percent is how far a table that is being made is.
	Percent int `json:"percent,omitempty" example:"40"`
	// Reason is why a table could not be made or updated.
	Reason string `json:"reason,omitempty"`
	// MayCorrect is a table that a corrected version of its file would update.
	MayCorrect bool      `json:"may_correct"`
	Columns    int       `json:"columns" example:"12"`
	MadeBy     string    `json:"made_by" example:"priya@example.com"`
	MadeAt     time.Time `json:"made_at"`
	// MayChange is whether the caller may update, change and remove it.
	MayChange bool `json:"may_change"`
}

// Page is a page of the list.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
}

// List is the list as the viewer sees it.
func (s Store) List(v Viewer) listquery.SQL {
	return listquery.SQL{
		From: s.from(), Reach: v.reach(),
		Search: func(text string) sq.Sqlizer {
			return listquery.Contains(text, "t.table_name", fileName, "COALESCE(res.filename, '')", ownerName, "t.registered_by")
		},
		Best: func(text string) sq.Sqlizer {
			return sq.Expr("(CASE WHEN lower(t.table_name) = lower(?) THEN 0 WHEN strpos(lower(t.table_name), lower(?)) > 0 THEN 1 "+
				"WHEN strpos(lower("+fileName+"), lower(?)) > 0 THEN 2 ELSE 3 END)", text, text, text)
		},
		Filters: map[string]listquery.Filter{
			"state":      {Column: tableState, Fixed: states},
			"from":       {Column: "t.source_kind"},
			"connection": {Column: "t.connection_name"},
			"made_by":    {Column: "LOWER(t.registered_by)"},
		},
		Sorts: map[string]string{
			"name": listquery.ByName("t.table_name"), "file": listquery.ByName(fileName), "state": tableState,
			"connection": listquery.ByName("t.connection_name"), "columns": "jsonb_array_length(t.columns)",
			"made_by": listquery.ByName(ownerName), "made": "t.registered_at",
		},
		Default: "t.registered_at DESC", Tie: tableID,
	}
}

func (s Store) columns() []string {
	return []string{
		tableID, "t.table_name", "t.catalog_name", "t.schema_name", "t.connection_name", "t.source_kind", "t.source_id", fileName,
		"h.head IS NULL AND t.source_kind <> 'webhook'", tableState, s.version(), newest, "t.follow",
		"t.conversion_read_bytes", "t.conversion_total_bytes", "t.conversion_state", "t.conversion_error", "t.follow_error",
		"jsonb_array_length(t.columns)", "t.registered_by", "t.registered_at",
	}
}

// Read is one page of the list with its numbers.
func (s Store) Read(ctx context.Context, v Viewer, req listquery.Request) (*Page, error) {
	l := s.List(v)
	q, err := l.Rows(req, s.columns()...)
	if err != nil {
		return nil, fmt.Errorf("listing the tables: %w", err)
	}
	out := &Page{Items: []Row{}}
	if out.Counts, err = l.Count(ctx, s.DB, req); err != nil {
		return nil, fmt.Errorf("counting the tables: %w", err)
	}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		row, err := scan(rows, v)
		if err == nil {
			out.Items = append(out.Items, row)
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading the tables: %w", err)
	}
	return out, nil
}

// whole is all of a table, in percent.
const whole = 100

func scan(rows *sql.Rows, v Viewer) (Row, error) {
	var r Row
	var catalog, schema, conversion, conversionError, followError string
	var read, total int64
	if err := rows.Scan(&r.ID, &r.Name, &catalog, &schema, &r.Connection, &r.Source.Kind, &r.Source.ID, &r.Source.Name,
		&r.Source.Missing, &r.State, &r.Version, &r.NewestVersion, &r.Follows, &read, &total, &conversion, &conversionError, &followError,
		&r.Columns, &r.MadeBy, &r.MadeAt); err != nil {
		return r, fmt.Errorf("reading a table: %w", err)
	}
	r.FullName = catalog + "." + schema + "." + r.Name
	r.MayChange = v.mayChange(r.Source.Kind, r.MadeBy)
	switch r.State {
	case StateMaking, StateUpdating:
		if total > 0 {
			r.Percent = int(min(read*whole/total, whole))
		}
	case StateStuck, StateFailed:
		if conversion == regrecord.StateConverting {
			followError, conversionError = "", stopped
		}
		if conversionError == "" {
			conversionError = followError
		}
		r.Reason, r.MayCorrect = reason(conversionError)
	}
	return r, nil
}

// stopped is why a conversion that went silent failed.
const stopped = "No progress was made for two minutes, so it was stopped."

// unreadable is said when the file of a table could not be read.
const unreadable = "The file could not be read."

// failures are the reasons that hold the words of a database or a store, which
// are for the log: what each begins with, and what a person reads.
var failures = []struct{ begins, says string }{
	{"registering the table: ", "The connection did not make the table."},
	{"the table was moved but its record could not be updated: ", "The change could not be recorded."},
	{"updating the registration: ", "The change could not be recorded."},
	{"recording the registration: ", "The table could not be recorded."},
	{"replacing the previous registration: ", "The table could not be recorded."},
	{"reading the file: ", unreadable},
	{"converting the file: ", unreadable},
	{"listing the file's directory: ", unreadable},
	{"saving a corrected version of the file: ", "A corrected version of the file could not be saved."},
	{"correcting the file: ", "A corrected version of the file could not be saved."},
}

// reason is a recorded failure as a person reads it, and whether correcting the
// file would help.
func reason(recorded string) (says string, correct bool) {
	for _, f := range failures {
		if strings.HasPrefix(recorded, f.begins) {
			return f.says, false
		}
	}
	says, correct = strings.CutSuffix(recorded, tableregister.RepairOffer)
	return strings.TrimSpace(says), correct
}

// Rows are tables by id, for an administrator.
func (s Store) Rows(ctx context.Context, ids []string) (map[string]*Row, error) {
	out := make(map[string]*Row, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	admin := Viewer{Everything: true}
	l := s.List(admin)
	l.Reach = sq.Expr("t.id = ANY(?)", pq.Array(ids))
	q, err := l.Rows(listquery.Request{Page: 1, PerPage: len(ids)}, s.columns()...)
	if err != nil {
		return nil, fmt.Errorf("reading tables: %w", err)
	}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		row, err := scan(rows, admin)
		out[row.ID] = &row
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading tables: %w", err)
	}
	return out, nil
}

// FileNames are the names of files, deleted ones included as long as the
// portal has a record of them.
func (s Store) FileNames(ctx context.Context, files []Source) (map[Source]string, error) {
	kinds, ids := make([]string, len(files)), make([]string, len(files))
	for i, f := range files {
		kinds[i], ids[i] = f.Kind, f.ID
	}
	out := make(map[Source]string, len(files))
	if len(files) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT f.kind, f.id, COALESCE(NULLIF(res.display_name, ''), res.filename, ast.name, '')
		FROM unnest($1::text[], $2::text[]) AS f(kind, id)
		LEFT JOIN resources res ON f.kind = 'resource' AND res.id = f.id
		LEFT JOIN portal_assets ast ON f.kind = 'asset' AND ast.id = f.id`, pq.Array(kinds), pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the names of files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var f Source
		var name string
		if err := rows.Scan(&f.Kind, &f.ID, &name); err != nil {
			return nil, fmt.Errorf("reading the names of files: %w", err)
		}
		out[f] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the names of files: %w", err)
	}
	return out, nil
}
