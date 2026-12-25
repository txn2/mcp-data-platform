package knowledge

import (
	"encoding/json"
	"fmt"
	"maps"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// withPageEdits adds the shared anchored-edit grammar to the page payload
// (#2917), so an edit reads the same here as on every tool that takes one. It
// panics on a schema it cannot read, a build-time authoring error.
func withPageEdits(base json.RawMessage) json.RawMessage {
	var schema struct {
		Type                 string                     `json:"type"`
		Required             []string                   `json:"required"`
		AdditionalProperties bool                       `json:"additionalProperties"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	var page map[string]any
	if err := json.Unmarshal(base, &schema); err != nil {
		panic(fmt.Sprintf("knowledge: apply_knowledge schema is not valid JSON: %v", err))
	}
	if err := json.Unmarshal(schema.Properties["page"], &page); err != nil {
		panic(fmt.Sprintf("knowledge: apply_knowledge page schema is not valid JSON: %v", err))
	}
	props, _ := page["properties"].(map[string]any)
	shared := textpatch.PropertiesMap()
	for _, name := range []string{"edits", "base_version"} {
		props[name] = shared[name]
	}
	schema.Properties["page"], _ = json.Marshal(page) // decoded from JSON above
	schema.Properties["changes"] = withChangeEdits(schema.Properties["changes"], shared["edits"])
	schema.Properties["targets"] = targetsSchema(schema.Properties["changes"], schema.Properties["page"])
	merged, _ := json.Marshal(schema)
	return merged
}

// targetsNote is what a list of targets is (#3573).
const targetsNote = "Several places written by one apply, in place of entity_urn with changes and of page: at most 20, each " +
	"either entity_urn with its changes or a page, with the same fields as the parameters of those names. All are checked, then " +
	"written together or not at all, and a refusal names each target at fault. Send it once to be shown what changes in every " +
	"target, then again with confirm: true and the confirmation it answered. insight_ids belongs to the whole list. One changeset " +
	"records it, and one rollback restores all of it. A page may cite another page of the list by its slug in references. " +
	"Not in a list: agent instructions, add_prompt, and a glossary term the catalog does not hold yet."

// targetsSchema is the list of places, each built from the parameters one
// place takes, whose descriptions are not repeated.
func targetsSchema(changes, page json.RawMessage) json.RawMessage {
	const kind = "type"
	out, _ := json.Marshal(map[string]any{
		kind:          "array",
		"description": targetsNote,
		"items": map[string]any{
			kind:                   "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"entity_urn": map[string]any{kind: "string"},
				"changes":    withoutNotes(changes),
				"page":       withoutNotes(page),
			},
		},
	})
	return out
}

// withoutNotes is a schema with every description of a field left out.
func withoutNotes(raw json.RawMessage) any {
	var schema any
	_ = json.Unmarshal(raw, &schema) // built above from JSON
	return dropNotes(schema)
}

func dropNotes(v any) any {
	switch node := v.(type) {
	case map[string]any:
		if _, isText := node["description"].(string); isText {
			delete(node, "description")
		}
		for k, child := range node {
			node[k] = dropNotes(child)
		}
	case []any:
		for i, child := range node {
			node[i] = dropNotes(child)
		}
	}
	return v
}

// changeEditsNote is what an edit list means on a change (#2984).
const changeEditsNote = "update_description only, in place of detail: anchored edits to the current description, " +
	"the grammar knowledge pages take. An anchor that matches nothing or more than once refuses the whole apply."

// withChangeEdits gives a change the anchored-edit list textpatch defines,
// described for a change's description.
func withChangeEdits(changes json.RawMessage, edits any) json.RawMessage {
	var list map[string]any
	if err := json.Unmarshal(changes, &list); err != nil {
		panic(fmt.Sprintf("knowledge: apply_knowledge changes schema is not valid JSON: %v", err))
	}
	items, _ := list["items"].(map[string]any)
	props, _ := items["properties"].(map[string]any)
	shared, _ := edits.(map[string]any)
	prop := maps.Clone(shared)
	prop["description"] = changeEditsNote
	props["edits"] = prop
	out, _ := json.Marshal(list) // decoded from JSON above
	return out
}

// applyKnowledgeSchema is the JSON Schema for the apply_knowledge tool input.
// Enum constraints are omitted; server-side validation produces descriptive errors.
var applyKnowledgeSchema = withPageEdits(json.RawMessage(`{
  "type": "object",
  "required": ["action"],
  "additionalProperties": false,
  "properties": {
    "action": {
      "type": "string",
      "description": "The action to perform. Valid values: bulk_review, review, synthesize, apply, approve, reject, supersede, rollback, list_changesets, bulk_untag. supersede retires insights that are pending or applied (insight_ids, optional superseded_by and review_notes): an applied fact that went out of date leaves search, its fetch says superseded and names the replacement, and the changeset it produced stays applied with its text, which rollback still undoes. To see the whole review queue, call bulk_review with itemize:true (the search tool is relevance-ranked and cannot list it completely). bulk_untag removes a tag (tag_urn) from every entity that carries it."
    },
    "itemize": {
      "type": "boolean",
      "description": "With action=bulk_review, also return the pending insights themselves: each is the full insight record (id, captured_by, session_id, persona, category, confidence, status, sink_class, entity_urns, related_columns, created_at and the full insight_text body, so a review pass needs no per-insight fetch), with the suggested_actions array replaced by suggested_actions_count to keep the listing bounded: pass insight_ids to read the actions themselves (fetch answers only for your own insights and applied ones). Windowed by offset/limit. This is how you enumerate the global review queue. A page is additionally capped by a byte budget so the response stays under the output limit: when page_size_capped is true the page returned fewer than limit insights, page on with next_offset. by_entity is likewise capped (by_entity_truncated flags the cut; each insight still carries its full entity_urns)."
    },
    "omit_candidate_pages": {
      "type": "boolean",
      "description": "With an itemized bulk_review, leave each insight's candidate_pages and the answer's sections out, so a page holds more insights. Default false."
    },
    "limit": {
      "type": "integer",
      "description": "Page size for itemized bulk_review (default 20, max 100)."
    },
    "offset": {
      "type": "integer",
      "description": "Page start for itemized bulk_review; pass the next_offset from the previous response to continue paging."
    },
    "entity_urn": {
      "type": "string",
      "description": "The catalog entity (required for review, synthesize, apply, list_changesets; optional for rollback to check the changeset belongs to this entity): mcp:dataset:(kind,connection,path), mcp:column:(kind,connection,path,column), mcp:glossary_term:<id>, mcp:glossary_node:<id>, mcp:domain:<id>, mcp:data_product:<id> or mcp:tag:<name>. list_changesets also takes a knowledge page (mcp:knowledge_page:<id or slug>), and returns a changeset of several targets for each of them."
    },
    "changeset_id": {
      "type": "string",
      "description": "Changeset to revert (required for rollback action). Obtain it from a prior apply response or the list_changesets action."
    },
    "tag_urn": {
      "type": "string",
      "description": "The tag to remove from every dataset and column that carries it (required for bulk_untag): a tag name or mcp:tag:<name>. One call removes it from up to 500 entities in one transaction and records one changeset that action=rollback undoes; when more carry it the response is truncated and a second call clears the rest. When confirmation is enabled it first returns the affected count and requires confirm: true. To describe the tag itself instead, apply update_description with entity_urn mcp:tag:<name>."
    },
    "insight_ids": {
      "type": "array",
      "description": "Insight IDs to operate on. Required for approve, reject and supersede. On bulk_review, returns those pending insights in full, suggested_actions included, in place of the queue; not_pending lists each other id with its status, or not_found. On apply, pass the source insight IDs you are promoting so the resulting changeset is linked to them and those insights are marked applied: this closes the review loop, so the queue reflects what is live and the same insight is not re-reviewed. An apply without insight_ids still writes the changes but leaves the source insights in their prior (approved/pending) state.",
      "items": {"type": "string"},
      "maxItems": 50
    },
    "changes": {
      "type": "array",
      "description": "Changes to apply (required for apply action)",
      "items": {
        "type": "object",
        "required": ["change_type", "target"],
        "properties": {
          "base_version": {
            "type": "integer",
            "description": "update_description only: the description version the edits were composed against. A description written since refuses the apply, naming the current version."
          },
          "change_type": {
            "type": "string",
            "description": "Type of catalog change. Valid values: update_description, add_tag, remove_tag, add_glossary_term, flag_quality_issue, add_documentation, add_curated_query, set_structured_property, remove_structured_property, raise_incident, resolve_incident, add_context_document, update_context_document, remove_context_document, add_prompt, delete_tag, set_custom_property, remove_custom_property. A dataset and its columns carry every kind of curation; curated queries, incidents and context documents are dataset-only; a glossary term, glossary node, domain, data product or tag carries a description, owners, custom properties and documentation links. update_description, add_tag, remove_tag and add_glossary_term apply to a column with target 'column:<name>'. add_glossary_term names an existing term (mcp:glossary_term:<id>, or its name) and creates a term the catalog does not hold yet. delete_tag takes the tag entity_urn names (mcp:tag:<name>) off every dataset and column carrying it. flag_quality_issue sets the QualityIssue tag and, with a detail, opens an incident. The changes of one apply are written together or not at all, and every apply except one that creates a prompt is undone by action=rollback. add_prompt creates a platform prompt (target=name, detail=content)."
          },
          "target": {
            "type": "string",
            "description": "Where to apply the change. 'column:<name>' addresses a column of the dataset for update_description, add_tag, remove_tag and add_glossary_term. For add_documentation, this is the URL. For set_structured_property/remove_structured_property, this is the property name. For set_custom_property/remove_custom_property, this is the custom property key. For raise_incident, this is the incident title. For resolve_incident, this is the incident id an earlier apply reported in created_ids. For add_context_document, this is the document title. For update_context_document/remove_context_document, this is the document id. For add_prompt, this is the prompt name. Leave empty for entity-level updates"
          },
          "detail": {
            "type": "string",
            "description": "The content for the change: description text, tag name/URN, glossary term name/URN, quality issue description, documentation link description, query name (for add_curated_query), property value or JSON array (for set_structured_property), the customProperties value (for set_custom_property), removal reason (for remove_structured_property), optional description (for raise_incident), resolution message (for resolve_incident), or document content (for add_context_document/update_context_document)"
          },
          "query_sql": {
            "type": "string",
            "description": "SQL statement (required for add_curated_query). For update_context_document, this is the new title"
          },
          "query_description": {
            "type": "string",
            "description": "Optional description for add_curated_query. For add_context_document/update_context_document, this is the document category"
          }
        }
      },
      "maxItems": 20
    },
    "confirm": {
      "type": "boolean",
      "description": "Set to true to confirm the apply or rollback action when confirmation is required"
    },
    "confirmation": {
      "type": "string",
      "description": "With targets and confirm: true, the confirmation the same list answered when it was shown. It holds for exactly that list; another list, or a target written since, is shown again."
    },
    "review_notes": {
      "type": "string",
      "description": "Notes for approve, reject and supersede actions"
    },
    "version": {
      "type": "string",
      "description": "For approve, reject and supersede of one insight: the version you read, as bulk_review returns it on the insight. When the insight was changed or decided since, nothing is written and errors says who changed it: read it again, then decide. Optional; without it nothing is compared."
    },
    "superseded_by": {
      "type": "string",
      "description": "For supersede: what replaced the insights, as a reference to another insight (mcp:insight:<id>) or a knowledge page (mcp:knowledge_page:<id>). It must exist. Optional."
    },
    "sink": {
      "type": "string",
      "description": "Apply target for the apply action: 'catalog' (default) writes the 'changes' to the platform catalog entity; 'knowledge_page' promotes the insight(s) to a canonical portal knowledge page using the 'page' object; 'agent_instructions' promotes a durable operating rule for THIS deployment into its customized agent instructions using the 'instructions' object. The destination is your choice here, not frozen at capture: prefer catalog when the insight is anchored to a specific dataset/column (it carries entity_urns), a knowledge page when it is broader business or domain knowledge, and agent_instructions only when every future session on this deployment must know it before it does anything (which query engine holds what, an engine-specific gotcha, a hard prohibition). The capture-time sink-class is a non-binding hint."
    },
    "instructions": {
      "type": "object",
      "description": "Payload for sink=agent_instructions: a rule promoted into the deployment's CUSTOMIZED agent-instruction layer, the text composed beneath the platform's own baseline and read by every session on this deployment in its first response. The section is the find-or-create key, so a second promotion of the same section rewrites that section and leaves every other one byte-identical. The promotion is recorded as a changeset (target_urn 'ai:<section>') and rolls back through action=rollback. This layer is a short set of hard rules, not a knowledge base: it is byte-bounded, a body longer than the inline rule limit is written to a knowledge page automatically and the section keeps one index entry pointing at it, and a promotion naming a tool this deployment does not register is refused.",
      "properties": {
        "section": {"type": "string", "description": "Heading the rule lives under, and the find-or-create key (required). One line, no '#'."},
        "body": {"type": "string", "description": "The rule text (required). Keep it to what a session must know before it acts; a longer body is diverted to a knowledge page and indexed from the section."},
        "slug": {"type": "string", "description": "Slug for the knowledge page a diverted body lands on. Defaults to a slug derived from the section."},
        "title": {"type": "string", "description": "Title for the knowledge page a diverted body lands on. Defaults to the section."},
        "summary": {"type": "string", "description": "One line saying what reading the page answers. It becomes the index entry the instructions keep, so write it as guidance rather than a label."},
        "tags": {"type": "array", "items": {"type": "string"}, "description": "Tags for the knowledge page a diverted body lands on; the origin sink-class is added automatically."},
        "references": {"type": "array", "maxItems": 50, "items": {"type": "string"}, "description": "Entity references to attach to the knowledge page a diverted body lands on, in the same forms page.references accepts."}
      }
    },
    "page": {
      "type": "object",
      "description": "Curated page payload for sink=knowledge_page. To change part of a page that exists, send id and edits (nothing else is needed): fields not sent keep their values. Otherwise send slug, title and body: the page is found-or-created by slug (so repeated promotions on the same slug consolidate into one living page), and the promotion is recorded as a changeset that can be rolled back.",
      "properties": {
        "id": {"type": "string", "description": "An existing page to change, by id, slug or mcp:knowledge_page reference. Send the fields to change; the rest keep their values."},
        "slug": {"type": "string", "description": "Stable topic slug; find-or-create key (required unless id names the page)"},
        "title": {"type": "string", "description": "Page title (required unless id names the page)"},
        "summary": {"type": "string", "description": "One-line summary (optional)"},
        "body": {"type": "string", "description": "Markdown body (required unless id names the page). Every persona reads it, including those that cannot query the sources it was written from: state facts about the data (meaning, method, traps, definitions), never figures or row values, and keep a number only when it is a stable definition (a divisor, a code, a threshold)."},
        "tags": {"type": "array", "items": {"type": "string"}, "description": "Tags; the origin sink-class is added automatically so operational rules stay filterable"},
        "references": {"type": "array", "maxItems": 50, "items": {"type": "string"}, "description": "Optional entity references to attach to the page, independent of the body text: each a self-validating reference string (mcp:asset:<id>, mcp:prompt:<uuid>, mcp:collection:<id>, mcp:knowledge_page:<id or slug>, mcp:connection:(kind,name), mcp:script:<uuid>, or a catalog entity such as mcp:dataset:(kind,connection,path)). Each reference is existence-checked; a reference to a missing entity rejects the apply. The per-user forms (mcp:memory:<id>, mcp:insight:<id>) are fetchable but NOT citable here: they are private to their owner, so a shared-page citation would resolve for no one else and is rejected with a clear error (promote an insight to the catalog and cite the catalog entity's mcp: reference instead). A managed script is citable: a page that says which script maintains a dataset cites it here, and the citation shows to the script's owner and administrators while other readers read the page without it. Max 50. Use this for reliable citation rather than relying on body formatting. References also written inline in the body (plain text or markdown link, not in backticks) are picked up automatically. Cite other knowledge pages (mcp:knowledge_page:<id>) to build a navigable graph: prefer several focused, cross-linked pages over one large page, with a thin index page that links to the focused ones."},
        "force_new": {"type": "boolean", "description": "Override the create-time duplicate gate. When the slug does not yet exist but the content is highly similar to an existing page, the apply is rejected and the candidate pages are returned (so you can re-apply against a candidate's slug to update it). Set force_new: true only after deciding the new page is genuinely distinct; it is a deliberate, auditable choice, separate from confirm."}
      }
    }
  }
}`))
