package scriptlayer

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// SetRenamer gives manage_script update its rename (#2875); nil refuses one.
func (h *Handle) SetRenamer(r *scriptrename.Renamer) { h.renamer = r }

// rename carries out update rename_to, which is sent alone: a rename that
// waits on a person changes nothing yet, and the record's other fields are
// another update's.
func (h *Handle) rename(ctx context.Context, req *mcp.CallToolRequest, input manageScriptInput) *mcp.CallToolResult {
	if errResult := refuseInRun(ctx, ToolNameManageScript, map[string]any{fieldCommand: cmdUpdate}); errResult != nil {
		return errResult
	}
	if h.renamer == nil {
		return errorResult("this deployment cannot rename a script")
	}
	if changesRecord(input) {
		return errorResult("rename_to is sent with name, owner_email and reason only: rename first, then make the other changes in another update naming the new name")
	}
	sc, errResult := h.editable(ctx, input)
	if errResult != nil {
		return errResult
	}
	actor := scriptrename.Actor{Email: resolveEmail(ctx), Admin: h.isAdminPersona(ctx), Agent: true}
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		actor.Roles = pc.Roles
	}
	return h.renamer.Tool(ctx, req, actor, sc, input.Fields)
}

// changesRecord reports whether an update names a field besides the rename.
func changesRecord(input manageScriptInput) bool {
	text := input.Source + input.SourceRef + input.DisplayName + input.Description + input.Status
	return text != "" || input.Params != nil || input.Tags != nil || input.Category != nil || input.Enabled != nil || input.Exclusive != nil || input.SetsAttributes()
}
