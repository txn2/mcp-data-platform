package awssig

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vector is one of the signatures AWS publishes for people who write a signer.
type vector struct {
	Name             string    `json:"name"`
	Region           string    `json:"region"`
	Service          string    `json:"service"`
	Timestamp        time.Time `json:"timestamp"`
	Normalize        bool      `json:"normalize"`
	SignBody         bool      `json:"sign_body"`
	AccessKeyID      string    `json:"access_key_id"`
	SecretAccessKey  string    `json:"secret_access_key"`
	SessionToken     string    `json:"session_token"`
	OmitSessionToken bool      `json:"omit_session_token"`
	Request          string    `json:"request"`
	CanonicalRequest string    `json:"canonical_request"`
	Signature        string    `json:"signature"`
}

func vectors(t *testing.T) []vector {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	require.NoError(t, err)
	var file struct {
		Cases []vector `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &file))
	require.Len(t, file.Cases, 38)
	return file.Cases
}

// read is the request of a vector. Its address is written without any
// encoding, so it is taken apart by hand.
func (v vector) read(t *testing.T) *http.Request {
	t.Helper()
	head, body, _ := strings.Cut(strings.ReplaceAll(v.Request, "\r\n", "\n"), "\n\n")
	lines := bufio.NewScanner(strings.NewReader(head))
	require.True(t, lines.Scan())
	method, rest, ok := strings.Cut(lines.Text(), " ")
	require.True(t, ok)
	path, rawQuery, _ := strings.Cut(strings.TrimSuffix(rest, " HTTP/1.1"), "?")

	req, err := http.NewRequestWithContext(t.Context(), method, "https://example.amazonaws.com/", http.NoBody)
	require.NoError(t, err)
	if body != "" {
		req, err = http.NewRequestWithContext(t.Context(), method, "https://example.amazonaws.com/", strings.NewReader(body))
		require.NoError(t, err)
	}
	req.URL = &url.URL{Scheme: "https", Host: "example.amazonaws.com", Path: path, RawPath: path, RawQuery: rawQuery}
	req.ContentLength = 0
	last := ""
	for lines.Scan() {
		if name, value, isHeader := strings.Cut(lines.Text(), ":"); isHeader && !strings.HasPrefix(name, " ") {
			last = name
			req.Header.Add(name, value)
			continue
		}
		// A value that goes on in the next line, which HTTP no longer has.
		values := req.Header.Values(last)
		values[len(values)-1] += " " + strings.TrimSpace(lines.Text())
	}
	if req.Header.Get("Content-Length") != "" {
		req.ContentLength = int64(len(body))
	}
	if v.SessionToken != "" && !v.OmitSessionToken {
		req.Header.Set("X-Amz-Security-Token", v.SessionToken)
	}
	return req
}

// TestAWSVectors signs AWS's own examples. Those that are not normalized are
// signed as a file store signs.
func TestAWSVectors(t *testing.T) {
	for _, v := range vectors(t) {
		t.Run(v.Name, func(t *testing.T) {
			req := v.read(t)
			service := v.Service
			if !v.Normalize {
				service = "s3"
			}
			body, _, err := bodyHash(req)
			require.NoError(t, err)
			q, err := parseQuery(req.URL.RawQuery)
			require.NoError(t, err)
			path := unencoded(req.URL, service)
			req.Host = hostOf(req)
			if v.SignBody {
				req.Header.Set(headerContent, body)
			}
			request, signature := write(req, Key{ID: v.AccessKeyID, Secret: v.SecretAccessKey}, Scope{Region: v.Region, Service: v.Service},
				v.Timestamp, signed{path: path, query: q.canonical(), body: body})
			assert.Equal(t, strings.TrimSpace(v.CanonicalRequest), request)
			assert.Equal(t, v.Signature, signature)
			assert.Contains(t, req.Header.Get("Authorization"), "Signature="+v.Signature)
		})
	}
}

// unencoded is the path of a vector, which gives it before the encoding that a
// request is sent with.
func unencoded(u *url.URL, service string) string {
	if singleEncoded(service) {
		return canonicalPath(u, service)
	}
	return encode(normalize(orRoot(u.RawPath)), true)
}
