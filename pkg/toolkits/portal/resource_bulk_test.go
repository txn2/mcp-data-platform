package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/resourcebatch"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// batchWriter is a library of files by id: Get and Locate answer only the
// files the caller may see (hidden lists the rest), and Delete refuses the
// ones in readOnly, as the real writer refuses a file the caller can read but
// not change.
type batchWriter struct {
	*fakeResourceWriter
	files    map[string]*resource.Resource
	hidden   map[string]bool
	readOnly map[string]bool
	deleted  []string
}

func (b *batchWriter) visible(id string) *resource.Resource {
	if f := b.files[id]; f != nil && !b.hidden[id] {
		return f
	}
	return nil
}

func (b *batchWriter) Get(_ context.Context, id string, _ resource.Claims) (*resource.Resource, error) {
	for fid, f := range b.files {
		if f.URI == id {
			id = fid
		}
	}
	if f := b.visible(id); f != nil {
		return f, nil
	}
	return nil, fmt.Errorf("there is no managed resource %q you can see", id)
}

func (b *batchWriter) Locate(_ context.Context, addr toolkit.ResourceAddress, _ resource.Claims) (*resource.Resource, string, error) {
	for id, f := range b.files {
		if f.Path == addr.Path && f.Filename == addr.Filename && string(f.Scope) == orUserScope(addr.Scope) {
			return b.visible(id), f.URI, nil
		}
	}
	return nil, "mcp://" + addr.Path + "/" + addr.Filename, nil
}

func (b *batchWriter) Delete(_ context.Context, id string, _ resource.Claims) (*resource.Resource, error) {
	if b.readOnly[id] {
		return nil, errors.New("you cannot delete a file in your persona's library")
	}
	b.deleted, b.deletedID = append(b.deleted, id), id
	return b.files[id], nil
}

// idHolds counts what points at each file by id.
type idHolds map[string]ResourceHolds

func (h idHolds) ResourceHolds(_ context.Context, id string) (ResourceHolds, error) {
	return h[id], nil
}

func batchToolkit(t *testing.T) (*Toolkit, *batchWriter, idHolds) {
	t.Helper()
	tk, w := resourceToolkit(t)
	b := &batchWriter{fakeResourceWriter: w, files: map[string]*resource.Resource{}, hidden: map[string]bool{}, readOnly: map[string]bool{}}
	for i, name := range []string{"a.csv", "b.csv", "c.csv"} {
		id := fmt.Sprintf("res%d", i+1)
		b.files[id] = &resource.Resource{ID: id, Scope: resource.ScopeUser, ScopeID: "user1", Path: "exports", Filename: name, URI: "mcp://user/user1/exports/" + name}
	}
	tk.SetResourceWriter(b)
	h := idHolds{}
	tk.SetResourceHolds(h)
	return tk, b, h
}

func decodeBatch(t *testing.T, result *mcp.CallToolResult) resourceBatchDeleteOutput {
	t.Helper()
	require.False(t, result.IsError, "call failed: %s", errText(t, result))
	tc, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	var out resourceBatchDeleteOutput
	require.NoError(t, json.Unmarshal([]byte(tc.Text), &out))
	return out
}

// One call naming three files in a folder, one of which is not there, deletes
// two and lists the third as skipped (#3081).
func TestBatchDeleteByFilenames(t *testing.T) {
	tk, b, _ := batchToolkit(t)
	tk.SetLibrary(&fakeLibrary{}, 30*24*time.Hour)
	out := decodeBatch(t, callResource(t, tk, manageResourceInput{
		Action: resourceActionDelete, Path: "exports", Filenames: []string{"a.csv", "b.csv", "gone.csv", "a.csv"},
	}))
	assert.Equal(t, 3, out.Requested, "a name given twice is one file")
	require.Len(t, out.Applied, 2)
	assert.Equal(t, "mcp:resource:res1", out.Applied[0].Reference)
	assert.Equal(t, []string{"res1", "res2"}, b.deleted)
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, resourceSkipped{Filename: "gone.csv", Reason: resourcebatch.NotVisible}, out.Skipped[0])
	assert.Contains(t, out.Message, "Deleted 2 of 3 files")
	assert.NotNil(t, out.PurgeAt)
}

// A file another person keeps private is skipped in exactly the words a name
// that is not there gets, and it is not deleted.
func TestBatchDeleteNeverRevealsAFileTheCallerCannotSee(t *testing.T) {
	tk, b, _ := batchToolkit(t)
	b.hidden["res3"] = true
	tk.SetLibrary(&fakeLibrary{}, 30*24*time.Hour)
	out := decodeBatch(t, callResource(t, tk, manageResourceInput{
		Action: resourceActionDelete, References: []string{"mcp:resource:res3", "mcp:resource:nothing", "mcp://user/user1/exports/c.csv"},
	}))
	require.Len(t, out.Skipped, 3)
	for _, s := range out.Skipped {
		assert.Equal(t, resourcebatch.NotVisible, s.Reason, s.Reference)
	}
	assert.Empty(t, out.Applied)
	assert.Nil(t, out.PurgeAt, "nothing went to Trash")
	assert.Empty(t, b.deleted)
}

// A file something points at is skipped with the reason a single delete gives,
// the others go; with force every file goes and each says what it broke.
func TestBatchDeleteSkipsAHeldFileUnlessForced(t *testing.T) {
	tk, b, h := batchToolkit(t)
	h["res2"] = ResourceHolds{Assets: 1}
	refs := []string{"mcp:resource:res1", "mcp:resource:res2", "mcp://user/user1/exports/c.csv"}
	out := decodeBatch(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, References: refs}))
	require.Len(t, out.Skipped, 1)
	assert.Equal(t, "mcp:resource:res2", out.Skipped[0].Reference)
	assert.Contains(t, out.Skipped[0].Reason, "1 asset references this file")
	require.NotNil(t, out.Skipped[0].Holds)
	assert.Equal(t, []string{"res1", "res3"}, b.deleted)

	b.deleted = nil
	out = decodeBatch(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, References: []string{"mcp:resource:res2"}, Force: true}))
	require.Len(t, out.Applied, 1)
	require.NotNil(t, out.Applied[0].Holds)
	assert.Equal(t, 1, out.Applied[0].Holds.Assets)
	assert.Contains(t, out.Message, "1 were forced past what still pointed at them")
}

// Permission is decided per file: a file the caller can read but not change is
// skipped with the writer's refusal, and the rest go.
func TestBatchDeleteDecidesPermissionPerFile(t *testing.T) {
	tk, b, _ := batchToolkit(t)
	b.readOnly["res1"] = true
	out := decodeBatch(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, References: []string{"mcp:resource:res1", "mcp:resource:res2"}}))
	require.Len(t, out.Skipped, 1)
	assert.Contains(t, out.Skipped[0].Reason, "you cannot delete a file")
	assert.Equal(t, []string{"res2"}, b.deleted)
}

func TestBatchDeleteRefusesWhatItCannotDo(t *testing.T) {
	tk, b, _ := batchToolkit(t)
	over := make([]string, resourcebatch.Max+1)
	for i := range over {
		over[i] = fmt.Sprintf("f%d.csv", i)
	}
	for name, in := range map[string]manageResourceInput{
		"over the limit":          {Filenames: over, Path: "exports"},
		"both lists":              {References: []string{"mcp:resource:res1"}, Filenames: []string{"a.csv"}},
		"a list and one file":     {References: []string{"mcp:resource:res1"}, Reference: "mcp:resource:res2"},
		"only empty names":        {Filenames: []string{" ", ""}},
		"a list and one filename": {Filenames: []string{"a.csv"}, Filename: "b.csv"},
	} {
		in.Action = resourceActionDelete
		result := callResource(t, tk, in)
		require.True(t, result.IsError, name)
		assert.Contains(t, errText(t, result), "Nothing was deleted", name)
	}
	assert.Empty(t, b.deleted)
}

func TestBatchDeleteNamesAnEntryThatIsNoReference(t *testing.T) {
	tk, _, _ := batchToolkit(t)
	out := decodeBatch(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, References: []string{"mcp:asset:a1", "mcp://user/user1/exports/"}}))
	require.Len(t, out.Skipped, 2)
	assert.Contains(t, out.Skipped[0].Reason, "managed resources only")
	assert.Contains(t, out.Skipped[1].Reason, "is not a reference this platform issues, nor a file's mcp:// address")
}

// A delete that cannot establish what depends on a file skips that file and
// says so, rather than deleting it.
func TestBatchDeleteSkipsWhatItCannotCheck(t *testing.T) {
	tk, b, _ := batchToolkit(t)
	tk.SetResourceHolds(nil)
	out := decodeBatch(t, callResource(t, tk, manageResourceInput{Action: resourceActionDelete, References: []string{"mcp:resource:res1"}}))
	require.Len(t, out.Skipped, 1)
	assert.Contains(t, out.Skipped[0].Reason, "cannot establish what depends on a managed resource")
	assert.Empty(t, b.deleted)
}
