package appwire

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprmoves"
)

type fakeQueue struct {
	in      approval.SubmitApplicationIdentity
	actor   approval.Actor
	err     error
	settled string
}

func (f *fakeQueue) SettleMove(_ context.Context, by, app, env string, release int) {
	f.settled = fmt.Sprintf("%s %s/%s %d", by, app, env, release)
}

func (f *fakeQueue) SubmitApplicationIdentity(_ context.Context, a approval.Actor, in approval.SubmitApplicationIdentity) (*approval.Request, error) {
	f.actor, f.in = a, in
	if f.err != nil {
		return nil, f.err
	}
	return &approval.Request{ID: "apr_1"}, nil
}

// TestMoveApprovals reads the approvals of the environment, uses one, settles
// what waits, and files the request with the move's question as what the
// approver reads and the release it is for (#2968, #3753).
func TestMoveApprovals(t *testing.T) {
	q := &fakeQueue{}
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	m := moveApprovals{queue: q, approved: apprmoves.Store{DB: db}, personaOf: func([]string) string { return "engineer" }}
	ctx, at := context.Background(), time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM approval_requests").WithArgs("app_1", "prod").
		WillReturnRows(sqlmock.NewRows([]string{"id", "sha", "version", "by", "at"}).AddRow("apr_7", "yes", 3, "ann@example.com", at))
	assert.Equal(t, []apprmoves.Approved{{ID: "apr_7", Stamp: "yes", Release: 3, By: "ann@example.com", At: at}}, m.ApprovedMoves(ctx, "app_1", "prod"))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE approval_requests").WithArgs("apr_7").WillReturnResult(sqlmock.NewResult(0, 0))
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	require.ErrorIs(t, m.UseMove(ctx, tx, "apr_7"), apprmoves.ErrUsed)
	m.SettleMove(ctx, "ann@example.com", "app_1", "prod", 3)
	assert.Equal(t, "ann@example.com app_1/prod 3", q.settled)

	mv := appsvc.Move{AppID: "app_1", App: "shop", Action: appsvc.MovePromote, From: "dev", Environment: "prod", Release: 3, Running: 2, Stamp: "s"}
	filed, err := m.FileMove(ctx, application.Actor{Email: "ann@example.com", Agent: true, Roles: []string{"eng"}}, mv, "asked")
	require.NoError(t, err)
	assert.Equal(t, "apr_1", filed.ID)
	assert.Equal(t, approval.PurposeApplicationRelease, q.in.Purpose)
	assert.Equal(t, "prod", q.in.Environment)
	assert.Equal(t, "s", q.in.Stamp)
	assert.Equal(t, 3, q.in.Release)
	assert.Equal(t, mv.Question(), q.in.Rendering)
	assert.Equal(t, "engineer", q.actor.Persona)
	assert.True(t, q.actor.Agent)

	q.err = errors.New("pending")
	_, err = m.FileMove(ctx, application.Actor{}, mv, "")
	require.Error(t, err)
}
