// Package toolrun opens the in-memory MCP session an administrator's page runs
// a tool through, as the administrator or with the rights of one persona
// (#3443). The call then passes the same layers as an assistant's.
package toolrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/inprocess"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Callers tells who sent a request that the administrators' sign-in let in.
type Callers struct {
	// Browser reads the browser session, nil without browser sign-in.
	Browser *browsersession.Authenticator
	// Tokens authenticates a credential, needed by As only.
	Tokens middleware.Authenticator
}

// Token is the credential in a request's headers, empty without one. The
// administrators' sign-in reads the same one.
func Token(r *http.Request) string {
	if key := r.Header.Get("X-API-Key"); key != "" {
		return key
	}
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return token
	}
	return ""
}

// Own is the context for a run with the caller's own access.
func (c Callers) Own(r *http.Request) context.Context {
	ctx := middleware.WithSource(r.Context(), middleware.SourceAdmin)
	if token := Token(r); token != "" {
		return middleware.WithToken(ctx, token)
	}
	if u := c.signedIn(r); u != nil {
		return middleware.WithPreAuthenticatedUser(ctx, u)
	}
	return ctx
}

// signedIn is the caller without a credential in the headers.
func (c Callers) signedIn(r *http.Request) *middleware.UserInfo {
	if by, ok := selfcall.From(r.Context()); ok {
		return &middleware.UserInfo{UserID: by.UserID, Email: by.Email, Roles: by.Roles, AuthType: by.AuthType, Claims: by.Claims}
	}
	if c.Browser == nil {
		return nil
	}
	// The administrators' sign-in already checked the session cookie, so the
	// identity token in it may have expired.
	u, err := c.Browser.AuthenticateHTTP(r)
	if err != nil {
		return nil
	}
	return u
}

// As is the context for a run with the rights of p and nothing else. The run
// has the name of the caller and none of their roles, claims or credentials:
// a connection that would pass the caller's credential on has none to pass. It
// carries nothing of the request but its end.
func (c Callers) As(r *http.Request, p *persona.Persona) (context.Context, error) {
	u := c.signedIn(r)
	if token := Token(r); token != "" {
		var err error
		if u, err = c.Tokens.Authenticate(middleware.WithToken(r.Context(), token)); err != nil {
			return nil, fmt.Errorf("reading who runs the tool: %w", err)
		}
	}
	if u == nil || u.UserID == "" {
		return nil, errors.New("the request names nobody")
	}
	name := p.DisplayName
	if name == "" {
		name = p.Name
	}
	ctx := middleware.WithSource(bare{r.Context()}, middleware.SourceAdmin)
	return middleware.WithPreAuthenticatedUser(ctx, &middleware.UserInfo{
		UserID: u.UserID, Email: u.Email, Name: u.Name, AuthType: u.AuthType, APIKeyName: u.APIKeyName, APIKeyID: u.APIKeyID, EndpointEmail: u.EndpointEmail,
		SignedInEmail: u.SignedInEmail, SignedInSubject: u.SignedInSubject, UnverifiedAddress: u.UnverifiedAddress, UnverifiedEmail: u.UnverifiedEmail,
		Claims: unverified(u.Claims), Roles: []string{persona.AssignedRole(p.Name)},
		Purpose: "Tested with the permissions of the persona " + name,
	}), nil
}

// unverified keeps the one claim that takes something away from a person: that
// their address is not verified.
func unverified(claims map[string]any) map[string]any {
	if v, stated := claims[browsersession.ClaimEmailVerified].(bool); stated && !v {
		return map[string]any{browsersession.ClaimEmailVerified: false}
	}
	return nil
}

// bare ends when the request ends and holds none of its values.
type bare struct{ context.Context }

// Value implements context.Context.
func (bare) Value(any) any { return nil }

// Open connects to the server. The run is who ctx says; the returned func
// closes both ends.
func Open(ctx context.Context, server *mcp.Server) (*mcp.ClientSession, func(), error) {
	here, there := mcp.NewInMemoryTransports()
	run, err := server.Connect(ctx, here, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("server connect: %w", err)
	}
	// The request this serves is drained on its own (#2058).
	untrack := inprocess.Track(run)
	client, err := mcp.NewClient(&mcp.Implementation{Name: "admin-internal", Version: "v1"}, nil).Connect(ctx, there, nil)
	if err != nil {
		_ = run.Close()
		untrack()
		return nil, nil, fmt.Errorf("client connect: %w", err)
	}
	return client, func() {
		_ = client.Close()
		_ = run.Close()
		untrack()
	}, nil
}

// AskApproval asks for the approval a held call needs, with the rights the run
// has, and answers the request's number, empty when none could be filed.
func AskApproval(ctx context.Context, session *mcp.ClientSession, tool string, args map[string]any, reason string) string {
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "manage_approval", Arguments: map[string]any{
		"command": "submit", "kind": "call", "tool": tool, "arguments": args, "calls": 1, "reason": reason,
	}})
	if err != nil || res.IsError {
		return ""
	}
	var filed struct {
		ID string `json:"id"`
	}
	for _, c := range res.Content {
		if text, ok := c.(*mcp.TextContent); ok && json.Unmarshal([]byte(text.Text), &filed) == nil {
			break
		}
	}
	return filed.ID
}
