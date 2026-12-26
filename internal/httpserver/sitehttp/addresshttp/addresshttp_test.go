package addresshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebranch"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

func TestAddresses(t *testing.T) {
	w := sitetest.New()
	router := func(context.Context, *site.Route) (sitepaths.Resolve, error) {
		return func(_ context.Context, p string, _, _ bool) (sitepaths.Served, error) {
			if strings.HasSuffix(p, ".php") {
				return sitepaths.Served{Status: http.StatusNotFound}, nil
			}
			return sitepaths.Served{Status: http.StatusOK, ContentType: "text/html"}, nil
		}, nil
	}
	Register(w.Mux, Deps{
		Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail, Paths: &sitepaths.Checker{Sites: w.Service, Router: router}, Branches: &sitebranch.Service{Sites: w.Service},
		Ops: func() siteenv.Ops { return w.Ops }, Newer: func(_ context.Context, _ string, err error) error { return err },
		Undo: &siteundo.Service{Ops: w.Ops, Store: w.Store, Keep: func(context.Context, undo.Step) (*undo.Ticket, error) { return &undo.Ticket{ID: "undo_1"}, nil }},
	})
	ctx := t.Context()
	require.Equal(t, 1, w.Publish(ctx, "", map[string]string{"index.html": "1", "opening-hours.html": "2"}))
	const check = "/environments/dev/addresses/check"
	status, _ := w.Do(ctx, sitetest.Vi, http.MethodPost, check, Request{Text: "/"})
	assert.Equal(t, http.StatusNotFound, status, "dev is closed to somebody who can view prod")
	assert.Empty(t, w.Refuses(ctx, "POST /addresses/redirects"))
	status, body := w.Do(ctx, sitetest.Jane, http.MethodPost, check, Request{Text: "/\nhttps://www.example.org/opening_hours.php"})
	require.Equal(t, http.StatusAccepted, status, body)
	var job site.Job
	require.NoError(t, json.Unmarshal([]byte(body), &job))
	require.Eventually(t, func() bool {
		got, err := w.Store.Job(ctx, job.ID)
		job = *got
		return err == nil && got.Status != site.JobRunning
	}, 5*time.Second, 5*time.Millisecond)
	assert.Contains(t, string(job.Result), `"similar":"/opening-hours"`)
	for text, want := range map[any]int{"{": http.StatusBadRequest, "{}": http.StatusUnprocessableEntity} {
		status, _ = w.Do(ctx, sitetest.Jane, http.MethodPost, check, text)
		assert.Equal(t, want, status)
	}

	add := func(base int, redirects ...AddressToPage) (int, string) {
		return w.Do(ctx, sitetest.Jane, http.MethodPost, "/addresses/redirects", Redirects{Base: base, Redirects: redirects})
	}
	hours := AddressToPage{Address: "https://www.example.org/opening_hours.php", To: "/opening-hours"}
	status, body = add(1, hours, hours)
	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"release":2,"redirects":1,"undo":{"id":"undo_1","until":"0001-01-01T00:00:00Z"}}`, body)
	for _, in := range []AddressToPage{{Address: "no address", To: "/"}, {Address: "/a", To: "javascript:alert(1)"}} {
		status, _ = add(2, in)
		assert.Equal(t, http.StatusUnprocessableEntity, status)
	}
	status, _ = add(0, hours)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	status, _ = add(1, AddressToPage{Address: "/x.php", To: "/"})
	assert.GreaterOrEqual(t, status, 400, "dev has another release by now")
	status, _ = w.Do(ctx, sitetest.Jane, http.MethodPost, "/addresses/redirects", "{")
	assert.Equal(t, http.StatusBadRequest, status)
}
