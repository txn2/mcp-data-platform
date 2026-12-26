// Package regcatalog writes each table a registration records to the
// platform catalog, with a lineage edge from the file the table reads
// (#1918, #1922): a decorator over the registration store, so a registration
// made through manage_table and a webhook source's table are cataloged by the
// time the call that made them returns rather than on the next scan.
package regcatalog

import (
	"context"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/refscheme"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Log field names this package's warnings share.
const (
	logFieldError = "error"
	logFieldTable = "table"
)

// Writer is what cataloging a registered table needs from the platform
// catalog (#1918, #1922).
type Writer interface {
	PutDataset(ctx context.Context, in catalog.DatasetInput) (*catalog.Dataset, error)
	MarkDatasetRemoved(ctx context.Context, ref catalog.Ref) error
	AddEdges(ctx context.Context, edges []catalog.Edge) error
}

// catalogKind is the connection kind every registered table is on.
const catalogKind = "trino"

// Store is a registration store that also writes each table it
// records to the platform catalog, with a lineage edge from the file the table
// reads. A registration made through manage_table and a webhook source's table
// both pass through Insert, so both are cataloged by the time the call that
// made them returns rather than on the next scan.
//
// A catalog write that fails is logged and does not fail the registration: the
// table exists and is recorded, and the next scan catalogs it.
type Store struct {
	tableregister.Store
	catalog Writer
	// instance returns the instance name of the connection a registration
	// names by the name a call binds it by.
	instance func(bound string) string
	// peers returns every connection to the engine the named one reaches,
	// itself included.
	peers func(connection string) []string
}

// New wraps inner. instance maps a registration's connection to
// the instance name catalog references carry; nil uses it as it stands. peers
// names the connections to one engine; nil is none but the registration's own.
func New(inner tableregister.Store, cat Writer, instance func(bound string) string, peers func(connection string) []string) *Store {
	if instance == nil {
		instance = func(bound string) string { return bound }
	}
	if peers == nil {
		peers = func(string) []string { return nil }
	}
	return &Store{Store: inner, catalog: cat, instance: instance, peers: peers}
}

// Insert records the registration, then catalogs its table. One waiting on
// its first conversion has no table yet; it is cataloged when it moves onto
// the converted file.
func (s *Store) Insert(ctx context.Context, r tableregister.Registration) error {
	if err := s.Store.Insert(ctx, r); err != nil {
		return err
	}
	if r.Created() {
		s.catalogTable(ctx, r)
	}
	return nil
}

// Relocate moves the registration, then records the columns the table now
// declares.
func (s *Store) Relocate(ctx context.Context, id string, moved tableregister.Registration) error {
	if err := s.Store.Relocate(ctx, id, moved); err != nil {
		return err
	}
	r, err := s.Get(ctx, id)
	switch {
	case err != nil:
		slog.WarnContext(ctx, "catalog: reading a relocated registration failed", "registration", logsan.SanitizeForLog(id),
			logFieldError, logsan.SanitizeForLog(err.Error()))
	case r != nil:
		s.catalogTable(ctx, *r)
	}
	return nil
}

// Delete removes the registration, then marks its table removed in the
// catalog: a scan does not mark a registered table removed, so without this an
// unregistered table would stay listed. Its curation stays readable.
//
// A scan may have cataloged the table on the engine's other connections too.
// Those entries are marked with it: one left live would answer for the removed
// one until the next scan (#3039).
func (s *Store) Delete(ctx context.Context, id string) error {
	return s.removed(ctx, id, func() error { return s.Store.Delete(ctx, id) })
}

// DeleteAt is Delete over a revision.
func (s *Store) DeleteAt(ctx context.Context, id string, revision int) error {
	return s.removed(ctx, id, func() error { return s.Store.DeleteAt(ctx, id, revision) })
}

func (s *Store) removed(ctx context.Context, id string, remove func() error) error {
	r, getErr := s.Get(ctx, id)
	if err := remove(); err != nil {
		return err
	}
	switch {
	case getErr != nil:
		slog.WarnContext(ctx, "catalog: reading an unregistered table failed", "registration", logsan.SanitizeForLog(id),
			logFieldError, logsan.SanitizeForLog(getErr.Error()))
	case r != nil:
		s.markRemoved(ctx, *r)
	}
	return nil
}

// markRemoved marks a registration's table removed on every connection to its
// engine.
func (s *Store) markRemoved(ctx context.Context, r tableregister.Registration) {
	ref := s.datasetRef(r)
	refs := []catalog.Ref{ref}
	for _, c := range s.peers(ref.Connection) {
		if c != ref.Connection {
			refs = append(refs, catalog.DatasetRef(catalogKind, c, r.Catalog, r.Schema, r.Table))
		}
	}
	for _, ref := range refs {
		if err := s.catalog.MarkDatasetRemoved(ctx, ref); err != nil {
			slog.WarnContext(ctx, "catalog: marking an unregistered table removed failed", logFieldTable, logsan.SanitizeForLog(r.QualifiedName()),
				logFieldError, logsan.SanitizeForLog(err.Error()))
		}
	}
}

// datasetRef is the catalog reference of a registration's table.
func (s *Store) datasetRef(r tableregister.Registration) catalog.Ref {
	return catalog.DatasetRef(catalogKind, s.instance(r.Connection), r.Catalog, r.Schema, r.Table)
}

// catalogTable writes the registration's table and its lineage edge.
func (s *Store) catalogTable(ctx context.Context, r tableregister.Registration) {
	ref := s.datasetRef(r)
	in := catalog.DatasetInput{Ref: ref, Type: catalog.DatasetRegisteredTable}
	if r.SourceKind == tableregister.KindWebhook {
		in.Type = catalog.DatasetWebhookTable
	}
	if r.SourceKind == tableregister.KindResource {
		in.SchemaResourceID = r.SourceID
	}
	for _, c := range r.Columns {
		in.Columns = append(in.Columns, catalog.ColumnInput{Name: c.Name, DataType: c.Type, Nullable: true})
	}
	if _, err := s.catalog.PutDataset(ctx, in); err != nil {
		slog.WarnContext(ctx, "catalog: writing a registered table failed", logFieldTable, logsan.SanitizeForLog(r.QualifiedName()),
			logFieldError, logsan.SanitizeForLog(err.Error()))
		return
	}
	source := sourceRef(r)
	if source == "" {
		return
	}
	if err := s.catalog.AddEdges(ctx, []catalog.Edge{{
		Source: source, Target: ref.String(), WriterKind: catalog.WriterRegistration,
		WriterRef: r.ID, WrittenBy: r.RegisteredBy,
	}}); err != nil {
		slog.WarnContext(ctx, "catalog: recording a registration's lineage failed", logFieldTable, logsan.SanitizeForLog(r.QualifiedName()),
			logFieldError, logsan.SanitizeForLog(err.Error()))
	}
}

// sourceRef is the reference of the file a registration reads. A webhook
// source's table reads many compacted windows rather than one file, so its
// registration names none.
func sourceRef(r tableregister.Registration) string {
	switch r.SourceKind {
	case tableregister.KindResource:
		return refscheme.Resource + r.SourceID
	case tableregister.KindAsset:
		return refscheme.Asset + r.SourceID
	default:
		return ""
	}
}
