package knowledge

import (
	"context"
	"errors"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/query"
)

// ErrNotFound is the fetch contract's sentinel for a reference that resolves to
// no content: no provider owns it, it never existed, it was deleted, or it names
// content the caller may not read. The Router returns it (wrapped) from Fetch, and
// the fetch surface maps it to a structured not-found rather than an error, so a
// stale citation is a normal answer ("that reference is gone"), not a failure
// (#694). A Fetcher signals the same condition for a reference it owns by
// returning ErrNotFound; the Router passes it through unchanged.
var ErrNotFound = errors.New("reference not found")

// Document is the full, dereferenced content of a reference that search emitted on
// a Hit. It is the consumer of the Reference field that every searchable source
// already produces: search returns navigational pointers with truncated snippets,
// and fetch turns one pointer back into the whole record.
//
// A source fills the shape that fits it: text-bodied sources (knowledge pages,
// context documents, prompts) put their full text in Body, while structured
// sources (a catalog dataset's context, a managed asset's metadata, a connection's
// descriptor) put their native payload in Content. Reference echoes the resolved
// reference and Source is the provider provenance, so a caller can cite the result
// the same way search let it cite the pointer.
type Document struct {
	// Reference is the canonical citation that was dereferenced (echoed back so a
	// caller can re-cite or cache by it).
	Reference string `json:"reference"`
	// Source is the provider provenance label (the same Source a search Hit carries).
	Source string `json:"source"`
	// Title is a short human label for the content (page title, document title,
	// dataset name, asset name, prompt display name, connection name).
	Title string `json:"title,omitempty"`
	// Slug and Version are a knowledge page's: what apply_knowledge names the
	// page by, and what it takes as base_version (#2917).
	Slug    string `json:"slug,omitempty"`
	Version int    `json:"version,omitempty"`
	// PortalURL is where a person reads it on this deployment's portal: a
	// project's page inside its project (#3143).
	PortalURL string `json:"portal_url,omitempty"`
	// RegisteredOver is, for a table manage_table register made over a
	// managed resource, that file's reference (#3140): the source a person
	// reads and replaces, never the storage the table points at.
	RegisteredOver string `json:"registered_over,omitempty"`
	// Body is the full textual content for text-bodied sources (knowledge page
	// markdown, context-document body, prompt content). Empty for purely structured
	// sources (a dataset, an asset, a connection), which carry their payload in
	// Content instead.
	Body string `json:"body,omitempty"`
	// Content is the source-native full payload for sources whose record is
	// structured (a dataset's TableContext, an asset's metadata, a connection
	// descriptor, the full prompt record). A source may populate both Body and
	// Content when it has a primary text body and structured metadata around it (a
	// prompt fills Body with its text and Content with the whole record); a purely
	// text-bodied source (knowledge page, context document) leaves Content nil.
	Content any `json:"content,omitempty"`
	// EntityURNs are the catalog entities this content is about, when the source
	// links any (a context document's related assets, a dataset's own URN).
	EntityURNs []string `json:"entity_urns,omitempty"`
	// Verifiable names the queryable table this content's claim could be settled
	// against, when one of its linked entities resolves through a query provider
	// (#1220). It is the fetched record's copy of the same marker search puts on a
	// Hit, so a claim read in full is no less checkable than its snippet was. Nil
	// whenever nothing resolved.
	Verifiable *query.Verifiable `json:"verifiable,omitempty"`
	// References are the outbound links this content declares: the other pages and
	// entities it points to, as citable references a caller can fetch in turn (#705).
	// A knowledge page populates these from its tracked entity references, so an agent
	// can deliberately deep-crawl the knowledge graph (fetch the index, follow into
	// the relevant branch) instead of re-parsing links out of the markdown body.
	References []DocumentRef `json:"references,omitempty"`
	// ReferencesWithheld counts the references this content declares that the
	// caller cannot open -- an asset not shared with them, a prompt scoped to
	// someone else -- left out of References without naming them (#2028).
	ReferencesWithheld int `json:"references_withheld,omitempty"`
	// Tables are the query-engine tables the fetched file is readable as: one
	// entry per registration, newest first, in the order and with the content
	// manage_table action=list reports (#1327, #1627). Reading a record in
	// full is where the inventory belongs.
	//
	// This was one entry until #1627, and it named whichever registration was
	// newest even when a follow had recorded that its table was gone -- so a
	// document handed out sample SQL over a table that no longer existed and
	// said nothing about the one that did. Empty when nothing is registered.
	Tables []HitTable `json:"tables,omitempty"`
	// Note is one line about the rendering itself, for the reader of the
	// document: that the file is attached rather than written into Body, that
	// only a prefix of it is shown, or that it was too large to carry at all
	// (#1657). Empty when the document is simply the whole content.
	//
	// It is a field of the record rather than a loose text block so that a
	// client reading structured output sees it, and so there is one place a
	// reader looks for what the answer left out.
	Note string `json:"note,omitempty"`
	// Archive is what a fetched archive (a zip, a tar, a tar.gz) holds: its
	// members' names and sizes, the first up to a bound, and how many there are
	// (#3092). The archive's bytes are not carried: the note names the calls
	// that download or extract it. Nil for any other document.
	Archive *ArchiveListing `json:"archive,omitempty"`
	// Attachment is the fetched file itself, for content that is neither text
	// nor renderable as text: a picture a model looks at, or a family the
	// server has no reader for and the caller's own tools open (#1657).
	//
	// It is carried out of band of the JSON, because the structured result is
	// the same document serialized -- so a Bytes field inside it would ship
	// every byte a second time, base64-expanded, in the very payload the
	// attachment exists to stay out of. The fetch surface reads it and emits
	// one MCP content block; nothing else in the response mentions it.
	Attachment *Attachment `json:"-"`
}

// Attachment is a fetched document's own bytes, for content that is not text.
// Image decides which MCP content block carries it: an image block, which a
// model sees, or an embedded-resource block, which the client's tools open.
type Attachment struct {
	// URI is the canonical mcp:// address of the file, which is what a client
	// re-reads it by.
	URI string
	// MIMEType is the file's stored media type.
	MIMEType string
	// Bytes is the file's content.
	Bytes []byte
	// Image reports that Bytes are a picture.
	Image bool
}

// ArchiveListing is the members of an archive a fetch read (#3092).
type ArchiveListing struct {
	// Format is zip, tar or tar.gz.
	Format string `json:"format"`
	// Members is the first members, in archive order, directories left out.
	Members []ArchiveMember `json:"members"`
	// Total is how many members the archive holds; when StoppedEarly, how many
	// were counted before the listing stopped.
	Total int `json:"total"`
	// StoppedEarly is set when the listing stopped before the archive's end:
	// at the bound on the bytes a compressed archive is read to, or at a part
	// that could not be read.
	StoppedEarly bool `json:"stopped_early,omitempty"`
}

// ArchiveMember is one member of an archive: its name as the archive records
// it, and its size uncompressed.
type ArchiveMember struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

// DocumentRef is one outbound link a Document declares (#705): a reference string a
// caller can fetch, plus its target type so the caller can decide whether to crawl
// it (another knowledge page, a dataset, an asset, a connection, ...).
type DocumentRef struct {
	Reference string `json:"reference"`
	Type      string `json:"type"`
}

// Fetcher is the optional capability of a Provider to dereference a reference (the
// canonical citation string search emits on a Hit) to its full content. A
// provider that can search a store can usually also read one record from it by id;
// implementing Fetcher exposes that as the other half of search. A provider that
// does not implement Fetcher is search-only, and the Router skips it when fetching.
//
// The Router asks each scope-permitted Fetcher in turn whether it owns a reference
// and returns the first owner's content, so ownership across providers is
// partitioned by reference form (mcp:knowledge_page:, mcp:dataset:, ...) and
// never ambiguous.
type Fetcher interface {
	// Fetch dereferences ref to its full content for caller.
	//
	// owned reports whether ref is a form this provider recognizes. When false the
	// Router moves on to the next provider and doc/err are ignored, so a provider
	// must cheaply decline references that are not its own rather than erroring.
	//
	// When owned is true: a nil err returns doc; ErrNotFound means the reference is
	// well-formed and this provider's, but resolves to nothing the caller may read
	// (deleted, never existed, or out of the caller's scope) and is rendered as a
	// structured not-found; any other err is a real fetch failure (store/transport).
	//
	// A per-user provider must scope the read to caller exactly as its Search does:
	// a reference the caller could not have searched must return ErrNotFound, not
	// content, so fetch never widens what a persona can see. A connection-scoped
	// provider (catalog, connections) must likewise apply the caller's connection
	// boundary, which the Router attaches to caller before the walk.
	Fetch(ctx context.Context, ref string, caller Caller) (doc *Document, owned bool, err error)
}

// Fetch dereferences a reference to its full content. It asks each scope-permitted
// Fetcher provider, in registration order, whether it owns the reference and
// returns the first owner's content.
//
// Scope mirrors Search exactly: a per-user provider is consulted only when the
// caller carries an identity (an anonymous caller is never offered per-user
// content), and each provider re-applies its own ownership filter, so fetch can
// never read content the same caller could not have searched. A reference no
// provider owns, an empty reference, or one an owner cannot resolve all return
// ErrNotFound, which the caller renders as a structured not-found.
//
// Unlike Search this does not fan out concurrently: ownership is partitioned by
// reference form, so exactly one provider does real work and the rest decline in a
// cheap prefix check; a serial walk is both correct and the lower-overhead choice.
func (r *Router) Fetch(ctx context.Context, ref string, caller Caller) (*Document, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, ErrNotFound
	}
	// Attach the same connection boundary search applies, so a reference naming a
	// connection the caller's persona may not reach resolves to not-found instead
	// of handing back by citation what search declined to show (#1108).
	caller, _ = r.scoped(caller)
	for _, p := range r.providers {
		f, ok := p.(Fetcher)
		if !ok {
			continue
		}
		// The per-user scope gate is the same one selectProviders applies to search:
		// an anonymous caller is never offered a per-user provider, so it can neither
		// search nor fetch that content.
		if p.Scope() == ScopePerUser && caller.Anonymous() {
			continue
		}
		doc, owned, err := f.Fetch(ctx, ref, caller)
		if !owned {
			continue
		}
		if err != nil {
			// Pass the owner's error through unchanged: it is either ErrNotFound (which
			// the caller matches with errors.Is and renders as a structured not-found) or
			// a provider error the provider already contextualized; wrapping here would
			// add a redundant layer and obscure the sentinel.
			return nil, err //nolint:wrapcheck // deliberate passthrough; preserves the ErrNotFound sentinel
		}
		return doc, nil
	}
	return nil, ErrNotFound
}
