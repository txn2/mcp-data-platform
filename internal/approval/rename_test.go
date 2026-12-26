package approval

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An agent's rename that waits on a person (#2875): filed once per rename,
// a new name asked for withdraws the request for the old one, an
// administrator approves it from the portal, never from an agent's session,
// and the approval holds for exactly the rename that was asked.

func TestRenameStamp_NamesOneRenameExactly(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	base := RenameStamp("app_1", "shop-dev", "shop", at)
	assert.Equal(t, base, RenameStamp("app_1", "shop-dev", "shop", at.In(time.FixedZone("x", 3600))), "the zone a time is read in is not part of it")
	for _, other := range []string{
		RenameStamp("app_2", "shop-dev", "shop", at),
		RenameStamp("app_1", "shop", "shop-dev", at),
		RenameStamp("app_1", "shop-dev", "store", at),
		RenameStamp("app_1", "shop-dev", "shop", at.Add(time.Second)),
	} {
		assert.NotEqual(t, base, other)
	}
}

func TestSubmitRename_FilesOnceAndApprovesForTheStamp(t *testing.T) {
	svc, st, n := service()
	ctx := context.Background()
	agent := Actor{Email: "jane@example.com", Agent: true}
	in := SubmitRename{Purpose: PurposeApplicationRename, SubjectID: "app_1", From: "shop-dev", To: "shop", Stamp: "s1", Reason: "one app now"}

	r, err := svc.SubmitRename(ctx, agent, in)
	require.NoError(t, err)
	assert.Equal(t, SubjectApplication, r.SubjectKind)
	assert.Equal(t, "app_1", r.ApplicationID)
	assert.Equal(t, "shop", r.Target)
	assert.Equal(t, "shop-dev", r.Rendering, "the name it had is kept, since the list reads the live name")
	assert.Equal(t, KindApplication, kindOf(r.SubjectKind, r.Purpose), "listed and emailed as an application request")
	assert.Len(t, n.requested, 1)

	again, err := svc.SubmitRename(ctx, agent, in)
	require.NoError(t, err)
	assert.Equal(t, r.ID, again.ID, "the same rename asked again is the request already waiting")
	assert.Len(t, st.rows, 1)

	_, err = svc.Decide(ctx, agent, r.ID, DecisionApprove, "")
	require.Error(t, err, "an agent's session never decides a rename")
	assert.False(t, svc.RenameApproved(ctx, PurposeApplicationRename, "app_1", "s1"))

	_, err = svc.Decide(ctx, admin, r.ID, DecisionApprove, "fine")
	require.NoError(t, err)
	assert.True(t, svc.RenameApproved(ctx, PurposeApplicationRename, "app_1", "s1"))
	assert.False(t, svc.RenameApproved(ctx, PurposeApplicationRename, "app_1", "s2"), "an approval holds for its stamp alone")
	assert.False(t, svc.RenameApproved(ctx, PurposeScriptRename, "app_1", "s1"), "nor for another purpose")
}

func TestSubmitRename_AnotherNameWithdrawsTheWaitingRequest(t *testing.T) {
	svc, st, n := service()
	ctx := context.Background()
	in := SubmitRename{Purpose: PurposeScriptRename, SubjectID: "sc-1", From: "sync-dev", To: "sync", Stamp: "s1"}
	first, err := svc.SubmitRename(ctx, jane, in)
	require.NoError(t, err)
	assert.Equal(t, SubjectScript, first.SubjectKind)
	assert.Equal(t, "sc-1", first.ScriptID)

	in.To, in.Stamp = "sync-invoices", "s2"
	second, err := svc.SubmitRename(ctx, jane, in)
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, second.ID)
	assert.Equal(t, StatusWithdrawn, st.rows[first.ID].Status)
	assert.Contains(t, st.rows[first.ID].DecisionComment, "Replaced by a request to rename it to sync-invoices")
	assert.Equal(t, []string{first.ID}, n.withdrawn)
}

func TestSubmitRename_Refusals(t *testing.T) {
	svc, st, _ := service()
	ctx := context.Background()
	_, err := svc.SubmitRename(ctx, jane, SubmitRename{Purpose: PurposeFormPublic, SubjectID: "x", To: "y"})
	assert.Error(t, err, "a purpose that is no rename")
	_, err = svc.SubmitRename(ctx, jane, SubmitRename{Purpose: PurposeScriptRename, To: "y"})
	assert.Error(t, err, "no subject")
	_, err = svc.SubmitRename(ctx, Actor{}, SubmitRename{Purpose: PurposeScriptRename, SubjectID: "x", To: "y"})
	assert.Error(t, err, "no person")
	st.failList = errors.New("down")
	st.failIns = ErrPending
	_, err = svc.SubmitRename(ctx, jane, SubmitRename{Purpose: PurposeScriptRename, SubjectID: "x", To: "y", Stamp: "s"})
	assert.Error(t, err, "the waiting request could not be read")
}

func TestRenameApproved_AFailedReadApprovesNothing(t *testing.T) {
	svc, st, _ := service()
	st.failApproved = errors.New("down")
	assert.False(t, svc.RenameApproved(context.Background(), PurposeScriptRename, "x", "s"))
	assert.False(t, (*Service)(nil).RenameApproved(context.Background(), PurposeScriptRename, "x", "s"))
}

func TestPostgresStore_RenameApproved(t *testing.T) {
	st, mock := mockStore(t)
	mock.ExpectQuery(`SELECT EXISTS`).WithArgs(PurposeScriptRename, "sc-1", "s1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	ok, err := st.RenameApproved(context.Background(), PurposeScriptRename, "sc-1", "s1")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery(`SELECT EXISTS`).WillReturnError(errors.New("down"))
	_, err = st.RenameApproved(context.Background(), PurposeScriptRename, "sc-1", "s1")
	assert.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSubmitRename_AWithdrawalThatFailsStillFilesNothingTwice(t *testing.T) {
	svc, st, _ := service()
	ctx := context.Background()
	in := SubmitRename{Purpose: PurposeScriptRename, SubjectID: "sc-1", From: "a", To: "b", Stamp: "s1"}
	_, err := svc.SubmitRename(ctx, jane, in)
	require.NoError(t, err)
	st.failDecide = errors.New("down")
	in.To, in.Stamp = "c", "s2"
	_, err = svc.SubmitRename(ctx, jane, in)
	assert.NoError(t, err, "the old request still waits, and the one waiting is answered")
}
