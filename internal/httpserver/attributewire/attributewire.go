// Package attributewire assembles attributes (#3156, #3157) from the platform:
// the store, each kind's own rule for who reads and who manages an item, the
// audit record of a change, the filter every list tool takes, the attributes
// every item's tool reads and sets, and the portal and admin routes.
package attributewire

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrtool"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/attributehttp"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/project/projectevent"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// Rule is a kind's own rule: what who may do with each of the named items.
type Rule func(ctx context.Context, who project.Actor, ids []string) (map[string]attribute.Level, error)

// Rules is each kind's rule, and the projects, which some groups appear on all
// of. A kind with no rule carries attributes nobody reads.
type Rules struct {
	ByKind   map[string]Rule
	Projects func(ctx context.Context) ([]string, error)
}

// Levels answers a kind's rule.
func (r Rules) Levels(ctx context.Context, who attribute.Who, kind string, ids []string) (map[string]attribute.Level, error) {
	rule := r.ByKind[kind]
	if rule == nil {
		return map[string]attribute.Level{}, nil
	}
	return rule(ctx, project.Actor(who), ids)
}

// Every is every item of kind.
func (r Rules) Every(ctx context.Context, kind string) ([]string, error) {
	if kind != attribute.KindProject || r.Projects == nil {
		return nil, nil
	}
	return r.Projects(ctx)
}

// Deps is what attributes are assembled from.
type Deps struct {
	DB                *sql.DB
	Rules             Rules
	Secrets           secretscan.Detector
	ConnectionVisible func(ctx context.Context, who project.Actor, name string) bool
	// Person reports whether an address is someone in People.
	Person func(ctx context.Context, email string) (bool, error)
	// Left reports whether an address is a person whose access was taken away.
	Left func(email string) bool
	// Record keeps a change made in the portal in the audit log; the detail
	// names groups and attributes, never a value.
	Record func(ctx context.Context, who project.Actor, action string, detail map[string]any)
}

// assemble is the attributes service over d.
func assemble(d Deps) *attribute.Service {
	return &attribute.Service{
		Repo: attrstore.New(d.DB), Access: d.Rules, Secrets: d.Secrets, Person: d.Person, Left: d.Left,
		ConnectionVisible: func(ctx context.Context, who attribute.Who, name string) bool {
			return d.ConnectionVisible != nil && d.ConnectionVisible(ctx, project.Actor(who), name)
		},
		Record: func(ctx context.Context, who attribute.Who, action string, detail map[string]any) {
			if d.Record != nil {
				d.Record(ctx, project.Actor(who), action, detail)
			}
		},
		History: historyOf,
	}
}

// historyOf is what a change writes with it, in the timeline and, for an epic or
// a work item, in the item itself; nil for an item of any other kind.
func historyOf(who attribute.Who, c attribute.Changed) func(ctx context.Context, tx *sql.Tx) error {
	switch c.Kind {
	case attribute.KindProject:
		return projectHistory(who, c)
	case attribute.KindEpic, attribute.KindWorkItem:
		return workattr.History(who, c)
	}
	return nil
}

// projectHistory is the entries a change to a project's attributes writes in
// its timeline, in the change's own transaction (#3159): one for each group and
// each attribute, by id; projectevent keeps a value only where a log is compared
// with it. An attribute only the managers
// read marks its entry as theirs. A group turned on or off for the project's
// epics or work items names their kind.
func projectHistory(who attribute.Who, c attribute.Changed) func(ctx context.Context, tx *sql.Tx) error {
	events := []projectevent.Event{}
	add := func(action, subject string, n *attribute.Named) {
		if n != nil {
			events = append(events, projectevent.Event{
				Project: c.ItemID, Action: action, Actor: who.Email, SubjectKind: subject, SubjectID: n.ID, To: c.For, ManagersOnly: n.ManagersOnly,
				Before: n.Before, After: n.After,
			})
		}
	}
	add(projectevent.GroupAdded, projectevent.SubjectGroup, c.GroupAdded)
	add(projectevent.GroupRemoved, projectevent.SubjectGroup, c.GroupRemoved)
	for i := range c.Attributes {
		add(projectevent.AttributeSet, projectevent.SubjectAttribute, &c.Attributes[i])
	}
	return func(ctx context.Context, tx *sql.Tx) error { return projectevent.Write(ctx, tx, events...) }
}

// Routes is what the routes are mounted with.
type Routes struct {
	Wrap      func(http.Handler) http.Handler
	AdminWrap func(http.Handler) http.Handler
	// Actor is the caller on a context, a tool call's or a portal request's.
	Actor  func(ctx context.Context) (project.Actor, bool)
	Author func(*http.Request) string
	// Search is the platform's search, nil for a deployment with none, and
	// PortalBase the address an agent's result opens an item under.
	Search     *knowledge.Router
	PortalBase string
}

// Mount gives projects their attributes over d and serves them: the routes, the
// filter list tools take, the attributes item tools read and set, and the
// search.
func Mount(mux *http.ServeMux, projects *project.Service, d Deps, r Routes) *work.Finder {
	projects.Attributes = assemble(d)
	finder := &work.Finder{Projects: projects, Attributes: projects.Attributes, DB: d.DB}
	(&attributehttp.API{
		Attributes: projects.Attributes, Work: finder, Author: r.Author,
		Actor: func(req *http.Request) (project.Actor, bool) { return r.Actor(req.Context()) },
	}).Register(mux, r.Wrap, r.AdminWrap)
	linkfilter.InstallAttributes(func(ctx context.Context, kind string, filter json.RawMessage) ([]string, error) {
		who := caller(ctx, r.Actor)
		ids, err := finder.IDs(ctx, who, kind, filter)
		return ids, worded(err)
	})
	attrtool.Install(source{service: projects.Attributes, actor: r.Actor})
	r.Search.SetAttributes(NewSearch(finder, r.Actor, r.PortalBase))
	return finder
}

// caller is the tool caller on ctx, an agent's call.
func caller(ctx context.Context, actor func(context.Context) (project.Actor, bool)) project.Actor {
	who, ok := actor(ctx)
	if !ok {
		// No identity reads as someone who sees nothing.
		return project.Actor{External: true, Agent: true}
	}
	who.Agent = true
	return who
}

// source is attrtool's reads and writes for the caller on a context.
type source struct {
	service *attribute.Service
	actor   func(ctx context.Context) (project.Actor, bool)
}

// Of is an item's attribute groups as the caller sees them.
func (s source) Of(ctx context.Context, kind, id string) ([]attribute.GroupView, error) {
	who := caller(ctx, s.actor)
	card, err := s.service.Of(ctx, attribute.Who(who), kind, id)
	if err != nil {
		return nil, worded(err)
	}
	return card.Groups, nil
}

// Plan checks a change to an item's attributes for the caller.
func (s source) Plan(ctx context.Context, kind, id string, in attribute.Edit) (attrtool.Write, error) {
	who := caller(ctx, s.actor)
	p, err := s.service.Plan(ctx, attribute.Who(who), kind, id, in)
	if err != nil {
		return nil, worded(err)
	}
	return func(ctx context.Context) error { return worded(p.Write(ctx)) }, nil
}

// worded is err as a caller is told it: a refusal as it is, anything else
// without its detail, which is logged.
func worded(err error) error {
	var refused *attribute.RefusedError
	if err == nil || errors.As(err, &refused) || errors.Is(err, attribute.ErrNotAllowed) || errors.Is(err, attribute.ErrNotFound) {
		return err
	}
	slog.Warn("attributes failed", "error", logsan.SanitizeForLog(err.Error()))
	return errFailed
}

var errFailed = errors.New("the attributes could not be read or changed")
