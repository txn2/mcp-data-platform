package awsauth

import (
	"context"
	"errors"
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
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
)

const (
	testID  = "AKIDEXAMPLE"
	testKey = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
)

func configured(change map[string]any) Config {
	cfg := map[string]any{
		"aws_region": " eu-central-1 ", "aws_service": "sqs", "aws_access_key_id": testID, "aws_secret_access_key": testKey,
	}
	maps.Copy(cfg, change)
	return Parse(cfg)
}

func TestConfigIsJudgedAtSave(t *testing.T) {
	require.NoError(t, configured(nil).Validate("api"))
	require.NoError(t, configured(map[string]any{"aws_secret_access_key": "{{secret:aws-key}}"}).Validate("api"))
	require.NoError(t, configured(map[string]any{"aws_access_key_id": "file-store_1.a"}).Validate("api"))
	require.NoError(t, configured(map[string]any{"aws_access_key_id": "azAZ09"}).Validate("api"), "the ends of what is allowed")
	require.NoError(t, configured(map[string]any{"aws_region": strings.Repeat("a", 64)}).Validate("api"), "the longest name")
	cases := []struct {
		key   string
		value any
		says  string
	}{
		{"aws_region", "", "api: aws_region is required"},
		{"aws_region", "eu central", "aws_region \"eu central\" is not valid"},
		{"aws_region", strings.Repeat("a", 65), "at most 64 characters"},
		{"aws_service", nil, "aws_service is required"},
		{"aws_service", "sqs/aws4_request", "aws_service"},
		{"aws_access_key_id", "", "aws_access_key_id is required"},
		{"aws_access_key_id", "AKID/EXAMPLE", "aws_access_key_id"},
		{"aws_access_key_id", "AKID\r\nX-Other: 1", "aws_access_key_id"},
		{"aws_access_key_id", "ASIAEXAMPLE", "is a temporary key"},
		{"aws_secret_access_key", "", "aws_secret_access_key is required"},
		{"aws_secret_access_key", testKey + "\n", "a space or a line break"},
	}
	for _, c := range cases {
		err := configured(map[string]any{c.key: c.value}).Validate("api")
		require.ErrorContains(t, err, c.says, "%s = %v", c.key, c.value)
		assert.NotContains(t, err.Error(), testKey)
	}
}

func TestReserved(t *testing.T) {
	for name, want := range map[string]bool{
		"X-Amz-Date": true, "x-amz-content-sha256": true, "X-AMZ-Security-Token": true, "X-Amz-Copy-Source": true,
		"X-Amz-Target": false, "x-amz-invocation-type": false, "X-Amzn-Trace-Id": false, "X-Tenant": false,
	} {
		assert.Equal(t, want, Reserved(name), name)
	}
}

func signer(now func() time.Time) Signer {
	return Signer{Config: configured(nil), Prefix: "api", Fill: func(_ context.Context, v string) (string, error) { return v, nil }, Now: now}
}

// TestSignsEachSend signs the same request twice: each copy has the time and the
// signature of its own, so one that waited is not refused as too old.
func TestSignsEachSend(t *testing.T) {
	service := &awssigtest.Service{Region: "eu-central-1", Name: "sqs", KeyID: testID, Secret: testKey}
	srv := httptest.NewServer(service)
	defer srv.Close()
	at := time.Now().Add(-time.Minute)
	s := signer(func() time.Time { at = at.Add(time.Second); return at })
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/", strings.NewReader("Action=ListQueues"))
	require.NoError(t, err)
	for range 2 {
		out, err := s.Sign(req)
		require.NoError(t, err)
		out.Body, err = req.GetBody()
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(out)
		require.NoError(t, err)
		_ = resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode, service.Refused())
	}
	got := service.Accepted()
	require.Len(t, got, 2)
	assert.NotEqual(t, got[0].Header.Get("X-Amz-Date"), got[1].Header.Get("X-Amz-Date"))
	assert.NotEqual(t, got[0].Header.Get("Authorization"), got[1].Header.Get("Authorization"))
	assert.Empty(t, req.Header, "the caller's request holds neither")
}

func TestARequestThatCannotBeSigned(t *testing.T) {
	ctx, redactor := secretref.WithRedactor(t.Context())
	request := func(body io.Reader) *http.Request {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://sqs.example.com/", body)
		require.NoError(t, err)
		return req
	}
	s := signer(time.Now)
	_, err := s.Sign(request(io.NopCloser(strings.NewReader("a stream"))))
	require.ErrorContains(t, err, "api: the request could not be signed for AWS and was not sent")
	assert.Equal(t, "got [REDACTED]", strings.ReplaceAll(redactor.String("got "+testKey), "[REDACTED:aws_secret_access_key]", "[REDACTED]"), "the key is redacted from here on")

	s.Fill = func(context.Context, string) (string, error) { return "two words", nil }
	_, err = s.Sign(request(http.NoBody))
	require.ErrorContains(t, err, "a space or a line break")
	assert.NotContains(t, err.Error(), "two words")

	gone := errors.New("no such secret")
	s.Fill = func(context.Context, string) (string, error) { return "", gone }
	_, err = s.Sign(request(http.NoBody))
	require.ErrorIs(t, err, gone)
}

// TestTransport signs what is sent, and says of a request it could not sign that
// nothing was sent, so the connection is not marked as failing.
func TestTransport(t *testing.T) {
	service := &awssigtest.Service{Region: "eu-central-1", Name: "sqs", KeyID: testID, Secret: testKey}
	srv := httptest.NewServer(service)
	defer srv.Close()
	client := http.Client{Transport: signer(time.Now).Transport(http.DefaultTransport)}
	send := func() (*http.Response, error) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/", strings.NewReader("Action=ListQueues"))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return client.Do(req)
	}
	resp, err := send()
	require.NoError(t, err)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode, service.Refused())

	s := signer(time.Now)
	s.Fill = func(context.Context, string) (string, error) { return "two words", nil }
	client.Transport = s.Transport(http.DefaultTransport)
	resp, err = send()
	if resp != nil {
		_ = resp.Body.Close()
	}
	var held *connstate.NotSentError
	require.ErrorAs(t, err, &held)
	assert.Len(t, service.Accepted(), 1)
}

func TestReadRefusal(t *testing.T) {
	said, cause := ReadRefusal(http.StatusForbidden, nil, strings.NewReader(`{"__type":"InvalidSignatureException","message":"Credential should be scoped to a valid region."}`))
	assert.Contains(t, said, "InvalidSignatureException")
	assert.Contains(t, cause, "aws_region")
}
