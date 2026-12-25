package mounthttp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/whotest"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitemounts"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
	"github.com/txn2/mcp-data-platform/internal/site/siteundo"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

type library struct{}

func (library) Look(context.Context, site.Mount) (sitemounts.Seen, error) {
	return sitemounts.Seen{State: sitemounts.StateOpen, Files: 3}, nil
}

func (library) Files(context.Context, site.Mount) (map[string]string, error) {
	return map[string]string{}, nil
}

func (library) Behind(context.Context, string, string) (bool, error) { return false, nil }

func TestFolders(t *testing.T) {
	w := sitetest.New()
	Register(w.Mux, Deps{
		Sites: w.Service, Who: whotest.Who, Fail: sitetest.Fail,
		Folders: &sitemounts.Service{Ops: w.Ops, Library: library{}, Pages: library{}, Changed: func(context.Context, string) (string, time.Time) { return "", time.Time{} }},
		Undo:    &siteundo.Service{Ops: w.Ops, Store: w.Store, Keep: func(context.Context, undo.Step) (*undo.Ticket, error) { return &undo.Ticket{ID: "undo_1"}, nil }},
	})
	ctx := t.Context()
	assert.Empty(t, w.Refuses(ctx, "GET /folders", "POST /folders/add", "POST /folders/change", "POST /folders/remove"))
	post := func(what string, body any) (int, string) {
		return w.Do(ctx, sitetest.Jane, http.MethodPost, "/folders/"+what, body)
	}
	photos := sitemounts.Change{Prefix: "/photos/", Scope: "global", Folder: "stores"}
	for _, what := range []string{"add", "change"} {
		_, body := post(what, photos)
		assert.Contains(t, body, `"files":3`)
		photos.Folder = "other"
	}
	_, body := w.Do(ctx, sitetest.Jane, http.MethodGet, "/folders", nil)
	assert.Contains(t, body, `"other"`)
	_, body = post("remove", Address{Prefix: "/photos/"})
	assert.Contains(t, body, `"undo_1"`)
	assert.Contains(t, body, `"items":[]`)
	for what, want := range map[string]int{"add": http.StatusBadRequest, "remove": http.StatusBadRequest} {
		status, _ := post(what, "{")
		assert.Equal(t, want, status)
	}
	status, _ := post("remove", Address{Prefix: "/photos/"})
	assert.Equal(t, http.StatusUnprocessableEntity, status)
}
