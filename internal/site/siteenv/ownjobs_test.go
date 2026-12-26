package siteenv_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

func TestStartOwn(t *testing.T) {
	w := sitetest.New()
	ctx := t.Context()
	run := func(work func(context.Context, func(string, int, int)) (any, error), stop bool) *site.Job {
		job, err := w.Ops.StartOwn(ctx, sitetest.Vi, sitetest.ShopID, siteenv.OwnJob{Kind: site.JobCheck, Environment: "prod", Phase: "Checking", Total: 2, Work: work})
		require.NoError(t, err)
		assert.Equal(t, 2, job.Total)
		if stop {
			require.NoError(t, w.Store.StopJob(ctx, job.ID))
		}
		var got *site.Job
		require.Eventually(t, func() bool {
			got, err = w.Store.Job(ctx, job.ID)
			return err == nil && got.Status != site.JobRunning
		}, 10*time.Second, 5*time.Millisecond)
		return got
	}
	done := run(func(_ context.Context, tell func(string, int, int)) (any, error) {
		tell("Checking", 1, 2)
		tell("Checking", 2, 2)
		return map[string]int{"pages": 2}, nil
	}, false)
	assert.JSONEq(t, `{"pages":2}`, string(done.Result))
	refused := run(func(context.Context, func(string, int, int)) (any, error) {
		return nil, &sitesvc.RefusedError{Msg: "The page did not open."}
	}, false)
	assert.Equal(t, "The page did not open.", refused.Error)
	stopped := run(func(ctx context.Context, _ func(string, int, int)) (any, error) {
		<-ctx.Done()
		return nil, errors.New("stopped")
	}, true)
	assert.Equal(t, site.JobStopped, stopped.Status, "work that tells nothing is stopped too")
	_, err := w.Ops.StartOwn(ctx, sitesvc.Actor{}, sitetest.ShopID, siteenv.OwnJob{})
	assert.ErrorIs(t, err, site.ErrNotAllowed)
}
