package sitetool

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/persondecide"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// movePrefix is what every site move's key starts with (siteenv.AgentMove.Key).
const movePrefix = "site_move:"

// decisionFlow is how a move of an environment people use waits on the person
// (#2643): the question their client asks them, and otherwise a request filed
// in the portal's Approvals with APPROVAL_REQUIRED. result is what a carried
// out command answers with.
func (t *Tool) decisionFlow(actor sitesvc.Actor, result func(any) *mcp.CallToolResult) persondecide.Flow {
	return persondecide.Flow{
		Prefix: movePrefix,
		File: func(ctx context.Context, m persondecide.Move) (string, error) {
			move, _ := m.(siteenv.AgentMove)
			filed, err := t.ops().RequestMove(ctx, actor, move)
			if err != nil {
				return "", err //nolint:wrapcheck // the queue's refusal is the caller's message
			}
			return filed.ID, nil
		},
		Message:   message,
		Result:    result,
		PortalURL: t.PortalURL,
		Give:      "the request and the address to look at",
		Changed:   "Not done: the site changed after the person was asked, so their answer no longer fits. Call again to ask them about the move as it stands now.",
	}
}
