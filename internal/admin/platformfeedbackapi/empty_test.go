package platformfeedbackapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithoutADatabaseThePagesSayThatNothingIsRecorded(t *testing.T) {
	mux, asked := http.NewServeMux(), 0
	Register(mux, func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked++; h.ServeHTTP(w, r) })
	}, &Config{})
	for path, want := range map[string]int{
		"GET /posts/list?f.kind=blocked": 200, "GET /week": 200, "GET /asked/list?days=30": 200, "GET /releases": 200,
		"GET /posts/list?sort=who": 400, "GET /asked/list?days=2": 400, "GET /pfb_1/page": 404, "GET /pfb_1/reports": 404,
		"POST /posts/bulk": 409, "PUT /pfb_1/task": 409,
	} {
		method, address, _ := strings.Cut(path, " ")
		w := httptest.NewRecorder()
		asked = 0
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/platform-feedback"+address, http.NoBody))
		assert.Equal(t, want, w.Code, path)
		assert.Equal(t, 1, asked, "behind the sign-in: "+path)
		if want != http.StatusOK {
			continue
		}
		if address == "/releases" {
			assert.JSONEq(t, "[]", w.Body.String())
			continue
		}
		var got map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
		assert.Equal(t, false, got["recorded"], path)
		if address != "/week" {
			assert.Equal(t, []any{}, got["items"], path)
		}
	}
}
