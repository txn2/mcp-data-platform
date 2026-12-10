package linkfilter

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	p := Properties("sites (list)")
	project, _ := p["project"].(map[string]any)
	sub, _ := p["include_sub_projects"].(map[string]any)
	assert.Equal(t, "string", project["type"])
	assert.Equal(t, "boolean", sub["type"])
	assert.Contains(t, project["description"], "sites (list)")
}
