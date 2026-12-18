package apptool

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/persondecide"
)

// moveDescription is what the tool says about a move a person decides
// (#2968).
const moveDescription = " A release, promote or rollback into an environment only people release into waits on a person: your client " +
	"asks them, showing the application, the environment, the release and what it changes, or a request is filed in the portal's " +
	"Approvals (APPROVAL_REQUIRED) and you call again with the same arguments once it is approved. The approval covers that one move " +
	"of that one release; your own word that the person agreed is not an approval."

// movesRelease reports whether command moves a release into an environment.
func movesRelease(command string) bool {
	return command == CmdRelease || command == CmdPromote || command == CmdRollback
}

// move carries out a release, promote or rollback, through the person's
// decision when it waits on one.
func (t *Tool) move(ctx context.Context, req *mcp.CallToolRequest, actor application.Actor, in Input) *mcp.CallToolResult {
	flow := persondecide.Flow{
		Prefix: appsvc.MoveKeyPrefix,
		File: func(ctx context.Context, m persondecide.Move) (string, error) {
			move, _ := m.(appsvc.Move)
			return t.Service.RequestMove(ctx, actor, move, in.Reason) //nolint:wrapcheck // the caller's message
		},
		Message: message, PortalURL: t.PortalURL,
		Result: func(v any) *mcp.CallToolResult {
			res, _, _ := jsonResult(v)
			return res
		},
		Changed: "Not done: the application changed after the person was asked (another release, promote or save), so their answer " +
			"no longer fits. Call again to ask them about the move as it stands now.",
	}
	return flow.Run(ctx, req, func(decided string) (any, error) {
		actor.Decided = decided
		return t.run(ctx, actor, in)
	})
}
