package webhookwire

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// noPasswords is a mailbox password service naming nobody.
type noPasswords struct{}

func (noPasswords) PasswordsFor(context.Context, string) ([]whsource.Source, error) { return nil, nil }

func (noPasswords) TryPassword(context.Context, string, string) error { return nil }

func (noPasswords) SetPassword(context.Context, string, whadmin.Entered) (whsource.Source, error) {
	return whsource.Source{}, nil
}

// TestPasswordConfig: the Mailbox password routes (#3129) read the signed-in
// person from the portal's session, never from the request, and audit a save
// as a portal write.
func TestPasswordConfig(t *testing.T) {
	cfg := passwordConfig(noPasswords{}, nil)
	assert.Equal(t, "portal", cfg.Setter.Source)
	assert.NotNil(t, cfg.Service)

	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/portal/mailbox-passwords?email=other@example.com", http.NoBody)
	assert.Empty(t, cfg.Email(r), "no session is nobody, whatever the request names")
	r = r.WithContext(portal.ContextWithUser(r.Context(), &portal.User{Email: "lee@example.com"}))
	assert.Equal(t, "lee@example.com", cfg.Email(r))
}

// TestMountPortalWithoutWebhooks: a deployment without webhook sources
// registers no Mailbox password route.
func TestMountPortalWithoutWebhooks(_ *testing.T) {
	var w *Webhooks
	w.MountPortal(nil, nil, nil)
	(&Webhooks{}).MountPortal(nil, nil, nil)
}
