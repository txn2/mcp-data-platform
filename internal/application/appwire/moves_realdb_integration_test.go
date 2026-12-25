//go:build integration

package appwire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appmove"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// The service the platform runs with makes no move of an application that
// another replica is moving (#3584).
func TestRealDB_TheServiceHoldsWhatItMoves(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	const owner = "jane@example.com"
	app := &application.Application{ID: appstore.NewID(), Name: "shop", OwnerEmail: owner, CreatedBy: owner, Environments: []application.Environment{{Name: "prod"}}}
	require.NoError(t, appstore.New(db).Create(ctx, app))
	svc, admin := Service(Deps{DB: db}), application.Actor{Email: owner, Admin: true}

	_, release, err := appmove.On(advisorylock.New(db)).Hold(ctx, app.ID)
	require.NoError(t, err)
	_, err = svc.Release(ctx, admin, "shop", "")
	require.ErrorIs(t, err, application.ErrMoving)
	release()
	_, err = svc.Release(ctx, admin, "shop", "")
	require.NoError(t, err)
}
