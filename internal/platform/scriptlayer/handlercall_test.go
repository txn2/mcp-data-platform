package scriptlayer

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcall"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epwire"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// called answers every endpoint call and keeps the last.
type called struct {
	route  ephttp.CallRoute
	method string
	path   string
}

func (c *called) ServeCall(w http.ResponseWriter, r *http.Request, route ephttp.CallRoute) error {
	c.route, c.method, c.path = route, r.Method, r.URL.Path
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte("this endpoint does not admit this caller"))
	return nil
}

// #3171: handler_call sends the request as the person the platform
// authenticated, the API key they called with included, and hands back what
// the endpoint answered.
func TestHandlerCall(t *testing.T) {
	server := &called{}
	calls := &epcall.Service{}
	h := New(Config{Store: newMemStore(), Endpoints: &epwire.Endpoints{Calls: calls}})

	path := "/recount"
	input := manageScriptInput{Command: epcall.Command, Environment: "dev"}
	input.Endpoint, input.Path, input.Method = "shop-api", &path, http.MethodPost
	ctx := middleware.WithPlatformContext(t.Context(), &middleware.PlatformContext{
		UserID: "u1", UserEmail: "ann@example.com", AuthType: middleware.AuthTypeAPIKey, APIKeyName: "etl", Roles: []string{"analyst"},
	})
	res := call(t, h, ctx, input)
	assert.True(t, res.IsError, "nothing answers endpoints yet")
	assert.Contains(t, resultText(res), epcall.ErrOff.Error())

	calls.Serve(server, func(p epcall.Person) (*eprun.Caller, error) {
		return &eprun.Caller{UserID: p.UserID, Email: p.Email, AuthType: p.AuthType, KeyName: p.APIKey, Persona: p.Roles[0]}, nil
	})
	res = call(t, h, ctx, input)
	require.False(t, res.IsError, resultText(res))
	assert.Contains(t, resultText(res), `"status":403`)
	assert.Contains(t, resultText(res), "does not admit this caller")
	assert.Equal(t, "POST", server.method)
	assert.Equal(t, "/environments/dev/endpoints/shop-api/recount", server.path)
	assert.Equal(t, &eprun.Caller{UserID: "u1", Email: "ann@example.com", AuthType: "apikey", KeyName: "etl", Persona: "analyst"}, server.route.Caller)

	res = call(t, New(Config{Store: newMemStore()}), ctx, input)
	assert.True(t, res.IsError)
	assert.Contains(t, resultText(res), epcall.ErrOff.Error())
}
