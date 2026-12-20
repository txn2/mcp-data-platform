package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// libraryWriter holds several files, sees only those in seen, and records
// each copy and move it is asked for.
type libraryWriter struct {
	*fakeResourceWriter
	files  map[string]*resource.Resource
	hidden map[string]bool
	taken  map[string]bool
	copies []string
	moves  []string
	total  int
}

func newLibraryWriter(n int) *libraryWriter {
	w := &libraryWriter{fakeResourceWriter: &fakeResourceWriter{}, files: map[string]*resource.Resource{}, hidden: map[string]bool{}, taken: map[string]bool{}}
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("r%d", i)
		w.files[id] = &resource.Resource{
			ID: id, Scope: resource.ScopeUser, ScopeID: "user1", Path: "exports/2026-q3", Filename: fmt.Sprintf("orders-%02d.csv", i),
			URI: fmt.Sprintf("mcp://user/user1/exports/2026-q3/orders-%02d.csv", i), SizeBytes: int64(i),
		}
	}
	return w
}

func (w *libraryWriter) Get(_ context.Context, id string, _ resource.Claims) (*resource.Resource, error) {
	for fid, r := range w.files {
		if (fid == id || r.URI == id) && !w.hidden[fid] {
			return r, nil
		}
	}
	return nil, errors.New("not found")
}

func (w *libraryWriter) Locate(_ context.Context, addr toolkit.ResourceAddress, _ resource.Claims) (*resource.Resource, string, error) {
	for id, r := range w.files {
		if r.Filename == addr.Filename && r.Path == addr.Path && !w.hidden[id] {
			return r, r.URI, nil
		}
	}
	return nil, "", nil
}

func (w *libraryWriter) Copy(_ context.Context, id string, to toolkit.ResourceCopy, _ resource.Claims) (*resource.Resource, int, error) {
	src := w.files[id]
	if w.taken[src.Filename] && !to.Replace {
		return nil, 0, errors.New("there is already a file at mcp://user/user1/shared/" + src.Filename + ". Pass if_exists=replace")
	}
	w.copies = append(w.copies, id)
	version := 1
	if w.taken[src.Filename] {
		version = 2
	}
	return &resource.Resource{ID: "copy-" + id, Path: to.Path, Filename: src.Filename, URI: "mcp://user/user1/" + to.Path + "/" + src.Filename}, version, nil
}

func (w *libraryWriter) Move(_ context.Context, id string, to toolkit.ResourceAddress, _ resource.Claims) (*resource.Resource, error) {
	w.moves = append(w.moves, id)
	moved := *w.files[id]
	moved.Path = to.Path
	return &moved, nil
}

func (w *libraryWriter) List(_ context.Context, q toolkit.ResourceQuery, _ resource.Claims) ([]resource.Resource, int, error) {
	w.listQuery = q
	if w.listErr != nil {
		return nil, 0, w.listErr
	}
	all := make([]resource.Resource, 0, len(w.files))
	for i := 1; i <= len(w.files); i++ {
		all = append(all, *w.files[fmt.Sprintf("r%d", i)])
	}
	total := len(all)
	if w.total > 0 {
		total = w.total
	}
	end := min(q.Offset+5, len(all))
	return all[q.Offset:end], total, nil
}

func bulkToolkit(t *testing.T, n int) (*Toolkit, *libraryWriter, *fakeDownloads) {
	t.Helper()
	tk, _, _ := lifecycleToolkit(t)
	w := newLibraryWriter(n)
	tk.resourceWriter = w
	d := &fakeDownloads{}
	tk.SetDownloadLinks(d)
	return tk, w, d
}

func decodeAny[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	require.False(t, res.IsError, errTextOrBody(res))
	var out T
	tc, _ := res.Content[0].(*mcp.TextContent)
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	return out
}

func refsOf(n int) []string {
	refs := make([]string, n)
	for i := range refs {
		refs[i] = fmt.Sprintf("mcp:resource:r%d", i+1)
	}
	return refs
}

// TestBatchCopy: twelve files named by reference are copied in one call, each
// on its own; a file the caller cannot read is skipped and the other eleven
// copied.
func TestBatchCopy(t *testing.T) {
	tk, w, _ := bulkToolkit(t, 12)
	w.hidden["r7"] = true
	out := decodeAny[resourcebatch.Placement](t, callResource(t, tk, manageResourceInput{Action: "copy", References: refsOf(12), Path: "shared"}))
	assert.Equal(t, 12, out.Requested)
	assert.Len(t, out.Applied, 11)
	assert.Len(t, w.copies, 11)
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, "mcp:resource:r7", out.Skipped[0].Reference)
	assert.Contains(t, out.Message, "Copied 11 of 12 files")
	assert.Equal(t, "mcp:resource:r1", out.Applied[0].From)
	assert.Equal(t, "mcp:resource:copy-r1", out.Applied[0].Reference)
}

// TestBatchCopyByFilename: filenames in a folder; a name the target already
// holds is skipped and says so without if_exists, and with replace it is
// written as a new version.
func TestBatchCopyByFilename(t *testing.T) {
	tk, w, _ := bulkToolkit(t, 3)
	w.taken["orders-02.csv"] = true
	in := manageResourceInput{Action: "copy", Folder: "exports/2026-q3", Filenames: []string{"orders-01.csv", "orders-02.csv"}, Path: "shared"}
	out := decodeAny[resourcebatch.Placement](t, callResource(t, tk, in))
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, "orders-02.csv", out.Skipped[0].Filename)
	assert.Contains(t, out.Skipped[0].Reason, "already a file")

	in.IfExists = "replace"
	out = decodeAny[resourcebatch.Placement](t, callResource(t, tk, in))
	assert.Empty(t, out.Skipped)
	require.Len(t, out.Applied, 2)
	assert.Equal(t, 2, out.Applied[1].Version)

	in.Folder = "mcp://user/user1/exports/2026-q3"
	out = decodeAny[resourcebatch.Placement](t, callResource(t, tk, in))
	assert.Len(t, out.Applied, 2, "the folder by its address")
}

func TestBatchMove(t *testing.T) {
	tk, w, _ := bulkToolkit(t, 3)
	out := decodeAny[resourcebatch.Placement](t, callResource(t, tk, manageResourceInput{Action: "move", References: refsOf(3), Path: "archive"}))
	assert.Len(t, out.Applied, 3)
	assert.Equal(t, []string{"r1", "r2", "r3"}, w.moves)
	assert.Contains(t, out.Message, "Moved 3 of 3 files")
}

func TestBatchCopyAndMoveRefusals(t *testing.T) {
	tk, w, _ := bulkToolkit(t, 3)
	over := make([]string, 501)
	for i := range over {
		over[i] = fmt.Sprintf("f%d.csv", i)
	}
	for _, in := range []manageResourceInput{
		{Action: "copy", References: refsOf(2)},
		{Action: "copy", References: refsOf(2), Path: "p", DisplayName: "x"},
		{Action: "copy", References: refsOf(2), Path: "p", IfExists: "nope"},
		{Action: "copy", Filenames: []string{"a.csv"}, Path: "p"},
		{Action: "copy", Folder: "mcp://nowhere/x/", Filenames: []string{"a.csv"}, Path: "p"},
		{Action: "copy", Folder: "f", Filenames: over, Path: "p"},
		{Action: "copy", References: refsOf(2), Reference: "mcp:resource:r1", Path: "p"},
		{Action: "move", References: refsOf(2)},
	} {
		res := callResource(t, tk, in)
		require.True(t, res.IsError, "%+v", in)
		assert.Regexp(t, "Nothing was (copied|moved)", errTextOrBody(res))
	}
	assert.Empty(t, w.copies)
	assert.Empty(t, w.moves)
}

// TestZipLink: a folder, references and filenames each mint one link to a
// zip of the files the caller could download alone; a file the caller cannot
// read is left out and named; a folder over the limit is refused before
// anything is minted.
func TestZipLink(t *testing.T) {
	tk, w, d := bulkToolkit(t, 12)
	out := decodeAny[resourcebatch.ZipLink](t, callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "exports/2026-q3", Expires: "6h"}))
	assert.Equal(t, "2026-q3.zip", out.Name)
	assert.Len(t, out.Files, 12)
	assert.Equal(t, "orders-01.csv", out.Files[0].Entry)
	assert.Empty(t, out.LeftOut)
	assert.NotNil(t, out.LeftOut, "an empty list is [], never null")
	assert.Equal(t, "exports/2026-q3", w.listQuery.Path)
	assert.Equal(t, "user", w.listQuery.Scope)
	assert.Equal(t, resourcedownload.SixHours, d.expires)
	assert.Len(t, d.zip.Files, 12)
	assert.Equal(t, "user1", d.zip.By, "the link records who minted it")
	assert.Contains(t, out.Message, "until expires_at")
	assert.Contains(t, out.Message, "a file added to the folder later is not in it")

	w.hidden["r2"] = true
	out = decodeAny[resourcebatch.ZipLink](t, callResource(t, tk, manageResourceInput{Action: "download_link", References: refsOf(3)}))
	assert.Equal(t, "files.zip", out.Name)
	assert.Len(t, d.zip.Files, 2)
	assert.Equal(t, "user1", d.zip.By)
	require.Len(t, out.LeftOut, 1)
	assert.Equal(t, "mcp:resource:r2", out.LeftOut[0].Reference)
	assert.Contains(t, out.Message, "1 named files were left out")
	assert.Contains(t, out.Message, "first download")

	out = decodeAny[resourcebatch.ZipLink](t, callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "exports/2026-q3", Filenames: []string{"orders-01.csv", "orders-03.csv"}}))
	assert.Equal(t, "2026-q3.zip", out.Name)
	assert.Equal(t, "exports/2026-q3", d.zip.Path)
	assert.Equal(t, resource.ScopeUser, d.zip.Folder.Scope)

	// A folder's zip holds every file at any count (#3153); the minter bounds
	// it by bytes, and its refusal is the answer.
	out = decodeAny[resourcebatch.ZipLink](t, callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "exports/2026-q3"}))
	assert.True(t, d.zip.Whole, "a folder is bounded by bytes, not count")
	assert.Equal(t, 12, out.FileCount)
	d.err = resourcedownload.TooLarge(15<<30, 10<<30, true)
	res := callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "exports/2026-q3"})
	require.True(t, res.IsError)
	assert.Contains(t, errTextOrBody(res), "This folder comes to 15 GB, and a zip can hold up to 10 GB")
}

func TestZipLinkRefusals(t *testing.T) {
	tk, w, _ := bulkToolkit(t, 2)
	w.hidden["r1"], w.hidden["r2"] = true, true
	res := callResource(t, tk, manageResourceInput{Action: "download_link", References: refsOf(2)})
	require.True(t, res.IsError)
	assert.Contains(t, errTextOrBody(res), "none of the files named can be downloaded")

	res = callResource(t, tk, manageResourceInput{Action: "download_link", Filenames: []string{"a.csv"}})
	assert.Contains(t, errTextOrBody(res), "pass folder")
	res = callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "mcp://nowhere/"})
	assert.True(t, res.IsError)
	res = callResource(t, tk, manageResourceInput{Action: "download_link", References: refsOf(2), Reference: "mcp:resource:r1"})
	assert.True(t, res.IsError)

	w.listErr = errors.New("list failed")
	res = callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "x"})
	assert.Contains(t, errTextOrBody(res), "list failed")
	w.listErr = nil
	w.files = map[string]*resource.Resource{}
	res = callResource(t, tk, manageResourceInput{Action: "download_link", Folder: "x"})
	assert.Contains(t, errTextOrBody(res), "no file you can read")

	tk2, _, d2 := bulkToolkit(t, 2)
	d2.err = errors.New("no key")
	res = callResource(t, tk2, manageResourceInput{Action: "download_link", References: refsOf(1)})
	assert.Contains(t, errTextOrBody(res), "no key")
	tk2.downloadLinks = nil
	res = callResource(t, tk2, manageResourceInput{Action: "download_link", References: refsOf(1)})
	assert.Contains(t, errTextOrBody(res), "public_base_url")
}
