package appwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
)

type fakeQueue struct {
	purpose, subject, stamp string
	in                      approval.SubmitApplicationIdentity
	actor                   approval.Actor
	err                     error
}

func (f *fakeQueue) RenameApproved(_ context.Context, purpose, subjectID, stamp string) bool {
	f.purpose, f.subject, f.stamp = purpose, subjectID, stamp
	return stamp == "yes"
}

func (f *fakeQueue) SubmitApplicationIdentity(_ context.Context, a approval.Actor, in approval.SubmitApplicationIdentity) (*approval.Request, error) {
	f.actor, f.in = a, in
	if f.err != nil {
		return nil, f.err
	}
	return &approval.Request{ID: "apr_1"}, nil
}

// TestMoveApprovals reads an approval for exactly the move and files the
// request with the move's question as what the approver reads (#2968).
func TestMoveApprovals(t *testing.T) {
	q := &fakeQueue{}
	m := moveApprovals{queue: q, personaOf: func([]string) string { return "engineer" }}
	ctx := context.Background()
	assert.True(t, m.MoveApproved(ctx, "app_1", "yes"))
	assert.Equal(t, approval.PurposeApplicationRelease, q.purpose)
	assert.Equal(t, "app_1", q.subject)
	assert.False(t, m.MoveApproved(ctx, "app_1", "no"))

	mv := appsvc.Move{AppID: "app_1", App: "shop", Action: appsvc.MovePromote, From: "dev", Environment: "prod", Release: 3, Running: 2, Stamp: "s"}
	filed, err := m.FileMove(ctx, application.Actor{Email: "ann@example.com", Agent: true, Roles: []string{"eng"}}, mv, "asked")
	require.NoError(t, err)
	assert.Equal(t, "apr_1", filed.ID)
	assert.Equal(t, approval.PurposeApplicationRelease, q.in.Purpose)
	assert.Equal(t, "prod", q.in.Environment)
	assert.Equal(t, "s", q.in.Stamp)
	assert.Equal(t, mv.Question(), q.in.Rendering)
	assert.Equal(t, "engineer", q.actor.Persona)
	assert.True(t, q.actor.Agent)

	q.err = errors.New("pending")
	_, err = m.FileMove(ctx, application.Actor{}, mv, "")
	require.Error(t, err)
}
