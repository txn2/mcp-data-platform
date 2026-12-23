// Package mcpregister makes the platform an MCP server's OAuth client without
// anyone copying an address or an id (#3249). From the server's endpoint it
// reads which authorization server protects it (RFC 9728), what that server
// offers (RFC 8414), and then names the platform's own client metadata document
// there or registers a client (RFC 7591), as the MCP authorization
// specification orders them.
//
// Everything it reads was written by the remote server, so every address is
// https and passes the egress guard before use, bodies are capped, and no text
// of the server's is repeated.
package mcpregister

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

// The codes a RefusalError carries, the last part of the problem type an admin
// route answers with.
const (
	// CodeNotOffered is a server with no way for a client to register itself.
	CodeNotOffered = "registration-not-offered"
	// CodeNotTrusted is a server whose details contradict themselves or name an
	// address the platform will not use.
	CodeNotTrusted = "registration-not-trusted"
	// CodeFailed is a server that did not answer, or refused the registration.
	CodeFailed = "registration-failed"
)

// totalTimeout bounds one registration, every request of it together.
const totalTimeout = 60 * time.Second

// RefusalError is why no client was registered, in words an administrator reads.
type RefusalError struct {
	// Code is one of the Code constants.
	Code string
	// Message is the sentence shown. It names hosts and statuses, never text a
	// server wrote.
	Message string
}

// Error is the sentence.
func (r *RefusalError) Error() string { return r.Message }

func notTrusted(format string, a ...any) error {
	return &RefusalError{Code: CodeNotTrusted, Message: fmt.Sprintf(format, a...) + " Nothing was saved."}
}

func failed(format string, a ...any) error {
	return &RefusalError{Code: CodeFailed, Message: fmt.Sprintf(format, a...) + " Nothing was saved."}
}

func notOffered(host string) error {
	return &RefusalError{Code: CodeNotOffered, Message: host + " offers no client registration and does not accept a client metadata " +
		"document. Register the platform with the vendor, choose Client id and secret, and enter what they give you."}
}

// Request is one client to be had.
type Request struct {
	// Endpoint is the MCP server, an administrator's own input.
	Endpoint string
	// CABundlePEM are certificates trusted beside the system's roots.
	CABundlePEM string
	// ClientName is what the authorization server shows at sign-in.
	ClientName string
	// BaseURL is the deployment's public address, "" when none is configured.
	BaseURL string
	// RedirectURI is the platform's own callback.
	RedirectURI string
	// By is the administrator who asked.
	By string
}

// Client is a client the platform now has: its settings, with the
// registration's record, and what deletes it.
type Client struct {
	Config      connoauth.Config
	AccessToken string
}

// Register finds req.Endpoint's authorization server and becomes its client.
// An error is a *RefusalError.
func Register(ctx context.Context, req Request) (*Client, error) {
	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()
	f, err := newFetcher(req.CABundlePEM)
	if err != nil {
		return nil, failed("The registration could not start: the connection's certificates or the egress settings cannot be read.")
	}
	server, err := f.discover(ctx, req.Endpoint)
	if err != nil {
		return nil, err
	}
	c, err := f.become(ctx, req, server)
	if err != nil {
		return nil, err
	}
	reg := c.Config.Registration
	reg.Endpoint, reg.Issuer, reg.IssRequired = req.Endpoint, server.Issuer, server.IssRequired
	reg.Resource, reg.Scope = server.resource, server.scope
	reg.At, reg.By = time.Now().UTC().Truncate(time.Second), req.By
	c.Config.Grant = connoauth.GrantAuthorizationCode
	c.Config.AuthorizationURL, c.Config.TokenURL = server.AuthorizationEndpoint, server.TokenEndpoint
	return c, nil
}

// become is the client itself: the platform's metadata document where the
// server accepts one, else a registration.
func (f *fetcher) become(ctx context.Context, req Request, s *server) (*Client, error) {
	document := DocumentURL(req.BaseURL)
	takesNone := len(s.TokenAuthMethods) == 0 || slices.Contains(s.TokenAuthMethods, authNone)
	if s.MetadataDocument && document != "" && (takesNone || s.RegistrationEndpoint == "") {
		return &Client{Config: connoauth.Config{
			ClientID: document, EndpointAuthStyle: oauth2.AuthStyleInParams,
			Registration: &connoauth.Registration{Method: connoauth.MethodMetadataDocument},
		}}, nil
	}
	if s.RegistrationEndpoint == "" {
		return nil, notOffered(hostOf(req.Endpoint))
	}
	return f.register(ctx, req, s)
}

// shownHost is a host as a message repeats it: one that is not plainly a host
// is not repeated.
var shownHost = regexp.MustCompile(`^[A-Za-z0-9.:_\[\]-]{1,120}$`)

// hostOf is raw's host for a message.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !shownHost.MatchString(u.Host) {
		return "an address that cannot be read"
	}
	return u.Host
}

// maxAddress is the longest address a server may name.
const maxAddress = 2048

// vet reads raw, an address what came with, and refuses it unless it is https
// and the guard would dial its host.
func (f *fetcher) vet(ctx context.Context, what, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxAddress || u.Host == "" || u.User != nil || u.Fragment != "" || !usable(raw) {
		return nil, notTrusted("The %s is not an address the platform can use.", what)
	}
	if u.Scheme != schemeHTTPS {
		return nil, notTrusted("The %s, on %s, is not an https address.", what, hostOf(raw))
	}
	if err := f.guard.Check(ctx, u.Hostname()); err != nil {
		return nil, unreachable(what, raw, err)
	}
	return u, nil
}

// unreachable is why a request to raw was not made or not answered: an address
// the guard refuses, or a server that did not answer. Neither says which rule
// or range refused it.
func unreachable(what, raw string, err error) error {
	if _, blocked := errors.AsType[*egressguard.BlockedError](err); blocked {
		return notTrusted("The %s is on %s, an address inside a network the platform does not reach. An operator can allow it with %s.",
			what, hostOf(raw), egressguard.RegistrationField)
	}
	return failed("The %s, on %s, did not answer.", what, hostOf(raw))
}

// usable reports whether a value a server returned can be stored and sent: the
// characters RFC 6749 allows, and nothing the platform would read as a stored
// secret's or the environment's placeholder, or as a redacted value.
func usable(v string) bool {
	if v == "" || len(v) > maxAddress || strings.Contains(v, "{{") || strings.Contains(v, "${") || strings.Contains(v, "[REDACTED]") {
		return false
	}
	return !strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r > '~' })
}
