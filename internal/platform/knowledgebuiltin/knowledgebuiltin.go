// Package knowledgebuiltin ships the platform's own knowledge pages: the
// rationale behind the advanced features that is not readable from tool
// schemas (the managed-script dialect and its gotchas, export identity, the
// semi-dynamic dashboard pattern, provenance and the capture loop), embedded
// in the binary and reconciled into the knowledge-page store at startup
// (#1390), so a release that changes them updates every deployment on its next
// start.
//
// Once reconciled they are ordinary rows: the indexjobs consumer embeds them
// in chunks like any other page, search ranks them in the knowledge_pages
// source, fetch dereferences them, and the portal renders them. The builtin
// marker makes them read-only where people edit; an operator hides one by
// deleting it, and the reconcile respects that instead of resurrecting it (see
// knowledgepage.BuiltinReconciler for the exact per-slug rules).
//
// It is an internal/platform seam, following utilconn: composition the
// platform facade wires with one call, never a Platform field or method (the
// god-object budget is frozen, #854).
package knowledgebuiltin

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/maps"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexamples"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlayer"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

//go:embed pages/*.md
var pagesFS embed.FS

// dialectPlaceholder marks where a page body receives scriptlayer's dialect
// contract — the same constant `manage_script help` returns — so the page and
// the help text cannot drift apart. The content-types page takes its tables
// the same way; see contenttypes.go.
const dialectPlaceholder = "{{DIALECT_CONTRACT}}"

// referencePlaceholder marks where the reference script page receives the
// built-in example it shows, so the page shows the script the gates hold to
// the rules rather than a copy of it.
const referencePlaceholder = "{{REFERENCE_SCRIPT}}"

// referenceScript is the reference example's source, without its final
// newline, for the fenced block the placeholder sits in.
func referenceScript() string {
	ex, _ := scriptexamples.Lookup(scriptexamples.ReferenceName)
	return strings.TrimRight(ex.Source, newline)
}

// indexPlaceholder marks where the index page receives its list of every
// other shipped page, generated from pageMetas so it cannot leave one out.
const indexPlaceholder = "{{PAGE_INDEX}}"

// newline separates a page body's lines.
const newline = "\n"

// indexSlug is the slug of the page that lists every other built-in page.
const indexSlug = "platform-index"

// The slugs of the shipped pages, which pageMetas names them by and which
// the pages' related lists cite.
const (
	slugWriting       = "platform-writing-managed-scripts"
	slugDialect       = "platform-managed-script-dialect"
	slugReference     = "platform-reference-script"
	slugOutputs       = "platform-script-outputs-and-export-identity"
	slugDashboards    = "platform-semi-dynamic-dashboards"
	slugAssetRefs     = "platform-asset-references-and-the-refresh-loop"
	slugProvenance    = "platform-provenance-and-the-capture-loop"
	slugFitScreen     = "platform-documents-that-fit-any-screen"
	slugWhyAssets     = "platform-why-assets-live-in-the-platform"
	slugPresentations = "platform-presentations"
	slugMaps          = "platform-maps"
	slugVisuals       = "platform-visual-libraries"
	slugContentTypes  = knowledgepage.BuiltinSlugContentTypes
	slugAppDB         = "platform-application-databases"
	slugApps          = "platform-applications"
	slugSites         = "platform-pages-and-sites"
	slugWebsite       = "platform-building-a-website"
	slugCMS           = "platform-building-a-cms"
	slugFastSites     = "platform-fast-sites"
	slugFromSource    = "platform-sites-from-source"
	slugLaunch        = "platform-site-launch-checklist"
	slugPublicApps    = "platform-public-applications"
	slugAppEnvs       = "platform-application-environments"
	slugAppSecrets    = "platform-application-secrets"
	slugAppEmail      = "platform-application-email"
	slugProjects      = "platform-projects-and-attributes"
	slugChat          = "platform-chat"
	slugConnections   = "platform-adding-a-connection"
	// The PostgreSQL design pages (#2448).
	slugPGWrites    = "platform-postgres-write-patterns"
	slugPGIntegrity = "platform-postgres-integrity"
	slugPGDocuments = "platform-postgres-documents"
	slugPGSearch    = "platform-postgres-search"
	slugPGTime      = "platform-postgres-time"
	slugPGFunctions = "platform-postgres-functions-triggers"
	slugPGSecurity  = "platform-postgres-security"
	slugPGQueues    = "platform-postgres-queues-locks-events"
	slugPGBulk      = "platform-postgres-partitioning-caching-bulk"
	slugPGQueries   = "platform-postgres-queries-and-values"
	slugPGProvides  = "platform-postgres-platform-provides"
	slugPGCaveats   = "platform-postgres-what-does-not-work"
)

// Tags several pages share.
const (
	tagApplications = "applications"
	tagEndpoints    = "endpoints"
	tagPages        = "pages"
	tagSites        = "sites"
)

// pageMeta is the shipped metadata of one page. The title is the body file's
// leading H1 (one source for it); slug, summary, and tags live here so they
// are compile-checked against the file list. related names the pages a reader
// of this one goes to next; each is cited at the foot of the page, beside the
// index, so the built-in pages form a graph rather than eleven islands
// (#2200).
type pageMeta struct {
	file    string
	slug    string
	summary string
	tags    []string
	related []string
}

// pageMetas is the shipped set. A slug is the page's reconcile key across
// releases: renaming one abandons the operator state (hide) held under the old
// slug and prunes the old page, so treat slugs as stable identifiers.
var pageMetas = []pageMeta{
	{
		file:    "index.md",
		slug:    indexSlug,
		summary: "Every page the platform ships about itself, each with a one-line summary: scripts, outputs, dashboards, references, provenance, layout, presentations, maps and content types.",
		tags:    []string{"platform", "reference", "index"},
	},
	{
		file:    "writing-managed-scripts.md",
		slug:    slugWriting,
		summary: "How to build an automation, which the platform builds as a managed script: the Starlark dialect's deliberate absences, the tools a script can call and the persona that decides them, DECIMAL columns arriving as strings, the validate/dry-run loop, and what a save makes runnable.",
		tags:    []string{"scripts", "automation", "starlark", "authoring"},
		related: []string{slugDialect, slugReference, slugOutputs, slugDashboards, slugAppDB},
	},
	{
		file:    "managed-script-dialect.md",
		slug:    slugDialect,
		summary: "The managed-script dialect contract, the text manage_script help returns: every module, member and argument a script has, and every rule a save holds it to.",
		tags:    []string{"scripts", "automation", "starlark", "reference"},
		related: []string{slugWriting, slugReference, slugAppDB},
	},
	{
		file:    "application-databases.md",
		slug:    slugAppDB,
		summary: "Reading and writing an application's own PostgreSQL database from a script: bound statements, platform.transaction and its retry contract, platform.batch in one round trip, the schema manage_schema builds and the drift it reports, platform.maintain, and letting someone query an application's tables for a report through a read-only database user and a trino connection.",
		tags:    []string{"scripts", "application database", "postgres", "transactions"},
		related: []string{slugWriting, slugDialect, slugReference, slugPGWrites, slugPGCaveats, slugApps},
	},
	{
		file:    "applications.md",
		slug:    slugApps,
		summary: "Building an application on the platform end to end, a shop as the worked example: the schema first through migrations, a checkout in one transaction, identity and row-level security, endpoints and forms as the front, outbox events for side effects, scheduled maintenance, and a release with manage_application that pins it all, with rollback, export and import.",
		tags:    []string{tagApplications, "application database", tagEndpoints, "forms", "releases"},
		related: []string{slugAppDB, slugAppEnvs, slugPGWrites, slugPGSecurity, slugPGProvides, slugWriting, slugPublicApps},
	},
	{
		file:    "application-email.md",
		slug:    slugAppEmail,
		summary: "How an application or a site sends an email to a customer: an order confirmation email, a newsletter, or an email to the person who filled in a form, through an api connection to the application's own email service, and never notify, which tells the team and a site's owner (#3576). Which one sends what, the connection, a script that confirms a form submission in fixed words behind a bot check and a rate limit, and what the audit log keeps.",
		tags:    []string{tagApplications, "email", "notify", "newsletter", "forms"},
		related: []string{slugApps, slugPublicApps, slugConnections, slugPGProvides},
	},
	{
		file:    "application-environments.md",
		slug:    slugAppEnvs,
		summary: "Running one application in dev and prod, each with its own data (#2709): an environment's release, variables, schema and the site environments that call it; connections and keys from platform.env per environment and shared defaults; unqualified SQL and migrations that name no role; sites calling the environment of their name; what promote and rollback move; bringing an older application over with prepare; and every refusal with its fix.",
		tags:    []string{tagApplications, "environments", "application database", tagSites, "releases"},
		related: []string{slugApps, slugAppDB, slugSites, slugWriting, slugAppSecrets},
	},
	{
		file:    "application-secrets.md",
		slug:    slugAppSecrets,
		summary: "Keys and tokens an application's people enter, stored by its script with platform.secret_put (#3116): the app/<application>/<name> name a {{secret:...}} placeholder writes, the connections the application declares they may be sent through, a secret kept for one person or the application's own, secret_exists and secret_delete, the Secrets panel, what never holds the value, and every refusal with its fix.",
		tags:    []string{tagApplications, "secrets", tagEndpoints, "forms"},
		related: []string{slugApps, slugAppEnvs, slugWriting, slugConnections},
	},
	{
		file:    "adding-a-connection.md",
		slug:    slugConnections,
		summary: "For administrators, how to add a connection of each kind (trino, s3, mcp, api, graphql, postgres) (#3248): GET /api/v1/admin/connection-kinds/{kind} for the keys its config takes, the PUT that saves it and names every missing key at once, a key the kind does not read reported as a warning, credentials in stored secrets, the one-time sign-in for an OAuth authorization_code connection, signing in with a username and password in a login form or JSON body (the platform encodes the password), an email service for an application, the test route, and limiting it to personas.",
		tags:    []string{"connections", "administration", "secrets", "oauth"},
		related: []string{slugAppSecrets, slugApps, slugAppEmail},
	},
	{
		file:    "public-applications.md",
		slug:    slugPublicApps,
		summary: "An online store, shop or other public application start to finish, for visitors with no platform account, who browse and sell or buy products online: product pages rendered as files from a content folder, one JSON endpoint for the cart and the checkout, hosted payment fields and a signed processor callback, a cart in an application cookie, sign-in by a single-use emailed link, mail from an outbox through an api connection with a scheduled re-send, per-address limits and a bot check, product images as a site, and the shop's own hostname.",
		tags:    []string{tagApplications, tagEndpoints, tagPages, tagSites, "public"},
		related: []string{slugWebsite, slugFastSites, slugApps, slugSites, slugAppDB},
	},
	{
		file:    "building-a-website.md",
		slug:    slugWebsite,
		summary: "Build or make a website, web page, blog, news section, landing page, event site or online tool: start here. Two rules (what can be a file is never an endpoint; content never releases), the five kinds of site from one static page to a blog staff post to, a CMS and an application, the smallest working example of each, when to move to the next, and what to build for what people ask for.",
		tags:    []string{tagSites, tagPages, "website", "blog", "content"},
		related: []string{slugCMS, slugFastSites, slugLaunch, slugSites, slugPublicApps, slugFromSource},
	},
	{
		file:    "building-a-cms.md",
		slug:    slugCMS,
		summary: "Build a CMS, or replace WordPress, Drupal or another content management system: a complete editor for staff with drafts, preview, scheduling, history and photos, whose Publish button writes a file the site renders with no release; its folders, templates, tables, script, tests and editor page, what replaces each WordPress feature, and how to move a WordPress site over.",
		tags:    []string{tagSites, "cms", "wordpress", "content", tagApplications},
		related: []string{slugWebsite, slugFastSites, slugLaunch, slugApps, slugFromSource},
	},
	{
		file:    "fast-sites.md",
		slug:    slugFastSites,
		summary: "Make a site load fast, or speed up a slow website: a page complete as served, responsive images made in every size once with an image service (picture, srcset, sizes, AVIF and WebP), fonts, scripts and bundle size, data files, browser and CDN caching, and how to check how fast a site loads.",
		tags:    []string{tagSites, "performance", "images", "caching"},
		related: []string{slugWebsite, slugCMS, slugLaunch, slugSites},
	},
	{
		file:    "pages-and-sites.md",
		slug:    slugSites,
		summary: "The reference for what the platform serves on hostnames of its own: response_mode page with its content policy and nonce, an application's own origin and how a viewer signs in to it, environments, releases, promote and rollback, content folders, layouts, source builds, hostnames, TLS and crawl.",
		tags:    []string{tagPages, tagSites, tagApplications, tagEndpoints, "hosting"},
		related: []string{slugWebsite, slugCMS, slugApps, slugWriting, slugFromSource, slugPublicApps},
	},
	{
		file:    "site-launch-checklist.md",
		slug:    slugLaunch,
		summary: "Before a site goes public, the launch checklist: favicon, touch icon, web manifest and theme color; titles, descriptions, Open Graph and card tags, canonical, sitemap.xml, robots.txt and structured data (JSON-LD); accessibility (WCAG 2.2 AA, keyboard, contrast, labels, headings) checked with a capture; cookie consent and a privacy page; forms tested; one canonical host, a 404 page and headers. What to do unasked and what the person supplies.",
		tags:    []string{tagSites, "launch", "seo", "accessibility", "privacy"},
		related: []string{slugWebsite, slugFastSites, slugCMS, slugSites},
	},
	{
		file:    "sites-from-source.md",
		slug:    slugFromSource,
		summary: "Bringing an existing site in from its source rather than crawling it: list its content types, listings and dynamic features, extract the layout and records, load the source tree from an archive or a bucket prefix, load media into a mounted folder, write the redirect map, and prove every URL before cutover.",
		tags:    []string{tagSites, "migration", "media", "hosting"},
		related: []string{slugWebsite, slugCMS, slugSites, slugApps},
	},
	{
		file:    "reference-script.md",
		slug:    slugReference,
		summary: "A whole automation written as a saved one is: helpers with docstrings, the work in main(), a pinned date window, a watermark in state, bound SQL, a failure that says why, an export and a result, and the tests it is saved with, with how each test is recorded and written.",
		tags:    []string{"scripts", "automation", "tests", "authoring", "example"},
		related: []string{slugWriting, slugDialect, slugOutputs},
	},
	{
		file:    "script-outputs-and-export-identity.md",
		slug:    slugOutputs,
		summary: "Where a script's output lands and what identity it keeps: one (script, output name) pair is one versioned asset, a stable name is a refresh, a dated name is an archive, and the zero-data guard.",
		tags:    []string{"scripts", "exports", "assets"},
		related: []string{slugWriting, slugDashboards, slugAssetRefs, slugProvenance},
	},
	{
		file:    "semi-dynamic-dashboards.md",
		slug:    slugDashboards,
		summary: "Choosing between composing a whole document every run and publishing one document whose data region a scheduled script refreshes: what each costs, and how platform.publish_data splices the id=\"data\" region.",
		tags:    []string{"scripts", "dashboards", "assets"},
		related: []string{slugOutputs, slugAssetRefs, slugFitScreen, slugVisuals},
	},
	{
		file:    "asset-references-and-the-refresh-loop.md",
		slug:    slugAssetRefs,
		summary: "Naming a file from an asset's content instead of carrying it: the two reference forms, the logo and load-the-data patterns an HTML or JSX document uses, refreshing the file without re-saving the document, why a referencing version is not an as-of snapshot, and who can load the file once it is declared.",
		tags:    []string{"assets", "resources", "references", "dashboards"},
		related: []string{slugDashboards, slugContentTypes, slugFitScreen, slugPresentations, slugMaps},
	},
	{
		file:    "provenance-and-the-capture-loop.md",
		slug:    slugProvenance,
		summary: "Naming sources with call references so an asset's provenance is exact, what a capture holds, and the loop that turns session knowledge into reviewed catalog knowledge.",
		tags:    []string{"provenance", "knowledge", "memory"},
		related: []string{slugOutputs, slugAssetRefs, slugWriting},
	},
	{
		file:    "projects-and-attributes.md",
		slug:    slugProjects,
		summary: "Working inside a project and recording facts about work: starting from the page about it, linking what you make, keeping its epics and work items and saying how it stands, the attribute groups an administrator defines, writing each type of value, adding and removing a group, and finding every project and item with one billing code, client or date.",
		tags:    []string{"projects", "attributes", "search", "work"},
		related: []string{slugWhyAssets, slugProvenance, slugApps, slugSites, slugChat},
	},
	{
		file:    "chat.md",
		slug:    slugChat,
		summary: "Reading and writing the chats of the person you work for with manage_chat: naming a chat by its people or its project, asking before you write to somebody, waiting for an answer, working something out with another person's assistant, and who can read a direct chat.",
		tags:    []string{"chat", "messages", "people"},
		related: []string{slugProjects},
	},
	{
		file:    "why-assets-live-in-the-platform.md",
		slug:    slugWhyAssets,
		summary: "Why output is saved to the platform with save_asset even when the agent's own client offers an artifact, canvas or similar feature: one library across agent vendors, shareable under the organization's rules, versioned, refreshable from its sources, with provenance, and what to do when making, changing and handing over a document.",
		tags:    []string{"assets", "authoring", "sharing"},
		related: []string{slugFitScreen, slugAssetRefs, slugDashboards, slugProvenance, slugProjects},
	},
	{
		file:    "documents-that-fit-any-screen.md",
		slug:    slugFitScreen,
		summary: "Writing a stored document that reflows into the reader's screen rather than scrolling sideways: which content type is framed by what, the viewport declaration an HTML asset owes, rows that wrap, grid floors and flex children that shrink, the three things allowed their own scroll box, and the defects to look for before saving, checked at 375 pixels.",
		tags:    []string{"assets", "authoring", "layout"},
		related: []string{slugPresentations, slugMaps, slugAssetRefs, slugContentTypes, slugWhyAssets},
	},
	{
		file:    "presentations.md",
		slug:    slugPresentations,
		summary: "Building a presentation as an HTML asset on the reveal.js runtime the platform serves: the paths a deck names and why they are same-origin, the document skeleton, one slide per section with vertical detail, Markdown slides, brand by reference, what the Present control and the thumbnail do with it, and what the portal frame does not allow.",
		tags:    []string{"assets", "authoring", "presentations", "slides"},
		related: []string{slugFitScreen, slugVisuals, slugAssetRefs, slugContentTypes},
	},
	{
		file:    "maps.md",
		slug:    slugMaps,
		summary: "Building a map as an HTML asset on the map runtime and basemap this deployment serves: which regions are ready and where each archive is, the document skeleton with light and dark styles, drawing points, a route and areas from GeoJSON, fitting the view, the attribution that stays on, what to do where no region covers the data, and state and county maps that need no basemap.",
		tags:    []string{"assets", "authoring", "maps", "geospatial"},
		related: []string{slugFitScreen, slugVisuals, slugContentTypes, slugAssetRefs},
	},
	{
		file:    "visual-libraries.md",
		slug:    slugVisuals,
		summary: "Drawing a chart, flow, mind map, roadmap, network, graph, sketch or animation with a library loaded from a public CDN instead of hand-drawn SVG: Vega-Lite, Mermaid, Markmap, d3-sankey, Frappe Gantt, Cytoscape.js, Graphviz, Rough.js and dotLottie at pinned versions, a skeleton for each that follows light and dark and fits the frame, their use on a slide and in a JSX asset.",
		tags:    []string{"assets", "authoring", "charts", "diagrams", "animation"},
		related: []string{slugPresentations, slugDashboards, slugFitScreen, slugAssetRefs},
	},
	{
		file:    "postgres-write-patterns.md",
		slug:    slugPGWrites,
		summary: "Writing rows so concurrent writers, retries and repeated requests leave the right state: upsert with INSERT ... ON CONFLICT, RETURNING (old and new on 18), MERGE and why it is not the concurrent upsert, data-modifying CTEs, a batch as one array parameter, optimistic concurrency with a version column, idempotency keys.",
		tags:    []string{"postgres", "application database", "upsert", "merge", "writes"},
		related: []string{slugPGIntegrity, slugPGQueues, slugAppDB},
	},
	{
		file:    "postgres-integrity.md",
		slug:    slugPGIntegrity,
		summary: "Rules the database enforces on every write: constraints over triggers, partial unique indexes, UNIQUE NULLS NOT DISTINCT, exclusion constraints with ranges, deferrable constraints, domains, stored generated columns (virtual by default on 18), identity and uuidv7 keys, numeric for money, a counter row for gapless numbers.",
		tags:    []string{"postgres", "application database", "constraints", "exclusion constraint", "integrity"},
		related: []string{slugPGWrites, slugPGFunctions, slugPGTime},
	},
	{
		file:    "postgres-documents.md",
		slug:    slugPGDocuments,
		summary: "When a field belongs in jsonb and when it is a column, GIN operator classes and expression indexes for documents, changing one key, SQL/JSON on 17 (JSON_TABLE, JSON_VALUE, JSON_QUERY, JSON_EXISTS), and validating a document with a CHECK constraint.",
		tags:    []string{"postgres", "application database", "jsonb", "json", "documents"},
		related: []string{slugPGSearch, slugPGQueries},
	},
	{
		file:    "postgres-search.md",
		slug:    slugPGSearch,
		summary: "Searching an application's own rows: full text search with a stored generated tsvector, websearch_to_tsquery, ts_rank and ts_headline; pg_trgm for fragments and misspellings; nondeterministic collations for case-insensitive keys.",
		tags:    []string{"postgres", "application database", "full text search", "search", "pg_trgm"},
		related: []string{slugPGDocuments, slugPGIntegrity},
	},
	{
		file:    "postgres-time.md",
		slug:    slugPGTime,
		summary: "Time in an application database: timestamptz for instants, a local time and IANA zone for recurrence, half-open ranges for periods, date_bin and generate_series for buckets, now() against clock_timestamp(), and why a month is not a number of seconds.",
		tags:    []string{"postgres", "application database", "time", "timestamptz", "ranges"},
		related: []string{slugPGIntegrity, slugPGQueries, slugPGProvides},
	},
	{
		file:    "postgres-functions-triggers.md",
		slug:    slugPGFunctions,
		summary: "Code inside the database: SQL functions with BEGIN ATOMIC and honest volatility labels, SECURITY DEFINER with a pinned search_path and REVOKE FROM PUBLIC, statement triggers with transition tables, constraint triggers for invariants across rows, and when a trigger is the wrong tool.",
		tags:    []string{"postgres", "application database", "functions", "triggers", "procedures"},
		related: []string{slugPGIntegrity, slugPGSecurity, slugPGQueues},
	},
	{
		file:    "postgres-security.md",
		slug:    slugPGSecurity,
		summary: "What the application database refuses beneath the platform's persona check: the login role a persona maps to, table and column grants, row level security with FORCE and policies reading the caller's claims (mcp.user_id), and views created with security_invoker.",
		tags:    []string{"postgres", "application database", "row level security", "security", "grants"},
		related: []string{slugAppDB, slugPGFunctions},
	},
	{
		file:    "postgres-queues-locks-events.md",
		slug:    slugPGQueues,
		summary: "A job queue claimed with SKIP LOCKED and a lease, the reaper, and why dead tuples rather than lock waits limit it; transaction-scoped advisory locks, row lock strengths, SERIALIZABLE with retry, lock and transaction timeouts; LISTEN/NOTIFY as a hint and the outbox that carries events.",
		tags:    []string{"postgres", "application database", "job queue", "locks", "events"},
		related: []string{slugPGProvides, slugPGWrites, slugPGCaveats},
	},
	{
		file:    "postgres-partitioning-caching-bulk.md",
		slug:    slugPGBulk,
		summary: "Range partitions created ahead and dropped for retention, unique keys that include the partition key, materialized views refreshed concurrently, unlogged tables and what they are not, and bulk data through copy_in, copy_out and a staging table for rows that may break constraints.",
		tags:    []string{"postgres", "application database", "partitioning", "materialized views", "copy"},
		related: []string{slugPGWrites, slugAppDB},
	},
	{
		file:    "postgres-queries-and-values.md",
		slug:    slugPGQueries,
		summary: "The query shapes reads are built from (keyset pagination, window functions, DISTINCT ON, LATERAL, FILTER, GROUPING SETS, recursive CTEs with SEARCH and CYCLE) and how each PostgreSQL type reaches a script and binds back from one.",
		tags:    []string{"postgres", "application database", "queries", "pagination", "types"},
		related: []string{slugPGTime, slugPGDocuments, slugAppDB},
	},
	{
		file:    "postgres-platform-provides.md",
		slug:    slugPGProvides,
		summary: "What the platform already runs so an application does not rebuild it in its database: script schedules for cron, scripts per event for a job queue, the outbox webhook source for row events and LISTEN/NOTIFY, managed resources for files, endpoints for an HTTP API, notify for mail.",
		tags:    []string{"postgres", "application database", "job queue", "scheduling", "events"},
		related: []string{slugPGQueues, slugWriting, slugAppDB},
	},
	{
		file:    "postgres-what-does-not-work.md",
		slug:    slugPGCaveats,
		summary: "What does not work through the platform's pooled connections (a procedure that commits, session SET, temporary tables, LISTEN, session advisory locks, WITH HOLD cursors, SQL PREPARE) and common claims about PostgreSQL, corrected.",
		tags:    []string{"postgres", "application database", "limitations", "pooling"},
		related: []string{slugPGQueues, slugPGProvides, slugAppDB},
	},
	{
		file:    "content-types-for-stored-files.md",
		slug:    slugContentTypes,
		summary: "The media type every stored file carries and why a write declares it: the families detection cannot name from bytes, the types to declare for text and for binary content, and what a replacement keeps.",
		tags:    []string{"resources", "assets", "content-types"},
		related: []string{slugAssetRefs, slugFitScreen},
	},
}

// PagesWith returns the shipped set, bodies loaded from the embedded files with
// the dialect contract substituted and the maps page naming the basemap
// regions state holds, or saying they could not be read when state is nil.
// It fails only on a malformed build (a missing file or
// H1), which the tests catch before a release does.
func PagesWith(state *maps.State) ([]knowledgepage.BuiltinPage, error) {
	pages := make([]knowledgepage.BuiltinPage, 0, len(pageMetas))
	for _, m := range pageMetas {
		raw, err := pagesFS.ReadFile("pages/" + m.file)
		if err != nil {
			return nil, fmt.Errorf("knowledgebuiltin: reading %s: %w", m.file, err)
		}
		title, body, err := splitTitle(string(raw))
		if err != nil {
			return nil, fmt.Errorf("knowledgebuiltin: %s: %w", m.file, err)
		}
		body = strings.ReplaceAll(body, dialectPlaceholder, scriptlayer.DialectContract)
		body = strings.ReplaceAll(body, referencePlaceholder, referenceScript())
		body = strings.ReplaceAll(body, textTypesPlaceholder, contentTypeTable(true))
		body = strings.ReplaceAll(body, binaryTypesPlaceholder, contentTypeTable(false))
		body = strings.ReplaceAll(body, mapRegionsPlaceholder, mapRegionsSection(state))
		body = strings.ReplaceAll(body, indexPlaceholder, pageIndex())
		body += relatedSection(m)
		pages = append(pages, knowledgepage.BuiltinPage{
			Slug: m.slug, Title: title, Summary: m.summary, Body: body, Tags: m.tags,
		})
	}
	return pages, nil
}

// pageIndex is the index page's list: every other shipped page cited by its
// reference, with its summary.
func pageIndex() string {
	lines := make([]string, 0, len(pageMetas))
	for _, m := range pageMetas {
		if m.slug == indexSlug {
			continue
		}
		lines = append(lines, "- "+knowledgepage.BuiltinReference(m.slug)+": "+m.summary)
	}
	return strings.Join(lines, newline)
}

// relatedSection is the foot of a page: the pages its meta names as related,
// then the index, each cited outside a code span so the body scan stores it
// as a reference and the portal renders it as a link. The index itself has
// none; its body already cites every page.
func relatedSection(m pageMeta) string {
	if m.slug == indexSlug {
		return ""
	}
	lines := make([]string, 0, len(m.related))
	for _, slug := range m.related {
		lines = append(lines, "- "+knowledgepage.BuiltinReference(slug))
	}
	lines = append(lines, "- "+knowledgepage.BuiltinReference(indexSlug)+", every page the platform ships")
	return "\n\n## Related pages\n\n" + strings.Join(lines, newline) + newline
}

// splitTitle takes the file's leading H1 as the page title and returns the
// rest as the body, so the title is written once: the portal renders the
// stored title as the page header, and an H1 left in the body would render it
// twice.
func splitTitle(raw string) (title, body string, err error) {
	first, rest, _ := strings.Cut(raw, newline)
	title = strings.TrimSpace(strings.TrimPrefix(first, "# "))
	if !strings.HasPrefix(first, "# ") || title == "" {
		return "", "", fmt.Errorf("page must start with an H1 title line, got %q", first)
	}
	return title, strings.TrimLeft(rest, newline), nil
}

// Start runs Reconcile in the background, logging a failure instead of
// returning it: the reconcile is a startup job that must never block or fail a
// boot — a deployment that cannot reconcile still serves, one release staler.
// It is called by the composition root (internal/server), not by pkg/platform,
// whose size budget is at its cap.
func Start(ctx context.Context, store knowledgepage.Store, ms MapState) {
	go func() {
		if err := Reconcile(ctx, store, ms); err != nil {
			slog.WarnContext(ctx, "built-in knowledge pages not reconciled", "error", err)
		}
	}()
}

// Reconcile upserts the shipped pages into the store and prunes builtin rows
// whose slug left the shipped set. A store without the capability — a nil
// store included — is a clean no-op.
//
// The reconcile converges on whatever binary started last: it has no notion of
// release ordering, exactly like the prompt static ingest and the embedded
// API-spec seeds. During a staggered upgrade, replicas restarting on different
// binaries can therefore rewrite a changed page back and forth until the fleet
// converges — transient version-history entries and re-embeds, bounded by the
// upgrade window, and accepted rather than paid for with a stored release
// counter no other reconciled content carries.
func Reconcile(ctx context.Context, store knowledgepage.Store, ms MapState) error {
	reconciler, ok := store.(knowledgepage.BuiltinReconciler)
	if !ok {
		return nil
	}
	pages, err := PagesWith(mapStateOf(ctx, ms))
	if err != nil {
		return err
	}
	stats, err := reconciler.ReconcileBuiltins(ctx, pages)
	if err != nil {
		return fmt.Errorf("knowledgebuiltin: reconciling built-in knowledge pages: %w", err)
	}
	slog.InfoContext(ctx, "built-in knowledge pages reconciled",
		"shipped", len(pages), "created", stats.Created, "updated", stats.Updated,
		"skipped", stats.Skipped, "pruned", stats.Pruned)
	return nil
}

// Restore is the way back from hiding: it un-hides the operator-hidden
// built-in pages and immediately reconciles, so a restored page carries the
// running release's content (and a restored page this release no longer ships
// is pruned right back). It returns how many pages came back. A store without
// the capability restores nothing.
func Restore(ctx context.Context, store knowledgepage.Store, ms MapState) (int, error) {
	reconciler, ok := store.(knowledgepage.BuiltinReconciler)
	if !ok {
		return 0, nil
	}
	restored, err := reconciler.RestoreHidden(ctx)
	if err != nil {
		return 0, fmt.Errorf("knowledgebuiltin: restoring hidden built-in pages: %w", err)
	}
	if err := Reconcile(ctx, store, ms); err != nil {
		return restored, err
	}
	return restored, nil
}
