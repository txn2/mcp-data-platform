//go:build integration

package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/test/toolsurface"
)

// client is a person at one release: an MCP session and the REST API, both as
// the administrator.
type client struct {
	p         *platform
	key       string
	session   *mcp.ClientSession
	sessionID string
	purposed  map[string]bool // the tools that ask why a call is made
}

type bearer struct{ key string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	return http.DefaultTransport.RoundTrip(r)
}

// connect opens a session, with the discovery call the search-first gate asks
// of one.
func (p *platform) connect() *client { return p.connectWith(p.stack.apiKey) }

func (p *platform) connectWith(key string) *client {
	p.stack.t.Helper()
	c, err := p.dial(p.stack.t.Context(), key)
	if err != nil {
		p.stack.t.Fatalf("%s: %v", p.container, err)
	}
	p.stack.t.Cleanup(func() { _ = c.session.Close() })
	return c
}

func (p *platform) dial(ctx context.Context, key string) (*client, error) {
	session, err := mcp.NewClient(&mcp.Implementation{Name: "upgrade-test", Version: "1"}, nil).Connect(ctx,
		&mcp.StreamableClientTransport{Endpoint: p.base, HTTPClient: &http.Client{Transport: bearer{key}}}, nil)
	if err != nil {
		return nil, fmt.Errorf("connecting: %w", err)
	}
	c := &client{p: p, key: key, session: session, purposed: map[string]bool{}}
	listed, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	surface, err := toolsurface.OfTools(listed.Tools)
	if err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	for name, op := range surface {
		_, c.purposed[name] = op.Parameters["purpose"]
	}
	info, err := c.try(ctx, "platform_info", nil)
	if err != nil {
		return nil, err
	}
	if c.sessionID = text(info, "session_id"); c.sessionID == "" {
		return nil, errors.New("platform_info answered no session_id")
	}
	_, err = c.try(ctx, "search", map[string]any{"intent": "upgrade test"})
	return c, err
}

// try calls a tool, a refusal being an error.
func (c *client) try(ctx context.Context, tool string, args map[string]any) (map[string]any, error) {
	params := map[string]any{}
	for k, v := range args {
		params[k] = v
	}
	if c.sessionID != "" {
		params["session_id"] = c.sessionID
	}
	if c.purposed[tool] {
		params["purpose"] = "The upgrade test reads what the last release wrote."
	}
	res, err := c.session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: params})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	var out map[string]any
	for i, block := range res.Content {
		t, ok := block.(*mcp.TextContent)
		if !ok {
			continue
		}
		c.p.stack.heard([]byte(t.Text))
		if res.IsError {
			return nil, fmt.Errorf("%s was refused: %.400s", tool, t.Text)
		}
		if i == 0 {
			_ = json.Unmarshal([]byte(t.Text), &out) //nolint:errcheck // an answer that is not an object is read as none
		}
	}
	return out, nil
}

func (c *client) call(tool string, args map[string]any) map[string]any {
	c.p.stack.t.Helper()
	out, err := c.try(c.p.stack.t.Context(), tool, args)
	if err != nil {
		c.p.stack.t.Fatalf("%s: %v", c.p.container, err)
	}
	return out
}

// rest calls the REST API, any status but a success being fatal.
func (c *client) rest(method, path string, body any) map[string]any {
	c.p.stack.t.Helper()
	out, err := c.tryREST(c.p.stack.t.Context(), method, path, body)
	if err != nil {
		c.p.stack.t.Fatalf("%s: %v", c.p.container, err)
	}
	return out
}

func (c *client) tryREST(ctx context.Context, method, path string, body any) (map[string]any, error) {
	raw := []byte{}
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return nil, fmt.Errorf("encoding the body: %w", err)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.p.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Transport: bearer{c.key}}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	c.p.stack.heard(answer)
	if res.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("%s %s: HTTP %d", method, path, res.StatusCode)
	}
	var out map[string]any
	_ = json.Unmarshal(answer, &out) //nolint:errcheck // an answer that is not an object is read as none
	return out, nil
}

func text(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}
