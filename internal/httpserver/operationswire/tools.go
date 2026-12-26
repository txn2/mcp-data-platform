package operationswire

import (
	"context"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/toolhide"
	"github.com/txn2/mcp-data-platform/internal/admin/toolsapi"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// platformKind is the kind of a tool no toolkit has.
const platformKind = "platform"

// tools mounts the pages of the tools (#3441 to #3444).
func (of parts) tools(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	p, cfg := of.p, of.p.Config()
	reach := connreach.New(connreach.Deps{Toolkits: p.ToolkitRegistry(), Personas: p.PersonaRegistry(), Stored: platform.StoredConnections(p)})
	c := &toolsapi.Config{
		Server: p.MCPServer(),
		Toolkit: func(tool string) registry.ToolkitMatch {
			match := p.ToolkitRegistry().GetToolkitForTool(tool)
			if !match.Found {
				match.Kind = platformKind
			}
			return match
		},
		Hidden: &toolhide.Service{Store: p.ConfigStore(), Hide: cfg.ToolsDenySnapshot, Show: cfg.ToolsAllowSnapshot},
		InFile: cfg.Tools.DescriptionOverrides, Descriptions: cfg.ToolDescriptionOverridesSnapshot, Store: p.ConfigStore(),
		Personas: p.PersonaRegistry().All,
		Connections: func(ctx context.Context) []toolsapi.Connection {
			all := reach.ForPersona(ctx, "", true)
			out := make([]toolsapi.Connection, 0, len(all))
			for _, c := range all {
				out = append(out, toolsapi.Connection{Name: c.Name, Kind: c.Kind})
			}
			return out
		},
		Calls: of.calls, Admin: of.admin,
		Callers: toolrun.Callers{Browser: p.BrowserSessionAuth(), Tokens: p.Authenticator()},
	}
	if users := p.UserStore(); users != nil {
		c.People = func(ctx context.Context) map[string]int { return p.PersonaRegistry().MemberCounts(ctx, users) }
	}
	toolsapi.Register(mux, auth, c)
}
