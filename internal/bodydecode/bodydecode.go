// Package bodydecode reads an HTTP response body as JSON or XML for the API
// gateway, and reads what media types an OpenAPI operation answers with. A
// parse failure never loses the body: it comes back as text, with a note
// saying why.
package bodydecode

import (
	"encoding/json"
	"errors"
	"mime"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/txn2/mcp-data-platform/internal/xmltree"
)

const (
	applicationXML  = "application/xml"
	defaultResponse = "default"
	// statusCodeDigits is the length of an OpenAPI responses key that
	// names a status ("200") or a range ("2XX").
	statusCodeDigits = 3
)

// JSON parses body as JSON, falling back to the raw text. asked says the
// caller pinned decode=json, which decides whether the fallback says so: a
// caller who asked for a JSON reading and is holding a string is owed the
// reason (#1763). Auto's fallback stays silent.
func JSON(body []byte, asked bool) (value any, ok bool, note string) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		if asked {
			note = "Could not read the response as JSON: " + err.Error() +
				". The body is returned as text instead; decode=xml reads an XML document, and decode=text asks for the string."
		}
		return string(body), false, note
	}
	return v, true, ""
}

// XML parses body into the tree a managed script's xml.decode produces, and
// returns the root beside the rendered value so a caller with more to ask of
// the document reads the tree already built. root is nil when it is not XML,
// and the body comes back as text with a note.
func XML(body []byte) (value any, root *xmltree.Node, note string) {
	root, err := xmltree.Decode(string(body), xmltree.DefaultLimits)
	if err != nil {
		action := "The body is returned as text instead."
		if errors.Is(err, xmltree.ErrTooLarge) || errors.Is(err, xmltree.ErrTooDeep) || errors.Is(err, xmltree.ErrTooManyNodes) {
			action = "The body is returned as text instead; use api_export to stream a document this large."
		}
		return string(body), nil, "Could not read the response as XML: " + err.Error() + ". " + action
	}
	v := root.Value()
	return v, root, ""
}

// MediaType returns the lowercase media type of a Content-Type header,
// dropping its parameters. An unparseable header yields the empty string,
// which every caller reads as "the response said nothing usable".
func MediaType(contentType string) string {
	if contentType == "" {
		return ""
	}
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return strings.ToLower(mt)
}

// IsXML reports whether a media type is an XML one, covering the +xml
// structured suffix that SOAP 1.2 (application/soap+xml) and most modern XML
// vocabularies use.
func IsXML(mediaType string) bool {
	return mediaType == "text/xml" || mediaType == applicationXML || strings.HasSuffix(mediaType, "+xml")
}

// SuccessContentTypes gathers the media types of every 2xx response, falling
// back to `default` when the document declares no success status.
func SuccessContentTypes(responses *openapi3.Responses) []string {
	var success, fallback []string
	for status, ref := range responses.Map() {
		if ref == nil || ref.Value == nil {
			continue
		}
		for mt := range ref.Value.Content {
			switch {
			case len(status) == statusCodeDigits && status[0] == '2':
				success = append(success, mt)
			case status == defaultResponse:
				fallback = append(fallback, mt)
			}
		}
	}
	if len(success) == 0 {
		success = fallback
	}
	sort.Strings(success)
	return success
}
