package tablewire

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/platform/tablefiles"

	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcesharewire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/tablepage"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regstore"
	"github.com/txn2/mcp-data-platform/internal/portal/resourceshare"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// pages are the pages of tables over the platform's stores (#3430, #3432).
func pages(
	p *platform.Platform, registrar *tableregister.Registrar, subjects map[string]tableregister.Subject, caller func(*portal.User) tableregister.Caller,
) tablepage.Config {
	return tablepage.Config{
		Store:  tableStore(p),
		Picker: tablefiles.Picker{DB: p.DB(), Shared: sharedFiles(p)},
		Tables: registrar, Caller: caller, Visible: tableVisibility(p), Files: subjects, Objects: tableObjectReaders(p),
		Connections: tableConnections(
			connreach.New(connreach.Deps{Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(), Stored: platform.StoredConnections(p)}),
			TrinoExecutor(p)),
		Query: tablepage.Query{
			Server: p.MCPServer(), Callers: toolrun.Callers{Browser: p.BrowserSessionAuth(), Tokens: p.Authenticator()},
		},
	}
}

func tableStore(p *platform.Platform) tablelist.Store {
	return tablelist.Store{
		DB: p.DB(), Registrations: regstore.NewPostgresStore(p.DB()), ResourceBucket: p.Config().Resources.Managed.S3Bucket,
	}
}

// tableHolders names, sorted, the connections with a place for tables, also
// one that was made read-only since: its tables are still there.
func tableHolders(names func() []string, exec tableregister.Executor) func() []string {
	return func() []string {
		out := []string{}
		for _, name := range names() {
			if target, ok := exec.ScratchTarget(name); ok && target.Configured() {
				out = append(out, name)
			}
		}
		slices.Sort(out)
		return out
	}
}

// sharedFiles reads what shares let a caller do with resources, by the same
// recipient a registration asks for one file.
func sharedFiles(p *platform.Platform) func(context.Context, tableregister.Caller) (map[string]string, error) {
	store, of := resourceshare.NewStore(p.DB()), resourcesharewire.CallerOf(p.PersonaRegistry())
	return func(ctx context.Context, c tableregister.Caller) (map[string]string, error) {
		refs, err := store.SharedWith(ctx, resourceshare.Recipient{UserID: c.UserID, Email: c.Email, Persona: of(c.Roles).Persona})
		if err != nil {
			return nil, fmt.Errorf("reading the files shared with the caller: %w", err)
		}
		out := make(map[string]string, len(refs))
		for _, ref := range refs {
			out[ref.ResourceID] = ref.Permission
		}
		return out, nil
	}
}

// tableConnections are the query connections of the caller, each with why no
// table can be made on it. Those without a reason are the ones a registration
// accepts.
func tableConnections(lister *connreach.Lister, exec tableregister.Executor) func(*http.Request, tableregister.Caller) []tablepage.Connection {
	return func(r *http.Request, c tableregister.Caller) []tablepage.Connection {
		if lister == nil || exec == nil {
			return nil
		}
		var out []tablepage.Connection
		for _, conn := range lister.ForPersona(r.Context(), c.Persona, c.IsAdmin) {
			if conn.Kind != trinoToolkitKind {
				continue
			}
			one := tablepage.Connection{Name: conn.Name, Description: conn.Description}
			if target, ok := exec.ScratchTarget(conn.Name); !ok || !target.Configured() || !exec.AcceptsWrites(conn.Name) {
				one.Reason = "Scratch tables are not supported"
			} else {
				one.Catalog, one.Schema = target.Catalog, target.Schema
			}
			out = append(out, one)
		}
		return out
	}
}
