package resourcelevel

import (
	"errors"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// SignIn is why a request was not signed in, as the resources routes answer
// it: 403 for a CSRF token that does not hold, which a person recovers from
// without signing in again, 503 for a credential that could not be checked,
// and 401 for any other.
func SignIn(err error) error {
	switch {
	case errors.Is(err, browsersession.ErrCSRFInvalid):
		return resource.ErrForbidden
	case errors.Is(err, middleware.ErrValidationUnavailable):
		return httpjson.ErrSignInUnavailable
	default:
		return errors.New("authentication required")
	}
}
