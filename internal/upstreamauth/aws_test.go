package upstreamauth

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
)

const (
	awsKeyID  = "AKIDEXAMPLE"
	awsSecret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
)

func awsConfig(t *testing.T, base string, change map[string]any) Config {
	t.Helper()
	cfg := map[string]any{
		"auth_mode": "aws_sigv4", "aws_region": " eu-central-1 ", "aws_service": "sqs",
		"aws_access_key_id": awsKeyID, "aws_secret_access_key": awsSecret,
	}
	maps.Copy(cfg, change)
	c, err := Parse("api", "apigateway", base, cfg)
	require.NoError(t, err)
	c.ConnectionName = "conn"
	return c
}

func awsService(t *testing.T, then http.HandlerFunc) (s *awssigtest.Service, base string) {
	t.Helper()
	s = &awssigtest.Service{Region: "eu-central-1", Name: "sqs", KeyID: awsKeyID, Secret: awsSecret, Then: then}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv.URL
}

// getOf is a request for what is at an address.
func getOf(t *testing.T, address string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, http.NoBody)
	require.NoError(t, err)
	return req
}

// TestAWSReservesItsHeaders covers the criterion that a caller sets neither
// Authorization nor an X-Amz-* header, in any case, but for the two that name an
// operation.
func TestAWSReservesItsHeaders(t *testing.T) {
	c := awsConfig(t, "https://sqs.example.com", nil)
	for _, name := range []string{"Authorization", "authorization", "X-Amz-Date", "X-AMZ-Security-Token", "x-amz-content-sha256", "X-Amz-Copy-Source"} {
		require.ErrorContains(t, c.ValidateCustomHeaders(map[string]string{name: "x"}), "reserved", name)
		c.StaticHeaders = map[string]string{name: "x"}
		require.Error(t, c.ValidateStaticHeaders(), name)
		c.StaticHeaders = nil
	}
	require.NoError(t, c.ValidateCustomHeaders(map[string]string{"X-Tenant": "acme", "X-Amzn-Trace-Id": "1"}))
	operation := map[string]string{"X-Amz-Target": "DynamoDB_20120810.ListTables", "x-amz-invocation-type": "Event"}
	require.NoError(t, c.ValidateCustomHeaders(operation))
	c.StaticHeaders = operation
	require.NoError(t, c.ValidateStaticHeaders())
	c.StaticHeaders = nil

	other := Config{AuthMode: AuthModeBearer, Credential: "x"}
	require.NoError(t, other.ValidateCustomHeaders(map[string]string{"X-Amz-Date": "x"}), "another mode keeps none of them")
}

// TestAWSSignsWhatIsSent goes through the whole client, with everything that
// changes a request on its way: the path secret, a static header that names a
// stored secret, and the trace headers.
func TestAWSSignsWhatIsSent(t *testing.T) {
	installSecrets(t, map[string]string{"aws-key": awsSecret, "tenant": "tenant-secret-value", "tail": "tail-secret-value"})
	s, base := awsService(t, nil)
	ctx, redactor := secretref.WithRedactor(context.Background())
	c := awsConfig(t, base, map[string]any{
		"aws_secret_access_key": "{{secret:aws-key}}", "path_secret": "{{secret:tail}}",
		"static_headers": map[string]any{"X-Tenant": "{{secret:tenant}}"},
	})
	require.NoError(t, c.Validate())
	auth, err := NewAuthenticator(c)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/a%2Fb?q=red+shoes&page[size]=1&pageToken=2", strings.NewReader(`{"n":1}`))
	require.NoError(t, err)
	req.Header.Set("X-Tenant", "{{secret:tenant}}")
	req.Header.Set("X-Amz-Target", "Orders_20260101.PutOrder")
	require.NoError(t, auth.Apply(req))
	resp, err := NewHTTPClient(c).Do(req)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, s.Refused())
	got := s.Accepted()
	require.Len(t, got, 1)
	assert.Equal(t, "tenant-secret-value", got[0].Header.Get("X-Tenant"))
	assert.Equal(t, "Orders_20260101.PutOrder", got[0].Header.Get("X-Amz-Target"))
	assert.Contains(t, got[0].Header.Get("Authorization"), "x-amz-target", "the name of the operation is signed")
	assert.True(t, strings.HasSuffix(got[0].URL.Path, "/tail-secret-value"))
	assert.Empty(t, req.Header.Get("Authorization"), "the caller's request does not hold the signature")
	assert.Empty(t, req.Header.Get("X-Amz-Date"))

	redacted := redactor.String("got " + got[0].Header.Get("Authorization") + " " + awsSecret)
	assert.NotContains(t, redacted, awsSecret)
	_, signature, _ := strings.Cut(got[0].Header.Get("Authorization"), "Signature=")
	require.Len(t, signature, 64)
	assert.NotContains(t, redacted, signature, "an upstream that repeats its request shows no signature")
}

// TestAWSRotatedSecretIsUsedAtOnce: a signer that keeps the day's key by the key
// ID goes on with the old secret.
func TestAWSRotatedSecretIsUsedAtOnce(t *testing.T) {
	secrets := installSecrets(t, map[string]string{"aws-key": "an-old-secret-key"})
	s, base := awsService(t, nil)
	client := NewHTTPClient(awsConfig(t, base, map[string]any{"aws_secret_access_key": "{{secret:aws-key}}"}))
	ask := func() int {
		resp, err := client.Do(getOf(t, base+"/"))
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	assert.Equal(t, http.StatusBadRequest, ask())
	secrets.set("aws-key", awsSecret)
	assert.Equal(t, http.StatusOK, ask(), s.Refused())
}

// TestAWSDoesNotFollowARedirect: a signature is good for one address, and the
// request goes to the connection's hosts only.
func TestAWSDoesNotFollowARedirect(t *testing.T) {
	asked := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked++ }))
	defer other.Close()
	_, base := awsService(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", other.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	resp, err := NewHTTPClient(awsConfig(t, base, nil)).Do(getOf(t, base+"/"))
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
	assert.Zero(t, asked)
}

// TestAWSRequestThatCannotBeSigned is not sent, says why, and leaves the
// connection's state alone.
func TestAWSRequestThatCannotBeSigned(t *testing.T) {
	secrets := installSecrets(t, map[string]string{"aws-key": "two words"})
	s, base := awsService(t, nil)
	send := func(c Config, body io.Reader, query string) string {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/?"+query, body)
		require.NoError(t, err)
		resp, err := NewHTTPClient(c).Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		require.Error(t, err)
		return err.Error()
	}
	c := awsConfig(t, base, nil)
	c.ConnectionName = "queues-unsigned"
	assert.Contains(t, send(c, io.NopCloser(strings.NewReader("a stream")), ""), "can be read only once")
	assert.Contains(t, send(c, http.NoBody, "X-Amz-Signature=1"), "made elsewhere")
	_, seen := connstate.Observed("api", "queues-unsigned")
	assert.False(t, seen, "a request that was not sent says nothing about the service")

	c = awsConfig(t, base, map[string]any{"aws_secret_access_key": "{{secret:aws-key}}"})
	said := send(c, http.NoBody, "")
	assert.Contains(t, said, "a space or a line break")
	assert.NotContains(t, said, "two words")
	secrets.allow["aws-key"] = "another"
	assert.Contains(t, send(c, http.NoBody, ""), `may not be used by connection "conn"`)
	assert.Empty(t, s.Accepted())
	assert.Empty(t, s.Refused(), "nothing reached the service")
}

// TestAWSSecretIsInNoLogAndNoError captures every log line of a call that works,
// of one that is refused and of one that reaches nobody.
func TestAWSSecretIsInNoLogAndNoError(t *testing.T) {
	var logs bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(before)
	s, base := awsService(t, nil)
	var said strings.Builder
	for _, c := range []struct{ base, region string }{{base, "eu-central-1"}, {base, "us-east-1"}, {"http://127.0.0.1:1", "eu-central-1"}} {
		resp, err := NewHTTPClient(awsConfig(t, c.base, map[string]any{"aws_region": c.region})).Do(getOf(t, c.base+"/"))
		if err != nil {
			_, _ = said.WriteString(err.Error())
			continue
		}
		_ = resp.Body.Close()
	}
	require.Len(t, s.Accepted(), 1)
	_, signature, _ := strings.Cut(s.Accepted()[0].Header.Get("Authorization"), "Signature=")
	require.NotEmpty(t, said.String())
	for _, never := range []string{awsSecret, signature, "AWS4-HMAC-SHA256"} {
		assert.NotContains(t, logs.String()+said.String(), never)
	}
}

// TestReadRefusalIsOfAWSOnly: another mode's answer is not read.
func TestReadRefusalIsOfAWSOnly(t *testing.T) {
	const body = `{"__type":"UnrecognizedClientException","message":"The security token included in the request is invalid."}`
	said, cause := ReadRefusal(AuthModeAWSSigV4, http.StatusBadRequest, nil, strings.NewReader(body))
	assert.Contains(t, said, "UnrecognizedClientException")
	assert.Contains(t, cause, "aws_access_key_id")
	unread := strings.NewReader(body)
	said, cause = ReadRefusal(AuthModeBearer, http.StatusBadRequest, nil, unread)
	assert.Empty(t, said+cause)
	assert.Equal(t, len(body), unread.Len())
}
