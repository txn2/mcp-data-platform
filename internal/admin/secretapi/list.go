package secretapi

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/lastused"
	"github.com/txn2/mcp-data-platform/internal/admin/secretneeds"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Pages is what the list of secrets and the page of one are made of.
type Pages struct {
	Store *secretstore.Store
	DB    *sql.DB
	Needs secretneeds.Finder
	Rules secretneeds.Rules
	// Connections are all there are, with their addresses.
	Connections func(ctx context.Context) ([]connserved.Connection, error)
	// Projects are the projects each secret relates to, as an administrator
	// sees them. Nil without projects.
	Projects func(ctx context.Context, by string) (map[string][]projectsecret.In, error)
	Now      func() time.Time
}

// The states of a secret, the first that holds.
const (
	StateNotStored = "not_stored"
	StateWaiting   = "waiting"
	StateRefused   = "refused"
	StateCannot    = "cannot_use"
	StateEnded     = "ran_out"
	StateEndsSoon  = "runs_out_soon"
	StateNotUsed   = "not_used"
	StateWorks     = "works"
)

var stateWords = map[string]string{
	StateNotStored: "Not stored", StateWaiting: "Value missing", StateRefused: "Rejected by the service",
	StateCannot: "Permission missing", StateEnded: "Expired", StateEndsSoon: "Expires within 30 days",
	StateNotUsed: "Not used", StateWorks: "Working",
}

// The values of the filter by persona that are not a persona.
const (
	personaAll     = "all"
	personaOwnRuns = "own_runs"
	personaNotSet  = "not_set"
)

const (
	none     = "none"
	soonDays = 30
	// maxNamed is how many names a row carries; the page of the secret has all.
	maxNamed = 3
)

// Named are the first names of a longer list.
type Named struct {
	Names []string `json:"names" example:"shop"`
	Total int      `json:"total" example:"1"`
}

func (n *Named) add(name string) {
	n.Total++
	if len(n.Names) < maxNamed {
		n.Names = append(n.Names, name)
	}
}

// UsedBy counts what uses a secret.
type UsedBy struct {
	Named
	Connections  int `json:"connections" example:"1"`
	Automations  int `json:"automations" example:"2"`
	Applications int `json:"applications" example:"0"`
	BotChecks    int `json:"bot_checks" example:"0"`
}

func (b *UsedBy) count(u secretneeds.Use) {
	b.add(u.Name)
	switch u.Kind {
	case secretneeds.KindConnection:
		b.Connections++
	case secretneeds.KindAutomation:
		b.Automations++
	case secretneeds.KindApplication:
		b.Applications++
	case secretneeds.KindBotCheck:
		b.BotChecks++
	}
}

// Row is one secret in the list. It never has the value. Of a name that is
// used and that nobody saved, only the name, the kind, the state and what
// uses it are known.
type Row struct {
	secretstore.Secret
	secretstore.Dates
	State string `json:"state" enums:"not_stored,waiting,refused,cannot_use,ran_out,runs_out_soon,not_used,works"`
	// Placeholder is the text a request names it by.
	Placeholder string `json:"placeholder" example:"{{secret:shop-key}}"`
	// Application is the application the secret belongs to, whose page is
	// Href, and People how many people saved their own there.
	Application string `json:"application,omitempty" example:"Store app"`
	Href        string `json:"href,omitempty" example:"/portal/applications/store-app"`
	People      int    `json:"people,omitempty" example:"3"`
	UsedBy      UsedBy `json:"used_by"`
	// RefusedBy are the connections whose service refused the value, and
	// CannotUse what may not use the secret as it is set.
	RefusedBy Named              `json:"refused_by"`
	CannotUse Named              `json:"cannot_use"`
	Projects  []projectsecret.In `json:"projects"`
	Version   string             `json:"version,omitempty" example:"1798112000000000"`

	uses []secretneeds.Use
}

// Rows is the page of secrets asked for.
type Rows struct {
	listquery.Counts
	Secrets []Row `json:"secrets"`
	// CanStore is false when the server has no key to encrypt a value with:
	// none can be saved then.
	CanStore bool `json:"can_store"`
	// Waiting and NotStored count over all secrets, and Stopped is what does
	// not work because of the waiting ones.
	Waiting   int   `json:"waiting" example:"2"`
	NotStored int   `json:"not_stored" example:"1"`
	Stopped   Named `json:"stopped"`
}

func (h *handler) pages(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if h.cfg.Pages.Now == nil {
		h.cfg.Pages.Now = time.Now
	}
	h.cfg.Trail.Steps.Register(undoKind, undo.Behind(wrap), undo.TheirOwn, h.restore)
	mux.Handle("GET "+secretsPath+"/list", wrap(http.HandlerFunc(h.rows)))
	mux.Handle("GET "+secretsPath+"/name-available", wrap(http.HandlerFunc(h.nameAvailable)))
	mux.Handle("GET "+secretsPath+"/{name}/details", wrap(http.HandlerFunc(h.details)))
	mux.Handle("PATCH "+secretsPath+"/{name}", wrap(http.HandlerFunc(h.change)))
	mux.Handle("PUT "+secretsPath+"/{name}/value", wrap(http.HandlerFunc(h.value)))
	mux.Handle("POST "+secretsPath+"/bulk", wrap(bulk(mux)))
}

// rows handles GET /api/v1/admin/secrets/list.
//
// @Summary      List secrets as the page shows them
// @Description  Every secret, those of applications by name only, and every name that something uses and nobody saved, with what uses each, its state, when its value was entered and runs out, when it was last used and the projects it relates to. q looks through the name, the text for requests, the description, the connections, the personas and the names of what uses it. Filters: state (not_stored, waiting, refused, cannot_use, ran_out, runs_out_soon, not_used, works), sent_to (a connection, bot_check, script_token or application_identity), persona (a persona, all, own_runs, not_set), project (its id, or none), last_used (7d, 30d, 90d, older, never, unknown). Sorts: name, value, last, changed. A value is never returned.
// @Tags         Secrets
// @Produce      json
// @Param        q         query  string  false  "Words to look for"
// @Param        sort      query  string  false  "name, value, last or changed; with a minus for the other direction"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Secrets on a page, 50 by default and 200 at most"
// @Success      200  {object}  Rows
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/secrets/list [get]
func (h *handler) rows(w http.ResponseWriter, r *http.Request) {
	q, ok := h.ask(w, r)
	if !ok {
		return
	}
	out := Rows{CanStore: h.cfg.Pages.Store.CanSeal(), Stopped: Named{Names: []string{}}}
	var stopped []string
	for _, s := range q.all {
		switch s.State {
		case StateNotStored:
			out.NotStored++
		case StateWaiting:
			out.Waiting++
			for _, u := range s.uses {
				if !slices.Contains(stopped, u.Kind+u.ID) {
					stopped = append(stopped, u.Kind+u.ID)
					out.Stopped.add(u.Name)
				}
			}
		}
	}
	out.Secrets, out.Counts = q.list.Of(q.all, q.req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// asked is every row and how the request wants them.
type asked struct {
	all  []Row
	list listquery.Memory[Row]
	req  listquery.Request
}

// ask reads the rows, or answers why it cannot.
func (h *handler) ask(w http.ResponseWriter, r *http.Request) (asked, bool) {
	req, err := listquery.Read(r, h.secretList(nil).Fields())
	if err == nil {
		var all []Row
		if all, err = h.all(r.Context(), h.cfg.Author(r)); err == nil {
			return asked{all: all, list: h.secretList(all), req: req}, true
		}
	}
	listanswer.Failed(w, r, "the secrets", err)
	return asked{}, false
}

// read is everything the rows are made of.
type read struct {
	secrets  []secretstore.Secret
	dates    map[string]secretstore.Dates
	owned    []secretstore.AppNamed
	apps     map[string]application
	uses     secretneeds.Uses
	projects map[string][]projectsecret.In
}

type application struct {
	name        string
	connections []string
}

func (h *handler) read(ctx context.Context, by string) (read, error) {
	var out read
	p := h.cfg.Pages
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.secrets, err = p.Store.List(ctx); return err })
	g.Go(func() (err error) { out.dates, err = p.Store.Dates(ctx, ""); return err })
	g.Go(func() (err error) { out.owned, err = p.Store.AppNames(ctx); return err })
	g.Go(func() (err error) { out.apps, err = p.applications(ctx); return err })
	g.Go(func() (err error) { out.uses, err = p.Needs.All(ctx); return err })
	if p.Projects != nil {
		g.Go(func() (err error) { out.projects, err = p.Projects(ctx, by); return err })
	}
	if err := g.Wait(); err != nil {
		return read{}, fmt.Errorf("reading the secrets: %w", err)
	}
	return out, nil
}

func (p *Pages) applications(ctx context.Context) (map[string]application, error) {
	rows, err := p.DB.QueryContext(ctx, `SELECT id, name, secret_connections FROM applications`)
	if err != nil {
		return nil, fmt.Errorf("reading the applications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]application{}
	for rows.Next() {
		var id string
		var a application
		if err := rows.Scan(&id, &a.name, pq.Array(&a.connections)); err != nil {
			return nil, fmt.Errorf("reading the applications: %w", err)
		}
		out[id] = a
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the applications: %w", err)
	}
	return out, nil
}

// all is every row, by its state now. by is the administrator who asks.
func (h *handler) all(ctx context.Context, by string) ([]Row, error) {
	from, err := h.read(ctx, by)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(from.secrets))
	stored := map[string]bool{}
	for _, s := range from.secrets {
		stored[s.Name] = true
		d := from.dates[s.Name]
		row := Row{Secret: s, Dates: d, Version: s.Version(), uses: h.cfg.Pages.Rules.Judge(from.uses[s.Name], s, d.ValueSetAt)}
		out = append(out, h.finish(row, from, stateOf))
	}
	for _, a := range from.owned {
		app, ok := from.apps[a.ApplicationID]
		if !ok {
			continue // the application is gone, and its secrets go with it
		}
		row := Row{
			Name: secretref.AppPrefix + app.name + "/" + a.Secret, Kind: a.Kind, AllowConnections: app.connections, UpdatedAt: a.SetAt, CreatedAt: a.SetAt,
			ValueSetAt: &a.SetAt, LastUsedAt: a.LastUsedAt, UseKnownSince: a.UseKnownSince,
			Application: app.name, Href: "/portal/applications/" + url.PathEscape(app.name), People: a.People,
		}
		row.uses = from.uses[row.Name]
		stored[row.Name] = true
		out = append(out, h.finish(row, from, func(*Row, string) string { return StateWorks }))
	}
	for name, uses := range from.uses {
		if stored[name] || strings.HasPrefix(name, secretref.AppPrefix) {
			continue
		}
		row := Row{Name: name, Kind: kindAsked(uses), uses: uses}
		out = append(out, h.finish(row, from, func(*Row, string) string { return StateNotStored }))
	}
	return out, nil
}

// kindAsked is the kind of secret its users expect.
func kindAsked(uses []secretneeds.Use) string {
	if slices.ContainsFunc(uses, func(u secretneeds.Use) bool { return !u.AsksForCode() }) {
		return secretstore.KindValue
	}
	return secretstore.KindTOTP
}

func (h *handler) finish(row Row, from read, state func(r *Row, today string) string) Row {
	row.Projects = from.projects[row.Name]
	if row.Projects == nil {
		row.Projects = []projectsecret.In{}
	}
	if row.AllowConnections == nil {
		row.AllowConnections = []string{}
	}
	if row.AllowPersonas == nil {
		row.AllowPersonas = []string{}
	}
	row.Placeholder = placeholder(row.Kind, row.Name)
	row.UsedBy.Names, row.RefusedBy.Names, row.CannotUse.Names = []string{}, []string{}, []string{}
	for _, u := range row.uses {
		row.count(u)
	}
	row.State = state(&row, h.cfg.Pages.Now().UTC().Format(time.DateOnly))
	return row
}

func placeholder(kind, name string) string {
	if kind == secretstore.KindTOTP {
		return "{{totp:" + name + "}}"
	}
	return "{{secret:" + name + "}}"
}

func (r *Row) count(u secretneeds.Use) {
	r.UsedBy.count(u)
	if u.Refused {
		r.RefusedBy.add(u.Name)
	}
	if len(u.Cannot) > 0 {
		r.CannotUse.add(u.Name)
	}
	if at := u.AnsweredAt(); u.Holds() && !r.Waiting && !at.IsZero() && (r.LastUsedAt == nil || at.After(*r.LastUsedAt)) {
		r.LastUsedAt = &at
	}
}

func stateOf(r *Row, today string) string {
	soon := ""
	if day, err := time.Parse(time.DateOnly, today); err == nil {
		soon = day.AddDate(0, 0, soonDays).Format(time.DateOnly)
	}
	switch {
	case r.Waiting:
		return StateWaiting
	case r.RefusedBy.Total > 0:
		return StateRefused
	case r.CannotUse.Total > 0:
		return StateCannot
	case r.ValueEndsOn != "" && r.ValueEndsOn < today:
		return StateEnded
	case r.ValueEndsOn != "" && r.ValueEndsOn <= soon:
		return StateEndsSoon
	case len(r.uses) == 0:
		return StateNotUsed
	}
	return StateWorks
}

func (r Row) lastUsed(now time.Time) string {
	switch {
	case r.State == StateNotStored:
		return lastused.Never
	case r.LastUsedAt == nil && r.CreatedAt.Before(r.UseKnownSince):
		return lastused.Unknown
	}
	return lastused.Group(r.LastUsedAt, now)
}

func (r Row) personas() []string {
	switch {
	case r.State == StateNotStored:
		return []string{personaNotSet}
	case r.Application != "":
		return []string{personaOwnRuns}
	case len(r.AllowPersonas) == 0:
		return []string{personaAll}
	}
	return r.AllowPersonas
}

func (r Row) projectIDs() []string {
	if len(r.Projects) == 0 {
		return []string{none}
	}
	out := make([]string, 0, len(r.Projects))
	for _, p := range r.Projects {
		out = append(out, p.ID)
	}
	return out
}

func (h *handler) personaName(name string) string {
	switch name {
	case personaAll:
		return "All"
	case personaOwnRuns:
		return "Only runs of its automation"
	case personaNotSet:
		return "Not set"
	}
	if p, ok := h.cfg.Pages.Rules.Personas.Get(name); ok {
		return cmp.Or(p.DisplayName, p.Name)
	}
	return name
}

func (h *handler) searched(r Row) []string {
	out := make([]string, 0, len(r.uses))
	out = append(out, r.Name, r.Placeholder, r.Description, r.Application)
	for _, c := range r.AllowConnections {
		out = append(out, c, secretneeds.PortalUses[c])
	}
	for _, p := range r.AllowPersonas {
		out = append(out, p, h.personaName(p))
	}
	for _, u := range r.uses {
		out = append(out, u.Name)
	}
	return out
}

// secretList is how the secrets are searched, filtered and ordered. all names the
// projects.
func (h *handler) secretList(all []Row) listquery.Memory[Row] {
	now := h.cfg.Pages.Now()
	projects := map[string]string{none: "None"}
	for _, r := range all {
		for _, p := range r.Projects {
			projects[p.ID] = p.Name
		}
	}
	name := func(a, b Row) int { return strings.Compare(a.Name, b.Name) }
	return listquery.Memory[Row]{
		Text: h.searched,
		Name: func(r Row) []string { return []string{r.Name} },
		Filters: map[string]func(Row) []string{
			"state":     func(r Row) []string { return []string{r.State} },
			"sent_to":   func(r Row) []string { return r.AllowConnections },
			"persona":   Row.personas,
			"project":   Row.projectIDs,
			"last_used": func(r Row) []string { return []string{r.lastUsed(now)} },
		},
		Sorts: map[string]func(a, b Row) int{
			"name":    name,
			"value":   func(a, b Row) int { return lastused.Compare(a.valueAt(), b.valueAt()) },
			"last":    func(a, b Row) int { return lastused.Compare(a.LastUsedAt, b.LastUsedAt) },
			"changed": func(a, b Row) int { return a.UpdatedAt.Compare(b.UpdatedAt) },
		},
		Default: name,
		Labels: map[string]func(string) string{
			"state":     func(v string) string { return stateWords[v] },
			"sent_to":   func(v string) string { return cmp.Or(secretneeds.PortalUses[v], v) },
			"persona":   h.personaName,
			"project":   func(v string) string { return projects[v] },
			"last_used": lastused.Label,
		},
	}
}

// valueAt orders by when the value was entered: not at all first, and one
// from before that was kept by the last change, which is not before it.
func (r Row) valueAt() *time.Time {
	switch {
	case r.State == StateNotStored || r.Waiting:
		return nil
	case r.ValueSetAt == nil:
		return &r.UpdatedAt
	}
	return r.ValueSetAt
}
