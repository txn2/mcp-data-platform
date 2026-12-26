package catalogstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

var _ catalog.DocumentStore = (*Store)(nil)

// upsertDocument stores a document. The version moves, and the content is
// replaced, only when the content or media type differs from what is held; a
// document already held as given returns no row.
const upsertDocument = `
INSERT INTO catalog_documents (connection_kind, connection_name, filename, mime_type, content, content_sha256, made_from, api_catalog)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (connection_kind, connection_name, filename) DO UPDATE SET
    mime_type = EXCLUDED.mime_type,
    content = EXCLUDED.content,
    content_sha256 = EXCLUDED.content_sha256,
    made_from = EXCLUDED.made_from,
    api_catalog = EXCLUDED.api_catalog,
    version = catalog_documents.version + 1,
    updated_at = NOW()
WHERE catalog_documents.content_sha256 <> EXCLUDED.content_sha256
   OR catalog_documents.mime_type <> EXCLUDED.mime_type
RETURNING id, version, updated_at`

// sameDocument keeps where a document that did not change comes from, which can
// change by itself.
const sameDocument = `
UPDATE catalog_documents SET made_from = $4, api_catalog = $5
WHERE connection_kind = $1 AND connection_name = $2 AND filename = $3
RETURNING id, mime_type, octet_length(content), version, updated_at`

// markDocuments notes which documents of a connection are gone since when.
const markDocuments = `
UPDATE catalog_documents SET missing_since = CASE WHEN filename = ANY($3) THEN NULL ELSE NOW() END
WHERE connection_kind = $1 AND connection_name = $2 AND (filename = ANY($3)) = (missing_since IS NOT NULL)`

const selectDocument = `
SELECT id, mime_type, content, version, updated_at
FROM catalog_documents
WHERE connection_kind = $1 AND connection_name = $2 AND filename = $3`

const listDocuments = `
SELECT id, connection_kind, connection_name, filename, mime_type, octet_length(content), version, updated_at,
    made_from, api_catalog, missing_since
FROM catalog_documents
ORDER BY connection_kind, connection_name, filename`

// PutDocument stores a schema document, recording a new version only when its
// content or media type changed.
func (s *Store) PutDocument(ctx context.Context, in catalog.DocumentInput) (*catalog.SchemaDocument, bool, error) {
	ref := catalog.SchemaDocumentRef(in.ConnectionKind, in.Connection, in.Filename)
	if err := ref.Validate(); err != nil {
		return nil, false, fmt.Errorf("schema document: %w", err)
	}
	if in.MIMEType == "" {
		return nil, false, errors.New("a schema document needs a media type")
	}
	sum := sha256.Sum256(in.Content)
	doc := &catalog.SchemaDocument{
		Reference: ref.String(), ConnectionKind: in.ConnectionKind, Connection: in.Connection,
		Filename: in.Filename, MIMEType: in.MIMEType, SizeBytes: len(in.Content),
	}
	err := s.db.QueryRowContext(ctx, upsertDocument,
		in.ConnectionKind, in.Connection, in.Filename, in.MIMEType, in.Content, hex.EncodeToString(sum[:]), in.MadeFrom, in.APICatalog,
	).Scan(&doc.ID, &doc.Version, &doc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		// The content is what is held: the conditional update wrote nothing.
		held, err := s.sameDocument(ctx, ref, in)
		if err != nil {
			return nil, false, err
		}
		return held, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("storing schema document: %w", err)
	}
	return doc, true, nil
}

// sameDocument reads the record of a document that did not change.
func (s *Store) sameDocument(ctx context.Context, ref catalog.Ref, in catalog.DocumentInput) (*catalog.SchemaDocument, error) {
	doc := documentOf(ref)
	err := s.db.QueryRowContext(ctx, sameDocument, ref.ConnectionKind, ref.Connection, ref.Key, in.MadeFrom, in.APICatalog).
		Scan(&doc.ID, &doc.MIMEType, &doc.SizeBytes, &doc.Version, &doc.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("reading schema document: %w", err)
	}
	return doc, nil
}

// MarkDocuments records which documents a scan of a connection found. The
// others stay readable as they were last read (#3455).
func (s *Store) MarkDocuments(ctx context.Context, connectionKind, connection string, found []string) error {
	if _, err := s.db.ExecContext(ctx, markDocuments, connectionKind, connection, pq.Array(found)); err != nil {
		return fmt.Errorf("marking schema documents: %w", err)
	}
	return nil
}

// GetDocument reads one schema document with its content.
func (s *Store) GetDocument(ctx context.Context, ref catalog.Ref) (*catalog.SchemaDocument, error) {
	if ref.Kind != catalog.KindSchemaDocument {
		return nil, fmt.Errorf("want a schema document reference, got %s: %w", ref.Kind, catalog.ErrInvalidRef)
	}
	doc := documentOf(ref)
	err := s.db.QueryRowContext(ctx, selectDocument, ref.ConnectionKind, ref.Connection, ref.Key).
		Scan(&doc.ID, &doc.MIMEType, &doc.Content, &doc.Version, &doc.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, catalog.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading schema document: %w", err)
	}
	doc.SizeBytes = len(doc.Content)
	return doc, nil
}

// ListDocuments lists every schema document without its content.
func (s *Store) ListDocuments(ctx context.Context) ([]catalog.SchemaDocument, error) {
	rows, err := s.db.QueryContext(ctx, listDocuments)
	if err != nil {
		return nil, fmt.Errorf("listing schema documents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]catalog.SchemaDocument, 0)
	for rows.Next() {
		var d catalog.SchemaDocument
		var missing sql.NullTime
		if err := rows.Scan(&d.ID, &d.ConnectionKind, &d.Connection, &d.Filename, &d.MIMEType,
			&d.SizeBytes, &d.Version, &d.UpdatedAt, &d.MadeFrom, &d.APICatalog, &missing); err != nil {
			return nil, fmt.Errorf("scanning schema document: %w", err)
		}
		if missing.Valid {
			d.MissingSince = &missing.Time
		}
		d.Reference = catalog.SchemaDocumentRef(d.ConnectionKind, d.Connection, d.Filename).String()
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing schema documents: %w", err)
	}
	return out, nil
}

// documentOf is the identity half of a document record.
func documentOf(ref catalog.Ref) *catalog.SchemaDocument {
	return &catalog.SchemaDocument{
		Reference: ref.String(), ConnectionKind: ref.ConnectionKind, Connection: ref.Connection, Filename: ref.Key,
	}
}
