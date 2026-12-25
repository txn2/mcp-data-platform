// Package catalog models versioned, globally-owned OpenAPI spec
// bundles that api-gateway connections reference.
//
// An API catalog represents the *API* (Salesforce REST, Google Drive,
// Stripe), not the credential pointing at it. A single Salesforce
// catalog backs both the sandbox and production connections in a
// deployment, so operators don't paste the same documentation N
// times to talk to N environments.
//
// Each (name, version) pair is its own catalog row. Cloning to a new
// version creates a new row; existing connections stay on the old
// catalog until the operator explicitly migrates them. The model
// never sees catalogs directly — it queries connections, and the
// toolkit resolves connection → catalog → specs internally.
package catalog

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/swagger2"
)

// ErrNotFound is returned when a catalog or spec lookup misses.
var ErrNotFound = errors.New("catalog: not found")

// ErrConflict is returned when a uniqueness invariant would be
// violated (duplicate (name, version) on a catalog, duplicate
// spec_name within a catalog).
var ErrConflict = errors.New("catalog: conflict")

// ErrInvalidID is returned when a catalog ID does not match the slug
// shape required by the store. IDs are operator-supplied and
// immutable after creation, so we validate aggressively up front.
var ErrInvalidID = errors.New("catalog: invalid id")

// ErrInvalidBasePath is returned when an operator-supplied per-spec
// base path fails validation. Exported so callers can map it to a
// 400 response without string-matching the error message.
var ErrInvalidBasePath = errors.New("catalog: invalid base_path")

// ErrInvalidSpecMetadata is returned when an operator-supplied
// per-spec Title or Description override fails validation (embedded
// CR/LF/NUL or over the length cap). Exported so the admin handler
// can map it to a 400 without string-matching the error message.
var ErrInvalidSpecMetadata = errors.New("catalog: invalid spec metadata")

// ErrInvalidSpecName is returned when a spec name doesn't match the
// component-slug shape. Spec names appear in MCP tool output (the
// `spec` field on OperationSummary) so we constrain them to a
// model-friendly subset. The message is operator-facing (it surfaces
// in the admin handler's 400 response) so it spells out the rule
// rather than just saying "invalid".
var ErrInvalidSpecName = errors.New("catalog: spec name must be lowercase letters, digits, hyphens, or underscores (1 to 64 chars, must start and end with a letter or digit)")

// SourceKind enumerates how a spec entered the system.
const (
	SourceInline = "inline"
	SourceUpload = "upload"
	SourceURL    = "url"
	// SourceEmbedded marks a spec whose content is sourced from a
	// document embedded in the platform binary rather than supplied by
	// an operator. The only producer today is the built-in
	// platform-admin self-connection, which seeds its catalog from the
	// generated OpenAPI document embedded at build time. Operators
	// cannot create embedded specs through the admin API; the kind
	// exists so the self-seeded row is distinguishable from
	// operator-managed inline/upload/url specs (e.g. the portal does
	// not offer a "Refresh"/"Edit content" affordance for it).
	SourceEmbedded = "embedded"
)

// SpecFormat enumerates what an operator supplied a spec as.
//
// It is orthogonal to SourceKind: a WSDL can be pasted, uploaded, or fetched
// and refreshed from its ?wsdl URL exactly like an OpenAPI document, so the
// two answer different questions — how the bytes arrived, and what the bytes
// are.
const (
	// FormatOpenAPI is an OpenAPI 3.x document, the default and what every
	// spec written before #1736 is.
	FormatOpenAPI = "openapi"
	// FormatWSDL is a WSDL 1.1 document. The gateway never parses it: the
	// admin handler renders it to OpenAPI at save time and stores the
	// result in OpenAPIContent, which is what Effective returns.
	FormatWSDL = "wsdl"
	// FormatGraphQL is a GraphQL schema, in SDL. Unlike a WSDL it is not
	// rendered into OpenAPI, because it is not served to the HTTP gateway
	// at all: it is the schema a graphql connection referencing this
	// catalog answers with (#1745). Content is the effective document, and
	// every OpenAPI reader skips the entry rather than parsing it.
	FormatGraphQL = "graphql"
)

// ErrInvalidSpecFormat is returned for a spec_format outside the known set.
var ErrInvalidSpecFormat = errors.New("catalog: invalid spec_format (want openapi|wsdl|graphql)")

// The catalogs the platform seeds itself at every start: the one of its admin
// API and the one of its utility operations.
const (
	AdminCatalogID   = "platform-admin"
	UtilityCatalogID = "util"
)

// BuiltIn reports whether the platform seeds the catalog itself. A change to
// one would be lost at the next start, so none is taken.
func BuiltIn(id string) bool { return id == AdminCatalogID || id == UtilityCatalogID }

// Catalog is the header row in api_catalogs. The (Name, Version)
// pair is unique across the table; (ID) is the immutable handle
// connections reference. ID is operator-chosen at create and never
// changes — editing the catalog's display fields preserves it so
// downstream references stay valid.
type Catalog struct {
	ID          string
	Name        string
	Version     string
	DisplayName string
	Description string
	CreatedBy   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SpecEntry is a single component OpenAPI document inside a catalog.
// Content is plain text (YAML or JSON); the toolkit parses it at
// connection-load time. SourceURL/ETag/LastFetchedAt populate when
// SourceKind == SourceURL so the portal can offer a "Refresh" action.
//
// BasePath is the operator-supplied override for the URL path
// segment prepended to every operation in this spec when the
// connection invokes the upstream. Empty means "no override"; the
// toolkit falls back to deriving the prefix from servers[0].url
// in the spec content. Set this when the spec ships without a
// servers[] entry, or when the operator's deployment targets a
// path that does not match what the spec author wrote (sandbox,
// proxy, version pin). Must start with "/" when non-empty;
// trailing slash is stripped at validation time.
//
// Title and Description are operator-supplied overrides for the
// per-spec summary emitted at api_discover's specs level. Empty means
// "no override"; the toolkit
// derives the value from the spec content's info.title /
// info.description at registration time. Set these when the spec
// ships without a useful info.description, or when the operator wants
// a deployment-specific label. Normalized on write: trimmed, no
// embedded CR/LF/NUL, title capped at 200 chars, description at 2000.
type SpecEntry struct {
	SpecName      string
	Content       string
	SourceKind    string
	SourceURL     string
	ETag          string
	BasePath      string
	Title         string
	Description   string
	LastFetchedAt time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	// OperationCount is the number of operations the spec
	// content parses to. The admin handler sets this on every
	// write so the embedding-job reconciler can compare it
	// against the row count in api_catalog_operation_embeddings
	// to detect gaps in pure SQL. A value of 0 means either an
	// empty spec or a spec that has not been re-saved since
	// migration 000045 added the column; the reconciler treats
	// both the same way (no work to enqueue when the embedding
	// row count is also 0).
	OperationCount int
	// SpecFormat is what the operator supplied Content as: FormatOpenAPI
	// (the default, and what an empty value means) or FormatWSDL.
	SpecFormat string
	// OpenAPIContent is the OpenAPI document rendered from a Content that
	// is not already one. It is empty for FormatOpenAPI, where Content is
	// the effective document itself.
	//
	// Keeping both is what lets a read return the WSDL the operator wrote
	// rather than a generated document they have never seen, while every
	// reader downstream still gets a document it can parse.
	OpenAPIContent string
}

// Effective is the OpenAPI document this spec entry serves.
//
// Every consumer of a spec — the toolkit's registration parse, the operations
// browser, the embedding worker — wants the document the gateway serves, not
// the bytes the operator typed. Those are the same thing for an OpenAPI spec
// and different for every other format, and this is the one place that
// difference is resolved.
func (s SpecEntry) Effective() string {
	if s.OpenAPIContent != "" {
		return s.OpenAPIContent
	}
	return s.Content
}

// ConvertedFrom names the format Content was converted from when the spec was
// supplied as an OpenAPI spec in an older version (#2005): swagger2.ConvertedFrom
// for a Swagger 2.0 document, and empty when Content is the document served.
func (s SpecEntry) ConvertedFrom() string {
	if s.Format() == FormatOpenAPI && s.OpenAPIContent != "" {
		return swagger2.ConvertedFrom
	}
	return ""
}

// Format is the spec's format, resolving the empty value every row written
// before #1736 carries.
func (s SpecEntry) Format() string {
	if s.SpecFormat == "" {
		return FormatOpenAPI
	}
	return s.SpecFormat
}

// ServesOpenAPI reports whether Effective is a document the HTTP gateway
// reads. A catalog may hold a spec for another kind — a GraphQL schema is
// SDL, which no OpenAPI reader parses — so the readers that walk a
// catalog's specs ask this rather than discovering it as a parse failure
// and reporting a broken spec (#1745).
func (s SpecEntry) ServesOpenAPI() bool {
	return s.Format() != FormatGraphQL
}

// Update carries the partial-edit shape used by Store.UpdateCatalog.
// Nil pointer = leave unchanged. The ID is immutable and intentionally
// absent.
type Update struct {
	Name        *string
	Version     *string
	DisplayName *string
	Description *string
}

// idPattern constrains catalog IDs to lowercase alphanumeric plus
// hyphens, 1-100 chars, with no leading/trailing hyphen. The shape
// is restrictive on purpose: IDs flow into HTTP paths
// (/api/v1/admin/api-catalogs/{id}) and the connection config JSONB,
// so anything that would need URL-encoding or shell-quoting is
// rejected up front.
var idPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,98}[a-z0-9])?$`)

// specNamePattern is identical in shape to idPattern. Spec names
// appear in the `spec` field of OperationSummary that the model
// reads, so we keep them slug-friendly for the same reasons.
var specNamePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9_-]{0,62}[a-z0-9])?$`)

// ValidateID reports whether s is acceptable as a catalog ID.
// Returns ErrInvalidID on failure so callers can wrap it without
// constructing a fresh sentinel.
func ValidateID(s string) error {
	if !idPattern.MatchString(s) {
		return ErrInvalidID
	}
	return nil
}

// ValidateSpecName reports whether s is acceptable as a component
// spec name within a catalog.
func ValidateSpecName(s string) error {
	if !specNamePattern.MatchString(s) {
		return ErrInvalidSpecName
	}
	return nil
}

// ValidateSpecFormat reports whether s is a known spec format. The empty
// string is accepted and means FormatOpenAPI, so a caller that predates the
// field is not required to start sending it.
func ValidateSpecFormat(s string) error {
	switch s {
	case "", FormatOpenAPI, FormatWSDL, FormatGraphQL:
		return nil
	default:
		return ErrInvalidSpecFormat
	}
}

// ValidateSourceKind reports whether s is one of the known source
// kinds. Returns nil on match, an error otherwise. SourceEmbedded is
// accepted here (the platform-admin self-seed writes it) but is not an
// operator-selectable kind: the admin handler restricts operator input
// to inline|upload|url separately.
func ValidateSourceKind(s string) error {
	switch s {
	case SourceInline, SourceUpload, SourceURL, SourceEmbedded:
		return nil
	default:
		return errors.New("catalog: invalid source_kind (want inline|upload|url|embedded)")
	}
}

// NormalizeBasePath validates and normalizes an operator-supplied
// SpecEntry.BasePath. Empty input returns empty output (the "no
// override" sentinel). Non-empty input is required to start with
// "/", must not contain CR/LF/NUL (header-smuggling vector when
// the path lands in a request line) and must not contain "?" or
// "#" (those terminate the path component of an URL). A trailing
// slash on a non-root value is stripped so the prepended segment
// joins cleanly with operation paths that all start with "/".
func NormalizeBasePath(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if !strings.HasPrefix(s, "/") {
		return "", fmt.Errorf("must start with leading slash: %w", ErrInvalidBasePath)
	}
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("contains CR/LF/NUL: %w", ErrInvalidBasePath)
	}
	if strings.ContainsAny(s, "?#") {
		return "", fmt.Errorf("must not contain query or fragment: %w", ErrInvalidBasePath)
	}
	if s != "/" {
		s = strings.TrimSuffix(s, "/")
	}
	return s, nil
}

// Length caps for the operator-supplied per-spec summary overrides.
// The title lands in single-line list output; the description is a
// short blurb, not the full spec docs. Both caps are generous for
// their purpose while keeping the api_discover specs response bounded.
const (
	maxSpecTitleLen       = 200
	maxSpecDescriptionLen = 2000
)

// NormalizeSpecTitle validates and normalizes an operator-supplied
// SpecEntry.Title override. Empty (after trimming) returns empty
// output, the "no override, derive from info.title" sentinel.
// Non-empty input must not contain CR/LF/NUL (the value lands in
// single-line MCP tool output and operator-facing UI) and is capped
// at 200 characters.
func NormalizeSpecTitle(s string) (string, error) {
	return normalizeSpecMetadata(s, maxSpecTitleLen)
}

// NormalizeSpecDescription validates and normalizes an
// operator-supplied SpecEntry.Description override. Same rules as
// NormalizeSpecTitle with a 2000-character cap.
func NormalizeSpecDescription(s string) (string, error) {
	return normalizeSpecMetadata(s, maxSpecDescriptionLen)
}

// normalizeSpecMetadata trims surrounding whitespace, returns empty
// for the no-override case, rejects embedded control characters, and
// enforces the rune-count cap. The cap counts runes (not bytes) so a
// multi-byte label is measured the way an operator perceives its
// length.
func normalizeSpecMetadata(s string, maxRunes int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("must not contain CR/LF/NUL: %w", ErrInvalidSpecMetadata)
	}
	if utf8.RuneCountInString(s) > maxRunes {
		return "", fmt.Errorf("exceeds %d characters: %w", maxRunes, ErrInvalidSpecMetadata)
	}
	return s, nil
}

// UsingConnection is a connection that offers the operations of an API catalog.
type UsingConnection struct {
	Kind string `json:"kind" example:"api"`
	Name string `json:"name" example:"shop"`
	// File is set when the configuration file or the platform itself declares
	// it, so that it is not changed in the portal.
	File bool `json:"file,omitempty"`
}
