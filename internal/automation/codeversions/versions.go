package codeversions

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/savedtogether"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// Version is one version of the list.
type Version struct {
	Version int       `json:"version" example:"7"`
	SavedAt time.Time `json:"saved_at"`
	// SavedBy is the person, ByAssistant that their AI assistant saved it, and
	// ByAutomation the automation that did, for them.
	SavedBy      string `json:"saved_by" example:"jane@example.com"`
	ByAssistant  bool   `json:"by_assistant,omitempty"`
	ByAutomation *Named `json:"by_automation,omitempty"`
	// ChangeSummary is what the person said it does differently.
	ChangeSummary string `json:"change_summary,omitempty" example:"Returns can be taken off the sales."`
	// Previous is the version before it, 0 for the first.
	Previous int `json:"previous" example:"6"`
	// Changed is what is different from that one, empty for the first.
	Changed []string `json:"changed" example:"code,form" enums:"code,form,name,description,category,tags"`
	// LinesAdded and LinesRemoved are of its code.
	LinesAdded   int         `json:"lines_added" example:"14"`
	LinesRemoved int         `json:"lines_removed" example:"2"`
	Form         FormChanges `json:"form"`
	// SavedTogether is the other automations that were saved with it.
	SavedTogether *savedtogether.Change `json:"saved_together,omitempty"`
	// RunsNow is that a run started now runs it, or that it is the newest of a
	// library, and NeverUsed that it was a proposal which nobody took.
	RunsNow   bool `json:"runs_now,omitempty"`
	NeverUsed bool `json:"never_used,omitempty"`
	// Environments are the environments that run it, first to last, when the
	// automation's application has several.
	Environments []string `json:"environments,omitempty" example:"dev"`
	// Roles are the roles that its runs have: those of who saved it, at the
	// time. Only the owner and administrators get them.
	Roles []string `json:"roles,omitempty" example:"analyst"`
}

// Named is an automation by its names.
type Named struct {
	ID          string `json:"id" example:"3f0c6c1e-8f5d-4f7e-9b1a-2f6d1c0a9e55"`
	Name        string `json:"name" example:"nightly-clean-up"`
	DisplayName string `json:"display_name" example:"Nightly clean-up"`
}

// FormChanges are the questions of the run form that are new, changed or gone,
// by the label people see.
type FormChanges struct {
	New     []string `json:"new,omitempty" example:"Take off returns"`
	Changed []string `json:"changed,omitempty" example:"Region"`
	Gone    []string `json:"gone,omitempty"`
}

// List is a page of versions, newest first.
type List struct {
	Items []Version `json:"items"`
	listquery.Counts
}

// snapshot is what one version held.
type snapshot struct {
	version                                    int
	source, display, description, category     string
	params                                     []script.Param
	tags                                       []string
	saved                                      Version
	status                                     string
	author                                     string
	roles                                      []string
	automationID, automationName, automationIs sql.NullString
	together, paramsJSON                       []byte
}

const versionsFrom = "script_versions v LEFT JOIN scripts by_s ON by_s.id = v.saved_by_script"

// together is the automations saved with a version, null for one saved alone.
const together = `CASE WHEN v.change_id IS NULL THEN NULL ELSE (
	SELECT jsonb_build_object('others', GREATEST(v.change_scripts - 1 - COUNT(*), 0), 'scripts',
	           COALESCE(jsonb_agg(jsonb_build_object('id', s.id, 'name', s.name, 'version', o.version) ORDER BY s.name, s.id), '[]'))
	  FROM script_versions o JOIN scripts s ON s.id = o.script_id
	 WHERE o.change_id = v.change_id AND o.script_id <> v.script_id) END`

func versionsQuery(au *automation, req listquery.Request) listquery.SQL {
	zone := "UTC"
	if req.Zone != nil && req.Zone.String() != "Local" {
		zone = req.Zone.String()
	}
	return listquery.SQL{
		From:  versionsFrom,
		Reach: sq.Expr("v.script_id = ?::uuid", au.id),
		Search: func(text string) sq.Sqlizer {
			all := sq.And{}
			for word := range strings.FieldsSeq(text) {
				one := sq.Or{
					listquery.Contains(word, "v.change_summary", "v.author", "by_s.name", "by_s.display_name",
						"(SELECT u.first_name || ' ' || u.last_name FROM users u WHERE u.email = lower(v.author))"),
					sq.Expr("to_char(v.created_at AT TIME ZONE ?, 'FMMonth FMDD, YYYY YYYY-MM-DD') ILIKE ?", zone, "%"+plain.Replace(word)+"%"),
				}
				if n, err := strconv.Atoi(word); err == nil {
					one = sq.Or{sq.Expr("v.version = ?::bigint", n), sq.Expr("concat_ws(' ', v.change_summary, to_char(v.created_at AT TIME ZONE ?, 'FMDD YYYY')) ~ ?", zone, `\m`+strings.TrimPrefix(word, "+")+`\M`)}
				}
				if strings.EqualFold(word, "version") {
					continue
				}
				all = append(all, one)
			}
			return all
		},
		Best: func(text string) sq.Sqlizer {
			n, err := strconv.Atoi(strings.TrimSpace(text))
			if err != nil {
				n = -1
			}
			return sq.Expr("v.version = ?::bigint DESC", n)
		},
		Default: "v.version DESC", Tie: "v.version",
	}
}

var plain = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

const snapshotColumns = `v.version, v.source_code, v.display_name, v.description, v.category, v.params, v.tags, v.status, v.author, v.author_roles, v.by_agent,
	v.created_at, v.change_summary, by_s.id::text, by_s.name, by_s.display_name, ` + together

func scanSnapshot(scan func(...any) error) (*snapshot, error) {
	s := &snapshot{}
	err := scan(&s.version, &s.source, &s.display, &s.description, &s.category, &s.paramsJSON, pq.Array(&s.tags), &s.status, &s.author, pq.Array(&s.roles),
		&s.saved.ByAssistant, &s.saved.SavedAt, &s.saved.ChangeSummary, &s.automationID, &s.automationName, &s.automationIs, &s.together)
	if err != nil {
		return nil, fmt.Errorf("reading a version: %w", err)
	}
	if err := json.Unmarshal(s.paramsJSON, &s.params); err != nil {
		return nil, fmt.Errorf("reading the form of a version: %w", err)
	}
	if len(s.together) > 0 {
		s.saved.SavedTogether = &savedtogether.Change{}
		if err := json.Unmarshal(s.together, s.saved.SavedTogether); err != nil {
			return nil, fmt.Errorf("reading what a version was saved with: %w", err)
		}
	}
	return s, nil
}

// shown is the version as the page shows it, beside the one before it, which
// is nil for the first.
func (s *snapshot) shown(before *snapshot, au *automation, in running) Version {
	v := s.saved
	v.Version, v.SavedAt, v.SavedBy, v.Changed = s.version, v.SavedAt.UTC(), s.author, []string{}
	v.RunsNow, v.NeverUsed, v.Environments = s.version == in.now, s.status != script.VersionStatusApplied, in.environments[s.version]
	if au.owned && !au.library {
		v.Roles = s.roles
	}
	if s.automationID.Valid {
		v.ByAutomation = &Named{ID: s.automationID.String, Name: s.automationName.String, DisplayName: s.automationIs.String}
	}
	if before == nil {
		return v
	}
	v.Previous = before.version
	v.LinesAdded, v.LinesRemoved = textpatch.LinesChanged(before.source, s.source)
	v.Form = formChanges(before.params, s.params)
	for _, part := range []struct {
		name string
		same bool
	}{
		{"code", before.source == s.source},
		{"form", script.ParamsEqual(before.params, s.params)},
		{"name", before.display == s.display},
		{"description", before.description == s.description},
		{"category", before.category == s.category},
		{"tags", slices.Equal(before.tags, s.tags)},
	} {
		if !part.same {
			v.Changed = append(v.Changed, part.name)
		}
	}
	return v
}

// running is the version that a run started now runs, 0 for none, and which
// environments run which version when the application has several.
type running struct {
	now          int
	environments map[int][]string
}

// running reads which versions of the automation run where (appenv.RunVersionIn).
func (a *api) running(ctx context.Context, au *automation) (running, error) {
	if au.library {
		return running{now: au.version}, nil
	}
	out := running{now: cmp.Or(au.released, au.version), environments: map[int][]string{}}
	all, err := a.Environments.EnvironmentsOf(ctx, au.id)
	if err != nil {
		return out, fmt.Errorf("reading the environments of the automation: %w", err)
	}
	for _, e := range all {
		if e.Single {
			if e.ReleasedOnly {
				out.now = e.Version
			}
			continue
		}
		if e.Last {
			out.now = e.Version
		}
		if e.Version > 0 {
			out.environments[e.Version] = append(out.environments[e.Version], e.Environment)
		}
	}
	return out, nil
}

func formChanges(before, after []script.Param) FormChanges {
	label := func(p script.Param) string { return cmp.Or(p.Label, p.Name) }
	was, out := map[string]script.Param{}, FormChanges{}
	for _, p := range before {
		was[p.Name] = p
	}
	for _, p := range after {
		old, had := was[p.Name]
		delete(was, p.Name)
		switch {
		case !had:
			out.New = append(out.New, label(p))
		case !reflect.DeepEqual(old, p):
			out.Changed = append(out.Changed, label(p))
		}
	}
	for _, p := range before {
		if _, gone := was[p.Name]; gone {
			out.Gone = append(out.Gone, label(p))
		}
	}
	return out
}

// list answers a page of versions.
//
// @Summary      List the versions of an automation
// @Description  A page of the versions, newest first, without their code: who saved each, what they said it does differently, how many lines it added and removed and which questions of the run form it changed, each compared with the version before it. q searches the words of the change, the person or automation that saved it, the day (in the time zone tz) and the number; the version with exactly that number comes first. runs_now marks the version that a run started now runs; when the automation's application has several environments, environments names those that run a version, and a version that no release holds runs in none. roles, the roles that the runs of a version have, is there for the owner and administrators only. There are no filters and no other order.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Script ID"
// @Param        q         query  string  false  "Search words"
// @Param        tz        query  string  false  "Time zone of the days in q, such as America/New_York"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  List
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/versions/list [get]
func (a *api) list(w http.ResponseWriter, r *http.Request, au *automation) {
	req, err := listquery.Read(r, listquery.Fields{})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	query := versionsQuery(au, req)
	out := List{Items: []Version{}}
	g, ctx := errgroup.WithContext(r.Context())
	var found []compared
	var in running
	g.Go(func() (err error) { out.Counts, err = query.Count(ctx, a.DB, req); return err })
	g.Go(func() (err error) { found, err = a.page(ctx, au, query, req); return err })
	g.Go(func() (err error) { in, err = a.running(ctx, au); return err })
	if err := g.Wait(); err != nil {
		a.fail(w, r, err)
		return
	}
	for _, c := range found {
		out.Items = append(out.Items, c.version.shown(c.before, au, in))
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// compared is a version and the one before it, nil for the first.
type compared struct{ version, before *snapshot }

func (a *api) page(ctx context.Context, au *automation, query listquery.SQL, req listquery.Request) ([]compared, error) {
	q, err := query.Rows(req, snapshotColumns)
	if err != nil {
		return nil, fmt.Errorf("asking for the versions: %w", err)
	}
	var found []*snapshot
	if err := query.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		s, err := scanSnapshot(rows.Scan)
		found = append(found, s)
		return err
	}); err != nil {
		return nil, fmt.Errorf("listing the versions: %w", err)
	}
	numbers := make([]int64, 0, len(found))
	for _, s := range found {
		numbers = append(numbers, int64(s.version))
	}
	before, err := a.before(ctx, au.id, numbers)
	if err != nil {
		return nil, err
	}
	out := make([]compared, 0, len(found))
	for _, s := range found {
		out = append(out, compared{s, before[s.version]})
	}
	return out, nil
}

// before is the version before each of numbers, by the later one's number.
func (a *api) before(ctx context.Context, id string, numbers []int64) (map[int]*snapshot, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+snapshotColumns+`, n.number
		FROM unnest($2::int[]) n(number)
		JOIN LATERAL (SELECT MAX(p.version) AS version FROM script_versions p WHERE p.script_id = $1::uuid AND p.version < n.number) prev ON TRUE
		JOIN script_versions v ON v.script_id = $1::uuid AND v.version = prev.version
		LEFT JOIN scripts by_s ON by_s.id = v.saved_by_script`, id, pq.Array(numbers))
	if err != nil {
		return nil, fmt.Errorf("reading the versions before: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]*snapshot{}
	for rows.Next() {
		var number int
		s, err := scanSnapshot(func(into ...any) error { return rows.Scan(append(into, &number)...) })
		if err != nil {
			return nil, err
		}
		out[number] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the versions before: %w", err)
	}
	return out, nil
}
