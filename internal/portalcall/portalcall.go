// Package portalcall is how a tool does what the portal does: it sends the
// request a person's browser would send to the platform's own HTTP API, inside
// this process, as the caller of the tool (internal/selfcall). Who may do it,
// what is told to whom and the words of a refusal are the route's, and no tool
// holds a second copy of any of them.
package portalcall

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/handlertransport"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

const (
	// origin is the origin of a request served inside this process; the handler
	// routes on the path alone.
	origin = "http://platform.internal"
	// maxAnswer bounds what is read of an answer.
	maxAnswer = 16 << 20
	// maxQuote bounds how much of an answer that is not a problem document a
	// refusal quotes.
	maxQuote = 300
)

// Call is one request.
type Call struct {
	Method, Path string
	// Body is sent as JSON; nil sends none.
	Body any
	// Version is the version the change began from, "" for none: a change made
	// since refuses it.
	Version string
}

// RefusedError is an answer other than the one that was asked for.
type RefusedError struct {
	Status int
	// Msg is the route's own words.
	Msg string
}

func (e *RefusedError) Error() string { return e.Msg }

// Client serves requests with a handler as the caller of the tool on the
// context.
type Client struct{ Handler http.Handler }

// Do is the package's Do, as that caller.
func (c Client) Do(ctx context.Context, call Call, out any) error {
	caller, ok := mcpcontext.GetCaller(ctx)
	if !ok {
		return &RefusedError{Status: http.StatusUnauthorized, Msg: "this needs a signed-in caller"}
	}
	return Do(ctx, c.Handler, caller, call, out)
}

// Do serves call as caller and reads a 200 or 201 answer into out, which may be
// nil. Anything else is a *RefusedError.
func Do(ctx context.Context, h http.Handler, caller mcpcontext.Caller, call Call, out any) error {
	var body []byte
	if call.Body != nil {
		var err error
		if body, err = json.Marshal(call.Body); err != nil {
			return fmt.Errorf("writing the request: %w", err)
		}
	}
	if call.Version != "" {
		ctx = basedon.With(ctx, call.Version)
	}
	got, err := ask(ctx, h, caller, Request{Method: call.Method, Path: call.Path, Body: body}, maxAnswer)
	if err != nil {
		return err
	}
	if got.Status != http.StatusOK && got.Status != http.StatusCreated {
		return &RefusedError{Status: got.Status, Msg: Reason(got.Body)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(got.Body, out); err != nil {
		return fmt.Errorf("reading the portal's answer: %w", err)
	}
	return nil
}

// Answer is what a route answered.
type Answer struct {
	Status int
	Header http.Header
	// Body is at most one byte more than was asked for.
	Body []byte
}

// Read reads path as caller, and at most one byte more than most of the answer.
func Read(ctx context.Context, h http.Handler, caller mcpcontext.Caller, path string, most int64) (*Answer, error) {
	return ask(ctx, h, caller, Request{Method: http.MethodGet, Path: path}, most)
}

// Request is one request of a route, with its body encoded.
type Request struct {
	Method, Path string
	// Body is JSON; nil sends none.
	Body []byte
	// Most is how many bytes of the answer are read, 0 for 16 MiB.
	Most int64
}

// Serve serves one request as caller, whatever it is answered with.
func Serve(ctx context.Context, h http.Handler, caller mcpcontext.Caller, asked Request) (*Answer, error) {
	return ask(ctx, h, caller, asked, cmp.Or(asked.Most, maxAnswer))
}

func ask(ctx context.Context, h http.Handler, caller mcpcontext.Caller, asked Request, most int64) (*Answer, error) {
	var reader io.Reader = http.NoBody
	if asked.Body != nil {
		reader = bytes.NewReader(asked.Body)
	}
	req, err := http.NewRequestWithContext(selfcall.With(ctx, caller), asked.Method, origin+asked.Path, reader)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	if asked.Body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := handlertransport.New(h).RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("serving the request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return nil, fmt.Errorf("reading the answer: %w", err)
	}
	return &Answer{Status: resp.StatusCode, Header: resp.Header, Body: out}, nil
}

// Reason is why a route refused: the detail of its problem document, the error of
// the routes of Resources, or else the start of what it answered.
func Reason(answer []byte) string {
	var problem struct {
		Detail string `json:"detail"`
		Error  string `json:"error"`
		Title  string `json:"title"`
	}
	if json.Unmarshal(answer, &problem) == nil {
		if said := cmp.Or(problem.Detail, problem.Error, problem.Title); said != "" {
			return said
		}
	}
	text := strings.TrimSpace(string(answer))
	if len(text) > maxQuote {
		text = strings.ToValidUTF8(text[:maxQuote], "") + "..."
	}
	return text
}

// Refusal is Reason with what was refused and the status, for a tool that
// answers it in a sentence of its own.
func Refusal(what string, status int, answer []byte) string {
	return fmt.Sprintf("the portal refused to %s: %s (HTTP %d)", what, Reason(answer), status)
}
