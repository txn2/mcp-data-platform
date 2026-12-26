package resourcebatch

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/zipout"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// library is a folder of n files the caller sees, by id and by filename, and
// lists five at a time.
type library struct {
	*finder
	files   []resource.Resource
	total   int
	listErr error
	asked   toolkit.ResourceQuery
	placed  []string
}

func newLibrary(n int) *library {
	l := &library{finder: &finder{seen: map[string]*resource.Resource{}}}
	for i := 1; i <= n; i++ {
		l.files = append(l.files, resource.Resource{
			ID: fmt.Sprintf("r%d", i), Scope: resource.ScopeUser, ScopeID: "u1", Path: "exports/2026-q3",
			Filename: fmt.Sprintf("orders-%02d.csv", i), URI: fmt.Sprintf("mcp://user/u1/exports/2026-q3/orders-%02d.csv", i), SizeBytes: int64(i),
		})
	}
	for i := range l.files {
		l.seen[l.files[i].ID], l.seen[l.files[i].Filename] = &l.files[i], &l.files[i]
	}
	return l
}

func (l *library) List(_ context.Context, q toolkit.ResourceQuery, _ resource.Claims) ([]resource.Resource, int, error) {
	l.asked = q
	if l.listErr != nil {
		return nil, 0, l.listErr
	}
	total := len(l.files)
	if l.total > 0 {
		total = l.total
	}
	return l.files[q.Offset:min(q.Offset+5, len(l.files))], total, nil
}

func refs(ids ...string) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = "mcp:resource:" + id
	}
	return out
}

var claims = resource.Claims{Sub: "u1"}

// Copy files a copy of a file, refusing r3's name as taken and writing r2's
// onto a file already there as version 2.
func (l *library) Copy(_ context.Context, id string, to toolkit.ResourceCopy, _ resource.Claims) (*resource.Resource, int, error) {
	src := l.seen[id]
	if id == "r3" {
		return nil, 0, errors.New("there is already a file at mcp://user/u1/" + to.Path + "/" + src.Filename)
	}
	l.placed = append(l.placed, id)
	version := 1
	if id == "r2" {
		version = 2
	}
	return &resource.Resource{ID: "copy-" + id, Filename: src.Filename, URI: "mcp://user/u1/" + to.Path + "/" + src.Filename, IndexPolicy: "none"}, version, nil
}

func (l *library) Move(_ context.Context, id string, to toolkit.ResourceAddress, _ resource.Claims) (*resource.Resource, error) {
	l.placed = append(l.placed, id)
	moved := *l.seen[id]
	moved.Path = to.Path
	return &moved, nil
}

func placer(l *library) Placer {
	return Placer{Writer: l, ParseRef: parseRef, Tables: func(_ context.Context, id string, version int) []string {
		return []string{fmt.Sprintf("%s reads version %d.", id, version)}
	}}
}

// TestCopyPlacesEachFileOnItsOwn: each file named is copied by its own call;
// one the caller cannot see and one the copy refuses are skipped with the
// reason; a copy onto a file already there says its version and what the
// tables over it did.
func TestCopyPlacesEachFileOnItsOwn(t *testing.T) {
	l := newLibrary(4)
	p := placer(l)
	to := toolkit.ResourceCopy{Path: "shared"}
	out, refusal := p.Copy(context.Background(), claims, Request{References: refs("r1", "r2", "r3", "gone")}, to)
	require.Empty(t, refusal)
	assert.Equal(t, []string{"r1", "r2"}, l.placed)
	assert.Equal(t, "copy", out.Action)
	assert.Equal(t, 4, out.Requested)
	require.Len(t, out.Applied, 2)
	assert.Equal(t, Placed{From: "mcp:resource:r1", ResourceID: "copy-r1", Reference: "mcp:resource:copy-r1", URI: "mcp://user/u1/shared/orders-01.csv", Filename: "orders-01.csv", IndexPolicy: "none"}, out.Applied[0])
	assert.Equal(t, 2, out.Applied[1].Version)
	assert.Equal(t, []string{"copy-r2 reads version 2."}, out.Applied[1].TableChanges)
	assert.Equal(t, []Skipped{
		{Reference: "mcp:resource:r3", Reason: "there is already a file at mcp://user/u1/shared/orders-03.csv"},
		{Reference: "mcp:resource:gone", Reason: NotVisible},
	}, out.Skipped)
	assert.Equal(t, "Copied 2 of 4 files, each as its own call would be. 2 skipped; each skipped file says why.", out.Message)

	out, refusal = p.Copy(context.Background(), claims, Request{Filenames: []string{"orders-01.csv"}, Folder: "mcp://user/u1/exports/2026-q3"}, to)
	require.Empty(t, refusal)
	assert.Len(t, out.Applied, 1)
	assert.Equal(t, toolkit.ResourceAddress{Scope: "user", ScopeID: "u1", Path: "exports/2026-q3", Filename: "orders-01.csv"}, l.finder.asked)
}

func TestMove(t *testing.T) {
	l := newLibrary(2)
	out, refusal := placer(l).Move(context.Background(), claims, Request{References: refs("r1", "r2")}, toolkit.ResourceAddress{Path: "archive"})
	require.Empty(t, refusal)
	assert.Equal(t, "move", out.Action)
	assert.Equal(t, []string{"r1", "r2"}, l.placed)
	assert.Empty(t, out.Applied[0].TableChanges, "a move is no new version")
	assert.Contains(t, out.Message, "Moved 2 of 2 files")
}

func TestPlacerRefusals(t *testing.T) {
	l := newLibrary(1)
	p := placer(l)
	for _, req := range []Request{
		{Filenames: []string{"a.csv"}},
		{Filenames: []string{"a.csv"}, Folder: "mcp://nowhere/x/"},
		{References: refs("r1"), Single: true},
		{},
	} {
		_, refusal := p.Move(context.Background(), claims, req, toolkit.ResourceAddress{Path: "p"})
		assert.Contains(t, refusal, "Nothing was moved", "%+v", req)
	}
	for _, to := range []toolkit.ResourceCopy{{}, {Path: "p", DisplayName: "x"}} {
		_, refusal := p.Copy(context.Background(), claims, Request{References: refs("r1")}, to)
		assert.Contains(t, refusal, "Nothing was copied")
	}
	_, refusal := p.Move(context.Background(), claims, Request{References: refs("r1")}, toolkit.ResourceAddress{})
	assert.Contains(t, refusal, "name where the files go")
	assert.Empty(t, l.placed)
	assert.False(t, Request{}.Several())
	assert.True(t, Request{Filenames: []string{"a"}}.Several())
}

// TestSelectZip: a folder, references and filenames each make one zip of the
// files the caller could download alone; a file the caller cannot read is
// left out and named; a folder over the limit is refused.
func TestSelectZip(t *testing.T) {
	l := newLibrary(12)
	lookup := Lookup{Finder: l, ParseRef: parseRef}
	sel, refusal := SelectZip(context.Background(), claims, lookup, l, Request{Folder: "exports/2026-q3/"})
	require.Empty(t, refusal)
	assert.Len(t, sel.Files, 12)
	assert.Equal(t, "2026-q3", sel.Name)
	assert.Equal(t, resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "u1"}, sel.Folder)
	assert.Equal(t, toolkit.ResourceQuery{Scope: "user", Path: "exports/2026-q3", Offset: 10}, l.asked, "paged to the end, in the caller's own library")
	assert.NotNil(t, sel.LeftOut)

	sel, refusal = SelectZip(context.Background(), claims, lookup, l, Request{References: refs("r1", "nope", "r2")})
	require.Empty(t, refusal)
	assert.Equal(t, "files", sel.Name)
	assert.Len(t, sel.Files, 2)
	assert.Equal(t, []Skipped{{Reference: "mcp:resource:nope", Reason: NotVisible}}, sel.LeftOut)

	sel, refusal = SelectZip(context.Background(), claims, lookup, l, Request{Folder: "exports/2026-q3", Filenames: []string{"orders-01.csv", "orders-03.csv"}})
	require.Empty(t, refusal)
	assert.Equal(t, "2026-q3", sel.Name)
	assert.Equal(t, "exports/2026-q3", sel.Path)
	assert.Equal(t, resource.ScopeUser, sel.Folder.Scope)
}

func TestSelectZipRefusals(t *testing.T) {
	l := newLibrary(2)
	lookup := Lookup{Finder: l, ParseRef: parseRef}
	for req, want := range map[*Request]string{
		{References: refs("x", "y")}:           "none of the files named can be downloaded, so there is no zip: mcp:resource:x: " + NotVisible,
		{Filenames: []string{"a.csv"}}:         "pass folder",
		{Folder: "mcp://nowhere/"}:             "neither a path nor",
		{References: refs("r1"), Single: true}: "Nothing was zipped",
	} {
		_, refusal := SelectZip(context.Background(), claims, lookup, l, *req)
		assert.Contains(t, refusal, want, "%+v", *req)
	}
	l.total, l.listErr = 0, errors.New("list failed")
	_, refusal := SelectZip(context.Background(), claims, lookup, l, Request{Folder: "x"})
	assert.Equal(t, "list failed", refusal)
	l.listErr, l.files = nil, nil
	_, refusal = SelectZip(context.Background(), claims, lookup, l, Request{Folder: "x"})
	assert.Contains(t, refusal, "no file you can read")
}

// TestZipAnswer: each file is named by its reference and its entry in the
// zip, and the message says how long the link works and what was left out.
func TestZipAnswer(t *testing.T) {
	l := newLibrary(2)
	sel := Zipped{Name: "2026-q3", Folder: resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "u1"}, Path: "exports", LeftOut: []Skipped{}}
	for i := range l.files {
		sel.Files = append(sel.Files, &l.files[i])
	}
	out := sel.Answer(resourcedownload.Link{URL: "https://p.example.com/z", Expires: resourcedownload.SixHours})
	assert.Equal(t, "2026-q3.zip", out.Name)
	assert.Equal(t, ZipFile{Reference: "mcp:resource:r1", Filename: "orders-01.csv", Entry: "2026-q3/orders-01.csv", SizeBytes: 1}, out.Files[0])
	assert.Contains(t, out.Message, "until expires_at")
	assert.NotContains(t, out.Message, "left out")

	sel.LeftOut = []Skipped{{Filename: "b.csv", Reason: NotVisible}}
	out = sel.Answer(resourcedownload.Link{Expires: "single_download"})
	assert.Contains(t, out.Message, "first download")
	assert.Contains(t, out.Message, "1 named files were left out")
	assert.Equal(t, resource.ScopeFilter{}, libraryOf(nil))
	assert.Equal(t, "files", folderName("/"))
}

// TestZipAnswerOfAWholeFolder: a folder of more files than the answer names
// counts and sizes every file and names the first MaxZipFilesListed (#3153).
func TestZipAnswerOfAWholeFolder(t *testing.T) {
	l := newLibrary(MaxZipFilesListed + 20)
	sel, refusal := SelectZip(context.Background(), claims, Lookup{Finder: l, ParseRef: parseRef}, l, Request{Folder: "exports/2026-q3"})
	require.Empty(t, refusal)
	assert.True(t, sel.Whole, "a folder is bounded by bytes, not count")
	out := sel.Answer(resourcedownload.Link{Expires: resourcedownload.SixHours})
	assert.Equal(t, MaxZipFilesListed+20, out.FileCount)
	assert.Len(t, out.Files, MaxZipFilesListed)
	assert.Equal(t, int64((MaxZipFilesListed+20)*(MaxZipFilesListed+21)/2), out.TotalBytes)
	assert.Contains(t, out.Message, "these 70 files (2.4 KB)")
	assert.Contains(t, out.Message, "files names the first 50; manage_resource action=list on the folder lists every one")
}

// TestZipOfAFolderPastTheFileBound: a folder holding more files than a zip
// holds is refused naming its count, as the portal's folder zip is.
func TestZipOfAFolderPastTheFileBound(t *testing.T) {
	l := newLibrary(zipout.MaxFolderFiles + 1)
	_, refusal := SelectZip(context.Background(), claims, Lookup{Finder: l, ParseRef: parseRef}, l, Request{Folder: "exports/2026-q3"})
	assert.Contains(t, refusal, "can include up to 100,000 files in folders")
	assert.Contains(t, refusal, "100001")
}
