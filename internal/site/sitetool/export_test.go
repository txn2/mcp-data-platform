package sitetool

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// memLander files what it is handed in memory, and refuses a name already
// taken as a create-only landing is refused.
type memLander struct {
	filed   map[string][]byte
	checked []toolkit.ResourceDestination
	refuse  error
}

func (l *memLander) CheckResourceDestination(_ context.Context, dest toolkit.ResourceDestination) error {
	l.checked = append(l.checked, dest)
	if l.refuse != nil {
		return l.refuse
	}
	if _, taken := l.filed[dest.Path+"/"+dest.Filename]; taken && dest.CreateOnly {
		return errors.New("A file named " + dest.Filename + " is already in " + dest.Path + ". Choose another name.")
	}
	return nil
}

func (l *memLander) LandResource(_ context.Context, dest toolkit.ResourceDestination, content io.Reader, contentType string) (*toolkit.ResourceLanding, error) {
	body, err := io.ReadAll(content)
	if err != nil {
		return nil, fmt.Errorf("reading the zip: %w", err)
	}
	l.filed[dest.Path+"/"+dest.Filename] = body
	scope := dest.Scope
	if scope == "" {
		scope = string(resource.ScopeUser)
	}
	return &toolkit.ResourceLanding{
		ResourceID: "res_zip", Reference: "mcp:resource:res_zip", URI: "mcp://user/" + dest.Path + "/" + dest.Filename,
		Filename: dest.Filename, Path: dest.Path, Scope: scope, ContentType: contentType, SizeBytes: int64(len(body)), Version: 1, Created: true,
	}, nil
}

type memLinks struct{ minted *resource.Resource }

func (m *memLinks) Mint(_ context.Context, res *resource.Resource, expires string) (resourcedownload.Link, error) {
	m.minted = res
	return resourcedownload.Link{URL: "https://portal.example.com/api/v1/resources/downloads/tok/" + res.Filename, Expires: expires, ExpiresAt: time.Unix(1800000000, 0)}, nil
}

type memServed struct {
	n   int
	err error
}

func (m memServed) CountMounting(context.Context, string, int) (int, error) { return m.n, m.err }

// contentStore is the fixture's store with an environment that serves pages
// made from a content folder (#2955).
type contentStore struct {
	*memStore
	served []site.File
}

func (c contentStore) ServedRender(context.Context, string, string, int) ([]site.File, bool, error) {
	return c.served, c.served != nil, nil
}

func exportFixture(t *testing.T) (*fixture, *memLander) {
	t.Helper()
	f := newFixture()
	lander := &memLander{filed: map[string][]byte{}}
	f.tool.Exports = &Exports{Service: f.tool.Service, Lander: lander}
	createSite(t, f)
	return f, lander
}

var png3093 = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0xff}

func publishMixed(t *testing.T, f *fixture) {
	t.Helper()
	call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: []File{
		{Path: indexName, Content: new("<h1>home</h1>")},
		{Path: "css/site.css", Content: new("body{color:red}")},
		{Path: "img/logo.png", Content: new(base64.StdEncoding.EncodeToString(png3093)), Encoding: "base64"},
		{Path: "fonts/a.woff2", Content: new(base64.StdEncoding.EncodeToString([]byte{'w', 'O', 'F', '2', 0, 1})), Encoding: "base64"},
		{Path: "_redirects", Content: new("/old /new 301\n")},
	}})
}

func unzip(t *testing.T, body []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	out := map[string][]byte{}
	for _, f := range zr.File {
		r, err := f.Open()
		require.NoError(t, err)
		b, err := io.ReadAll(r)
		require.NoError(t, err)
		_ = r.Close()
		out[f.Name] = b
	}
	return out
}

// An export of an environment's release holds its files path for path and
// byte for byte, binary files and its redirect map included, and is filed in
// the caller's library under exports/sites/<site>/ (#3093).
func TestExport_TheZipHoldsTheReleaseByteForByte(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	links := &memLinks{}
	f.tool.Exports.Bind(links, memServed{})

	out := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev})
	assert.Equal(t, "mcp:resource:res_zip", out["reference"])
	assert.EqualValues(t, 1, out["release"])
	assert.Equal(t, true, out["rendered"])
	assert.Equal(t, "https://portal.example.com/api/v1/resources/downloads/tok/marketing-1.zip", out["download_link"])
	assert.Equal(t, "marketing-1.zip", links.minted.Filename)
	assert.Equal(t, false, out["served"])
	assert.Contains(t, out["message"], "Nobody else sees it until you share it.")
	assert.Nil(t, out["left_out"], "a site with no content folder leaves nothing out")

	zipped := unzip(t, lander.filed["exports/sites/marketing/marketing-1.zip"])
	assert.Equal(t, []byte("<h1>home</h1>"), zipped[indexName])
	assert.Equal(t, []byte("body{color:red}"), zipped["css/site.css"])
	assert.Equal(t, png3093, zipped["img/logo.png"])
	assert.Equal(t, []byte{'w', 'O', 'F', '2', 0, 1}, zipped["fonts/a.woff2"])
	assert.Contains(t, string(zipped["_redirects"]), "/old /new 301")
	assert.Len(t, zipped, 5)
	assert.EqualValues(t, 4, out["files"], "files counts the release's files; the redirect map is written back as one")
	assert.True(t, lander.checked[0].CreateOnly, "an export never replaces a file")
	res, ok := out["resource"].(map[string]any)
	require.True(t, ok)
	assert.Contains(t, res["message"], "to export again, give another filename", "#3102")
	assert.NotContains(t, res["message"], "same path again", "never an invitation to the export it refuses (#3102)")
}

// An export names the release by number as well, files the source apart under
// its own default name, and lands where the caller says.
func TestExport_ByNumberAndWhereTheCallerSays(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	rendered := false
	out := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1, Rendered: &rendered})
	assert.Equal(t, false, out["rendered"])
	assert.Contains(t, lander.filed, "exports/sites/marketing/marketing-1-source.zip")
	assert.Nil(t, out["download_link"], "a deployment with no links answers none")

	call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1, Path: "handover", Filename: "docs.zip"})
	assert.Contains(t, lander.filed, "handover/docs.zip")
}

// A rendered release's served pages and its source are two different zips.
func TestExport_RenderedGivesTheOutputAndSourceTheTemplates(t *testing.T) {
	f, lander := exportFixture(t)
	id := stored(f).ID
	f.store.mu.Lock()
	out := site.File{Path: indexName, SHA256: "out", ContentType: "text/html", Size: 9}
	src := site.File{Path: indexName, SHA256: "src", ContentType: "text/html", Size: 20}
	layout := site.File{Path: "_layouts/default.html", SHA256: "lay", ContentType: "text/html", Size: 11}
	f.store.releases[id] = []site.Release{{ID: "rel_1", SiteID: id, Number: 1, Rendered: true, Files: []site.File{out}, SourceFiles: []site.File{src, layout}}}
	f.store.mu.Unlock()
	f.objects.puts[sitesvc.ObjectKey(id, out, "")] = []byte("<h1>x</h1>")
	f.objects.puts[sitesvc.ObjectKey(id, src, "")] = []byte("---\nlayout: default\n---")
	f.objects.puts[sitesvc.ObjectKey(id, layout, "")] = []byte("{{ content }}")

	call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1})
	served := unzip(t, lander.filed["exports/sites/marketing/marketing-1.zip"])
	assert.Equal(t, map[string][]byte{indexName: []byte("<h1>x</h1>")}, served)

	rendered := false
	call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1, Rendered: &rendered})
	source := unzip(t, lander.filed["exports/sites/marketing/marketing-1-source.zip"])
	assert.Equal(t, []byte("{{ content }}"), source["_layouts/default.html"])
	assert.Equal(t, []byte("---\nlayout: default\n---"), source[indexName])
}

// Only someone who can edit the site exports it, and a refusal writes
// nothing; so does a request naming no release, or both ways of naming one.
func TestExport_Refusals(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	viewer := ctxAs("viewer@example.com", false, "")
	assert.Contains(t, refusal(t, f, viewer, Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev}), "no such site")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName}), "names the environment")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev, Release: 1}), "not both")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: "prod"}), "serves no release yet")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: "qa"}), "no such environment")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 9}), "no such release")
	assert.Empty(t, lander.filed, "a refused export files nothing")
	assert.Empty(t, lander.checked, "nor reaches the library")

	call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1})
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1}), "A file named marketing-1.zip is already in exports/sites/marketing. Choose another name.")

	f.store.mu.Lock()
	f.store.releases[stored(f).ID][0].Pruned = true
	f.store.mu.Unlock()
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1, Filename: "again.zip"}), "removed by the daily cleanup")

	f.tool.Exports = nil
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1}), "cannot export")
	f.tool.Exports = &Exports{Service: f.tool.Service}
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1}), "no resource library")
}

// The library's refusal of the destination is the caller's.
func TestExport_TheLibrarysRefusalIsAnswered(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	lander.refuse = errors.New("you cannot write to the global folder")
	assert.Contains(t, refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1, Scope: "global"}), "cannot write to the global folder")
	assert.Equal(t, "global", lander.checked[0].Scope)
}

// Pages made from a content folder are not part of a release: the answer
// names the folder and the pages the environment serves from it (#3093).
func TestExport_ContentPagesAreLeftOutAndNamed(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	f.store.mu.Lock()
	stored(f).Media = []site.Mount{{Prefix: "/news/", Folder: "sites/acme/posts", Content: true}, {Prefix: "/media/", Folder: "sites/acme/media"}}
	f.store.mu.Unlock()
	f.tool.Service.Store = contentStore{memStore: f.store, served: []site.File{{Path: indexName}, {Path: "news/a/index.html"}, {Path: "news/b/index.html"}}}
	f.tool.Exports.Bind(nil, memServed{n: 1})

	out := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev})
	left, ok := out["left_out"].(map[string]any)
	require.True(t, ok, "%v", out)
	assert.Equal(t, []any{"sites/acme/posts"}, left["content_folders"])
	assert.EqualValues(t, 2, left["pages"])
	assert.Equal(t, []any{"news/a/index.html", "news/b/index.html"}, left["paths"])
	assert.Equal(t, "Pages made from the content folder sites/acme/posts are not part of a release, so they are not in the zip.", left["note"])
	zipped := unzip(t, lander.filed["exports/sites/marketing/marketing-1.zip"])
	assert.NotContains(t, zipped, "news/a/index.html")

	assert.Equal(t, true, out["served"], "a zip filed in a folder a site serves says so")
	assert.Contains(t, out["message"], "A site serves this folder")
	assert.NotContains(t, out["message"], "Nobody else sees it")

	// An environment with a folder of its own names that one (#3162).
	f.store.mu.Lock()
	stored(f).Environment(site.EnvDev).Media = []site.Mount{{Prefix: "/news/", Folder: "sites/acme/posts-dev", Content: true}}
	f.store.mu.Unlock()
	own, ok := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev, Filename: "own.zip"})["left_out"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"sites/acme/posts-dev"}, own["content_folders"])
	assert.Equal(t, []string{"sites/acme/posts", "sites/acme/posts-dev"}, contentFolders(stored(f), ""), "with no environment, every one")
	f.store.mu.Lock()
	stored(f).Environment(site.EnvDev).Media[0].Content = false
	f.store.mu.Unlock()
	none := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev, Filename: "none.zip"})
	assert.Nil(t, none["left_out"], "an environment serving files has no pages to leave out")
	f.store.mu.Lock()
	stored(f).Environment(site.EnvDev).Media = nil
	f.store.mu.Unlock()

	rendered := false
	src := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1, Rendered: &rendered})
	srcLeft, ok := src["left_out"].(map[string]any)
	require.True(t, ok)
	assert.EqualValues(t, 0, srcLeft["pages"], "the source names the folder, not the pages")
	assert.Equal(t, []any{}, srcLeft["paths"])
}

// A failed check of the folder, and a failed link, are said, not hidden.
func TestExport_WhatCouldNotBeCheckedIsSaid(t *testing.T) {
	f, _ := exportFixture(t)
	publishMixed(t, f)
	f.tool.Exports.Bind(failingLinks{}, memServed{err: errors.New("db down")})
	out := call(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1})
	assert.Contains(t, out["message"], "Whether a site serves this folder could not be checked.")
	assert.Contains(t, out["message"], "No download link: "+resourcedownload.ErrUnavailable.Error())
	assert.Nil(t, out["download_link"])
}

type failingLinks struct{}

func (failingLinks) Mint(context.Context, *resource.Resource, string) (resourcedownload.Link, error) {
	return resourcedownload.Link{}, resourcedownload.ErrUnavailable
}

// A zip that cannot be read whole is not filed.
func TestExport_AFileThatCannotBeReadFilesNothing(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	f.tool.Service.Objects = brokenObjects{f.objects}
	msg := refusal(t, f, admin(), Input{Command: CmdExport, Site: siteName, Release: 1})
	assert.Contains(t, msg, "was not filed")
	assert.NotContains(t, msg, "bucket unreachable", "the store's own error is logged, not answered")
	assert.Empty(t, lander.filed)
}

type brokenObjects struct{ *memObjects }

func (brokenObjects) GetObject(context.Context, string, string) (body []byte, contentType string, err error) {
	return nil, "", errors.New("bucket unreachable")
}

// The default destination is the caller's own library, one folder per site.
func TestDestination(t *testing.T) {
	d := Destination("acme-docs", 298, ExportRequest{Rendered: true})
	assert.Equal(t, "exports/sites/acme-docs", d.Path)
	assert.Equal(t, "acme-docs-298.zip", d.Filename)
	assert.Empty(t, d.Scope)
	assert.True(t, d.CreateOnly)
	assert.Equal(t, "Release 298 of acme-docs", d.DisplayName)
	src := Destination("acme-docs", 298, ExportRequest{Path: " ", Filename: ""})
	assert.Equal(t, "acme-docs-298-source.zip", src.Filename)
	assert.Contains(t, src.Description, "source files")
}

// runOf is a script run of a version author saved, of a script owner has. The
// run carries the owner's address and acts for the author.
func runOf(owner, author string) context.Context {
	return middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserID: "script:nightly", UserEmail: owner, OnBehalfOfEmail: author, PersonaName: "analyst", Source: middleware.SourceScript,
	})
}

// TestExport_AScriptRunExportsAsItsAuthor holds #3744: a run files the zip, with
// no link that works for whoever holds it, and the site's rule is asked about
// the author of the script's version, never about the owner whose address the
// run carries.
func TestExport_AScriptRunExportsAsItsAuthor(t *testing.T) {
	const author, other = "author@example.com", "other@example.com"
	f, lander := exportFixture(t)
	publishMixed(t, f)
	f.tool.Exports.Bind(&memLinks{}, memServed{})
	call(t, f, admin(), Input{Command: CmdGrant, Site: siteName, Email: author, Level: site.LevelManage})
	in := Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev}

	out := call(t, f, runOf(other, author), in)
	assert.Equal(t, "mcp:resource:res_zip", out["reference"])
	assert.NotContains(t, out, "download_link")
	assert.NotContains(t, out, "download_link_expires_at")
	assert.NotContains(t, out["message"], "download_link")
	assert.Equal(t, png3093, unzip(t, lander.filed["exports/sites/marketing/marketing-1.zip"])["img/logo.png"])

	in.Filename = "again.zip"
	hidden := refusal(t, f, runOf(author, other), in)
	in.Site = "nowhere"
	assert.Equal(t, refusal(t, f, runOf(author, other), in), hidden, "a site the author may not see answers as one that does not exist")
	assert.Len(t, lander.filed, 1)
	assert.Len(t, lander.checked, 1, "the library is not asked about a site that is not shown")
}

// TestExport_ALibraryTheAuthorMayNotWriteToRefusesARun: the library's own rule
// refuses the run, in its words, and no zip is kept.
func TestExport_ALibraryTheAuthorMayNotWriteToRefusesARun(t *testing.T) {
	f, lander := exportFixture(t)
	publishMixed(t, f)
	lander.refuse = errors.New("you cannot write to the global folder")
	msg := refusal(t, f, runOf("other@example.com", adminEmail), Input{Command: CmdExport, Site: siteName, Environment: site.EnvDev, Scope: "global"})
	assert.Contains(t, msg, "you cannot write to the global folder")
	assert.Empty(t, lander.filed)
}
