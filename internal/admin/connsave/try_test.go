package connsave

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

const kept = "[REDACTED]"

type saved map[string]map[string]any

func (saved) List(context.Context) ([]platform.ConnectionInstance, error) { return nil, nil }

func (s saved) Get(_ context.Context, kind, name string) (*platform.ConnectionInstance, error) {
	config, ok := s[kind+"/"+name]
	if !ok {
		return nil, platform.ErrConnectionNotFound
	}
	return &platform.ConnectionInstance{Kind: kind, Name: name, Config: config}, nil
}

type secretsOf map[string]secretstore.Secret

func (s secretsOf) Get(_ context.Context, name string) (secretstore.Secret, error) {
	if sec, ok := s[name]; ok {
		return sec, nil
	}
	return secretstore.Secret{}, secretstore.ErrNotFound
}
func (secretsOf) Waiting(context.Context) ([]string, error) { return nil, nil }

type noToolkits struct{}

func (noToolkits) All() []registry.Toolkit { return nil }

func service(conns saved) Service {
	return Service{Stored: conns, Toolkits: noToolkits{}, Secrets: secretsOf{
		"shop-key": {Name: "shop-key", AllowConnections: []string{"shop"}},
	}}
}

// upstream answers 200 to the key "right" and 401 to every other, repeating
// what it was sent.
func upstream(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	calls := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer right" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, "no such key "+r.Header.Get("Authorization"))
			return
		}
		_, _ = io.WriteString(w, "{}")
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func try(t *testing.T, s Service, kind, name string, config map[string]any) Outcome {
	t.Helper()
	out, err := s.Try(context.Background(), kind, name, config, nil)
	require.NoError(t, err)
	return out
}

func TestSettingsAreTriedAndNothingIsKept(t *testing.T) {
	srv, _ := upstream(t)
	s := service(saved{})
	config := func(key string) map[string]any {
		return map[string]any{"base_url": srv.URL, "auth_mode": "bearer", "credential": key}
	}
	assert.Equal(t, Works, try(t, s, "api", "shop", config("right")).State)
	refused := try(t, s, "api", "shop", config("wrong-key-1234"))
	assert.Equal(t, Refused, refused.State)
	assert.NotContains(t, refused.Detail+refused.Error, "wrong-key-1234")
	assert.NotContains(t, refused.Detail+refused.Error, connstate.TrialPrefix)

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	down := try(t, s, "api", "shop", map[string]any{"base_url": gone.URL, "auth_mode": "none"})
	assert.Equal(t, Down, down.State)
	assert.NotEmpty(t, down.Error)

	_, seen := connstate.Observed("api", "shop")
	assert.False(t, seen, "a try says nothing of the connection that is saved")
	_, seen = connstate.Observed("api", connstate.TrialPrefix+"shop")
	assert.False(t, seen)
}

func TestAKeptSecretGoesOnlyWhereItWasSavedFor(t *testing.T) {
	home, homeCalls := upstream(t)
	other, otherCalls := upstream(t)
	conns := saved{"api/shop": {
		"base_url": home.URL + "/v1", "auth_mode": "bearer", "credential": "right", "static_headers": map[string]any{"X-Account": "acct-9"},
	}}
	with := func(change map[string]any) map[string]any {
		config := map[string]any{"base_url": home.URL + "/v1", "auth_mode": "bearer", "credential": kept, "static_headers": map[string]any{"X-Account": kept}}
		maps.Copy(config, change)
		return config
	}
	s := service(conns)
	assert.Equal(t, Works, try(t, s, "api", "shop", with(map[string]any{"base_url": home.URL + "/v2"})).State, "the same host")
	before := homeCalls.Load()

	for name, change := range map[string]map[string]any{
		"another host":          {"base_url": other.URL},
		"another host besides":  {"additional_hosts": []any{"other.example.com"}},
		"another CA":            {"tls_ca_bundle_pem": "x"},
		"a new sign-in address": {"auth_mode": "session_login", "session_login_url": other.URL, "session_login_body": "{}", "session_token_source": "body:t"},
	} {
		out, err := s.Try(context.Background(), "api", "shop", with(change), nil)
		if err != nil {
			continue // refused by the rules of the kind before anything is asked
		}
		assert.Equal(t, EnterAgain, out.State, name)
		assert.Equal(t, []string{"credential", "static_headers.X-Account"}, out.Fields, name)
	}
	out := try(t, s, "api", "shop", with(map[string]any{"base_url": other.URL, "credential": "right"}))
	assert.Equal(t, EnterAgain, out.State, "one of two is still the kept one")
	assert.Equal(t, []string{"static_headers.X-Account"}, out.Fields)
	assert.Equal(t, EnterAgain, try(t, s, "api", "new", with(nil)).State, "a new connection has nothing kept")
	assert.Zero(t, otherCalls.Load())
	assert.Equal(t, before, homeCalls.Load())
}

func TestAStoredSecretGoesOnlyToASavedAddress(t *testing.T) {
	home, _ := upstream(t)
	other, otherCalls := upstream(t)
	t.Cleanup(func() { secretref.SetConnectionSource(nil) })
	secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		assert.Equal(t, "shop-key on shop", name+" on "+connection, "read as the connection it is for")
		return "right", nil
	})
	config := func(at string) map[string]any {
		return map[string]any{"base_url": at, "auth_mode": "bearer", "credential": "{{secret:shop-key}}"}
	}
	s := service(saved{"api/shop": config(home.URL)})
	assert.Equal(t, Works, try(t, s, "api", "shop", config(home.URL)).State)
	out := try(t, s, "api", "shop", config(other.URL))
	assert.Equal(t, EnterAgain, out.State)
	assert.Equal(t, []string{"credential"}, out.Fields)
	assert.Equal(t, EnterAgain, try(t, service(saved{}), "api", "shop", config(other.URL)).State)
	assert.Zero(t, otherCalls.Load())
	_, err := s.Try(context.Background(), "api", "elsewhere", config(home.URL), nil)
	assert.Error(t, err, "another connection may not use it")

	google := func(at string) map[string]any {
		return map[string]any{
			"base_url": at, "google_service_account_secret": "shop-key", "oauth_token_url": home.URL + "/token",
			"oauth_scope": "https://www.googleapis.com/auth/spreadsheets",
		}
	}
	s = service(saved{"api/shop": google(home.URL)})
	out = try(t, s, "api", "shop", google(other.URL))
	assert.Equal(t, EnterAgain, out.State, "a key file named by its secret is one too")
	assert.Equal(t, []string{"google_service_account_secret"}, out.Fields)
	assert.Contains(t, try(t, s, "api", "shop", google(home.URL)).Error, "service account", "at the saved address it is read and judged")
	assert.Zero(t, otherCalls.Load())
}

// A tried connection of each kind reads the key file its settings name.
func TestATryReadsTheStoredKeyFile(t *testing.T) {
	home, _ := upstream(t)
	t.Cleanup(func() { secretref.SetConnectionSource(nil) })
	for kind, address := range map[string]string{"api": "base_url", "graphql": "endpoint_url"} {
		read := 0
		secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
			read++
			assert.Equal(t, "shop-key on shop", name+" on "+connection)
			return "no key file", nil
		})
		config := map[string]any{
			address: home.URL, "google_service_account_secret": "shop-key", "oauth_token_url": home.URL + "/token",
			"oauth_scope": "https://www.googleapis.com/auth/spreadsheets",
		}
		out := try(t, service(saved{kind + "/shop": config}), kind, "shop", maps.Clone(config))
		assert.NotZero(t, read, "%s: %+v", kind, out)
		assert.NotContains(t, out.Error+out.Detail, "no key file", kind)
	}
}

func TestAPersonSignsInAfterTheSave(t *testing.T) {
	out := try(t, service(saved{}), "mcp", "chat", map[string]any{
		"endpoint": "https://chat.example.com/mcp", "auth_mode": "oauth", "oauth_grant": "authorization_code", "oauth_registration": "automatic",
	})
	assert.Equal(t, SignIn, out.State)
}

func TestTheToolsOfAnMCPServerAreListed(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "chat", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "send", Description: "Send a message"},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return nil, nil, nil
		})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	defer srv.Close()
	out := try(t, service(saved{}), "mcp", "chat", map[string]any{"endpoint": srv.URL})
	require.Equal(t, Works, out.State, out.Error)
	require.Len(t, out.Tools, 1)
	assert.Equal(t, "chat__send", out.Tools[0].LocalName)
}

func TestTheBucketsOfAFileStoreAreListed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = io.WriteString(w, `<ListAllMyBucketsResult><Buckets><Bucket><Name>reports</Name></Bucket><Bucket><Name>raw</Name></Bucket></Buckets></ListAllMyBucketsResult>`)
	}))
	defer srv.Close()
	out := try(t, service(saved{}), "s3", "files", map[string]any{
		"endpoint": srv.URL, "region": "us-east-1", "access_key_id": "id", "secret_access_key": "key-of-the-store", "use_path_style": true, "bucket_prefix": "rep",
	})
	require.Equal(t, Works, out.State, out.Error)
	assert.Equal(t, []string{"reports", "raw"}, out.Names.Buckets, "with the ones the start of the name leaves out")
}

// The answer to a refused key says so; one that has the key and does not let
// it list is no refusal of the key.
func TestAFileStoreRefusesAKey(t *testing.T) {
	code := "SignatureDoesNotMatch"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "<Error><Code>"+code+"</Code><Message>No.</Message></Error>")
	}))
	defer srv.Close()
	config := map[string]any{
		"endpoint": srv.URL, "region": "us-east-1", "access_key_id": "id", "secret_access_key": "key-of-the-store", "use_path_style": true,
	}
	out := try(t, service(saved{}), "s3", "files", config)
	assert.Equal(t, Refused, out.State, out.Error)
	code = "AccessDenied"
	out = try(t, service(saved{}), "s3", "files", config)
	assert.Equal(t, Down, out.State, out.Error)
}

// A try of AWS settings says which one is wrong, in a state the page reads as a
// refused key, and shows no key (#3754).
func TestAWSRefusesAKey(t *testing.T) {
	srv := httptest.NewServer(&awssigtest.Service{Region: "eu-central-1", Name: "sqs", KeyID: "AKIDEXAMPLE", Secret: "the-secret-key"})
	defer srv.Close()
	config := func(change map[string]any) map[string]any {
		out := map[string]any{
			"base_url": srv.URL, "auth_mode": "aws_sigv4", "aws_region": "eu-central-1", "aws_service": "sqs",
			"aws_access_key_id": "AKIDEXAMPLE", "aws_secret_access_key": "the-secret-key",
		}
		maps.Copy(out, change)
		return out
	}
	out := try(t, service(saved{}), "api", "queues", config(nil))
	assert.Equal(t, Works, out.State, out)
	for change, says := range map[string]string{"aws_secret_access_key": "aws_secret_access_key does not match", "aws_region": "aws_region is not the region"} {
		out = try(t, service(saved{}), "api", "queues", config(map[string]any{change: "us-east-1"}))
		assert.Equal(t, Refused, out.State, out)
		assert.Contains(t, out.Detail, says)
		assert.NotEmpty(t, out.Error)
		assert.NotContains(t, out.Detail+out.Error, "the-secret-key")
	}
	out = try(t, service(saved{"api/queues": config(nil)}), "api", "queues", config(map[string]any{"aws_secret_access_key": kept, "base_url": "https://other.example.com"}))
	assert.Equal(t, EnterAgain, out.State, "a kept key signs for the address it was saved for")
	assert.Equal(t, []string{"aws_secret_access_key"}, out.Fields)
}

func TestTheAnswerOfASignInTellsNoSecret(t *testing.T) {
	const token = "session-token-0123456789"
	signedOut := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/out" {
			signedOut.Add(1)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "right") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write(body)
			return
		}
		w.Header().Set("X-Session", token)
		_, _ = io.WriteString(w, `{"credentials":{"token":"`+token+`","sites":[{"id":7}]},"ok":true,"none":null}`)
	}))
	defer srv.Close()
	config := func(secret string) map[string]any {
		return map[string]any{
			"base_url": srv.URL, "auth_mode": "session_login", "session_login_url": "/in",
			"session_login_body": `{"password":"{{secret}}"}`, "session_login_secret": secret, "session_logout_url": "/out",
		}
	}
	s := service(saved{})
	out, places, err := s.TrySignIn(context.Background(), "api", "shop", config("right"))
	require.NoError(t, err)
	require.Equal(t, Works, out.State, out.Error)
	said, err := json.Marshal(places)
	require.NoError(t, err)
	assert.NotContains(t, string(said), token)
	sources := make([]string, 0, len(places))
	for _, p := range places {
		sources = append(sources, p.Source)
	}
	assert.Equal(t, []string{"header:X-Session", "body:credentials.sites.0.id", "body:credentials.token", "body:ok"}, sources)
	assert.Zero(t, signedOut.Load(), "without a place for the token there is nothing to sign out")

	known := config("right")
	known["session_token_source"] = "body:credentials.token"
	_, _, err = s.TrySignIn(context.Background(), "api", "shop", known)
	require.NoError(t, err)
	assert.EqualValues(t, 1, signedOut.Load())

	out, _, err = s.TrySignIn(context.Background(), "api", "shop", config("wrong-pass-77"))
	require.NoError(t, err)
	assert.Equal(t, Refused, out.State)
	assert.NotContains(t, out.Error, "wrong-pass-77")
}

// The catalogs of a Trino server are listed, with the schemas of the one that
// is set; a server that refuses to list them still works.
func TestTheCatalogsOfATrinoServerAreListed(t *testing.T) {
	refuseSchemas := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost { // a server queues a statement first
			body, _ := io.ReadAll(r.Body)
			_, _ = io.WriteString(w, `{"id":"q","nextUri":"http://`+r.Host+`/v1/next?s=`+url.QueryEscape(string(body))+`","stats":{"state":"QUEUED"}}`)
			return
		}
		statement := strings.ToUpper(r.URL.Query().Get("s"))
		data := `[["1"]]`
		switch {
		case strings.Contains(statement, "SHOW CATALOGS"):
			data = `[["hive"],["memory"]]`
		case strings.Contains(statement, "SHOW SCHEMAS") && refuseSchemas:
			_, _ = io.WriteString(w, `{"id":"q","error":{"message":"Access Denied","errorName":"PERMISSION_DENIED","errorType":"USER_ERROR"},"stats":{"state":"FAILED"}}`)
			return
		case strings.Contains(statement, "SHOW SCHEMAS"):
			data = `[["sales"]]`
		}
		_, _ = io.WriteString(w, `{"id":"q","columns":[{"name":"c","type":"varchar","typeSignature":{"rawType":"varchar","arguments":[]}}],"data":`+data+`,"stats":{"state":"FINISHED"}}`)
	}))
	defer srv.Close()
	at, err := url.Parse(srv.URL)
	require.NoError(t, err)
	port, err := strconv.Atoi(at.Port())
	require.NoError(t, err)
	ask := func(catalog string) *Names {
		out := try(t, service(saved{}), "trino", "lake", map[string]any{"host": at.Hostname(), "port": port, "user": "svc", "ssl": false, "catalog": catalog})
		require.Equal(t, Works, out.State, out.Error)
		return out.Names
	}
	names := ask("hive")
	assert.Equal(t, []string{"hive", "memory"}, names.Catalogs)
	assert.Equal(t, []string{"sales"}, names.Schemas)
	assert.Empty(t, ask("gone").Schemas, "a catalog that is not there has none")
	refuseSchemas = true
	names = ask("hive")
	assert.Equal(t, []string{"hive", "memory"}, names.Catalogs)
	assert.NotEmpty(t, names.Error)
}

func TestOnlyKindsWithASessionTryItsSignIn(t *testing.T) {
	_, _, err := service(saved{}).TrySignIn(context.Background(), "trino", "lake", map[string]any{})
	assert.Equal(t, http.StatusBadRequest, refusal(t, err).Status)
}
