// Package projectsecret works out which stored secrets relate to a project's
// work and why (#3158): the ones a linked application stores, the ones its
// variables and its sign-in name, the ones a connection the work uses sends or
// is allowed, and the ones an administrator linked.
//
// It reads names and metadata, never a value. A secret's name says what it
// opens, so it is shown to administrators and, for an application's own
// secrets, to whoever may change that application. Anyone else on the
// project's team is told how many there are.
// Relating a secret to a project grants nothing on it.
package projectsecret

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
)

// Why a secret relates to a project.
const (
	// WhyStored is a secret a linked application stores for itself.
	WhyStored = "stored"
	// WhyVariable is one a linked application's variable names.
	WhyVariable = "variable"
	// WhySignIn is the client secret of a linked application's sign-in.
	WhySignIn = "sign_in"
	// WhySent is one the configuration of a connection the work uses names.
	WhySent = "sent"
	// WhyAllowed is one allowed on a connection the work uses, which nothing
	// in the connection's configuration names.
	WhyAllowed = "allowed"
	// WhyLinked is one an administrator linked to the project.
	WhyLinked = "linked"
)

// Reason is one reason a secret relates to a project.
type Reason struct {
	Why  string `json:"why" enums:"stored,variable,sign_in,sent,allowed,linked" example:"variable"`
	Text string `json:"text" example:"Named by MAIL_TOKEN in booking/prod"`
	// Application, Variable and Environment are what names or stores it, and
	// Connection what sends it, each "" where the reason has none.
	Application string `json:"application,omitempty" example:"booking"`
	Variable    string `json:"variable,omitempty" example:"MAIL_TOKEN"`
	Environment string `json:"environment,omitempty" example:"prod"`
	Connection  string `json:"connection,omitempty" example:"warehouse"`
	// Project and ProjectName are the sub-project the reason comes from, ""
	// for the project itself.
	Project     string `json:"project,omitempty" example:"prj_7c1f"`
	ProjectName string `json:"project_name,omitempty" example:"Acme booking app"`
}

// Secret is a related secret as a reader who may see its name sees it. It has
// no value to leave out: nothing here reads one.
type Secret struct {
	// Name is what a placeholder writes: a stored secret's name, or
	// app/<application>/<name> for an application's own.
	Name string `json:"name" example:"acme-mail-token"`
	Kind string `json:"kind" enums:"value,totp" example:"value"`
	// Application is the application the secret belongs to, "" for one an
	// administrator stored.
	Application string `json:"application,omitempty" example:"booking"`
	// People is how many people have stored their own value of an
	// application's per-person secret. Who they are stays on the application.
	People int `json:"people,omitempty" example:"2"`
	// NotStored marks, for an administrator, a name no stored secret has.
	NotStored bool `json:"not_stored,omitempty"`
	// Linked reports a secret linked to the project itself, which an
	// administrator can unlink.
	Linked      bool   `json:"linked,omitempty"`
	Description string `json:"description,omitempty" example:"Token for the mail service"`
	// AllowConnections and AllowPersonas are where it may be sent and for
	// whom, no persona being any.
	AllowConnections []string   `json:"allow_connections"`
	AllowPersonas    []string   `json:"allow_personas"`
	UpdatedBy        string     `json:"updated_by,omitempty" example:"dana@example.com"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
	// Path is the page the secret is managed on, for a reader who may open it.
	Path    string   `json:"path,omitempty" example:"/portal/admin/secrets/acme-mail-token"`
	Reasons []Reason `json:"reasons"`
}

// View is a project's secrets as one reader sees them.
type View struct {
	// Named is the secrets whose names the reader may see.
	Named []Secret `json:"named"`
	// Hidden is how many more relate to the project, counted and never named.
	Hidden int `json:"hidden" example:"4"`
}

// Named is a stored secret an application's settings name.
type Named struct {
	// Secret is the name as a placeholder looks it up: "totp:<name>" for a
	// one-time code.
	Secret string
	// Variable is the variable naming it, "" for the sign-in's client secret.
	Variable string
	// Environment is the environment it is set for, "" for every one.
	Environment string
}

// Application is what a linked application stores and names.
type Application struct {
	Name string
	// Editable reports whether the reader may change the application, and so
	// sees its secrets by name on its own page.
	Editable bool
	// Connections is where its own secrets may be sent.
	Connections []string
	Stored      []secretstore.AppSecret
	Names       []Named
}

// Connection is a connection and the secrets its configuration names. It
// carries nothing else of the configuration.
type Connection struct {
	Kind, Name string
	// FilledFor is the name a secret's allowed connections list it by.
	FilledFor string
	Names     []string
}

// Source reads what the derivation is worked out from. Nothing it returns
// holds a secret's value.
type Source interface {
	// Applications is the applications of these names, by name; one that is
	// gone is left out.
	Applications(ctx context.Context, actor project.Actor, names []string) (map[string]Application, error)
	// Connections is every connection of the deployment.
	Connections(ctx context.Context) ([]Connection, error)
	// Secrets is every secret an administrator stored, without values.
	Secrets(ctx context.Context) ([]secretstore.Secret, error)
}

// Finder works out projects' secrets.
type Finder struct {
	Projects *project.Service
	Source   Source
}

// errRead is what a caller is told when the work's secrets cannot be read:
// the cause, which may name one, goes to the log alone.
var errRead = errors.New("the project's secrets could not be read")

// Of is project id's secrets as actor sees them, with sub its sub-projects'
// too. A project the actor cannot open is project.ErrNotFound.
func (f *Finder) Of(ctx context.Context, actor project.Actor, id string, sub bool) (*View, error) {
	projects, err := f.Projects.Within(ctx, actor, id, sub)
	if err != nil {
		return nil, err
	}
	facts, err := f.read(ctx, actor, projects)
	if err != nil {
		return nil, err
	}
	return facts.of(projects).view(actor), nil
}

// Counts is how many secrets relate to each active project, with sub its
// sub-projects' too: what the Project filter on Secrets shows. Only an
// administrator is answered.
func (f *Finder) Counts(ctx context.Context, actor project.Actor, sub bool) (map[string]int, error) {
	out := map[string]int{}
	err := f.every(ctx, actor, sub, func(p project.Ref, named []Secret) { out[p.ID] = len(named) })
	return out, err
}

// ProjectsOf is, for each secret named, the active projects it relates to.
// Only an administrator is answered.
func (f *Finder) ProjectsOf(ctx context.Context, actor project.Actor, names []string) (map[string][]project.Ref, error) {
	out := make(map[string][]project.Ref, len(names))
	for _, name := range names {
		out[name] = []project.Ref{}
	}
	err := f.every(ctx, actor, false, func(p project.Ref, named []Secret) {
		for _, s := range named {
			if refs, ok := out[s.Name]; ok {
				out[s.Name] = append(refs, p)
			}
		}
	})
	return out, err
}

// In is a project a secret relates to, and why it does.
type In struct {
	ID      string   `json:"id"`
	Name    string   `json:"name" example:"Spring sale"`
	Reasons []Reason `json:"reasons"`
}

// Everywhere is, for each secret by name, the active projects it relates to,
// one that is only named and stored nowhere among them. Only an administrator
// is answered.
func (f *Finder) Everywhere(ctx context.Context, actor project.Actor) (map[string][]In, error) {
	out := map[string][]In{}
	err := f.every(ctx, actor, false, func(p project.Ref, named []Secret) {
		for _, s := range named {
			out[s.Name] = append(out[s.Name], In{ID: p.ID, Name: p.Name, Reasons: s.Reasons})
		}
	})
	return out, err
}

// installed is the deployment's finder, for the pages of secrets, which are
// mounted apart from the projects.
var installed atomic.Pointer[Finder]

// Install names the finder Installed answers; nil takes it away.
func Install(f *Finder) { installed.Store(f) }

// Installed is the deployment's finder, nil when it has no projects.
func Installed() *Finder { return installed.Load() }

// every tells each active project's secrets to an administrator, in project
// order, reading what they are worked out from once for all of them.
func (f *Finder) every(ctx context.Context, actor project.Actor, sub bool, tell func(project.Ref, []Secret)) error {
	if !actor.Admin {
		return project.ErrNotAllowed
	}
	trees, err := f.Projects.Trees(ctx, actor, sub)
	if err != nil {
		return err
	}
	var all []project.Ref
	seen := map[string]bool{}
	for _, tree := range trees {
		for _, p := range tree {
			if !seen[p.ID] {
				seen[p.ID] = true
				all = append(all, p)
			}
		}
	}
	facts, err := f.read(ctx, actor, all)
	if err != nil {
		return err
	}
	for _, tree := range trees {
		tell(tree[0], facts.of(tree).view(actor).Named)
	}
	return nil
}

// facts is what the secrets of some projects are worked out from.
type facts struct {
	links  map[string][]project.Link
	apps   map[string]Application
	conns  []Connection
	stored map[string]secretstore.Secret
	// uses is the connections each linked work item uses, by the item's kind
	// and id.
	uses map[project.ItemRef][]string
}

// read reads the facts of projects, every source at once.
func (f *Finder) read(ctx context.Context, actor project.Actor, projects []project.Ref) (*facts, error) {
	ctx = project.WithReadMemo(ctx)
	out, work, err := f.links(ctx, projects)
	if err != nil {
		return nil, failed(ctx, err)
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.apps, err = f.Source.Applications(gctx, actor, namesOf(work, project.KindApplication))
		return err
	})
	g.Go(func() (err error) {
		out.conns, err = f.Source.Connections(gctx)
		return err
	})
	g.Go(func() error {
		list, err := f.Source.Secrets(gctx)
		for _, s := range list {
			out.stored[s.Name] = s
		}
		return err
	})
	g.Go(func() (err error) {
		out.uses, err = f.connectionsUsed(gctx, work)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, failed(ctx, err)
	}
	return out, nil
}

// failed logs why the secrets could not be read and answers errRead.
func failed(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "reading a project's secrets failed", "error", logsan.SanitizeForLog(err.Error()))
	return errRead
}

// links is the projects' links, by project, and the linked work, each once.
func (f *Finder) links(ctx context.Context, projects []project.Ref) (*facts, []project.Item, error) {
	out := &facts{links: map[string][]project.Link{}, stored: map[string]secretstore.Secret{}}
	ids := make([]string, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	links, err := f.Projects.Repo.Links(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	var work []project.Item
	seen := map[project.ItemRef]bool{}
	for _, l := range links {
		out.links[l.ProjectID] = append(out.links[l.ProjectID], l)
		ref := project.ItemRef{Kind: l.Kind, ID: l.ItemID}
		if !seen[ref] {
			seen[ref] = true
			work = append(work, project.Item{Kind: l.Kind, ID: l.ItemID})
		}
	}
	return out, work, nil
}

// namesOf is the ids of the items of kind.
func namesOf(work []project.Item, kind string) []string {
	out := []string{}
	for _, w := range work {
		if w.Kind == kind {
			out = append(out, w.ID)
		}
	}
	return out
}

// connectionsUsed is the connections each work item uses (#2996), worked out
// for the platform and not for the reader: a connection the reader does not
// reach still has its secrets counted.
func (f *Finder) connectionsUsed(ctx context.Context, work []project.Item) (map[project.ItemRef][]string, error) {
	out := map[project.ItemRef][]string{}
	if f.Projects.Uses == nil || len(work) == 0 {
		return out, nil
	}
	uses, err := f.Projects.Uses.Uses(ctx, project.Actor{Admin: true}, work)
	if err != nil {
		return nil, err
	}
	for _, u := range uses {
		if u.Kind != project.KindConnection {
			continue
		}
		for _, by := range u.By {
			ref := project.ItemRef{Kind: by.Kind, ID: by.ID}
			out[ref] = append(out[ref], u.ID)
		}
	}
	return out, nil
}
