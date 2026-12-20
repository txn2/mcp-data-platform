package linkfilter

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrtool"
)

func TestIDs(t *testing.T) {
	t.Cleanup(func() { Install(nil) })
	ctx := context.Background()

	ids, narrows, err := Filter{}.IDs(ctx, "site")
	require.NoError(t, err)
	assert.False(t, narrows, "no project narrows nothing")
	assert.Nil(t, ids)

	_, narrows, err = Filter{Project: "prj_1"}.IDs(ctx, "site")
	assert.True(t, narrows)
	assert.ErrorIs(t, err, ErrUnavailable, "a deployment with no projects refuses the filter")

	var asked []any
	Install(func(_ context.Context, project, kind string, sub bool) ([]string, error) {
		asked = []any{project, kind, sub}
		if project == "prj_x" {
			return nil, errors.New("no project \"prj_x\" that you are on the team of")
		}
		if project == "prj_empty" {
			return nil, nil
		}
		return []string{"a", "b"}, nil
	})
	ids, narrows, err = Filter{Project: "prj_1", IncludeSubProjects: true}.IDs(ctx, "site")
	require.NoError(t, err)
	assert.True(t, narrows)
	assert.Equal(t, []string{"a", "b"}, ids)
	assert.Equal(t, []any{"prj_1", "site", true}, asked)

	ids, narrows, err = Filter{Project: "prj_empty"}.IDs(ctx, "site")
	require.NoError(t, err)
	assert.True(t, narrows)
	assert.NotNil(t, ids, "a project with nothing linked narrows to an empty, non-nil set")
	assert.Empty(t, ids)

	_, _, err = Filter{Project: "prj_x"}.IDs(ctx, "site")
	assert.EqualError(t, err, "no project \"prj_x\" that you are on the team of")
}

func TestKeep(t *testing.T) {
	assert.True(t, Keep(nil, false, "a"), "no filter keeps every row")
	assert.True(t, Keep([]string{"a"}, true, "a"))
	assert.False(t, Keep([]string{"a"}, true, "b"))
	assert.False(t, Keep([]string{}, true, "a"), "an empty narrowing set keeps nothing")
}

func TestProperties(t *testing.T) {
	p := Properties("update", "sites (list)")
	attributes, _ := p["attributes"].(map[string]any)
	assert.Equal(t, []string{"object", "string"}, attributes["type"])
	assert.Contains(t, attributes["description"], "update: ")
	assert.Contains(t, attributes["description"], "sites (list)")
	for _, k := range []string{"add_group", "remove_group", "clear_values"} {
		assert.Contains(t, p, k)
	}
	project, _ := p["project"].(map[string]any)
	sub, _ := p["include_sub_projects"].(map[string]any)
	assert.Equal(t, "string", project["type"])
	assert.Equal(t, "boolean", sub["type"])
	assert.Contains(t, project["description"], "sites (list)")
}

// TestFilterByAttributes: an attribute filter narrows alone and within a
// project, and is refused where there are no attributes.
func TestFilterByAttributes(t *testing.T) {
	t.Cleanup(func() { Install(nil); InstallAttributes(nil) })
	ctx := context.Background()
	by := Filter{Attributes: json.RawMessage(`{"a.b": "c"}`)}
	_, narrows, err := by.IDs(ctx, KindSite)
	require.ErrorIs(t, err, ErrNoAttributes)
	assert.True(t, narrows)

	found := []string{"x", "y"}
	var failed error
	InstallAttributes(func(_ context.Context, kind string, filter json.RawMessage) ([]string, error) {
		assert.Equal(t, KindSite, kind)
		assert.JSONEq(t, `{"a.b": "c"}`, string(filter))
		return found, failed
	})
	ids, narrows, err := by.IDs(ctx, KindSite)
	require.NoError(t, err)
	assert.True(t, narrows)
	assert.Equal(t, []string{"x", "y"}, ids)

	Install(func(context.Context, string, string, bool) ([]string, error) { return []string{"y", "z"}, nil })
	both := by
	both.Project = "prj"
	ids, _, err = both.IDs(ctx, KindSite)
	require.NoError(t, err)
	assert.Equal(t, []string{"y"}, ids)

	found = nil
	ids, narrows, err = by.IDs(ctx, KindSite)
	require.NoError(t, err)
	assert.True(t, narrows)
	assert.Equal(t, []string{}, ids)
	failed = errors.New("refused")
	_, _, err = by.IDs(ctx, KindSite)
	require.ErrorIs(t, err, failed)
	for _, nothing := range []string{`{}`, `{ }`, `"{}"`, `" "`, `null`} {
		_, narrows, err = Filter{Attributes: json.RawMessage(nothing)}.IDs(ctx, KindSite)
		require.NoError(t, err, nothing)
		assert.False(t, narrows, nothing)
	}
}

// held is attributes that refuse a change to the item "locked".
type held struct{ written []string }

func (*held) Of(_ context.Context, kind, id string) ([]attribute.GroupView, error) {
	return []attribute.GroupView{{Key: kind + "/" + id}}, nil
}

func (h *held) Plan(_ context.Context, kind, id string, in attribute.Edit) (attrtool.Write, error) {
	if id == "locked" {
		return nil, attribute.ErrNotAllowed
	}
	return func(context.Context) error {
		h.written = append(h.written, kind+"/"+id+" "+in.AddGroup+" "+string(in.Attributes))
		return nil
	}, nil
}

// TestItemAttributes: an update's attributes arrive as an object and as a
// string of JSON, are checked first and written when the rest of it is.
func TestItemAttributes(t *testing.T) {
	t.Cleanup(func() { attrtool.Install(nil) })
	ctx := context.Background()
	assert.Equal(t, Held{}, HeldBy(ctx, KindSite, "a"), "no attributes is an empty list")
	for _, nothing := range []string{`{}`, `{"attributes": null}`, `{"attributes": {}}`, `{"attributes": "{}"}`, `{"project": "prj_1"}`} {
		var f Filter
		require.NoError(t, json.Unmarshal([]byte(nothing), &f))
		assert.False(t, f.SetsAttributes(), nothing)
		write, err := f.PlanAttributes(ctx, KindSite, "a")
		require.NoError(t, err)
		require.NoError(t, write(ctx))
	}

	h := &held{}
	attrtool.Install(h)
	assert.Equal(t, Held{{Key: "site/a"}}, HeldBy(ctx, KindSite, "a"))
	for _, form := range []string{`{"b":"c"}`, `"{\"b\":\"c\"}"`} {
		var f Filter
		require.NoError(t, json.Unmarshal([]byte(`{"add_group": "g", "attributes": `+form+`}`), &f))
		assert.True(t, f.SetsAttributes())
		h.written = nil
		write, err := f.PlanAttributes(ctx, KindResource, "a")
		require.NoError(t, err)
		assert.Empty(t, h.written, "checked, not written")
		require.NoError(t, write(ctx))
		assert.Equal(t, []string{"resource/a g " + form}, h.written)
		_, err = f.PlanAttributes(ctx, KindResource, "locked")
		require.ErrorIs(t, err, attribute.ErrNotAllowed)
	}
}
