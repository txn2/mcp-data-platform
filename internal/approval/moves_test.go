package approval

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// moveOf is a request for a promotion of release into prod of shop.
func moveOf(release int, stamp string) SubmitApplicationIdentity {
	return SubmitApplicationIdentity{
		Purpose: PurposeApplicationRelease, ApplicationID: "app_1", Application: "shop", Environment: "prod", Release: release,
		Stamp: stamp, Rendering: "The owner of the application asks to promote release 5 of application shop from dev to prod.",
	}
}

// TestSettleMove is #3753: the release of a request is kept, who asks does not
// decide, and a promotion made without the request that waits withdraws it.
func TestSettleMove(t *testing.T) {
	ctx := context.Background()
	svc, mem, told := service()
	five, err := svc.SubmitApplicationIdentity(ctx, jane, moveOf(5, "m5"))
	require.NoError(t, err)
	assert.Equal(t, 5, five.Version)
	_, err = svc.Decide(ctx, jane, five.ID, DecisionApprove, "")
	require.Error(t, err, "who asks does not decide")
	_, err = svc.Decide(ctx, admin, five.ID, DecisionApprove, "")
	require.NoError(t, err)

	told.withdrawn = nil
	six, err := svc.SubmitApplicationIdentity(ctx, jane, moveOf(6, "m6"))
	require.NoError(t, err)
	svc.SettleMove(ctx, admin.Email, "app_1", "stage", 6)
	svc.SettleMove(ctx, admin.Email, "app_1", "prod", 6)
	got, err := mem.Get(ctx, six.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusWithdrawn, got.Status)
	assert.Equal(t, "Release 6 was promoted to prod without this request, by admin@example.com.", got.DecisionComment)
	assert.Equal(t, []string{six.ID}, told.withdrawn)
	svc.SettleMove(ctx, admin.Email, "app_1", "prod", 6)
	assert.Len(t, told.withdrawn, 1, "nothing waits any more")
}

// brokenList cannot list what waits.
type brokenList struct{ *memStore }

func (brokenList) List(context.Context, Filter) ([]Request, error) { return nil, errors.New("down") }

func TestSettleMove_WhatWaitsCannotBeRead(t *testing.T) {
	svc, mem, told := service()
	svc.Store = brokenList{mem}
	svc.SettleMove(context.Background(), admin.Email, "app_1", "prod", 6)
	assert.Empty(t, told.withdrawn)
}
