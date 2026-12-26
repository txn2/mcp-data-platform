package listanswer

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

func TestFailed(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		status int
		body   string
	}{
		"a wrong request": {
			&listquery.RefusedError{Msg: "page is a number"}, http.StatusBadRequest,
			`{"type":"about:blank","title":"Bad Request","status":400,"detail":"page is a number"}`,
		},
		"a right one that takes too long": {
			fmt.Errorf("reading: %w", &listquery.RefusedError{Msg: "Choose a shorter time.", Code: listquery.TooMuch}), http.StatusBadRequest,
			`{"type":"urn:mcp-data-platform:problem:too-much-to-read","title":"Bad Request","status":400,"detail":"Choose a shorter time."}`,
		},
		"a failure": {
			errors.New("host=db password=hush"), http.StatusInternalServerError,
			`{"type":"about:blank","title":"Internal Server Error","status":500,"detail":"Could not load the events. Try again."}`,
		},
	} {
		w := httptest.NewRecorder()
		Failed(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/list", http.NoBody), "the events", c.err)
		assert.Equal(t, c.status, w.Code, name)
		assert.JSONEq(t, c.body, w.Body.String(), name)
	}
}
