// Package peoplewire assembles the people admin API (#2269, #2882, #2883)
// from the platform: the resolver the sign-in paths read, the persona
// registry, the audit log, what the deployment serves, and the personas
// settings section.
package peoplewire

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/peopleapi"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgrant"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/platform/storeresync"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// Section is the platform_settings section personas.combine is saved in;
// the people tables' trigger watches it.
const Section = "personas"

// resolverSource is the user directory, which owns the resolver.
type resolverSource interface {
	People() *people.Resolver
}

// Service is the people service over p, or nil without a database.
func Service(p *platform.Platform) *people.Service {
	if p == nil {
		return nil
	}
	src, ok := p.BoundPrincipals().(resolverSource)
	if !ok || p.DB() == nil || src.People() == nil {
		return nil
	}
	store := people.NewStore(p.DB())
	return &people.Service{
		Store: store, Resolver: src.People(),
		Registry: p.PersonaRegistry(), AdminPersona: p.Config().Admin.Persona,
		Stored: storedPersona(p.PersonaStore()), Hold: store.Hold,
		Current: func(ctx context.Context, reg *persona.Registry) {
			storeresync.Personas[personastore.Definition](ctx, p.PersonaStore(), reg, p.Config().Personas.Definitions,
				storeresync.Sources{File: platform.SourceFile, Database: platform.SourceDatabase, Both: platform.SourceBoth})
		},
	}
}

// storedPersona reads a persona from the persona store every replica shares:
// a person may be given a persona another replica created before this one
// reloaded its registry.
func storedPersona(store interface {
	Get(ctx context.Context, name string) (*personastore.Definition, error)
},
) func(context.Context, string) (*persona.Persona, bool) {
	if store == nil {
		return nil
	}
	return func(ctx context.Context, name string) (*persona.Persona, bool) {
		def, err := store.Get(ctx, name)
		if err != nil || def == nil {
			return nil, false
		}
		return def.ToPersona(), true
	}
}

// Mount registers the people routes behind the admin authentication auth
// builds, asked for only once there is a people service; notify, when set, emails a
// person when an address is added to their account.
func Mount(mux *http.ServeMux, p *platform.Platform, auth func() func(http.Handler) http.Handler,
	author func(*http.Request) string, notify *notifydelivery.Handle,
) {
	svc := Service(p)
	if svc == nil {
		return
	}
	// A share to an alias is stored under the person's own address.
	portaldomain.SetRecordAddress(svc.Resolver.RecordOf)
	if !p.Config().Admin.IsEnabled() {
		return
	}
	reach := connreach.New(connreach.Deps{Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(), Stored: platform.StoredConnections(p)})
	peopleapi.Register(mux, auth(), peopleapi.Config{
		Service: svc, Author: author, Audit: p.Audit().Logger(),
		Access: peopleapi.Inventory{
			Tools: func() []string {
				return platform.RegisteredToolNames(p.ToolkitRegistry().AllTools(), p.PlatformTools())
			},
			Connections: func(ctx context.Context) []string {
				conns := reach.ForPersona(ctx, "", true)
				out := make([]string, 0, len(conns))
				for _, c := range conns {
					out = append(out, c.Name)
				}
				return out
			},
		},
		Settings: settings{s: settingsjson.New[value](p.DB(), Section)},
		// The automations granted to a role, named before it is assigned (#2902).
		RoleAutomations: scriptgrant.NewPostgres(p.DB()).RoleScriptNames,
		Notify:          addressAdded(notify),
	})
}

// addressAdded emails the person at primary that by added address to their
// account.
func addressAdded(notify *notifydelivery.Handle) func(r *http.Request, primary, address, by string) {
	enq := notify.Enqueuer()
	if enq == nil {
		return nil
	}
	return func(r *http.Request, primary, address, by string) {
		_, err := enq.Notify(r.Context(), primary, notification.CategoryAccount, notification.Payload{
			Kind: notification.KindAddressAdded, ItemTitle: address, Actor: by,
			Message: time.Now().UTC().Format("Jan 2 at 15:04 UTC"),
		})
		if err != nil {
			slog.WarnContext(r.Context(), "people: telling a person an address was added failed",
				"error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

type value struct {
	Combine string `json:"combine"`
}

type settings struct{ s *settingsjson.Section[value] }

// Get reads the saved personas.combine, who saved it and when.
func (s settings) Get(ctx context.Context) (peopleapi.PersonasSettings, error) {
	got, err := s.s.Get(ctx)
	if err != nil {
		return peopleapi.PersonasSettings{}, err
	}
	return peopleapi.PersonasSettings{Combine: got.Value.Combine, UpdatedBy: got.UpdatedBy, UpdatedAt: &got.UpdatedAt}, nil
}

// Set saves personas.combine as by.
func (s settings) Set(ctx context.Context, mode, by string) error {
	return s.s.Set(ctx, value{Combine: mode}, by)
}

// MountSelf adds the signed-in person's own account routes to the portal.
func MountSelf(deps *portal.Deps, p *platform.Platform) {
	svc := Service(p)
	if svc == nil {
		return
	}
	deps.Mounts = append(deps.Mounts, func(mux *http.ServeMux, _ *access.Checker) {
		peopleapi.RegisterSelf(mux, peopleapi.SelfConfig{Service: svc, Caller: func(r *http.Request) (string, []string) {
			if u := portal.GetUser(r.Context()); u != nil {
				return u.Email, u.Roles
			}
			return "", nil
		}, SignedInWith: signedInWith, Opens: func(per *persona.Persona) persona.PortalAccess {
			if per.Name == p.Config().Admin.Persona {
				return persona.FullPortalAccess()
			}
			tools := platform.RegisteredToolNames(p.ToolkitRegistry().AllTools(), p.PlatformTools())
			return per.PortalPermissions(persona.NewToolFilter(nil).FilterTools(per, tools))
		}})
	})
}

// signedInWith is how a request signed in, in the words of the profile page.
func signedInWith(r *http.Request) string {
	u := portal.GetUser(r.Context())
	switch {
	case u == nil:
		return "unknown"
	case u.FromCookie, u.AuthType == middleware.AuthTypeOIDC, u.AuthType == middleware.AuthTypeOAuth:
		return "account"
	case u.AuthType == middleware.AuthTypeAPIKey:
		return "api_key"
	}
	return "unknown"
}
