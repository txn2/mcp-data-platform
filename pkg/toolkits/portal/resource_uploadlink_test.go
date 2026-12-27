package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourceupload"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// fakeLinks issues a fixed link and keeps what it was asked.
type fakeLinks struct {
	asked resourceupload.IssueRequest
	err   error
}

func (f *fakeLinks) Issue(_ context.Context, in resourceupload.IssueRequest, _ resource.Claims, _ string) (resourceupload.Issued, error) {
	f.asked = in
	return resourceupload.Issued{URL: "https://p.example.com/api/v1/resources/uploads/tok", Method: "PUT", MaxBytes: in.MaxBytes}, f.err
}

func linkInput() manageResourceInput {
	return manageResourceInput{
		Action: resourceActionUploadLink, Filename: "site.zip", Path: "sources", DisplayName: "Site source", Description: "The site's source tree",
		ContentType: "application/zip", SizeBytes: 200 << 20, TTLSeconds: 600,
	}
}

// TestUploadLink: the action checks the address as a create does and hands
// back the link with the curl that uses it; a script's run, a deployment with
// no issuer and a bad address are refused (#2639).
func TestUploadLink(t *testing.T) {
	tk, _ := resourceToolkit(t)
	res := callResource(t, tk, linkInput())
	require.True(t, res.IsError)
	assert.Contains(t, errText(t, res), "cannot issue upload links")

	links := &fakeLinks{}
	tk.SetUploadLinks(links)
	res = callResource(t, tk, linkInput())
	require.False(t, res.IsError, errText(t, res))
	var out map[string]any
	tc, _ := res.Content[0].(*mcp.TextContent)
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	assert.Equal(t, "https://p.example.com/api/v1/resources/uploads/tok", out["upload_url"])
	assert.Contains(t, out["example"], "curl --fail -T 'site.zip'")
	assert.Equal(t, int64(200<<20), links.asked.MaxBytes)
	assert.Equal(t, 10*time.Minute, links.asked.TTL)
	assert.Equal(t, "sources", links.asked.Path)

	for label, in := range map[string]manageResourceInput{
		"no such folder":  {Action: resourceActionUploadLink, Path: "a//b", ContentType: "application/zip", SizeBytes: 1},
		"no content type": {Action: resourceActionUploadLink, Filename: "a.zip", SizeBytes: 1},
		"bad if_exists":   {Action: resourceActionUploadLink, Filename: "a.zip", ContentType: "application/zip", SizeBytes: 1, IfExists: "merge"},
	} {
		assert.True(t, callResource(t, tk, in).IsError, label)
	}
	// #2854: a link may be issued to replace the file at its address, and the
	// choice reaches the issuer; the default and "fail" refuse an overwrite.
	for _, v := range []string{"replace", " replace ", "fail", ""} {
		in := linkInput()
		in.IfExists = v
		res = callResource(t, tk, in)
		require.False(t, res.IsError, "if_exists %q: %s", v, errText(t, res))
		assert.Equal(t, strings.TrimSpace(v), links.asked.IfExists, v)
	}
	links.err = resourceupload.ErrRefused
	res = callResource(t, tk, linkInput())
	assert.True(t, res.IsError)

	// A saved script's run may ask for one to hand an external service (#2844).
	links.err = nil
	script := mcpcontext.WithSource(refCtx(""), mcpcontext.SourceScript)
	res, _, err := tk.handleManageResource(script, nil, linkInput())
	require.NoError(t, err)
	require.False(t, res.IsError, errText(t, res))

	// A link for several files takes no filename; the curl names one in the URL.
	many := linkInput()
	many.Filename, many.MaxFiles = "", 4
	res = callResource(t, tk, many)
	require.False(t, res.IsError, errText(t, res))
	assert.Equal(t, 4, links.asked.MaxFiles)
	assert.Empty(t, links.asked.Filename)
	tc, _ = res.Content[0].(*mcp.TextContent)
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	assert.Contains(t, out["example"], "/report.pdf'")
	assert.Contains(t, uploadMessage(resourceupload.Issued{NameInURL: true}), "followed by /<filename>")
	// No display name or description is needed: each file is named for
	// itself and described as filed through the link (#2844).
	unnamed := linkInput()
	unnamed.DisplayName, unnamed.Description = "", ""
	res = callResource(t, tk, unnamed)
	require.False(t, res.IsError, errText(t, res))
	tooLong := linkInput()
	tooLong.DisplayName = strings.Repeat("x", resource.MaxDisplayNameLen+1)
	assert.True(t, callResource(t, tk, tooLong).IsError, "a display name given is still checked")
	longDesc := linkInput()
	longDesc.Description = strings.Repeat("x", resource.MaxDescriptionLen+1)
	assert.True(t, callResource(t, tk, longDesc).IsError, "a description given is still checked")
	bad := linkInput()
	bad.Filename = "///"
	assert.True(t, callResource(t, tk, bad).IsError, "a filename with nothing left of it")
	assert.Equal(t, "'it'\\''s.zip'", shellQuoted("it's.zip"))
	mux := http.NewServeMux()
	tk.MountUploadLinks(mux) // an issuer with no route of its own mounts nothing
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPut, "/api/v1/resources/uploads/x", http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// portalLinks is an issuer that mounts the portal's link routes.
type portalLinks struct {
	fakeLinks
	mounted bool
}

func (p *portalLinks) MountPortal(*http.ServeMux, resource.ClaimsExtractor) { p.mounted = true }

// TestMountUploadLinkPortal: the portal's link routes are mounted from the
// issuer this toolkit holds when it serves them (#2844), and not otherwise.
func TestMountUploadLinkPortal(t *testing.T) {
	tk, _ := resourceToolkit(t)
	tk.SetUploadLinks(&fakeLinks{})
	tk.MountUploadLinkPortal(http.NewServeMux(), nil)
	p := &portalLinks{}
	tk.SetUploadLinks(p)
	tk.MountUploadLinkPortal(http.NewServeMux(), nil)
	assert.True(t, p.mounted)
}

// TestUploadLink_TypeList: a link for several types needs no content_type,
// hands the list and the name as given to the issuer, and reports the list;
// the curl example states the first type (#3025, #3026).
func TestUploadLink_TypeList(t *testing.T) {
	tk, _ := resourceToolkit(t)
	links := &fakeLinks{}
	tk.SetUploadLinks(links)
	in := linkInput()
	in.Filename, in.ContentType, in.MaxFiles = "", "", 5
	in.ContentTypes = []string{"image/png", "image/svg+xml"}
	res := callResource(t, tk, in)
	require.False(t, res.IsError, errText(t, res))
	assert.Equal(t, []string{"image/png", "image/svg+xml"}, links.asked.ContentTypes)
	assert.Empty(t, links.asked.ContentType)
	var out map[string]any
	tc, _ := res.Content[0].(*mcp.TextContent)
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	assert.Equal(t, []any{"image/png", "image/svg+xml"}, out["content_types"])
	assert.Contains(t, out["example"], "image/png")

	named := linkInput()
	named.Filename = " Site.ZIP "
	res = callResource(t, tk, named)
	require.False(t, res.IsError, errText(t, res))
	assert.Equal(t, "Site.ZIP", links.asked.Filename, "the issuer gets the name as given")

	assert.Equal(t, "application/zip", exampleType(linkInput()))
}
