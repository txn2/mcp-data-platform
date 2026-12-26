package projectwire

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/script"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// summaries answers source summaries from a table, as the store does
// without ever reading a source's auth.
type summaries map[string]whsource.Summary

func (s summaries) Summaries(_ context.Context, names []string, _ time.Time) (map[string]whsource.Summary, error) {
	out := map[string]whsource.Summary{}
	for _, n := range names {
		if v, ok := s[n]; ok {
			out[n] = v
		}
	}
	return out, nil
}

func (s summaries) AllSummaries(context.Context, time.Time) ([]whsource.Summary, error) {
	out := make([]whsource.Summary, 0, len(s))
	for _, v := range s {
		out = append(out, v)
	}
	return out, nil
}

type handlerList []scripthandler.Handler

func (l handlerList) List(_ context.Context, f scripthandler.Filter) ([]scripthandler.Handler, int, error) {
	out := []scripthandler.Handler{}
	for _, h := range l {
		if (f.ScriptIDs == nil || slices.Contains(f.ScriptIDs, h.ScriptID)) && (len(f.Types) == 0 || slices.Contains(f.Types, h.Type)) &&
			strings.Contains(h.Target, f.Search) {
			out = append(out, h)
		}
	}
	return out, len(out), nil
}

type datasets map[string]*catalog.Dataset

// Current answers a retired entry with its live one where reach allows it, and
// without its description where it does not, as catalogcopies does.
func (d datasets) Current(_ context.Context, ref catalog.Ref, reach func(string) bool) (*catalog.Dataset, *semantic.RetiredCopy, error) {
	ds, ok := d[ref.String()]
	switch {
	case !ok:
		return nil, nil, errGone
	case ds.RemovedAt == nil:
		return ds, nil, nil
	case reach(ordersRef):
		return d[ordersRef], &semantic.RetiredCopy{LiveReference: ordersRef}, nil
	}
	return &catalog.Dataset{Name: ds.Name}, &semantic.RetiredCopy{Withheld: true}, nil
}

type tablesRead map[string][]string

func (t tablesRead) TablesRead(context.Context, []string) (map[string][]string, error) { return t, nil }

const ordersRef = "mcp:dataset:(trino,warehouse,hive.sales.orders)"

func sourcesResolver() *items {
	it := resolver()
	last := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	it.webhooks = summaries{"orders-hook": {Name: "orders-hook", Input: whsource.InputIMAP, Enabled: true, EventsLastDay: 42, LastEventAt: &last, EveryMinutes: 60}}
	it.handlers = handlerList{
		{Kind: scripthandler.KindWebhook, Type: scripthandler.KindWebhook, ScriptID: "s1", ScriptName: "file-orders", Target: "orders-hook"},
		{Kind: scripthandler.KindWatch, Type: scripthandler.KindWatch, ScriptID: "s1", ScriptName: "file-orders", Target: "finance list_invoices"},
	}
	ref, _ := catalog.ParseRef(ordersRef)
	it.catalog = datasets{ref.String(): {Name: "orders", Aspects: catalog.Aspects{Description: "Every order", Owners: []catalog.Owner{{Owner: "sales@example.com"}}}}}
	return it
}

// A source's summary reaches an administrator and the team of a project it
// is linked to, never anyone else, and carries no part of its auth.
func TestItems_WebhookSourceSummary(t *testing.T) {
	it := sourcesResolver()
	ctx := context.Background()
	member := project.Actor{Email: "sam@example.com", Personas: []string{"web-team"}}

	_, ok := it.one(ctx, member, project.KindWebhookSource, "orders-hook")
	assert.False(t, ok, "outside a project's links, a source is an administrator's")

	got, ok := it.one(project.WithLinked(ctx), member, project.KindWebhookSource, "orders-hook")
	require.True(t, ok)
	assert.Empty(t, got.Path, "only an administrator opens a source")
	assert.Equal(t, "imap", got.Facts["input"])
	assert.Equal(t, whsource.HealthHealthy, got.Facts["status"])
	assert.Equal(t, int64(42), got.Facts["events_last_day"])
	assert.Equal(t, []string{"file-orders"}, got.Facts["automations"])
	assert.Equal(t, "one file per hour, containing all received messages and their attachments", got.Facts["keeps"])

	got, ok = it.one(ctx, project.Actor{Admin: true}, project.KindWebhookSource, "orders-hook")
	require.True(t, ok)
	assert.Equal(t, "/portal/admin/webhooks/orders-hook", got.Path)

	_, ok = it.one(ctx, project.Actor{Admin: true}, project.KindWebhookSource, "missing")
	assert.False(t, ok)

	assert.Len(t, it.webhookSources(ctx, project.Actor{Admin: true}), 1)
	assert.Empty(t, it.webhookSources(ctx, member), "nobody but an administrator picks a source to link")
}

// TestWhatASourceKeepsInWords (#3326).
func TestWhatASourceKeepsInWords(t *testing.T) {
	assert.Equal(t, "one file per 15 minutes, containing all received events", keeps(&whsource.Summary{Input: whsource.InputHTTP, EveryMinutes: 15}))
	assert.Equal(t, "one file per hour, containing all form submissions", keeps(&whsource.Summary{Input: whsource.InputForm, EveryMinutes: 60}))
}

// A source's files are named only to a reader of the library they are kept in.
func TestItems_WebhookSourceFiles(t *testing.T) {
	it := sourcesResolver()
	it.adminPersona = "admin"
	ctx := project.WithLinked(context.Background())
	files := func(a project.Actor) any {
		got, ok := it.one(ctx, a, project.KindWebhookSource, "orders-hook")
		require.True(t, ok)
		return got.Facts["files"]
	}
	member := project.Actor{Email: "sam@example.com", Personas: []string{"web-team"}}
	assert.Nil(t, files(member), "the administrator library is an administrator's")
	assert.Equal(t, "/resources/lib/admin/webhooks/orders-hook", files(project.Actor{Admin: true}))

	it.webhooks = summaries{"orders-hook": {Name: "orders-hook", Enabled: true, Persona: "web-team"}}
	assert.Equal(t, "/resources/lib/web-team/webhooks/orders-hook", files(member))
	assert.Nil(t, files(project.Actor{Email: "lee@example.com", Personas: []string{"sales"}}), "another persona's library")
}

// A table is named to a reader whose persona reaches its connection.
func TestItems_Dataset(t *testing.T) {
	it := sourcesResolver()
	ctx := context.Background()
	got, ok := it.one(ctx, project.Actor{Email: "sam@example.com"}, project.KindDataset, ordersRef)
	require.True(t, ok, "the resolver's connection lister reaches warehouse")
	assert.Equal(t, "orders", got.Name)
	assert.Equal(t, "Every order", got.Facts[factDescription])
	assert.Equal(t, []string{"sales@example.com"}, got.Facts["owners"])
	assert.Equal(t, "hive.sales.orders", got.Facts["path"])
	assert.Contains(t, got.Path, "/portal/knowledge/catalog?ref=mcp%3Adataset%3A")

	_, ok = it.one(ctx, project.Actor{Email: "sam@example.com"}, project.KindDataset, "mcp:dataset:(trino,elsewhere,a.b.c)")
	assert.False(t, ok, "a connection the reader does not reach")
	_, ok = it.one(ctx, project.Actor{Admin: true}, project.KindDataset, "not a reference")
	assert.False(t, ok)
}

// What linked work uses comes from its handlers, its source, its runs'
// lineage and an application's parts.
func TestUses_FromWhatThePlatformRecords(t *testing.T) {
	it := sourcesResolver()
	u := &uses{
		handlers: it.handlers,
		scripts: scriptGetter{byID[script.Script]{
			"s1": {ID: "s1", Source: `def main():
    return platform.query(connection="crm", sql="SELECT 1")
`},
			"s2": {ID: "s2", Source: "def main():\n    return 1\n"},
		}},
		apps: appStore{byID[application.Application]{"shop": {
			Name: "shop", Connection: "orders-db",
			Parts: []application.Part{{Kind: application.KindSource, ID: "shop-hook"}, {Kind: application.KindScript, ID: "s2"}},
		}}},
		lineage: tablesRead{"s1": {ordersRef}},
	}
	got, err := u.Uses(context.Background(), project.Actor{}, []project.Item{
		{Kind: project.KindAutomation, ID: "s1"}, {Kind: project.KindApplication, ID: "shop"}, {Kind: project.KindSite, ID: "web"},
	})
	require.NoError(t, err)
	byKey := map[string][]project.ItemRef{}
	for _, use := range got {
		byKey[use.Kind+"/"+use.ID] = use.By
	}
	automation := []project.ItemRef{{Kind: project.KindAutomation, ID: "s1"}}
	app := []project.ItemRef{{Kind: project.KindApplication, ID: "shop"}}
	assert.Equal(t, map[string][]project.ItemRef{
		"webhook_source/orders-hook": automation,
		"connection/finance":         automation,
		"connection/crm":             automation,
		"dataset/" + ordersRef:       automation,
		"connection/orders-db":       app,
		"webhook_source/shop-hook":   app,
	}, byKey)

	none, err := u.Uses(context.Background(), project.Actor{}, []project.Item{{Kind: project.KindSite, ID: "web"}})
	require.NoError(t, err)
	assert.Empty(t, none)
}

// TestItems_RetiredTable: a project's retired table shows its live entry's
// description to a reader who reaches it, and no description to one who does
// not (#3039).
func TestItems_RetiredTable(t *testing.T) {
	const retiredRef = "mcp:dataset:(trino,analytics,hive.sales.orders)"
	it := sourcesResolver()
	gone := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	it.catalog = datasets{
		ordersRef:  {Name: "orders", Aspects: catalog.Aspects{Description: "Every order"}},
		retiredRef: {Name: "orders", RemovedAt: &gone, Aspects: catalog.Aspects{Description: "Old words"}},
	}
	both := connLister{{Name: "warehouse", Kind: "trino"}, {Name: "analytics", Kind: "trino"}}
	for name, tc := range map[string]struct {
		conns connLister
		want  string
	}{
		"reaches the live entry": {both, "Every order"},
		"does not reach it":      {both[1:], ""},
	} {
		t.Run(name, func(t *testing.T) {
			it.conns = tc.conns
			got, ok := it.one(context.Background(), project.Actor{Email: "sam@example.com"}, project.KindDataset, retiredRef)
			require.True(t, ok)
			assert.Equal(t, tc.want, got.Facts["description"])
			assert.Equal(t, "analytics", got.Facts["connection"])
		})
	}
}

// The connections a source names are kept by its text: another text is read,
// and a source that names none is kept as such.
func TestConnectionsNamed_KeptByTheText(t *testing.T) {
	source := "def main():\n    return platform.query(connection=\"crm\", sql=\"SELECT 1\")\n"
	want := []namedConnection{{name: "crm", via: []string{scriptrun.CapabilityQuery}}}
	assert.Equal(t, want, connectionsNamed(source))
	assert.Equal(t, want, connectionsNamed(source))
	assert.Equal(t, "erp", connectionsNamed(strings.ReplaceAll(source, "crm", "erp"))[0].name)
	assert.Empty(t, connectionsNamed("def main():\n    return 1\n"))
}
