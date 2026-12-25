package connlistapi

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/connserved"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// Where a connection was set.
const (
	SetInFile   = "file"
	SetInPortal = "portal"
	SetBySystem = "system"
)

// Item is one connection in the list.
type Item struct {
	// ID is what a bulk action names the connection by.
	ID   string `json:"id" example:"trino/warehouse"`
	Kind string `json:"kind" example:"trino"`
	Name string `json:"name" example:"warehouse"`
	// Connection is the name a call uses, when it is not Name.
	Connection  string `json:"connection,omitempty"`
	Description string `json:"description" example:"Orders and customers."`
	Address     string `json:"address" example:"trino.example.com:8443"`
	// Default marks the connection a call of its kind that names none uses.
	Default bool `json:"default,omitempty"`
	// Problems is everything to say of the connection, the worst first; State
	// is that of the first. A connection that works has one, "works".
	State          string               `json:"state" example:"works"`
	Problems       []connhealth.Problem `json:"problems"`
	NeedsAttention bool                 `json:"needs_attention"`
	// LastAnswerAt is the last call or test that was answered.
	LastAnswerAt *time.Time       `json:"last_answer_at,omitempty"`
	LastTest     *connhealth.Test `json:"last_test,omitempty"`
	WaitingFor   []string         `json:"waiting_for" example:"acme-shipping-key"`
	// SignIn is absent for a connection nobody signs in to.
	SignIn *connhealth.SignIn `json:"sign_in,omitempty"`
	// Database is the last health check of an application database, by the
	// rule of its Health page; absent when there is no recent one.
	Database   *connhealth.Database      `json:"database,omitempty"`
	Tools      int                       `json:"tools" example:"6"`
	Projects   []project.Ref             `json:"projects"`
	Attributes []linkfilter.RowAttribute `json:"attributes"`
	SetIn      string                    `json:"set_in" enums:"file,portal,system"`
	AddedBy    string                    `json:"added_by,omitempty" example:"dana@example.com"`
	UpdatedAt  *time.Time                `json:"updated_at,omitempty"`
	// CanChange is false for a connection set in the configuration file or by
	// the portal itself, and where nothing can be changed.
	CanChange bool `json:"can_change"`
	// Version goes with a change in If-Match.
	Version string `json:"version" example:"412"`

	filters []string
	// config is read here and never answered.
	config map[string]any
}

const (
	// kindDatabase is the kind of an application database.
	kindDatabase = "appdb"
	kindGraphQL  = "graphql"
)

// What a person calls a kind and a state, which the search looks through too.
var (
	kindWords = map[string]string{
		"trino": "Trino", "s3": "S3", "mcp": "MCP server", "api": "API", kindGraphQL: "GraphQL", kindDatabase: "Application database",
	}
	stateWords = map[string]string{
		connhealth.StateWaiting: "Waiting for a value", connhealth.StateDown: "Does not answer",
		connhealth.StateRefused: "Refused the key or password", connhealth.StateSignIn: "Sign in again",
		connhealth.StateNotRenewed: "Sign-in was not renewed", connhealth.StateNoSchema: "No schema",
		connhealth.StateTrouble: "Needs attention", connhealth.StateNoDescription: "No API description", connhealth.StateSignInUnknown: "Sign-in not known",
		connhealth.StateUnknown: "Not known", connhealth.StateWorks: "Works",
	}
)

func (i Item) text() []string {
	text := []string{i.Name, i.Connection, i.Description, i.Address, i.Kind, kindWords[i.Kind]}
	for _, p := range i.Problems {
		text = append(text, p.Reason, stateWords[p.State])
	}
	for _, p := range i.Projects {
		text = append(text, p.Name)
	}
	return append(text, i.WaitingFor...)
}

func (i Item) states() []string {
	out := make([]string, len(i.Problems))
	for n, p := range i.Problems {
		out[n] = p.State
	}
	return out
}

func (i Item) attention() []string {
	if i.NeedsAttention {
		return []string{"yes"}
	}
	return nil
}

// facts is what the database says of the connections of one answer.
type facts struct {
	records      map[connhealth.ID]connhealth.Record
	signIns      map[connhealth.ID]connhealth.SignIn
	signInsKnown bool
	schemas      map[string]connhealth.Schema
	databases    map[string]connhealth.Database
	rows         map[string]linkfilter.Row
	versions     map[string]string
	now          time.Time
}

// read reads everything beside each other. Sign-ins that cannot be read leave
// the rest of the answer standing, which then says so.
func (h *handler) read(ctx context.Context, conns []connserved.Connection) (facts, error) {
	in := facts{now: time.Now(), signInsKnown: true}
	if h.cfg.DB == nil {
		return in, nil
	}
	store := connhealth.Store{DB: h.cfg.DB}
	signs, ids := h.signsIn(conns), make([]string, 0, len(conns))
	for _, c := range conns {
		ids = append(ids, project.ConnectionID(c.Kind, c.Name), c.Name)
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { in.records, err = store.All(gctx); return err })
	g.Go(func() (err error) { in.schemas, err = store.Schemas(gctx); return err })
	g.Go(func() (err error) { in.databases, err = h.databases(gctx, conns); return err })
	g.Go(func() (err error) {
		in.rows, err = linkfilter.Rows(gctx, project.KindConnection, ids)
		if err != nil {
			return fmt.Errorf("reading the projects of connections: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		latest, err := configlog.Versions(gctx, h.cfg.DB, configlog.KindConnection, "")
		in.versions = make(map[string]string, len(latest))
		for _, l := range latest {
			in.versions[l.Key] = l.Version
		}
		if err != nil {
			return fmt.Errorf("reading the versions of connections: %w", err)
		}
		return nil
	})
	g.Go(func() error {
		found, err := store.SignIns(gctx, signs, in.now)
		if err != nil {
			slog.WarnContext(ctx, "connections: the sign-ins could not be read", "error", logsan.SanitizeForLog(err.Error()))
			in.signInsKnown, found = false, map[connhealth.ID]connhealth.SignIn{}
			for _, s := range signs {
				found[s.ID] = connhealth.SignIn{State: connhealth.SignInUnknown}
			}
		}
		in.signIns = found
		return nil
	})
	if err := g.Wait(); err != nil {
		return in, fmt.Errorf("listing connections: %w", err)
	}
	return in, nil
}

// databases is how the application databases among conns stand.
func (h *handler) databases(ctx context.Context, conns []connserved.Connection) (map[string]connhealth.Database, error) {
	if h.cfg.Databases == nil || !slices.ContainsFunc(conns, func(c connserved.Connection) bool { return c.Kind == kindDatabase }) {
		return map[string]connhealth.Database{}, nil
	}
	return h.cfg.Databases(ctx)
}

func (h *handler) signsIn(conns []connserved.Connection) []connhealth.SignsIn {
	out := []connhealth.SignsIn{}
	for _, c := range conns {
		if longest, yes := h.cfg.SignsIn(c); yes {
			out = append(out, connhealth.SignsIn{Kind: c.Kind, Name: c.Name, Longest: longest})
		}
	}
	return out
}

func (h *handler) item(c connserved.Connection, in facts) Item {
	id := connhealth.ID{Kind: c.Kind, Name: c.Name}
	rec := in.records[id]
	item := Item{
		ID: id.String(), Kind: c.Kind, Name: c.Name, Description: c.Description, Default: c.Default, Address: Address(c.Kind, c.Config),
		LastTest: rec.Test, WaitingFor: c.WaitingFor, Tools: len(c.Tools),
		SetIn: SetInPortal, AddedBy: c.CreatedBy, UpdatedAt: c.UpdatedAt, CanChange: h.cfg.Changes,
		Projects: []project.Ref{}, Attributes: []linkfilter.RowAttribute{},
		Version: cmp.Or(in.versions[id.String()], configlog.NeverChanged), config: c.Config,
	}
	if c.Connection != c.Name {
		item.Connection = c.Connection
	}
	if !rec.AnsweredAt.IsZero() {
		item.LastAnswerAt = &rec.AnsweredAt
	}
	switch {
	case c.FileDeclared:
		item.SetIn, item.AddedBy, item.CanChange = SetInFile, "", false
	case c.UpdatedAt == nil || c.CreatedBy == connserved.BySystem:
		item.SetIn, item.AddedBy, item.CanChange = SetBySystem, "", false
	}
	if s, ok := in.signIns[id]; ok {
		item.SignIn = &s
	}
	item.link(in.rows)
	item.judge(c, rec, in)
	return item
}

// link adds the projects and attributes of the connection, which a project
// may name by its kind and name or by its name alone (#2999).
func (i *Item) link(rows map[string]linkfilter.Row) {
	for _, id := range []string{i.ID, i.Name} {
		for _, p := range rows[id].Projects {
			if !slices.ContainsFunc(i.Projects, func(q project.Ref) bool { return q.ID == p.ID }) {
				i.Projects = append(i.Projects, p)
			}
		}
		if len(i.Attributes) == 0 {
			i.Attributes = append(i.Attributes, rows[id].Attributes...)
		}
	}
}

func (i *Item) judge(c connserved.Connection, rec connhealth.Record, in facts) {
	f := connhealth.Facts{WaitingFor: c.WaitingFor, Record: rec, SignIn: i.SignIn}
	if !c.FileDeclared {
		f.SavedAt = timeOf(c.UpdatedAt) // a declared one's record is written anew at a start, its settings are not
	}
	switch c.Kind {
	case "api":
		// The platform brings the descriptions of the connections it makes
		// itself, whose settings are not in Config.
		id, _ := c.Config["catalog_id"].(string)
		f.NoDescription = strings.TrimSpace(id) == "" && c.Config["handler"] == nil && c.CreatedBy != connserved.BySystem
	case kindDatabase:
		// What was found before its settings were saved may be another database.
		if d, ok := in.databases[c.Name]; ok && !d.CheckedAt.Before(f.SavedAt) {
			i.Database, f.Database = &d, &d
		}
	case kindGraphQL:
		if in.schemas != nil {
			schema := in.schemas[c.Name]
			f.NoSchema, f.SchemaError = !schema.Held, schema.Error
		}
	}
	i.Problems = connhealth.Judge(f, in.now)
	i.State = i.Problems[0].State
	i.NeedsAttention = connhealth.NeedsAttention(i.State)
}
