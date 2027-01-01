package apigateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
)

const awsTestSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"

func awsToolkit(t *testing.T, change map[string]any) (*Toolkit, *awssigtest.Service) {
	t.Helper()
	s := &awssigtest.Service{Region: "eu-central-1", Name: "execute-api", KeyID: "AKIDEXAMPLE", Secret: awsTestSecret, Then: func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"body": string(body), "sent": r.Header.Get("Authorization")})
	}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	cfg := map[string]any{
		"base_url": srv.URL, "auth_mode": "aws_sigv4", "aws_region": "eu-central-1", "aws_service": "execute-api",
		"aws_access_key_id": "AKIDEXAMPLE", "aws_secret_access_key": awsTestSecret,
	}
	maps.Copy(cfg, change)
	tk := NewMulti(MultiConfig{})
	t.Cleanup(func() { _ = tk.Close() })
	require.NoError(t, tk.AddConnection("orders", cfg))
	return tk, s
}

// TestAWSCallIsSigned calls the tool with what a caller sends: a JSON body, a
// query with a space and a slash in a value, names that order differently once
// they are encoded, and a path with encoded characters.
func TestAWSCallIsSigned(t *testing.T) {
	tk, s := awsToolkit(t, map[string]any{"static_headers": map[string]any{"X-Tenant": "acme"}})
	for _, in := range []InvokeInput{
		{Method: "POST", Path: "/v1/orders", Body: map[string]any{"name": "Zürich", "n": 1}},
		{Method: "POST", Path: "/v1/orders", Body: `{"name":"Zürich"}`},
		{Method: "GET", Path: "/v1/orders", Query: map[string]any{"where": "a b/c+d", "page[size]": "5", "pageToken": "x==", "tag": []any{"b", "a"}}},
		{Method: "GET", Path: "/v1/files/a%2Fb%20c/caf%C3%A9"},
		{Method: "GET", Path: "/v1/orders?q=red+shoes"},
	} {
		in.Connection = "orders"
		res, _, err := tk.handleInvoke(context.Background(), nil, in)
		require.NoError(t, err)
		require.False(t, res.IsError, "%+v: %v", in, res.Content)
	}
	assert.Empty(t, s.Refused())
	require.Len(t, s.Accepted(), 5)
	assert.Equal(t, "acme", s.Accepted()[0].Header.Get("X-Tenant"))
}

// TestAWSCallShowsNoSecret reads the whole answer of a service that repeats the
// Authorization header it got.
func TestAWSCallShowsNoSecret(t *testing.T) {
	tk, s := awsToolkit(t, nil)
	res, out, err := tk.handleInvoke(context.Background(), nil, InvokeInput{Connection: "orders", Method: "GET", Path: "/v1/orders"})
	require.NoError(t, err)
	said, err := json.Marshal(map[string]any{"result": res, "out": out})
	require.NoError(t, err)
	_, signature, _ := strings.Cut(s.Accepted()[0].Header.Get("Authorization"), "Signature=")
	require.Len(t, signature, 64)
	assert.Contains(t, string(said), "AWS4-HMAC-SHA256", "the service repeats what it got")
	assert.NotContains(t, string(said), signature)
	assert.NotContains(t, string(said), awsTestSecret)
}

func TestAWSProbeTellsWhatIsWrong(t *testing.T) {
	cases := map[string]struct {
		change map[string]any
		clock  time.Duration
		ok     bool
		detail string
		state  string
	}{
		"right": {change: map[string]any{"probe_path": "/v1/orders"}, ok: true, detail: "HTTP 200", state: connstate.Healthy},
		"right, at the base": {
			ok: true, detail: "set probe_path to a path that only reads",
		},
		"a wrong secret key": {change: map[string]any{"aws_secret_access_key": "another-secret"}, detail: "aws_secret_access_key does not match", state: connstate.AuthFailed},
		"a wrong region":     {change: map[string]any{"aws_region": "us-east-1"}, detail: "aws_region is not the region", state: connstate.AuthFailed},
		"a wrong service":    {change: map[string]any{"aws_service": "sqs"}, detail: "aws_service is not the name", state: connstate.AuthFailed},
		"an unknown key":     {change: map[string]any{"aws_access_key_id": "AKIDOTHER"}, detail: "AWS does not know aws_access_key_id", state: connstate.AuthFailed},
		"a clock that is off": {
			clock: time.Hour, detail: "the clock of the platform", state: connstate.AuthFailed,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tk, s := awsToolkit(t, c.change)
			s.Now = func() time.Time { return time.Now().Add(c.clock) }
			connstate.Forget(Kind, "orders")
			got := tk.ProbeConnection(context.Background(), "orders")
			assert.Equal(t, c.ok, got.OK, got)
			assert.Contains(t, got.Detail, c.detail)
			assert.NotContains(t, got.Detail+got.Error, "another-secret")
			seen, _ := connstate.Observed(Kind, "orders")
			assert.Equal(t, c.state, seen.State)
			if !c.ok {
				assert.NotEmpty(t, got.Error, "AWS's own words")
			}
		})
	}
}

// TestAWSSignsAStoredFile sends a file of the platform as the whole body and as
// one part of a form: its hash is made before it is sent, and what arrives is it.
func TestAWSSignsAStoredFile(t *testing.T) {
	tk, s := awsToolkit(t, nil)
	tk.SetFiles(requestbody.NewFiles(&cabinet{}, requestbody.AtOnce))
	for _, in := range []InvokeInput{
		{BodyRef: contractRef},
		{Body: map[string]any{"document": map[string]any{"content_ref": contractRef}}, Headers: map[string]string{"Content-Type": "multipart/form-data"}},
	} {
		in.Connection, in.Method, in.Path = "orders", "PUT", "/v1/files/contract.pdf"
		out, refusal := invokeOut(context.Background(), t, tk, in)
		require.Empty(t, refusal)
		assert.Equal(t, http.StatusOK, out.Status, s.Refused())
		assert.Contains(t, fmt.Sprint(out.Body), "%PDF")
	}
	assert.Len(t, s.Accepted(), 2)
}

// TestAWSCallGoesToTheConnectionsHostsOnly: the host is checked before anything
// is signed.
func TestAWSCallGoesToTheConnectionsHostsOnly(t *testing.T) {
	tk, s := awsToolkit(t, nil)
	res, _, err := tk.handleInvoke(context.Background(), nil, InvokeInput{Connection: "orders", Host: "other.example.com", Method: "GET", Path: "/v1/orders"})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.Empty(t, s.Accepted())
}
