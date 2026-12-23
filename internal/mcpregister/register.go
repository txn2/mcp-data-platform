package mcpregister

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

// How a client says who it is at the token endpoint (RFC 7591).
const (
	authNone  = "none"
	authBasic = "client_secret_basic"
	authPost  = "client_secret_post"
)

// metadata is the platform as a client: what it registers with, and what its
// metadata document says.
func metadata(name, redirectURI, authMethod string) map[string]any {
	return map[string]any{
		"client_name":                name,
		"redirect_uris":              []string{redirectURI},
		"grant_types":                []string{connoauth.GrantAuthorizationCode, "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": authMethod,
	}
}

// registered is what is read of an RFC 7591 answer.
type registered struct {
	ClientID        string `json:"client_id"`
	ClientSecret    string `json:"client_secret"`
	SecretExpiresAt int64  `json:"client_secret_expires_at"`
	AuthMethod      string `json:"token_endpoint_auth_method"`
	AccessToken     string `json:"registration_access_token"`
	ClientURI       string `json:"registration_client_uri"`
	Error           string `json:"error"`
}

// register registers the platform at s. A client whose answer the platform
// cannot use is deleted again.
func (f *fetcher) register(ctx context.Context, req Request, s *server) (*Client, error) {
	const what = "registration address"
	asked := authMethod(s.TokenAuthMethods)
	if asked == "" {
		return nil, notOffered(hostOf(req.Endpoint))
	}
	body := metadata(req.ClientName, req.RedirectURI, asked)
	body["application_type"] = applicationType(req.RedirectURI)
	resp, err := f.post(ctx, s.RegistrationEndpoint, body, mimeJSON)
	if err != nil {
		return nil, unreachable(what, s.RegistrationEndpoint, err)
	}
	var got registered
	readErr := json.Unmarshal(resp.body, &got)
	if resp.status != http.StatusCreated && resp.status != http.StatusOK {
		said := ""
		if code := connoauth.ErrorCode(got.Error); code != "" {
			said = " " + code
		}
		return nil, failed("The sign-in service on %s refused to register the platform (%d%s).", hostOf(s.RegistrationEndpoint), resp.status, said)
	}
	c, bad := got.client(asked, s.RegistrationEndpoint)
	if readErr != nil || bad != "" {
		f.remove(ctx, c)
		return nil, notTrusted("The sign-in service on %s registered the platform with a client it cannot use%s.", hostOf(s.RegistrationEndpoint), bad)
	}
	return c, nil
}

// authMethod is how the platform asks to identify itself, "" when the server
// takes no way it has.
func authMethod(offered []string) string {
	if len(offered) == 0 {
		return authBasic
	}
	for _, m := range []string{authBasic, authPost, authNone} {
		if slices.Contains(offered, m) {
			return m
		}
	}
	return ""
}

// applicationType is "web", and "native" for a deployment on this machine:
// OpenID Connect refuses a web client a localhost callback.
func applicationType(redirectURI string) string {
	if u, err := url.Parse(redirectURI); err == nil && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname()) {
		return "native"
	}
	return "web"
}

// client is the answer as the platform's client, and what is wrong with it. The
// client is returned either way, so one that cannot be used can be deleted.
func (r registered) client(asked, endpoint string) (c *Client, bad string) {
	c = &Client{Config: connoauth.Config{ClientID: r.ClientID, Registration: &connoauth.Registration{Method: connoauth.MethodRegistered}}}
	if usable(r.AccessToken) && usable(r.ClientURI) && sameOrigin(r.ClientURI, endpoint) {
		c.AccessToken, c.Config.Registration.ClientURI = r.AccessToken, r.ClientURI
	}
	if !usable(r.ClientID) {
		return c, ": its id cannot be used"
	}
	if r.AuthMethod != "" {
		asked = r.AuthMethod
	}
	return c, r.authenticate(&c.Config, asked)
}

// authenticate puts the client's secret, and how it is sent, on c for a server
// that takes it by method, and returns what is wrong with either.
func (r registered) authenticate(c *connoauth.Config, method string) (bad string) {
	c.EndpointAuthStyle = oauth2.AuthStyleInParams
	switch method {
	case authNone:
		return ""
	case authBasic:
		c.EndpointAuthStyle = oauth2.AuthStyleInHeader
	case authPost:
	default:
		return ": it asks for a way of signing in the platform does not have"
	}
	if r.ClientSecret == "" {
		return ""
	}
	if !usable(r.ClientSecret) {
		return ": its secret cannot be used"
	}
	c.ClientSecret = r.ClientSecret
	if r.SecretExpiresAt > 0 {
		c.Registration.SecretExpiresAt = time.Unix(r.SecretExpiresAt, 0).UTC()
	}
	return ""
}

// sameOrigin reports whether a and b are https addresses on one host and port.
func sameOrigin(a, b string) bool {
	x, errX := url.Parse(a)
	y, errY := url.Parse(b)
	return errX == nil && errY == nil && x.Scheme == schemeHTTPS && y.Scheme == schemeHTTPS && x.User == nil && strings.EqualFold(x.Host, y.Host)
}

// Delete deletes the client config holds at the server it was registered with
// (RFC 7592). It is best effort: a server that keeps the client is logged, and
// the platform forgets it either way. caBundle is the connection's own.
func Delete(ctx context.Context, config map[string]any, caBundle string) {
	reg, err := connoauth.RegistrationOf(config)
	token, _ := config[connoauth.ConfigKeyRegistrationAccess].(string)
	if err != nil || !reg.Registered() || token == "" || reg.ClientURI == "" {
		return
	}
	f, err := newFetcher(caBundle)
	if err != nil {
		slog.WarnContext(ctx, "mcpregister: the old client was not deleted", "error", logsan.SanitizeForLog(err.Error()))
		return
	}
	f.remove(ctx, &Client{Config: connoauth.Config{Registration: reg}, AccessToken: token})
}

func (f *fetcher) remove(ctx context.Context, c *Client) {
	uri := c.Config.Registration.ClientURI
	if c.AccessToken == "" || uri == "" {
		return
	}
	host := logsan.SanitizeForLog(hostOf(uri))
	status, err := f.sendDelete(ctx, uri, c.AccessToken)
	switch {
	case err != nil:
		_, blocked := errors.AsType[*egressguard.BlockedError](err)
		slog.WarnContext(ctx, "mcpregister: the client was not deleted: no answer", logHost, host, "blocked", blocked)
	case status >= http.StatusBadRequest:
		slog.WarnContext(ctx, "mcpregister: the client was not deleted", logHost, host, "status", status)
	default:
		slog.InfoContext(ctx, "mcpregister: client deleted", logHost, host)
	}
}

func (f *fetcher) sendDelete(ctx context.Context, uri, token string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, uri, http.NoBody)
	if err != nil {
		return 0, fmt.Errorf(wrapped, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	status, _, err := do(f.send, req)
	return status, err
}
