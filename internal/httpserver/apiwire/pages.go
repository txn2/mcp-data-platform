package apiwire

import (
	"github.com/txn2/mcp-data-platform/internal/apibrowse"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Pages is what the pages of operations need of the platform beside what a
// caller reaches: the server a call from the portal goes through, and the
// catalogs administrators read.
func Pages(p *platform.Platform) *apibrowse.API {
	out := &apibrowse.API{Runner: apibrowse.Runner{
		Server: p.MCPServer(), Callers: toolrun.Callers{Browser: p.BrowserSessionAuth(), Tokens: p.Authenticator()},
	}}
	if store := p.APIGatewayCatalogStore(); store != nil {
		out.Catalogs = &apibrowse.Catalogs{Store: store}
	}
	return out
}
