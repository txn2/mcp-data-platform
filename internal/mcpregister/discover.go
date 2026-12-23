package mcpregister

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// The paths metadata is published under.
const (
	wellKnownResource = "/.well-known/oauth-protected-resource"
	wellKnownServer   = "/.well-known/oauth-authorization-server"
	wellKnownOpenID   = "/.well-known/openid-configuration"

	pkceS256 = "S256"
)

// resourceMetadata is what is read of an RFC 9728 document.
type resourceMetadata struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
	Scopes               []string `json:"scopes_supported"`
}

// server is what is read of an RFC 8414 document, with what the MCP server
// said of itself.
type server struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	ChallengeMethods      []string `json:"code_challenge_methods_supported"`
	TokenAuthMethods      []string `json:"token_endpoint_auth_methods_supported"`
	MetadataDocument      bool     `json:"client_id_metadata_document_supported"`
	IssRequired           bool     `json:"authorization_response_iss_parameter_supported"`

	// resource is the MCP server as it names itself, and scope what it asks
	// for.
	resource, scope string
}

// place is one address a document may be at, and the names it may then give for
// itself.
type place struct {
	address string
	names   []string
}

// discover finds the authorization server of the MCP server at endpoint.
func (f *fetcher) discover(ctx context.Context, endpoint string) (*server, error) {
	const what = "MCP server"
	at, err := f.vet(ctx, what, endpoint)
	if err != nil {
		return nil, err
	}
	challenge, err := f.challenge(ctx, endpoint)
	if err != nil {
		return nil, unreachable(what, endpoint, err)
	}
	places := resourcePlaces(at, endpoint)
	if named := challenge["resource_metadata"]; named != "" {
		// The one the server names is the one that is read. At the origin's
		// own well-known address it may describe the origin, as it would have
		// had the server named none.
		names := []string{endpoint}
		if last := places[len(places)-1]; named == last.address {
			names = append(names, last.names...)
		}
		places = []place{{named, names}}
	}
	meta, err := f.resource(ctx, endpoint, places)
	if err != nil {
		return nil, err
	}
	s, err := f.server(ctx, endpoint, meta.AuthorizationServers[0])
	if err != nil {
		return nil, err
	}
	s.resource, s.scope = meta.Resource, scopes(challenge["scope"], meta.Scopes)
	return s, nil
}

// challenge asks the MCP server for a session with no token and returns the
// parameters of its Bearer challenge, empty when it sends none.
func (f *fetcher) challenge(ctx context.Context, endpoint string) (map[string]string, error) {
	resp, err := f.post(ctx, endpoint, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-11-25", "capabilities": map[string]any{},
			"clientInfo": map[string]any{"name": "mcp-data-platform", "version": "1"},
		},
	}, mimeJSON+", text/event-stream")
	if err != nil {
		return nil, err
	}
	if resp.status != http.StatusUnauthorized {
		return map[string]string{}, nil
	}
	return bearerParams(resp.header.Values("WWW-Authenticate")), nil
}

// bearerParams are the parameters of the Bearer challenge in headers. A header
// that cannot be read names nothing, and the well-known addresses are tried.
func bearerParams(headers []string) map[string]string {
	challenges, err := oauthex.ParseWWWAuthenticate(headers)
	if err != nil {
		return map[string]string{}
	}
	for _, c := range challenges {
		if c.Scheme == "bearer" && c.Params != nil {
			return c.Params
		}
	}
	return map[string]string{}
}

// resourcePlaces are the addresses RFC 9728 publishes endpoint's metadata at:
// under its own path, then for its whole origin.
func resourcePlaces(at *url.URL, endpoint string) []place {
	origin := at.Scheme + "://" + at.Host
	path := strings.TrimSuffix(at.EscapedPath(), "/")
	if path == "" {
		return []place{{origin + wellKnownResource, []string{endpoint}}}
	}
	return []place{{origin + wellKnownResource + path, []string{endpoint}}, {origin + wellKnownResource, []string{origin}}}
}

// resource reads the first document there is among places, and refuses one that
// describes another resource.
func (f *fetcher) resource(ctx context.Context, endpoint string, places []place) (*resourceMetadata, error) {
	const what = "MCP server's own description"
	for _, p := range places {
		var meta resourceMetadata
		found, err := f.document(ctx, what, p.address, &meta)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if !slices.ContainsFunc(p.names, func(name string) bool { return sameResource(meta.Resource, name) }) {
			return nil, notTrusted("%s describes itself as another server, %s.", hostOf(endpoint), hostOf(meta.Resource))
		}
		if len(meta.AuthorizationServers) == 0 {
			return nil, notOffered(hostOf(endpoint))
		}
		return &meta, nil
	}
	return nil, notOffered(hostOf(endpoint))
}

// root is the path of an address that names no other.
const root = "/"

// sameResource compares a resource with the name it was looked up by: the same
// text, but for the slash an address with no path may end in.
func sameResource(got, want string) bool {
	if got == want {
		return got != ""
	}
	return bare(got) && bare(want) && strings.TrimSuffix(got, root) == strings.TrimSuffix(want, root)
}

// bare reports whether raw is an origin and nothing after it.
func bare(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (u.Path == "" || u.Path == root) && u.RawQuery == "" && u.Fragment == ""
}

// scopes is what the server asks for: what its challenge names, else all it
// lists. One that is not a plain scope is left out.
func scopes(challenged string, listed []string) string {
	asked := strings.Fields(challenged)
	if len(asked) == 0 {
		asked = listed
	}
	asked = slices.DeleteFunc(slices.Clone(asked), func(s string) bool { return !usable(s) || strings.ContainsAny(s, " \"\\") })
	joined := strings.Join(asked, " ")
	if len(joined) > maxAddress {
		return ""
	}
	return joined
}

// server reads the authorization server's metadata from the addresses RFC 8414
// and OpenID Connect publish it at, and refuses one that names another issuer,
// has no PKCE, or lists an address the platform will not use.
func (f *fetcher) server(ctx context.Context, endpoint, issuer string) (*server, error) {
	const what = "sign-in service"
	at, err := f.vet(ctx, what, issuer)
	if err != nil {
		return nil, err
	}
	if at.RawQuery != "" {
		return nil, notTrusted("The %s of %s is not named by a plain address.", what, hostOf(endpoint))
	}
	for _, address := range serverPlaces(at) {
		var s server
		found, err := f.document(ctx, what+"'s details", address, &s)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if s.Issuer != issuer {
			return nil, notTrusted("%s names the sign-in service %s, whose own details name a different one.", hostOf(endpoint), hostOf(issuer))
		}
		return &s, f.check(ctx, &s)
	}
	return nil, failed("The %s of %s, on %s, publishes no details of itself.", what, hostOf(endpoint), hostOf(issuer))
}

func serverPlaces(at *url.URL) []string {
	origin := at.Scheme + "://" + at.Host
	path := strings.TrimSuffix(at.EscapedPath(), "/")
	places := []string{origin + wellKnownServer + path, origin + wellKnownOpenID + path}
	if path != "" {
		places = append(places, origin+path+wellKnownOpenID)
	}
	return places
}

// check refuses a server the platform cannot sign in to safely.
func (f *fetcher) check(ctx context.Context, s *server) error {
	if !slices.Contains(s.ChallengeMethods, pkceS256) {
		return notTrusted("The sign-in service on %s does not say it supports PKCE with S256, which MCP requires.", hostOf(s.Issuer))
	}
	for _, a := range []struct{ what, address string }{
		{"sign-in address", s.AuthorizationEndpoint},
		{"token address", s.TokenEndpoint},
	} {
		if _, err := f.vet(ctx, a.what, a.address); err != nil {
			return err
		}
	}
	if s.RegistrationEndpoint == "" {
		return nil
	}
	_, err := f.vet(ctx, "registration address", s.RegistrationEndpoint)
	return err
}
