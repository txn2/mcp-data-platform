package siteshots

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitecapture"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

// renderer draws one picture, telling both stages.
type renderer struct{ err error }

func (r renderer) Capture(_ context.Context, _ sitesvc.Actor, req sitecapture.Request) (*sitecapture.Result, error) {
	req.Stage("")
	req.Stage(headless.StagePicture)
	return &sitecapture.Result{Environment: req.Environment, Release: 1, Path: req.Path, Size: "phone", Image: []byte("png"), ContentType: "image/png"}, r.err
}

func newShots(t *testing.T) (*sitetest.World, sqlmock.Sqlmock, *Service) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := sitetest.New()
	return w, mock, &Service{Sites: w.Service, Capture: renderer{}, DB: db}
}

func (s *Service) finished(t *testing.T, w *sitetest.World, req sitecapture.Request) *site.Job {
	t.Helper()
	started, err := s.Start(t.Context(), sitetest.Jane, w.Site(), req)
	require.NoError(t, err)
	var job *site.Job
	require.Eventually(t, func() bool {
		job, err = w.Store.Job(t.Context(), started.ID)
		return err == nil && job.Status != site.JobRunning
	}, 5*time.Second, 5*time.Millisecond)
	return job
}

func TestStart(t *testing.T) {
	w, mock, s := newShots(t)
	require.Equal(t, 1, w.Publish(t.Context(), "", map[string]string{"index.html": "1"}))
	had := len(w.Objects.Put)
	req := sitecapture.Request{Environment: "dev", Path: "/opening-hours", Size: "phone"}
	mock.ExpectExec("WITH kept AS").WillReturnResult(sqlmock.NewResult(0, 1))
	job := s.finished(t, w, req)
	assert.Empty(t, job.Error)
	assert.Len(t, w.Objects.Put, had+1)

	mock.ExpectExec("WITH kept AS").WillReturnError(errors.New("down"))
	assert.NotEmpty(t, s.finished(t, w, req).Error)
	assert.Len(t, w.Objects.Put, had+1, "no picture is left that nobody can open")
	s.Capture = renderer{err: &sitesvc.RefusedError{Msg: "The page did not open."}}
	assert.Contains(t, s.finished(t, w, req).Error, "The page did not open.")
	s.Sites = &sitesvc.Service{}
	_, err := s.Start(t.Context(), sitetest.Jane, w.Site(), req)
	assert.ErrorContains(t, err, "stores no files")
}

func TestStagesOf(t *testing.T) {
	names := func(req sitecapture.Request) []string {
		stages := stagesOf(req)
		out := make([]string, 0, len(stages))
		for _, s := range stages {
			out = append(out, s.name)
		}
		return out
	}
	req := sitecapture.Request{}
	assert.Equal(t, []string{"Opening the page", "Taking the picture"}, names(req))
	req.Look.Steps, req.Look.Accessibility, req.Sizes = make([]sitecapture.Step, 1), true, []string{"phone", "desktop"}
	assert.Equal(t, []string{"Opening the page", "Doing 1 step", "Taking 2 pictures", "Looking for accessibility problems"}, names(req))
	req.Look.Steps = make([]sitecapture.Step, 3)
	assert.Equal(t, "Doing 3 steps", names(req)[1])
}

func TestListOneAndDelete(t *testing.T) {
	w, mock, s := newShots(t)
	ctx, open, at := t.Context(), []string{"dev"}, time.Now()
	report, err := json.Marshal(Shot{Path: "/", Pictures: []Picture{{Size: "phone"}}})
	require.NoError(t, err)
	columns := []string{"id", "environment", "created_at", "report"}
	mock.ExpectQuery("created_by = \\$2 AND environment = ANY").WithArgs(sitetest.ShopID, "jane@example.com", "{\"dev\"}", KeptDays, maxKept).
		WillReturnRows(sqlmock.NewRows(columns).AddRow("shot_a", "dev", at, report))
	list, err := s.List(ctx, sitetest.ShopID, "jane@example.com", open)
	require.NoError(t, err)
	assert.Equal(t, at.AddDate(0, 0, 7), list[0].Until)

	w.Objects.Put[key(sitetest.ShopID, "shot_a", 0)] = []byte("png")
	body, err := s.Image(ctx, sitetest.ShopID, &list[0], 0)
	require.NoError(t, err)
	assert.Equal(t, "png", string(body))
	_, err = s.Image(ctx, sitetest.ShopID, &list[0], 1)
	assert.ErrorContains(t, err, "There is no such picture.")
	_, err = s.Image(ctx, "site_b", &list[0], 0)
	assert.Error(t, err)

	mock.ExpectQuery("SELECT id").WillReturnRows(sqlmock.NewRows(columns))
	_, err = s.One(ctx, sitetest.ShopID, "joe@example.com", open, "shot_a")
	assert.ErrorIs(t, err, errNone)
	mock.ExpectQuery("SELECT id").WillReturnRows(sqlmock.NewRows(columns).AddRow("a", "dev", at, []byte("{")))
	_, err = s.One(ctx, sitetest.ShopID, "", open, "a")
	assert.Error(t, err)

	mock.ExpectExec("SET deleted_at = NOW").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Delete(ctx, sitetest.ShopID, "", open, "a"))
	mock.ExpectExec("SET deleted_at = NULL").WillReturnResult(sqlmock.NewResult(0, 0))
	assert.ErrorIs(t, s.Restore(ctx, sitetest.ShopID, "", open, "a"), errNone)
	assert.Error(t, s.Restore(ctx, sitetest.ShopID, "", open, "a"))
	_, err = s.List(ctx, "", "", nil)
	assert.Error(t, err)
}

func TestExpire(t *testing.T) {
	w, mock, s := newShots(t)
	w.Objects.Put[key("site_a", "shot_a", 0)] = []byte("png")
	mock.ExpectQuery("jsonb_array_length").WillReturnRows(sqlmock.NewRows([]string{"id", "site_id", "n"}).AddRow("shot_a", "site_a", 1))
	mock.ExpectExec("DELETE FROM site_captures").WithArgs(`{"shot_a"}`).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Expire(t.Context()))
	assert.Empty(t, w.Objects.Put)
	assert.Error(t, s.Expire(t.Context()))
}
