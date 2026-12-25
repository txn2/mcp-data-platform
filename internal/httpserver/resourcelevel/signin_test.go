package resourcelevel

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Each reason a request was not signed in has its own status on the resources
// routes, and the text of a failed check stays in the platform.
func TestSignIn(t *testing.T) {
	for want, err := range map[int]error{
		http.StatusForbidden:          fmt.Errorf("portal cookie csrf: %w", browsersession.ErrCSRFInvalid),
		http.StatusServiceUnavailable: fmt.Errorf("reading db.internal: %w", middleware.ErrValidationUnavailable),
		http.StatusUnauthorized:       errors.New("no such key in db.internal"),
	} {
		rec := httptest.NewRecorder()
		_, ok := resource.Authenticate(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody),
			func(*http.Request) (*resource.Claims, error) { return nil, SignIn(err) })
		assert.False(t, ok)
		assert.Equal(t, want, rec.Code)
		assert.NotContains(t, rec.Body.String(), "db.internal")
	}
}
