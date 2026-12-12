// Package blobserve writes stored binary content to an HTTP response.
//
// Every raw-content endpoint in the platform — portal assets, asset versions,
// thumbnails, public share content, managed resources — serves bytes that a
// user uploaded or an upstream API produced, under a content type that came
// from the same untrusted place. They all need the same six things, and
// getting any of them wrong on one endpoint is a bug on that endpoint alone,
// which is why this is one function rather than a convention:
//
//   - A sandbox Content-Security-Policy, so bytes that reach a browser as a
//     document cannot script the platform's origin whatever their type.
//   - X-Content-Type-Options: nosniff, so a browser cannot decide for itself
//     that a text/plain response is really HTML and run it.
//   - A Content-Type reduced to a parsed, parameter-free media type, so a
//     stored value like `text/plain; charset=utf-8"><script>` cannot smuggle
//     anything into the header.
//   - Content-Disposition: attachment for the scriptable document families
//     (HTML, XHTML, JSX, SVG, JavaScript, XML), which must never render inline
//     on the platform's own origin, and inline for the passive families a
//     viewer embeds.
//   - Byte-range support, so an audio or video element can seek without
//     downloading the whole object first.
//   - A Cache-Control default of `private`, so an endpoint that authorizes its
//     caller does not hand its bytes to a shared cache by saying nothing, and
//     `private, no-cache` with an ETag for a body derived at serve time
//     (Options.Revalidate).
package blobserve

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// sandboxCSP is the Content-Security-Policy every response carries.
//
// `default-src 'none'` denies the document every fetch it could make, and
// because script-src falls back to it, that includes inline script, event
// handler attributes and javascript: URLs. `sandbox` with no allow- tokens then
// puts the document in an opaque origin with scripting disabled outright, so a
// type this package failed to classify as scriptable still cannot read the
// platform's cookies or issue same-origin requests as the viewer.
//
// It is unconditional rather than applied only to the types classified as
// scriptable. Stored content has no legitimate need for same-origin script on
// this origin, and a conditional header would put the guarantee back on the
// classification staying complete, which is the failure this header exists to
// remove. A response the browser never turns into a document is unaffected: an
// <img>, <audio> or <video> source is a subresource, and CSP is enforced on
// documents.
//
// The two cases where it could have cost something were checked in Chrome
// against this exact policy string. A PDF still renders in the built-in viewer
// through <object> — the iframe sandbox attribute blocks plugin instantiation,
// this header does not. Attachments still download, whether reached by an
// anchor with a download attribute or by plain navigation. Script in a
// text/html and in an application/xhtml+xml document does not run.
const sandboxCSP = "default-src 'none'; sandbox"

// DefaultCacheControl is written when the caller set no Cache-Control of its
// own. Every endpoint reaching this package authorizes its caller first, and a
// response carrying no directive at all is heuristically storable by a shared
// cache: with ServeContent's Last-Modified as the freshness basis, a CDN or
// ingress cache in front of the platform may reuse one authorized fetch for
// every later request to the same URL, which is authorization bypass by
// omission. `private` says the browser that was authorized may keep it and no
// shared cache may.
//
// Unlike the CSP above this is a default rather than an override: an endpoint
// whose bytes are genuinely anonymous — a fully public share's thumbnail — sets
// `public` deliberately, and that decision belongs to the handler that knows
// who may read the object.
//
// It is exported because the surfaces that do not write through Serve — the
// gateway raw passthrough streams to its own sink — apply the same default, and
// the directive is the contract rather than each surface's opinion.
const DefaultCacheControl = "private"

// CachePrivate marks the response as one only the caller that was authorized
// for it may keep: storable by that browser for maxAge, never by a shared
// cache, and keyed on the credential the browser sends so a cache that does
// store it cannot answer a second caller from the first one's copy.
//
// It is one call rather than two Set lines per endpoint because the pairing is
// the point — a `private` that lost its Vary, or a Vary that lost its
// directive, is the same authorization bypass the pair exists to prevent. An
// endpoint whose bytes are genuinely anonymous writes `public` itself, so the
// exception stays visible at the one place that takes it.
func CachePrivate(w http.ResponseWriter, maxAge time.Duration) {
	w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", int(maxAge.Seconds())))
	w.Header().Set("Vary", "Cookie")
}

// Options describes one blob to serve.
type Options struct {
	// Name is the object's display filename. It is used for the
	// Content-Disposition filename and must not be empty for downloads.
	Name string

	// ContentType is the stored media type. It is sanitized before it reaches
	// the response; an empty or unparseable value serves as
	// application/octet-stream.
	ContentType string

	// ModTime is the object's last-modified time, used for If-Range and
	// conditional-request handling. The zero value disables both.
	ModTime time.Time

	// Data is the object's full content.
	Data []byte

	// Source serves the object's bytes without holding them, in place of
	// Data. Serve uses it when it is set, and Data is then ignored.
	//
	// It exists for a viewer that reads one object many times by byte range:
	// the Parquet viewer reads a footer and then a row group at a time
	// (#1833), and answering each of those from a whole-object read pulls the
	// file once per request. A Source reads the range asked for and nothing
	// else. It is for binary content only: a body the serving rewrite derives
	// from the stored bytes, and the ETag Revalidate takes over it, both need
	// the whole payload and go through Data.
	Source io.ReadSeeker

	// ForceAttachment serves the blob as a download regardless of family. Set
	// it on endpoints that exist to download, not to preview.
	ForceAttachment bool

	// Revalidate marks a body computed at serve time from more than the stored
	// object, so a browser must ask before reusing its copy. The response
	// carries `private, no-cache` and a strong ETag over Data, and no
	// Last-Modified: ModTime is ignored.
	//
	// It exists for textual asset content, which the serving rewrite derives from the
	// stored bytes AND the asset's references (#1835). A references change
	// alters the body without touching the object or its time, so a copy the
	// browser held under heuristic freshness kept rendering the raw mcp:// URIs
	// until a hard refresh. The ETag is taken over the bytes actually served,
	// so every input the body depends on, the rewrite's base URL included,
	// invalidates it, and an unchanged body still revalidates to a 304 with
	// nothing transferred. Last-Modified is withheld because a browser holding
	// only that validator would send If-Modified-Since alone, and the object's
	// time cannot see a references change. Binary content is never rewritten,
	// and is left to the default so a seek does not hash the whole object.
	Revalidate bool

	// ETag is a validator the caller holds without the body, written when
	// Revalidate is not set. ServeRanged sets it from the object's identity,
	// so a streamed download answers a conditional GET with 304 although its
	// bytes were never in hand to hash (#2395).
	ETag string
}

// revalidateCacheControl lets the authorized browser keep a Revalidate body and
// never reuse it unasked. The pairing with Vary is CachePrivate's, for the
// reason given there.
const revalidateCacheControl = "private, no-cache"

// etag is a strong entity tag over the bytes served, the one validator a
// Revalidate response carries.
func etag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// Headers returns the headers that decide how a browser treats untrusted
// bytes: the parsed, parameter-free Content-Type, the sandbox CSP, nosniff, and
// a Content-Disposition whose kind follows the type's family and whose filename
// cannot break out of its quoted parameter.
//
// Only Name, ContentType and ForceAttachment are read; ModTime and Data
// describe a body this function does not write. It is separate from Serve for
// the surfaces that do not answer through an http.ResponseWriter — the gateway
// raw passthrough streams to its own sink — so the rendering decision is made
// once for every byte-serving surface rather than restated per transport.
// Cache-Control is not included: it is a default a caller may override, not a
// rendering decision, and DefaultCacheControl carries it.
func Headers(opts Options) http.Header {
	ct := contenttype.Normalize(opts.ContentType)
	if ct == "" {
		ct = contenttype.OctetStream
	}
	h := make(http.Header, 4)
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", ct)
	h.Set("Content-Disposition", disposition(ct, opts))
	return h
}

// Serve writes the blob to w, honoring range requests in r.
//
// A GET carrying SheetsParam for an Excel workbook is answered with the
// workbook's sheets as JSON in place of its bytes (#2952).
func Serve(w http.ResponseWriter, r *http.Request, opts Options) {
	if serveSheets(w, r, opts) {
		return
	}
	maps.Copy(w.Header(), Headers(opts))
	w.Header().Set("Accept-Ranges", "bytes")
	modTime := opts.ModTime
	if opts.Revalidate {
		w.Header().Set("Cache-Control", revalidateCacheControl)
		w.Header().Set("Vary", "Cookie")
		w.Header().Set("ETag", etag(opts.Data))
		modTime = time.Time{}
	} else if opts.ETag != "" {
		w.Header().Set("ETag", opts.ETag)
	}
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", DefaultCacheControl)
	}

	// http.ServeContent supplies Range, If-Range, If-None-Match,
	// If-Modified-Since, Content-Length and the 206/304/416 responses. It only
	// sniffs a Content-Type when the header is unset, and it is set above. It
	// seeks the reader to the range it answers, so a Source reads only that.
	content := opts.Source
	if content == nil {
		content = bytes.NewReader(opts.Data)
	}
	http.ServeContent(w, r, opts.Name, modTime, content)
}

// Object names the stored object a ranged read reads from: the store to ask
// and where the object sits.
type Object struct {
	// Store is the blob store. A store that implements RangeReader can serve
	// a range; one that does not leaves the caller to serve the bytes itself.
	Store  any
	Bucket string
	Key    string
	// Size is what the caller's record says the object holds. It is not
	// trusted: an object can be replaced in place by a writer that never
	// touches the record (a vendor drop, #1833), so the size served by is the
	// one the store reports.
	Size int64
}

// ServeRanged answers r by reading only the bytes the response needs, and
// reports whether it did. It reports false, having written nothing, when the
// store cannot read ranges or cannot read the object at all (missing, empty,
// unavailable), and the caller then serves the object's bytes as it otherwise
// would, which answers a missing object with the caller's own 404.
//
// It is how every content endpoint serves binary content, with or without a
// Range header (#2395): a viewer reading one file many times by range (#1833),
// a <video> seeking through a referenced clip, and a download, none of which
// holds the object in memory. Only the block being copied is held.
//
// Before any header is written, one ranged read learns the object's size from
// the store: the first block for a whole-object GET, which is the first thing
// the response sends anyway, and one byte for a ranged GET or a HEAD, whose
// range is known only inside http.ServeContent.
func ServeRanged(w http.ResponseWriter, r *http.Request, opts Options, obj Object) bool {
	reader, ok := obj.Store.(RangeReader)
	if !ok {
		return false
	}
	ctx := r.Context()
	probe := int64(blockSize)
	if r.Method == http.MethodHead || r.Header.Get("Range") != "" {
		probe = 1
	}
	head, size, err := reader.GetObjectRange(ctx, obj.Bucket, obj.Key, 0, probe)
	if err != nil || size <= 0 || len(head) == 0 {
		return false
	}
	source := NewRangeSource(size, func(offset, length int64) ([]byte, error) {
		body, _, err := reader.GetObjectRange(ctx, obj.Bucket, obj.Key, offset, length)
		return body, err //nolint:wrapcheck // named by RangeSource.Read
	})
	if probe == blockSize {
		source.block, source.start = head, 0
	}
	opts.Source = source
	if opts.ETag == "" && !opts.Revalidate {
		opts.ETag = ObjectETag(Object{Bucket: obj.Bucket, Key: obj.Key, Size: size}, opts.ModTime)
	}
	Serve(w, r, opts)
	return true
}

// ObjectETag is a strong entity tag over a stored object's identity: where it
// is, how many bytes it holds and when it last changed. Every write of an
// object moves at least one of them, and it is computed without reading a byte,
// which is what a streamed response needs.
func ObjectETag(obj Object, modTime time.Time) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%d\x00%d",
		obj.Bucket, obj.Key, obj.Size, modTime.UnixNano()))
	return `"o-` + hex.EncodeToString(sum[:16]) + `"`
}

// disposition builds the Content-Disposition header. Scriptable document types
// are always attachments: rendering author-controlled HTML, XHTML, JSX, SVG,
// JavaScript or XML inline on the platform's origin would let a stored asset
// script the platform.
func disposition(ct string, opts Options) string {
	kind := "inline"
	if opts.ForceAttachment || contenttype.IsScriptableDocument(ct) {
		kind = "attachment"
	}
	name := sanitizeFilename(opts.Name)
	if name == "" {
		return kind
	}
	return kind + filenameParams(withExtension(name, ct))
}

// filenameParams is the filename parameters of a Content-Disposition, written
// as RFC 6266 has them (#3026): a quoted filename every client reads, holding
// only printable ASCII, and, when the name holds anything else, a filename*
// carrying the name itself percent-encoded as UTF-8, which a client prefers.
// The name never reaches the header raw.
func filenameParams(name string) string {
	fallback := strings.Map(func(r rune) rune {
		if r > 0x7e {
			return '_'
		}
		return r
	}, name)
	// sanitizeFilename left no quote or backslash, so %q writes the name as
	// it is, inside quotes.
	params := fmt.Sprintf("; filename=%q", fallback)
	if fallback != name {
		params += "; filename*=UTF-8''" + extValue(name)
	}
	return params
}

// extValue percent-encodes a name as an RFC 8187 ext-value: every byte that
// is not an attr-char is written as %XX, so nothing in it ends the parameter.
func extValue(name string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := range len(name) {
		c := name[i]
		if isAttrChar(c) {
			_ = b.WriteByte(c) // strings.Builder.WriteByte never fails
			continue
		}
		_ = b.WriteByte('%')
		_ = b.WriteByte(hexDigits[c>>4])
		_ = b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String()
}

// isAttrChar reports whether c may appear unencoded in an ext-value.
func isAttrChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	default:
		return strings.IndexByte("!#$&+-.^_`|~", c) >= 0
	}
}

// withExtension gives a name that has no extension the one its content type
// maps to, so a saved download opens in the program for it. An asset is named
// by its author (a script's output is named "sales"), and a workbook saved as
// "sales" is a file Excel does not recognize by name. A name that already has
// an extension, and a type with none better than ".bin", are left alone.
func withExtension(name, ct string) string {
	if path.Ext(name) != "" {
		return name
	}
	ext := contenttype.Extension(ct)
	if ext == contenttype.Extension(contenttype.OctetStream) {
		return name
	}
	return name + ext
}

// sanitizeFilename strips the characters that would break out of the quoted
// filename parameter or inject a second header.
func sanitizeFilename(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20, r == 0x7f: // control characters, including CR and LF
			return -1
		case r == '"', r == '\\', r == '/':
			return '_'
		default:
			return r
		}
	}, name)
	return strings.TrimSpace(name)
}
