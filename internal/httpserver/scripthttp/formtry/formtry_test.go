package formtry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdraft"
	"github.com/txn2/mcp-data-platform/internal/toolwrite/livewrite"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const hours = `def form_spec(req):
    """The questions."""
    return {
        "fields": [
            {"name": "store", "label": "Store", "type": "text", "required": True},
            {"name": "reason", "label": "Reason", "type": "text"},
            {"name": "pin", "label": "PIN", "type": "text"},
        ],
        "confirmation": "Thank you.",
    }


def form_submit(req, values):
    """Keeps it."""
    if values["store"] == "closed":
        return {"errors": {"store": "This store is closed."}}
    if values["store"] == "broken":
        fail("no such store")
    print("for " + req["caller"]["email"])
    platform.call("save_row", {"store": values["store"]})
    return None
`

type store struct{ off bool }

// sealer and files are a deployment that encrypts private values and keeps
// files. Trying a form uses neither.
type (
	sealer struct{ epcollect.Sealer }
	files  struct{ epcollect.Files }
)

func (sealer) Enabled() bool { return true }

func (s store) GetByID(context.Context, string) (*script.Script, error) {
	return &script.Script{ID: "s1", Name: "hours", Source: hours, Version: 3, Enabled: !s.off}, nil
}

func serve(t *testing.T, owner, off bool, written *atomic.Int32) http.Handler {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v1"}, nil)
	type row struct {
		Store string `json:"store"`
	}
	mcp.AddTool(server, &mcp.Tool{Name: "save_row"}, func(_ context.Context, _ *mcp.CallToolRequest, _ row) (*mcp.CallToolResult, any, error) {
		written.Add(1)
		return &mcp.CallToolResult{}, nil, nil
	})
	mux := http.NewServeMux()
	runner := &eprun.Runner{FormKey: []byte("0123456789abcdef0123456789abcdef")}
	runner.SetCollector(&epcollect.Collector{Sealer: sealer{}, Files: files{}})
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{
		Scripts: store{off}, Runner: runner,
		Drafts: scriptdraft.New(server, nil, livewrite.Classifier(nil, nil)),
		Owned: func(w http.ResponseWriter, r *http.Request) (string, string, bool) {
			if !owner {
				http.NotFound(w, r)
			}
			return "s1", "", owner
		},
		Identity: func(*http.Request) scriptdraft.Identity {
			return scriptdraft.Identity{UserID: "u1", Email: "jane@example.com", Roles: []string{"analyst"}, AuthType: "oidc"}
		},
		Latest: func(context.Context, string) (map[string]any, error) {
			return map[string]any{"store": "101", "gone": "x"}, nil
		},
	})
	return mux
}

func post(t *testing.T, h http.Handler, path, body string, into any) int {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal/scripts/s1/"+path, strings.NewReader(body)))
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	return w.Code
}

func TestTry(t *testing.T) {
	var written atomic.Int32
	h := serve(t, true, false, &written)

	var q Questions
	require.Equal(t, http.StatusOK, post(t, h, "form-try/questions", "", &q))
	assert.Len(t, q.Fields, 3)
	assert.Equal(t, map[string]any{"store": "101"}, q.Values, "a value of the last submission the form does not ask now is left out")

	var stopped Tried
	require.Equal(t, http.StatusOK, post(t, h, "form-try", `{"values":{"store":"101"}}`, &stopped))
	assert.False(t, stopped.Accepted)
	require.NotNil(t, stopped.Run)
	require.NotNil(t, stopped.Run.RefusedWrite, "it stopped before the step that writes")
	assert.Contains(t, stopped.Run.Log, "for jane@example.com")
	assert.Zero(t, written.Load())

	var wrote Tried
	require.Equal(t, http.StatusOK, post(t, h, "form-try", `{"values":{"store":"101"},"allow_writes":true}`, &wrote))
	assert.True(t, wrote.Accepted)
	assert.Equal(t, "Thank you.", wrote.Confirmation)
	assert.Equal(t, 1, wrote.Run.WritesTotal)
	assert.Equal(t, int32(1), written.Load())

	var refused Tried
	post(t, h, "form-try", `{"values":{"store":""}}`, &refused)
	assert.Contains(t, refused.Errors, "store")
	assert.Nil(t, refused.Run, "the code did not run")

	refused = Tried{}
	post(t, h, "form-try", `{"values":{"store":"closed"}}`, &refused)
	assert.Equal(t, map[string]string{"store": "This store is closed."}, refused.Errors)

	var failed Tried
	post(t, h, "form-try", `{"values":{"store":"broken"},"allow_writes":true}`, &failed)
	assert.Equal(t, script.RunStatusFailed, failed.Run.Status)
	assert.Contains(t, failed.Run.Error, "no such store")
	assert.False(t, failed.Accepted)
}

func TestTry_Refused(t *testing.T) {
	var written atomic.Int32
	var problem struct{ Detail string }
	w := httptest.NewRecorder()
	serve(t, false, false, &written).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/portal/scripts/s1/form-try", strings.NewReader(`{"values":{"store":"1"},"allow_writes":true}`)))
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Zero(t, written.Load())
	assert.Equal(t, http.StatusBadRequest, post(t, serve(t, true, true, &written), "form-try", `{}`, &problem), "it is off")
	assert.Equal(t, http.StatusBadRequest, post(t, serve(t, true, false, &written), "form-try", `{"source":"def main():\n    pass\n"}`, &problem))
	assert.Contains(t, problem.Detail, "not a form")

	file := strings.Replace(hours, `"name": "reason", "label": "Reason", "type": "text"`, `"name": "photo", "type": "file", "required": True`, 1)
	body, err := json.Marshal(tryRequest{Source: file})
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, post(t, serve(t, true, false, &written), "form-try", string(body), &problem))
}
