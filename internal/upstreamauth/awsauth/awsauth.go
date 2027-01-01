// Package awsauth is what a connection with auth_mode aws_sigv4 is configured
// with, and the signature it puts on each request (#3754). internal/upstreamauth
// wires it into the connection's client.
package awsauth

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awsanswer"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/awssig"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/onsend"
)

// AuthMode signs every request with AWS Signature Version 4, for an AWS service
// and for one that checks the same signature, such as a file store. The secret
// key makes the signature and is not sent.
const AuthMode = "aws_sigv4"

// The keys an aws_sigv4 connection is configured with.
const (
	keyRegion  = "aws_region"
	keyService = "aws_service"
	keyID      = "aws_access_key_id"
	keySigning = "aws_secret_access_key"
)

// The most characters a region or a service, and an access key ID, have.
const (
	maxName = 64
	maxID   = 128
)

// temporaryKey starts the ID of an access key that AWS issues for some hours.
const temporaryKey = "ASIA"

// Config is the access key an aws_sigv4 connection signs with, and where its
// signatures are good.
type Config struct {
	// Region and Service are the names AWS uses in a signature, such as
	// eu-central-1 and execute-api.
	Region  string
	Service string
	// AccessKeyID names the key. It is sent with every request.
	AccessKeyID string
	// SigningKey is the secret access key. It is encrypted at rest, and may name
	// a stored secret, which is read for each request.
	SigningKey string
}

// Parse reads the settings of an aws_sigv4 connection.
func Parse(cfg map[string]any) Config {
	return Config{
		Region:      strings.TrimSpace(cfgmap.String(cfg, keyRegion)),
		Service:     strings.TrimSpace(cfgmap.String(cfg, keyService)),
		AccessKeyID: strings.TrimSpace(cfgmap.String(cfg, keyID)),
		SigningKey:  cfgmap.String(cfg, keySigning),
	}
}

// Validate checks the settings of an aws_sigv4 connection, in the words of the
// kind that prefix names. All but the secret key are written into a header and
// into what is signed, so each holds only what AWS uses; other systems that check
// its signature also have a dash, a dot or an underscore in a key ID.
func (c Config) Validate(prefix string) error {
	for _, f := range []struct {
		key, value string
		most       int
		signs      string // what it may hold beside letters and digits
	}{
		{keyRegion, c.Region, maxName, "-"},
		{keyService, c.Service, maxName, "-"},
		{keyID, c.AccessKeyID, maxID, "-_."},
	} {
		if f.value == "" {
			return fmt.Errorf(prefix+": %s is required when auth_mode is %q", f.key, AuthMode)
		}
		if len(f.value) > f.most || !holdsOnly(f.value, f.signs) {
			return fmt.Errorf(prefix+": %s %q is not valid: use at most %d characters, and only letters, digits and %q", f.key, f.value, f.most, f.signs)
		}
	}
	if strings.HasPrefix(c.AccessKeyID, temporaryKey) {
		return fmt.Errorf(prefix+": %s %q is a temporary key, which needs a session token: use a key that does not expire", keyID, c.AccessKeyID)
	}
	if c.SigningKey == "" {
		return fmt.Errorf(prefix+": %s is required when auth_mode is %q", keySigning, AuthMode)
	}
	return checkSigningKey(prefix, secretref.WithoutPlaceholders(c.SigningKey))
}

// holdsOnly reports whether s is letters, digits and the given signs.
func holdsOnly(s, signs string) bool {
	for i := range len(s) {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !letter && strings.IndexByte(signs, c) < 0 {
			return false
		}
	}
	return true
}

// checkSigningKey refuses a secret key that was copied with a space or a line
// break: AWS would answer that the signature does not match, which names the key
// and not what is wrong with it.
func checkSigningKey(prefix, key string) error {
	if strings.ContainsAny(key, " \t\r\n\x00") {
		return fmt.Errorf(prefix+": %s holds a space or a line break, which no secret access key has", keySigning)
	}
	return nil
}

// Signer signs the requests of one connection.
type Signer struct {
	Config
	// Prefix opens every error: the calling kind's name.
	Prefix string
	Fill   onsend.Fill
	// Now is the time of a signature.
	Now func() time.Time
}

// Transport signs each request as it is sent. It is inside every other step, so
// the path, the query, the headers and the body are final. A request that cannot
// be signed is not sent, which says nothing about the service.
func (s Signer) Transport(next http.RoundTripper) http.RoundTripper {
	return onsend.Transport{Next: next, Rewrite: func(req *http.Request) (*http.Request, error) {
		signed, err := s.Sign(req)
		if err != nil {
			return nil, outbound.NotSent(err)
		}
		return signed, nil
	}}
}

// Sign returns a signed copy of req as it will be sent. The caller's request
// never holds the signature, and one that is sent again is signed again.
func (s Signer) Sign(req *http.Request) (*http.Request, error) {
	key, err := s.Fill(req.Context(), s.SigningKey)
	if err != nil {
		return nil, err
	}
	if err := checkSigningKey(s.Prefix, key); err != nil {
		return nil, err
	}
	sent := secretref.FromContext(req.Context())
	sent.AddCredential(keySigning, key)
	out := req.Clone(req.Context())
	signature, err := awssig.Sign(out, awssig.Key{ID: s.AccessKeyID, Secret: key}, awssig.Scope{Region: s.Region, Service: s.Service}, s.Now())
	if err != nil {
		return nil, fmt.Errorf(s.Prefix+": the request could not be signed for AWS and was not sent: %w", err)
	}
	// An answer that repeats what it got shows no signature: it is good for
	// this request for some minutes.
	sent.AddCredential("aws signature", signature)
	return out, nil
}

// operationHeaders say which operation a request is for, or how it runs, and
// nothing about who sends it: DynamoDB and Secrets Manager take the operation in
// the first, Lambda takes a call that does not wait in the second. They are part
// of what is signed, as every X-Amz-* header is.
var operationHeaders = map[string]bool{"x-amz-target": true, "x-amz-invocation-type": true}

// Reserved reports whether an aws_sigv4 connection keeps the header name for
// itself: the headers a signature is made of, and every other one that AWS reads
// an instruction from but those that name an operation.
func Reserved(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, awssig.HeaderPrefix) && !operationHeaders[lower]
}

// ReadRefusal returns what an answer says of the signature: the service's words,
// and which of the settings above they say is wrong (awsanswer.Read).
func ReadRefusal(status int, header http.Header, body io.Reader) (said, cause string) {
	return awsanswer.Read(status, header, body)
}
