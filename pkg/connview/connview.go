// Package connview builds the list_connections view: the connections a
// deployment holds, each enriched with the canonical knowledge pages that
// reference it (#634). It lives outside pkg/platform so that package stays
// within its size budget, and depends only on narrow capabilities (a source
// resolver, a knowledge-page reverse lookup and the connection store) rather
// than on the platform itself.
//
// A connection exists because the connection store holds a row for it, not
// because this process has built one. Several replicas run over one database,
// and a connection saved through one of them is a row before it is anything in
// the others' memory, so an enumeration answered from what this process serves
// answers for this process rather than for the deployment: an operator who
// adds a connection and asks what exists is told a different thing depending
// on which replica the load balancer picked (#1757). The store is therefore
// what is enumerated, and what this process serves supplies the per-process
// detail the row cannot carry — a connection's health is the outcome of calls
// this replica made.
package connview

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/vendorlinks"
	"github.com/txn2/mcp-data-platform/pkg/connid"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// maxKnowledgePages bounds how many referencing pages are listed per connection, so
// list_connections output stays small even when a connection is widely documented.
// The full total is still reported via Entry.KnowledgePageCount.
const maxKnowledgePages = 5

// knowledgeEnrichConcurrency bounds the parallel per-connection knowledge-page
// lookups in enrichWithKnowledge, so a deployment with many connections cannot
// open an unbounded number of concurrent DB queries.
const knowledgeEnrichConcurrency = 8

// dataKinds are the toolkit kinds that represent a data connection in the fallback
// (non-ConnectionLister) path.
var dataKinds = map[string]bool{"trino": true, "s3": true}

// ToolDescription is what list_connections tells a caller it answers. It lives
// with the view it describes rather than with the tool registration, so the
// sentence about a field and the field itself are added in one place.
const ToolDescription = "List all configured data connections across toolkits (Trino, S3, API, GraphQL, MCP, application databases). " +
	"With no arguments it summarizes every connection: its name, kind, the first sentence of its description and whether it is " +
	"read-only, with the tools that take each kind under kind_tools. Pass connection with a name for that connection in full: " +
	"its whole description and a bounded sample of the canonical knowledge pages that document it. " +
	"Where the kind has the notion, a connection also reports read_only: true means write-class calls are refused " +
	"on it, an S3 upload link (s3_object presign with method PUT) among them, so plan the write path BEFORE staging data rather than meeting the refusal partway through. " +
	"read_only: false is not scoped to whatever catalog, schema or bucket the connection declares: those are the " +
	"defaults a call uses when it names none, not a boundary, and a fully qualified statement reaches wherever " +
	"the connection's upstream identity may reach."

// readOnlyReporter is the optional capability of a toolkit that serves ONE
// connection and so lists none: it answers for that connection's writability
// directly. Declared here as an interface rather than reached by importing the
// toolkit, which this package deliberately does not do.
type readOnlyReporter interface {
	IsReadOnly() bool
}

// KnowledgePage is a brief reference to a knowledge page documenting a connection.
type KnowledgePage struct {
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

// Entry describes a single toolkit connection. CatalogID and OperationCount are
// populated only for kinds where they have meaning (today: api).
type Entry struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Connection string `json:"connection"`
	// Reference is the canonical mcp:connection:(kind,name) citation string, so an
	// agent can reference this connection from a knowledge page without composing
	// it by hand.
	Reference      string                        `json:"reference,omitempty"`
	Description    string                        `json:"description,omitempty"`
	IsDefault      bool                          `json:"is_default,omitempty"`
	CatalogID      string                        `json:"catalog_id,omitempty"`
	OperationCount int                           `json:"operation_count,omitempty"`
	Health         *toolkit.ConnectionHealthWire `json:"health,omitempty"`
	// ReadOnly is true when this connection refuses write-class calls, and is
	// omitted entirely on a kind with no such notion (#1805).
	ReadOnly *bool `json:"read_only,omitempty"`
	// maxConcurrentCalls is the connection's call limit, reported under the
	// output's call_limits rather than on the entry: an older release
	// advertised the entry closed (#2209).
	maxConcurrentCalls int
	// additionalHosts are reported under the output's hosts, for the same
	// reason (#3130).
	additionalHosts []string
	// KnowledgePageCount is the total number of knowledge pages that reference this
	// connection; KnowledgePages carries a bounded sample of them (#634).
	KnowledgePageCount int             `json:"knowledge_page_count,omitempty"`
	KnowledgePages     []KnowledgePage `json:"knowledge_pages,omitempty"`
}

// Output is the JSON response for the list_connections tool. Withheld and Notice
// are present only when the caller's persona hid connections (#1108): the
// enumeration reports what it removed and why instead of quietly returning a
// short list that reads as the whole deployment.
type Output struct {
	Connections []Entry `json:"connections"`
	Count       int     `json:"count"`
	Withheld    int     `json:"withheld,omitempty"`
	Notice      string  `json:"notice,omitempty"`
	// CallLimits are the listed connections that take a limited number of
	// calls at once across the deployment (#2209), so a caller sees the limit
	// before fanning out calls that would queue behind each other. Omitted
	// when none is limited.
	CallLimits []CallLimit `json:"call_limits,omitempty"`
	// Hosts are the listed API connections whose calls may go to hosts
	// besides their base URL's (#3130): a path written as a whole URL on one
	// of them, or host, sends the call there. Omitted when none has any.
	Hosts []ConnectionHosts `json:"hosts,omitempty"`
	// Form is FormSummary for every connection in a few fields, or FormDetail
	// for one connection in full (#2813); Note says how to get the detail.
	Form string `json:"form,omitempty"`
	Note string `json:"note,omitempty"`
	// KindTools names, for each kind listed, the tools that take its
	// connections (#2812, #2813). It is at the top level because releases up
	// to v1.137.1 advertised each connection entry closed (#1971).
	KindTools map[string][]string `json:"kind_tools,omitempty"`
}

// CallLimit is one connection's max_concurrent_calls: a call over it waits
// for a slot, and the wait counts against the call's own timeout.
type CallLimit struct {
	Kind               string `json:"kind"`
	Connection         string `json:"connection"`
	MaxConcurrentCalls int    `json:"max_concurrent_calls"`
}

// ConnectionHosts is one API connection's additional hosts.
type ConnectionHosts struct {
	Kind            string   `json:"kind"`
	Connection      string   `json:"connection"`
	AdditionalHosts []string `json:"additional_hosts"`
}

// connectionHosts lists the connections among entries that have additional
// hosts.
func connectionHosts(entries []Entry) []ConnectionHosts {
	var out []ConnectionHosts
	for _, e := range entries {
		if len(e.additionalHosts) > 0 {
			out = append(out, ConnectionHosts{Kind: e.Kind, Connection: e.Name, AdditionalHosts: e.additionalHosts})
		}
	}
	return out
}

// callLimits lists the limited connections among entries.
func callLimits(entries []Entry) []CallLimit {
	var out []CallLimit
	for _, e := range entries {
		if e.maxConcurrentCalls > 0 {
			out = append(out, CallLimit{Kind: e.Kind, Connection: e.Name, MaxConcurrentCalls: e.maxConcurrentCalls})
		}
	}
	return out
}

// Permit reports whether the caller may see a connection. Build applies it
// before the (per-connection, concurrent) knowledge enrichment, so a hidden
// connection costs no lookup. A nil Permit enumerates every connection, which is
// what a system caller with no persona (the connection backfill) needs.
type Permit func(kind, name string) bool

// allows applies a Permit, treating nil as "every connection is visible".
func (p Permit) allows(kind, name string) bool {
	return p == nil || p(kind, name)
}

// PageLookup is the knowledge-page reverse lookup: the pages referencing a target.
type PageLookup interface {
	ListPagesReferencing(ctx context.Context, ref knowledgepage.EntityRef) ([]knowledgepage.PageRef, error)
}

// Stored is one connection as the connection store holds it. The fields are
// the ones a row answers on its own: what the connection is called, what it
// is, and — for a kind whose operations the catalog holds — how large its
// surface is. Health is absent by construction, being the outcome of calls a
// particular replica made.
type Stored struct {
	Kind           string
	Name           string
	Description    string
	CatalogID      string
	OperationCount int
	// ReadOnly is the stored connection's writability, nil on a kind that has
	// no such setting. It is carried here as well as on the live listing so
	// the answer does not depend on which replica the caller reached: a
	// connection added on another replica is a row here before it is anything
	// this process serves (#1757), and a surface that reported its writability
	// only when it happened to be local would report two different things
	// about one connection (#1805).
	ReadOnly *bool
}

// StoreLister lists every connection the store holds, across kinds. A
// deployment that keeps connections in its configuration file alone wires
// none, and the enumeration is what this process serves.
type StoreLister interface {
	ListStoredConnections(ctx context.Context) ([]Stored, error)
}

// RowlessServer is a StoreLister that also names the connections a process
// serves with no row: the ones the configuration file declares and the ones
// the platform registers itself. Every other served connection exists because
// a row says so, and one whose row is gone was deleted on another replica,
// which this process has not yet heard (#3036). A StoreLister that does not
// implement it cannot tell the two apart, so a served connection is listed
// whether or not it has a row.
type RowlessServer interface {
	ServedWithoutRow(kind, name string) bool
}

// Deps are Build's collaborators, each optional: a nil Pages skips the
// knowledge enrichment, a nil
// Permit enumerates every connection (what a system caller with no persona
// needs), and a nil Stored enumerates only what this process serves.
type Deps struct {
	Pages  PageLookup
	Permit Permit
	Stored StoreLister
}

// Build enumerates the connections the deployment holds that deps.Permit
// admits and enriches each with the knowledge pages that reference it (bounded
// by maxKnowledgePages). Every field of deps may be nil.
//
// What this process serves is enumerated first, because it answers with the
// per-process detail a row cannot carry, and the store supplies every
// connection left — a connection saved through another replica, which is a row
// here before it is anything else (#1757). Nothing is built to list it: a
// connection is put in service by the call that addresses it, which reads the
// same row.
//
// A connection the permit rejects is counted, not merely dropped: the count
// (and the notice built from it) is what distinguishes "this deployment has one
// connection" from "you may see one of its connections".
func Build(ctx context.Context, toolkits []registry.Toolkit, deps Deps) Output {
	entries := make([]Entry, 0, len(toolkits))
	// seen holds every connection this process serves, by the index of its
	// entry or withheldEntry when the permit hid it. The store half reads it to
	// tell a connection it has already reported from one it has not — a
	// connection hidden from this caller is reported neither twice nor as two
	// withheld connections, which is what the notice counts.
	seen := make(map[string]int)
	withheld := 0
	for _, tk := range toolkits {
		var n int
		if lister, ok := tk.(toolkit.ConnectionLister); ok {
			entries, n = appendFromLister(entries, seen, tk, lister, deps.Permit)
		} else {
			entries, n = appendFallback(entries, seen, tk, deps.Permit)
		}
		withheld += n
	}
	entries, n, held := appendStored(ctx, entries, seen, deps)
	withheld += n
	entries, withheld = dropDeleted(entries, seen, held, deps.Stored, withheld)
	enrichWithKnowledge(ctx, deps.Pages, entries)
	enrichWithEntryPages(ctx, toolkits, entries)
	return Output{Connections: entries, Count: len(entries), Withheld: withheld, CallLimits: callLimits(entries), Hosts: connectionHosts(entries)}
}

// withheldEntry marks a connection this process serves that the permit hid, so
// it has no entry to index.
const withheldEntry = -1

// seenKey is how a connection is keyed while one enumeration runs: the pair
// that identifies it, which is also the pair a knowledge-page reference and the
// connection store are keyed by.
func seenKey(kind, name string) string { return kind + "/" + name }

// appendStored reports every connection the store holds: the ones this process
// does not serve are appended, and the ones it does take the row's description.
//
// The description is the row's because that is where an operator writes it —
// the column, not the configuration a toolkit parses, which is why a served api
// connection reported its base URL while the admin page showed the sentence
// somebody typed. Answering it from the row is what makes one connection read
// the same on both surfaces and on every replica. Everything else about a
// served connection stays what it derived when it built it: the health of calls
// this replica made, and the surface it read.
//
// A store that cannot answer degrades the enumeration to what this process
// serves rather than failing it: a caller asking what exists is better served
// by the connections this replica can name than by an error, and the refusal
// it would otherwise get says nothing about the connection it was looking for.
//
// held is every (kind, name) the store answered with, nil when there is no
// store or it could not answer.
func appendStored(ctx context.Context, entries []Entry, seen map[string]int, deps Deps) (out []Entry, withheld int, held map[string]bool) {
	if deps.Stored == nil {
		return entries, 0, nil
	}
	stored, err := deps.Stored.ListStoredConnections(ctx)
	if err != nil {
		slog.WarnContext(ctx, "listing the connection store failed; reporting the connections this replica serves",
			"error", logsan.SanitizeForLog(err.Error()))
		return entries, 0, nil
	}
	held = make(map[string]bool, len(stored))
	for _, sc := range stored {
		held[seenKey(sc.Kind, sc.Name)] = true
		if i, ok := seen[seenKey(sc.Kind, sc.Name)]; ok {
			// A connection this process serves is already accounted for,
			// whether it was reported or withheld.
			if i != withheldEntry && sc.Description != "" {
				entries[i].Description = sc.Description
			}
			continue
		}
		if !deps.Permit.allows(sc.Kind, sc.Name) {
			withheld++
			continue
		}
		e := Entry{
			Kind:           sc.Kind,
			Name:           sc.Name,
			Connection:     sc.Name,
			Reference:      knowledgepage.ConnectionRef(sc.Kind, sc.Name),
			Description:    sc.Description,
			CatalogID:      sc.CatalogID,
			OperationCount: sc.OperationCount,
			ReadOnly:       sc.ReadOnly,
		}
		entries = append(entries, e)
	}
	return entries, withheld, held
}

// dropDeleted removes a connection this process serves that the store no
// longer holds and that is not one served without a row: another replica
// deleted it, and this one serves it until it hears of the delete, so listing
// it named a connection the deployment no longer has (#3036). A withheld one
// is no longer counted, for the same reason. Nothing is dropped when the store
// did not answer or cannot say which connections are served without a row.
func dropDeleted(entries []Entry, seen map[string]int, held map[string]bool, stored StoreLister, withheld int) (out []Entry, stillWithheld int) {
	rowless, ok := stored.(RowlessServer)
	if held == nil || !ok {
		return entries, withheld
	}
	drop := make(map[int]bool)
	for key, i := range seen {
		kind, name, _ := strings.Cut(key, "/")
		if held[key] || rowless.ServedWithoutRow(kind, name) {
			continue
		}
		if i == withheldEntry {
			withheld--
			continue
		}
		drop[i] = true
	}
	if len(drop) == 0 {
		return entries, withheld
	}
	kept := make([]Entry, 0, len(entries))
	for i := range entries {
		if !drop[i] {
			kept = append(kept, entries[i])
		}
	}
	return kept, withheld
}

func appendFromLister(
	entries []Entry, seen map[string]int, tk registry.Toolkit, lister toolkit.ConnectionLister,
	permit Permit,
) (out []Entry, withheld int) {
	for _, conn := range lister.ListConnections() {
		if !permit.allows(tk.Kind(), conn.Name) {
			seen[seenKey(tk.Kind(), conn.Name)] = withheldEntry
			withheld++
			continue
		}
		seen[seenKey(tk.Kind(), conn.Name)] = len(entries)
		e := Entry{
			Kind:               tk.Kind(),
			Name:               conn.Name,
			Connection:         conn.Name,
			Reference:          knowledgepage.ConnectionRef(tk.Kind(), conn.Name),
			Description:        conn.Description,
			IsDefault:          conn.IsDefault,
			CatalogID:          conn.CatalogID,
			OperationCount:     conn.OperationCount,
			Health:             conn.Health.Wire(),
			ReadOnly:           conn.ReadOnly,
			maxConcurrentCalls: conn.MaxConcurrentCalls,
			additionalHosts:    conn.AdditionalHosts,
		}
		entries = append(entries, e)
	}
	return entries, withheld
}

func appendFallback(
	entries []Entry, seen map[string]int, tk registry.Toolkit, permit Permit,
) (out []Entry, withheld int) {
	kind := tk.Kind()
	if !dataKinds[kind] {
		return entries, 0
	}
	// connid derives both names, so discovery keys on exactly what the
	// authorizer checks (#1396).
	c := connid.NewResolver([]registry.Toolkit{tk}, nil).ByInstance(kind, connid.Instance(tk.Name()))
	if !permit.allows(kind, string(c.Bound)) {
		seen[seenKey(kind, tk.Name())] = withheldEntry
		return entries, 1
	}
	seen[seenKey(kind, tk.Name())] = len(entries)
	// Name and Reference stay on the INSTANCE name: the reference FKs to the
	// connection_instances row the backfill seeds, and that row's name is the
	// key a stored connection is merged back into toolkit config under.
	//
	// Connection is the BOUND name, which is what a caller puts in a tool
	// call's connection argument. Reporting the raw connection_name here left
	// it empty for every toolkit that sets none, while the name such a call
	// actually binds is the instance.
	e := Entry{
		Kind: kind, Name: tk.Name(), Connection: string(c.Bound),
		Reference: knowledgepage.ConnectionRef(kind, tk.Name()),
	}
	// A toolkit serving one connection reports its writability for the whole
	// toolkit, which is what a per-connection listing reports per connection.
	// Asking here keeps this path's answer the same as the stored path's for
	// the same connection (#1805).
	if reporter, ok := tk.(readOnlyReporter); ok {
		readOnly := reporter.IsReadOnly()
		e.ReadOnly = &readOnly
	}
	return append(entries, e), 0
}

// enrichWithKnowledge fills each entry's KnowledgePageCount and a bounded sample of
// referencing pages. A nil lookup or per-connection failure is skipped, never fatal.
// Knowledge pages are org-shared, so their titles are safe to surface here.
// EntryPager is a toolkit whose connections may be documented by an entry
// page that does not reference them: an API catalog's vendor page, which a
// trusted connection reading the catalog lists first (#2880). ok is false
// when the connection has none the caller may read.
type EntryPager interface {
	EntryPage(ctx context.Context, connection string) (vendorlinks.Link, bool)
}

// enrichWithEntryPages puts each connection's entry page first among the
// pages documenting it, once.
func enrichWithEntryPages(ctx context.Context, toolkits []registry.Toolkit, entries []Entry) {
	for _, tk := range toolkits {
		pager, ok := tk.(EntryPager)
		if !ok {
			continue
		}
		for i := range entries {
			e := &entries[i]
			if e.Kind != tk.Kind() || e.CatalogID == "" {
				continue
			}
			if link, found := pager.EntryPage(ctx, e.Name); found {
				e.putFirst(KnowledgePage{ID: link.ID, Slug: link.Slug, Title: link.Title})
			}
		}
	}
}

// putFirst lists page first among the entry's pages, unless it is listed.
func (e *Entry) putFirst(page KnowledgePage) {
	if slices.ContainsFunc(e.KnowledgePages, func(p KnowledgePage) bool { return p.Slug == page.Slug }) {
		return
	}
	e.KnowledgePageCount++
	e.KnowledgePages = append([]KnowledgePage{page}, e.KnowledgePages...)
	if len(e.KnowledgePages) > maxKnowledgePages {
		e.KnowledgePages = e.KnowledgePages[:maxKnowledgePages]
	}
}

func enrichWithKnowledge(ctx context.Context, pages PageLookup, entries []Entry) {
	if pages == nil {
		return
	}
	// Fan out the independent per-connection reverse lookups (bounded), each
	// writing only its own index slot so no synchronization on entries is
	// needed (the house pattern in pkg/knowledge/router.go). errgroup provides
	// the concurrency bound; no goroutine returns an error, because a
	// per-connection failure degrades only that entry — it must never fail the
	// whole view, exactly as the previous serial loop did.
	var g errgroup.Group
	g.SetLimit(knowledgeEnrichConcurrency)
	for i := range entries {
		g.Go(func() error {
			e := &entries[i]
			refs, err := pages.ListPagesReferencing(ctx, knowledgepage.EntityRef{
				TargetType:     knowledgepage.RefTargetConnection,
				ConnectionKind: e.Kind,
				ConnectionName: e.Name,
			})
			if err != nil || len(refs) == 0 {
				return nil //nolint:nilerr // a per-connection lookup error degrades only this entry, never the whole view (matches the prior serial loop)
			}
			e.KnowledgePageCount = len(refs)
			for _, pg := range refs {
				if len(e.KnowledgePages) >= maxKnowledgePages {
					break
				}
				e.KnowledgePages = append(e.KnowledgePages, KnowledgePage{ID: pg.ID, Slug: pg.Slug, Title: pg.Title})
			}
			return nil
		})
	}
	_ = g.Wait() // no arm returns an error, so Wait cannot fail
}
