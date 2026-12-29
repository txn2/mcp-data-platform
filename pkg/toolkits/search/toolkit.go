// Package search exposes the universal, topology-free discovery entry point
// (#645) as the search MCP tool. It is a thin surface over knowledge.Router: it
// resolves the caller identity from the platform context, runs one query across
// every searchable source the persona can access, and returns a balanced,
// grouped-by-source result set plus a coverage summary so the agent sees the
// shape of the answer space (datasets, memory, insights, assets, prompts, API
// endpoints, connections) without first having to know the topology. The router
// owns per-source scope enforcement and the balanced allocator; this package
// owns only the tool schema and the request/response shape.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// toolName is the MCP tool name for the universal search entry point; fetchToolName
// is its companion read verb that dereferences a search reference to full content.
const (
	toolName      = "search"
	fetchToolName = "fetch"
)

// searchInput is the deserialized search input. Intent is the natural-language
// description of what the caller wants; Context is optional surrounding detail
// folded into the same query to sharpen ranking. EntityURNs is an exact,
// entity-keyed lookup that unions every source linked to those datasets (the
// catalog entity, URN-linked insights, and URN-linked memory), expanded along
// lineage. Status optionally filters by review state. Sources optionally
// narrows the federation to named sources (it only narrows; it never opts into
// a source the persona could not otherwise access). At least one of intent or
// entity_urns must be set.
type searchInput struct {
	Intent     string   `json:"intent,omitempty"`
	Context    string   `json:"context,omitempty"`
	EntityURNs []string `json:"entity_urns,omitempty"`
	Status     string   `json:"status,omitempty"`
	Sources    []string `json:"sources,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	// Attributes narrows the search to items whose attributes match (#3156):
	// an object, or a string of JSON holding one.
	Attributes json.RawMessage `json:"attributes,omitempty"`
	// Offset selects browse (enumeration) mode together with a single `sources`
	// entry and no intent/entity_urns: it is the 0-based start of the page. It is
	// ignored in search (relevance) mode.
	Offset int `json:"offset,omitempty"`
	// Archived adds a project's archived work items to what the work source
	// answers (#3575).
	Archived bool `json:"archived,omitempty"`
}

// browseOutput is the enumeration response (#695): the source enumerated, its total
// member count, the effective offset/limit of this page, the number shown, and the
// page of members (each a navigational item carrying a `reference` that `fetch`
// reads in full). Unlike searchOutput it is a single flat, unranked list, since a
// browse enumerates one source exhaustively rather than ranking across many.
type browseOutput struct {
	Source string          `json:"source"`
	Total  int             `json:"total"`
	Offset int             `json:"offset"`
	Limit  int             `json:"limit"`
	Count  int             `json:"count"`
	Items  []knowledge.Hit `json:"items"`
}

// searchOutput is the search response: the balanced display set grouped by
// source, a coverage summary (per-source matched vs shown counts, the
// anti-tunnel signal), the total hits shown, and the ranking mode (hybrid when
// an embedder is configured, lexical otherwise). It serializes the router's
// grouped contract directly.
type searchOutput struct {
	Groups   []knowledge.SourceGroup    `json:"groups"`
	Coverage []knowledge.SourceCoverage `json:"coverage"`
	Count    int                        `json:"count"`
	Ranking  string                     `json:"ranking"`
	// RankingNote is present when Ranking is lexical: why, and that each result
	// matches at least one word of the intent (#2838).
	RankingNote string `json:"ranking_note,omitempty"`
	// UnknownSources echoes any requested `sources` names that match no known
	// source, so a typo (e.g. "documnets") is reported instead of silently
	// returning nothing.
	UnknownSources []string `json:"unknown_sources,omitempty"`
	// WithheldNotice explains the coverage block's withheld counts in one line:
	// how many results the caller's persona hid, from which sources, and how to
	// get access (#1108). Present only when something was withheld. Without it an
	// agent reads a shortened result set as "this does not exist" and goes off to
	// re-derive what it was not permitted to see.
	WithheldNotice string `json:"withheld_notice,omitempty"`
	// FailedSources did not answer: their results are missing, so a thin or
	// empty answer beside any of them does not mean nothing exists (#3699).
	FailedSources []string `json:"failed_sources,omitempty"`
}

// searchSchema is the JSON Schema for the search tool input.
var searchSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "intent": {
      "type": "string",
      "description": "Your query: a natural-language description of what you are looking for, across every source you can access: projects, sites, applications and collections by name, the technical catalog, the governance vocabulary (glossary terms, tags, domains), context documents, canonical knowledge pages (business/domain ontology), your memory, captured insights, your feedback, saved assets, uploaded reference material (resources), prompts, managed scripts, the queries and API calls you have already run (calls), the sessions you ran them in (sessions), API endpoints, connections, and the platform's own tools (tools: the tool for an action you name). Ranked by how each matches and grouped by source. Provide intent, entity_urns, or both."
    },
    "context": {
      "type": "string",
      "description": "Optional surrounding context (the task, table, or question at hand) folded into the intent to sharpen relevance."
    },
    "entity_urns": {
      "type": "array",
      "items": { "type": "string" },
      "description": "Exact entity-keyed lookup: return everything linked to these catalog references (mcp:dataset:(kind,connection,path): the catalog entity, insights about it, and your memory linked to it), expanded along lineage. Use when you have specific datasets in hand rather than a natural-language question."
    },
    "status": {
      "type": "string",
      "description": "Optional filter by insight review status (pending, approved, rejected, applied, superseded)."
    },
    "sources": {
      "type": "array",
      "items": { "type": "string" },
      "description": "Optional: narrow the search to specific sources (e.g. [\"catalog\"], [\"memory\",\"endpoints\"]). Omit to search every source you can access. This only narrows results; it never opts you into a source your access would otherwise exclude. Known sources: projects, sites, applications, collections, catalog, governance, knowledge_pages, memory, insights, feedback, assets, resources, prompts, scripts, calls, sessions, endpoints, connections, tools, attributes, work (the epics and work items of the projects you are on the team of; answered only when named here). An unrecognized name is reported back in unknown_sources rather than silently ignored. To BROWSE (enumerate) a source instead of searching it, pass exactly one source here with no intent and no entity_urns (browsable sources: knowledge_pages)."
    },
    "attributes": {
      "type": ["object", "string"],
      "description": "Optional: only the items whose attributes match, alone or beside an intent. {\"client-project.billing-code\": \"ACME-2041\"}, or a test: {\"op\": \"is|contains|before|after|between|set|not_set\", \"value\": ..., \"from\": ..., \"to\": ...}. Each result says which attribute matched and, for work found through a project, which project. manage_project command=attributes lists them."
    },
    "limit": {
      "type": "integer",
      "description": "Search mode: total results to display across all sources (display budget, default 10, max 50). It is also what bounds one source: each source ranks up to limit candidates, or 25 when limit is smaller, so a search narrowed to a single source returns up to limit from it. A source with more matching records than that carries matched_capped: true in its coverage entry, meaning its matched count is a floor, not a total. Browse mode: page size (default 50, max 100)."
    },
    "offset": {
      "type": "integer",
      "description": "Browse (enumeration) mode only: the 0-based start of the page. Use with exactly one sources entry and no intent/entity_urns to page the complete set of that source (the response carries a total so you know how many pages remain). Ignored in search mode."
    },
    "archived": {
      "type": "boolean",
      "description": "With sources [\"work\"]: also answer archived work items, each with archived: true. They are left out otherwise. No other source reads this."
    }
  }
}`)

// fetchInput is the deserialized fetch input: a single reference string, the
// canonical citation search emits on every result (mcp:knowledge_page:<id>,
// mcp:dataset:(kind,connection,path), mcp:glossary_term:<id>, mcp:asset:<id>,
// mcp:prompt:<id>, or mcp:connection:(kind,name)).
type fetchInput struct {
	Reference string `json:"reference"`
	// Sheet and Row read one sheet of an Excel workbook from one row
	// (#2952): how a sheet too large for one fetch is read in pages.
	Sheet string `json:"sheet,omitempty"`
	Row   int    `json:"row,omitempty"`
	// Include reads only these parts of a dataset record (#3111).
	Include []string `json:"include,omitempty"`
}

// fetchOutput is the fetch response. Found reports whether the reference resolved;
// when false, Document is nil and Message explains why (stale, unknown form, or out
// of the caller's scope), so a dangling citation is a normal, structured answer
// rather than a tool error. When true, Document carries the full content.
type fetchOutput struct {
	Found     bool                `json:"found"`
	Reference string              `json:"reference"`
	Document  *knowledge.Document `json:"document,omitempty"`
	Message   string              `json:"message,omitempty"`
}

// fetchSchema is the JSON Schema for the fetch tool input.
var fetchSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["reference"],
  "properties": {
    "include": {
      "type": "array",
      "items": {"type": "string"},
      "description": "For a dataset reference: return only these parts of its record, beside its reference, name and type: description, columns, columns:<name> (one column, repeatable), incidents, tags, glossary, owners, lineage. Without it the whole record comes back. Lineage is walked three hops each way and lists at most 200 edges each way, with upstream_total and downstream_total. Any other value is refused naming these."
    },
    "sheet": {
      "type": "string",
      "description": "For an Excel workbook resource (.xlsx, .xlsm): read only this sheet, by its name as the workbook's sheet list shows it. A workbook fetched without sheet lists every sheet with its row and column counts and shows each sheet's first rows; a sheet cut short says the row to continue from. A name the workbook does not have is refused, listing the sheets it has."
    },
    "row": {
      "type": "integer",
      "minimum": 1,
      "description": "With sheet: the row number to start reading from (1 is the first row). Use the row a cut-short sheet names to read the next page."
    },
    "reference": {
      "type": "string",
      "description": "A reference to read in full: an mcp:<type>:<key> string, or a managed resource's mcp:// address. fetch dereferences any well-formed reference of these forms: knowledge pages (mcp:knowledge_page:<id>, or the page's slug in place of the id), saved assets (mcp:asset:<id>), uploaded reference material (mcp:resource:<id>, or the file's mcp:// address), prompts (mcp:prompt:<id>), managed scripts (mcp:script:<id>), recorded calls (mcp:call:<id>), your own sessions (mcp:session:<id>), connections (mcp:connection:(kind,name)), projects (mcp:project:<id>), sites (mcp:site:<name>), applications (mcp:application:<name>), collections (mcp:collection:<id>, with the assets in it that you can open as references), captured insights (mcp:insight:<id>), your personal memory (mcp:memory:<id>), and the catalog's datasets and columns (mcp:dataset:(kind,connection,path), mcp:column:(kind,connection,path,column)), schema documents (mcp:schema_document:(kind,connection,filename)), glossary terms and nodes, domains and data products (mcp:glossary_term:<id>, mcp:glossary_node:<id>, mcp:domain:<id>, mcp:data_product:<id>, each also by slug in place of the id) and tags (mcp:tag:<name>). A dataset comes back as its full catalog record: its columns and their curation, its curated queries and context documents, its lineage within three hops either way, the schema document it was read from, and whether and where it is queryable. A dataset reference whose path stops above a dataset (mcp:dataset:(trino,<connection>,<catalog>) or (...,<catalog>.<schema>)) lists what is under it, and a connection lists the top of its catalog, which is how a connection's catalog is browsed. A glossary node comes back with the terms and nodes under it, which is how the glossary is browsed; a glossary term, tag or domain with its definition and the datasets and columns that carry it. The usual source is a search result's \"reference\" field (pass it verbatim), but a reference you already hold from another tool works too (for example a lineage edge's source or target). A resource comes back with its contents: text inline, a PDF and an Office document (docx, xlsx, pptx, odt, ods, odp) as their readable text, an image as the picture itself. An archive (zip, tar, tar.gz) comes back as its record and its members: the first 200 names and sizes, and how many there are in all. Any other file, and an archive, comes back without its bytes: the note names manage_resource action=download_link, which gives a link to the file, action=extract, which writes an archive's files out as resources, and the file's URI. A resource above the inline size limit comes back as metadata plus its URI. A recorded call comes back as the statement or request that ran, what it was for, what came of it, and how many later sessions re-ran it; reading one is what makes your own re-run of it count as reuse. A session comes back as the work it was: what its calls were for, the assets and insights it produced as references you can follow, and its timeline in order, each cataloged call carrying its own mcp:call: reference and outcome. A managed script comes back as its contract — what it is, what parameters it takes, whether a run would be admitted, its schedule, and what its last successful run produced — not as its source code; finding one grants nothing, and running it is still run_script. Your memory is scoped to you; so are your insights until one is applied, at which point it is organization knowledge anyone can read. Returns the full content the search snippet was a preview of."
    }
  }
}`)

// searchResultSchema is the declared OutputSchema for the search tool. The
// search tool serves both relevance mode (searchOutput) and browse mode
// (browseOutput), so the two response shapes are merged into one open schema; see
// mergedSearchOutputSchema. fetchResultSchema is the fetch tool's schema.
var (
	searchResultSchema = middleware.OpenToolOutputSchema(mergedSearchOutputSchema())
	fetchResultSchema  = middleware.MustOutputSchema[fetchOutput]()
)

// structuredResult renders v as a search tool result: v is placed in
// StructuredContent (so the declared OutputSchema describes what the tool
// actually emits, and structured-output clients receive the body) and, as
// indented JSON, in a TextContent block for content-only clients. A marshal
// failure falls back to an in-band error result, matching how the handlers
// report failures.
func structuredResult(v any) (*mcp.CallToolResult, any, error) {
	b, err := wirejson.MarshalIndent(v, "", "  ")
	if err != nil {
		return toolkit.ErrorResult("internal error marshaling response: " + err.Error()), nil, nil
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: v,
	}, nil, nil
}

// withResourceLinks appends one mcp.ResourceLink content block per hit that
// carries a client-attachable file (today: managed resources), so a client with
// native resource support can attach the file itself rather than only the JSON
// pointer. Duplicate URIs are emitted once. A nil result or an error result is returned untouched.
func withResourceLinks(res *mcp.CallToolResult, groups []knowledge.SourceGroup) *mcp.CallToolResult {
	if res == nil || res.IsError {
		return res
	}
	seen := make(map[string]bool)
	for _, g := range groups {
		for i := range g.Hits {
			link := g.Hits[i].Link
			if link == nil || link.URI == "" || seen[link.URI] {
				continue
			}
			seen[link.URI] = true
			res.Content = append(res.Content, &mcp.ResourceLink{
				URI:         link.URI,
				Name:        link.Name,
				Description: link.Description,
				MIMEType:    link.MIMEType,
			})
		}
	}
	return res
}

// mergedSearchOutputSchema derives a single object schema whose properties are
// the union of searchOutput (relevance mode) and browseOutput (browse mode),
// since both are returned by the one search tool depending on the arguments. It
// panics on a reflection failure, a programming error covered by tests.
func mergedSearchOutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[searchOutput](nil)
	if err != nil {
		panic("search: derive searchOutput schema: " + err.Error())
	}
	b, err := jsonschema.For[browseOutput](nil)
	if err != nil {
		panic("search: derive browseOutput schema: " + err.Error())
	}
	for _, name := range b.PropertyOrder {
		if _, ok := s.Properties[name]; ok {
			continue
		}
		s.Properties[name] = b.Properties[name]
		s.PropertyOrder = append(s.PropertyOrder, name)
	}
	return s
}

// Toolkit registers the search tool over a knowledge.Router.
type Toolkit struct {
	name             string
	router           *knowledge.Router
	personasForRoles func(roles []string) []string
}

// New builds the search toolkit over a router.
func New(name string, router *knowledge.Router) *Toolkit {
	return &Toolkit{name: name, router: router}
}

// SetPersonasForRoles binds the resolver that maps a caller's roles to every
// persona they BELONG TO. Sources whose visibility rule is persona membership
// (managed resources) scope on that set rather than on the single resolved
// persona, which falls back to the configured default persona for a caller whose
// roles match none — a fallback that would hand an unmatched caller the default
// persona's material. Optional: with no resolver bound, the caller carries only
// the resolved persona, matching what the resources middleware does when it has
// no resolver either. Call once at wiring time.
func (t *Toolkit) SetPersonasForRoles(fn func(roles []string) []string) {
	t.personasForRoles = fn
}

// Kind returns the toolkit kind.
func (*Toolkit) Kind() string { return "search" }

// Name returns the toolkit instance name.
func (t *Toolkit) Name() string { return t.name }

// Connection returns the connection name for audit logging (none).
func (*Toolkit) Connection() string { return "" }

// RegisterTools registers the search tool with the MCP server.
func (t *Toolkit) RegisterTools(s *mcp.Server) {
	toolkit.AddTool(s, &mcp.Tool{
		Name:  toolName,
		Title: "Search",
		Description: "The one way to discover. Call this FIRST, before any other tool, to find what is " +
			"already known and to learn where the answer to a question lives. One query fans across every " +
			"source you can access (projects, sites, applications and collections by name, the technical catalog, the governance vocabulary, context documents, canonical " +
			"knowledge pages, your memory, " +
			"captured insights, your feedback, saved assets, uploaded reference material, prompts, API endpoints, " +
			"connections, and the platform's own tools) and returns results grouped by source with a coverage " +
			"summary, so you see the full shape of the answer space instead of tunneling into the first tool " +
			"that comes to mind. What is named for the query comes first, then what mentions it, then what is close in " +
			"meaning: match says which a result is (name, name_part, text, meaning), and rank is its place among all results. For example 'how do we calculate churn' or 'customer retention'. When the intent is " +
			"an action ('publish a static site', 'share an asset', 'register a table'), the tools source names the " +
			"tool that does it, with an example call. A question " +
			"about what a business term MEANS answers itself here: the governance source returns the glossary " +
			"term, tag, or domain with its definition in the hit, not just the datasets that carry it. Results are " +
			"navigational pointers (title, reference, source); read one in full with fetch (pass its reference) " +
			"or drill in with a scoped tool (trino_query, api_invoke_endpoint). Pass entity_urns to pull what " +
			"you know about specific datasets. Personal results are scoped to you, except that an insight " +
			"someone had applied is knowledge the organization holds and reaches everyone (its captured_by " +
			"names who recorded it). Each source ranks up to `limit` candidates (25 when `limit` is smaller), " +
			"so a coverage entry's `matched` counts within that bound and is not a corpus count: an entry " +
			"carrying matched_capped: true has more behind it, and its `matched` reads as \"at least this " +
			"many\". A source named in failed_sources did not answer, so its results are missing: search again before " +
			"concluding that something does not exist. Raise `limit` to rank further into one source. To enumerate a whole source " +
			"instead of relevance-ranking it (to audit or migrate it), call with exactly one `sources` entry, " +
			"no intent, and an `offset`: this browses the complete set with a true total count (browsable: " +
			"knowledge_pages). Freshness: catalog results are ranked by the platform's index of dataset text, " +
			"which is refreshed in the background and can briefly lag a recent catalog write, so a result may " +
			"still show pre-edit text right after you change it. To confirm a specific entity's current state " +
			"after a write, read it directly (fetch its mcp:dataset:... reference, or the resulting_state in " +
			"the apply_knowledge apply response), not search.",
		InputSchema:  searchSchema,
		OutputSchema: searchResultSchema,
		Annotations:  toolkit.ReadOnlyAnnotations(),
	}, t.handleSearch)

	toolkit.AddTool(s, &mcp.Tool{
		Name:  fetchToolName,
		Title: "Fetch",
		Description: "Read a reference in full. search returns navigational pointers with truncated " +
			"snippets; fetch dereferences one pointer's reference back to its complete content (a knowledge " +
			"page's body, a dataset's full catalog record (its columns and curation, curated queries, context " +
			"documents, lineage, and whether and where it is queryable), the datasets under a catalog or " +
			"schema, a glossary node's terms, a glossary term's, tag's, or domain's definition plus the " +
			"datasets that carry it, a connection's schema document, an asset's metadata, " +
			"an uploaded resource's contents, a prompt, a connection descriptor, a captured insight, " +
			"or one of your personal memory records). A reference is an mcp:<type>:<key> string, or a managed resource's mcp:// address. " +
			"The usual source is a search result's \"reference\" field (pass it verbatim), but a well-formed " +
			"reference you already hold from another tool works too (for example a lineage edge's source or " +
			"target). A reference that is stale, unknown, or outside what " +
			"you can access returns found=false rather than an error, so a dangling citation is a clean answer. " +
			"fetch never reads content you could not have found with search: your own personal records, plus " +
			"the insights the organization has applied. A stored file (an uploaded resource, a saved asset) " +
			"carries \"tables\": every query-engine table registered over it, newest first, each with the " +
			"connection, the query_table, its columns and the sample SQL a join needs, and, on any a follow " +
			"could not move, the follow_error saying why that one may no longer be queryable. That is enough " +
			"to write the query without a second call; manage_table action=list reports the same " +
			"registrations under \"table_registrations\" when you need to change one instead. A search " +
			"hit's \"table\" carries no columns: a hit is a pointer, and this is where the record is read.",
		InputSchema:  fetchSchema,
		OutputSchema: fetchResultSchema,
		Annotations:  toolkit.ReadOnlyAnnotations(),
	}, t.handleFetch)
}

// Tools returns the list of tool names provided by this toolkit.
func (*Toolkit) Tools() []string { return []string{toolName, fetchToolName} }

// SetSemanticProvider is a no-op: search reads through the router's providers,
// not the enrichment semantic provider.
func (*Toolkit) SetSemanticProvider(semantic.Provider) {}

// SetQueryProvider is a no-op: search does not execute queries.
func (*Toolkit) SetQueryProvider(query.Provider) {}

// Close releases resources (none).
func (*Toolkit) Close() error { return nil }

// handleSearch runs a search call. It resolves the caller identity from the
// platform context (per-user providers scope on it), folds any context into the
// intent, and returns the router's balanced, grouped, coverage-reported result.
// The query may be text (intent), entity-keyed (entity_urns), or both.
func (t *Toolkit) handleSearch(ctx context.Context, _ *mcp.CallToolRequest, input searchInput) (*mcp.CallToolResult, any, error) {
	searchText := strings.TrimSpace(input.Intent)
	if c := strings.TrimSpace(input.Context); c != "" {
		searchText = strings.TrimSpace(searchText + "\n" + c)
	}
	attributes := knowledge.AttributeFilter{}
	if !wirejson.Blank(input.Attributes) {
		attributes.Filter = input.Attributes
	}
	if searchText == "" && len(input.EntityURNs) == 0 && attributes.Empty() {
		// No relevance query: this is either a browse (enumerate one source) or a
		// malformed call. handleBrowse decides and explains.
		return t.handleBrowse(ctx, input)
	}

	caller := t.callerFromContext(ctx)
	// The router's fan-out is one operation with a span under the call, and
	// the hits it returned are counted (#1898).
	ctx, op := opsobs.Start(ctx, opsobs.OpSearchQuery)
	res, err := t.router.Search(ctx, knowledge.Query{
		Intent:     searchText,
		Asked:      input.Intent,
		EntityURNs: input.EntityURNs,
		Status:     strings.TrimSpace(input.Status),
		Sources:    input.Sources,
		Caller:     caller,
		Limit:      input.Limit,
		Attributes: attributes,
		Archived:   input.Archived,
	})
	op.End(ctx, err)
	if refused, ok := knowledge.AsRefused(err); ok {
		return toolkit.ErrorResult(refused.Msg), nil, nil
	}
	if err != nil {
		return toolkit.ErrorResult("search failed: " + err.Error()), nil, nil
	}

	groups := res.Groups
	if groups == nil {
		groups = []knowledge.SourceGroup{}
	}
	coverage := res.Coverage
	if coverage == nil {
		coverage = []knowledge.SourceCoverage{}
	}
	shown := 0
	for _, g := range groups {
		shown += len(g.Hits)
	}
	opsobs.Metrics().RecordSearchResults(ctx, shown)
	result, structured, err := structuredResult(searchOutput{
		Groups:         groups,
		Coverage:       coverage,
		Count:          shown,
		Ranking:        res.Ranking,
		RankingNote:    res.RankingNote,
		UnknownSources: res.UnknownSources,
		WithheldNotice: knowledge.WithheldNotice(coverage, caller.Persona),
		FailedSources:  res.Failed,
	})
	return withResourceLinks(result, groups), structured, err
}

// handleFetch dereferences a search reference to its full content. It resolves the
// caller identity (the router re-applies the same per-user scope search uses, so a
// reference the caller could not have searched returns not-found, not content), and
// renders three outcomes distinctly: a resolved reference returns the document; a
// stale, unknown, or out-of-scope reference returns a structured found=false (not an
// error), so a dangling citation is a normal answer; a real backend failure returns
// a tool error.
// fetchFailedMessage is the whole of what a caller is told when a provider
// fails to read a reference it owns: the cause is in the server log.
const fetchFailedMessage = "fetch failed: the platform could not read this reference; the cause was logged on the server, so try again or report the reference to an administrator"

func (t *Toolkit) handleFetch(ctx context.Context, _ *mcp.CallToolRequest, input fetchInput) (*mcp.CallToolResult, any, error) {
	ref := strings.TrimSpace(input.Reference)
	if ref == "" {
		return toolkit.ErrorResult("fetch requires a reference"), nil, nil
	}

	if input.Row < 0 || (input.Row > 0 && input.Sheet == "") {
		return toolkit.ErrorResult("row reads a workbook's sheet from that row: give sheet with it, and a row of 1 or more"), nil, nil
	}
	ctx = knowledge.WithSheetView(ctx, strings.TrimSpace(input.Sheet), input.Row)
	ctx, refusal := includeParts(ctx, ref, input.Include)
	if refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	ctx, op := opsobs.Start(ctx, opsobs.OpSearchFetch)
	doc, err := t.router.Fetch(ctx, ref, t.callerFromContext(ctx))
	_, refusedArgs := knowledge.AsRefused(err)
	if errors.Is(err, knowledge.ErrNotFound) || refusedArgs {
		// A stale reference, or arguments the reference cannot be read
		// with, is an answer, not a failure.
		op.End(ctx, nil)
	} else {
		op.End(ctx, err)
	}
	if refused, ok := knowledge.AsRefused(err); ok {
		return toolkit.ErrorResult(refused.Msg), nil, nil
	}
	if err != nil {
		if errors.Is(err, knowledge.ErrNotFound) {
			return structuredResult(fetchOutput{
				Found:     false,
				Reference: ref,
				Message: "no content found for this reference; it may be stale, not a recognized " +
					"reference form, or outside what you can access",
			})
		}
		// A provider's error carries whatever its store said, database
		// error text included. It is logged here and never returned (#2383).
		slog.ErrorContext(ctx, "fetch failed",
			"reference", logsan.SanitizeForLog(ref), "error", logsan.SanitizeForLog(err.Error()))
		return toolkit.ErrorResult(fetchFailedMessage), nil, nil
	}

	if refscheme.IsResourceAddress(ref) {
		// An address is one way to name a file; what cites it is its reference.
		ref = doc.Reference
	}
	result, structured, err := structuredResult(fetchOutput{
		Found:     true,
		Reference: ref,
		Document:  doc,
	})
	return withAttachment(result, doc), structured, err
}

// withAttachment appends the fetched file itself as one MCP content block, for
// a document whose content is not text (#1657).
//
// A picture goes in an image block, which a model looks at; anything else goes
// in an embedded-resource block carrying the bytes, which the client's own
// tools open. Before this, a file the server could not read as text resolved to
// its metadata row, and an agent told a PDF is 400 KB of application/pdf
// reports that it cannot open the file -- which is the whole of #1657.
//
// Why the bytes are unrendered is carried by the document's own `note` field
// rather than by a second text block, so a client reading structured output
// gets it too. A nil result, an error result, or a document with no attachment
// is returned untouched.
func withAttachment(res *mcp.CallToolResult, doc *knowledge.Document) *mcp.CallToolResult {
	if res == nil || res.IsError || doc == nil || doc.Attachment == nil {
		return res
	}
	att := doc.Attachment
	if att.Image {
		res.Content = append(res.Content, &mcp.ImageContent{Data: att.Bytes, MIMEType: att.MIMEType})
		return res
	}
	res.Content = append(res.Content, &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
		URI:      att.URI,
		MIMEType: att.MIMEType,
		Blob:     att.Bytes,
	}})
	return res
}

// handleBrowse enumerates one source in full (#695). It is reached when a call
// carries no intent and no entity_urns: with exactly one browsable source named it
// pages that source (offset/limit) and reports a total; otherwise it explains that
// a call needs either a relevance query (intent/entity_urns) or exactly one source
// to browse. A source that is unknown or not enumerable is reported distinctly so a
// typo reads differently from "that source cannot be listed".
func (t *Toolkit) handleBrowse(ctx context.Context, input searchInput) (*mcp.CallToolResult, any, error) {
	sources := nonBlank(input.Sources)
	if len(sources) != 1 {
		return toolkit.ErrorResult("provide intent or entity_urns to search, or exactly one `sources` entry " +
			"(with no intent/entity_urns) to browse it; browsable sources: " +
			strings.Join(t.router.BrowsableSources(), ", ")), nil, nil
	}
	source := sources[0]

	page, err := t.router.Browse(ctx, source, knowledge.BrowseQuery{
		Caller: t.callerFromContext(ctx),
		Offset: input.Offset,
		Limit:  input.Limit,
	})
	if err != nil {
		switch {
		case errors.Is(err, knowledge.ErrUnknownSource):
			return toolkit.ErrorResult(fmt.Sprintf("unknown source %q; known sources: %s",
				source, strings.Join(knowledge.KnownSources(), ", "))), nil, nil
		case errors.Is(err, knowledge.ErrSourceNotBrowsable):
			return toolkit.ErrorResult(fmt.Sprintf("source %q cannot be enumerated here; browsable sources: %s",
				source, strings.Join(t.router.BrowsableSources(), ", "))), nil, nil
		default:
			return toolkit.ErrorResult("browse failed: " + err.Error()), nil, nil
		}
	}

	items := page.Hits
	if items == nil {
		items = []knowledge.Hit{}
	}
	return structuredResult(browseOutput{
		Source: source,
		Total:  page.Total,
		Offset: page.Offset,
		Limit:  page.Limit,
		Count:  len(items),
		Items:  items,
	})
}

// nonBlank returns the input source names with blank entries removed, so a
// stray empty string in the sources array does not read as a named source.
func nonBlank(sources []string) []string {
	out := make([]string, 0, len(sources))
	for _, s := range sources {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// callerFromContext resolves the requester identity from the platform context.
// A request without a platform context (or without identity) yields an
// anonymous caller, for which the router skips every per-user provider.
//
// Personas is the caller's persona MEMBERSHIP (resolved from roles), distinct
// from the single resolved Persona the request acts as; providers whose
// visibility rule is membership scope on it. See Toolkit.SetPersonasForRoles.
func (t *Toolkit) callerFromContext(ctx context.Context) knowledge.Caller {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return knowledge.Caller{}
	}
	caller := knowledge.Caller{
		UserID: pc.UserID, Email: pc.UserEmail, Persona: pc.PersonaName,
		OnBehalfOf: pc.OnBehalfOfEmail, OnBehalfOfSub: pc.OnBehalfOfSub, SessionID: pc.SessionID,
		ProducerID: scriptProducerID(ctx),
		Roles:      pc.Roles, IsAdmin: pc.IsAdmin,
	}
	if t.personasForRoles != nil {
		caller.Personas = t.personasForRoles(pc.Roles)
	}
	return caller
}

// Verify interface compliance with registry.Toolkit.
var _ interface {
	Kind() string
	Name() string
	Connection() string
	RegisterTools(s *mcp.Server)
	Tools() []string
	SetSemanticProvider(provider semantic.Provider)
	SetQueryProvider(provider query.Provider)
	Close() error
} = (*Toolkit)(nil)

// scriptProducerID is the id of the managed script this call is a run of, read
// off the producer its own writes are recorded under, or "" for every other
// caller. It is what scopes a run's asset discovery to what that script
// produced, since the principal it authenticates as is shared by every
// same-named script on the platform (#1579).
func scriptProducerID(ctx context.Context) string {
	p, ok := producedby.From(ctx)
	if !ok || p.Kind != producedby.KindScript {
		return ""
	}
	return p.ID
}
