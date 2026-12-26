package toolsapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/toolhide"
	"github.com/txn2/mcp-data-platform/internal/platform/resultbudget"
	"github.com/txn2/mcp-data-platform/internal/toolrun"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// platform is a server with the layers a tool call passes that decide who the
// caller is, and one tool that reports what it was told about them.
type platform struct {
	mux  *http.ServeMux
	mu   sync.Mutex
	seen *middleware.PlatformContext
	// token is the credential the tool could have passed on.
	token string
	rows  []middleware.AuditEvent
	deny  []string
}

const adminKey = "k-admin"

// Authenticate knows one administrator by their key.
func (*platform) Authenticate(ctx context.Context) (*middleware.UserInfo, error) {
	if middleware.GetToken(ctx) != adminKey {
		return nil, errors.New("not known")
	}
	return &middleware.UserInfo{
		UserID: "u-alex", Email: "alex@example.com", AuthType: middleware.AuthTypeAPIKey, Roles: []string{"dp_admin"},
		Claims: map[string]any{"roles": []any{"dp_admin"}, browsersession.ClaimEmailVerified: false},
	}, nil
}

func (p *platform) Log(_ context.Context, e middleware.AuditEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rows = append(p.rows, e)
	return nil
}

type lookup struct{}

func (lookup) GetToolkitForTool(tool string) registry.ToolkitMatch {
	if tool == "crm__delete_note" {
		return registry.ToolkitMatch{Kind: "mcp", Name: "crm", Connection: "crm", Found: true, ConnectionResolved: true}
	}
	return registry.ToolkitMatch{Kind: "trino", Name: "trino", Found: true}
}

func start(t *testing.T, change ...func(*Config)) *platform {
	t.Helper()
	p := &platform{mux: http.NewServeMux()}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	schema := map[string]any{"type": "object", "properties": map[string]any{"connection": map[string]any{"type": "string"}}}
	for _, name := range []string{"trino_query", "run_script", "manage_script", "manage_site", "crm__delete_note", "broken", "trino_export"} {
		server.AddTool(&mcp.Tool{Name: name, Title: strings.ToUpper(name[:1]) + name[1:], Description: "About " + name, InputSchema: schema},
			func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return p.answer(ctx, name)
			})
	}
	server.AddTool(&mcp.Tool{Name: "manage_approval", InputSchema: schema}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"id":"apr-7"}`}}}, nil
	})
	reg := persona.NewRegistry()
	require.NoError(t, reg.Register(&persona.Persona{
		Name: "admin", DisplayName: "Administrator", Roles: []string{"dp_admin"},
		Tools: persona.ToolRules{Allow: []string{"*"}}, Connections: persona.ConnectionRules{Allow: []string{"*"}},
	}))
	require.NoError(t, reg.Register(&persona.Persona{
		Name: "analyst", DisplayName: "Analyst", Roles: []string{"dp_analyst"},
		Tools:       persona.ToolRules{Allow: []string{"trino_*", "broken", "run_script", "manage_script", "manage_site"}},
		Connections: persona.ConnectionRules{Allow: []string{"sales"}},
	}))
	// Each one added runs before those already there.
	server.AddReceivingMiddleware(resultbudget.Capture())
	server.AddReceivingMiddleware(adds)
	server.AddReceivingMiddleware(middleware.MCPAuditMiddleware(p))
	server.AddReceivingMiddleware(middleware.MCPToolCallMiddleware(p, persona.NewAuthorizer(reg, &persona.OIDCRoleMapper{Registry: reg}), lookup{},
		middleware.ToolCallConfig{Transport: "http", AdminPersona: "admin"}))
	cfg := &Config{
		Server: server, Toolkit: lookup{}.GetToolkitForTool,
		Hidden: &toolhide.Service{
			Store: configstore.NewFileStore(nil), Hide: func(context.Context) []string { return p.deny }, Show: func() []string { return nil },
		},
		Descriptions: func(context.Context) map[string]string { return map[string]string{"broken": "Told here"} },
		Personas:     reg.All,
		Connections:  func(context.Context) []Connection { return []Connection{{"sales", "trino"}, {"finance", "trino"}} },
		Admin:        func(*http.Request) string { return "alex@example.com" },
		Callers:      toolrun.Callers{Tokens: p},
	}
	for _, with := range change {
		with(cfg)
	}
	Register(p.mux, onlyKey, cfg)
	return p
}

// adds is the layer that puts context with an answer.
func adds(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if call, ok := res.(*mcp.CallToolResult); ok && call != nil && !call.IsError {
			call.Content = append(call.Content, &mcp.TextContent{Text: `{"semantic_context":{"owner":"Alex"},"call_reference":{"call_id":"c1"}}`})
		}
		return res, err
	}
}

func onlyKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != adminKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (p *platform) answer(ctx context.Context, tool string) (*mcp.CallToolResult, error) {
	p.mu.Lock()
	p.seen, p.token = middleware.GetPlatformContext(ctx), middleware.GetToken(ctx)
	p.mu.Unlock()
	switch tool {
	case "broken":
		return middleware.BuildErrorResult(middleware.NewToolError("x", "upstream_5xx", "It is down.", "Wait.")), nil
	case "trino_export":
		return middleware.BuildErrorResult(middleware.NewToolError("approval_required", "approval_required", "Held.", "")), nil
	default:
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "8 rows"}, &mcp.ImageContent{Data: []byte("png"), MIMEType: "image/png"},
				&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: "file:///out/receipt.pdf", MIMEType: "application/pdf", Blob: []byte("pdf!")}},
			},
			StructuredContent: map[string]any{"row_count": 8, "stats": map[string]any{"truncated": true, "limit_applied": 8}},
		}, nil
	}
}

// send makes a request, written as its method and path: "GET list".
func (p *platform) send(t *testing.T, key, request, body string, into any) int {
	t.Helper()
	method, path, _ := strings.Cut(request, " ")
	r := httptest.NewRequestWithContext(t.Context(), method, "/api/v1/admin/tools/"+path, strings.NewReader(body))
	r.Header.Set("X-API-Key", key)
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (p *platform) try(t *testing.T, tool, body string) TryAnswer {
	t.Helper()
	var out TryAnswer
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "POST "+tool+"/try", body, &out))
	return out
}

func TestTry_OwnAccess(t *testing.T) {
	p := start(t)
	out := p.try(t, "trino_query", `{"arguments":{"connection":"finance"}}`)
	assert.Equal(t, "worked", out.Outcome)
	require.Len(t, out.Content, 3)
	assert.Equal(t, Block{Type: "image", Data: []byte("png"), MIME: "image/png", Size: 3}, out.Content[1])
	assert.Equal(t, "receipt.pdf", out.Content[2].Name)
	assert.Equal(t, []byte("pdf!"), out.Content[2].Data)
	require.Len(t, out.Added, 1)
	assert.Equal(t, "About the table", out.Added[0].Title)
	assert.True(t, out.Cut)
	assert.Equal(t, 8, out.Limit)
	assert.Equal(t, 8, *out.Rows)
	assert.True(t, p.seen.IsAdmin)
	assert.Equal(t, adminKey, p.token)
}

// The run has the rights of the persona and nothing of the administrator's but
// their name, and the audit log has both.
func TestTry_AsPersona(t *testing.T) {
	p := start(t)
	out := p.try(t, "trino_query", `{"arguments":{"connection":"sales"},"persona":"analyst"}`)
	assert.Equal(t, "worked", out.Outcome)
	assert.Equal(t, "analyst", out.Persona)
	assert.Equal(t, "analyst", p.seen.PersonaName)
	assert.Equal(t, []string{"platform-persona:analyst"}, p.seen.Roles)
	assert.False(t, p.seen.IsAdmin)
	assert.Empty(t, p.token, "a connection has no credential of the administrator to pass on")
	assert.Equal(t, map[string]any{browsersession.ClaimEmailVerified: false}, p.seen.UserClaims, "no claim that gives something")
	var row middleware.AuditEvent
	require.Eventually(t, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		if len(p.rows) == 0 {
			return false
		}
		row = p.rows[0]
		return true
	}, 5*time.Second, time.Millisecond)
	assert.Equal(t, "alex@example.com", row.UserEmail)
	assert.Equal(t, "u-alex", row.UserID)
	assert.Equal(t, "analyst", row.Persona)
	assert.Equal(t, "Tried out with the rights of the persona Analyst", row.Purpose)
	assert.Equal(t, middleware.SourceAdmin, row.Source)
}

func TestTry_WhatThePersonaMayNot(t *testing.T) {
	p := start(t)
	out := p.try(t, "crm__delete_note", `{"persona":"analyst"}`)
	assert.Equal(t, "refused", out.Outcome)
	assert.Equal(t, "Persona “Analyst” may not use crm__delete_note.", out.Message)
	out = p.try(t, "trino_query", `{"arguments":{"connection":"finance"},"persona":"analyst"}`)
	assert.Equal(t, "refused", out.Outcome)
	assert.Equal(t, "Persona “Analyst” may not use the connection “finance”.", out.Message)
	assert.Nil(t, p.seen, "no tool ran")
}

func TestTry_RefusedBeforeARun(t *testing.T) {
	p := start(t)
	for name, c := range map[string]struct{ tool, body string }{
		"an unknown persona":            {"trino_query", `{"persona":"nobody"}`},
		"an automation":                 {"run_script", `{"persona":"analyst"}`},
		"changing an automation":        {"manage_script", `{"arguments":{"command":"handler_set"},"persona":"analyst"}`},
		"a draft":                       {"manage_script", `{"arguments":{"command":"run_draft"},"persona":"analyst"}`},
		"a command nobody knows":        {"manage_script", `{"persona":"analyst"}`},
		"a tool nobody decided on":      {"broken", `{"persona":"analyst"}`},
		"publishing a site":             {"manage_site", `{"arguments":{"command":"publish"},"persona":"analyst"}`},
		"the platform's own connection": {"trino_query", `{"arguments":{"connection":"platform-admin"},"persona":"analyst"}`},
	} {
		t.Run(name, func(t *testing.T) {
			var why struct{ Detail string }
			assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "POST "+c.tool+"/try", c.body, &why))
			assert.NotEmpty(t, why.Detail)
			assert.Nil(t, p.seen)
		})
	}
	assert.Equal(t, http.StatusUnauthorized, p.send(t, "k-member", "POST trino_query/try", `{"persona":"analyst"}`, nil))
}

func TestTry_SaysWithWhoseRights(t *testing.T) {
	p := start(t)
	const starts = " An automation it may have started runs with the rights of its owner."
	assert.Equal(t, "The call had your own access."+starts, p.try(t, "trino_query", `{}`).Rights)
	as := "The call had the rights of the persona “Analyst”. What belongs to you, your sign-in at a connection among it, was still yours."
	assert.Equal(t, as+starts, p.try(t, "trino_query", `{"arguments":{"connection":"sales"},"persona":"analyst"}`).Rights)
	assert.Equal(t, as, p.try(t, "manage_site", `{"arguments":{"command":"list"},"persona":"analyst"}`).Rights)

	var page Page
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET manage_site/page", "", &page))
	assert.Equal(t, "command", page.RunAs.Argument)
	assert.Contains(t, page.RunAs.Refused, "publish")
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET run_script/page", "", &page))
	assert.True(t, page.RunAs.Never)
}

func TestTry_WhyItDidNotWork(t *testing.T) {
	p := start(t)
	out := p.try(t, "broken", `{}`)
	assert.Equal(t, []string{"failed", "system", "It is down.", "Wait."}, []string{out.Outcome, out.Reason, out.Message, out.Hint})
	out = p.try(t, "trino_export", `{}`)
	assert.Equal(t, []string{"held", "approval", "apr-7"}, []string{out.Outcome, out.Reason, out.Approval})
	// The analyst may not ask for approvals, so nothing is filed for them.
	out = p.try(t, "trino_export", `{"persona":"analyst"}`)
	assert.Equal(t, []string{"held", ""}, []string{out.Outcome, out.Approval})
	out = p.try(t, "no_such_tool", `{}`)
	assert.Equal(t, "failed", out.Outcome)
	assert.NotEmpty(t, out.Message)
}

func TestListAndPage(t *testing.T) {
	p := start(t)
	p.deny = []string{"crm__*"}
	var l List
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?f.st=hidden", "", &l))
	require.Len(t, l.Items, 1)
	assert.Equal(t, "crm__delete_note", l.Items[0].Name)
	assert.Equal(t, "crm__*", l.Items[0].Hidden.Rule)
	assert.Equal(t, "crm", l.Items[0].Connection)
	assert.False(t, l.Counted)
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET list?f.persona=analyst&sort=-name", "", &l))
	assert.Equal(t, "trino_query", l.Items[0].Name)
	assert.Equal(t, 6, l.Total)

	var page Page
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET crm__delete_note/page", "", &page))
	require.Len(t, page.Access, 2)
	assert.Equal(t, "admin", page.Access[0].Persona)
	assert.True(t, page.Access[0].May)
	assert.False(t, page.Access[1].May)
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET broken/page", "", &page))
	assert.Equal(t, "Told here", page.Description)
	assert.Equal(t, "About broken", page.Original)
	assert.Equal(t, http.StatusNotFound, p.send(t, adminKey, "GET gone/page", "", nil))

	var hidden HiddenList
	require.Equal(t, http.StatusOK, p.send(t, adminKey, "GET hidden", "", &hidden))
	require.Len(t, hidden.Rules, 1)
	assert.False(t, hidden.Rules[0].IsName)
	assert.Equal(t, "crm__delete_note", hidden.Rules[0].Tools[0].Name)
	assert.True(t, hidden.ReadOnly)
	assert.Equal(t, http.StatusConflict, p.send(t, adminKey, "POST bulk", `{"action":"hide","ids":["broken"]}`, nil))
	assert.Equal(t, http.StatusBadRequest, p.send(t, adminKey, "POST bulk", `{"action":"drop","ids":["broken"]}`, nil))
}
