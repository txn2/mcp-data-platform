package settingswire

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/settingchecks"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	adminapi "github.com/txn2/mcp-data-platform/pkg/admin"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// bots is an API toolkit that serves the connection "bot".
type bots struct{ registry.Toolkit }

func (bots) Kind() string    { return "api" }
func (bots) Name() string    { return "api" }
func (bots) Tools() []string { return nil }
func (bots) ListConnections() []toolkit.ConnectionDetail {
	return []toolkit.ConnectionDetail{{Name: "bot"}}
}

// The sections of Settings are found on the mux itself and among the routes of
// the admin API, which is one route of it.
func TestTheRoutesOfTheAdminAPIAreFound(t *testing.T) {
	api := adminapi.NewHandler(adminapi.Deps{Config: &platform.Config{}}, func(next http.Handler) http.Handler { return next })
	mux := http.NewServeMux()
	mux.Handle("/api/v1/admin/", api)
	mux.HandleFunc("GET /api/v1/admin/settings/sites", func(http.ResponseWriter, *http.Request) {})
	serves := serving(mux)
	for path, want := range map[string]bool{
		"/api/v1/admin/settings/sites": true,
		"/api/v1/admin/system/info":    true,
		"/api/v1/admin/settings/none":  false,
		"/elsewhere":                   false,
	} {
		assert.Equal(t, want, serves(path), path)
	}
}

func TestAConnectionThereIsNotIsToldFromOneThatFailed(t *testing.T) {
	reg := registry.NewRegistry()
	require.NoError(t, reg.Register(bots{}))
	refused := errors.New("invalid_auth")
	waiting := &secretref.WaitingError{}
	ask := chats(reg, func(_ context.Context, _, connection string) ([]notification.ChatTarget, error) {
		if connection == "waits" {
			return nil, waiting
		}
		return nil, refused
	})
	for connection, want := range map[string]error{"bot": refused, "waits": waiting, "never": settingchecks.ErrNoConnection} {
		_, err := ask(t.Context(), "slack", connection)
		require.ErrorIs(t, err, want, connection)
	}
	_, err := buckets(reg)(t.Context(), "never")
	assert.ErrorIs(t, err, settingchecks.ErrNoConnection)
}
