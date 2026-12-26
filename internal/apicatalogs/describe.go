package apicatalogs

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalogindex"
)

// The states of a description and of a catalog, the ones to act on first. A
// catalog is in the first state any of its descriptions is in.
const (
	SearchFailed    = "search_failed"
	ChangeWaits     = "change_waits"
	NotChecked      = "not_checked"
	NoDescription   = "no_description"
	NoOperations    = "no_operations"
	SearchWaiting   = "search_waiting"
	SearchPreparing = "search_preparing"
	Ready           = "ready"
)

var states = []string{
	SearchFailed, ChangeWaits, NotChecked, NoDescription, NoOperations, SearchWaiting, SearchPreparing, Ready,
}

// stateWords are the states as the page names them, for a search.
var stateWords = map[string]string{
	SearchFailed: "Search is not ready", ChangeWaits: "A change waits", NotChecked: "Not checked", NoDescription: "No API description",
	NoOperations: "No operations", SearchWaiting: "Waiting for the search", SearchPreparing: "Preparing the search", Ready: "Ready",
}

// Where a description comes from.
const (
	FromURL    = "url"
	FromFile   = "file"
	FromText   = "text"
	FromPortal = "portal"
)

var sources = map[string]string{"url": FromURL, "upload": FromFile, "inline": FromText, "embedded": FromPortal}

// Search is how far the operations can be found by meaning.
type Search struct {
	// State is ready, waiting, preparing, failed or off. Off is a server
	// without search by meaning.
	State string `json:"state" example:"preparing" enums:"ready,waiting,preparing,failed,off"`
	Done  int    `json:"done" example:"5"`
	// Tries are the attempts of the last work on it that failed.
	Tries int    `json:"tries,omitempty" example:"2"`
	Error string `json:"error,omitempty"`
}

// Counted is how much a change changes.
type Counted struct {
	Removed  int `json:"removed" example:"2"`
	Changed  int `json:"changed" example:"1"`
	Outdated int `json:"outdated" example:"0"`
	Added    int `json:"added" example:"1"`
}

// Waiting is a change of the vendor an administrator has to decide about.
type Waiting struct {
	ID          string    `json:"id"`
	At          time.Time `json:"at"`
	FromVersion string    `json:"from_version,omitempty" example:"3.1"`
	ToVersion   string    `json:"to_version,omitempty" example:"3.2"`
	Counted
	// InPlaceOf is when the change was found that waited before and that this
	// one took the place of.
	InPlaceOf *time.Time `json:"in_place_of,omitempty"`
}

// Looks is how the portal looks for changes of the vendor.
type Looks struct {
	// EverySeconds is 0 when it looks only when it is asked to.
	EverySeconds int `json:"every_seconds" example:"86400"`
	// AskFirst keeps the old text in use until an administrator decides.
	AskFirst bool `json:"ask_first"`
	// VendorURL is where the vendor publishes a description from a file or a
	// pasted text. Changes there are only reported. The values of its query
	// are masked, and sent back as they are they leave it as it is.
	VendorURL string     `json:"vendor_url,omitempty"`
	Next      *time.Time `json:"next,omitempty"`
	Last      *time.Time `json:"last,omitempty"`
	// Error is why the last look failed.
	Error string `json:"error,omitempty"`
}

// Description is one API description of a catalog.
type Description struct {
	Name string `json:"name" example:"default"`
	// Title is what it is called: OwnTitle, or else what it says itself.
	Title      string `json:"title" example:"Shop API"`
	OwnTitle   string `json:"own_title,omitempty"`
	Summary    string `json:"summary,omitempty"`
	OwnSummary string `json:"own_summary,omitempty"`
	Says       Facts  `json:"says"`
	State      string `json:"state" example:"change_waits"`
	Source     string `json:"source" example:"url" enums:"url,file,text,portal"`
	// URL has the values of its query masked.
	URL string `json:"url,omitempty" example:"https://api.courier.example/openapi.yaml?key=••••••"`
	// Format is openapi, swagger, wsdl or graphql; the words are in says.
	Format     string    `json:"format" example:"openapi" enums:"openapi,swagger,wsdl,graphql"`
	Operations int       `json:"operations" example:"16"`
	BasePath   string    `json:"base_path,omitempty" example:"/v2"`
	InUseSince time.Time `json:"in_use_since"`
	Search     Search    `json:"search"`
	Waiting    *Waiting  `json:"waiting,omitempty"`
	Looks      Looks     `json:"looks"`
	// Revision is what the next change sends in If-Match.
	Revision string `json:"revision" example:"5f2b8c0d9e1a4b77-c3a1f0e2d4b69788"`

	catalog string
}

// describeSQL is every description with its state, without its text.
const describeSQL = `SELECT s.catalog_id, s.spec_name, s.source_kind, s.source_url, s.base_path, s.title, s.description,
		s.operation_count, s.spec_format, s.openapi_content <> '',
		CASE WHEN f.read_from = s.updated_at THEN f.content_hash ELSE encode(sha256(convert_to(s.content, 'UTF8')), 'hex') END,
		COALESCE(f.title, ''), COALESCE(f.version, ''), COALESCE(f.summary, ''), COALESCE(f.format, ''),
		COALESCE(f.example_method, ''), COALESCE(f.example_url, ''), COALESCE(f.example_path, ''), COALESCE(f.in_use_since, s.updated_at),
		COALESCE(w.refresh_interval_seconds, 0), COALESCE(w.hold_changes, FALSE), COALESCE(w.upstream_url, ''),
		w.next_check_at, w.last_checked_at, COALESCE(w.last_error, ''),
		COALESCE(e.n, 0), COALESCE(j.status, ''), COALESCE(j.attempts, 0), COALESCE(j.last_error, ''), COALESCE(j.items_done, 0),
		COALESCE(c.id, ''), c.created_at, COALESCE(c.report->>'from_version', ''), COALESCE(c.report->>'to_version', ''),
		COALESCE(jsonb_array_length(NULLIF(c.report->'removed', 'null'::jsonb)), 0), COALESCE(jsonb_array_length(NULLIF(c.report->'changed', 'null'::jsonb)), 0),
		COALESCE(jsonb_array_length(NULLIF(c.report->'deprecated', 'null'::jsonb)), 0), COALESCE(jsonb_array_length(NULLIF(c.report->'added', 'null'::jsonb)), 0), old.created_at
	FROM api_catalog_specs s
	LEFT JOIN api_catalog_spec_facts f USING (catalog_id, spec_name)
	LEFT JOIN api_catalog_spec_watch w USING (catalog_id, spec_name)
	LEFT JOIN (SELECT catalog_id, spec_name, count(*) AS n FROM api_catalog_operation_embeddings GROUP BY 1, 2) e USING (catalog_id, spec_name)
	LEFT JOIN LATERAL (SELECT status, attempts, last_error, items_done FROM index_jobs
		WHERE source_kind = $2 AND source_id = s.catalog_id || $3 || s.spec_name
		ORDER BY id DESC LIMIT 1) j ON TRUE
	LEFT JOIN api_catalog_spec_changes c ON c.catalog_id = s.catalog_id AND c.spec_name = s.spec_name AND c.status = 'pending'
	LEFT JOIN LATERAL (SELECT created_at, status, decided_by FROM api_catalog_spec_changes b
		WHERE b.catalog_id = c.catalog_id AND b.spec_name = c.spec_name AND b.created_at < c.created_at
		ORDER BY b.created_at DESC LIMIT 1) old ON old.status = 'superseded' AND old.decided_by = ''
	WHERE $1::text[] IS NULL OR s.catalog_id = ANY($1)
	ORDER BY s.catalog_id, s.spec_name`

// describe reads the descriptions of some catalogs, or of all without any
// named, by catalog.
func (s *Service) describe(ctx context.Context, catalogs ...string) (map[string][]Description, error) {
	rows, err := s.DB.QueryContext(ctx, describeSQL, pq.Array(catalogs), catalogindex.SourceKind, catalogindex.EncodeSourceID("", ""))
	if err != nil {
		return nil, fmt.Errorf("reading the API descriptions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]Description{}
	for rows.Next() {
		d, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out[d.catalog] = append(out[d.catalog], d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the API descriptions: %w", err)
	}
	return out, nil
}

func (s *Service) scan(rows *sql.Rows) (Description, error) {
	var d Description
	var eg Example
	var wait Waiting
	var source, format string
	var index indexing
	var converted bool
	var text string
	var waitAt sql.NullTime
	err := rows.Scan(&d.catalog, &d.Name, &source, &d.URL, &d.BasePath, &d.OwnTitle, &d.OwnSummary,
		&d.Operations, &format, &converted, &text,
		&d.Says.Title, &d.Says.Version, &d.Says.Summary, &d.Says.Format, &eg.Method, &eg.URL, &eg.Path, &d.InUseSince,
		&d.Looks.EverySeconds, &d.Looks.AskFirst, &d.Looks.VendorURL, &d.Looks.Next, &d.Looks.Last, &d.Looks.Error,
		&index.found, &index.job, &index.tries, &index.failure, &index.done,
		&wait.ID, &waitAt, &wait.FromVersion, &wait.ToVersion, &wait.Removed, &wait.Changed, &wait.Outdated, &wait.Added, &wait.InPlaceOf)
	if err != nil {
		return d, fmt.Errorf("reading an API description: %w", err)
	}
	d.Format = kindOf(format, converted)
	d.Says.Format = cmp.Or(d.Says.Format, labels[d.Format])
	if eg.Method != "" {
		d.Says.Example = &eg
	}
	d.Source = sources[source]
	if d.Source == FromPortal && !apicatalog.BuiltIn(d.catalog) {
		d.Source = FromText // copied from one of the portal's
	}
	d.Title = cmp.Or(d.OwnTitle, d.Says.Title)
	d.Summary = cmp.Or(d.OwnSummary, d.Says.Summary)
	d.Looks.Error = apiknowledge.Scrub(apiknowledge.Scrub(Why(d.Looks.Error), d.URL), d.Looks.VendorURL)
	if wait.ID != "" {
		wait.At = waitAt.Time
		d.Waiting = &wait
	}
	d.Search = s.search(d.Operations, index)
	d.State = d.state()
	d.Revision = revision(settled{basePath: d.BasePath, title: d.OwnTitle, summary: d.OwnSummary, watch: apichange.Watch{
		RefreshInterval: time.Duration(d.Looks.EverySeconds) * time.Second, HoldChanges: d.Looks.AskFirst, UpstreamURL: d.Looks.VendorURL,
	}}, d.URL, format, text)
	// The revision is of the addresses as they are, and the page shows them
	// without the values of their query: one can be a key.
	d.URL, d.Looks.VendorURL = apiknowledge.MaskedURL(d.URL), apiknowledge.MaskedURL(d.Looks.VendorURL)
	return d, nil
}

const decimal = 10

// catalogRevision tells two states of a catalog apart. Only an edit of the
// catalog itself moves its time.
func catalogRevision(updated time.Time) string {
	return strconv.FormatInt(updated.UnixMicro(), decimal)
}

// revision tells two states of a description apart by what a person can change:
// its settings, then its text. What a look for changes notes, such as when it
// was and the ETag, is not in it.
func revision(set settled, url, format, textHash string) string {
	const most = 16
	settings := hashOf(fmt.Sprintf("%q", []string{
		set.basePath, set.title, set.summary, url, cmp.Or(format, apicatalog.FormatOpenAPI),
		set.watch.RefreshInterval.String(), strconv.FormatBool(set.watch.HoldChanges), set.watch.UpstreamURL,
	}))
	return settings[:most] + "-" + textHash[:min(most, len(textHash))]
}

func sameAll(then, now string) bool { return then == now }

func sameSettings(then, now string) bool {
	was, _, _ := strings.Cut(then, "-")
	is, _, _ := strings.Cut(now, "-")
	return was == is
}

// indexing is how far a description is prepared for the search by meaning:
// what is found already, and its latest job.
type indexing struct {
	found       int
	job         string
	tries, done int
	failure     string
}

func (s *Service) search(operations int, index indexing) Search {
	switch {
	case !s.ByMeaning:
		return Search{State: "off"}
	case index.found >= operations:
		return Search{State: "ready", Done: operations}
	case index.job == string(catalogindex.StatusFailed):
		return Search{State: "failed", Done: index.found, Tries: index.tries, Error: index.failure}
	case index.job == string(catalogindex.StatusRunning), index.job == string(catalogindex.StatusPending) && index.tries > 0:
		out := Search{State: "preparing", Done: max(index.found, index.done)}
		if index.failure != "" {
			out.Tries, out.Error = index.tries, index.failure
		}
		return out
	}
	return Search{State: "waiting", Done: index.found}
}

func (d Description) state() string {
	switch {
	case d.Search.State == "failed":
		return SearchFailed
	case d.Waiting != nil:
		return ChangeWaits
	case d.Looks.Error != "":
		return NotChecked
	case d.Operations == 0:
		return NoOperations
	case d.Search.State == "waiting":
		return SearchWaiting
	case d.Search.State == "preparing":
		return SearchPreparing
	}
	return Ready
}

// worst is the state of a catalog with these descriptions.
func worst(list []Description) string {
	if len(list) == 0 {
		return NoDescription
	}
	first := slices.MinFunc(list, func(a, b Description) int { return cmp.Compare(rank(a.State), rank(b.State)) })
	return first.State
}

func rank(state string) int { return slices.Index(states, state) }
