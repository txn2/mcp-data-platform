package tablelist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/fileread"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/timewords"
)

// Detail is a table's page.
type Detail struct {
	Row
	// Description is what the file says it is.
	Description string `json:"description,omitempty" example:"Sales targets of every store"`
	// Format is what the file is, empty when it is gone.
	Format string `json:"format,omitempty" enums:"csv,jsonl,parquet" example:"csv"`
	// Declared are the columns with their types, or those asked for while the
	// table is not made yet.
	Declared []tablecsv.Column `json:"declared_columns"`
	// HeaderLine is whether the first line of the file has the names.
	HeaderLine bool `json:"header_line"`
	// OwnColumns is whether the names and types were given by a person.
	OwnColumns bool `json:"own_columns"`
	// AllText is a table from before columns had types: made again, it gets
	// those of its file.
	AllText bool `json:"all_text"`
	// Corrects is whether a new version that cannot be read is corrected.
	Corrects bool `json:"corrects_file"`
	// Copy says why the table reads a converted copy of its file.
	Copy string `json:"copy_reason,omitempty"`
	// Rows is the number of rows, absent when it is not known without a query.
	Rows *int64 `json:"rows,omitempty" example:"4120388"`
	SQL  string `json:"sql,omitempty" example:"SELECT * FROM scratch.uploads.analyst_store_targets"`
	// BaseVersion goes back in If-Match with a change of this table.
	BaseVersion string          `json:"base_version" example:"4"`
	ChangedBy   string          `json:"changed_by,omitempty" example:"sam@example.com"`
	ChangedAt   *time.Time      `json:"changed_at,omitempty"`
	UsedBy      Uses            `json:"used_by"`
	Place       listquery.Place `json:"place"`
}

// Use is one thing that names the table.
type Use struct {
	Kind string `json:"kind" enums:"automation,prompt" example:"automation"`
	ID   string `json:"id"`
	Name string `json:"name" example:"Weekly target report"`
	Href string `json:"href" example:"/portal/automations/8f1c"`
	// Schedules are when an automation starts by itself, in words.
	Schedules []string `json:"schedules,omitempty" example:"Weekdays at 8:00 AM, Chicago time"`
}

// Uses is what uses a table. Hidden is the number of those the caller may not
// open, of each kind and together.
type Uses struct {
	Data              []Use `json:"data"`
	Total             int   `json:"total" example:"4"`
	Hidden            int   `json:"hidden" example:"3"`
	HiddenAutomations int   `json:"hidden_automations" example:"2"`
	HiddenPrompts     int   `json:"hidden_prompts" example:"1"`
}

// ErrNoTable is a table that is not there, or is on a connection the caller
// does not have.
var ErrNoTable = errors.New("there is no table with this address")

// Row is one table as the list shows it.
func (s Store) Row(ctx context.Context, v Viewer, id string) (*Row, error) {
	l := s.List(v)
	l.Reach = sq.And{l.Reach, sq.Eq{tableID: id}}
	q, err := l.Rows(listquery.Request{Page: 1, PerPage: 1}, s.columns()...)
	if err != nil {
		return nil, fmt.Errorf("reading a table: %w", err)
	}
	var out *Row
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		row, err := scan(rows, v)
		out = &row
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading a table: %w", err)
	}
	if out == nil {
		return nil, ErrNoTable
	}
	return out, nil
}

// Detail is a table's page. req is the list the page was opened from, for the
// place of the table in it.
func (s Store) Detail(ctx context.Context, v Viewer, id string, req listquery.Request) (*Detail, error) {
	row, err := s.Row(ctx, v, id)
	if err != nil {
		return nil, err
	}
	out := &Detail{Row: *row}
	var reg *tableregister.Registration
	var key string
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { reg, err = s.Registrations.Get(gctx, id); return err })
	g.Go(func() (err error) { key, err = s.file(gctx, out); return err })
	g.Go(func() (err error) { out.UsedBy, err = s.UsedBy(gctx, v, row.Name); return err })
	g.Go(func() (err error) { out.Place, err = s.List(v).Place(gctx, s.DB, req, tableID, id); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the page of a table: %w", err)
	}
	out.record(reg)
	out.Copy = reg.ConvertedBecause(key)
	return out, nil
}

func (out *Detail) record(reg *tableregister.Registration) {
	out.Declared = reg.Columns
	if reg.Created() {
		out.SQL = query(*reg)
	} else {
		out.Declared = reg.Asked
	}
	if out.Declared == nil {
		out.Declared = []tablecsv.Column{}
	}
	out.HeaderLine, out.OwnColumns, out.AllText, out.Corrects = !reg.Headerless, reg.ColumnsGiven, reg.AllVarchar, reg.Repair
	if reg.ConvertedKey != "" && reg.Created() {
		out.Rows = &reg.Rows
	}
	out.BaseVersion, out.ChangedBy = strconv.Itoa(reg.Revision), reg.ChangedBy
	if !reg.ChangedAt.IsZero() {
		out.ChangedAt = &reg.ChangedAt
	}
}

// queried is how many columns the query on the page names.
const queried = 4

// plain is a name a query can hold without quotes.
var plain = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// query is the query a person starts from.
func query(reg tableregister.Registration) string {
	if reg.SourceKind == tableregister.KindWebhook {
		return regrecord.SampleJoin(reg) + "\nLIMIT 100"
	}
	names := make([]string, 0, queried)
	for _, c := range reg.Columns[:min(queried, len(reg.Columns))] {
		name := c.Name
		if !plain.MatchString(name) {
			name = regrecord.QuoteIdentifier(name)
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		names = append(names, "*")
	}
	return "SELECT " + strings.Join(names, ", ") + "\nFROM " + reg.QualifiedName() + "\nLIMIT 100"
}

// file reads what the file says of itself, and answers where it is kept.
func (s Store) file(ctx context.Context, out *Detail) (key string, err error) {
	var contentType string
	switch out.Source.Kind {
	case tableregister.KindResource:
		err = s.DB.QueryRowContext(ctx, `SELECT description, mime_type, s3_key FROM resources WHERE id = $1 AND deleted_at IS NULL`,
			out.Source.ID).Scan(&out.Description, &contentType, &key)
	case tableregister.KindAsset:
		err = s.DB.QueryRowContext(ctx, `SELECT description, content_type, s3_key FROM portal_assets WHERE id = $1 AND deleted_at IS NULL`,
			out.Source.ID).Scan(&out.Description, &contentType, &key)
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && key == "" {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the file of a table: %w", err)
	}
	out.Format = fileread.FormatOf(contentType, key)
	return key, nil
}

// UsedBy is what names a table: automations, which everyone with that section
// of the portal may read (#2027), and the prompts the caller has. What they
// cannot open is only counted.
func (s Store) UsedBy(ctx context.Context, v Viewer, table string) (Uses, error) {
	out := Uses{Data: []Use{}}
	// A name of a table holds letters, digits and _ only, and \m and \M are
	// where a word begins and ends.
	names := `\m` + table + `\M`
	var prompts []Use
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return s.automationsThatName(gctx, v, names, &out)
	})
	hidden := 0
	g.Go(func() error {
		q, args, err := promptsThatName(v, names)
		if err != nil {
			return err
		}
		return s.each(gctx, q, args, func(id, name string, visible bool) {
			if !visible || !v.OpensPrompts {
				hidden++
				return
			}
			prompts = append(prompts, Use{Kind: "prompt", ID: id, Name: name, Href: "/portal/prompts/" + id})
		})
	})
	if err := g.Wait(); err != nil {
		return Uses{}, fmt.Errorf(usesFailed, err)
	}
	out.Data = append(out.Data, prompts...)
	out.HiddenPrompts, out.Hidden = hidden, hidden+out.HiddenAutomations
	out.Total = len(out.Data) + out.Hidden
	return out, nil
}

// automationsThatName reads the automations that name a table into out, each
// with the schedules that will start it again.
func (s Store) automationsThatName(ctx context.Context, v Viewer, names string, out *Uses) error {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT s.id::text, COALESCE(NULLIF(s.display_name, ''), s.name),
		       ARRAY(SELECT w.cron_spec FROM script_schedules w WHERE `+starts+` ORDER BY w.created_at, w.id),
		       ARRAY(SELECT w.timezone FROM script_schedules w WHERE `+starts+` ORDER BY w.created_at, w.id)
		  FROM scripts s WHERE s.source_code ~* $1 ORDER BY 2, 1`, names)
	if err != nil {
		return fmt.Errorf("reading the automations that name a table: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		use := Use{Kind: "automation"}
		var specs, zones []string
		if err := rows.Scan(&use.ID, &use.Name, pq.Array(&specs), pq.Array(&zones)); err != nil {
			return fmt.Errorf("reading the automations that name a table: %w", err)
		}
		if !v.OpensAutomations {
			out.HiddenAutomations++
			continue
		}
		use.Href = "/portal/automations/" + use.ID
		for i := range specs {
			if words := timewords.Schedule(specs[i], zones[i]); words != "" {
				use.Schedules = append(use.Schedules, words)
			}
		}
		out.Data = append(out.Data, use)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading the automations that name a table: %w", err)
	}
	return nil
}

// starts is a schedule that will start its automation again. One without a next
// run is over.
const starts = `w.script_id = s.id AND w.enabled AND w.next_run_at IS NOT NULL AND s.enabled AND s.status = 'active'`

// promptsThatName reads the prompts that name a table, each with whether the
// caller has it: the library's, their own and those shared with them.
func promptsThatName(v Viewer, names string) (q string, args []any, err error) {
	c := v.Caller
	reach := portaldomain.NewReach(c.UserID, c.Email, c.Persona, portaldomain.ScopeAll)
	visible, visibleArgs, err := sq.Or{
		sq.Expr("?::boolean", c.IsAdmin),
		sq.Expr(`(prompts.enabled AND prompts.status = 'approved' AND (prompts.scope = 'global'
			OR (prompts.scope = 'persona' AND prompts.personas && string_to_array(?, '+'))))`, c.Persona),
		reachstore.PromptPredicate(reach),
	}.ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("saying which prompts the caller has: %w", err)
	}
	q, args, err = sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("prompts.id::text", "COALESCE(NULLIF(prompts.display_name, ''), prompts.name)").
		Column(sq.Expr("("+visible+")", visibleArgs...)).
		From("prompts").Where("prompts.content ~* ?", names).OrderBy("2", "1").ToSql()
	if err != nil {
		return "", nil, fmt.Errorf("reading the prompts that name a table: %w", err)
	}
	return q, args, nil
}

// usesFailed wraps what stopped the uses of a table from being read.
const usesFailed = "reading what uses a table: %w"

func (s Store) each(ctx context.Context, q string, args []any, each func(id, name string, visible bool)) error {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return fmt.Errorf(usesFailed, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		var visible bool
		if err := rows.Scan(&id, &name, &visible); err != nil {
			return fmt.Errorf(usesFailed, err)
		}
		each(id, name, visible)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf(usesFailed, err)
	}
	return nil
}

// Holder is who made the table of a name, empty when the name is free.
func (s Store) Holder(ctx context.Context, t tableregister.Target) (by, id string, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT registered_by, id FROM table_registrations
		WHERE connection_name = $1 AND catalog_name = $2 AND schema_name = $3 AND table_name = $4`,
		t.Connection, t.Catalog, t.Schema, t.Table).Scan(&by, &id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", fmt.Errorf("reading who has the name of a table: %w", err)
	}
	return by, id, nil
}
