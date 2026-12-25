//go:build integration

package apicatalogs

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const everything = `string_agg(v, E'\n' ORDER BY v) FROM (SELECT x::text FROM api_catalogs x UNION ALL SELECT x::text FROM api_catalog_specs x
	UNION ALL SELECT x::text FROM api_catalog_spec_watch x UNION ALL SELECT x::text FROM api_catalog_spec_replaced x) all_of_it(v)`

// TestACatalogIsChangedWholeOrNotAtAll_RealDB: at whichever statement the
// database fails, the person is told and nothing of the change is kept.
func TestACatalogIsChangedWholeOrNotAtAll_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id := w.add(t, "Shop", "1", shopV1)
	_, err := w.Replace(ctx, id, "default", Source{Content: shopV2}, sam)
	require.NoError(t, err)
	kept := w.stored(t, "id FROM api_catalog_spec_replaced")
	var stops *testdb.Stops
	w.DB, stops = testdb.Stopping(t, w.dsn)
	state := func() string { return w.stored(t, everything) }

	name := "Web shop"
	t.Run("rename", func(t *testing.T) {
		stops.EachStatement(t, state, func() error { return w.Edit(ctx, id, Edit{Name: &name}, alex) })
	})
	t.Run("copy", func(t *testing.T) {
		stops.EachStatement(t, state, func() error { _, err := w.Copy(ctx, id, Copy{Version: "2"}, alex); return err })
	})
	t.Run("put a text back", func(t *testing.T) {
		stops.EachStatement(t, state, func() error { return w.putAllBack(ctx, kept, sam) })
	})
	assert.Equal(t, "3.1", w.detail(t, id).APIDescriptions[0].Says.Version)
	require.ErrorIs(t, w.putAllBack(ctx, kept, sam), undo.ErrChanged, "only once")

	// The text is stored after the catalog, which goes again without it.
	was, stop := state(), errors.New("stopped")
	w.Write = func(context.Context, string, apicatalog.SpecEntry) error { return stop }
	_, err = w.Add(ctx, New{Name: "Crm", APIDescription: &NewDescription{Source: Source{Content: crmSDL}}}, alex)
	require.ErrorIs(t, err, stop)
	assert.Equal(t, was, state())
}

// TestAPIsThatCannotBeReadAreNotNone_RealDB: whichever part of an answer
// fails, the person is told, and not that there is nothing.
func TestAPIsThatCannotBeReadAreNotNone_RealDB(t *testing.T) {
	ctx, w := context.Background(), newWorld(t)
	id, other := w.add(t, "Shop", "1", shopV1), w.add(t, "Shop", "2", shopV2)
	crm := w.add(t, "Crm", "", crmSDL)
	w.users[id] = []apicatalog.UsingConnection{{Kind: "api", Name: "shop"}}
	w.users[crm] = []apicatalog.UsingConnection{{Kind: "graphql", Name: "crm"}}
	var stops *testdb.Stops
	w.DB, stops = testdb.Stopping(t, w.dsn)
	for name, read := range map[string]func() error{
		"what uses an API":    func() error { _, err := w.UsedBy(ctx, id, "default"); return err },
		"what uses a schema":  func() error { _, err := w.UsedBy(ctx, crm, "default"); return err },
		"what is missing":     func() error { _, err := w.MissingIn(ctx, id, other); return err },
		"what a text changes": func() error { _, err := w.Tell(ctx, Source{Content: shopV2}, id, "default"); return err },
		"whether a name is free": func() error {
			_, err := w.Names(ctx, "Shop", "3", "", "")
			return err
		},
	} {
		stops.EachRead(t, name, read)
	}
	down := errors.New("down")
	w.Connections = func(context.Context) (map[string][]apicatalog.UsingConnection, error) { return nil, down }
	_, err := w.List(ctx, w.asked(t, ""))
	require.ErrorIs(t, err, down)
	_, err = w.UsedBy(ctx, id, "default")
	require.ErrorIs(t, err, down)
	_, err = w.MissingIn(ctx, id, "gone")
	require.Error(t, err)
}
