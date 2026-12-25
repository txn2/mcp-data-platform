package knowledgepage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// ErrRefTargetNotFound is returned when a reference points at an internal entity
// (asset, prompt, collection, page, connection, script) that does not exist, so the
// foreign key rejects it. Callers map it to a client error rather than a 500.
var ErrRefTargetNotFound = errors.New("entity reference target does not exist")

// pgForeignKeyViolation is the PostgreSQL SQLSTATE for a foreign-key violation.
const pgForeignKeyViolation = "23503"

// Entity-reference target types. Exactly one target is set on a reference row:
// an internal entity by foreign key, or a platform catalog entity by reference.
const (
	RefTargetAsset         = "asset"
	RefTargetPrompt        = "prompt"
	RefTargetCollection    = "collection"
	RefTargetKnowledgePage = "knowledge_page"
	RefTargetConnection    = "connection"
	// RefTargetCatalog is an entity of the platform catalog (#1923): a dataset,
	// a column, or a glossary term, glossary node, tag, domain or data product.
	// Its mcp: reference is stored in entity_urn, and it is checked against the
	// catalog when it is cited.
	RefTargetCatalog = "catalog"
	// RefTargetInsight is a captured insight (a knowledge-dimension memory record).
	// It is fetchable by its owner, but NOT citable on a shared knowledge page (#699):
	// an insight is ScopePerUser, so a citation would resolve only for its capturer.
	// Promote the insight to the catalog via apply_knowledge and cite the catalog
	// entity it was applied to instead. The page-citation path rejects it
	// (ParseCitableRef).
	RefTargetInsight = "insight"
	// RefTargetResource is a managed resource: human-uploaded reference material
	// (#1012). It is fetchable by anyone whose visible scopes include it, but is
	// NOT citable on a shared knowledge page: the page-reference table has no
	// resource column and a scoped resource would be a broken citation for
	// everyone outside its scope. The page-citation path rejects it
	// (ParseCitableRef).
	RefTargetResource = "resource"
	// RefTargetMemory is a personal memory record. It is fetchable by its owner but
	// must NOT be cited on a shared knowledge page: a per-user reference would
	// resolve only for its owner and be a broken citation for everyone else (#699).
	// It has no DB column and is rejected by the page-citation path (ParseCitableRef).
	RefTargetMemory = "memory"
	// RefTargetScript is a managed script (#1302). It resolves by id rather than by
	// name so renaming a script cannot break a stored reference. It is what a
	// prompt stores to attach one (#1289), and it is citable on a knowledge page
	// (#1855): a page that says which script maintains a dataset cites the script
	// itself. A script is personal to its owner, so who can open the citation is
	// decided per reader when references are resolved (the owner and
	// administrators), exactly as for an asset or a prompt the reader cannot open;
	// the citation is stored in the script_id column (migration 000154).
	RefTargetScript = "script"
	// RefTargetSession is one platform session: the unit of work a caller's
	// calls belong to, read back from the audit log (#1318, #1322). It is what
	// an asset's provenance names as the session that produced it, and what
	// fetch dereferences to the session's summary, its assets and insights, and
	// its call timeline. Like memory, insights and calls it is per-user and so
	// NOT citable on a shared knowledge page: a session resolves only for the
	// caller who ran it.
	RefTargetSession = "session"
	// RefTargetCall is one recorded data-access call: a query or an API
	// invocation, keyed by the audit event id the call handed back to its own
	// caller (#1320, #1321). It is what an agent cites as an asset's source and
	// what fetch dereferences to the cataloged record. Like memory and
	// insights it is per-user and so NOT citable on a shared knowledge page:
	// the record resolves only for the caller who made the call. Promote the
	// record to a curated query on its dataset and cite the dataset instead.
	RefTargetCall = "call"
)

// CallReferencePrefix is the serialized prefix of a call reference
// ("mcp:call:"). It is exported because the reference is produced and consumed
// outside this package — a tool result stamps it, provenance parses it, and the
// call catalog matches on it in SQL — and all of them must read the grammar
// from here rather than restate the literal.
const CallReferencePrefix = mcpScheme + RefTargetCall + refKeySep

// Entity-reference sources, recording how a reference came to be so the inline
// body-scan (a later phase) can reconcile only its own rows without clobbering
// picked or promoted references.
const (
	RefSourcePromoted = "promoted" // carried from a source insight by apply_knowledge
	RefSourceManual   = "manual"   // added explicitly through the authoring picker
	RefSourceInline   = "inline"   // derived from a mention in the page body
)

// EntityRef is a typed reference from a knowledge page to an entity it provides
// knowledge about. Exactly one target is populated, matching TargetType.
type EntityRef struct {
	ID             string `json:"id,omitempty"`
	PageID         string `json:"page_id,omitempty"`
	TargetType     string `json:"target_type"`
	AssetID        string `json:"asset_id,omitempty"`
	PromptID       string `json:"prompt_id,omitempty"`
	CollectionID   string `json:"collection_id,omitempty"`
	RefPageID      string `json:"ref_page_id,omitempty"`
	ConnectionKind string `json:"connection_kind,omitempty"`
	ConnectionName string `json:"connection_name,omitempty"`
	EntityURN      string `json:"entity_urn,omitempty"`
	InsightID      string `json:"insight_id,omitempty"`
	// MemoryID is set only by the parser for an mcp:memory: reference (fetch-only);
	// it is never persisted, since memory is not citable on a page (#699).
	MemoryID string `json:"memory_id,omitempty"`
	// ResourceID is set only by the parser for an mcp:resource: reference
	// (fetch-only); it is never persisted, since a managed resource is not citable
	// on a page (#1012).
	ResourceID string `json:"resource_id,omitempty"`
	// ScriptID is the managed script an mcp:script: reference names (#1302). A
	// page citation persists it in the script_id column (#1855); a prompt stores
	// the serialized reference instead.
	ScriptID string `json:"script_id,omitempty"`
	// CallID is set only by the parser for an mcp:call: reference (#1321): the
	// audit event id of one recorded query or API invocation. Never persisted
	// on a page — a call record is per-user, so it is not citable there.
	CallID string `json:"call_id,omitempty"`
	// SessionID is set only by the parser for an mcp:session: reference
	// (#1322): the id of the session whose calls are read back from the audit
	// log. Never persisted on a page — a session is per-user, so it is not
	// citable there.
	SessionID string    `json:"session_id,omitempty"`
	Source    string    `json:"source,omitempty"`
	CreatedBy string    `json:"created_by,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// refKeySep separates the target type from its id in a reference identity key.
const refKeySep = ":"

// identity returns a stable key for a reference's target, used to de-duplicate
// within a page (the union on promotion) and mirrors each per-type unique index.
func (r EntityRef) identity() string {
	switch r.TargetType {
	case RefTargetAsset:
		return RefTargetAsset + refKeySep + r.AssetID
	case RefTargetPrompt:
		return RefTargetPrompt + refKeySep + r.PromptID
	case RefTargetCollection:
		return RefTargetCollection + refKeySep + r.CollectionID
	case RefTargetKnowledgePage:
		return RefTargetKnowledgePage + refKeySep + r.RefPageID
	case RefTargetConnection:
		return RefTargetConnection + refKeySep + r.ConnectionKind + "/" + r.ConnectionName
	case RefTargetCatalog:
		return RefTargetCatalog + refKeySep + r.EntityURN
	case RefTargetInsight:
		return RefTargetInsight + refKeySep + r.InsightID
	case RefTargetMemory:
		return RefTargetMemory + refKeySep + r.MemoryID
	case RefTargetResource:
		return RefTargetResource + refKeySep + r.ResourceID
	case RefTargetScript:
		return RefTargetScript + refKeySep + r.ScriptID
	case RefTargetCall:
		return RefTargetCall + refKeySep + r.CallID
	case RefTargetSession:
		return RefTargetSession + refKeySep + r.SessionID
	default:
		return r.TargetType + refKeySep
	}
}

// NewRefID returns a unique id for an entity-reference row ("kpr_<uuid>").
func NewRefID() string { return "kpr_" + uuid.New().String() }

const entityRefColumns = `id, page_id, target_type, asset_id, prompt_id, collection_id, ref_page_id, ` +
	`connection_kind, connection_name, entity_urn, script_id, source, created_by, created_at`

// prefixedEntityRefColumns is entityRefColumns qualified with the "r" alias, for
// the reads that join the refs table to portal_knowledge_pages. It is derived
// from entityRefColumns rather than written out again so the two projections
// cannot drift apart and desynchronize scanEntityRef.
var prefixedEntityRefColumns = qualifyColumns(entityRefColumns, "r")

// qualifyColumns prefixes each comma-separated column in list with "<alias>.".
func qualifyColumns(list, alias string) string {
	cols := strings.Split(list, ", ")
	for i, c := range cols {
		cols[i] = alias + "." + c
	}
	return strings.Join(cols, ", ")
}

// ListEntityRefs returns all references of a page, oldest first.
func (s *postgresStore) ListEntityRefs(ctx context.Context, pageID string) ([]EntityRef, error) {
	query := `SELECT ` + entityRefColumns + ` FROM knowledge_page_entity_refs WHERE page_id = $1 ORDER BY created_at, id`
	rows, err := s.db.QueryContext(ctx, query, pageID)
	if err != nil {
		return nil, fmt.Errorf("querying entity refs: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup after read-only query

	var refs []EntityRef
	for rows.Next() {
		ref, scanErr := scanEntityRef(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		refs = append(refs, ref)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating entity ref rows: %w", err)
	}
	return refs, nil
}

// ValidateRefTargets checks that each foreign-key-backed reference target exists,
// so a caller (the apply_knowledge page promotion) can reject a citation to a
// missing entity BEFORE writing the page rather than after, where the insert-time
// foreign key would otherwise leave a partially written page behind. A catalog
// reference is checked against the catalog.
// Returns ErrRefTargetNotFound (wrapped with the ref identity) on the first miss.
func (s *postgresStore) ValidateRefTargets(ctx context.Context, refs []EntityRef) error {
	for i := range refs {
		ok, err := s.attachable(ctx, refs[i])
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("reference %q: %w", refs[i].identity(), ErrRefTargetNotFound)
		}
	}
	return nil
}

// FilterExistingRefTargets returns the subset of refs whose target exists,
// dropping the rest. It is the tolerant counterpart of ValidateRefTargets, used
// for references carried from a source insight (#690): a stale reference the
// caller cannot fix is skipped so the promotion still succeeds, rather than
// rejecting the whole apply.
func (s *postgresStore) FilterExistingRefTargets(ctx context.Context, refs []EntityRef) ([]EntityRef, error) {
	kept := make([]EntityRef, 0, len(refs))
	for i := range refs {
		ok, err := s.attachable(ctx, refs[i])
		if err != nil {
			return nil, err
		}
		if ok {
			kept = append(kept, refs[i])
		}
	}
	return kept, nil
}

// refTargetExists reports whether one reference's foreign-key target row exists.
// The table set mirrors the foreign keys in migrations 000073 and 000154
// (portal_assets, prompts, portal_collections, portal_knowledge_pages,
// connection_instances, scripts), plus the platform catalog for a catalog
// reference. An unknown type is reported present.
func (s *postgresStore) refTargetExists(ctx context.Context, ref EntityRef) (bool, error) {
	var query string
	var args []any
	switch ref.TargetType {
	case RefTargetScript:
		// scripts.id is a UUID: an id that is not one names no script, and is
		// answered as missing rather than handed to the database to fail on.
		if !isUUID(ref.ScriptID) {
			return false, nil
		}
		query, args = `SELECT 1 FROM scripts WHERE id = $1`, []any{ref.ScriptID}
	case RefTargetAsset:
		query, args = `SELECT 1 FROM portal_assets WHERE id = $1`, []any{ref.AssetID}
	case RefTargetPrompt:
		query, args = `SELECT 1 FROM prompts WHERE id = $1`, []any{ref.PromptID}
	case RefTargetCollection:
		query, args = `SELECT 1 FROM portal_collections WHERE id = $1`, []any{ref.CollectionID}
	case RefTargetKnowledgePage:
		_, ok, err := pageIDForKey(ctx, s.db, ref.RefPageID)
		return ok, err
	case RefTargetConnection:
		query = `SELECT 1 FROM connection_instances WHERE kind = $1 AND name = $2`
		// nosemgrep: semgrep.unbounded-make-slice-capacity -- fixed 2-element query-arg slice, not a make() with user-controlled capacity
		args = []any{ref.ConnectionKind, ref.ConnectionName}
	case RefTargetCatalog:
		query, args = selectCatalogEntity, catalogEntityArgs(ref.EntityURN)
	default:
		return true, nil // an unknown type has no table to check
	}
	var one int
	switch err := s.db.QueryRowContext(ctx, query, args...).Scan(&one); {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("validating reference target: %w", err)
	default:
		return true, nil
	}
}

// selectCatalogEntity finds a catalog entity by its canonical reference, a
// definition by the slug its reference may use in place of the id, or a
// connection's schema document by its connection and filename.
const selectCatalogEntity = `
SELECT 1 FROM catalog_entities WHERE reference = $1 OR (kind = $2 AND slug = $3 AND $3 <> '')
UNION ALL
SELECT 1 FROM catalog_documents
WHERE $2 = 'schema_document' AND connection_kind = $4 AND connection_name = $5 AND filename = $3
LIMIT 1`

// catalogEntityArgs are selectCatalogEntity's arguments for a catalog
// reference: its canonical form, its kind and key, and its connection.
func catalogEntityArgs(reference string) []any {
	ref, err := catalog.ParseRef(reference)
	if err != nil {
		return []any{reference, "", "", "", ""}
	}
	return []any{ref.String(), string(ref.Kind), ref.Key, ref.ConnectionKind, ref.Connection}
}

// AddEntityRefs inserts the given references for a page (union semantics): a
// reference whose target already exists on the page is skipped. Each insert uses
// ON CONFLICT DO NOTHING against the per-type unique index, so the union is
// idempotent and race-safe (a concurrent duplicate is a no-op, not an error) and
// re-running a failed promotion is safe.
func (s *postgresStore) AddEntityRefs(ctx context.Context, pageID string, refs []EntityRef) error {
	if err := s.mayCite(ctx, pageID); err != nil {
		return err
	}
	refs, err := liveCitations(ctx, s.db, refs)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		if _, dup := seen[ref.identity()]; dup { // collapse duplicates within the batch
			continue
		}
		seen[ref.identity()] = struct{}{}
		if err := insertEntityRef(ctx, s.db, pageID, ref); err != nil {
			return err
		}
	}
	return nil
}

// mayCite refuses a change of the references of a project's page to who only
// reads the project, as a change of its text is refused. A caller who changes
// every project's pages costs no read.
func (s *postgresStore) mayCite(ctx context.Context, pageID string) error {
	if projectAccessFor(ctx).All {
		return nil
	}
	var projectID string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(project_id, '') FROM portal_knowledge_pages WHERE id = $1`, pageID).Scan(&projectID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotFound
	case err != nil:
		return fmt.Errorf("reading the page of the references: %w", err)
	case !MayChange(ctx, projectID):
		return ErrProjectReadOnly
	}
	return nil
}

// refConflictTarget returns the ON CONFLICT arbiter (matching the per-type
// partial unique index) so an insert of an already-present reference is a no-op.
func refConflictTarget(targetType string) string {
	switch targetType {
	case RefTargetAsset:
		return "(page_id, asset_id) WHERE asset_id IS NOT NULL"
	case RefTargetPrompt:
		return "(page_id, prompt_id) WHERE prompt_id IS NOT NULL"
	case RefTargetCollection:
		return "(page_id, collection_id) WHERE collection_id IS NOT NULL"
	case RefTargetKnowledgePage:
		return "(page_id, ref_page_id) WHERE ref_page_id IS NOT NULL"
	case RefTargetConnection:
		return "(page_id, connection_kind, connection_name) WHERE connection_kind IS NOT NULL"
	case RefTargetCatalog:
		return "(page_id, entity_urn) WHERE entity_urn IS NOT NULL"
	case RefTargetScript:
		return "(page_id, script_id) WHERE script_id IS NOT NULL"
	default:
		return ""
	}
}

// ReplaceEntityRefs sets a page's references to exactly the given set (clearing
// the rest), used to restore the prior references when a promotion is rolled back.
func (s *postgresStore) ReplaceEntityRefs(ctx context.Context, pageID string, refs []EntityRef) error {
	return s.replaceRefs(ctx, pageID, "", refs)
}

// ReplaceEntityRefsBySource sets the page's references of one source (for example
// the "manual" ones authored through the picker) to exactly the given set, while
// references of other sources (promoted, inline) are left untouched.
func (s *postgresStore) ReplaceEntityRefsBySource(ctx context.Context, pageID, source string, refs []EntityRef) error {
	return s.replaceRefs(ctx, pageID, source, refs)
}

// replaceRefs clears the page's references (all, or only the given source when
// non-empty) and inserts refs, in one transaction. The inserted rows are stamped
// with source when provided.
func (s *postgresStore) replaceRefs(ctx context.Context, pageID, source string, refs []EntityRef) error {
	if err := s.mayCite(ctx, pageID); err != nil {
		return err
	}
	refs, err := liveCitations(ctx, s.db, refs) // before the transaction, which holds a connection
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success

	del := `DELETE FROM knowledge_page_entity_refs WHERE page_id = $1`
	args := []any{pageID}
	if source != "" {
		del += ` AND source = $2`
		args = append(args, source)
	}
	if _, err := tx.ExecContext(ctx, del, args...); err != nil {
		return fmt.Errorf("clearing entity refs: %w", err)
	}
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		if ref.TargetType == RefTargetKnowledgePage {
			if ref.RefPageID, err = resolvePageKey(ctx, tx, ref.RefPageID); err != nil {
				return err
			}
		}
		if _, dup := seen[ref.identity()]; dup {
			continue
		}
		if source != "" {
			ref.Source = source
		}
		if err := insertEntityRef(ctx, tx, pageID, ref); err != nil {
			return err
		}
		seen[ref.identity()] = struct{}{}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// rowQueryer is satisfied by both *sql.DB and *sql.Tx.
type rowQueryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// pageIDForKey resolves an mcp:knowledge_page: key to the page's row id: the
// row with that id, else the live page with that slug, the order the portal
// and fetch open a page in (#1696). A slug is the only handle shipped text can
// cite a built-in page by, since a built-in page's id is generated per
// deployment, so a citation by slug that was stored as written named no row
// and was dropped, or failed the whole write on the foreign key (#2200).
func pageIDForKey(ctx context.Context, q rowQueryer, key string) (id string, ok bool, err error) {
	const query = `SELECT id FROM portal_knowledge_pages
		WHERE id = $1 OR (slug = $1 AND deleted_at IS NULL)
		ORDER BY id = $1 DESC LIMIT 1`
	switch scanErr := q.QueryRowContext(ctx, query, key).Scan(&id); {
	case errors.Is(scanErr, sql.ErrNoRows):
		return "", false, nil
	case scanErr != nil:
		return "", false, fmt.Errorf("resolving knowledge page reference: %w", scanErr)
	default:
		return id, true, nil
	}
}

// resolvePageKey is pageIDForKey for a write: the resolved id, or the key as
// given when it names no page, so the foreign key reports the miss as it
// does for every other target.
func resolvePageKey(ctx context.Context, q rowQueryer, key string) (string, error) {
	id, ok, err := pageIDForKey(ctx, q, key)
	if err != nil || !ok {
		return key, err
	}
	return id, nil
}

// execer is satisfied by both *sql.DB and *sql.Tx so insertEntityRef serves the
// union (DB) and replace (Tx) paths.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertEntityRef(ctx context.Context, e execer, pageID string, ref EntityRef) error {
	id := ref.ID
	if id == "" {
		id = NewRefID()
	}
	source := ref.Source
	if source == "" {
		source = RefSourcePromoted
	}
	query := `
		INSERT INTO knowledge_page_entity_refs
		(id, page_id, target_type, asset_id, prompt_id, collection_id, ref_page_id,
		 connection_kind, connection_name, entity_urn, script_id, source, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
	`
	if target := refConflictTarget(ref.TargetType); target != "" {
		query += " ON CONFLICT " + target + " DO NOTHING"
	}
	_, err := e.ExecContext(ctx, query,
		id, pageID, ref.TargetType,
		nullRefString(ref.AssetID), nullRefString(ref.PromptID), nullRefString(ref.CollectionID), nullRefString(ref.RefPageID),
		nullRefString(ref.ConnectionKind), nullRefString(ref.ConnectionName), nullRefString(ref.EntityURN),
		nullRefString(ref.ScriptID), source, ref.CreatedBy,
	)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && string(pqErr.Code) == pgForeignKeyViolation {
			return fmt.Errorf("reference %q: %w", ref.identity(), ErrRefTargetNotFound)
		}
		return fmt.Errorf("inserting entity ref: %w", err)
	}
	return nil
}

func scanEntityRef(rows *sql.Rows) (EntityRef, error) {
	var r EntityRef
	var assetID, promptID, collectionID, refPageID, connKind, connName, urn, scriptID sql.NullString
	if err := rows.Scan(
		&r.ID, &r.PageID, &r.TargetType, &assetID, &promptID, &collectionID, &refPageID,
		&connKind, &connName, &urn, &scriptID, &r.Source, &r.CreatedBy, &r.CreatedAt,
	); err != nil {
		return r, fmt.Errorf("scanning entity ref row: %w", err)
	}
	r.AssetID = assetID.String
	r.PromptID = promptID.String
	r.CollectionID = collectionID.String
	r.RefPageID = refPageID.String
	r.ConnectionKind = connKind.String
	r.ConnectionName = connName.String
	r.EntityURN = urn.String
	r.ScriptID = scriptID.String
	return r, nil
}

// nullRefString maps an empty string to a SQL NULL so an unset 1-of-N target
// column is NULL (which the exactly-one CHECK and the partial unique indexes
// require), not an empty string.
func nullRefString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}
