package linkfilter

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// ofStores is the filter for who opens Stores, with North below it, and Web.
func ofStores(t *testing.T) *Projects {
	t.Helper()
	stores, north, web := project.Ref{ID: "p1", Name: "Stores"}, project.Ref{ID: "p2", Name: "North"}, project.Ref{ID: "p3", Name: "Web"}
	InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{stores, north}, {north}, {web}}, nil
	})
	t.Cleanup(func() { InstallTrees(nil) })
	p, err := ProjectsOf(t.Context(), KindAsset, "id")
	require.NoError(t, err)
	return p
}

// A list held in memory files an item under the values the same list in the
// database would.
func TestTheValuesOfAnItemInMemory(t *testing.T) {
	p := ofStores(t)
	assert.Equal(t, []string{"p1", "p2", "p3"}, p.IDs())
	for name, tc := range map[string]struct{ in, want []string }{
		"in the project itself":       {[]string{"p1"}, []string{"p1", "only:p1"}},
		"in one below it":             {[]string{"p2"}, []string{"p1", "p2"}},
		"in two":                      {[]string{"p2", "p3"}, []string{"p1", "p2", "p3"}},
		"in one nothing is below":     {[]string{"p3"}, []string{"p3"}},
		"in none":                     {nil, []string{InNone}},
		"in one the caller is not on": {[]string{"hidden"}, []string{InNone}},
	} {
		refs := make([]project.Ref, 0, len(tc.in))
		for _, id := range tc.in {
			refs = append(refs, project.Ref{ID: id})
		}
		assert.Equal(t, tc.want, p.ValuesOf(refs), name)
	}
}

func TestTheFilterInWords(t *testing.T) {
	p := ofStores(t)
	for value, want := range map[string]string{
		"p1": "Stores", "only:p1": "Only Stores itself", "p3": "Web", InNone: "Not in a project", "hidden": "hidden", "only:hidden": "only:hidden",
	} {
		assert.Equal(t, want, p.Label(value), value)
	}
}

func TestKeepDropsAFilterOfNothing(t *testing.T) {
	p := ofStores(t)
	req := listquery.Request{Filters: map[string][]string{ProjectFilter: {"hidden", "only:hidden"}, "tag": {"x"}}}
	assert.True(t, p.Keep(&req))
	assert.Equal(t, map[string][]string{"tag": {"x"}}, req.Filters, "the list is not narrowed to nothing")
}

// Without projects a list has no filter by them, and a failing read of them is
// not a person without projects.
func TestWithoutProjects(t *testing.T) {
	p, err := ProjectsOf(t.Context(), KindAsset, "id")
	require.NoError(t, err)
	assert.Empty(t, p.IDs())
	values, err := p.Count(t.Context(), nil, listquery.SQL{}, listquery.Request{})
	require.NoError(t, err)
	assert.Equal(t, []listquery.Value{}, values)

	t.Cleanup(func() { InstallTrees(nil) })
	away := errors.New("the database is away")
	InstallTrees(func(context.Context) ([][]project.Ref, error) { return nil, away })
	_, err = ProjectsOf(t.Context(), KindAsset, "id")
	require.ErrorIs(t, err, away)
}

func TestAnAttributeFilterWithoutAttributes(t *testing.T) {
	_, narrows, err := AttributedIDs(t.Context(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?attr=place.region:is:North", http.NoBody), KindAsset)
	var refused *listquery.RefusedError
	require.ErrorAs(t, err, &refused, "the list is not shown as if it held every item")
	assert.True(t, narrows)
	assert.Equal(t, ErrNoAttributes.Error(), refused.Msg)
}

func TestItemsOfAReader(t *testing.T) {
	got, err := Items(t.Context(), KindAsset, []string{"a"})
	require.NoError(t, err)
	assert.Equal(t, map[string]project.Item{}, got, "nothing is open where nobody can say so")

	t.Cleanup(func() { InstallItems(nil) })
	var asked [][]string
	InstallItems(func(_ context.Context, kind string, ids []string) (map[string]project.Item, error) {
		asked = append(asked, append([]string{kind}, ids...))
		return map[string]project.Item{"a": {ID: "a", Name: "Orders"}}, nil
	})
	got, err = Items(t.Context(), KindAsset, []string{"a", "closed"})
	require.NoError(t, err)
	assert.Equal(t, map[string]project.Item{"a": {ID: "a", Name: "Orders"}}, got)
	_, err = Items(t.Context(), KindAsset, nil)
	require.NoError(t, err)
	assert.Equal(t, [][]string{{KindAsset, "a", "closed"}}, asked, "a list without rows asks nothing")
}
