// Package formdata assembles a multipart/form-data request body from an object
// of form fields (#1296): the encoder the api gateway sends an operation that
// takes form data through, with the boundary generated here and authoritative
// over any Content-Type a caller supplied. It knows nothing about connections
// or operations, only the value-shape rules a body object follows.
package formdata

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"net/textproto"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/txn2/mcp-data-platform/internal/pagewalk"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
)

// MediaType is the media type this encoder answers for. An operation whose
// catalog entry declares it (or a caller who pins it in headers) gets a body
// assembled by mime/multipart rather than json.Marshal (issue #1296).
const MediaType = "multipart/form-data"

// octetStream is the part Content-Type used for a file part that does
// not name one. RFC 7578 section 4.4 makes it the default for a part
// carrying a filename.
const octetStream = "application/octet-stream"

// Field names recognized inside a body value that describes one part
// rather than a plain field. A map carrying any of them is a part
// descriptor, and a descriptor may carry nothing else: a misspelled
// attribute alongside a recognized one ("file_name" with "content") is
// refused by name rather than dropped from the part that goes out.
const (
	partKeyFilename      = "filename"
	partKeyContentType   = "content_type"
	partKeyContent       = "content"
	partKeyContentBase64 = "content_base64"
	partKeyContentRef    = "content_ref"
)

// contentKeys are the attributes that say where a part's bytes come from. A
// part sets exactly one.
var contentKeys = []string{partKeyContent, partKeyContentBase64, partKeyContentRef}

// Segment is one run of a body: bytes held, or a stored file read as it is
// sent.
type Segment struct {
	Data []byte
	File *storedfile.File
}

// Opener opens the stored file a part names by content_ref. field is the
// part's field name.
type Opener func(field, ref string) (*storedfile.File, error)

// Fields is a body as an object of form fields: the object itself, or a string
// holding one as JSON.
func Fields(body any) (map[string]any, bool) {
	if s, isString := body.(string); isString {
		var fields map[string]any
		if err := json.Unmarshal([]byte(s), &fields); err != nil || fields == nil {
			return nil, false
		}
		return fields, true
	}
	fields, ok := body.(map[string]any)
	return fields, ok
}

// quoteEscaper escapes the two characters that are not representable
// raw inside a quoted-string Content-Disposition parameter. It mirrors
// what mime/multipart's own CreateFormFile does; the parts here are
// built through CreatePart instead because a part may also need an
// explicit Content-Type.
//
//nolint:gochecknoglobals // compiled once; used on every part header
var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

// Is reports whether contentType names multipart/form-data,
// ignoring any parameters (a boundary) and casing. An unparseable value
// falls back to comparing the text before the first ";" so a caller's
// malformed header still routes to the multipart encoder rather than
// being silently JSON-encoded under a multipart header.
func Is(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	}
	return mt == MediaType
}

// Encode assembles a multipart/form-data body from an object body and
// returns it, in the segments it is sent in, with the Content-Type carrying
// the generated boundary. open opens the file a content_ref names.
//
// The body must be a JSON object, or a string holding one; each key is one
// form field:
//
//   - a scalar becomes a plain text field,
//   - an array becomes one part per element under the same field name,
//   - an object carrying any of filename / content / content_base64 /
//     content_ref / content_type becomes a part with those attributes:
//     content is sent as UTF-8 text, content_base64 is decoded first,
//     content_ref names a stored file whose bytes, filename and type the part
//     takes, and a part naming a filename defaults to
//     application/octet-stream. Such an object may carry no other key, so a
//     typo is refused rather than dropped,
//   - any other object is JSON-encoded into a text field, which is how
//     upstreams that take a JSON metadata field alongside a file part
//     expect it.
//
// The returned encoding is authoritative: the boundary is generated
// here and a caller-supplied Content-Type header must not survive,
// because a boundary that does not match these bytes yields a body the
// upstream parses as zero parts (issue #1296).
func Encode(body any, open Opener) (segments []Segment, contentType string, err error) {
	fields, ok := Fields(body)
	if !ok {
		return nil, "", fmt.Errorf(
			"apigateway: this operation takes multipart/form-data, so body must be an object of form fields, not %T. "+
				"A file part is {\"filename\": \"data.csv\", \"content\": \"...\"} (or \"content_base64\" for binary, or "+
				"\"content_ref\" for a stored file); every other value is sent as a text field. The gateway generates the "+
				"multipart boundary, so do not assemble the body or set Content-Type yourself", body)
	}
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)

	w := newWriter(open)
	for _, name := range names {
		if err := w.field(name, fields[name]); err != nil {
			return nil, "", err
		}
	}
	if err := w.parts.Close(); err != nil {
		return nil, "", fmt.Errorf("apigateway: finishing multipart body: %w", err)
	}
	w.flush()
	return w.segments, w.parts.FormDataContentType(), nil
}

// writer assembles the parts. What it writes gathers in held until a stored
// file interrupts it, so a file's bytes are named in the body and never copied
// into it.
type writer struct {
	parts    *multipart.Writer
	held     *bytes.Buffer
	segments []Segment
	open     Opener
}

func newWriter(open Opener) *writer {
	held := &bytes.Buffer{}
	return &writer{parts: multipart.NewWriter(held), held: held, open: open}
}

// flush ends the run of held bytes.
func (w *writer) flush() {
	if w.held.Len() == 0 {
		return
	}
	w.segments = append(w.segments, Segment{Data: bytes.Clone(w.held.Bytes())})
	w.held.Reset()
}

// field writes the part(s) one body key produces. See
// Encode for the value-shape rules.
func (w *writer) field(name string, value any) error {
	if err := rejectHeaderBreak(name, "field name", name); err != nil {
		return err
	}
	switch v := value.(type) {
	case nil:
		return nil
	case []any:
		return w.elements(name, v)
	case map[string]any:
		return w.object(name, v)
	default:
		return w.text(name, pagewalk.ScalarString(v))
	}
}

// elements sends one part per array element under the
// same field name, which is how form encoding represents a repeated
// field (and how an upstream taking several files under one name
// expects them).
func (w *writer) elements(name string, items []any) error {
	for _, item := range items {
		if err := w.field(name, item); err != nil {
			return err
		}
	}
	return nil
}

// object routes an object value: a part descriptor to the
// part writer, anything else to a JSON-encoded text field.
func (w *writer) object(name string, obj map[string]any) error {
	if isPartDescriptor(obj) {
		return w.part(name, obj)
	}
	encoded, err := json.Marshal(obj)
	if err != nil {
		return fmt.Errorf("apigateway: encoding multipart field %q as JSON: %w", name, err)
	}
	return w.text(name, string(encoded))
}

// text writes a plain text field part.
func (w *writer) text(name, value string) error {
	if err := w.parts.WriteField(name, value); err != nil {
		return fmt.Errorf("apigateway: writing multipart field %q: %w", name, err)
	}
	return nil
}

// partKeys is the closed set of attributes a part descriptor may carry.
//
//nolint:gochecknoglobals // intentionally a package-level constant set
var partKeys = []string{partKeyFilename, partKeyContentType, partKeyContent, partKeyContentBase64, partKeyContentRef}

// isPartDescriptor reports whether an object value describes one part
// (a file or an explicitly typed field) rather than a nested structure
// to JSON-encode. Presence of any recognized key is enough; validation
// of the combination happens in part, so a half-formed
// descriptor produces a message naming what is missing.
func isPartDescriptor(obj map[string]any) bool {
	for _, key := range partKeys {
		if _, ok := obj[key]; ok {
			return true
		}
	}
	return false
}

// rejectUnknownPartKeys refuses a descriptor carrying an attribute the
// encoder does not recognize. Ignoring one would silently drop data the
// caller meant to send — a descriptor is not a passthrough object, so
// every key has to be one the part can carry.
func rejectUnknownPartKeys(spec map[string]any, field string) error {
	unknown := make([]string, 0, len(spec))
	for key := range spec {
		if !slices.Contains(partKeys, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return fmt.Errorf("apigateway: multipart field %q: unknown part attribute(s) %s; a part carries only %s",
		field, strings.Join(unknown, ", "), strings.Join(partKeys, ", "))
}

// part writes one part from a descriptor object.
func (w *writer) part(name string, spec map[string]any) error {
	if err := rejectUnknownPartKeys(spec, name); err != nil {
		return err
	}
	content, err := w.content(spec, name)
	if err != nil {
		return err
	}
	header, err := partHeader(name, spec, content.File)
	if err != nil {
		return err
	}
	pw, err := w.parts.CreatePart(header)
	if err != nil {
		return fmt.Errorf("apigateway: creating multipart part %q: %w", name, err)
	}
	if content.File != nil {
		w.flush()
		w.segments = append(w.segments, content)
		return nil
	}
	if _, err := pw.Write(content.Data); err != nil {
		return fmt.Errorf("apigateway: writing multipart part %q: %w", name, err)
	}
	return nil
}

// partHeader is a part's header: the file name and type its descriptor gives
// it, and otherwise the ones of the stored file it sends.
func partHeader(name string, spec map[string]any, file *storedfile.File) (textproto.MIMEHeader, error) {
	filename, err := partString(spec, name, partKeyFilename)
	if err != nil {
		return nil, err
	}
	contentType, err := partString(spec, name, partKeyContentType)
	if err != nil {
		return nil, err
	}
	if file != nil {
		filename = cmp.Or(filename, oneLine(file.Name))
		contentType = cmp.Or(contentType, oneLine(file.ContentType))
	}
	if contentType == "" && filename != "" {
		contentType = octetStream
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", partDisposition(name, filename))
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	return header, nil
}

// oneLine is a stored file's name or type as a part header takes it: a file
// may be named anything, and a line break would end the header.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// partDisposition builds the Content-Disposition header for one part.
// Both the field name and the filename are quoted and escaped;
// rejectHeaderBreak has already refused a value that could break out of
// the header.
func partDisposition(name, filename string) string {
	d := `form-data; name="` + quoteEscaper.Replace(name) + `"`
	if filename != "" {
		d += `; filename="` + quoteEscaper.Replace(filename) + `"`
	}
	return d
}

// partString reads an optional string attribute off a part descriptor.
// A non-string value is an error rather than a coerced string: the
// caller meant something the gateway would otherwise silently reshape.
// The value is refused outright when it could break the part header.
func partString(spec map[string]any, field, key string) (string, error) {
	raw, ok := spec[key]
	if !ok || raw == nil {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("apigateway: multipart field %q: %s must be a string, got %T", field, key, raw)
	}
	if err := rejectHeaderBreak(field, key, s); err != nil {
		return "", err
	}
	return s, nil
}

// content is what a part descriptor sends. Exactly one of content (UTF-8
// text), content_base64 (decoded) and content_ref (a stored file) must be
// present.
func (w *writer) content(spec map[string]any, field string) (Segment, error) {
	var set []string
	for _, key := range contentKeys {
		if _, ok := spec[key]; ok {
			set = append(set, key)
		}
	}
	if len(set) == 0 {
		return Segment{}, fmt.Errorf("apigateway: multipart field %q describes a part but carries no bytes; set %s (text), %s (binary) or %s (a stored file)",
			field, partKeyContent, partKeyContentBase64, partKeyContentRef)
	}
	if len(set) > 1 {
		return Segment{}, fmt.Errorf("apigateway: multipart field %q sets %s; supply exactly one",
			field, joined(set))
	}
	s, ok := spec[set[0]].(string)
	if !ok {
		return Segment{}, fmt.Errorf("apigateway: multipart field %q: %s must be a string, got %T", field, set[0], spec[set[0]])
	}
	switch set[0] {
	case partKeyContentRef:
		return w.stored(field, s)
	case partKeyContentBase64:
		data, err := decodePartBase64(s, field)
		return Segment{Data: data}, err
	default:
		return Segment{Data: []byte(s)}, nil
	}
}

// joined names the attributes a part sets together: "both a and b", or "a, b
// and c".
func joined(keys []string) string {
	last := len(keys) - 1
	if last == 1 {
		return "both " + keys[0] + " and " + keys[1]
	}
	return strings.Join(keys[:last], ", ") + " and " + keys[last]
}

// stored opens the file a part names.
func (w *writer) stored(field, ref string) (Segment, error) {
	if w.open == nil {
		return Segment{}, fmt.Errorf("apigateway: multipart field %q: %s names a stored file, and none can be read here", field, partKeyContentRef)
	}
	file, err := w.open(field, ref)
	if err != nil {
		return Segment{}, fmt.Errorf("apigateway: multipart field %q: %s: %w", field, partKeyContentRef, err)
	}
	return Segment{File: file}, nil
}

// decodePartBase64 decodes a content_base64 attribute, accepting both
// the padded and unpadded standard alphabets because models emit
// either.
func decodePartBase64(s, field string) ([]byte, error) {
	if decoded, err := base64.StdEncoding.DecodeString(s); err == nil {
		return decoded, nil
	}
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil {
		return nil, fmt.Errorf("apigateway: multipart field %q: %s is not valid base64: %w",
			field, partKeyContentBase64, err)
	}
	return decoded, nil
}

// rejectHeaderBreak refuses a value carrying CR or LF. Field names,
// filenames, and part content types are written into part headers
// verbatim, so a line break would let tool arguments append headers of
// their own to the part.
func rejectHeaderBreak(field, kind, value string) error {
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("apigateway: multipart field %q: %s must not contain a line break", field, kind)
	}
	return nil
}
