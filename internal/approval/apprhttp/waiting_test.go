package apprhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func asked(a persona.PortalAccess) *http.Request {
	return httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), a), http.MethodGet, waiting.Route, http.NoBody)
}

// TestWaitingSource_ShowsNothingItsPageWouldNotServe covers an external
// person, refused every approvals route, a caller with no address and no
// actor: nothing is read for them, or the database that is not there would
// fail.
func TestWaitingSource_ShowsNothingItsPageWouldNotServe(t *testing.T) {
	source := func(a *approval.Actor) waiting.Source {
		return WaitingSource(Config{Service: &approval.Service{}, Actor: func(*http.Request) *approval.Actor { return a }, Lists: &apprlist.Lists{}})
	}
	ext := (&persona.Persona{Name: "client-a", External: true}).PortalPermissions(nil)
	for name, ask := range map[string]struct {
		source waiting.Source
		access persona.PortalAccess
	}{
		"external":   {source(&approval.Actor{Email: "sam@example.com"}), ext},
		"no actor":   {source(nil), persona.FullPortalAccess()},
		"no address": {source(&approval.Actor{Persona: "finance"}), persona.FullPortalAccess()},
		"no queue":   {WaitingSource(Config{}), persona.FullPortalAccess()},
	} {
		got, err := ask.source.Waiting(asked(ask.access), &access.User{}, waiting.DefaultLimit)
		require.NoError(t, err, name)
		assert.Equal(t, waiting.Found{}, got, name)
	}
}
