package portal

import (
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// TestManageResourceIndexReachesTheWriter is #2111 at the tool: the writer's
// choice travels with a create and a replacement, and a create says where it
// came from for the operator's rules.
func TestManageResourceIndexReachesTheWriter(t *testing.T) {
	tk, w := resourceToolkit(t)
	in := createInputFor()
	in.Index = "none"
	decodeResourceOutput(t, callResource(t, tk, in))
	assert.Equal(t, "none", w.created.Index)
	assert.Equal(t, "agent", string(w.created.Origin))

	replace := manageResourceInput{
		Action: resourceActionReplace, Reference: "mcp:resource:res1", Content: "a,b\n", Index: "metadata",
	}
	decodeResourceOutput(t, callResource(t, tk, replace))
	assert.Equal(t, "metadata", w.replaced.Index)
}

func TestManageResourceRefusesAnIndexItCannotRead(t *testing.T) {
	tk, w := resourceToolkit(t)
	in := createInputFor()
	in.Index = "partial"
	result := callResource(t, tk, in)
	require.True(t, result.IsError)
	assert.Contains(t, errText(t, result), "index must be one of")
	assert.Empty(t, w.created.Filename, "nothing reaches the writer")
}

func TestManageResourceUpdate(t *testing.T) {
	t.Run("changes only what it names", func(t *testing.T) {
		tk, w := resourceToolkit(t)
		out := decodeResourceOutput(t, callResource(t, tk, manageResourceInput{
			Action: resourceActionUpdate, Reference: "mcp:resource:res1", Index: "none",
		}))
		assert.Equal(t, "res1", w.gotID)
		require.NotNil(t, w.updated.Index)
		assert.Equal(t, "none", *w.updated.Index)
		assert.Nil(t, w.updated.DisplayName)
		assert.Nil(t, w.updated.Description)
		assert.Nil(t, w.updated.Tags)
		assert.Equal(t, "none", out.IndexPolicy)
		assert.Contains(t, out.Message, "list its folder")
	})
	t.Run("names and tags", func(t *testing.T) {
		tk, w := resourceToolkit(t)
		out := decodeResourceOutput(t, callResource(t, tk, manageResourceInput{
			Action: resourceActionUpdate, Reference: "mcp:resource:res1",
			DisplayName: "Audience daily", Description: "One day", Tags: []string{"audience"},
		}))
		require.NotNil(t, w.updated.DisplayName)
		assert.Equal(t, "Audience daily", *w.updated.DisplayName)
		assert.Equal(t, "One day", *w.updated.Description)
		assert.Equal(t, []string{"audience"}, w.updated.Tags)
		assert.Contains(t, out.Message, "contents")
	})
	t.Run("metadata says what search reads", func(t *testing.T) {
		tk, _ := resourceToolkit(t)
		out := decodeResourceOutput(t, callResource(t, tk, manageResourceInput{
			Action: resourceActionUpdate, Reference: "mcp:resource:res1", Index: "metadata",
		}))
		assert.Contains(t, out.Message, "name, description, folder, filename and tags")
	})
	t.Run("a type alone changes the type, with no content", func(t *testing.T) {
		tk, w := resourceToolkit(t)
		decodeResourceOutput(t, callResource(t, tk, manageResourceInput{
			Action: resourceActionUpdate, Reference: "mcp:resource:res1", ContentType: " image/svg+xml ",
		}))
		require.NotNil(t, w.updated.MIMEType)
		assert.Equal(t, "image/svg+xml", *w.updated.MIMEType)
		assert.Nil(t, w.updated.DisplayName)
		assert.Empty(t, w.replacedContent, "no new version of the bytes")
	})
	refusals := map[string]manageResourceInput{
		"nothing to change": {Action: resourceActionUpdate, Reference: "mcp:resource:res1"},
		"no reference":      {Action: resourceActionUpdate, Index: "none"},
		"bad index":         {Action: resourceActionUpdate, Reference: "mcp:resource:res1", Index: "most"},
	}
	for name, in := range refusals {
		t.Run(name, func(t *testing.T) {
			tk, _ := resourceToolkit(t)
			assert.True(t, callResource(t, tk, in).IsError)
		})
	}
	t.Run("a writer refusal is reported", func(t *testing.T) {
		tk, w := resourceToolkit(t)
		w.updateErr = errors.New("you cannot change a file in the global scope")
		result := callResource(t, tk, manageResourceInput{
			Action: resourceActionUpdate, Reference: "mcp:resource:res1", Index: "none",
		})
		require.True(t, result.IsError)
		assert.Contains(t, errText(t, result), "global scope")
	})
}

// When sites show a file is set by create and update (#3253), and an action
// that does not set it says so.
func TestManageResourceTimes(t *testing.T) {
	from, none := "2027-03-01T08:00:00-08:00", ""
	tk, w := resourceToolkit(t)
	at := time.Date(2027, 3, 1, 16, 0, 0, 0, time.UTC)
	w.existing = &resource.Resource{ID: "res1", Filename: "post.json", MIMEType: "application/json", VisibleFrom: &at}
	out := decodeResourceOutput(t, callResource(t, tk, manageResourceInput{
		Action: resourceActionUpdate, Reference: "mcp:resource:res1", VisibleFrom: &from, VisibleUntil: &none,
	}))
	assert.Equal(t, []*string{&from, &none}, []*string{w.updated.VisibleFrom, w.updated.VisibleUntil})
	assert.Equal(t, &at, out.VisibleFrom)
	assert.Nil(t, out.VisibleUntil)

	create := manageResourceInput{
		Action: resourceActionCreate, Filename: "post.json", Path: "posts", DisplayName: "Post", Description: "A post",
		ContentType: "application/json", Content: "{}", VisibleFrom: &from,
	}
	require.False(t, callResource(t, tk, create).IsError)
	assert.Equal(t, &from, w.created.VisibleFrom)
	w.located, create.IfExists = w.existing, ifExistsReplace
	require.False(t, callResource(t, tk, create).IsError)
	assert.Equal(t, &from, w.replaced.VisibleFrom, "a create over the file there sets the time it names")

	for _, in := range []manageResourceInput{
		{Action: resourceActionReplace, Reference: "mcp:resource:res1", Content: "{}", VisibleFrom: &from},
		{Action: resourceActionMove, Reference: "mcp:resource:res1", Path: "posts", VisibleUntil: &none},
		{Action: resourceActionUpdate, Path: "posts", Description: "Posts", VisibleFrom: &from},
	} {
		res := callResource(t, tk, in)
		require.True(t, res.IsError, in.Action)
		assert.Contains(t, errText(t, res), "visible_from")
	}
	assert.Empty(t, w.described)
}

// TestManageResourceDescribesAFolder: an update naming a path and no
// reference sets what the folder holds, which its search entry is matched on.
func TestManageResourceDescribesAFolder(t *testing.T) {
	tk, w := resourceToolkit(t)
	result := callResource(t, tk, manageResourceInput{
		Action: resourceActionUpdate, Path: "pipelines/audience", Scope: "global",
		Description: "Daily audience archive",
	})
	require.False(t, result.IsError, errText(t, result))
	assert.Equal(t, "pipelines/audience", w.describedAddr.Path)
	assert.Equal(t, "global", w.describedAddr.Scope)
	assert.Equal(t, "Daily audience archive", w.described)

	tk, _ = resourceToolkit(t)
	decodeOK := callResource(t, tk, manageResourceInput{Action: resourceActionUpdate, Path: "x", Description: "y"})
	require.False(t, decodeOK.IsError)
	assert.Contains(t, errTextOrBody(decodeOK), `"scope": "user"`, "the caller's own library by default")

	tk, _ = resourceToolkit(t)
	assert.True(t, callResource(t, tk, manageResourceInput{Action: resourceActionUpdate, Path: "x"}).IsError,
		"a folder update with no description changes nothing")

	tk, w = resourceToolkit(t)
	w.describeErr = errors.New("there is no folder")
	assert.True(t, callResource(t, tk, manageResourceInput{Action: resourceActionUpdate, Path: "x", Description: "y"}).IsError)
}

func errTextOrBody(r *mcp.CallToolResult) string {
	if len(r.Content) == 0 {
		return ""
	}
	if tc, ok := r.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}
