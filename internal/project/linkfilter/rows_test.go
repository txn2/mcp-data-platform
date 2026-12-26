package linkfilter

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
)

func TestRows(t *testing.T) {
	t.Cleanup(func() { InstallRows(nil) })
	got, err := Rows(context.Background(), KindApplication, []string{"shop"})
	require.NoError(t, err)
	assert.Empty(t, got, "a deployment with no projects")

	InstallRows(func(_ context.Context, kind string, ids []string) (map[string]Row, error) {
		return map[string]Row{ids[0]: {Projects: []project.Ref{{ID: "prj_1", Name: kind}}}}, nil
	})
	got, err = Rows(context.Background(), KindApplication, []string{"shop"})
	require.NoError(t, err)
	assert.Equal(t, KindApplication, got["shop"].Projects[0].Name)
}

func TestRowAttributes(t *testing.T) {
	value := func(text string, hidden bool) attribute.ValueView {
		return attribute.ValueView{Text: text, Hidden: hidden}
	}
	got := RowAttributes([]attribute.GroupView{{Key: "place", Attributes: []attribute.View{
		{Key: "region", Label: "Region", ShowInLists: true, Values: []attribute.ValueView{value("North", false), value("secret-connection", true)}},
		{Key: "note", Label: "Note", Values: []attribute.ValueView{value("not for lists", false)}},
		{Key: "code", Label: "Code", ShowInLists: true},
	}}})
	assert.Equal(t, []RowAttribute{{Filter: "attr.place.region", Label: "Region", Values: []string{"North"}}}, got)
}
