//go:build integration

package connsave

import (
	"context"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestThePlatformsOwnDatabaseIsNotAnApplications_RealDB(t *testing.T) {
	db, dsn := testdb.NewWithDSN(t)
	var name string
	require.NoError(t, db.QueryRow(`SELECT current_database()`).Scan(&name))
	at, err := url.Parse(dsn)
	require.NoError(t, err)
	password, _ := at.User.Password()
	config := map[string]any{
		"host": at.Hostname(), "port": at.Port(), "database": name, "user": at.User.Username(), "password": password, "sslmode": "disable",
	}
	out, err := service(saved{}).Try(context.Background(), "appdb", "shop", config, db)
	require.NoError(t, err)
	assert.Equal(t, Down, out.State)
	assert.Contains(t, out.Error, "platform's own database")

	config["database"] = "postgres"
	out, err = service(saved{}).Try(context.Background(), "appdb", "shop", config, db)
	require.NoError(t, err)
	assert.NotContains(t, out.Error, "platform's own database", "another database of the same server")

	config["password"] = "not-the-password"
	out, err = service(saved{}).Try(context.Background(), "appdb", "shop", config, db)
	require.NoError(t, err)
	assert.NotContains(t, out.Error, "not-the-password")
}
