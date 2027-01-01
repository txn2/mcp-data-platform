package projectlist

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// opens is a Tree of the projects its reader sees.
type opens map[string]project.Opened

func (o opens) Open(_ context.Context, _ project.Actor, id, _, _ string) (*project.Opened, error) {
	p, ok := o[id]
	if !ok {
		return nil, project.ErrNotFound
	}
	return &p, nil
}

func header(t *testing.T, tree opens, below map[string][]project.Project) (*Header, error) {
	t.Helper()
	l := lister()
	l.Facts = func(context.Context, []string, string) (map[string]Fact, error) {
		return map[string]Fact{
			"prj_harbor": {Parent: "prj_mid", Key: "HAR", Open: 11, Late: 2}, "prj_mid": {Parent: "prj_open", Key: "MID"}, "prj_open": {Key: "STO"},
		}, nil
	}
	return l.Header(context.Background(), project.Actor{Email: priya}, "prj_harbor", tree, func(_ context.Context, ids []string) ([]project.Project, error) {
		out := []project.Project{}
		for _, id := range ids {
			out = append(out, below[id]...)
		}
		return out, nil
	})
}

// The topics of a project are counted for a reader of its discussions (#3597).
func TestHeader_Topics(t *testing.T) {
	tree := opens{"prj_harbor": {Project: project.Project{ID: "prj_harbor", Name: "Harbor Street", Status: "active"}, Chain: []string{"prj_harbor"}, Role: "viewer"}}
	for name, c := range map[string]struct {
		reads   bool
		err     error
		want    *Topics
		refused string
	}{
		"a reader":             {reads: true, want: &Topics{Open: 12, New: 3}},
		"no reader of them":    {},
		"they are not counted": {err: errors.New("the database stopped"), refused: "the database stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			l := lister()
			l.Facts = func(context.Context, []string, string) (map[string]Fact, error) { return map[string]Fact{}, nil }
			l.Topics = func(_ context.Context, who project.Actor, id string) (Topics, bool, error) {
				assert.Equal(t, []string{priya, "prj_harbor"}, []string{who.Email, id})
				return Topics{Open: 12, New: 3}, c.reads, c.err
			}
			got, err := l.Header(context.Background(), project.Actor{Email: priya}, "prj_harbor", tree, func(context.Context, []string) ([]project.Project, error) { return nil, nil })
			if c.refused != "" {
				require.ErrorContains(t, err, c.refused)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, c.want, got.Topics)
		})
	}
}

// The header of a project names the ones above it as far as its reader sees
// them, and the ones right below it.
func TestHeader(t *testing.T) {
	chain := []string{"prj_harbor", "prj_mid", "prj_open"}
	tree := opens{
		"prj_harbor": {Project: project.Project{ID: "prj_harbor", Name: "Harbor Street", ParentID: "prj_mid", Status: "active"}, Chain: chain, Role: "member"},
		"prj_mid":    {Project: project.Project{ID: "prj_mid", Name: "Coast", ParentID: "prj_open", Status: "active"}, Role: "viewer"},
		"prj_open":   {Project: project.Project{ID: "prj_open", Name: "Store openings", Status: "active"}, Role: "lead"},
	}
	below := map[string][]project.Project{
		"prj_harbor": {{ID: "k1", Name: "Fit-out", ParentID: "prj_harbor", Status: "active"}, {ID: "k2", Name: "Permits", ParentID: "prj_harbor", Status: "archived"}},
		"k1":         {{ID: "g1", Name: "Lights", ParentID: "k1", Status: "active"}},
	}
	got, err := header(t, tree, below)
	require.NoError(t, err)
	assert.Equal(t, []Above{{ID: "prj_open", Name: "Store openings"}, {ID: "prj_mid", Name: "Coast"}}, got.Path)
	assert.Equal(t, []project.Ref{{ID: "k1", Name: "Fit-out", Status: "active"}, {ID: "k2", Name: "Permits", Status: "archived"}}, got.SubProjects, "only those right below it")
	assert.Equal(t, 3, got.Height)
	assert.Equal(t, 2, got.Team, "its own team")
	assert.Equal(t, []any{"HAR", 11, 2}, []any{got.Key, got.Open, got.Late})

	delete(tree, "prj_mid")
	got, err = header(t, tree, nil)
	require.NoError(t, err)
	assert.True(t, got.ParentHidden)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "prj_mid", "not even its id")
	assert.NotContains(t, string(raw), "Store openings", "nor what stands above it")
	assert.Contains(t, string(raw), `"sub_projects":[]`)
	assert.Equal(t, 1, got.Height)

	delete(tree, "prj_harbor")
	_, err = header(t, tree, nil)
	require.ErrorIs(t, err, project.ErrNotFound)
}

// Projects that name each other as the one above end the count.
func TestHeader_ACircleEnds(t *testing.T) {
	h := &Header{Height: 1}
	require.NoError(t, h.measure(context.Background(), "a", func(_ context.Context, ids []string) ([]project.Project, error) {
		return []project.Project{{ID: map[string]string{"a": "b", "b": "a"}[ids[0]]}}, nil
	}))
	assert.Equal(t, project.MaxDepth+1, h.Height)
}

// A value is named and compared by what its type holds, and one that the
// reader may not see by nothing.
func TestColumn_DatesNumbersAndHiddenValues(t *testing.T) {
	row := func(v ...attribute.ValueView) *Row { return &Row{groups: plan(attribute.View{Key: "x", Values: v})} }
	day := &Column{Name: "a:plan.x", Type: attribute.TypeDate, Range: true}
	first, second := row(value("1", "1 Dec 2026", "2026-12-01")), row(value("2", "24 Dec 2026", "2026-12-24"))
	assert.Equal(t, []string{"2026-12-24", "2026-12-20.."}, day.values(second, []string{"2026-12-20..", "..2026-12-20", ".."}))
	assert.Equal(t, []string{"2026-12-01", "..2026-12-20"}, day.values(first, []string{"2026-12-20..", "..2026-12-20", ".."}))
	assert.Negative(t, day.compare(*first, *second))

	length := &Column{Name: "a:plan.x", Type: attribute.TypeDuration, Range: true}
	short, long := row(value("1", "45m", "45m")), row(value("2", "2h", "2h"))
	assert.Equal(t, []string{"45m", "..90m"}, length.values(short, []string{"1h..", "..90m", "1..2"}))
	assert.Equal(t, []string{"2h", "1h.."}, length.values(long, []string{"1h..", "..90m", "soon.."}))
	assert.Negative(t, length.compare(*short, *long), "45 minutes is shorter than 2 hours")

	number := &Column{Name: "a:plan.x", Type: attribute.TypeNumber, Range: true}
	nine, ten := row(value("1", "9", json.Number("9"))), row(value("2", "10", json.Number("10")))
	assert.Equal(t, []string{"9", "5..9.5"}, number.values(nine, []string{"5..9.5", "10..20"}))
	assert.Negative(t, number.compare(*nine, *ten), "as numbers, not as text")

	hidden := value("3", "", json.Number("11"))
	hidden.Hidden = true
	assert.Empty(t, number.values(row(hidden), nil))
	assert.Positive(t, number.compare(*row(hidden), *ten), "it stands with those that have none")
	assert.Nil(t, number.values(&Row{}, nil), "a project that does not carry the attribute")
}
