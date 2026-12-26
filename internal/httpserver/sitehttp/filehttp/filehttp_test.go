package filehttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitefiles"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/site/siteupload"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// jobs are the shop's finished ones, of which only job_1 is there.
type jobs struct{}

func (jobs) UnseenJobs(context.Context, string) ([]site.Job, error) {
	return []site.Job{{ID: "job_1"}}, nil
}

func (jobs) JobSeen(_ context.Context, _, id string) error {
	if id != "job_1" {
		return site.ErrNoJob
	}
	return nil
}

func newWorld(t *testing.T) (*sitetest.World, sqlmock.Sqlmock, *Deps) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := sitetest.New()
	d := &Deps{
		Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Files: &sitefiles.Service{Sites: w.Service, DB: db}, Uploads: &siteupload.Service{Sites: w.Service, DB: db},
		Jobs: jobs{}, Ops: func() siteenv.Ops { return w.Ops }, PortalURL: "https://portal.example.com", Forms: func(context.Context) ([]string, error) { return []string{"contact"}, nil },
		Undo: &siteundo.Service{Ops: w.Ops, Store: w.Store, Keep: func(context.Context, undo.Step) (*undo.Ticket, error) { return &undo.Ticket{ID: "undo_1"}, nil }},
	}
	Register(w.Mux, *d)
	require.Equal(t, 1, w.Publish(t.Context(), "", map[string]string{"index.html": `<title>Home</title><a href="a.html">a</a>`, "a.html": `<form action="https://x.example.com"></form>`}))
	return w, mock, d
}

func TestFiles(t *testing.T) {
	w, mock, _ := newWorld(t)
	ctx := t.Context()
	do := func(method, path string, body any) (int, string) { return w.Do(ctx, sitetest.Jane, method, path, body) }
	assert.Empty(t, w.Refuses(ctx, "POST /files/move", "POST /files/remove", "POST /files/preview", "POST /uploads/compare", "PUT /uploads/aa", "POST /uploads/publish", "GET /jobs/results", "POST /jobs/job_1/seen", "POST /forms/replace"))
	for _, path := range []string{"/files/folder", "/files/search?q=a", "/files/uses?path=a", "/pages"} {
		status, _ := w.Do(ctx, sitetest.Joe, http.MethodGet, path, nil)
		assert.Equal(t, http.StatusNotFound, status, path)
		status, _ = w.Do(ctx, sitetest.Vi, http.MethodGet, path+map[bool]string{true: "&", false: "?"}[strings.Contains(path, "?")]+"environment=dev", nil)
		assert.GreaterOrEqual(t, status, 400, "dev is closed to somebody who can view prod: %s", path)
	}
	for range 2 {
		mock.ExpectQuery("WITH named AS").WillReturnRows(sqlmock.NewRows([]string{"path", "number", "created_at", "created_by", "exists"}))
	}
	for path, want := range map[string]string{"/files/folder": `"a.html"`} {
		_, body := do(http.MethodGet, path, nil)
		assert.Contains(t, body, want)
	}
	_, body := do(http.MethodGet, "/files/search?q=home", nil)
	assert.Contains(t, body, `"lines_total":1`)
	_, body = do(http.MethodGet, "/files/uses?path=a.html", nil)
	assert.Contains(t, body, `"index.html"`)
	_, body = do(http.MethodGet, "/pages?q=home", nil)
	assert.Contains(t, body, `"Home"`)
	_, body = do(http.MethodPost, "/files/preview", sitefiles.PreviewRequest{Path: "a.html", Content: "<p>x</p>"})
	assert.Contains(t, body, `"address":"/a"`)

	_, body = do(http.MethodPost, "/files/move", sitefiles.MoveRequest{From: "a.html", To: "b.html", Base: 1, DryRun: true})
	assert.NotContains(t, body, "undo")
	_, body = do(http.MethodPost, "/files/move", sitefiles.MoveRequest{From: "a.html", To: "b.html", Base: 1})
	assert.Contains(t, body, `"undo_1"`)
	assert.Contains(t, body, `"release":2`)
	status, body := do(http.MethodPost, "/files/move", sitefiles.MoveRequest{From: "b.html", To: "c.html", Base: 1})
	assert.Equal(t, http.StatusConflict, status)
	assert.Contains(t, body, sitetest.Jane.Email)
	_, body = do(http.MethodPost, "/forms/replace", sitefiles.FormsRequest{Base: 2, Forms: map[string]string{"/b": "contact"}})
	assert.Contains(t, body, `"release":3`)
	_, body = do(http.MethodPost, "/files/remove", sitefiles.RemoveRequest{Path: "b.html", Base: 3})
	assert.Contains(t, body, `"files":1`)
}

func TestFiles_Refusals(t *testing.T) {
	w, _, d := newWorld(t)
	do := func(method, path string, body any) int {
		status, _ := w.Do(t.Context(), sitetest.Jane, method, path, body)
		return status
	}
	for _, path := range []string{"/files/move", "/files/remove", "/files/preview", "/uploads/compare", "/uploads/publish", "/forms/replace"} {
		assert.Equal(t, http.StatusBadRequest, do(http.MethodPost, path, "{"), path)
	}
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPost, "/files/move", "{}"))
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPost, "/files/remove", "{}"))
	assert.Equal(t, http.StatusBadRequest, do(http.MethodGet, "/files/folder?sort=none", nil))
	assert.Equal(t, http.StatusUnprocessableEntity, do(http.MethodPost, "/files/remove", sitefiles.RemoveRequest{Path: "none", Base: 1}))
	assert.Equal(t, http.StatusUnprocessableEntity, do(http.MethodPost, "/forms/replace", sitefiles.FormsRequest{Base: 1, Forms: map[string]string{"/a": "none"}}))
	assert.Equal(t, http.StatusUnprocessableEntity, do(http.MethodPost, "/uploads/publish", Upload{Note: strings.Repeat("é", site.MaxNote+1)}))
	assert.Equal(t, http.StatusUnprocessableEntity, do(http.MethodPost, "/uploads/publish", Upload{Source: strings.Repeat("é", maxSource+1)}))
	d.Forms = func(context.Context) ([]string, error) { return nil, errors.New("down") }
	require.Error(t, d.known(t.Context(), nil))
}

// A small request cannot name millions of files: entries without room for a
// digest are refused while the list is read.
func TestUpload_AListOfNothing(t *testing.T) {
	w, _, _ := newWorld(t)
	var u Upload
	require.Error(t, json.Unmarshal([]byte(`{"files":[`+strings.Repeat("{},", 99_999)+`{}]}`), &u))
	assert.Empty(t, u.Files)
	twice := `{"files":[` + strings.Repeat("{},", 999) + `{}` + strings.Repeat(" ", 64_000) + `],"files":[` + strings.Repeat("{},", 9_999) + `{}]}`
	require.Error(t, json.Unmarshal([]byte(twice), &u), "a list named twice has the limit of each")
	assert.Empty(t, u.Files)
	list := make([]siteupload.File, siteconfig.DefaultMaxFiles+1)
	for i := range list {
		list[i] = siteupload.File{Path: "a", SHA256: strings.Repeat("a", 64)}
	}
	status, body := w.Do(t.Context(), sitetest.Jane, http.MethodPost, "/uploads/publish", Upload{Files: list})
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Contains(t, body, "A release can have at most")
	assert.Empty(t, w.Store.Jobs, "no job is made for it")
	for _, bad := range []string{`{"files":5}`, `{"files":{"a":1}}`, `{"files":[5]}`} {
		require.Error(t, json.Unmarshal([]byte(bad), &u), bad)
	}
	require.NoError(t, json.Unmarshal([]byte(`{"note":"New","files":[{"path":"a","sha256":"`+strings.Repeat("a", 64)+`","size":3}]}`), &u))
	assert.Equal(t, Upload{Note: "New", Files: []siteupload.File{{Path: "a", SHA256: strings.Repeat("a", 64), Size: 3}}}, u)
}

func TestUpload(t *testing.T) {
	w, mock, _ := newWorld(t)
	ctx := t.Context()
	sum := sha256.Sum256([]byte("new"))
	name := hex.EncodeToString(sum[:])
	files := []siteupload.File{{Path: "index.html", SHA256: name, Size: 3}}
	arrived := func(query string) {
		mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"sha256", "size", "created_at"}).AddRow(name, 3, time.Now()))
	}
	arrived("SELECT sha256, size")
	_, body := w.Do(ctx, sitetest.Jane, http.MethodPost, "/uploads/compare", Upload{Files: files})
	assert.Contains(t, body, `"send":[]`)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO site_upload_files").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectExec("SET arrived = TRUE").WillReturnResult(sqlmock.NewResult(0, 1))
	status, _ := w.Do(ctx, sitetest.Jane, http.MethodPut, "/uploads/"+name, "new")
	assert.Equal(t, http.StatusNoContent, status)
	status, _ = w.Do(ctx, sitetest.Jane, http.MethodPut, "/uploads/"+name, "other")
	assert.Equal(t, http.StatusUnprocessableEntity, status)

	arrived("WITH named AS")
	status, body = w.Do(ctx, sitetest.Jane, http.MethodPost, "/uploads/publish", Upload{Files: files, Note: "New", Source: "website"})
	require.Equal(t, http.StatusAccepted, status, body)
	var job site.Job
	require.NoError(t, json.Unmarshal([]byte(body), &job))
	require.Eventually(t, func() bool {
		got, err := w.Store.Job(ctx, job.ID)
		return err == nil && got.Status != site.JobRunning
	}, 5*time.Second, 5*time.Millisecond)
	assert.Equal(t, 2, w.Site().Environment(site.EnvDev).Release)

	_, body = w.Do(ctx, sitetest.Jane, http.MethodGet, "/jobs/results", nil)
	assert.Contains(t, body, "job_1")
	for id, want := range map[string]int{"job_1": http.StatusNoContent, "job_2": http.StatusNotFound} {
		status, _ = w.Do(ctx, sitetest.Jane, http.MethodPost, "/jobs/"+id+"/seen", nil)
		assert.Equal(t, want, status)
	}
}
