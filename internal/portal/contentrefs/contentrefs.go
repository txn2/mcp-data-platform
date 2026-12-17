// Package contentrefs reads what a document body says about references: the
// mcp:// URIs and mcp:asset:<id> references it names, which of those its asset
// does not declare, and which it uses as a link target (#1834, #1875).
//
// It is a lexical reading of text and grants nothing. Declaring a reference,
// and serving one, belong to internal/portal/assetrefs; a managed script's
// export and an agent's save both read a body through this package, so the two
// report the same references in the same words.
package contentrefs

import (
	"regexp"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/refscheme"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// namedAssetPrefix is the mcp:asset:<id> form a content body names another
// asset by, built from the one reference vocabulary so it is the string a
// search hit carries.
var namedAssetPrefix = knowledgepage.EntityRef{TargetType: knowledgepage.RefTargetAsset}.URN()

// namedFormPrefix is the mcp:form:<endpoint> form a body embeds a form by
// (#2177), and namedEndpointPrefix the mcp:endpoint:<name> form it calls an
// endpoint by (#2457); assetrefs.FormURIPrefix and EndpointURIPrefix,
// restated so this package stays free of the reference layer.
const (
	namedFormPrefix     = refscheme.Form
	namedEndpointPrefix = refscheme.Endpoint
)

// namedPrefixes are the reference forms a body is read for: a managed resource
// by its default-scheme URI, then an asset by its mcp:asset:<id> reference,
// then a form by mcp:form:<endpoint> and an endpoint by mcp:endpoint:<name>.
var namedPrefixes = []string{resource.DefaultURIScheme + "://", namedAssetPrefix, namedFormPrefix, namedEndpointPrefix}

// prefixes are namedPrefixes and the scheme resources are stored under, when
// the deployment named its own (#2776).
func prefixes() []string {
	stored := refscheme.StoredResourceScheme() + "://"
	if stored == namedPrefixes[0] {
		return namedPrefixes
	}
	return append([]string{stored}, namedPrefixes...)
}

// uriTerminators end a reference string written into a body: whitespace, the
// quotes and brackets markup and code put around a URL, and the backslash a
// string literal escapes with. A reference contains none of them, so the first
// one is where the reference the author wrote stops.
const uriTerminators = " \t\r\n\"'`<>()[]{}\\"

// uriTrailing is trimmed off the end of a candidate because prose puts it
// there: "see mcp://global/brand/logo.svg." names the file, not the period.
const uriTrailing = ".,;:!?"

// UndeclaredConsequence is what happens to references a body names and its
// asset does not declare, in the words every surface that reports them uses
// (a script's run log, a save's result): the serving rewrite leaves them as
// written, so whatever loads one gets nothing.
const UndeclaredConsequence = "they are served as written and resolve to nothing"

// Named returns every distinct reference string a textual body names: each
// managed resource by its mcp:// URI, then each asset by its mcp:asset:<id>
// reference, both in the order they first appear.
//
// It recognizes mcp:// and the scheme resources are stored under
// (resources.managed.uri_scheme), and references under the deployment's
// reference scheme as well as mcp: (#2776), returning each in the canonical
// form.
//
// It is the reading the serving rewrite would need a declaration for, so a
// surface can tell an author which references in a document will be served as
// written and resolve to nothing (#1834, #1875). It grants nothing: a string
// found here is a string, and only a declaration makes it load.
func Named(body string) []string {
	body = refscheme.Canon(body)
	var out []string
	seen := map[string]bool{}
	for _, prefix := range prefixes() {
		rest := body
		for {
			i := strings.Index(rest, prefix)
			if i < 0 {
				break
			}
			rest = rest[i:]
			end := strings.IndexAny(rest, uriTerminators)
			if end < 0 {
				end = len(rest)
			}
			uri := strings.TrimRight(rest[:end], uriTrailing)
			rest = rest[end:]
			if len(uri) > len(prefix) && !seen[uri] {
				seen[uri] = true
				out = append(out, uri)
			}
		}
	}
	return out
}

// Undeclared returns the reference strings body names that declared does not
// list, in the order Named finds them. Each declared entry is trimmed and
// written in the canonical form first, as a declaration is recorded and as
// Named returns what the body names, so a reference declared under the
// deployment's scheme matches the body naming it either way (#3104).
func Undeclared(body string, declared []string) []string {
	listed := make(map[string]bool, len(declared))
	for _, d := range declared {
		listed[refscheme.Canon(strings.TrimSpace(d))] = true
	}
	var out []string
	for _, uri := range Named(withoutAssetLinks(body)) {
		if !listed[uri] {
			out = append(out, uri)
		}
	}
	return out
}

// withoutAssetLinks is body with every mcp:asset:<id> link target removed: a
// link between assets is not a reference (#2432), so an asset named only as
// one is not undeclared. The same asset loaded elsewhere in the body (a fetch,
// an <img src>) is still read, and still reported when undeclared.
func withoutAssetLinks(body string) string {
	body = anchorTag.ReplaceAllStringFunc(body, func(tag string) string {
		if IsDownloadAnchor(tag) {
			return tag
		}
		return cutAssetRefs(tag, hrefValue.FindAllStringIndex(tag, -1), nil)
	})
	isImage := func(loc []int) bool { return body[loc[0]] == '!' }
	return cutAssetRefs(body, markdownLink.FindAllStringIndex(body, -1), isImage)
}

// cutAssetRefs removes the mcp:asset:<id> reference that starts at the end of
// each match in s, leaving every other reference and the matches skip
// reports as they are.
func cutAssetRefs(s string, matches [][]int, skip func(loc []int) bool) string {
	var out strings.Builder
	last := 0
	for _, loc := range matches {
		if loc[1] < last || (skip != nil && skip(loc)) {
			continue
		}
		_, _ = out.WriteString(s[last:loc[1]])
		last = loc[1] + assetRefLen(s[loc[1]:])
	}
	_, _ = out.WriteString(s[last:])
	return out.String()
}

// assetRefLen is the length of the mcp:asset:<id> reference s starts with, 0
// when it starts with none or with another kind of reference.
func assetRefLen(s string) int {
	ref := refAt(s)
	if _, ok := AssetID(ref); !ok {
		return 0
	}
	return len(ref)
}

// refAt returns the reference string s starts with, or "" when s does not
// start with one: a known prefix followed by at least one character before a
// terminator, with trailing prose punctuation removed.
func refAt(s string) string {
	for _, prefix := range namedPrefixes {
		if !strings.HasPrefix(s, prefix) {
			continue
		}
		end := strings.IndexAny(s, uriTerminators)
		if end < 0 {
			end = len(s)
		}
		uri := strings.TrimRight(s[:end], uriTrailing)
		if len(uri) > len(prefix) {
			return uri
		}
	}
	return ""
}

// shownRefAt is refAt that also reads a reference written under the
// deployment's display scheme, as written (#3104): a page exported before
// exports were made canonical names a resource as acme://, and its download
// anchor is rewritten as the canonical spelling's is.
func shownRefAt(s string) string {
	if ref := refAt(s); ref != "" || !refscheme.Rewrites() {
		return ref
	}
	if !strings.HasPrefix(s, refscheme.Scheme()+":") || refAt(refscheme.Canon(s)) == "" {
		return ""
	}
	end := strings.IndexAny(s, uriTerminators)
	if end < 0 {
		end = len(s)
	}
	return strings.TrimRight(s[:end], uriTrailing)
}

var (
	// anchorTag is an HTML, JSX or SVG element a reader follows: <a> and an
	// image map's <area>. Everything up to the tag's closing '>' is its
	// attributes.
	anchorTag = regexp.MustCompile(`(?is)<(?:a|area)\s[^>]*>`)

	// hrefValue is where an anchor's href value starts, in markup (href="x",
	// href='x', href=x), in SVG (xlink:href) and in JSX (href={"x"},
	// href={`x`}). The value itself is read by refAt from the match's end.
	hrefValue = regexp.MustCompile("(?is)(?:^|\\s)(?:xlink:)?href\\s*=\\s*\\{?\\s*[\"'`]?\\s*")

	// markdownLink is the opening of an inline Markdown link or image up to
	// its destination: "[text](" or "![alt](", with an optional '<' the
	// destination may be wrapped in. The '!' is part of the match, because an
	// image loads its destination and a link is followed.
	markdownLink = regexp.MustCompile(`!?\[[^\[\]\n]*\]\(\s*<?`)

	// markdownFence and markdownCode are a fenced code block and an inline
	// code span. What they hold is shown as text, so a reference written in
	// one is an example and is not read.
	markdownFence = regexp.MustCompile("(?s)(?:^|\\n)[ \\t]*(?:```|~~~).*?\\n[ \\t]*(?:```|~~~)[ \\t]*(?:\\n|$)")
	markdownCode  = regexp.MustCompile("`[^`\\n]+`")
)

// Linked returns each distinct reference string a body uses as a link target,
// in the order they first appear: an <a> or <area> href in HTML, XHTML, JSX,
// SVG or the markup a Markdown document embeds, and a Markdown link or
// autolink. Any other content type has no links and returns nil.
//
// A reference is served as the bytes of what it names, so it can be loaded
// (an <img src>, a stylesheet, a fetch) and it cannot be followed: the frame a
// document renders in blocks navigation, and a destination that is a file's
// raw bytes is not a page, so a write linking one is refused rather than
// stored as a link that goes nowhere (#1875). A Markdown image, ![alt](ref), loads its destination and is
// not a link, and neither is an anchor with a download attribute, which saves
// the file (#2127). An mcp:asset:<id> link target is a link between assets
// (#2432): LinkedAssets reads those and RefusedLinks the rest.
func Linked(body, contentType string) []string {
	switch contenttype.Normalize(contentType) {
	case contenttype.HTML, contenttype.XHTML, contenttype.JSX, contenttype.SVG:
		return dedupe(anchorRefs(body))
	case contenttype.Markdown:
		prose := markdownCode.ReplaceAllString(markdownFence.ReplaceAllString(body, ""), "")
		return dedupe(append(anchorRefs(prose), markdownRefs(prose)...))
	default:
		return nil
	}
}

// LinkedAssets returns the ids of the assets a body links to (#2432): each
// link target written as mcp:asset:<id>, in the order they first appear. A
// link between assets is a pointer: saving one grants nothing and checks
// nothing, and following it opens the target in the portal, whose own access
// check decides what the reader sees.
func LinkedAssets(body, contentType string) []string {
	var ids []string
	for _, ref := range Linked(body, contentType) {
		if id, ok := AssetID(ref); ok {
			ids = append(ids, id)
		}
	}
	return dedupe(ids)
}

// RefusedLinks returns the link targets a write is refused for: every one
// except an mcp:asset:<id> link, which #2432 made a link between assets. A
// managed resource (mcp://) or a form used as a link target still goes
// nowhere: its reference is served as bytes, not as a page.
func RefusedLinks(body, contentType string) []string {
	var out []string
	for _, ref := range Linked(body, contentType) {
		if _, ok := AssetID(ref); !ok {
			out = append(out, ref)
		}
	}
	return out
}

// AssetID returns the asset id an mcp:asset:<id> reference names, without a
// fragment or query, and whether ref is one.
func AssetID(ref string) (string, bool) {
	id, ok := strings.CutPrefix(refscheme.Canon(ref), namedAssetPrefix)
	if !ok {
		return "", false
	}
	if i := strings.IndexAny(id, "#?/"); i >= 0 {
		id = id[:i]
	}
	return id, id != ""
}

// anchorRefs returns the reference each anchor in body links to. An anchor
// with a download attribute is not a link: it saves the file it names, which
// is what a reference is served as (#2127).
func anchorRefs(body string) []string {
	var out []string
	for _, tag := range anchorTag.FindAllString(body, -1) {
		if IsDownloadAnchor(tag) {
			continue
		}
		for _, loc := range hrefValue.FindAllStringIndex(tag, -1) {
			if uri := refAt(tag[loc[1]:]); uri != "" {
				out = append(out, uri)
			}
		}
	}
	return out
}

// markdownRefs returns the reference each Markdown link and autolink in body
// is a link to, leaving out images.
func markdownRefs(body string) []string {
	var out []string
	for _, loc := range markdownLink.FindAllStringIndex(body, -1) {
		// A match opens with the '!' exactly when it is an image.
		isImage := body[loc[0]] == '!'
		if uri := refAt(body[loc[1]:]); uri != "" && !isImage {
			out = append(out, uri)
		}
	}
	// A Markdown autolink, <reference>, renders as a link to what it wraps.
	// The closing '>' must follow the reference directly, or this is markup
	// and the anchor reading has it.
	for rest := body; ; {
		i := strings.IndexByte(rest, '<')
		if i < 0 {
			return out
		}
		rest = rest[i+1:]
		if uri := refAt(rest); uri != "" && strings.HasPrefix(rest[len(uri):], ">") {
			out = append(out, uri)
		}
	}
}

// dedupe keeps the first occurrence of each string, in order.
func dedupe(in []string) []string {
	var out []string
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

var (
	// quotedValue is an attribute value in quotes, or a JSX expression in
	// braces. Its text says nothing about which attributes the tag has.
	quotedValue = regexp.MustCompile(`"[^"]*"|'[^']*'|\{[^{}]*\}`)

	// downloadAttr is the download attribute, bare or with a value. The
	// whitespace before it keeps data-download and similar names out.
	downloadAttr = regexp.MustCompile(`(?i)\sdownload(?:[\s=/>]|$)`)
)

// IsDownloadAnchor reports whether an <a> or <area> tag, from its '<' to its
// '>', carries a download attribute: the reader saves what it names rather
// than following it.
func IsDownloadAnchor(tag string) bool {
	return downloadAttr.MatchString(quotedValue.ReplaceAllString(tag, `""`))
}

// RewriteDownloadAnchors returns body with the reference each download anchor
// names replaced by what replace returns for it, leaving every other anchor
// and every other occurrence of the reference as written. replace reports
// false for a reference it does not serve, which is left as written. It is
// what lets the serving rewrite give a download anchor a URL that serves the
// file as an attachment while an <img> naming the same file loads it.
func RewriteDownloadAnchors(body string, replace func(ref string) (string, bool)) string {
	return anchorTag.ReplaceAllStringFunc(body, func(tag string) string {
		if !IsDownloadAnchor(tag) {
			return tag
		}
		var b strings.Builder
		last := 0
		for _, loc := range hrefValue.FindAllStringIndex(tag, -1) {
			uri := shownRefAt(tag[loc[1]:])
			if uri == "" {
				continue
			}
			to, ok := replace(uri)
			if !ok {
				continue
			}
			_, _ = b.WriteString(tag[last:loc[1]])
			_, _ = b.WriteString(to)
			last = loc[1] + len(uri)
		}
		_, _ = b.WriteString(tag[last:])
		return b.String()
	})
}
