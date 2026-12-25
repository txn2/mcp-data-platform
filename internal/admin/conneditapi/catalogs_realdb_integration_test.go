//go:build integration

package conneditapi

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestCatalogsForTheAddressComeFirst_RealDB(t *testing.T) {
	ctx, db := context.Background(), testdb.New(t)
	for _, stmt := range []string{
		`INSERT INTO api_catalogs (id, name, version, display_name) VALUES ('bus', 'bus', '1', 'Bus'), ('shop', 'shop', '2', 'Shop'), ('crm', 'crm', '', 'CRM'), ('empty', 'empty', '', 'Empty')`,
		`INSERT INTO api_catalog_specs (catalog_id, spec_name, content, source_kind, spec_format, operation_count) VALUES
			('bus', 'a', 'servers: [{url: https://bus.example.com/v1}]', 'inline', 'openapi', 3),
			('shop', 'a', 'servers: [{url: https://Shop.example.com/v1}]', 'inline', 'openapi', 4), ('shop', 'b', '', 'inline', 'wsdl', 2),
			('crm', 'a', 'type Query { a: String }', 'inline', 'graphql', 1)`,
	} {
		_, err := db.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	got, err := catalogChoices(ctx, db, false, "shop.example.com")
	require.NoError(t, err)
	assert.Equal(t, []CatalogChoice{{ID: "shop", Name: "Shop", Version: "2", Operations: 6, Fits: true}, {ID: "bus", Name: "Bus", Version: "1", Operations: 3}}, got)
	got, err = catalogChoices(ctx, db, true, "")
	require.NoError(t, err)
	assert.Equal(t, []CatalogChoice{{ID: "crm", Name: "CRM", Operations: 1}}, got)
}
