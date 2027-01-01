// Package awssigtest is an AWS service for tests: it checks the signature of
// each request the way AWS says a service does, from what arrived, and refuses
// in AWS's own words. It shares no code with the signer it checks.
package awssigtest

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
)

// Service is a service that holds one access key.
type Service struct {
	Region, Name string
	KeyID        string
	Secret       string
	// Now is the service's clock, the real one when it is nil.
	Now func() time.Time
	// XML answers a refusal as the older services do, and S3.
	XML bool
	// Then answers a request whose signature is right. Its body can be read.
	Then http.HandlerFunc

	mu      sync.Mutex
	seen    []*http.Request
	refused []string
}

// invalidSignature is AWS's code for a signature that is not right.
const invalidSignature = "InvalidSignatureException"

// timeForm is how a request writes when it was signed.
const timeForm = "20060102T150405Z"

const (
	slash   = "/"
	newline = "\n"
)

// The parts of a credential, in their order.
const (
	partKey = iota
	partDay
	partRegion
	partService
	partEnd
	credentialParts
)

// skew is how far the clock of a request may be from the service's.
const skew = 5 * time.Minute

// Accepted are the requests whose signature was right, as they arrived.
func (s *Service) Accepted() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*http.Request(nil), s.seen...)
}

// Refused are the reasons of the other ones.
func (s *Service) Refused() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.refused...)
}

// ServeHTTP checks the signature first and reads the request after.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if code, message := s.check(r, body); code != "" {
		s.mu.Lock()
		s.refused = append(s.refused, code+": "+message)
		s.mu.Unlock()
		s.refuse(w, code, message)
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	s.seen = append(s.seen, r)
	s.mu.Unlock()
	if s.Then != nil {
		s.Then(w, r)
	}
}

func (s *Service) refuse(w http.ResponseWriter, code, message string) {
	if s.XML {
		w.Header().Set("Content-Type", "text/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprintf(w, "<ErrorResponse><Error><Type>Sender</Type><Code>%s</Code><Message>%s</Message></Error></ErrorResponse>", html.EscapeString(code), html.EscapeString(message))
		return
	}
	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	w.WriteHeader(http.StatusBadRequest)
	_ = wirejson.Encode(w, map[string]string{"__type": "com.amazon.coral.service#" + code, "message": message})
}

const notMatching = "The request signature we calculated does not match the signature you provided. Check your AWS Secret Access Key and signing method. Consult the service documentation for details."

// claim is what the Authorization header says of a signature.
type claim struct {
	keyID, day, region, service string
	headers                     []string
	signature                   string
}

func readClaim(header string) (claim, bool) {
	rest, ok := strings.CutPrefix(header, "AWS4-HMAC-SHA256 ")
	if !ok {
		return claim{}, false
	}
	got := map[string]string{}
	for field := range strings.SplitSeq(rest, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(field), "=")
		got[name] = value
	}
	scope := strings.Split(got["Credential"], slash)
	if len(scope) != credentialParts || scope[partEnd] != "aws4_request" {
		return claim{}, false
	}
	return claim{keyID: scope[partKey], day: scope[partDay], region: scope[partRegion], service: scope[partService], headers: strings.Split(got["SignedHeaders"], ";"), signature: got["Signature"]}, true
}

// check returns AWS's code and message, or "" for a signature that is right.
func (s *Service) check(r *http.Request, body []byte) (code, message string) {
	if len(r.Header.Values("Authorization")) != 1 {
		return "MissingAuthenticationTokenException", "Missing Authentication Token"
	}
	c, ok := readClaim(r.Header.Get("Authorization"))
	if !ok {
		return "IncompleteSignatureException", "Authorization header requires 'Credential' parameter."
	}
	if c.keyID != s.KeyID {
		return "UnrecognizedClientException", "The security token included in the request is invalid."
	}
	if code, message := s.checkScope(c, r.Header.Get("X-Amz-Date")); code != "" {
		return code, message
	}
	if missing := unsignedOf(r, c.headers); missing != "" {
		return invalidSignature, "'" + missing + "' must be a 'SignedHeader' in the AWS Authorization."
	}
	hash := sum(body)
	if sent := r.Header.Get("X-Amz-Content-Sha256"); sent != hash {
		return invalidSignature, notMatching
	}
	canonical, err := s.canonical(r, c, hash)
	if err != nil {
		return invalidSignature, err.Error()
	}
	at := r.Header.Get("X-Amz-Date")
	scope := strings.Join([]string{c.day, c.region, c.service, "aws4_request"}, slash)
	key := sign([]byte("AWS4"+s.Secret), c.day)
	key = sign(sign(sign(key, s.Region), s.Name), "aws4_request")
	want := hex.EncodeToString(sign(key, "AWS4-HMAC-SHA256"+newline+at+newline+scope+newline+sum([]byte(canonical))))
	if !hmac.Equal([]byte(want), []byte(c.signature)) {
		return invalidSignature, notMatching
	}
	return "", ""
}

func (s *Service) checkScope(c claim, date string) (code, message string) {
	at, err := time.Parse(timeForm, date)
	if err != nil || !strings.HasPrefix(date, c.day) {
		return "IncompleteSignatureException", "Date must be in ISO-8601 'basic format'."
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	switch off := now().Sub(at); {
	case off > skew:
		return invalidSignature, "Signature expired: " + date + " is now earlier than " + now().Add(-skew).UTC().Format(timeForm) + " (" + now().UTC().Format(timeForm) + " - 5 min.)"
	case off < -skew:
		return invalidSignature, "Signature not yet current: " + date + " is still later than " + now().Add(skew).UTC().Format(timeForm) + " (" + now().UTC().Format(timeForm) + " + 5 min.)"
	case c.region != s.Region:
		return invalidSignature, "Credential should be scoped to a valid region."
	case c.service != s.Name:
		return invalidSignature, "Credential should be scoped to correct service: '" + s.Name + "'."
	}
	return "", ""
}

// unsignedOf is a header that has to be signed and is not.
func unsignedOf(r *http.Request, signed []string) string {
	has := map[string]bool{}
	for _, name := range signed {
		has[name] = true
	}
	if !has["host"] {
		return "Host"
	}
	for name := range r.Header {
		if lower := strings.ToLower(name); strings.HasPrefix(lower, "x-amz-") && !has[lower] {
			return name
		}
	}
	return ""
}

// canonical is the request in the form that is signed, from the request line
// and the headers that arrived.
func (s *Service) canonical(r *http.Request, c claim, hash string) (string, error) {
	rawPath, rawQuery, _ := strings.Cut(r.RequestURI, "?")
	if s.Name == "s3" {
		decoded, err := url.PathUnescape(rawPath)
		if err != nil {
			return "", fmt.Errorf("the path cannot be read: %w", err)
		}
		rawPath = strings.ReplaceAll(encoded(decoded), "%2F", slash)
	} else {
		// AWS signs the path in this form; nothing is opened by it.
		// nosemgrep: go.lang.security.filepath-clean-misuse.filepath-clean-misuse
		cleaned := path.Clean(rawPath)
		if strings.HasSuffix(rawPath, slash) && cleaned != slash {
			cleaned += slash
		}
		rawPath = strings.ReplaceAll(encoded(cleaned), "%2F", slash)
	}
	query, err := canonicalQuery(rawQuery)
	if err != nil {
		return "", err
	}
	var headers strings.Builder
	for _, name := range c.headers {
		values := r.Header.Values(name)
		switch name {
		case "host":
			values = []string{r.Host}
		case "content-length":
			values = []string{fmt.Sprint(r.ContentLength)}
		}
		for i := range values {
			values[i] = strings.Join(strings.Fields(values[i]), " ")
		}
		_, _ = headers.WriteString(name + ":" + strings.Join(values, ",") + newline)
	}
	return strings.Join([]string{r.Method, rawPath, query, headers.String(), strings.Join(c.headers, ";"), hash}, newline), nil
}

func canonicalQuery(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	parts := strings.Split(raw, "&")
	for i, part := range parts {
		if strings.Contains(part, "+") {
			return "", fmt.Errorf("a space in the query is written +: %s", part)
		}
		name, value, _ := strings.Cut(part, "=")
		n, err := url.PathUnescape(name)
		if err != nil {
			return "", fmt.Errorf("the query cannot be read: %w", err)
		}
		v, err := url.PathUnescape(value)
		if err != nil {
			return "", fmt.Errorf("the query cannot be read: %w", err)
		}
		parts[i] = encoded(n) + "=" + encoded(v)
	}
	// By the name first and then by the value: "=" is not part of the name, so
	// "filter=c" comes before "filter%5Bname%5D=a".
	sort.Slice(parts, func(i, j int) bool {
		a, x, _ := strings.Cut(parts[i], "=")
		b, y, _ := strings.Cut(parts[j], "=")
		if a != b {
			return a < b
		}
		return x < y
	})
	return strings.Join(parts, "&"), nil
}

// encoded is every byte but the unreserved ones of RFC 3986 as %XX.
func encoded(text string) string {
	return strings.NewReplacer("+", "%20", "%7E", "~").Replace(url.QueryEscape(text))
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func sign(key []byte, text string) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(text))
	return h.Sum(nil)
}
