// Package onsend changes a connection's requests as they are sent: the secret at
// the end of the path (#1996), the stored secrets that the operator's fixed
// headers name (#2066), and whatever else has to see a request in its final form.
// Every step works on a copy. The caller's request stays as it was, so the
// address net/http's client writes into an error it returns quotes nothing that
// was filled in.
package onsend

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// KeyPath holds a secret the receiver reads from the request path, such as a
// chat incoming-webhook URL's trailing token or an inbound source's path_token.
// Encrypted at rest and read back as "[REDACTED]", unlike base_url, which is
// returned as written.
const KeyPath = "path_secret"

// notInPath are the characters a path secret cannot have.
const notInPath = "?#\r\n\x00 "

// Fill puts the stored secrets that a value names in their place.
type Fill func(ctx context.Context, value string) (string, error)

// Transport sends what Rewrite makes of each request.
type Transport struct {
	Next    http.RoundTripper
	Rewrite func(*http.Request) (*http.Request, error)
}

// RoundTrip sends the rewritten copy of req.
func (t Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	out, err := t.Rewrite(req)
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	return t.Next.RoundTrip(out) //nolint:wrapcheck // the transport's own error, as any other round trip returns it
}

// CheckPath refuses a path secret that would not be sent as path segments, in the
// words of the kind that prefix names.
func CheckPath(prefix, secret string) error {
	if strings.ContainsAny(secret, notInPath) {
		return fmt.Errorf(prefix+": %s must be path segments: no spaces, ?, # or control characters", KeyPath)
	}
	return nil
}

// Path appends a connection's path secret to every request's path. One that names
// a stored secret is read for each request.
func Path(next http.RoundTripper, prefix, secret string, fill Fill) http.RoundTripper {
	return Transport{Next: next, Rewrite: func(req *http.Request) (*http.Request, error) {
		filled, err := fill(req.Context(), secret)
		if err != nil {
			return nil, err
		}
		if strings.ContainsAny(filled, notInPath) {
			return nil, fmt.Errorf(prefix+": the stored secret %s names holds a space, ?, # or a control character, which a path cannot carry", KeyPath)
		}
		out := req.Clone(req.Context())
		u := *req.URL
		u.Path = strings.TrimSuffix(u.Path, "/") + "/" + strings.Trim(filled, "/")
		u.RawPath = ""
		out.URL = &u
		return out, nil
	}}
}

// Headers fills the stored secrets named by the headers the operator fixed
// (static_headers), and is next when they name none. A caller cannot set one of
// these headers, so every value it fills is one the connection wrote; a header a
// caller set is never touched, and a placeholder a caller wrote reaches the
// upstream only through the gateway's own fill.
func Headers(next http.RoundTripper, fixed map[string]string, fill Fill) http.RoundTripper {
	var names []string
	for name, value := range fixed {
		if secretref.HasPlaceholder(value) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return next
	}
	return Transport{Next: next, Rewrite: func(req *http.Request) (*http.Request, error) {
		out := req.Clone(req.Context())
		for _, name := range names {
			value := out.Header.Get(name)
			if !secretref.HasPlaceholder(value) {
				continue
			}
			filled, err := fill(req.Context(), value)
			if err != nil {
				return nil, err
			}
			out.Header.Set(name, filled)
		}
		return out, nil
	}}
}
