package projectwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// twoWarehouses is a deployment with a Trino and an S3 connection both
// named warehouse, an application database and an api connection (#2999).
var twoWarehouses = connLister{ //nolint:gochecknoglobals // a fixed fixture
	{Name: "warehouse", Kind: "s3"},
	{Name: "warehouse", Kind: "trino"},
	{Name: "orders-db", Kind: "appdb"},
	{Name: "finance", Kind: "api"},
	{Name: "finance", Kind: "graphql"},
}

func kindUses(sources map[string]string, handlers handlerList) *uses {
	scripts := byID[script.Script]{}
	for id, src := range sources {
		scripts[id] = &script.Script{ID: id, Source: src}
	}
	return &uses{
		handlers: handlers,
		scripts:  scriptGetter{scripts},
		apps:     appStore{byID[application.Application]{"shop": {Name: "shop", Connection: "orders-db"}}},
		conns:    func(context.Context) []connreach.Connection { return twoWarehouses },
		toolKind: func(tool string) string {
			return map[string]string{"trino_query": "trino", "s3_list": "s3"}[tool]
		},
	}
}

func useIDs(t *testing.T, u *uses, work ...project.Item) []string {
	t.Helper()
	got, err := u.Uses(context.Background(), project.Actor{}, work)
	require.NoError(t, err)
	ids := []string{}
	for _, use := range got {
		if use.Kind == project.KindConnection {
			ids = append(ids, use.ID)
		}
	}
	return ids
}

// TestUses_AConnectionIsNamedByTheKindItsCallsReach is the ticket: a
// script calling trino_query on warehouse uses the Trino warehouse, not
// the S3 one of the same name.
func TestUses_AConnectionIsNamedByTheKindItsCallsReach(t *testing.T) {
	auto := project.Item{Kind: project.KindAutomation, ID: "s1"}
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"platform.call trino_query": {`def main():
    return platform.call("trino_query", {"connection": "warehouse", "sql": "SELECT 1"})
`, []string{"trino/warehouse"}},
		"platform.query": {`def main():
    return platform.query("SELECT 1", connection="warehouse")
`, []string{"trino/warehouse"}},
		"s3_list": {`def main():
    return platform.call("s3_list", {"connection": "warehouse"})
`, []string{"s3/warehouse"}},
		"a computed tool lists each": {`def main():
    t = "trino" + "_query"
    return platform.call(t, {"connection": "warehouse"})
`, []string{"s3/warehouse", "trino/warehouse"}},
		"a connection no deployment holds": {`def main():
    return platform.query("SELECT 1", connection="gone")
`, []string{"gone"}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.ElementsMatch(t, c.want, useIDs(t, kindUses(map[string]string{"s1": c.src}, nil), auto))
		})
	}
}

// TestUses_ApplicationAndHandlerConnections: an application's database is
// its appdb connection; a call handler, which names no kind, lists every
// connection of its name.
func TestUses_ApplicationAndHandlerConnections(t *testing.T) {
	handlers := handlerList{{Kind: scripthandler.KindWatch, Type: scripthandler.KindWatch, ScriptID: "s1", Target: "finance list_invoices"}}
	u := kindUses(map[string]string{"s1": "def main():\n    return 1\n"}, handlers)
	assert.ElementsMatch(t, []string{"appdb/orders-db", "api/finance", "graphql/finance"},
		useIDs(t, u, project.Item{Kind: project.KindApplication, ID: "shop"}, project.Item{Kind: project.KindAutomation, ID: "s1"}))
}

// TestConnectionItem_ByKindAndName: the item read opens a connection by
// kind and name, and by name alone for a link made before (#2999).
func TestConnectionItem_ByKindAndName(t *testing.T) {
	it := &items{conns: twoWarehouses}
	ctx, admin := context.Background(), project.Actor{Admin: true}
	got, ok := it.connection(ctx, admin, "trino/warehouse")
	require.True(t, ok)
	assert.Equal(t, "trino", got.Facts["kind"])
	got, ok = it.connection(ctx, admin, "s3/warehouse")
	require.True(t, ok)
	assert.Equal(t, "s3", got.Facts["kind"])
	_, ok = it.connection(ctx, admin, "appdb/warehouse")
	assert.False(t, ok)
	_, ok = it.connection(ctx, admin, "warehouse")
	assert.True(t, ok, "a link by name alone still opens")
}
