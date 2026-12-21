// Package requestbody is the body of a request the API gateway sends: what the
// caller gave, encoded for the operation, with any stored file it names read as
// it is sent (#3201).
//
// The encoding rules moved here from pkg/toolkits/apigateway for its size
// budget. files.go finds the files a call names and holds how many are sent at
// once.
package requestbody

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/formdata"
)

const (
	applicationJSON = "application/json"
	octetStream     = "application/octet-stream"
	// textPlainUTF8 is the type of a string body with no JSON signal.
	textPlainUTF8     = "text/plain; charset=utf-8"
	headerContentType = "Content-Type"
)

// methodsSending is the methods an input body is forwarded for. GET and HEAD
// are explicitly excluded; some upstreams reject GET-with-body and the model
// can move parameters to query instead.
var methodsSending = map[string]bool{
	http.MethodPost: true, http.MethodPut: true, http.MethodDelete: true, http.MethodPatch: true,
	"PROPFIND": true, "REPORT": true, "MOVE": true, "COPY": true,
}

// MethodSends reports whether a request of this method carries a body.
func MethodSends(method string) bool { return methodsSending[method] }

// Body is an encoded request body: the Content-Type the gateway proposes for
// it, whether that type is authoritative over a caller's own header, and what
// is sent.
//
// Authoritative is true only for a gateway-assembled multipart body. That
// Content-Type carries the boundary the bytes were written with, so letting a
// caller's header stand in its place would send a body the upstream parses as
// zero parts (#1296). Every other encoding yields to the caller's header, which
// is what makes an explicit Content-Type an escape hatch from catalog-driven
// negotiation.
type Body struct {
	ContentType   string
	Authoritative bool

	segments []formdata.Segment
}

// Bytes is a body held in memory.
func Bytes(data []byte, contentType string) Body {
	return Body{ContentType: contentType, segments: []formdata.Segment{{Data: data}}}
}

// Input is what the caller sends, and what decides how it is encoded.
type Input struct {
	Method string
	// Value is the body the caller wrote; Ref names a stored file that is the
	// whole body in its place.
	Value any
	Ref   string
	// Headers are the caller's own.
	Headers map[string]string
	// Declared is the type the operation's catalog entry prefers, "" when it
	// names none.
	Declared string
	// MaxFileMB is the largest stored file the connection sends; 0 is
	// DefaultMaxFileMB.
	MaxFileMB int64
}

// Encode serializes a call's body and names the Content-Type the gateway
// proposes to set. Selection rules, in order (#453, #1296):
//
//  1. A stored file is the whole body: its bytes go out as they are, under the
//     caller's Content-Type or else the file's own.
//  2. Method does not allow a body, or body is nil: nothing to send.
//  3. The caller's headers already contain a Content-Type: emit the bytes using
//     the type-driven encoder and let the request keep the caller's header --
//     except for an object body under a pinned multipart/form-data, which is
//     encoded as multipart because json.Marshal under a multipart header can
//     only produce a body no upstream can read.
//  4. The catalog declares application/json on the resolved operation and the
//     caller did NOT set Content-Type: object/array/scalar bodies marshal as
//     JSON, string bodies that parse as JSON pass through verbatim with
//     Content-Type: application/json (a tool-call layer pre-serialized the
//     argument), and any other string falls back to text/plain.
//  5. The catalog declares multipart/form-data: the body is assembled by the
//     multipart encoder, which refuses anything but an object, or a string
//     holding one, with a message naming the shape it wants.
//  6. The catalog declares a single other non-JSON media type and the body is a
//     string: send verbatim with that media type.
//  7. Anything else (no catalog match, no caller header): string to text/plain,
//     anything else to application/json via json.Marshal.
func Encode(ctx context.Context, in Input) (Body, error) {
	if in.Ref != "" {
		return encodeFile(ctx, in)
	}
	if in.Value == nil || !MethodSends(in.Method) {
		return Body{}, nil
	}
	if ct, ok := CallerContentType(in.Headers); ok {
		return encodeWithCallerType(ctx, ct, in)
	}
	switch {
	case in.Declared == "":
		return typeDriven(in.Value)
	case in.Declared == applicationJSON:
		return forJSONOperation(in.Value)
	case formdata.Is(in.Declared):
		return encodeForm(ctx, in)
	}
	if s, ok := in.Value.(string); ok {
		return Bytes([]byte(s), in.Declared), nil
	}
	return typeDriven(in.Value)
}

// encodeForm assembles a multipart/form-data body (internal/formdata), whose
// generated boundary is authoritative over a caller's Content-Type.
func encodeForm(ctx context.Context, in Input) (Body, error) {
	segments, contentType, err := formdata.Encode(in.Value, opener(ctx, in.MaxFileMB))
	if err != nil {
		return Body{}, err
	}
	return Body{ContentType: contentType, Authoritative: true, segments: segments}, nil
}

// encodeFile makes the stored file in.Ref names the whole body.
func encodeFile(ctx context.Context, in Input) (Body, error) {
	if in.Value != nil {
		return Body{}, errors.New("apigateway: the call sets both body and body_ref; send one: body is the request's content, body_ref names a stored file that is the content")
	}
	if !MethodSends(in.Method) {
		return Body{}, fmt.Errorf("apigateway: a %s request sends no body, so body_ref has nowhere to go", in.Method)
	}
	caller, pinned := CallerContentType(in.Headers)
	if formdata.Is(in.Declared) && !pinned {
		return Body{}, errors.New("apigateway: this operation takes multipart/form-data, so a file goes in one of its parts: " +
			`send body as an object of form fields with the file's field set to {"content_ref": "<reference>"}, in place of body_ref`)
	}
	file, err := opener(ctx, in.MaxFileMB)("", in.Ref)
	if err != nil {
		return Body{}, fmt.Errorf("apigateway: body_ref: %w", err)
	}
	return Body{ContentType: cmp.Or(caller, file.ContentType, octetStream), segments: []formdata.Segment{{File: file}}}, nil
}

// encodeWithCallerType handles the branch where the model pinned Content-Type
// itself. The pin normally means "send my bytes as I typed them", which is the
// type-driven encoder. The one exception is an object body under
// multipart/form-data: there are no caller bytes to respect -- hand-assembling
// multipart through a JSON tool argument is what #1296 showed does not survive
// -- so the gateway encodes the object and its own boundary replaces the
// caller's.
func encodeWithCallerType(ctx context.Context, contentType string, in Input) (Body, error) {
	if _, isObject := formdata.Fields(in.Value); isObject && formdata.Is(contentType) {
		return encodeForm(ctx, in)
	}
	return typeDriven(in.Value)
}

// typeDriven sends a string verbatim as text/plain and marshals every other
// type as JSON: the rule when nothing says what the operation takes.
func typeDriven(value any) (Body, error) {
	if s, ok := value.(string); ok {
		return Bytes([]byte(s), textPlainUTF8), nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return Body{}, fmt.Errorf("apigateway: encoding body as JSON: %w", err)
	}
	return Bytes(encoded, applicationJSON), nil
}

// forJSONOperation handles "catalog declares JSON, no caller header". A string
// that parses as JSON was serialized by the caller already and goes through as
// it is; one that does not is text.
func forJSONOperation(value any) (Body, error) {
	if s, ok := value.(string); ok && json.Valid([]byte(s)) {
		return Bytes([]byte(s), applicationJSON), nil
	}
	return typeDriven(value)
}

// CallerContentType returns the Content-Type the model pinned in its per-call
// headers, and whether it set one at all. Lookup is case-insensitive because
// the model can write "content-type", "Content-Type", or any other casing and
// Go's http header set treats them the same.
func CallerContentType(h map[string]string) (string, bool) {
	for name, value := range h {
		if strings.EqualFold(name, headerContentType) {
			return value, true
		}
	}
	return "", false
}

// Data is the bytes of a body that holds no stored file, nil for no body.
func (b Body) Data() []byte {
	if len(b.segments) == 0 {
		return nil
	}
	return b.segments[0].Data
}

// size is how many bytes the body sends, and whether a stored file is among
// them.
func (b Body) size() (n int64, files bool) {
	for _, s := range b.segments {
		if s.File != nil {
			n, files = n+s.File.Size, true
			continue
		}
		n += int64(len(s.Data))
	}
	return n, files
}

// Request is a request sending the body. One that holds a stored file is read
// from storage as it goes out, declares its whole length, and is read again
// from its start when the request is signed or sent again.
func (b Body) Request(ctx context.Context, method, url string) (*http.Request, error) {
	size, files := b.size()
	var held io.Reader
	if files {
		ctx = sending(ctx)
	} else if data := b.Data(); data != nil {
		held = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, held)
	if err != nil {
		return nil, fmt.Errorf("apigateway: building request: %w", err)
	}
	if files && size > 0 {
		req.ContentLength = size
		req.GetBody = func() (io.ReadCloser, error) { return b.open(ctx), nil }
		req.Body = b.open(ctx)
	} else if files {
		// A length of 0 beside a body means unknown; an empty file is no body.
		req.Body = http.NoBody
	}
	return req, nil
}

// open reads the body from its start.
func (b Body) open(ctx context.Context) io.ReadCloser {
	ctx, cancel := context.WithCancel(ctx)
	parts := make([]io.Reader, 0, len(b.segments))
	for _, s := range b.segments {
		if s.File != nil {
			parts = append(parts, s.File.Bytes(ctx))
			continue
		}
		parts = append(parts, bytes.NewReader(s.Data))
	}
	return &stream{Reader: io.MultiReader(parts...), cancel: cancel}
}

// stream is a body being read. Closing it stops a read of storage that is
// under way, which is what ends one when the upstream has stopped listening.
type stream struct {
	io.Reader
	cancel context.CancelFunc
}

// Close stops the read.
func (s *stream) Close() error {
	s.cancel()
	return nil
}
