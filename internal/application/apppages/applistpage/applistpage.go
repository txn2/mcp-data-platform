// Package applistpage answers the list of applications: each with its status,
// its projects and their attributes, by the portal's list rules (#3366).
package applistpage

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apphttp"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/application/envfacts"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// statusAge is how old the status of an application in the list may be before
// it is read again (#3583).
const statusAge = 15 * time.Second

// What the status of an application says.
const (
	noteProblems   = "problems"
	noteBlocked    = "blocked"
	noteFailed     = "failed_migration"
	noteMigrations = "migrations"
	noteUnreleased = "unreleased"
	noteUnknown    = "unknown"
	noteReading    = "reading"
	noteReleased   = "released"
	noteNothing    = "nothing"
)

// Note is one thing a row says about an application's status.
type Note struct {
	// Kind is problems, blocked (problems that stop a release),
	// failed_migration (the last migration failed in Environment, which still
	// runs its release; Version is the migration's), migrations
	// waiting in Environment, unreleased parts, unknown (the status could not
	// be read), reading (it is being read for the first time), released
	// (everything is) or nothing (nothing to release yet).
	Kind        string `json:"kind" enums:"problems,blocked,failed_migration,migrations,unreleased,unknown,reading,released,nothing" example:"migrations"`
	Count       int    `json:"count,omitempty" example:"2"`
	Environment string `json:"environment,omitempty" example:"prod"`
	Version     int    `json:"version,omitempty" example:"54"`
}

// Row is an application in the list.
type Row struct {
	applisting.Listed
	// Notes is its status, the most serious first and never empty. All but
	// released, nothing and reading need attention.
	Notes []Note `json:"notes"`
	// Projects are the ones it is in, as far as the caller sees them.
	Projects []project.Ref `json:"projects"`
	// Attributes are the values its projects show in lists.
	Attributes []linkfilter.RowAttribute `json:"attributes"`
}

// notesOf is what the counts of an application and its failed migrations say.
func notesOf(l applisting.Listed, failures []envfacts.Failure) []Note {
	failed := make([]Note, 0, len(failures))
	for _, f := range failures {
		failed = append(failed, Note{Kind: noteFailed, Environment: f.Environment, Version: f.Version})
	}
	if !l.Counts.Known {
		if l.CountsState == applisting.StateReading {
			return append(failed, Note{Kind: noteReading})
		}
		return append(failed, Note{Kind: noteUnknown})
	}
	out := failed
	add := func(n Note) {
		if n.Count > 0 {
			out = append(out, n)
		}
	}
	add(Note{Kind: noteProblems, Count: l.Counts.Problems})
	add(Note{Kind: noteBlocked, Count: l.Counts.Blocking})
	add(Note{Kind: noteUnreleased, Count: l.Counts.Unreleased})
	for _, m := range l.Counts.Migrations {
		add(Note{Kind: noteMigrations, Count: m.Pending, Environment: m.Environment})
	}
	switch {
	case len(out) > 0:
	case l.CurrentRelease == 0:
		out = append(out, Note{Kind: noteNothing})
	default:
		out = append(out, Note{Kind: noteReleased})
	}
	return out
}

var noteRank = map[string]int{
	noteFailed: 7, noteProblems: 6, noteBlocked: 5, noteMigrations: 4, noteUnreleased: 3, noteUnknown: 2, noteReading: 1,
}

func (r *Row) needsAttention() bool { return noteRank[r.Notes[0].Kind] > noteRank[noteReading] }

func (r *Row) noteKinds() []string {
	out := make([]string, 0, len(r.Notes))
	for _, n := range r.Notes {
		out = append(out, n.Kind)
	}
	return out
}

// noProject is the filter's value for an application in no project the caller
// sees.
const noProject = "none"

func (r *Row) projectIDs() []string {
	if len(r.Projects) == 0 {
		return []string{noProject}
	}
	out := make([]string, 0, len(r.Projects))
	for _, p := range r.Projects {
		out = append(out, p.ID)
	}
	return out
}

// ownerField is the owner as a filter and an order.
const ownerField = "owner"

func yesNo(b bool) []string {
	if b {
		return []string{"yes"}
	}
	return []string{"no"}
}

// attribute is the values r has for the filter of an attribute.
func (r *Row) attribute(filter string) []string {
	for _, a := range r.Attributes {
		if a.Filter == filter {
			return a.Values
		}
	}
	return nil
}

// lister is the list over rows, names and the attribute filters asked for.
func lister(rows []*Row, names map[string]string, asked []string) listquery.Memory[*Row] {
	name := func(a, b *Row) int { return strings.Compare(a.Name, b.Name) }
	projects := map[string]string{}
	filters := map[string]func(*Row) []string{
		"project":   func(r *Row) []string { return r.projectIDs() },
		ownerField:  func(r *Row) []string { return []string{strings.ToLower(r.OwnerEmail)} },
		"status":    func(r *Row) []string { return r.noteKinds() },
		"attention": func(r *Row) []string { return yesNo(r.needsAttention()) },
		"schema":    func(r *Row) []string { return yesNo(r.Schema != "") },
	}
	attribute := func(filter string) {
		if filters[filter] == nil {
			filters[filter] = func(r *Row) []string { return r.attribute(filter) }
		}
	}
	for _, r := range rows {
		for _, p := range r.Projects {
			projects[p.ID] = p.Name
		}
		for _, a := range r.Attributes {
			attribute(a.Filter)
		}
	}
	// A filter by an attribute no row has any more finds nothing.
	for _, f := range asked {
		attribute(f)
	}
	return listquery.Memory[*Row]{
		Text: func(r *Row) []string {
			return []string{r.Name, r.Description}
		},
		Owners: func(r *Row) []listquery.Owner {
			return []listquery.Owner{{Address: r.OwnerEmail, Name: names[strings.ToLower(r.OwnerEmail)]}}
		},
		Name:    func(r *Row) []string { return []string{r.Name} },
		Filters: filters,
		Times:   map[string]func(*Row) time.Time{"updated": func(r *Row) time.Time { return r.UpdatedAt }},
		Sorts: map[string]func(a, b *Row) int{
			"name":    name,
			"status":  func(a, b *Row) int { return cmp.Compare(noteRank[b.Notes[0].Kind], noteRank[a.Notes[0].Kind]) },
			"release": func(a, b *Row) int { return cmp.Compare(a.CurrentRelease, b.CurrentRelease) },
			"updated": func(a, b *Row) int { return a.UpdatedAt.Compare(b.UpdatedAt) },
			ownerField: func(a, b *Row) int {
				return strings.Compare(personSort(names, a.OwnerEmail), personSort(names, b.OwnerEmail))
			},
		},
		Default: name,
		Labels: map[string]func(string) string{
			"project":  func(id string) string { return projects[id] },
			ownerField: func(email string) string { return names[email] },
		},
	}
}

// personSort orders people by name, and by address without one.
func personSort(names map[string]string, email string) string {
	email = strings.ToLower(email)
	return strings.ToLower(cmp.Or(names[email], email))
}

// Config is what the list reads.
type Config struct {
	DB      *sql.DB
	Service *appsvc.Service
	Actor   func(*http.Request) *application.Actor
	// Names is the full name of each address that has one.
	Names func(ctx context.Context, emails []string) (map[string]string, error)
}

// listed is one page of the applications.
type listed struct {
	Items []*Row `json:"items"`
	listquery.Counts
	// Reading is how many of all applications have their status read now: ask
	// again for them.
	Reading int `json:"reading" example:"0"`
}

// List answers the applications page.
//
// @Summary      List applications with filters
// @Description  Every application of the platform, a page at a time, with the search, filters and orders of the portal's lists: q looks through the name, the description and the owner; f.project (a project's id, or none), f.owner (an address), f.status (failed_migration, problems, blocked, migrations, unreleased, unknown, reading, released, nothing), f.attention (yes, no), f.schema (yes, no: whether it has a database schema, of which an application has one at most), f.updated (1h, 24h, 7d, 30d or days) and f.attr.<group>.<attribute>; sort name, status, owner, release or updated. notes is each status, the most serious first; failed_migration is an environment whose last migration failed (environment, version), until one applies there. The list never waits for a slow application: counts_state reading means counts are what was read at counts_read_at and are being read again, and reading is how many are. Projects and attributes are only those the caller sees. Readable by everyone signed in.
// @Param        q         query  string  false  "Words to look for"
// @Param        sort      query  string  false  "name, status, owner, release or updated; a leading minus turns it round"
// @Param        page      query  integer false  "Page, from 1"
// @Param        per_page  query  integer false  "At most 200"
// @Success      200  {object}  listed
// @Tags         Applications
// @Produce      json
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/application-list [get]
func (p Config) List(w http.ResponseWriter, r *http.Request) {
	if _, ok := apphttp.ActorOf(w, r, p.Actor); !ok {
		return
	}
	rows, names, err := p.rows(r.Context())
	if err != nil {
		apphttp.Answer(w, nil, err)
		return
	}
	attributes := []string{}
	for key := range r.URL.Query() {
		if f, ok := strings.CutPrefix(key, "f."); ok && strings.HasPrefix(f, "attr.") {
			attributes = append(attributes, f)
		}
	}
	all := lister(rows, names, attributes)
	req, err := listquery.Read(r, all.Fields())
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	out := listed{}
	out.Items, out.Counts = all.Of(rows, req)
	for _, row := range rows {
		if row.CountsState == applisting.StateReading {
			out.Reading++
		}
	}
	apphttp.Answer(w, out, nil)
}

// rows is every application with its status and its projects, and the names of
// their owners.
func (p Config) rows(ctx context.Context) ([]*Row, map[string]string, error) {
	apps, err := p.Service.Store.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	ids, owners := make([]string, 0, len(apps)), []string{}
	for i := range apps {
		ids = append(ids, apps[i].Name)
		if email := strings.ToLower(apps[i].OwnerEmail); !slices.Contains(owners, email) {
			owners = append(owners, email)
		}
	}
	var held map[string]linkfilter.Row
	var names map[string]string
	var failed map[string][]envfacts.Failure
	var counted []applisting.Listed
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { held, err = linkfilter.Rows(gctx, linkfilter.KindApplication, ids); return err })
	g.Go(func() (err error) { names, err = p.namesOf(gctx, owners); return err })
	g.Go(func() (err error) { failed, err = envfacts.Failing(gctx, p.DB); return err })
	g.Go(func() error { counted = p.Service.Counted(gctx, apps, statusAge); return nil })
	if err := g.Wait(); err != nil {
		return nil, nil, err
	}
	out := make([]*Row, 0, len(apps))
	for _, l := range counted {
		row := &Row{Listed: l, Notes: notesOf(l, failed[l.ID]), Projects: held[l.Name].Projects, Attributes: held[l.Name].Attributes}
		if row.Projects == nil {
			row.Projects = []project.Ref{}
		}
		if row.Attributes == nil {
			row.Attributes = []linkfilter.RowAttribute{}
		}
		out = append(out, row)
	}
	return out, names, nil
}

// namesAtOnce is how many addresses are named in one statement.
const namesAtOnce = 100

func (p Config) namesOf(ctx context.Context, emails []string) (map[string]string, error) {
	out := map[string]string{}
	for some := range slices.Chunk(emails, namesAtOnce) {
		names, err := p.Names(ctx, some)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, names)
	}
	return out, nil
}
