package apptool

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
)

// moveQueue files every move, and has approved the ones a test says.
type moveQueue struct {
	filed    []appsvc.Move
	reasons  []string
	approved []apprmoves.Approved
	used     []string
}

func (q *moveQueue) ApprovedMoves(context.Context, string, string) []apprmoves.Approved {
	return q.approved
}

func (q *moveQueue) UseMove(_ context.Context, _ *sql.Tx, id string) error {
	q.used, q.approved = append(q.used, id), nil
	return nil
}

func (*moveQueue) SettleMove(context.Context, string, string, string, int) {}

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

// The owner's agent promotes out of the first environment by asking: a request
// is filed for an administrator, and once it is approved the same call makes the
// promotion (#3753). Nothing moves before, and joe is refused all of it.
func TestTool_AnOwnersPromotion(t *testing.T) {
	st := &store{apps: map[string]*application.Application{}}
	q := &moveQueue{}
	tool := &Tool{Service: &appsvc.Service{Store: st, Scripts: scripts{}, MoveApprovals: q, Environments: &envs{s: st}}}
	owner := session(t, tool, pcFor("ann@example.com", false))
	text, isErr := call(t, owner, map[string]any{"command": "create", "name": "shop"})
	require.False(t, isErr, text)
	st.apps["shop"].Environments = []application.Environment{{Name: "dev", Release: 2}, {Name: "prod", Release: 1}}
	promote := map[string]any{"command": "promote", "application": "shop", "environment": "dev", "release": 2, "reason": "for Monday"}

	text, isErr = call(t, session(t, tool, pcFor("joe@example.com", false)), promote)
	assert.True(t, isErr)
	assert.Contains(t, text, "not allowed")
	require.Empty(t, q.filed)
	text, isErr = call(t, owner, map[string]any{"command": "rollback", "application": "shop", "environment": "prod"})
	assert.True(t, isErr)
	assert.Contains(t, text, "Its owner releases into dev and rolls it back")

	st.releases = []application.Release{{Number: 1}, {Number: 2}}
	text, isErr = call(t, owner, promote)
	assert.True(t, isErr)
	assert.Contains(t, text, "APPROVAL_REQUIRED: not done. An agent asks to promote release 2 of application shop from dev to prod, which runs release 1 now.")
	assert.Contains(t, text, "because an administrator decides it, whoever asks")
	require.Len(t, q.filed, 1)
	assert.Equal(t, []string{"for Monday"}, q.reasons)
	assert.True(t, q.filed[0].Asked)
	assert.Equal(t, 1, st.apps["shop"].Environments[1].Release, "nothing moved before it is approved")

	q.approved = []apprmoves.Approved{{ID: "apr_9", Stamp: q.filed[0].Stamp, Release: 2}}
	text, isErr = call(t, owner, promote)
	require.False(t, isErr, text)
	assert.Contains(t, text, `"decided_by":"approval"`)
	assert.Equal(t, 2, st.apps["shop"].Environments[1].Release)
	assert.Equal(t, []string{"apr_9"}, q.used)
}
