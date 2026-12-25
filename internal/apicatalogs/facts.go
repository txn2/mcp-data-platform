// Package apicatalogs is what the administrators' pages of API catalogs read
// and change (#3457, #3458): the list with its states, one catalog with its
// descriptions, connections and other versions, and the changes to both.
package apicatalogs

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/untrusted"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// The formats of a description, as a list filters by them.
const (
	OpenAPI = "openapi"
	Swagger = "swagger"
	WSDL    = "wsdl"
	GraphQL = "graphql"
)

// labels name the formats for a reader.
var labels = map[string]string{OpenAPI: "OpenAPI", Swagger: "Swagger 2.0", WSDL: "WSDL", GraphQL: "GraphQL"}

const (
	maxTitle   = 200
	maxSummary = 2000
)

// Example is one operation of a description, to show where its calls go.
type Example struct {
	Method string `json:"method" example:"GET"`
	// URL is the whole address when the description names its server.
	URL string `json:"url,omitempty" example:"https://api.courier.example/v2/parcels"`
	// Path is the operation's path without the start every path has.
	Path string `json:"path" example:"/parcels"`
}

// Facts are what a description says of itself.
type Facts struct {
	Title   string `json:"title,omitempty" example:"Courier API"`
	Version string `json:"version,omitempty" example:"2.1"`
	Summary string `json:"summary,omitempty"`
	// Format is the format in words, with its version when the text has one.
	Format  string   `json:"format" example:"OpenAPI 3.0"`
	Example *Example `json:"example,omitempty"`
}

var (
	openAPIKey = regexp.MustCompile(`(?m)^\s*["']?(openapi|swagger)["']?\s*:`)
	sdlWord    = regexp.MustCompile(`(?m)^\s*(schema|type|interface|union|enum|input|scalar|directive|extend)\b`)
)

// Detect tells the format a text is saved as from how it begins.
func Detect(text string) string {
	t := strings.TrimSpace(strings.TrimPrefix(text, "\ufeff"))
	switch {
	case strings.HasPrefix(t, "<"):
		return apicatalog.FormatWSDL
	case strings.HasPrefix(t, "{"), openAPIKey.MatchString(t):
		return apicatalog.FormatOpenAPI
	case sdlWord.MatchString(t):
		return apicatalog.FormatGraphQL
	}
	return apicatalog.FormatOpenAPI
}

// kindOf is the format of a saved description as a list filters by it.
func kindOf(format string, converted bool) string {
	switch {
	case format == apicatalog.FormatWSDL:
		return WSDL
	case format == apicatalog.FormatGraphQL:
		return GraphQL
	case converted:
		return Swagger
	}
	return OpenAPI
}

// FactsOf reads a prepared description.
func FactsOf(spec apicatalog.SpecEntry) Facts {
	kind := kindOf(spec.Format(), spec.OpenAPIContent != "")
	out := Facts{Format: labels[kind]}
	if kind == GraphQL {
		return out
	}
	doc, err := apicatalog.ParseSpec(spec.Effective())
	if err != nil || doc == nil {
		return out
	}
	if kind == OpenAPI {
		if major, rest, ok := strings.Cut(doc.OpenAPI, "."); ok {
			minor, _, _ := strings.Cut(rest, ".")
			out.Format += " " + major + "." + minor
		}
	}
	if doc.Info != nil {
		out.Title = cut(untrusted.Line(doc.Info.Title), maxTitle)
		out.Version = cut(untrusted.Line(doc.Info.Version), maxVersion)
		out.Summary = cut(untrusted.Clean(doc.Info.Description), maxSummary)
	}
	out.Example = exampleOf(doc, spec.SourceURL)
	return out
}

func cut(s string, most int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return s
}

// exampleOf is the first operation, one that only reads when there is one.
func exampleOf(doc *openapi3.T, source string) *Example {
	if doc.Paths == nil {
		return nil
	}
	first := firstOperation(doc.Paths)
	if first == nil {
		return nil
	}
	if server := serverOf(doc, source); server != "" {
		first.URL = strings.TrimRight(server, "/") + first.Path
	}
	return first
}

func firstOperation(paths *openapi3.Paths) *Example {
	var first *Example
	for _, path := range paths.InMatchingOrder() {
		methods := slices.Sorted(maps.Keys(paths.Value(path).Operations()))
		if slices.Contains(methods, http.MethodGet) {
			return &Example{Method: http.MethodGet, Path: untrusted.Line(path)}
		}
		if first == nil && len(methods) > 0 {
			first = &Example{Method: methods[0], Path: untrusted.Line(path)}
		}
	}
	return first
}

// serverOf is the address of the first server, "" when the description names
// none that is complete.
func serverOf(doc *openapi3.T, source string) string {
	if len(doc.Servers) == 0 || doc.Servers[0] == nil {
		return ""
	}
	raw := doc.Servers[0].URL
	for name, v := range doc.Servers[0].Variables {
		if v != nil {
			raw = strings.ReplaceAll(raw, "{"+name+"}", v.Default)
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if !u.IsAbs() {
		from, err := url.Parse(source)
		if err != nil || from.Host == "" {
			return ""
		}
		u = from.ResolveReference(u)
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return untrusted.Line(u.String())
}

// hashOf is what a text is compared by.
func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// unreadSQL is the descriptions whose facts are not those of the text in use.
const unreadSQL = `SELECT s.catalog_id, s.spec_name, s.content, s.openapi_content, s.spec_format, s.source_url, s.updated_at
	FROM api_catalog_specs s LEFT JOIN api_catalog_spec_facts f USING (catalog_id, spec_name)
	WHERE f.read_from IS DISTINCT FROM s.updated_at AND ($1::text[] IS NULL OR s.catalog_id = ANY($1))
	ORDER BY s.catalog_id, s.spec_name LIMIT $2`

// saveFactsSQL keeps since when the text is in use while the text is the same.
// The first time it is the newest change that was put in use, or the time the
// text was fetched.
const saveFactsSQL = `INSERT INTO api_catalog_spec_facts
	(catalog_id, spec_name, read_from, title, version, summary, format, example_method, example_url, example_path, content_hash, in_use_since)
	SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, COALESCE(
		(SELECT max(COALESCE(c.decided_at, c.created_at)) FROM api_catalog_spec_changes c
		  WHERE c.catalog_id = $1 AND c.spec_name = $2 AND c.status = 'applied'), s.last_fetched_at, s.updated_at)
	FROM api_catalog_specs s WHERE s.catalog_id = $1 AND s.spec_name = $2
	ON CONFLICT (catalog_id, spec_name) DO UPDATE SET read_from = EXCLUDED.read_from, title = EXCLUDED.title,
		version = EXCLUDED.version, summary = EXCLUDED.summary, format = EXCLUDED.format, example_method = EXCLUDED.example_method,
		example_url = EXCLUDED.example_url, example_path = EXCLUDED.example_path, content_hash = EXCLUDED.content_hash,
		in_use_since = CASE WHEN api_catalog_spec_facts.content_hash = EXCLUDED.content_hash
			THEN api_catalog_spec_facts.in_use_since ELSE EXCLUDED.read_from END`

type unread struct {
	catalog string
	spec    apicatalog.SpecEntry
}

// ReadFacts reads what up to most descriptions say of themselves, those of the
// catalogs only when there are any named, and answers how many it read.
func ReadFacts(ctx context.Context, db *sql.DB, catalogs []string, most int) (int, error) {
	rows, err := db.QueryContext(ctx, unreadSQL, pq.Array(catalogs), most)
	if err != nil {
		return 0, fmt.Errorf("finding the descriptions to read: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var found []unread
	for rows.Next() {
		var u unread
		s := &u.spec
		if err := rows.Scan(&u.catalog, &s.SpecName, &s.Content, &s.OpenAPIContent, &s.SpecFormat, &s.SourceURL, &s.UpdatedAt); err != nil {
			return 0, fmt.Errorf("finding the descriptions to read: %w", err)
		}
		found = append(found, u)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("finding the descriptions to read: %w", err)
	}
	for _, u := range found {
		f := FactsOf(u.spec)
		eg := cmp.Or(f.Example, &Example{})
		if _, err := db.ExecContext(ctx, saveFactsSQL, u.catalog, u.spec.SpecName, u.spec.UpdatedAt, f.Title, f.Version, f.Summary,
			f.Format, eg.Method, eg.URL, eg.Path, hashOf(u.spec.Content)); err != nil {
			return 0, fmt.Errorf("keeping what a description says: %w", err)
		}
	}
	return len(found), nil
}

// readOwn reads the facts of some catalogs before they are answered. One that
// cannot be read is answered without them.
func readOwn(ctx context.Context, db *sql.DB, catalogs []string) {
	const most = 100
	if _, err := ReadFacts(ctx, db, catalogs, most); err != nil {
		slog.WarnContext(ctx, "api catalogs: reading descriptions failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}
