package platform

import (
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcopies"
	"github.com/txn2/mcp-data-platform/internal/platform/connscope"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

// connectionResolver is the one place the platform crosses between a stored
// record's instance name and the name a call binds. A free function so it does
// not become part of Platform's surface.
func connectionResolver(p *Platform) *connid.Resolver {
	return connid.NewResolver(p.toolkitRegistry.All(), p.config)
}

// catalogReach is the connection boundary every catalog read and write respects.
func catalogReach(p *Platform) knowledgekit.CatalogReach {
	return connscope.CatalogReach(func() *persona.Registry { return p.personaRegistry }, toolkitsOf(p), p.config.Admin.Persona)
}

// toolkitsOf lists the live toolkits, none before the registry is built.
func toolkitsOf(p *Platform) func() []registry.Toolkit {
	return connscope.LiveToolkits(func() *registry.Registry { return p.toolkitRegistry })
}

// catalogFinder follows a retired catalog entry to the table's live one (#3039).
func catalogFinder(p *Platform) *catalogcopies.Finder {
	return catalogcopies.Over(p.db, toolkitsOf(p))
}
