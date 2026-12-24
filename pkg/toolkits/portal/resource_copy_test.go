package portal

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/foldermove"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

func copyText(t *testing.T, tk *Toolkit, in manageResourceInput) (string, bool) {
	t.Helper()
	res, out, err := tk.handleManageResource(refCtx(""), nil, in)
	require.NoError(t, err)
	if o, ok := out.(resourceOutput); ok {
		return o.Message, res != nil && res.IsError
	}
	text, _ := res.Content[0].(*mcp.TextContent)
	return text.Text, res.IsError
}

func TestCopyAndMoveResource(t *testing.T) {
	tk, w, holds := lifecycleToolkit(t)
	w.version = 1
	in := manageResourceInput{Action: "copy", Reference: "mcp:resource:res1", Path: "photos", Scope: "global", IfExists: "replace"}
	msg, failed := copyText(t, tk, in)
	require.False(t, failed, msg)
	assert.Contains(t, msg, "the original is unchanged")
	assert.NotContains(t, msg, "site")
	assert.Equal(t, "res1", w.gotID)
	assert.True(t, w.copied.Replace)
	assert.Equal(t, "global", w.copied.Scope)

	holds.holds = ResourceHolds{Sites: 1}
	w.version = 3
	msg, _ = copyText(t, tk, in)
	assert.Contains(t, msg, "as version 3")
	assert.Contains(t, msg, "A site serves this folder")

	holds.holds.Sites = 2
	msg, _ = copyText(t, tk, manageResourceInput{Action: "move", Reference: "mcp:resource:res1", Path: "archive"})
	assert.Contains(t, msg, "2 sites serve this folder")
	assert.Equal(t, "archive", w.movedTo.Path)
	holds.returnErr = errors.New("down")
	msg, _ = copyText(t, tk, manageResourceInput{Action: "move", Reference: "mcp:resource:res1", Scope: "global"})
	assert.Contains(t, msg, "could not be checked")
	tk.resourceHolds = nil
	_, failed = copyText(t, tk, in)
	assert.False(t, failed)

	long := strings.Repeat("x", 5000)
	for _, bad := range []manageResourceInput{
		{Action: "copy", Path: "photos"},
		{Action: "copy", Reference: "mcp:resource:res1"},
		{Action: "copy", Reference: "mcp:resource:res1", Path: "p", IfExists: "nope"},
		{Action: "copy", Reference: "mcp:resource:res1", Path: "p", Tags: []string{"Not A Tag"}},
		{Action: "copy", Reference: "mcp:resource:res1", Path: "p", DisplayName: long + "x"},
		{Action: "copy", Reference: "mcp:resource:res1", Path: "p", Index: "nope"},
		{Action: "move", Path: "photos"},
		{Action: "move", Reference: "mcp:resource:res1"},
		{Action: "move", Reference: "mcp:resource:res1", Path: "p", Filename: "x.csv"},
	} {
		_, failed := copyText(t, tk, bad)
		assert.True(t, failed, bad.Action)
	}
	w.createErr = errors.New("refused")
	_, failed = copyText(t, tk, in)
	assert.True(t, failed)
	_, failed = copyText(t, tk, manageResourceInput{Action: "move", Reference: "mcp:resource:res1", Path: "p"})
	assert.True(t, failed)
}

// folderMovingWriter is a writer that also moves whole folders.
type folderMovingWriter struct {
	ResourceWriter
	req   foldermove.Request
	sites foldermove.SiteNames
	err   error
}

func (w *folderMovingWriter) MoveFolderTo(
	_ context.Context, req foldermove.Request, sites foldermove.SiteNames, _ resource.Claims,
) (*foldermove.Answer, error) {
	w.req, w.sites = req, sites
	if w.err != nil {
		return nil, w.err
	}
	return &foldermove.Answer{DryRun: req.DryRun, Files: 2, Folders: 1, Moved: []foldermove.Entry{}}, nil
}

// TestMoveFolder: a move naming a folder and no files moves the folder (#3570).
func TestMoveFolder(t *testing.T) {
	tk, w, _ := lifecycleToolkit(t)
	folders := &folderMovingWriter{ResourceWriter: w}
	tk.SetResourceWriter(folders)
	tk.SetFolderSites(func(context.Context, *resource.Claims, []string) ([]string, int, error) { return nil, 0, nil })
	in := manageResourceInput{Action: "move", Folder: "mcp://persona/sales/drafts/", Scope: "persona", ScopeID: "marketing", DryRun: true}
	msg, failed := copyText(t, tk, in)
	require.False(t, failed, msg)
	assert.Contains(t, msg, "Nothing was moved. The move carries 2 files")
	assert.Equal(t, "drafts", folders.req.To.Path)
	assert.Equal(t, "marketing", folders.req.To.Library.ScopeID)
	assert.NotNil(t, folders.sites)

	folders.err = errors.New("taken")
	msg, failed = copyText(t, tk, in)
	assert.True(t, failed)
	assert.Contains(t, msg, "taken")

	msg, failed = copyText(t, tk, manageResourceInput{Action: "move", Reference: "mcp:resource:res1", Path: "x", DryRun: true})
	assert.True(t, failed)
	assert.Contains(t, msg, "dry_run and confirm are for moving a folder")
}
