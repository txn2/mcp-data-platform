package connoauth

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// The keys of a client the platform registered with an MCP server's
// authorization server by itself (#3249). ConfigKeyRegistration is the
// administrator's choice; the two after it are written by the platform and
// never taken from a caller.
const (
	// ConfigKeyRegistration chooses how an mcp connection comes by its client:
	// RegistrationAutomatic, or absent for a client id and secret an
	// administrator enters.
	ConfigKeyRegistration = "oauth_registration"
	// ConfigKeyRegistrationDetails is the registration's own record: who it was
	// made with, when and by whom (Registration).
	ConfigKeyRegistrationDetails = "oauth_registration_details"
	// ConfigKeyRegistrationAccess is what RFC 7592 manages the client
	// with. Encrypted at rest, and sent only to the address it came with.
	ConfigKeyRegistrationAccess = "oauth_registration_access_token"

	// RegistrationAutomatic is ConfigKeyRegistration's one value.
	RegistrationAutomatic = "automatic"
)

// How a registered client is identified (Registration.Method).
const (
	// MethodRegistered is a client the authorization server issued an id to
	// (RFC 7591).
	MethodRegistered = "registered"
	// MethodMetadataDocument is a client identified by the address of the
	// platform's own metadata document.
	MethodMetadataDocument = "metadata_document"
)

// registeredKeys are the keys a registration writes: what an administrator
// types for a client of their own, and the registration's record.
var registeredKeys = []string{
	ConfigKeyTokenURL, ConfigKeyAuthorizationURL, ConfigKeyClientID, ConfigKeyClientSecret,
	ConfigKeyEndpointAuthStyle, ConfigKeyRegistrationDetails, ConfigKeyRegistrationAccess,
}

// Registration is the record of a client the platform registered itself. It is
// nil on a Config whose client an administrator entered.
type Registration struct {
	// Method is MethodRegistered or MethodMetadataDocument, and empty while
	// nothing is registered yet.
	Method string `json:"method,omitempty"`
	// Endpoint is the MCP server's address the registration was made for. A
	// connection whose address is another one has no usable client.
	Endpoint string `json:"endpoint,omitempty"`
	// Issuer is the authorization server's identifier, compared with the iss
	// parameter of an authorization response (RFC 9207).
	Issuer string `json:"issuer,omitempty"`
	// IssRequired says that server always sends iss, so an answer without one
	// did not come from it.
	IssRequired bool `json:"iss_required,omitempty"`
	// Resource is the MCP server as its own metadata names it, sent as the
	// resource parameter of every authorization and token request (RFC 8707).
	Resource string `json:"resource,omitempty"`
	// Scope is what the server asks for, used when the connection names no
	// scope of its own.
	Scope string `json:"scope,omitempty"`
	// ClientURI is where the client is read and deleted (RFC 7592).
	ClientURI string `json:"client_uri,omitempty"`
	// At and By are when it was registered and the administrator who did.
	At time.Time `json:"registered_at,omitzero"`
	By string    `json:"registered_by,omitempty"`
	// SecretExpiresAt is when the client secret stops working, zero for never.
	SecretExpiresAt time.Time `json:"secret_expires_at,omitzero"`
}

// Automatic reports whether config registers its client itself.
func Automatic(config map[string]any) bool {
	return getStringValue(config, ConfigKeyAuthMode) == AuthModeOAuth &&
		getStringValue(config, ConfigKeyRegistration) == RegistrationAutomatic
}

// DropRegistered removes every key a registration writes from config, in place:
// a caller's value under one is never believed.
func DropRegistered(config map[string]any) {
	for _, key := range registeredKeys {
		delete(config, key)
	}
}

// CarryRegistered copies the keys a registration wrote from stored to config,
// in place, so saving a connection again keeps its client.
func CarryRegistered(config, stored map[string]any) {
	for _, key := range registeredKeys {
		if v, ok := stored[key]; ok {
			config[key] = v
		}
	}
}

// RegistrationOf reads the registration's record from config: nil when the
// connection's client was entered by an administrator, and one with no Method
// when it is to be registered and is not yet.
func RegistrationOf(config map[string]any) (*Registration, error) {
	var reg *Registration
	raw, set := config[ConfigKeyRegistration]
	if !set || raw == "" {
		return reg, nil
	}
	if raw != RegistrationAutomatic {
		return nil, fmt.Errorf(ConfigKeyRegistration+" must be %q, or left out to enter a client id and secret: %w",
			RegistrationAutomatic, ErrInvalidConfig)
	}
	reg = &Registration{}
	details, ok := config[ConfigKeyRegistrationDetails]
	if !ok {
		return reg, nil
	}
	body, err := json.Marshal(details)
	if err == nil {
		err = json.Unmarshal(body, reg)
	}
	if err != nil {
		return nil, fmt.Errorf(ConfigKeyRegistrationDetails+" cannot be read: register the client again: %w", ErrInvalidConfig)
	}
	return reg, nil
}

// Map is the record as ConfigKeyRegistrationDetails holds it.
func (r *Registration) Map() map[string]any {
	out := map[string]any{}
	if body, err := json.Marshal(r); err != nil || json.Unmarshal(body, &out) != nil {
		return map[string]any{}
	}
	return out
}

// Registered reports whether the platform has a client under this record.
func (r *Registration) Registered() bool { return r != nil && r.Method != "" }

// withRegistration completes a parsed Config with its registration's record.
// Only an mcp connection has one: the discovery it starts from is MCP's.
func (c Config) withRegistration(kind string, config map[string]any) (Config, error) {
	if kind != KindMCP {
		return c, nil
	}
	reg, err := RegistrationOf(config)
	if err != nil || reg == nil {
		return c, err
	}
	if c.Grant != GrantAuthorizationCode {
		return Config{}, fmt.Errorf(ConfigKeyRegistration+" needs oauth_grant "+GrantAuthorizationCode+": %w", ErrInvalidConfig)
	}
	c.Registration = reg
	if len(c.Scopes) == 0 {
		c.Scopes = strings.Fields(reg.Scope)
	}
	return c, nil
}

// PublicClient reports whether the client has no secret: the authorization
// server registered it without one, or it is identified by its metadata
// document. PKCE is what binds its sign-in.
func (c Config) PublicClient() bool {
	return c.Registration.Registered() && c.ClientSecret == ""
}

// authenticateForm puts the client on a token request's form: its id, its
// secret when the server takes it there, and the resource the token is for.
func (c Config) authenticateForm(form url.Values) {
	form.Set("client_id", c.ClientID)
	if c.EndpointAuthStyle == oauth2.AuthStyleInParams && !c.PublicClient() {
		form.Set("client_secret", c.ClientSecret)
	}
	if c.Registration != nil && c.Registration.Resource != "" {
		form.Set("resource", c.Registration.Resource)
	}
}

// authenticateHeader puts the client's credentials in the Authorization header
// when the server takes them there. A public client sends none.
func (c Config) authenticateHeader(req *http.Request) {
	if c.EndpointAuthStyle != oauth2.AuthStyleInParams && !c.PublicClient() {
		req.SetBasicAuth(c.ClientID, c.ClientSecret)
	}
}

// errorCode is a plain OAuth error code; anything else a server sends as one
// is not repeated.
var errorCode = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)

// ErrorCode is code when it is a plain OAuth error code, and "" when it is not.
func ErrorCode(code string) string {
	if errorCode.MatchString(code) {
		return code
	}
	return ""
}

// refusal is a token endpoint's answer as an error or a log may repeat it. The
// answer of a server the platform found by itself is reduced to its error code:
// it can name the client's secret, or the registration access token this
// request does not hold (#3249).
func (c Config) refusal(body []byte) []byte {
	if c.Registration == nil {
		return body
	}
	var said struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &said) != nil || ErrorCode(said.Error) == "" {
		return nil
	}
	out, err := json.Marshal(said)
	if err != nil {
		return nil
	}
	return out
}

// answered is a token endpoint's 200 as it is decoded. One that carries an error
// anyway is reduced as a refusal is.
func (c Config) answered(body []byte) []byte {
	var said struct {
		Error string `json:"error"`
	}
	if c.Registration == nil || json.Unmarshal(body, &said) != nil || said.Error == "" {
		return body
	}
	if reduced := c.refusal(body); reduced != nil {
		return reduced
	}
	return []byte(`{}`)
}

// RegistrationStatus is what the OAuth status says of a client the platform
// registered itself.
type RegistrationStatus struct {
	// Method is "registered", or "metadata_document" for a client identified by
	// the platform's own metadata document. Empty while nothing is registered.
	Method string `json:"method,omitempty" example:"registered"`
	// Issuer is the authorization server the client is registered with.
	Issuer string `json:"issuer,omitempty" example:"https://login.example.com"`
	// ClientID is the id it was given.
	ClientID string `json:"client_id,omitempty" example:"s6BhdRkqt3"`
	// RegisteredAt and RegisteredBy are when it was registered and by whom.
	RegisteredAt time.Time `json:"registered_at,omitzero"`
	RegisteredBy string    `json:"registered_by,omitempty" example:"admin@example.com"`
	// SecretExpiresAt is when its secret stops working; absent for never.
	SecretExpiresAt time.Time `json:"secret_expires_at,omitzero"`
	// NeedsRegistration is true when signing in again cannot help: the
	// authorization server no longer knows the client, its secret has expired,
	// or none was ever registered.
	NeedsRegistration bool `json:"needs_registration"`
}

// RegistrationStatus describes c's registration, nil when its client was
// entered by an administrator.
func (c Config) RegistrationStatus(now time.Time) *RegistrationStatus {
	r := c.Registration
	if r == nil {
		return nil
	}
	return &RegistrationStatus{
		Method: r.Method, Issuer: r.Issuer, ClientID: c.ClientID,
		RegisteredAt: r.At, RegisteredBy: r.By, SecretExpiresAt: r.SecretExpiresAt,
		NeedsRegistration: !r.Registered() || (!r.SecretExpiresAt.IsZero() && now.After(r.SecretExpiresAt)),
	}
}

// RegisteredConfig is what a finished registration puts in a connection's
// config, in place.
func RegisteredConfig(config map[string]any, c Config, accessToken string) {
	DropRegistered(config)
	style := AuthStyleHeader
	if c.EndpointAuthStyle == oauth2.AuthStyleInParams {
		style = AuthStyleParams
	}
	maps.Copy(config, map[string]any{
		ConfigKeyTokenURL: c.TokenURL, ConfigKeyAuthorizationURL: c.AuthorizationURL, ConfigKeyClientID: c.ClientID,
		ConfigKeyEndpointAuthStyle: style, ConfigKeyRegistrationDetails: c.Registration.Map(),
	})
	if c.ClientSecret != "" {
		config[ConfigKeyClientSecret] = c.ClientSecret
	}
	if accessToken != "" {
		config[ConfigKeyRegistrationAccess] = accessToken
	}
}

// GuardedTransport is the transport every request to an address read from a
// server's metadata goes through (#3249): the egress guard, trusting caBundle
// beside the system's roots when there is one. A connection is made for each
// request, since the transport is built for each.
func GuardedTransport(caBundle string) (*http.Transport, error) {
	guard, err := egressguard.ForRegistration()
	if err != nil {
		return nil, fmt.Errorf("connoauth: %w", err)
	}
	t := guard.Transport()
	t.DisableKeepAlives = true
	if caBundle != "" {
		if t.TLSClientConfig, err = trusting(caBundle); err != nil {
			return nil, err
		}
	}
	return t, nil
}
