package sitetool

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepaths"
)

// routedStore answers dev's route with the release it serves.
type routedStore struct {
	*memStore
	release *site.Release
}

func (r routedStore) RouteEnv(context.Context, string, string) (*site.Route, error) {
	return &site.Route{Release: r.release}, nil
}

// TestCheckPaths_InlineAndFromAResource holds #3150 at the tool: the paths
// given inline, or the lines of a text resource, reach the check, and the
// answer is its counts and the paths that are not pages.
func TestCheckPaths_InlineAndFromAResource(t *testing.T) {
	f, src := refFixture(t)
	src.bodies["mcp:resource:res_paths"] = []byte("/\r\n/old/\n\n/gone/\n")
	f.tool.Service.Store = routedStore{memStore: f.store, release: &site.Release{ID: "r1", Number: 1}}
	var (
		mu    sync.Mutex
		asked []string
	)
	f.tool.Paths = &sitepaths.Checker{Sites: f.tool.Service, Router: func(context.Context, *site.Route) (sitepaths.Resolve, error) {
		return func(_ context.Context, p string, _, _ bool) (sitepaths.Served, error) {
			mu.Lock()
			asked = append(asked, p)
			mu.Unlock()
			if p == "/gone" {
				return sitepaths.Served{Status: http.StatusNotFound}, nil
			}
			return sitepaths.Served{Status: http.StatusOK, ContentType: "text/html"}, nil
		}, nil
	}}

	out := call(t, f, admin(), Input{Command: CmdCheckPaths, Site: siteName, Paths: []string{"/", "/gone/"}})
	assert.ElementsMatch(t, []string{"/", "/gone"}, asked)
	assert.InDelta(t, 2, out["checked"], 0)
	assert.Equal(t, "dev", out["environment"])
	assert.Len(t, out["not_pages"], 1)

	asked = nil
	out = call(t, f, admin(), Input{Command: CmdCheckPaths, Site: siteName, PathsRef: "mcp:resource:res_paths"})
	assert.ElementsMatch(t, []string{"/", "/old", "/gone"}, asked, "the resource's lines, CRLF read as LF, blank lines skipped")
	assert.InDelta(t, 3, out["checked"], 0)
}

// TestCheckPaths_RefusesWhatItCannotRead: paths and paths_ref together, a
// resource the caller cannot read, and a deployment with no resources.
func TestCheckPaths_RefusesWhatItCannotRead(t *testing.T) {
	f, _ := refFixture(t)
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCheckPaths, Site: siteName, Paths: []string{"/"}, PathsRef: "mcp:resource:res_app"}), "not both")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdCheckPaths, Site: siteName, PathsRef: "mcp:resource:res_none"}), "paths_ref")

	plain := newFixture()
	createSite(t, plain)
	assert.Contains(t, refusal(t, plain, admin(), Input{Command: CmdCheckPaths, Site: siteName, PathsRef: "mcp:resource:res_paths"}), "no managed resources")
	assert.Contains(t, refusal(t, plain, admin(), Input{Command: CmdCheckPaths, Site: siteName, Paths: []string{"/"}}), "serves no sites")
}
