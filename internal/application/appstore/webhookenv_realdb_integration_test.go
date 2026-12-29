//go:build integration

package appstore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Removing an environment removes the webhook handlers of the application's
// scripts that run in it, and only those (#3255).
func TestRealDB_RemovingAnEnvironmentRemovesOnlyItsWebhookHandlers(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s, scripts, events := New(db), scriptstore.New(db), scriptevents.NewStore(db)
	app := &application.Application{
		Name: "shop", OwnerEmail: owner, CreatedBy: owner,
		Environments: []application.Environment{{Name: "dev"}, {Name: "qa"}, {Name: "prod"}},
	}
	require.NoError(t, s.Create(ctx, app))
	api := newScript(ctx, t, scripts, "shop-api")
	loose := newScript(ctx, t, scripts, "loose")
	require.NoError(t, s.AddPart(ctx, app.ID, application.Part{Kind: application.KindScript, ID: api.ID, AddedBy: owner}))
	add := func(scriptID, env string) scriptevents.Handler {
		t.Helper()
		h, _, err := events.AddHandler(ctx, scriptevents.NewHandler{ScriptID: scriptID, Source: "orders", Environment: env, Actor: owner})
		require.NoError(t, err)
		return h
	}
	dev, qa, last := add(api.ID, "dev"), add(api.ID, "qa"), add(api.ID, "")
	other := add(loose.ID, "qa")

	require.NoError(t, s.RemoveEnvironment(ctx, app.ID, "qa"))
	_, err := events.HandlerByID(ctx, qa.ID)
	require.ErrorIs(t, err, scriptevents.ErrHandlerNotFound, "qa's handler goes with qa")
	for _, h := range []scriptevents.Handler{dev, last, other} {
		_, err := events.HandlerByID(ctx, h.ID)
		assert.NoError(t, err, "handler %s in %q stays", h.ID, h.Environment)
	}
}
