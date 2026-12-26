// Package promptwire puts the pages of prompts together from the platform
// (#3426 to #3429, #3451).
package promptwire

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/prompts/promptapi"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptedit"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Deps are what the server's own sign-in decides.
type Deps struct {
	Wrap, AdminWrap func(http.Handler) http.Handler
	// Claims are the caller's on the portal's routes, and AdminClaims on the
	// administration's.
	Claims, AdminClaims func(r *http.Request) *resource.Claims
	Personas            portal.PersonaResolver
	IsAdmin             func(roles []string) bool
	Steps               *undo.Steps
}

// Mount serves the pages, and returns them for what else counts the prompts a
// person sees. It returns nil without a database.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) *promptapi.API {
	store, ok := p.PromptStore().(promptedit.Store)
	if p.DB() == nil || !ok {
		return nil
	}
	edits := &promptedit.Service{
		DB: p.DB(), Store: store,
		Collections: prompt.AsCollectionStore(store), Attachments: prompt.AsAttachmentStore(store),
		Files: p.ResourceStore(), Shares: p.PortalShareStore(), Registrar: p,
		PersonaExists: func(name string) bool { return known(p.PersonaRegistry(), name) != nil },
		IsAdmin: func(ctx context.Context) bool {
			user := portal.GetUser(ctx)
			return user != nil && d.IsAdmin(user.Roles)
		},
	}
	if edits.Files == nil {
		edits.Attachments = nil // files are off, so no prompt has any
	}
	edits.Register(d.Steps)
	api := &promptapi.API{
		Lists: &promptlist.Store{DB: p.DB(), Runs: p.Audit().Store() != nil}, Edits: edits, Routes: mux,
		Caller: caller(d), Admin: adminCaller(d),
		PersonaName: func(name string) string {
			if def := known(p.PersonaRegistry(), name); def != nil {
				return def.DisplayName
			}
			return ""
		},
	}
	api.Mount(mux, d.Wrap, d.AdminWrap)
	return api
}

func known(reg *persona.Registry, name string) *persona.Persona {
	if reg == nil {
		return nil
	}
	def, ok := reg.Get(name)
	if !ok {
		return nil
	}
	return def
}

func caller(d Deps) func(r *http.Request) (promptedit.Actor, bool) {
	return func(r *http.Request) (promptedit.Actor, bool) {
		user := portal.GetUser(r.Context())
		if user == nil {
			return promptedit.Actor{}, false
		}
		out := promptedit.Actor{UserID: user.UserID, Email: user.Email, Admin: d.IsAdmin(user.Roles)}
		if d.Personas != nil {
			if info := d.Personas(user.Roles); info != nil {
				out.Persona = info.Name
			}
		}
		if claims := d.Claims(r); claims != nil {
			out.Claims = *claims
		}
		return out, true
	}
}

func adminCaller(d Deps) func(r *http.Request) (promptedit.Actor, bool) {
	return func(r *http.Request) (promptedit.Actor, bool) {
		claims := d.AdminClaims(r)
		if claims == nil {
			return promptedit.Actor{}, false
		}
		return promptedit.Actor{UserID: claims.Sub, Email: claims.Email, Admin: true, Claims: *claims}, true
	}
}
