package appidentity

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// EndpointIdentity answers ephttp.AppIdentity: the person an application
// endpoint runs as, from the environment's session or a bearer token.
type EndpointIdentity struct {
	Service *Service
	// AppName names an application by id for the caller's id; nil uses the id.
	AppName func(ctx context.Context, id string) string
}

var _ ephttp.AppIdentity = EndpointIdentity{}

// Caller is who r is signed in as through appID's environment env: a bearer
// token first, then the session cookie. A request that changes something on
// the session must come from the address it is sent to: every site under the
// pages domain is one site to a browser, so SameSite alone would let a
// sibling's page act as this one's person.
func (e EndpointIdentity) Caller(r *http.Request, appID, env string, audiences []string) (*eprun.Caller, error) {
	if appID == "" || env == "" {
		return nil, ephttp.ErrNoApplicationIdentity
	}
	p, err := e.Service.Bearer(r, appID, env, audiences)
	switch {
	case err == nil:
		return e.callerOf(r.Context(), p, appID, env), nil
	case !errors.Is(err, ErrNoSession):
		return nil, err
	}
	p, err = e.Service.Session(r, appID, env)
	switch {
	case errors.Is(err, ErrNoSession):
		return nil, nil //nolint:nilnil // a nil caller is somebody not signed in, which is no failure
	case err != nil:
		slog.WarnContext(r.Context(), "application sign-in: reading a session failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil, nil //nolint:nilnil // read as nobody, never as someone
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && !SameOrigin(r) {
		return nil, ephttp.ErrForbidden
	}
	return e.callerOf(r.Context(), p, appID, env), nil
}

// SignInURL is where a browser with no session is sent.
func (EndpointIdentity) SignInURL(path string) string { return StartURL(path) }

func (e EndpointIdentity) callerOf(ctx context.Context, p *Person, appID, env string) *eprun.Caller {
	name := appID
	if e.AppName != nil {
		if n := e.AppName(ctx, appID); n != "" {
			name = n
		}
	}
	return &eprun.Caller{
		UserID: "application:" + name + "/" + env, Email: p.Email, AuthType: eprun.AuthTypeApplication,
		Issuer: p.Issuer, Subject: p.Subject, EmailVerified: p.EmailVerified, Name: p.Name, Claims: p.Claims,
	}
}

// SameOrigin reports whether the browser says the request came from the
// address it is sent to.
func SameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "":
		u, err := url.Parse(r.Header.Get("Origin"))
		return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
	}
	return false
}

// ViewerJSON is what /_viewer answers for a person an application's provider
// signed in: never a token.
func ViewerJSON(p *Person) map[string]any {
	claims := p.Claims
	if claims == nil {
		claims = map[string]any{}
	}
	return map[string]any{
		"auth_type": eprun.AuthTypeApplication, "issuer": p.Issuer, "subject": p.Subject, "email": p.Email,
		"email_verified": p.EmailVerified, "name": p.Name, "claims": claims,
	}
}
