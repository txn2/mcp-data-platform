// Package automationwire assembles the portal's Automations (#3399 to #3423)
// over the platform: the lists, what a person does with an automation, and who
// can be given access to one.
package automationwire

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/automation/adminlist"
	"github.com/txn2/mcp-data-platform/internal/automation/autoact"
	"github.com/txn2/mcp-data-platform/internal/automation/autocreate"
	"github.com/txn2/mcp-data-platform/internal/automation/autolist"
	"github.com/txn2/mcp-data-platform/internal/automation/autopage"
	"github.com/txn2/mcp-data-platform/internal/automation/calltry"
	"github.com/txn2/mcp-data-platform/internal/automation/codetests"
	"github.com/txn2/mcp-data-platform/internal/automation/codeversions"
	"github.com/txn2/mcp-data-platform/internal/automation/runagain"
	"github.com/txn2/mcp-data-platform/internal/automation/runlist"
	"github.com/txn2/mcp-data-platform/internal/automation/runnumbers"
	"github.com/txn2/mcp-data-platform/internal/automation/schedlist"
	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/apiknowledgewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/formwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/savegatewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/eventsources"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/formtry"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Portal serves the portal's script routes over deps, with what the pages of
// Automations add to them, and answers the handler the other routes of a script
// ask who the caller is and what is theirs.
func Portal(mux *http.ServeMux, wrap func(http.Handler) http.Handler, p *platform.Platform, deps scripthttp.Deps) *scripthttp.Handler {
	keys := fileKeys(p)
	onlyKeysThatExist(p, keys)
	deps.GrantPrincipals = scriptgrant.Directory{DB: p.DB(), Personas: personas(p), FileKeys: keys}.All
	scripts := scripthttp.New(deps)
	scripts.RegisterPortal(mux, wrap)

	who := caller{deps.PortalUser}
	autolist.Mount(mux, wrap, autolist.Deps{DB: p.DB(), Caller: who.list, Problems: problemReader(p).Read})
	autocreate.Mount(mux, wrap, autocreate.Deps{
		Names: autocreate.Names{DB: p.DB()}, Scripts: deps.Scripts, Gate: gateOf(deps), Caller: who.creator, ValidAddress: epbinding.ValidName,
	})
	runlist.Mount(mux, wrap, runlist.Deps{DB: p.DB(), Caller: who.runs, Keep: p.Config().Scripts.RunRetention()})
	schedlist.Mount(mux, wrap, schedlist.Deps{DB: p.DB(), Caller: who.schedules, Problems: problemReader(p).Read, Now: time.Now})
	autopage.Mount(mux, wrap, autopage.Deps{DB: p.DB(), Caller: who.list, Reach: reach(p)})
	codeversions.Mount(mux, wrap, codeversions.Deps{
		DB: p.DB(), Caller: who.versions, Environments: appstore.New(p.DB()), Vendors: apiknowledgewire.For(p, nil).CodeLibraries(),
		Save: func(w http.ResponseWriter, r *http.Request, s codeversions.Save) {
			scripts.SaveCode(w, r, scripthttp.Code{Source: s.Source, Params: s.Params, ChangeSummary: s.Summary, Agreed: s.Agreed})
		},
	})
	runagain.Mount(mux, wrap, runagain.Deps{
		DB: p.DB(), Run: func(w http.ResponseWriter, r *http.Request) (*script.Run, bool) {
			u := deps.PortalUser(r)
			if u == nil {
				httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
				return nil, false
			}
			return scripts.ReadableRun(w, r, u)
		},
		Current: current(deps), Start: scripts.RunAgain, Who: who.address, Keep: p.Config().Scripts.RunRetention(),
	})
	codetests.Mount(mux, wrap, codetests.Deps{
		Scripts: deps.Scripts, Versions: deps.Versions, Gate: gateOf(deps), Owned: scripts.OwnedByCaller,
		SignedIn: func(r *http.Request) bool { return deps.PortalUser(r) != nil },
		Saver:    func(r *http.Request) scriptsave.Caller { return deps.PortalUser(r).Saver() },
	})
	eventsources.Mount(mux, wrap, eventsources.Deps{
		DB: p.DB(), Events: formwire.Submissions(p), Owned: scripts.OwnedByCaller,
		Caller: func(r *http.Request) (string, bool) { u := deps.PortalUser(r); return u.Email, u.IsAdmin },
	})
	if e := p.Endpoints(); e != nil {
		try := formtry.Deps{
			Scripts: deps.Scripts, Runner: e.Runner, Drafts: deps.Drafts, Destinations: deps.Destinations, Owned: scripts.OwnedByCaller,
			Identity: func(r *http.Request) scriptdraft.Identity {
				u := deps.PortalUser(r)
				return scriptdraft.Identity{UserID: u.UserID, Email: u.Email, Roles: u.Roles, AuthType: u.AuthType, Resources: u.Saver().Resources}
			},
		}
		if reader := formwire.Submissions(p); reader.Available() {
			try.Latest = reader.Latest
		}
		formtry.Mount(mux, wrap, try)
	}
	autoact.Mount(mux, wrap, autoact.Deps{Edit: scripts.EditOwned, Routes: mux})
	return scripts
}

// Admin serves what Automations shows administrators, under prefix.
func Admin(mux *http.ServeMux, prefix string, wrap func(http.Handler) http.Handler, p *platform.Platform) {
	runnumbers.Mount(mux, prefix, wrap, p.DB())
	adminlist.Mount(mux, prefix, wrap, adminlist.Deps{
		DB: p.DB(), Now: time.Now, Problems: problemReader(p).Read, BaseURL: p.Config().Portal.PublicBaseURL,
	})
	calltry.Mount(mux, prefix, wrap, tries(p))
}

// tries is what a handler is tried with before it is saved.
func tries(p *platform.Platform) calltry.Deps {
	conns, name := reach(p), func(s string) string { return s }
	if handlers := savegatewire.Handlers(p); handlers != nil {
		name = handlers.CallName
	}
	d := calltry.Deps{
		DB: p.DB(), Scripts: scriptstore.New(p.DB()), Record: adminchange.Trail{Audit: p.Audit().Logger()}.Record,
		Connections: func(ctx context.Context) []string {
			reached := conns(ctx, nil)
			out := make([]string, 0, len(reached))
			for _, c := range reached {
				out = append(out, name(c.Name))
			}
			return out
		},
		Admin: func(r *http.Request) (string, []string) {
			if u := admin.GetUser(r.Context()); u != nil {
				return cmp.Or(u.Email, u.UserID), u.Roles
			}
			return "", nil
		},
	}
	if e := p.Endpoints(); e != nil && e.CallHandlers != nil {
		d.Evaluator = e.CallHandlers.Evaluator
		d.Approved = func(ctx context.Context, id string) (int, bool) {
			as, ok := e.Approvals.HandlerRunAs(ctx, id)
			return as.Version, ok
		}
	}
	return d
}

func gateOf(deps scripthttp.Deps) *scriptsave.Gate {
	if deps.Gate == nil {
		return &scriptsave.Gate{Destinations: deps.Destinations}
	}
	return deps.Gate
}

// current is the version a run started now would run, and why none can be.
func current(deps scripthttp.Deps) func(context.Context, string) (*script.Version, string, error) {
	return func(ctx context.Context, id string) (*script.Version, string, error) {
		sc, err := deps.Scripts.GetByID(ctx, id)
		if err != nil {
			return nil, "", fmt.Errorf("reading the automation: %w", err)
		}
		if sc == nil {
			return nil, "This automation was deleted.", nil
		}
		if refusal := reasonOf(script.RefuseRun(sc)); refusal != "" {
			return nil, refusal, nil
		}
		number, err := deps.Handlers.RunVersion(ctx, sc)
		if errors.Is(err, appenv.ErrRead) {
			return nil, "", fmt.Errorf("reading the version that runs: %w", err)
		}
		if refusal := reasonOf(err); refusal != "" {
			return nil, refusal, nil
		}
		v, err := versionOf(ctx, deps.Versions, sc.ID, number)
		return v, "", err
	}
}

// reasonOf is a refusal to run as the page says it, "" for none.
func reasonOf(refusal error) string {
	if refusal == nil {
		return ""
	}
	return refusal.Error()
}

// versionOf reads a version that has to be there.
func versionOf(ctx context.Context, versions script.VersionStore, id string, number int) (*script.Version, error) {
	v, err := versions.GetVersion(ctx, id, number)
	if err == nil && v == nil {
		err = script.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading the version that runs: %w", err)
	}
	return v, nil
}

// caller is the signed-in person as each part of the pages reads them.
type caller struct {
	user func(*http.Request) *scripthttp.PortalIdentity
}

func (c caller) address(r *http.Request) string {
	if u := c.user(r); u != nil {
		return u.Owner()
	}
	return ""
}

func (c caller) list(r *http.Request) *autolist.Caller {
	u := c.user(r)
	if u == nil {
		return nil
	}
	return &autolist.Caller{Email: u.Owner(), Admin: u.IsAdmin}
}

func (c caller) runs(r *http.Request) *runlist.Caller {
	u := c.user(r)
	if u == nil {
		return nil
	}
	return &runlist.Caller{Email: u.Owner(), Admin: u.IsAdmin}
}

func (c caller) versions(r *http.Request) *codeversions.Caller {
	u := c.user(r)
	if u == nil {
		return nil
	}
	return &codeversions.Caller{Email: u.Owner(), Admin: u.IsAdmin}
}

func (c caller) schedules(r *http.Request) *schedlist.Caller {
	u := c.user(r)
	if u == nil {
		return nil
	}
	return &schedlist.Caller{Email: u.Owner(), Admin: u.IsAdmin}
}

func (c caller) creator(r *http.Request) *autocreate.Caller {
	u := c.user(r)
	if u == nil {
		return nil
	}
	return &autocreate.Caller{Caller: u.Saver(), Subject: u.UserID}
}

// problemReader says why handlers cannot start their automation.
func problemReader(p *platform.Platform) startable.Reader {
	return startable.Reader{DB: p.DB(), Now: time.Now, Connection: func(name string) bool {
		return serves(p.ToolkitRegistry(), name)
	}}
}

// Problems is why the automations named, or all for nil, cannot run now.
func Problems(p *platform.Platform) func(context.Context, []string) ([]startable.Problem, error) {
	return problemReader(p).Read
}

// reach is the connections somebody with the roles can use, and all of them
// for nil roles.
func reach(p *platform.Platform) func(context.Context, []string) []connreach.Connection {
	lister := connreach.New(connreach.Deps{Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(), Stored: platform.StoredConnections(p)})
	return func(ctx context.Context, roles []string) []connreach.Connection {
		if roles == nil {
			return lister.ForPersona(ctx, "", true)
		}
		return lister.ForRoles(ctx, roles, p.Config().Admin.Persona)
	}
}

// serves reports whether one of the toolkits serves a connection of the name.
func serves(kits interface{ All() []registry.Toolkit }, name string) bool {
	for _, tk := range kits.All() {
		if tk.Name() == name || tk.Connection() == name {
			return true
		}
		lister, ok := tk.(toolkit.ConnectionLister)
		if !ok {
			continue
		}
		for _, c := range lister.ListConnections() {
			if c.Name == name {
				return true
			}
		}
	}
	return false
}

// personas is every persona with its number of people.
func personas(p *platform.Platform) func(context.Context) []scriptgrant.Persona {
	return func(ctx context.Context) []scriptgrant.Persona {
		reg := p.PersonaRegistry()
		if reg == nil {
			return nil
		}
		people := reg.MemberCounts(ctx, p.UserStore())
		all := reg.All()
		out := make([]scriptgrant.Persona, 0, len(all))
		for _, one := range all {
			out = append(out, scriptgrant.Persona{Name: one.Name, DisplayName: one.DisplayName, People: people[one.Name]})
		}
		return out
	}
}

// fileKeys is the names of the API keys in the configuration file.
func fileKeys(p *platform.Platform) []string {
	keys := p.Config().Auth.APIKeys.Keys
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.Name)
	}
	return names
}

// onlyKeysThatExist has an endpoint's new callers name only keys that exist.
func onlyKeysThatExist(p *platform.Platform, inFile []string) {
	if e := p.Endpoints(); e != nil && e.Commands != nil {
		grants := scriptgrant.NewPostgres(p.DB())
		e.Commands.KeyExists = func(ctx context.Context, name string) (bool, error) { return grants.KeyExists(ctx, name, inFile) }
	}
}

// EndGoneKeys ends the access of keys taken out of the configuration file
// (#3421), until ctx ends.
func EndGoneKeys(ctx context.Context, p *platform.Platform) {
	if p == nil || p.DB() == nil {
		return
	}
	grants, inFile := scriptgrant.NewPostgres(p.DB()), fileKeys(p)
	bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameKeysOfFile, Every: scriptgrant.GoneAfter / 6, Immediate: true, Body: func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		n, err := grants.EndGoneKeys(ctx, inFile)
		if err != nil {
			slog.WarnContext(ctx, "automations: ending the access of API keys that are gone failed", "error", logsan.SanitizeForLog(err.Error()))
			return fmt.Errorf("keys of the configuration file: %w", err)
		}
		if n > 0 {
			slog.InfoContext(ctx, "automations: ended the access of API keys that are gone", "keys", n)
		}
		return nil
	}})
}
