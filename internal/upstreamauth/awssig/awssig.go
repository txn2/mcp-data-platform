// Package awssig signs an HTTP request with AWS Signature Version 4, in
// headers (#3754), from the rules AWS publishes for a client that is not one of
// its SDKs. It is held against AWS's own test vectors.
//
// It is not the signer of aws-sdk-go-v2: that one orders the query by the
// parameters' names before they are encoded, where AWS orders them after, so a
// request with the parameters "page[size]" and "pageToken" is refused. That
// signer also keeps a signing key for the day by its access key ID, and would go
// on with the old secret after a stored secret gets a new value.
package awssig

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"
)

// The names and forms of a signature in headers.
const (
	// HeaderPrefix starts every header that is part of the protocol or of an
	// operation. All of them are signed.
	HeaderPrefix = "x-amz-"

	algorithm     = "AWS4-HMAC-SHA256"
	terminator    = "aws4_request"
	timeFormat    = "20060102T150405Z"
	dateFormat    = "20060102"
	headerAuth    = "Authorization"
	headerDate    = "X-Amz-Date"
	headerContent = "X-Amz-Content-Sha256"
	hostHeader    = "host"
	slash         = "/"
)

// Key is an access key.
type Key struct{ ID, Secret string }

// Scope is where a signature is good.
type Scope struct{ Region, Service string }

// ErrBodyOnce is a body that can be read once: its hash is part of the
// signature, so it is read before it is sent.
var ErrBodyOnce = errors.New("the request body can be read only once, and signing it needs its hash before it is sent")

// Sign writes the signature of req, as it will be sent at the given time, into
// req. It brings the address and the query into the form that AWS signs, so req
// is a copy the caller may change, and nothing may change it afterwards. It
// returns the signature.
func Sign(req *http.Request, key Key, scope Scope, at time.Time) (string, error) {
	body, length, err := bodyHash(req)
	if err != nil {
		return "", err
	}
	if req.ContentLength <= 0 {
		// A body of unknown length is known now. A file store takes no other.
		req.ContentLength = length
	}
	query, err := parseQuery(req.URL.RawQuery)
	if err != nil {
		return "", err
	}
	host, err := httpguts.PunycodeHostPort(hostOf(req))
	if err != nil {
		return "", fmt.Errorf("the host is not valid: %w", err)
	}
	u := *req.URL
	u.RawQuery = query.sent()
	path := canonicalPath(&u, scope.Service)
	req.URL, req.Host = &u, host

	req.Header.Set(headerContent, body)
	_, signature := write(req, key, scope, at.UTC(), signed{path: path, query: query.canonical(), body: body})
	return signature, nil
}

// signed are the parts of a request in the form that is signed.
type signed struct{ path, query, body string }

// write puts the date and the signature on req, and returns the text that AWS
// calls the canonical request, and the signature.
func write(req *http.Request, key Key, scope Scope, at time.Time, s signed) (request, signature string) {
	req.Header.Set(headerDate, at.Format(timeFormat))
	names, headers := canonicalHeaders(req)
	request = strings.Join([]string{req.Method, s.path, s.query, headers, names, s.body}, "\n")

	where := strings.Join([]string{at.Format(dateFormat), scope.Region, scope.Service, terminator}, slash)
	toSign := strings.Join([]string{algorithm, at.Format(timeFormat), where, hexSum(request)}, "\n")
	signature = hex.EncodeToString(mac(signingKey(key.Secret, scope, at), toSign))
	req.Header.Set(headerAuth, algorithm+" Credential="+key.ID+slash+where+", SignedHeaders="+names+", Signature="+signature)
	return request, signature
}

func signingKey(secret string, scope Scope, at time.Time) []byte {
	key := []byte("AWS4" + secret)
	for _, part := range []string{at.Format(dateFormat), scope.Region, scope.Service, terminator} {
		key = mac(key, part)
	}
	return key
}

func mac(key []byte, text string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(text))
	return h.Sum(nil)
}

func hexSum(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// bodyHash is the hash and the length of what the request will send. The body is
// read as a stream and opened again for sending, so a large file is never held.
func bodyHash(req *http.Request) (sum string, length int64, err error) {
	h := sha256.New()
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return "", 0, ErrBodyOnce
		}
		body, err := req.GetBody()
		if err != nil {
			return "", 0, fmt.Errorf("opening the request body to sign it: %w", err)
		}
		defer func() { _ = body.Close() }()
		if length, err = io.Copy(h, body); err != nil {
			return "", 0, fmt.Errorf("reading the request body to sign it: %w", err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), length, nil
}

// hostOf is the host as it is sent. A port that the scheme implies is left out,
// as AWS does before it checks the signature.
func hostOf(req *http.Request) string {
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	switch req.URL.Scheme {
	case "https":
		return strings.TrimSuffix(host, ":443")
	case "http":
		return strings.TrimSuffix(host, ":80")
	}
	return host
}

// pair is one parameter of a query, encoded in the one form AWS signs.
type pair struct {
	name, value string
	// bare is a name without "=".
	bare bool
}

type query []pair

func parseQuery(raw string) (query, error) {
	var out query
	for part := range strings.SplitSeq(raw, "&") {
		if part == "" {
			continue
		}
		name, value, valued := strings.Cut(part, "=")
		n, err := url.QueryUnescape(name)
		if err != nil {
			return nil, errQuery
		}
		v, err := url.QueryUnescape(value)
		if err != nil {
			return nil, errQuery
		}
		if strings.HasPrefix(strings.ToLower(n), HeaderPrefix) {
			return nil, fmt.Errorf("the query holds %s, which is part of a signature that was made elsewhere", n)
		}
		out = append(out, pair{name: encode(n, false), value: encode(v, false), bare: !valued})
	}
	return out, nil
}

var errQuery = errors.New("the query holds a % that is not followed by two hexadecimal digits, so it cannot be signed")

// sent is the query in the caller's order.
func (q query) sent() string {
	parts := make([]string, len(q))
	for i, p := range q {
		parts[i] = p.name
		if !p.bare {
			parts[i] += "=" + p.value
		}
	}
	return strings.Join(parts, "&")
}

// canonical is the query as it is signed: ordered by the encoded names, and by
// the encoded values where a name comes twice.
func (q query) canonical() string {
	parts := slices.Clone(q)
	slices.SortStableFunc(parts, func(a, b pair) int {
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		return strings.Compare(a.value, b.value)
	})
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.name + "=" + p.value
	}
	return strings.Join(out, "&")
}

// singleEncoded are the services that sign the path as it is sent. Every other
// one signs it normalized, and encoded once more.
func singleEncoded(service string) bool {
	return service == "s3" || service == "s3express" || strings.HasPrefix(service, "s3-")
}

// canonicalPath is the path as it is signed. For a file store u gets the path in
// the one form that both sides write alike: a "/" that was written %2F names
// the same file there.
func canonicalPath(u *url.URL, service string) string {
	if singleEncoded(service) {
		path := orRoot(encode(u.Path, true))
		u.RawPath = path
		return path
	}
	return encode(normalize(orRoot(u.EscapedPath())), true)
}

func orRoot(path string) string {
	if path == "" {
		return slash
	}
	return path
}

// normalize takes "." and ".." and empty segments out of a path (RFC 3986,
// section 5.2.4), and keeps a "/" at its end.
func normalize(path string) string {
	var kept []string
	segments := strings.Split(path, slash)
	for _, s := range segments {
		switch s {
		case "", ".":
		case "..":
			if len(kept) > 0 {
				kept = kept[:len(kept)-1]
			}
		default:
			kept = append(kept, s)
		}
	}
	out := slash + strings.Join(kept, slash)
	if last := segments[len(segments)-1]; len(kept) > 0 && (last == "" || last == "." || last == "..") {
		out += slash
	}
	return out
}

// encode writes every byte but A-Z, a-z, 0-9, "-", ".", "_" and "~" as %XX, and
// leaves "/" in a path.
func encode(text string, path bool) string {
	var b strings.Builder
	b.Grow(len(text))
	for i := range len(text) {
		c := text[i]
		if unreserved(c) || (path && c == '/') {
			_ = b.WriteByte(c)
			continue
		}
		_, _ = fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func unreserved(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0
}

// unsigned are the headers that something on the way may add, change or take
// away: AWS leaves a header that is not signed alone. The length is taken from
// the request itself, which is what is sent.
var unsigned = map[string]bool{
	"accept-encoding": true, "authorization": true, "baggage": true, "connection": true, "content-length": true, "expect": true,
	"keep-alive": true, "proxy-authenticate": true, "proxy-authorization": true, "te": true, "traceparent": true, "tracestate": true,
	"trailer": true, "transfer-encoding": true, "upgrade": true, "user-agent": true, "x-amzn-trace-id": true,
}

// decimal is the base the length of a body is written in.
const decimal = 10

// canonicalHeaders are the names of the signed headers, and each with its value
// on a line.
func canonicalHeaders(req *http.Request) (names, lines string) {
	values := map[string]string{hostHeader: req.Host}
	if req.ContentLength > 0 {
		values["content-length"] = strconv.FormatInt(req.ContentLength, decimal)
	}
	for name, all := range req.Header {
		lower := strings.ToLower(name)
		if unsigned[lower] || lower == hostHeader {
			continue
		}
		cleaned := make([]string, len(all))
		for i, v := range all {
			cleaned[i] = strings.Join(strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '\t' }), " ")
		}
		values[lower] = strings.Join(cleaned, ",")
	}
	sorted := make([]string, 0, len(values))
	for name := range values {
		sorted = append(sorted, name)
	}
	slices.Sort(sorted)
	var b strings.Builder
	for _, name := range sorted {
		_, _ = b.WriteString(name + ":" + values[name] + "\n")
	}
	return strings.Join(sorted, ";"), b.String()
}
