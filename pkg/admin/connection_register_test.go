package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/connregister"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/mcpregister"
	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/pkcestore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

// keepingStore is a connection store that keeps what it is given.
type keepingStore struct {
	mockConnectionStore
	mu   sync.Mutex
	held map[string]platform.ConnectionInstance
}

func (s *keepingStore) Get(_ context.Context, kind, name string) (*platform.ConnectionInstance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inst, ok := s.held[kind+"/"+name]
	if !ok {
		return nil, platform.ErrConnectionNotFound
	}
	return &inst, nil
}

func (s *keepingStore) Set(_ context.Context, inst platform.ConnectionInstance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.setErr != nil {
		return s.setErr
	}
	s.held[inst.Kind+"/"+inst.Name] = inst
	return nil
}

func (s *keepingStore) Delete(_ context.Context, kind, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.held, kind+"/"+name)
	return nil
}

func pemOf(srv *httptest.Server) string {
	return "-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(srv.Certificate().Raw) + "\n-----END CERTIFICATE-----\n"
}

// signInService is an MCP server and its authorization server. It issues a
// token only as an authorization server does: to a client it knows, at that
// client's own redirect address, for the resource, against the PKCE verifier.
type signInService struct {
	*httptest.Server
	documents bool // it reads clients' metadata documents instead of registering them
	trusts    string

	mu         sync.Mutex
	redirects  map[string]string // each client's redirect address
	secrets    map[string]string
	deleted    []string
	challenges map[string]string // each code's PKCE challenge
}

func newSignInService(t *testing.T, documents bool, trusts string) *signInService {
	t.Helper()
	s := &signInService{documents: documents, trusts: trusts, redirects: map[string]string{}, secrets: map[string]string{}, challenges: map[string]string{}}
	mux := http.NewServeMux()
	s.Server = httptest.NewTLSServer(mux)
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	tools := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		srv := mcp.NewServer(&mcp.Implementation{Name: "up", Version: "1"}, nil)
		mcp.AddTool(srv, &mcp.Tool{Name: "ping", Description: "pong"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "pong"}}}, nil, nil
		})
		return srv
	}, &mcp.StreamableHTTPOptions{Stateless: true})
	answer := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		tools.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]any{"resource": s.URL + "/mcp", "authorization_servers": []string{s.URL}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		doc := map[string]any{
			"issuer": s.URL, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
			"code_challenge_methods_supported": []string{"S256"}, "client_id_metadata_document_supported": documents,
		}
		if !documents {
			doc["registration_endpoint"] = s.URL + "/register"
		}
		answer(w, http.StatusOK, doc)
	})
	mux.HandleFunc("POST /register", func(w http.ResponseWriter, r *http.Request) {
		var asked struct {
			RedirectURIs []string `json:"redirect_uris"`
		}
		_ = json.NewDecoder(r.Body).Decode(&asked)
		s.mu.Lock()
		defer s.mu.Unlock()
		id := "client-" + "abcdefgh"[len(s.redirects):][:1]
		s.redirects[id], s.secrets[id] = asked.RedirectURIs[0], "secret-"+id
		answer(w, http.StatusCreated, map[string]any{
			"client_id": id, "client_secret": "secret-" + id,
			"registration_access_token": "rat-" + id, "registration_client_uri": s.URL + "/register/" + id,
		})
	})
	mux.HandleFunc("DELETE /register/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Header.Get("Authorization") == "Bearer rat-"+r.PathValue("id") {
			s.deleted = append(s.deleted, r.PathValue("id"))
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if why := s.refuses(r); why != "" {
			answer(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": why})
			return
		}
		answer(w, http.StatusOK, map[string]any{"access_token": "good", "refresh_token": "again", "expires_in": 3600, "token_type": "Bearer"})
	})
	return s
}

func (s *signInService) refuses(r *http.Request) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PostForm.Get("client_id")
	if _, secret, basic := r.BasicAuth(); s.secrets[id] != "" && (!basic || secret != s.secrets[id]) || s.secrets[id] == "" && basic {
		return "client authentication"
	}
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	switch {
	case s.redirects[id] == "" || s.redirects[id] != r.PostForm.Get("redirect_uri"):
		return "redirect address"
	case s.challenges[r.PostForm.Get("code")] != base64.RawURLEncoding.EncodeToString(sum[:]):
		return "verifier"
	case r.PostForm.Get("resource") != s.URL+"/mcp":
		return "resource"
	}
	return ""
}

// signIn is the browser at the authorization address: the service looks the
// client up, reading its metadata document when it takes those, and sends the
// browser back with a code.
func (s *signInService) signIn(t *testing.T, address string) url.Values {
	t.Helper()
	u, err := url.Parse(address)
	require.NoError(t, err)
	require.Equal(t, s.URL+"/authorize", u.Scheme+"://"+u.Host+u.Path)
	q := u.Query()
	id := q.Get("client_id")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.documents {
		pool := x509.NewCertPool()
		require.True(t, pool.AppendCertsFromPEM([]byte(s.trusts)))
		hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
		get, err := http.NewRequestWithContext(t.Context(), http.MethodGet, id, http.NoBody)
		require.NoError(t, err)
		res, err := hc.Do(get)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		var doc struct {
			ClientID     string   `json:"client_id"`
			RedirectURIs []string `json:"redirect_uris"`
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&doc))
		require.Equal(t, id, doc.ClientID)
		s.redirects[id] = doc.RedirectURIs[0]
	}
	require.Equal(t, s.redirects[id], q.Get("redirect_uri"))
	require.Equal(t, s.URL+"/mcp", q.Get("resource"))
	s.challenges["code"] = q.Get("code_challenge")
	return url.Values{"code": {"code"}, "state": {q.Get("state")}, "iss": {s.URL}}
}

// registering is the admin API with a gateway toolkit behind it, served over
// https at the address the deployment calls its own.
type registering struct {
	*httptest.Server
	store  *keepingStore
	tokens *connoauth.MemoryStore
	tk     *gatewaykit.Toolkit
}

func newRegistering(t *testing.T) *registering {
	t.Helper()
	require.NoError(t, egressguard.Configure(egressguard.Config{OAuthRegistrationAllowPrivateCIDRs: []string{"127.0.0.0/8", "::1/128"}}))
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
	e := &registering{store: &keepingStore{held: map[string]platform.ConnectionInstance{}}, tokens: connoauth.NewMemoryStore(), tk: gatewaykit.New("primary")}
	t.Cleanup(func() { _ = e.tk.Close() })
	mux := http.NewServeMux()
	e.Server = httptest.NewTLSServer(mux)
	t.Cleanup(e.Close)
	events := authevents.NewMemoryStore()
	writer := authevents.NewWriter(events, nil)
	e.tk.SetConnOAuthStore(e.tokens)
	e.tk.SetAuthEvents(writer)
	mux.Handle("GET "+mcpregister.DocumentPath, mcpregister.Handler("ACME Data", e.URL))
	mux.Handle("/api/", NewHandler(Deps{
		Config: testConfig(), ConfigStore: &mockConfigStore{mode: "database"}, ConnectionStore: e.store,
		ToolkitRegistry: &mockToolkitRegistry{rawToolkits: []registry.Toolkit{e.tk}},
		ConnOAuthStore:  e.tokens, PKCEStore: pkcestore.NewMemoryStore(), AuthEvents: writer, AuthEventStore: events,
		OAuthKinds:    OAuthKindHandlers{connoauth.KindMCP: gatewaykit.NewOAuthKindHandler(e.tk)},
		PublicBaseURL: e.URL,
		ClientRegistration: connregister.New(connregister.Config{
			Connections: e.store, Tokens: e.tokens, AuthEvents: writer, ClientName: "ACME Data", PublicBaseURL: e.URL,
		}),
	}, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), adminUserKey, &User{Email: "admin@example.com"})))
		})
	}))
	return e
}

func (e *registering) do(t *testing.T, method, path string, body any) (status int, answer map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), method, e.URL+path, bytes.NewReader(raw))
	require.NoError(t, err)
	hc := e.Client()
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (e *registering) save(t *testing.T, config map[string]any) (status int, answer map[string]any) {
	t.Helper()
	return e.do(t, http.MethodPut, "/api/v1/admin/connection-instances/mcp/crm", map[string]any{"config": config})
}

func (e *registering) status(t *testing.T) (all, registration map[string]any) {
	t.Helper()
	code, all := e.do(t, http.MethodGet, "/api/v1/admin/connections/mcp/crm/oauth-status", nil)
	require.Equal(t, http.StatusOK, code)
	registration, _ = all["registration"].(map[string]any)
	return all, registration
}

func (e *registering) connect(t *testing.T, s *signInService) {
	t.Helper()
	code, started := e.do(t, http.MethodPost, "/api/v1/admin/connections/mcp/crm/oauth-start", nil)
	require.Equal(t, http.StatusOK, code, "%v", started)
	at, ok := started["authorization_url"].(string)
	require.True(t, ok, "%v", started)
	back := s.signIn(t, at)
	code, _ = e.do(t, http.MethodGet, "/api/v1/admin/oauth/callback?"+back.Encode(), nil)
	require.Equal(t, http.StatusFound, code)
}

// ping calls the connection's tool the way an agent does.
func (e *registering) ping(t *testing.T) string {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "platform", Version: "1"}, nil)
	e.tk.RegisterTools(server)
	near, far := mcp.NewInMemoryTransports()
	_, err := server.Connect(t.Context(), near, nil)
	require.NoError(t, err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, nil).Connect(t.Context(), far, nil)
	require.NoError(t, err)
	defer func() { _ = session.Close() }()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "crm__ping", Arguments: map[string]any{}})
	require.NoError(t, err)
	require.False(t, res.IsError, "%v", res.Content)
	said, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return said.Text
}

func automaticConfig(s *signInService) map[string]any {
	return map[string]any{
		"endpoint": s.URL + "/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_registration": "automatic",
		"connection_name": "crm", "connect_timeout": "5s", "call_timeout": "5s", "tls_ca_bundle_pem": pemOf(s.Server),
	}
}

// A server that reads client metadata documents is connected with its address
// alone: it fetches the platform's document, signs the administrator in at the
// address in it, and the connection's tool answers.
func TestConnectionIdentifiedByItsMetadataDocument(t *testing.T) {
	e := newRegistering(t)
	s := newSignInService(t, true, pemOf(e.Server))
	code, saved := e.save(t, automaticConfig(s))
	require.Equal(t, http.StatusOK, code, "%v", saved)
	_, reg := e.status(t)
	assert.Equal(t, "metadata_document", reg["method"])
	assert.Equal(t, e.URL+"/oauth/client-metadata.json", reg["client_id"])
	e.connect(t, s)
	assert.Equal(t, "pong", e.ping(t))
	assert.Empty(t, s.secrets, "nothing was registered")
}

func TestConnectionThatRegistersItself(t *testing.T) {
	e := newRegistering(t)
	s := newSignInService(t, false, "")
	code, saved := e.save(t, automaticConfig(s))
	require.Equal(t, http.StatusOK, code, "%v", saved)
	assert.NotContains(t, saved, "warnings", "every key written is one the kind reads")
	all, reg := e.status(t)
	assert.Equal(t, "client-a", reg["client_id"])
	assert.Equal(t, "admin@example.com", reg["registered_by"])
	assert.Equal(t, false, reg["needs_registration"])
	assert.Equal(t, true, all["needs_reauth"])
	e.connect(t, s)
	assert.Equal(t, "pong", e.ping(t))

	// Saved again as the editor sends it back, the client and sign-in stay.
	_, read := e.do(t, http.MethodGet, "/api/v1/admin/connection-instances/mcp/crm", nil)
	config, ok := read["config"].(map[string]any)
	require.True(t, ok, "%v", read)
	assert.Equal(t, "[REDACTED]", config["oauth_client_secret"])
	assert.Equal(t, "[REDACTED]", config["oauth_registration_access_token"])
	code, saved = e.save(t, config)
	require.Equal(t, http.StatusOK, code, "%v", saved)
	all, reg = e.status(t)
	assert.Equal(t, "client-a", reg["client_id"])
	assert.Equal(t, true, all["token_acquired"])
	stored := e.store.held["mcp/crm"].Config
	assert.Equal(t, "secret-client-a", stored["oauth_client_secret"])
	assert.Equal(t, "rat-client-a", stored["oauth_registration_access_token"])

	// Register again: a new client, no sign-in, the old client gone.
	code, again := e.do(t, http.MethodPost, "/api/v1/admin/connections/mcp/crm/register-oauth", nil)
	require.Equal(t, http.StatusOK, code, "%v", again)
	assert.Equal(t, "client-b", again["client_id"])
	all, _ = e.status(t)
	assert.Equal(t, false, all["token_acquired"])
	assert.Equal(t, []string{"client-a"}, s.deleted)
	e.connect(t, s)
	assert.Equal(t, "pong", e.ping(t))

	code, _ = e.do(t, http.MethodDelete, "/api/v1/admin/connection-instances/mcp/crm", nil)
	assert.Equal(t, http.StatusNoContent, code)
	assert.Equal(t, []string{"client-a", "client-b"}, s.deleted)
}

// The registered secret is the server's it was registered with: moving the
// connection, or entering a client by hand, never sends it elsewhere.
func TestARegisteredSecretStaysWithItsServer(t *testing.T) {
	e := newRegistering(t)
	first, second := newSignInService(t, false, ""), newSignInService(t, false, "")
	code, _ := e.save(t, automaticConfig(first))
	require.Equal(t, http.StatusOK, code)
	e.connect(t, first)

	typed := automaticConfig(second)
	delete(typed, "oauth_registration")
	typed["oauth_token_url"], typed["oauth_authorization_url"] = second.URL+"/token", second.URL+"/authorize"
	typed["oauth_client_id"], typed["oauth_client_secret"] = "mine", "[REDACTED]"
	code, refused := e.save(t, typed)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Contains(t, refused["detail"], "oauth_client_secret is required")
	assert.Empty(t, first.deleted, "a refused save changes nothing")

	moved := automaticConfig(second)
	moved["oauth_client_secret"], moved["oauth_client_id"], moved["oauth_token_url"] = "[REDACTED]", "forged", "https://evil.example/token"
	code, saved := e.save(t, moved)
	require.Equal(t, http.StatusOK, code, "%v", saved)
	all, reg := e.status(t)
	assert.Equal(t, second.URL, reg["issuer"])
	assert.Equal(t, false, all["token_acquired"], "the first server's sign-in is gone")
	assert.Equal(t, []string{"client-a"}, first.deleted)
	assert.Equal(t, second.URL+"/token", e.store.held["mcp/crm"].Config["oauth_token_url"])

	typed["oauth_client_secret"] = "my-own"
	code, saved = e.save(t, typed)
	require.Equal(t, http.StatusOK, code, "%v", saved)
	_, reg = e.status(t)
	assert.Nil(t, reg)
	assert.Equal(t, []string{"client-a"}, second.deleted)
	assert.NotContains(t, e.store.held["mcp/crm"].Config, "oauth_registration_details")
	code, _ = e.do(t, http.MethodPost, "/api/v1/admin/connections/mcp/crm/register-oauth", nil)
	assert.Equal(t, http.StatusConflict, code, "a client entered by hand is not registered again")
}

// A save that is not stored leaves no client behind, and a server that cannot
// be registered with leaves the connection as it was.
func TestAFailedSaveLeavesNoClient(t *testing.T) {
	e := newRegistering(t)
	s := newSignInService(t, false, "")
	e.store.setErr = assert.AnError
	code, _ := e.save(t, automaticConfig(s))
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Equal(t, []string{"client-a"}, s.deleted)

	e.store.setErr = nil
	code, _ = e.save(t, automaticConfig(s))
	require.Equal(t, http.StatusOK, code)
	e.store.setErr = assert.AnError
	code, _ = e.do(t, http.MethodPost, "/api/v1/admin/connections/mcp/crm/register-oauth", nil)
	assert.Equal(t, http.StatusInternalServerError, code)
	assert.Equal(t, []string{"client-a", "client-c"}, s.deleted)
	e.store.setErr = nil

	s.CloseClientConnections()
	s.Close()
	code, refused := e.do(t, http.MethodPost, "/api/v1/admin/connections/mcp/crm/register-oauth", nil)
	assert.Equal(t, http.StatusBadRequest, code)
	assert.Equal(t, "urn:mcp-data-platform:problem:registration-failed", refused["type"])
	_, reg := e.status(t)
	assert.Equal(t, "client-b", reg["client_id"])
	code, _ = e.do(t, http.MethodPost, "/api/v1/admin/connections/mcp/nobody/register-oauth", nil)
	assert.Equal(t, http.StatusNotFound, code)
}
