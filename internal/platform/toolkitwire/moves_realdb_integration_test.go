//go:build integration

package toolkitwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appmove"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// The toolkit the platform installs applies and takes back no migration on a
// schema whose application another replica is moving (#3584). It is refused
// before a connection to the application's database is opened, so there is none.
func TestPostgresGuard_HoldsTheApplicationOfASchema_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	const owner = "jane@example.com"
	apps := appstore.New(db)
	app := &application.Application{ID: appstore.NewID(), Name: "shop", OwnerEmail: owner, CreatedBy: owner, Environments: []application.Environment{{Name: "prod"}}}
	require.NoError(t, apps.Create(ctx, app))
	require.NoError(t, apps.SetSchema(ctx, app.ID, application.HeldSchema{Connection: "orders", Schema: "shop", AddedBy: owner}))
	multi, err := postgreskit.ParseMultiConfig("orders", map[string]map[string]any{"orders": {
		"host": "127.0.0.1", "port": 9, "database": "d", "user": "u", "sslmode": "disable",
	}})
	require.NoError(t, err)
	kit := postgreskit.NewMulti(multi)
	t.Cleanup(func() { _ = kit.Close() })
	PostgresGuard([]registry.Toolkit{kit}, db, nil, nil)

	_, release, err := appmove.On(advisorylock.New(db)).Hold(ctx, app.ID)
	require.NoError(t, err)
	defer release()
	at := postgreskit.ApplyOptions{Connection: "orders", Schema: "shop"}
	_, err = kit.Apply(ctx, at, nil)
	require.ErrorIs(t, err, application.ErrMoving)
	_, err = kit.Revert(ctx, at, nil, 0)
	require.ErrorIs(t, err, application.ErrMoving)
}
