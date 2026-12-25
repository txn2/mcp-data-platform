package sitetool

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// resourceSources is the fixture's sources with managed resources a publish's
// file names by content_ref (#3095).
type resourceSources struct {
	*memSources
	bodies map[string][]byte
	reads  int
}

func (r *resourceSources) File(_ context.Context, ref string) ([]byte, error) {
	r.reads++
	body, ok := r.bodies[ref]
	if !ok {
		return nil, fmt.Errorf("reference %s: no managed resource you can read is at that reference", ref)
	}
	return body, nil
}

func refFixture(t *testing.T) (*fixture, *resourceSources) {
	t.Helper()
	f := newFixture()
	src := &resourceSources{memSources: f.sources, bodies: map[string][]byte{
		"mcp:resource:res_app": []byte("console.log('built');\n"),
		"mcp:resource:res_png": {0x89, 'P', 'N', 'G', 0, 0xff},
	}}
	f.tool.Sources = src
	createSite(t, f)
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: files(indexName, "app.js", "about.html")})
	return f, src
}

// A file named by content_ref over dev's release is the resource's bytes, and
// every other file carries over unchanged; the answer says dev serves it now.
func TestPublish_AContentRefReplacesOneFile(t *testing.T) {
	f, _ := refFixture(t)
	id := stored(f).ID
	before := f.objects.puts[objectFor(t, f, id, "about.html")]
	index := f.objects.puts[objectFor(t, f, id, indexName)]

	out := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: []File{
		{Path: "app.js", ContentRef: "mcp:resource:res_app"},
		{Path: "img/logo.png", ContentRef: " mcp:resource:res_png "},
	}})
	assert.Equal(t, []byte("console.log('built');\n"), f.objects.puts[servedObject(t, f, id, "app.js")])
	assert.Equal(t, []byte{0x89, 'P', 'N', 'G', 0, 0xff}, f.objects.puts[servedObject(t, f, id, "img/logo.png")], "a binary resource is published byte for byte")
	assert.Equal(t, before, f.objects.puts[servedObject(t, f, id, "about.html")])
	assert.Equal(t, index, f.objects.puts[servedObject(t, f, id, indexName)])
	assert.Equal(t, []any{"app.js", "img/logo.png"}, out["from_resources"])
	assert.Equal(t, "dev now serves app.js, img/logo.png to everyone who can open dev.", out["served_note"])
}

// servedObject is where the newest release's tree keeps a file's bytes,
// wherever in its chain the file was written.
func servedObject(t *testing.T, f *fixture, siteID, name string) string {
	t.Helper()
	tree, err := f.store.Tree(context.Background(), f.store.releases[siteID][0].ID, site.TreeOutput)
	require.NoError(t, err)
	for _, file := range tree {
		if file.Path == name {
			return sitesvc.ObjectKey(siteID, file, "")
		}
	}
	t.Fatalf("the release has no %s", name)
	return ""
}

// An entry naming content and content_ref, or content_ref and delete, is
// refused before any resource is read; so is a resource the caller cannot
// read, in the words a missing one is refused in.
func TestPublish_ContentRefRefusals(t *testing.T) {
	f, src := refFixture(t)
	both := refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: []File{{Path: "app.js", Content: new("x"), ContentRef: "mcp:resource:res_app"}}})
	assert.Contains(t, both, `file "app.js": send content or content_ref, not both`)
	gone := refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: []File{{Path: "app.js", Delete: true, ContentRef: "mcp:resource:res_app"}}})
	assert.Contains(t, gone, "send content_ref or delete, not both")
	assert.Zero(t, src.reads, "nothing was read")

	missing := refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: []File{{Path: "app.js", ContentRef: "mcp:resource:res_none"}}})
	assert.Equal(t, `file "app.js": reference mcp:resource:res_none: no managed resource you can read is at that reference`, missing)
	assert.Len(t, f.store.releases[stored(f).ID], 1, "no release was written")
}

// Someone who cannot publish to the site is refused before the resource is
// read, so they learn nothing of it.
func TestPublish_ContentRefIsReadOnlyForAPublisher(t *testing.T) {
	f, src := refFixture(t)
	viewer := ctxAs("viewer@example.com", false, "")
	msg := refusal(t, f, viewer, Input{Command: CmdPublish, Site: siteName, Files: []File{{Path: "app.js", ContentRef: "mcp:resource:res_none"}}})
	assert.Contains(t, msg, "no such site")
	assert.NotContains(t, msg, "res_none")
	assert.Zero(t, src.reads)

	msg = refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Environment: "prod", Files: []File{{Path: "app.js", ContentRef: "mcp:resource:res_app"}}})
	assert.NotContains(t, msg, "res_app")
	assert.Zero(t, src.reads, "a publish aimed at an environment it may not reach reads nothing either")
}

// A deployment with no resource library refuses a content_ref.
func TestPublish_ContentRefNeedsALibrary(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	msg := refusal(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: []File{{Path: "app.js", ContentRef: "mcp:resource:res_app"}}})
	assert.Contains(t, msg, "no managed resources to publish from")
}

func TestWithServedFrom(t *testing.T) {
	assert.Equal(t, "x", withServedFrom("x", nil, site.EnvDev), "no file from a resource, no note")
	out, ok := withServedFrom(map[string]any{"release": 2}, []string{"a.js"}, site.EnvDev).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []string{"a.js"}, out["from_resources"])
	assert.Equal(t, 2, out["release"])
	type pub struct {
		Release int `json:"release"`
	}
	conv, ok := withServedFrom(pub{Release: 3}, []string{"a.js"}, "dev").(map[string]any)
	require.True(t, ok)
	assert.EqualValues(t, 3, conv["release"])
	assert.Equal(t, "x", withServedFrom("x", []string{"a.js"}, "dev"), "an answer that is not an object is left as it is")
}
