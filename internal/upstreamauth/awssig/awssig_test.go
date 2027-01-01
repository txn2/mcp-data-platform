package awssig_test

import (
	"bytes"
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

	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig/awssigtest"
)

const (
	keyID  = "AKIDEXAMPLE"
	secret = "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"
)

func service(t *testing.T, name string) (s *awssigtest.Service, base string) {
	t.Helper()
	s = &awssigtest.Service{Region: "eu-central-1", Name: name, KeyID: keyID, Secret: secret}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv.URL
}

func send(t *testing.T, req *http.Request) (status int, body string) {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(raw)
}

// TestSignIsAcceptedByAWSRules sends real requests to a service that checks the
// signature from what arrived, with the paths, queries and bodies that signers
// get wrong.
func TestSignIsAcceptedByAWSRules(t *testing.T) {
	cases := []struct {
		name, method, address, body string
		header                      http.Header
	}{
		{name: "no path", method: http.MethodGet, address: ""},
		{name: "a JSON body", method: http.MethodPost, address: "/v1/orders", body: `{"name":"Zürich, 5 €","n":[1,2]}`, header: http.Header{"Content-Type": {"application/json"}}},
		{name: "a space and a slash in a value", method: http.MethodGet, address: "/v1/orders?where=a%20b/c&to=2025-01-01T00:00:00Z"},
		{name: "a space written +", method: http.MethodGet, address: "/v1/orders?q=red+shoes+%2B+blue"},
		{name: "a slash written %2F in a path", method: http.MethodGet, address: "/v1/orders/a%2Fb%20c/lines"},
		{name: "letters that are not ASCII", method: http.MethodGet, address: "/v1/caf%C3%A9?%E1%88%B4=1&a=2"},
		{name: "names that order differently once encoded", method: http.MethodGet, address: "/v1/orders?page[size]=10&pageToken=x&filter[name]=a&filterBy=b&filter=c"},
		{name: "one name three times, and one without a value", method: http.MethodGet, address: "/v1/orders?tag=b&tag=a&tag=%7E&empty=&bare"},
		{name: "an equals sign in a value", method: http.MethodGet, address: "/v1/orders?cursor=YWJj=="},
		{name: "a slash twice and at the end", method: http.MethodGet, address: "/v1//orders/"},
		{name: "dots", method: http.MethodGet, address: "/v1/./orders/../lines"},
		{name: "characters a path may hold as they are", method: http.MethodGet, address: "/v1/queues/a:b@c;d=e,f+g(h)!i'j*k$l&m"},
		{name: "a header with spaces, sent twice", method: http.MethodDelete, address: "/v1/orders/1", header: http.Header{"X-Tenant": {"  acme   corp ", "two"}}},
		{name: "a form", method: http.MethodPost, address: "/", body: "Action=ListQueues&Version=2012-11-05", header: http.Header{"Content-Type": {"application/x-www-form-urlencoded; charset=utf-8"}}},
	}
	for _, name := range []string{"execute-api", "s3"} {
		s, base := service(t, name)
		for _, c := range cases {
			t.Run(name+": "+c.name, func(t *testing.T) {
				if name == "s3" && (c.name == "dots" || c.name == "a slash twice and at the end") {
					t.Skip("a Go client and server clean these paths, which a file store does not; the vectors cover them")
				}
				req, err := http.NewRequestWithContext(t.Context(), c.method, base+c.address, strings.NewReader(c.body))
				require.NoError(t, err)
				maps.Copy(req.Header, c.header)
				signature, err := awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: name}, time.Now())
				require.NoError(t, err)
				assert.Contains(t, req.Header.Get("Authorization"), signature)
				status, body := send(t, req)
				assert.Equal(t, http.StatusOK, status, body)
			})
		}
		assert.Empty(t, s.Refused())
	}
}

// TestAnyChangeAfterwardsIsRefused is what a signature is for: each part of the
// request that was signed is changed on its way.
func TestAnyChangeAfterwardsIsRefused(t *testing.T) {
	changes := map[string]func(*http.Request){
		"one byte of the body": func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(`{"n":2}`))
		},
		"a byte of the body, with its hash": func(r *http.Request) {
			r.Body = io.NopCloser(strings.NewReader(`{"n":2}`))
			r.Header.Set("X-Amz-Content-Sha256", "4a5cdd3a7b9ec2bd24b8c6a6b4a4f4b8f9a3fcd26a4f0ab4c4c8b9b1b1c1d1e1")
		},
		"the method":    func(r *http.Request) { r.Method = http.MethodPut },
		"the path":      func(r *http.Request) { r.URL.Path = "/v1/orders/2" },
		"the query":     func(r *http.Request) { r.URL.RawQuery = "limit=11" },
		"a header":      func(r *http.Request) { r.Header.Set("X-Tenant", "other") },
		"an amz header": func(r *http.Request) { r.Header.Set("X-Amz-Target", "Orders.DeleteAll") },
		"the date": func(r *http.Request) {
			r.Header.Set("X-Amz-Date", time.Now().Add(time.Minute).UTC().Format("20060102T150405Z"))
		},
		"the host":      func(r *http.Request) { r.Host = "other.example.com" },
		"the signature": func(r *http.Request) { r.Header.Set("Authorization", r.Header.Get("Authorization")+"0") },
		"no signature":  func(r *http.Request) { r.Header.Del("Authorization") },
		"another key ID": func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), keyID, "AKIDOTHER", 1))
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			s, base := service(t, "execute-api")
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+"/v1/orders?limit=10", strings.NewReader(`{"n":1}`))
			require.NoError(t, err)
			req.Header.Set("X-Tenant", "acme")
			_, err = awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "execute-api"}, time.Now())
			require.NoError(t, err)
			change(req)
			status, _ := send(t, req)
			assert.NotEqual(t, http.StatusOK, status)
			assert.Empty(t, s.Accepted())
			assert.Len(t, s.Refused(), 1)
		})
	}
}

// TestAHeaderAddedOnTheWayDoesNotMatter covers what a proxy or a service mesh
// writes between the platform and the service.
func TestAHeaderAddedOnTheWayDoesNotMatter(t *testing.T) {
	s, base := service(t, "execute-api")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/v1/orders", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("Traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	req.Header.Set("User-Agent", "one")
	_, err = awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "execute-api"}, time.Now())
	require.NoError(t, err)
	req.Header.Set("Traceparent", "00-0af7651916cd43dd8448eb211c80319c-00f067aa0ba902b7-01")
	req.Header.Set("User-Agent", "two")
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	status, body := send(t, req)
	assert.Equal(t, http.StatusOK, status, body)
	assert.Empty(t, s.Refused())
}

func TestSignRefusesWhatItCannotSign(t *testing.T) {
	sign := func(req *http.Request) error {
		_, err := awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "sqs"}, time.Now())
		return err
	}
	once, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://sqs.example.com/", io.NopCloser(strings.NewReader("a stream")))
	require.NoError(t, err)
	require.ErrorIs(t, sign(once), awssig.ErrBodyOnce)
	assert.Empty(t, once.Header.Get("Authorization"))

	for query, says := range map[string]string{
		"a=%zz":                             "cannot be signed",
		"%=1":                               "cannot be signed",
		"X-Amz-Signature=abc":               "X-Amz-Signature",
		"x-amz-credential=a":                "x-amz-credential",
		"X%2DAmz%2DSecurity%2DToken=abcdef": "X-Amz-Security-Token",
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://sqs.example.com/", http.NoBody)
		require.NoError(t, err)
		req.URL.RawQuery = query
		require.ErrorContains(t, sign(req), says, query)
		assert.Empty(t, req.Header.Get("Authorization"), query)
	}

	broken, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://sqs.example.com/", strings.NewReader("x"))
	require.NoError(t, err)
	gone := errors.New("the file is gone")
	broken.GetBody = func() (io.ReadCloser, error) { return nil, gone }
	require.ErrorIs(t, sign(broken), gone)
	broken.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(failing{gone}), nil }
	require.ErrorIs(t, sign(broken), gone)
}

type failing struct{ err error }

func (f failing) Read([]byte) (int, error) { return 0, f.err }

// TestALargeBodyIsNotHeld signs 64 MiB from a source that is opened twice, and
// measures what it allocates.
func TestALargeBodyIsNotHeld(t *testing.T) {
	const size = 64 << 20
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, "https://files.example.com/a", http.NoBody)
	require.NoError(t, err)
	open := func() (io.ReadCloser, error) { return io.NopCloser(io.LimitReader(zeros{}, size)), nil }
	req.Body, _ = open()
	req.GetBody, req.ContentLength = open, size
	result := testing.Benchmark(func(b *testing.B) {
		b.Helper()
		b.ReportAllocs()
		for range b.N {
			if _, err := awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "s3"}, time.Now()); err != nil {
				b.Fatal(err)
			}
		}
	})
	assert.Less(t, result.AllocedBytesPerOp(), int64(1<<20))
	sent, err := io.Copy(io.Discard, req.Body)
	require.NoError(t, err)
	assert.EqualValues(t, size, sent, "the body that is sent was not read by the signer")
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// TestTheSecretIsNowhereInTheRequest looks at every byte that is sent.
func TestTheSecretIsNowhereInTheRequest(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://sqs.example.com/?a=b", strings.NewReader("{}"))
	require.NoError(t, err)
	_, err = awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "sqs"}, time.Now())
	require.NoError(t, err)
	var sent bytes.Buffer
	require.NoError(t, req.Write(&sent))
	assert.NotContains(t, sent.String(), secret)
	assert.Contains(t, sent.String(), keyID)
}

// TestTheCheckerRefusesARequestWithoutASignature keeps the service these tests
// lean on honest.
func TestTheCheckerRefusesARequestWithoutASignature(t *testing.T) {
	s := &awssigtest.Service{Region: "eu-central-1", Name: "sqs", KeyID: keyID, Secret: secret}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Len(t, s.Refused(), 1)
}

// TestSignFillsInWhatIsSent: a body whose length nobody gave is sent with it,
// and a request that names no host is signed for the one of its address.
func TestSignFillsInWhatIsSent(t *testing.T) {
	for _, unknown := range []int64{-1, 0} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, "https://files.example.com:443/a/b", strings.NewReader("hello"))
		require.NoError(t, err)
		req.ContentLength, req.Host = unknown, ""
		_, err = awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "s3"}, time.Now())
		require.NoError(t, err)
		assert.Equal(t, int64(5), req.ContentLength)
		assert.Equal(t, "files.example.com", req.Host)
	}
}

// TestDotsAboveTheRoot: a path that leads above the root stands for the root,
// and is signed as that.
func TestDotsAboveTheRoot(t *testing.T) {
	at := time.Now()
	sign := func(path string) string {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://orders.example.com"+path, http.NoBody)
		require.NoError(t, err)
		signature, err := awssig.Sign(req, awssig.Key{ID: keyID, Secret: secret}, awssig.Scope{Region: "eu-central-1", Service: "execute-api"}, at)
		require.NoError(t, err)
		return signature
	}
	assert.Equal(t, sign("/v1/orders"), sign("/../v1/orders"))
	assert.NotEqual(t, sign("/v1/orders"), sign("/v2/orders"))
}
