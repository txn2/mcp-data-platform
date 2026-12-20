package scriptsave

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
)

// sharedCode is each function of source a library or another live script
// already defines (#2273): what a save that goes through reports, never what
// refuses one. An edit lists the ones it adds and counts the ones the saved
// version already had (#3198); a first save, and a request for all of them,
// lists every one. Sources it cannot read report none rather than fail the
// save.
func (g *Gate) sharedCode(ctx context.Context, req Request, source string) (listed []scriptshare.Match, kept int) {
	if g.Shared == nil {
		return []scriptshare.Match{}, 0
	}
	others, err := g.Shared.CodeSources(ctx)
	if err != nil {
		slog.WarnContext(ctx, "script save: reading the sources a save is compared with failed",
			"error", logsan.SanitizeForLog(err.Error()))
		return []scriptshare.Match{}, 0
	}
	library := scriptlib.SourceIsLibrary(source)
	if req.Existing == nil {
		return scriptshare.Find(source, "", library, others), 0
	}
	if req.AllShared {
		return scriptshare.Find(source, req.Existing.ID, library, others), 0
	}
	return scriptshare.Added(source, req.Existing.Source, req.Existing.ID, library, others)
}
