// Package desktoptest is the desktop app and a browser, as the tests of the
// app's sign-in need them.
package desktoptest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// Answer is what a request came back with.
type Answer struct {
	Status  int
	Header  http.Header
	Cookies []*http.Cookie
	Body    string
}

// JSON decodes the body.
func (a Answer) JSON(t *testing.T, into any) {
	t.Helper()
	require.NoError(t, json.Unmarshal([]byte(a.Body), into), a.Body)
}

// Client is a program or a browser with cookies of its own.
type Client struct {
	t    *testing.T
	http *http.Client
	// Header goes with each request.
	Header http.Header
}

// NewClient is a client that keeps its cookies and follows no redirect.
func NewClient(t *testing.T) *Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	// nosemgrep: semgrep.http-client-outside-the-outbound-chain -- it is the app or a browser, which call the platform from outside
	return &Client{t: t, Header: http.Header{}, http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Ask sends a request. A body that is no string is sent as JSON.
func (c *Client) Ask(method, address string, body any, headers ...string) Answer {
	c.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = bytes.NewReader([]byte(b))
	default:
		raw, err := json.Marshal(b)
		require.NoError(c.t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, address, reader)
	require.NoError(c.t, err)
	req.Header = c.Header.Clone()
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
			continue
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	require.NoError(c.t, err)
	return Answer{Status: res.StatusCode, Header: res.Header, Cookies: res.Cookies(), Body: string(raw)}
}

// mostRedirects is how many redirects a browser follows before it gives up.
const mostRedirects = 10

// Follow opens an address as a browser does, up to the page it ends on, and
// answers that page's path and query. at replaces the origin of each address
// on the platform, for a server that is reached at several.
func (c *Client) Follow(address string, at func(u *url.URL)) string {
	c.t.Helper()
	for range mostRedirects {
		u, err := url.Parse(address)
		require.NoError(c.t, err)
		if at != nil {
			at(u)
		}
		res := c.Ask(http.MethodGet, u.String(), nil)
		next := res.Header.Get("Location")
		if next == "" {
			require.Equal(c.t, http.StatusOK, res.Status, "%s: %s", u, res.Body)
			return u.RequestURI()
		}
		to, err := u.Parse(next)
		require.NoError(c.t, err)
		address = to.String()
	}
	c.t.Fatal("the browser was redirected ten times")
	return ""
}

// Cookie is the value of a cookie the client would send to an address.
func (c *Client) Cookie(address, name string) string {
	u, err := url.Parse(address)
	require.NoError(c.t, err)
	for _, k := range c.http.Jar.Cookies(u) {
		if k.Name == name {
			return k.Value
		}
	}
	return ""
}

// Forget drops every cookie, as if their time was over.
func (c *Client) Forget() {
	jar, err := cookiejar.New(nil)
	require.NoError(c.t, err)
	c.http.Jar = jar
}

// ForgetAt drops the cookies that were set for this path of an address.
func (c *Client) ForgetAt(address string) {
	u, err := url.Parse(address)
	require.NoError(c.t, err)
	for _, k := range c.http.Jar.Cookies(u) {
		c.http.Jar.SetCookies(u, []*http.Cookie{{Name: k.Name, Path: u.Path, MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}})
	}
}

// Attempt is a sign-in the app began.
type Attempt struct{ State, Verifier, Device string }

// NewAttempt is what the app makes for a sign-in.
func NewAttempt(device string) Attempt {
	return Attempt{State: random() + random(), Verifier: random() + random(), Device: device}
}

// Path is the address the app opens in the browser, on the platform.
func (a Attempt) Path() string {
	sum := sha256.Sum256([]byte(a.Verifier))
	return "/portal/auth/desktop?" + url.Values{"state": {a.State}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "device": {a.Device}}.Encode()
}

// App is a client that sends what the app sends.
func App(t *testing.T) *Client {
	t.Helper()
	c := NewClient(t)
	c.Header.Set("X-Plexara-Desktop", "1")
	c.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Plexara Desktop/1.0.0 Chrome/156.0.0.0 Electron/45.0.0 Safari/537.36")
	return c
}

func random() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
