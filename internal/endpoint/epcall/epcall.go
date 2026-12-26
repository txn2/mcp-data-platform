// Package epcall is manage_script's handler_call (#3171): one request to an
// endpoint, made by a tool call as the person who makes it. The request is
// answered by the HTTP surface itself (internal/endpoint/ephttp), so the
// endpoint's method, path, callers, rate limits and bot check hold as they do
// for a request the same person sends, and the endpoint writes its own audit
// row naming them.
package epcall

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"go.opentelemetry.io/otel/trace"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/inproc"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Command is manage_script's command.
const Command = "handler_call"

// MaxAnswer is the most of an endpoint's body the tool returns.
const MaxAnswer = 256 << 10

// The content types a body is sent with.
const (
	mediaJSON = "application/json"
	mediaText = "text/plain; charset=utf-8"
)

// The refusals of a call that is never sent.
var (
	// ErrOff is a deployment that answers no endpoint requests.
	ErrOff = errors.New("this deployment serves no endpoints to call")
	// ErrNobody is a tool call with no person behind it.
	ErrNobody = errors.New("handler_call is made as you, and this tool call carries no identity")
	// ErrPath is a path that is more than a path.
	ErrPath = errors.New("path is what follows /endpoints/<endpoint>, such as /recount: send the query in query, and leave out # and any host")
	// ErrQuery is a query whose values are not text, numbers, booleans or
	// lists of them.
	ErrQuery = errors.New("query is an object of parameter names to a text, number or boolean, or a list of them")
	// errRead is the platform failing to read what the call needs.
	errRead = errors.New("the endpoint's application could not be read; try again")
)

// Person is who makes the tool call, as the platform authenticated them.
type Person struct {
	UserID   string
	Email    string
	AuthType string
	APIKey   string
	APIKeyID string
	// KeyEmail is the address the endpoint is told for a key that is not a
	// person's, empty to tell it Email.
	KeyEmail string
	Roles    []string
	// Stated is the address they signed in with when it is not verified, to
	// tell them.
	Stated string
}

// Sent is the part of manage_script's input only handler_call reads.
type Sent struct {
	Method string         `json:"method,omitempty"`
	Query  map[string]any `json:"query,omitempty"`
	// Body is sent as it is when text, and as JSON otherwise.
	Body any `json:"body,omitempty"`
	// BinaryBody asks for a body that is not text as body_base64 rather than
	// its description (#3195).
	BinaryBody bool `json:"binary_body,omitempty"`
}

// Request is one call.
type Request struct {
	Sent
	Endpoint    string
	Environment string
	Path        string
	Person      Person
}

// Server answers a request as the endpoint does (ephttp.Handler).
type Server interface {
	ServeCall(w http.ResponseWriter, r *http.Request, route ephttp.CallRoute) error
}

// applications reads the application holding an endpoint's script.
type applications interface {
	Get(ctx context.Context, id string) (*application.Application, error)
}

// Service makes the calls.
type Service struct {
	Apps applications

	server Server
	caller func(Person) (*eprun.Caller, error)
}

// Serve sets what answers a call and who a person is to an endpoint, once the
// endpoint routes are mounted.
func (s *Service) Serve(server Server, caller func(Person) (*eprun.Caller, error)) {
	s.server, s.caller = server, caller
}

// Answer carries out a call: what the endpoint answered, or the refusal of a
// call that was not sent.
func (s *Service) Answer(ctx context.Context, req Request) (out map[string]any, refusal string) {
	if s == nil || s.server == nil || s.caller == nil {
		return nil, ErrOff.Error()
	}
	if req.Person.UserID == "" && req.Person.Email == "" {
		return nil, ErrNobody.Error()
	}
	caller, err := s.caller(req.Person)
	if err != nil {
		return nil, err.Error()
	}
	r, rest, err := build(ctx, req)
	if err != nil {
		return nil, err.Error()
	}
	rec := inproc.NewRecorder(eprun.MaxResponseBytes)
	if err := s.server.ServeCall(rec, r, ephttp.CallRoute{
		Environment: req.Environment, Name: req.Endpoint, Rest: rest, Caller: caller, Permit: s.permit(req, caller.Admin),
	}); err != nil {
		return nil, err.Error()
	}
	out = map[string]any{
		"endpoint": req.Endpoint, "method": r.Method, "path": r.URL.Path,
		"status": rec.Code(), "headers": flat(rec.Header()),
	}
	if req.Environment != "" {
		out["environment"] = req.Environment
	}
	if content := rec.Body.Bytes(); !req.BinaryBody && !utf8.Valid(content) {
		describe(out, content, rec.Header().Get("Content-Type"))
	} else {
		body(out, content)
	}
	return out, ""
}

// permit refuses an application's endpoint to a person who does not release
// the application, and one whose environment the call did not name: without
// it the call would write in the environment people use.
func (s *Service) permit(req Request, admin bool) func(context.Context, *eprun.Target) error {
	return func(ctx context.Context, t *eprun.Target) error {
		if t.ApplicationID() == "" {
			return nil
		}
		app, err := s.Apps.Get(ctx, t.ApplicationID())
		if err != nil || app == nil {
			slog.ErrorContext(ctx, "endpoint call: reading the application failed", "error", logsan.SanitizeForLog(fmt.Sprint(err)))
			return errRead
		}
		if !app.MayEdit(application.Actor{Email: req.Person.Email, Admin: admin}) {
			return fmt.Errorf("endpoint %s is part of application %s, which only its owner and administrators release: "+
				"a tool call runs it only for someone who may release to the environment", t.Binding.Name, app.Name)
		}
		if req.Environment == "" && len(app.Environments) > 0 {
			return fmt.Errorf("name the environment the call runs in, one of %s: the endpoint's writes are kept",
				strings.Join(environments(app), ", "))
		}
		return nil
	}
}

func environments(app *application.Application) []string {
	names := make([]string, 0, len(app.Environments))
	for _, e := range app.Environments {
		names = append(names, e.Name)
	}
	return names
}

// build is the request, and what follows the endpoint's name in its path. It
// carries a content type and nothing else of the caller's choosing, so a call
// claims no identity, host or address. Its context ends with the tool call's
// and holds none of its values, as a request from the network does.
func build(ctx context.Context, req Request) (r *http.Request, rest string, err error) {
	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}
	if !slices.Contains(epbinding.Methods, method) {
		return nil, "", fmt.Errorf("method is one of %s, not %q", strings.Join(epbinding.Methods, ", "), req.Method)
	}
	if req.Endpoint == "" {
		return nil, "", errors.New("endpoint is required: the name of the endpoint to call")
	}
	u, rest, err := address(req)
	if err != nil {
		return nil, "", err
	}
	content, mediaType, err := encode(req.Body)
	if err != nil {
		return nil, "", err
	}
	bare := trace.ContextWithSpan(detached{ctx}, trace.SpanFromContext(ctx))
	r, err = http.NewRequestWithContext(bare, method, u.String(), bytes.NewReader(content))
	if err != nil {
		return nil, "", fmt.Errorf("the request could not be built: %w", err)
	}
	if mediaType != "" {
		r.Header.Set("Content-Type", mediaType)
	}
	return r, rest, nil
}

// detached is a context that ends with its parent and carries none of its
// values.
type detached struct{ context.Context }

// Value holds nothing.
func (detached) Value(any) any { return nil }

// address is the URL the endpoint answers the call at, and the part of its
// path the binding's template matches.
func address(req Request) (*url.URL, string, error) {
	if strings.ContainsAny(req.Path, "?#\\") || strings.Contains(req.Path, "://") {
		return nil, "", ErrPath
	}
	rest := req.Path
	if rest != "" && !strings.HasPrefix(rest, "/") {
		rest = "/" + rest
	}
	query, err := values(req.Query)
	if err != nil {
		return nil, "", err
	}
	prefix := ephttp.PathPrefix + url.PathEscape(req.Endpoint)
	if req.Environment != "" {
		prefix = ephttp.EnvironmentPrefix + url.PathEscape(req.Environment) + prefix
	}
	u, err := url.Parse(prefix + rest)
	if err != nil {
		return nil, "", ErrPath
	}
	u.RawQuery = query.Encode()
	decoded, err := url.PathUnescape(rest)
	if err != nil {
		return nil, "", ErrPath
	}
	if decoded == "/" {
		decoded = ""
	}
	return u, decoded, nil
}

// values is the query: each value as text, a list repeated under its name.
func values(query map[string]any) (url.Values, error) {
	out := url.Values{}
	for name, v := range query {
		list, ok := v.([]any)
		if !ok {
			list = []any{v}
		}
		for _, one := range list {
			text, ok := scalar(one)
			if !ok {
				return nil, ErrQuery
			}
			out.Add(name, text)
		}
	}
	return out, nil
}

// scalar is a query value as its text: a number as JSON writes it.
func scalar(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case bool, float64, int, json.Number:
		raw, err := json.Marshal(t)
		return string(raw), err == nil
	}
	return "", false
}

// encode is the body as sent and its content type: text as it is, named JSON
// when it parses as JSON, and any other value as JSON.
func encode(v any) (content []byte, mediaType string, err error) {
	if v == nil {
		return nil, "", nil
	}
	if text, ok := v.(string); ok {
		if json.Valid([]byte(text)) {
			return []byte(text), mediaJSON, nil
		}
		return []byte(text), mediaText, nil
	}
	content, err = json.Marshal(v)
	if err != nil {
		return nil, "", fmt.Errorf("body could not be written as JSON: %w", err)
	}
	return content, mediaJSON, nil
}

// flat is the answer's headers, each with its values joined as one line.
func flat(h http.Header) map[string]string {
	out := make(map[string]string, len(h))
	for name, v := range h {
		out[name] = strings.Join(v, ", ")
	}
	return out
}

// describe adds to out what a body that is not text is, without its bytes, in
// the fields api_invoke_endpoint describes one with (#3195).
func describe(out map[string]any, content []byte, contentType string) {
	sum := sha256.Sum256(content)
	out["content_type"], out["body_bytes"], out["body_sha256"] = contentType, len(content), hex.EncodeToString(sum[:])
	out["body_note"] = fmt.Sprintf("The body is not text, so it was left out. Pass binary_body=true to get up to %d KiB of it as body_base64.", MaxAnswer>>10)
}

// body adds the answer's body to out: as text, or base64 for bytes that are
// not text, up to MaxAnswer.
func body(out map[string]any, content []byte) {
	if len(content) > MaxAnswer {
		out["body_bytes"], out["body_truncated"] = len(content), true
		text := utf8.Valid(content)
		content = content[:MaxAnswer]
		if text { // the cut may fall inside a character
			content = bytes.ToValidUTF8(content, nil)
		}
	}
	if utf8.Valid(content) {
		out["body"] = string(content)
		return
	}
	out["body_base64"] = base64.StdEncoding.EncodeToString(content)
}

// Properties is the schema fragment for Sent.
func Properties() map[string]any {
	const (
		keyType        = "type"
		keyDescription = "description"
	)
	return map[string]any{
		"method": map[string]any{keyType: "string", "enum": epbinding.Methods, keyDescription: "For handler_call: the HTTP method, GET by default."},
		"query": map[string]any{keyType: "object", keyDescription: "For handler_call: the query parameters, each a text, number or " +
			"boolean, or a list of them."},
		"body": map[string]any{keyDescription: "For handler_call: the request body. An object or a list is sent as JSON; text is " +
			"sent as it is, as application/json when it is JSON and text/plain otherwise."},
		"binary_body": map[string]any{keyType: "boolean", keyDescription: "For handler_call: true returns an answer that is not text as " +
			"body_base64. Without it such an answer is described: content_type, body_bytes, body_sha256."},
	}
}
