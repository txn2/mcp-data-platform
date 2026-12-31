package apptool

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// moveQueue files every move and approves none.
type moveQueue struct {
	filed   []appsvc.Move
	reasons []string
}

func (*moveQueue) MoveApproved(context.Context, string, string) bool { return false }

func (q *moveQueue) FileMove(_ context.Context, _ application.Actor, m appsvc.Move, reason string) (*approval.Request, error) {
	q.filed, q.reasons = append(q.filed, m), append(q.reasons, reason)
	return &approval.Request{ID: "apr_9"}, nil
}

// TestTool_ReleaseWaitsOnPerson is #2968 through the protocol: an agent's
// release into an environment only people release into, from a client that
// cannot ask the person, files a request in Approvals and changes nothing.
func TestTool_ReleaseWaitsOnPerson(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	q := &moveQueue{}
	svc := &appsvc.Service{Store: st, Scripts: scripts{}, MoveApprovals: q}
	tool := &Tool{Service: svc}
	adm := session(t, tool, pcFor("admin@example.com", true))
	text, isErr := call(t, adm, map[string]any{"command": "create", "name": "shop"})
	require.False(t, isErr, text)
	st.apps["shop"].Environments = []application.Environment{{Name: "prod", WhoMayRelease: releasepolicy.People}}

	text, isErr = call(t, adm, map[string]any{"command": "release", "application": "shop", "reason": "the person asked"})
	assert.True(t, isErr)
	assert.Contains(t, text, "APPROVAL_REQUIRED: not done. An agent asks to make release 1 of application shop")
	assert.Contains(t, text, "apr_9")
	require.Len(t, q.filed, 1)
	assert.Equal(t, "prod", q.filed[0].Environment)
	assert.Equal(t, []string{"the person asked"}, q.reasons)
	assert.Zero(t, st.apps["shop"].CurrentRelease, "nothing released")
}

func TestMovesRelease(t *testing.T) {
	for _, c := range []string{CmdRelease, CmdPromote, CmdRollback} {
		assert.True(t, movesRelease(c), c)
	}
	assert.False(t, movesRelease(CmdUpdate))
}
