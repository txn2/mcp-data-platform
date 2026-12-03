package assetwire

import (
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifywire"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	portalkit "github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// publishSink is satisfied by the asset toolkit, whose manage_asset publishes
// an asset's versions (#2510).
type publishSink interface {
	SetPublisher(portalkit.Publisher)
}

// bindPublishTool hands manage_asset the publisher the portal routes use, so
// an agent's publish and a person's are one write with one status rule.
func bindPublishTool(p *platform.Platform, publisher portalkit.Publisher) {
	registry := p.ToolkitRegistry()
	if registry == nil {
		return
	}
	for _, tk := range registry.GetByKind(notifywire.PortalToolkitKind) {
		if sink, ok := tk.(publishSink); ok {
			sink.SetPublisher(publisher)
		}
	}
}
