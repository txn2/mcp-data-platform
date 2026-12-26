// Package accesswire mounts the administrators' pages about who can do what
// (#3479 to #3489): personas, users, API keys, OAuth clients and secrets.
package accesswire

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/keysapi"
	"github.com/txn2/mcp-data-platform/internal/admin/oauthclientapi"
	"github.com/txn2/mcp-data-platform/internal/admin/personaapi"
	"github.com/txn2/mcp-data-platform/internal/admin/personasave"
	"github.com/txn2/mcp-data-platform/internal/admin/usersapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/apikeyissue"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/personaaccesswire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/secretwire"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/oauthclient"
	"github.com/txn2/mcp-data-platform/internal/platform/apikeystore"
	"github.com/txn2/mcp-data-platform/internal/platform/configwarn"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Mount mounts the pages behind authenticate, the admin API's authentication; author
// resolves who asks, and steps keeps what a change replaced.
func Mount(mux *http.ServeMux, p *platform.Platform, authenticate func(*platform.Platform) func(http.Handler) http.Handler,
	author func(*http.Request) string, steps *undo.Steps,
) {
	if p == nil || !p.Config().Admin.IsEnabled() || p.PersonaRegistry() == nil || p.ToolkitRegistry() == nil {
		return
	}
	trail := adminchange.Trail{Audit: p.Audit().Logger(), Steps: steps, DB: p.DB()}
	wrap := authenticate(p)
	mountKeys(mux, wrap, p, author, trail)
	mountPersonas(mux, wrap, p, author, trail)
	mountUsers(mux, wrap, p, author, trail)
	mountOAuthClients(mux, wrap, p, author, trail)
	secretwire.Mount(mux, wrap, p, author, trail)
}

// mountOAuthClients mounts the programs that sign people in through the OAuth
// server (#2958, #3487).
func mountOAuthClients(mux *http.ServeMux, wrap func(http.Handler) http.Handler, p *platform.Platform,
	author func(*http.Request) string, trail adminchange.Trail,
) {
	db := p.DB()
	if db == nil {
		return
	}
	configured := make([]string, 0, len(p.Config().OAuth.Clients))
	for _, c := range p.Config().OAuth.Clients {
		configured = append(configured, c.ID)
	}
	oauthclientapi.Register(mux, wrap, oauthclientapi.Config{
		Clients: oauthclient.New(db, configured), Enabled: p.OAuthServer() != nil, People: peoplewire.Service(p), Author: author, Trail: trail,
	})
}

func mountUsers(mux *http.ServeMux, wrap func(http.Handler) http.Handler, p *platform.Platform,
	author func(*http.Request) string, trail adminchange.Trail,
) {
	db := p.DB()
	if db == nil {
		return
	}
	titles, grants := &toollist.Names{Server: p.MCPServer()}, scriptgrant.NewPostgres(db)
	usersapi.Register(mux, wrap, usersapi.Config{
		People: peoplewire.Service(p), DB: db, AdminPersona: p.Config().Admin.Persona, Inventory: personaaccesswire.Served(p),
		Titles: func(ctx context.Context) map[string]string { return titles.Titles(ctx) }, Keys: listKeys(p),
		RoleAutomations: grants.RoleScriptNames, AutomationsByRole: grants.CountByRole, Author: author, Trail: trail,
	})
}

// listKeys lists the API keys, none when the platform has no way to use them.
func listKeys(p *platform.Platform) func() []auth.APIKeySummary {
	if manager := p.APIKeyAuthenticator(); manager != nil {
		return manager.ListKeys
	}
	return func() []auth.APIKeySummary { return nil }
}

func mountPersonas(mux *http.ServeMux, wrap func(http.Handler) http.Handler, p *platform.Platform,
	author func(*http.Request) string, trail adminchange.Trail,
) {
	cfg := personaapi.Config{
		People: peoplewire.Service(p), Personas: p.PersonaRegistry(), AdminPersona: p.Config().Admin.Persona,
		RoleMapping: p.Config().Personas.RoleMapping.OIDCToPersona, Report: personaaccesswire.Service(p), Inventory: personaaccesswire.Served(p),
		Keys: listKeys(p), Description: p.Config().ServerDescription, Instructions: p.Config().ServerAgentInstructions,
		Author: author, Trail: trail,
	}
	if db := p.DB(); db != nil && cfg.People != nil {
		cfg.Versions = func(ctx context.Context, name string) ([]configlog.Latest, error) {
			return configlog.Versions(ctx, db, configlog.KindPersona, name)
		}
		cfg.Saver = saver(p, cfg.People)
		cfg.Saver.Versions = cfg.Versions
		cfg.AutomationsByRole = scriptgrant.NewPostgres(db).CountByRole
	}
	personaapi.Register(mux, wrap, cfg)
}

// saver stores personas the way every other route that saves one does.
func saver(p *platform.Platform, svc *people.Service) *personasave.Saver {
	defs, file := p.Config().Personas.Definitions, p.FilePersonaNames()
	return &personasave.Saver{
		Registry: p.PersonaRegistry(), Store: p.PersonaStore(), AdminPersona: p.Config().Admin.Persona, Keep: svc.KeepAnAdmin,
		Announce: p.PublishPersonaReload,
		File: func(name string) *persona.Persona {
			def, ok := defs[name]
			if !ok || !file[name] {
				return nil
			}
			return def.ToPersona(name, platform.SourceFile)
		},
		Serves: func(per *persona.Persona) {
			tools := p.ToolkitRegistry().AllTools()
			configwarn.CheckPersona(context.Background(), per, platform.RegisteredToolNames(tools, p.PlatformTools()), tools)
			if calls := p.Audit().Calls(); calls != nil && per.ServiceAccount {
				calls.RequestSweep() // a program's calls are not cataloged (#1980)
			}
		},
	}
}

// mountKeys mounts Admin > API keys (#3486). Without a database it lists the
// keys of the configuration file.
func mountKeys(mux *http.ServeMux, wrap func(http.Handler) http.Handler, p *platform.Platform,
	author func(*http.Request) string, trail adminchange.Trail,
) {
	manager := p.APIKeyAuthenticator()
	if manager == nil {
		return
	}
	cfg := keysapi.Config{
		Held: manager.ListKeys, People: peoplewire.Service(p), Personas: p.PersonaRegistry(),
		RoleMapping: p.Config().Personas.RoleMapping.OIDCToPersona, AdminPersona: p.Config().Admin.Persona,
		Inventory: personaaccesswire.Served(p), Author: author, Trail: trail,
	}
	if db := p.DB(); db != nil {
		store := apikeystore.NewPostgres(db)
		cfg.Store, cfg.Calls = store, store.CallsThisWeek
		cfg.Issuer = &apikeyissue.Issuer{Manager: manager, Store: store, Principals: manager.Principals(), Announce: p.PublishAPIKeyReload}
		cfg.Changed = func(ctx context.Context) {
			if err := manager.SyncHashedKeys(ctx); err != nil {
				slog.WarnContext(ctx, "reading the api keys again failed", "error", logsan.SanitizeForLog(err.Error()))
			}
			p.PublishAPIKeyReload()
		}
	}
	keysapi.Register(mux, wrap, cfg)
}
