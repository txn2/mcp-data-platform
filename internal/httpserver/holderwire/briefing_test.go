package holderwire

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/notices"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// TestBriefing: a session is told the requests that wait on its person by name,
// as their Inbox lists them. What waits on a group, and what is no request, is
// not told, and a person of an external persona is told of none.
func TestBriefing(t *testing.T) {
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	on := waitson.On{People: []string{"ann@example.com"}, Why: waitson.Handed}
	source := func(kind string, found waiting.Found) waiting.Source {
		return waiting.From(kind, func(r *http.Request, who *access.User, _ int) (waiting.Found, error) {
			assert.Equal(t, "ann@example.com", who.Email)
			assert.Equal(t, who, access.GetUser(r.Context()))
			if !portalperm.Admits(r.Context(), http.MethodGet, "/api/v1/portal/approvals/{id}") {
				return waiting.Found{}, nil
			}
			return found, nil
		})
	}
	list := waiting.New()
	list.Add(
		source(waiting.KindApproval, waiting.Found{
			Total: 2,
			Entries: []waiting.Entry{
				{Kind: waiting.KindApproval, ID: "apr_2", Title: "Release 7 of store-finder to prod", AskedBy: "sam@example.com", Since: at.Add(time.Hour), Link: "/portal/approvals/apr_2", WaitsOn: &on},
				{Kind: waiting.KindApproval, ID: "apr_1", Since: at.Add(-time.Hour), Link: "/portal/approvals/apr_1", WaitsOn: &on},
			},
			Queues: []waiting.Queue{{Name: "administrators", Total: 1, Entries: []waiting.Entry{{ID: "apr_group"}}}},
		}),
		source(waiting.KindAccessRequest, waiting.Found{Total: 1, Entries: []waiting.Entry{{Kind: waiting.KindAccessRequest, ID: "ar_1", Since: at, Link: "/portal/assets/a1"}}}),
		waiting.From(waiting.KindMention, func(*http.Request, *access.User, int) (waiting.Found, error) {
			t.Error("mentions are no requests")
			return waiting.Found{}, nil
		}),
	)
	allowed := persona.FullPortalAccess()
	brief := Briefing(list, func(*access.User) persona.PortalAccess { return allowed }, "https://platform.example.com/")
	pc := &middleware.PlatformContext{UserEmail: "ann@example.com"}
	got, total, err := brief(context.Background(), pc, 2)
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	require.Len(t, got, 2)
	assert.Equal(t, notices.WaitingNotice{
		Kind: "approval", ID: "apr_2", Title: "Release 7 of store-finder to prod", AskedBy: "sam@example.com", Why: "handed",
		Since: "2026-03-01T10:00:00Z", Link: "https://platform.example.com/portal/approvals/apr_2",
	}, got[0])
	assert.Equal(t, "ar_1", got[1].ID)

	allowed = persona.PortalAccess{External: true}
	got, total, err = brief(context.Background(), pc, 2)
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Zero(t, total)
}
