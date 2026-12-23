package mcpregister

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

const (
	// requestTimeout bounds one request.
	requestTimeout = 15 * time.Second
	// maxBody is the most of an answer that is read.
	maxBody = 256 << 10
	// maxRedirects is how many a metadata document may be behind.
	maxRedirects = 3

	schemeHTTPS   = "https"
	mimeJSON      = "application/json"
	wrapped       = "mcpregister: %w"
	logHost       = "host"
	headerAccept  = "Accept"
	headerContent = "Content-Type"
)

// fetcher makes the requests of one registration.
type fetcher struct {
	guard *egressguard.Guard
	// read follows a metadata document's redirects, each checked as the first
	// address is.
	read *http.Client
	// send follows none: a registration, a deletion and the first request to
	// the MCP server go where they were addressed.
	send *http.Client
}

func newFetcher(caBundle string) (*fetcher, error) {
	guard, err := egressguard.ForRegistration()
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	base, err := connoauth.GuardedTransport(caBundle)
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	return &fetcher{
		guard: guard,
		read:  outbound.NewClient(outbound.Options{Kind: outbound.KindOAuth, Base: base, Timeout: requestTimeout, CheckRedirect: onlyHTTPS}),
		send:  outbound.NewClient(outbound.Options{Kind: outbound.KindOAuth, Base: base, Timeout: requestTimeout}),
	}, nil
}

// errRedirect is a redirect a metadata document is not followed through.
var errRedirect = errors.New("mcpregister: redirect refused")

// onlyHTTPS follows a few redirects, none away from https. Where each leads is
// the guarded transport's to refuse.
func onlyHTTPS(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects || req.URL.Scheme != schemeHTTPS || req.URL.User != nil {
		return errRedirect
	}
	return nil
}

// document reads the metadata document at address into out, reporting found
// false when there is none there (a 4xx).
func (f *fetcher) document(ctx context.Context, what, address string, out any) (found bool, err error) {
	if _, err := f.vet(ctx, what, address); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return false, failed("The %s cannot be requested.", what)
	}
	req.Header.Set(headerAccept, mimeJSON)
	status, body, err := do(f.read, req)
	switch {
	case errors.Is(err, errRedirect):
		return false, notTrusted("The %s, on %s, redirects to an address the platform does not follow.", what, hostOf(address))
	case err != nil:
		return false, unreachable(what, address, err)
	case status >= http.StatusBadRequest && status < http.StatusInternalServerError:
		return false, nil
	case status != http.StatusOK:
		return false, failed("The %s, on %s, answered %d.", what, hostOf(address), status)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, failed("The %s, on %s, is not a document the platform can read.", what, hostOf(address))
	}
	return true, nil
}

// answer is what a request came back with.
type answer struct {
	status int
	header http.Header
	body   []byte
}

// post sends body as JSON to address and returns what came back.
func (f *fetcher) post(ctx context.Context, address string, body any, accept string) (*answer, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	req.Header.Set(headerContent, mimeJSON)
	req.Header.Set(headerAccept, accept)
	resp, err := f.send.Do(req)
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	defer func() { _ = resp.Body.Close() }()
	// The MCP server may answer with a stream that stays open; its headers are
	// all that is read of a refusal to answer.
	got := &answer{status: resp.StatusCode, header: resp.Header}
	if got.status == http.StatusUnauthorized {
		return got, nil
	}
	got.body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	return got, nil
}

func do(client *http.Client, req *http.Request) (status int, body []byte, err error) {
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf(wrapped, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, nil, fmt.Errorf(wrapped, err)
	}
	return resp.StatusCode, body, nil
}
