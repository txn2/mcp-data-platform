package portal

import (
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
