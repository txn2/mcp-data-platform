// Package graph serves how knowledge pages, tables, assets, automations and
// prompts are linked (#3335, #3618): the whole network at once, and one item
// found by its name.
//
// A link goes from what refers, reads or makes to what it refers to, reads or
// makes. An item the caller cannot open is never named: it is only counted for
// the items next to it.
package graph

import (
	"context"
	"fmt"
)

// How one item is linked to another.
const (
	InText    = "text"      // a page refers to it in its text
	ByHand    = "hand"      // a page was given it as a reference
	ByInsight = "insight"   // a page has it from an applied insight
	Reads     = "reads"     // an asset, a file or an automation reads a table
	MadeFrom  = "made_from" // a table is made from another table or a file
	Makes     = "makes"     // an automation makes an asset or a file
	Uses      = "uses"      // a prompt is given it
	Contains  = "contains"  // a collection has the asset
)

// link is one stored connection between two references.
type link struct{ from, to, how string }

// maxLinks bounds the links that are read.
const maxLinks = 20000

// The last part of a table's path and of the name a statement has for it, which
// the two always share. It finds the few that can match in a large catalog.
const (
	lastOfPath   = `substring(lower(path) from '[^.]*$')`
	lastOfTarget = `substring(lower(target) from '[^.]*$')`
)

// selectLinks reads every link, those of knowledge pages first. A definition is
// linked under the reference it has now, also by a page that names its key, or
// what it was called before. An asset reads the table a statement named with
// its schema; a bare name could be any of several tables and is no link.
const selectLinks = `
WITH named AS (
	SELECT DISTINCT ON (was) was, reference FROM (
		SELECT f.reference AS was, e.reference, 0 AS rank FROM catalog_former_keys f JOIN catalog_entities e ON e.id = f.entity_id
		UNION ALL SELECT 'mcp:' || f.kind || ':' || f.key, e.reference, 0 FROM catalog_former_keys f JOIN catalog_entities e ON e.id = f.entity_id
		UNION ALL SELECT 'mcp:' || kind || ':' || slug, reference, 1 FROM catalog_entities WHERE slug <> ''
	) n WHERE was <> reference ORDER BY was, rank, reference
), tables AS (
	SELECT reference, lower(connection_name) AS connection, '.' || lower(path) AS path, ` + lastOfPath + ` AS last FROM catalog_entities
	WHERE kind = 'dataset'
), sources AS (
	SELECT asset_id, lower(connection) AS connection, '.' || target AS target, ` + lastOfTarget + ` AS last FROM portal_asset_sources
	WHERE kind = 'sql' AND strpos(target, '.') > 0
), arms AS (
	SELECT 'mcp:knowledge_page:' || r.page_id AS src,
		CASE r.target_type WHEN 'asset' THEN 'mcp:asset:' || r.asset_id WHEN 'collection' THEN 'mcp:collection:' || r.collection_id
			WHEN 'prompt' THEN 'mcp:prompt:' || r.prompt_id WHEN 'script' THEN 'mcp:script:' || r.script_id
			WHEN 'knowledge_page' THEN 'mcp:knowledge_page:' || r.ref_page_id
			WHEN 'connection' THEN 'mcp:connection:(' || r.connection_kind || ',' || r.connection_name || ')'
			ELSE COALESCE(n.reference, r.entity_urn) END AS tgt,
		CASE r.source WHEN 'inline' THEN 'text' WHEN 'manual' THEN 'hand' ELSE 'insight' END AS how, 0 AS rank
	FROM knowledge_page_entity_refs r JOIN portal_knowledge_pages p ON p.id = r.page_id AND p.deleted_at IS NULL AND p.work_kind IS NULL
	LEFT JOIN named n ON n.was = r.entity_urn
	UNION ALL
	SELECT 'mcp:script:' || c.producer_id, 'mcp:' || c.target_kind || ':' || c.target_id, 'makes', 1 FROM content_producers c
	WHERE c.producer_kind = 'script' AND c.target_kind IN ('asset', 'resource', 'collection')
	UNION ALL
	SELECT target_ref, source_ref, CASE WHEN target_ref LIKE 'mcp:dataset:%' THEN 'made_from' ELSE 'reads' END, 1 FROM catalog_lineage
	UNION ALL
	SELECT writer_ref, source_ref, 'reads', 1 FROM catalog_lineage WHERE writer_kind = 'script' AND writer_ref <> ''
	UNION ALL
	SELECT 'mcp:asset:' || s.asset_id, t.reference, 'reads', 1 FROM sources s
	JOIN tables t ON t.connection = s.connection AND t.last = s.last AND right(t.path, length(s.target)) = s.target
	UNION ALL
	SELECT 'mcp:prompt:' || prompt_id, script_ref, 'uses', 1 FROM prompt_script_attachments
	UNION ALL
	SELECT 'mcp:prompt:' || prompt_id, 'mcp:resource:' || resource_id, 'uses', 1 FROM prompt_resource_attachments
	UNION ALL
	SELECT 'mcp:collection:' || s.collection_id, 'mcp:asset:' || i.asset_id, 'contains', 1 FROM portal_collection_items i
	JOIN portal_collection_sections s ON s.id = i.section_id JOIN portal_collections c ON c.id = s.collection_id AND c.deleted_at IS NULL
)
SELECT src, tgt, how FROM arms WHERE src <> tgt
GROUP BY src, tgt, how ORDER BY MIN(rank), src, tgt, how LIMIT $1`

// links reads the links between all items, and reports whether there are more.
func (s *Store) links(ctx context.Context) ([]link, bool, error) {
	rows, err := s.DB.QueryContext(ctx, selectLinks, maxLinks+1)
	if err != nil {
		return nil, false, fmt.Errorf("reading what is linked: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []link{}
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.from, &l.to, &l.how); err != nil {
			return nil, false, fmt.Errorf("reading what is linked: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("reading what is linked: %w", err)
	}
	if len(out) > maxLinks {
		return out[:maxLinks], true, nil
	}
	return out, false, nil
}
