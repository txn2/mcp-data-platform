// Package catalogcopies finds the live catalog entry of a table whose entry
// on one connection was retired (#3039).
//
// A table two connections reach has an entry on each. When a scan stops seeing
// it through one of them, that entry is retired and keeps the curation it had,
// which the other entry goes on changing. Every read of a retired entry asks
// here first, so a table is described by one text whichever connection asked.
//
// Only connections to the same engine are considered (package trinoengine): a
// table of the same name on another engine is another table. Whether the caller
// may reach the live entry is asked of the caller's own connection boundary,
// and an answer that says no names neither the entry nor its connection.
package catalogcopies

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/trinoengine"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// Store is what the finder reads. The catalog store satisfies it.
type Store interface {
	GetDataset(ctx context.Context, ref catalog.Ref) (*catalog.Dataset, error)
	// LiveCopies finds the live datasets a set of connections hold at a path.
	LiveCopies(ctx context.Context, connectionKind, path string, connections []string) ([]string, error)
}

// Finder finds the live entries of tables.
type Finder struct {
	store Store
	peers func(connection string) []string
}

// New returns a finder over the catalog store and the live toolkits, whose
// configuration says which connections reach one engine.
func New(store Store, toolkits trinoengine.ToolkitLister) *Finder {
	return &Finder{store: store, peers: func(connection string) []string { return trinoengine.Peers(toolkits, connection) }}
}

// Current reads the dataset ref names. When its entry is retired, what comes
// back is the table's live entry where reach allows it, and retired says so.
//
// A live entry the caller does not reach is never named. The retired entry is
// then returned with its curation left out, because it is known to be out of
// date: only its columns' names and the marks that it holds sensitive data
// stay, so a statement that asked for consent before still asks.
//
// With no live entry the retired one is returned whole: its curation is the
// last the platform has.
func (f *Finder) Current(ctx context.Context, ref catalog.Ref, reach func(reference string) bool) (*catalog.Dataset, *semantic.RetiredCopy, error) {
	d, err := f.store.GetDataset(ctx, ref.Dataset())
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // the caller maps the store's not-found to its own
	}
	if d.RemovedAt == nil {
		return d, nil, nil
	}
	live, found, err := f.Live(ctx, ref.Dataset(), reach)
	if err != nil {
		return nil, nil, err
	}
	retired := &semantic.RetiredCopy{Reference: d.Reference, RetiredAt: *d.RemovedAt, LiveReference: live, Withheld: found && live == ""}
	retired.Note = note(retired)
	switch {
	case retired.Withheld:
		return withheld(d), retired, nil
	case live == "":
		return d, retired, nil
	}
	liveRef, err := catalog.ParseRef(live)
	if err != nil {
		return nil, nil, fmt.Errorf("stored reference %s: %w", live, err)
	}
	current, err := f.store.GetDataset(ctx, liveRef)
	if err != nil {
		return nil, nil, err //nolint:wrapcheck // as above
	}
	return current, retired, nil
}

// note is the sentence a reader of a retired entry is told.
func note(r *semantic.RetiredCopy) string {
	on := r.RetiredAt.UTC().Format(time.DateOnly)
	switch {
	case r.LiveReference != "":
		return "This copy of the table was retired on " + on + ". What is shown is its live entry, " + r.LiveReference + "."
	case r.Withheld:
		return "This copy of the table was retired on " + on + ", so its description is out of date and is not shown."
	default:
		return "This entry was retired on " + on + ": its connection no longer sees the table. What is shown is what was recorded before then."
	}
}

// withheld is a retired dataset without its curation.
func withheld(d *catalog.Dataset) *catalog.Dataset {
	out := &catalog.Dataset{
		Reference: d.Reference, Ref: d.Ref, Name: d.Name, Type: d.Type,
		RemovedAt: d.RemovedAt, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
		Aspects: catalog.Aspects{Tags: sensitive(d.Aspects.Tags)}, Columns: make([]catalog.Column, 0, len(d.Columns)),
	}
	for _, c := range d.Columns {
		out.Columns = append(out.Columns, catalog.Column{
			Name: c.Name, DataType: c.DataType, Ordinal: c.Ordinal, Nullable: c.Nullable,
			Aspects: catalog.Aspects{Tags: sensitive(c.Aspects.Tags)},
		})
	}
	return out
}

// sensitive is the tags that mark sensitive data.
func sensitive(tags []string) []string {
	out := []string{}
	for _, t := range tags {
		lower := strings.ToLower(t)
		if strings.Contains(lower, "pii") || strings.Contains(lower, "sensitive") {
			out = append(out, t)
		}
	}
	return out
}

// Elsewhere returns the references the same table, or column, would have on
// every other connection to the engine, whether or not they are cataloged.
func (f *Finder) Elsewhere(reference string) []string {
	ref, err := catalog.ParseRef(reference)
	if f == nil || err != nil || !copied(ref) {
		return []string{}
	}
	out := []string{}
	for _, c := range f.peers(ref.Connection) {
		if c != ref.Connection {
			out = append(out, on(c, ref).String())
		}
	}
	return out
}

// copied reports a reference that other connections to an engine can have
// their own entry for: a Trino table, or a column of one.
func copied(ref catalog.Ref) bool {
	return ref.ConnectionKind == trinoengine.Kind && (ref.Kind == catalog.KindDataset || ref.Kind == catalog.KindColumn)
}

// on is ref as another connection names it.
func on(connection string, ref catalog.Ref) catalog.Ref {
	ref.Connection = connection
	return ref
}

// Live returns the live entry of the table a dataset or column reference
// names, as a reference of the same kind, among those reach allows. Its own
// connection's entry comes first, then by connection name. found reports that
// some live entry exists: found with an empty reference is a live entry the
// caller does not reach. A reference to anything but a Trino table, or on a
// connection that is no longer configured, has none.
func (f *Finder) Live(ctx context.Context, ref catalog.Ref, reach func(reference string) bool) (live string, found bool, err error) {
	if f == nil || !copied(ref) {
		return "", false, nil
	}
	peers := f.peers(ref.Connection)
	if len(peers) == 0 {
		return "", false, nil
	}
	copies, err := f.store.LiveCopies(ctx, ref.ConnectionKind, ref.PathString(), peers)
	if err != nil {
		return "", false, fmt.Errorf("finding the live entry of %s: %w", ref, err)
	}
	own := ref.Dataset().String()
	if slices.Contains(copies, own) {
		copies = slices.Insert(slices.DeleteFunc(copies, func(c string) bool { return c == own }), 0, own)
	}
	for _, c := range copies {
		if !reach(c) {
			continue
		}
		d, err := catalog.ParseRef(c)
		if err != nil {
			return "", true, fmt.Errorf("stored reference %s: %w", c, err)
		}
		return on(d.Connection, ref).String(), true, nil
	}
	return "", len(copies) > 0, nil
}
