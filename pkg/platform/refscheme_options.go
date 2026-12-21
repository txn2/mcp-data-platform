package platform

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// referenceSchemeOptions is what the reference scheme's MCP boundary needs to
// know about the platform: platform_info's result is the platform's text, a
// managed script's session reads results canonical, and a script's code and
// what it reports are never rewritten (refscheme.ScriptVerbatim).
func referenceSchemeOptions() refscheme.Options {
	return refscheme.Options{
		PlatformText: []string{defaultInitTool},
		Canonical: func(ctx context.Context) bool {
			return middleware.GetSource(ctx) == middleware.SourceScript
		},
		Verbatim: refscheme.ScriptVerbatim(),
	}
}
