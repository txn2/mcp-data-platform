package memory

import "encoding/json"

// memoryManageSchema is the JSON Schema for the memory_manage tool input.
var memoryManageSchema = json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "command": {
      "type": "string",
      "enum": ["update", "forget", "list", "review_stale", "review_duplicates", "consolidate"],
      "description": "Operation: update, forget, list, review_stale, review_duplicates, consolidate. Call without a command to see available commands. To CREATE memory or knowledge, use memory_capture."
    },
    "content": {
      "type": "string",
      "description": "Replacement memory content for 'update'. Min 10, max 4000 characters. Supports markdown: use backticks for column/table names, bullet lists for multi-point observations, code blocks for SQL."
    },
    "id": {
      "type": "string",
      "description": "Memory record ID. Required for 'update' and 'forget'; for 'consolidate' it is the record to KEEP."
    },
    "duplicate_id": {
      "type": "string",
      "description": "For 'consolidate': the duplicate record the kept record supersedes."
    },
    "dimension": {
      "type": "string",
      "description": "LOCOMO dimension: knowledge, event, entity, relationship, preference. Defaults to 'knowledge'."
    },
    "category": {
      "type": "string",
      "description": "Category: correction, business_context, data_quality, usage_guidance, relationship, enhancement, general."
    },
    "confidence": {
      "type": "string",
      "description": "Confidence level: high, medium, low. Defaults to 'medium'."
    },
    "metadata": {
      "type": "object",
      "description": "Arbitrary metadata (e.g., suggested_actions, superseded_by). The review status and the names and times of a review are the platform's and are left out."
    },
    "filter_dimension": {
      "type": "string",
      "description": "Filter by dimension for 'list'."
    },
    "filter_category": {
      "type": "string",
      "description": "Filter by category for 'list'."
    },
    "filter_status": {
      "type": "string",
      "description": "Filter by status for 'list'. Default: 'active'."
    },
    "filter_entity_urn": {
      "type": "string",
      "description": "Filter by entity URN for 'list'."
    },
    "limit": {
      "type": "integer",
      "description": "Page size for 'list' (default 20, max 100). Also caps the number of pairs 'review_duplicates' returns; that response may hold fewer when the output byte budget is hit (more_pairs=true), so consolidate the shown pairs and re-run to surface the rest."
    },
    "offset": {
      "type": "integer",
      "description": "Offset for pagination in 'list'. Not used by 'review_duplicates', which shows the current highest-similarity pairs and is paged by consolidate-and-re-run."
    }
  }
}`)
