// Package graph serves how knowledge pages, tables, assets, automations and
// prompts are connected (#3335): what is around one item, everything at once,
// the way between two items, and one item found by its name.
//
// A link is drawn from what refers, reads or makes to what it refers to, reads
// or makes. An item the caller cannot open is never named: it is counted for
// the items next to it, and no way leads through it.
package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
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
)

// link is one stored connection between two references.
type link struct{ from, to, how string }

// maxLinks bounds the links read for one step.
const maxLinks = 6000

// frontier is a set of references by what they are stored as.
type frontier struct {
	pages, assets, collections, resources, prompts, scripts []string
	// refs are all of them as references.
	refs []string
}

func split(refs []string) frontier {
	f := frontier{refs: refs}
	for _, ref := range refs {
		for prefix, into := range map[string]*[]string{
			refscheme.KnowledgePage: &f.pages, refscheme.Asset: &f.assets, refscheme.Collection: &f.collections,
			refscheme.Resource: &f.resources, refscheme.Prompt: &f.prompts, refscheme.Script: &f.scripts,
		} {
			if id, ok := strings.CutPrefix(ref, prefix); ok {
				*into = append(*into, id)
			}
		}
	}
	f.prompts, f.scripts = uuids(f.prompts), uuids(f.scripts)
	return f
}

// uuids leaves out what is no id of a prompt or an automation.
func uuids(in []string) []string {
	out := []string{}
	for _, s := range in {
		if _, err := uuid.Parse(s); err == nil {
			out = append(out, s)
		}
	}
	return out
}

// Which links of an item are read.
const (
	outward = "out"
	inward  = "in"
	both    = "both"
)

// The last part of a table's path and of the name a statement has for it, which
// the two always share. It finds the few that can match
// in a large catalog.
const (
	lastOfPath   = `substring(lower(path) from '[^.]*$')`
	lastOfTarget = `substring(lower(target) from '[^.]*$')`
)

// selectLinks reads the links that start ($1 is not "in") or end ($1 is not
// "out") at the items in $2 to $8. $9 narrows them to those between items of a
// set. A definition is linked under the reference it has now, also by a page
// that names its key, or what it was called before. An asset reads the table a statement named
// with its schema; a bare name could be any of several tables and is no link.
const selectLinks = `
WITH defs AS (
	SELECT reference FROM unnest($8::text[]) reference
	UNION SELECT 'mcp:' || e.kind || ':' || e.slug FROM catalog_entities e WHERE e.reference = ANY($8) AND e.slug <> ''
	UNION SELECT unnest(ARRAY[f.reference, 'mcp:' || f.kind || ':' || f.key]) FROM catalog_former_keys f JOIN catalog_entities e ON e.id = f.entity_id
		WHERE e.reference = ANY($8)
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
			ELSE COALESCE((SELECT e.reference FROM catalog_former_keys f JOIN catalog_entities e ON e.id = f.entity_id
				WHERE (f.reference = r.entity_urn OR (f.kind = split_part(r.entity_urn, ':', 2) AND f.key = split_part(r.entity_urn, ':', 3)))
					AND e.reference <> r.entity_urn LIMIT 1),
				(SELECT e.reference FROM catalog_entities e WHERE e.slug <> '' AND e.kind = split_part(r.entity_urn, ':', 2)
					AND e.slug = split_part(r.entity_urn, ':', 3) LIMIT 1), r.entity_urn) END AS tgt,
		CASE r.source WHEN 'inline' THEN 'text' WHEN 'manual' THEN 'hand' ELSE 'insight' END AS how
	FROM knowledge_page_entity_refs r JOIN portal_knowledge_pages p ON p.id = r.page_id AND p.deleted_at IS NULL AND p.work_kind IS NULL
	WHERE ($1 <> 'in' AND r.page_id = ANY($2)) OR ($1 <> 'out' AND (r.ref_page_id = ANY($2) OR r.asset_id = ANY($3) OR r.collection_id = ANY($4)
		OR r.prompt_id = ANY($6::uuid[]) OR r.script_id = ANY($7::text[]::uuid[]) OR r.entity_urn IN (SELECT reference FROM defs)
		OR (r.target_type = 'connection' AND 'mcp:connection:(' || r.connection_kind || ',' || r.connection_name || ')' = ANY($8))))
	UNION ALL
	SELECT 'mcp:script:' || c.producer_id, 'mcp:' || c.target_kind || ':' || c.target_id, 'makes' FROM content_producers c
	WHERE c.producer_kind = 'script' AND c.target_kind IN ('asset', 'resource', 'collection') AND (($1 <> 'in' AND c.producer_id = ANY($7::text[]))
		OR ($1 <> 'out' AND ((c.target_kind = 'asset' AND c.target_id = ANY($3)) OR (c.target_kind = 'collection' AND c.target_id = ANY($4))
			OR (c.target_kind = 'resource' AND c.target_id = ANY($5)))))
	UNION ALL
	SELECT l.target_ref, l.source_ref, CASE WHEN l.target_ref LIKE 'mcp:dataset:%' THEN 'made_from' ELSE 'reads' END FROM catalog_lineage l
	WHERE ($1 <> 'in' AND l.target_ref = ANY($8)) OR ($1 <> 'out' AND l.source_ref = ANY($8))
	UNION ALL
	SELECT l.writer_ref, l.source_ref, 'reads' FROM catalog_lineage l
	WHERE l.writer_kind = 'script' AND (($1 <> 'in' AND l.writer_ref = ANY($8)) OR ($1 <> 'out' AND l.source_ref = ANY($8)))
	UNION ALL
	SELECT 'mcp:asset:' || s.asset_id, t.reference, 'reads' FROM sources s
	JOIN tables t ON t.connection = s.connection AND t.last = s.last AND right(t.path, length(s.target)) = s.target
	WHERE $1 <> 'in' AND s.asset_id = ANY($3)
	UNION ALL
	SELECT 'mcp:asset:' || s.asset_id, t.reference, 'reads' FROM tables t
	JOIN sources s ON t.connection = s.connection AND t.last = s.last AND right(t.path, length(s.target)) = s.target
	WHERE $1 <> 'out' AND t.reference = ANY($8)
	UNION ALL
	SELECT 'mcp:prompt:' || a.prompt_id, a.script_ref, 'uses' FROM prompt_script_attachments a
	WHERE ($1 <> 'in' AND a.prompt_id = ANY($6::uuid[])) OR ($1 <> 'out' AND a.script_ref = ANY($8))
	UNION ALL
	SELECT 'mcp:prompt:' || a.prompt_id, 'mcp:resource:' || a.resource_id, 'uses' FROM prompt_resource_attachments a
	WHERE ($1 <> 'in' AND a.prompt_id = ANY($6::uuid[])) OR ($1 <> 'out' AND a.resource_id = ANY($5))
)
SELECT DISTINCT src, tgt, how FROM arms
WHERE src <> tgt AND ($9::text[] IS NULL OR (src = ANY($9) AND tgt = ANY($9)))
ORDER BY src, tgt, how LIMIT $10`

// links reads the links of refs in one direction or both, only those within a
// set when one is given, and reports whether there were more.
func (s *Store) links(ctx context.Context, direction string, refs, within []string) ([]link, bool, error) {
	f := split(refs)
	var only any
	if within != nil {
		only = pq.Array(within)
	}
	rows, err := s.DB.QueryContext(ctx, selectLinks, direction, pq.Array(f.pages), pq.Array(f.assets), pq.Array(f.collections),
		pq.Array(f.resources), pq.Array(f.prompts), pq.Array(f.scripts), pq.Array(f.refs), only, maxLinks+1)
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
