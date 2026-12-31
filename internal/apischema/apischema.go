// Package apischema is the JSON Schema of the api gateway's tool inputs
// (api_discover, api_invoke_endpoint and api_export), and the paginate block
// the last two share.
package apischema

import (
	"encoding/json"

	"github.com/txn2/mcp-data-platform/internal/exporttrunc"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Every api_* input schema below is closed at the top level
// ("additionalProperties": false), so a misnamed argument is refused by the
// tool boundary with an error naming the offending property instead of being
// dropped by the struct unmarshal. Nested maps stay open on purpose:
// query_params, headers, and body carry the UPSTREAM API's names, not ours.
//
// The platform-injected session_id argument is stripped from the arguments by
// the session resolver before the SDK validates them
// (middleware.SessionResolver, pkg/middleware/mcp_session_handle.go), so a
// closed schema does not conflict with it.

// Discover is the JSON Schema for the api_discover tool input.
var Discover = json.RawMessage(`{
  "type": "object",
  "required": ["connection"],
  "additionalProperties": false,
  "properties": {
    "connection": {
      "type": "string",
      "description": "Name of the registered API connection (kind=api). Required. Use list_connections to discover available connections."
    },
    "spec": {
      "type": "string",
      "description": "Optional component spec within the connection's catalog. Without operation_id, restricts the operations returned to this spec; with operation_id, disambiguates an id that more than one component spec defines. Values come from the specs level (the name field) or from the spec field on a returned operation. Pair with query to narrow to a section of a large catalog (e.g. spec=\"orders\" + query=\"refund\")."
    },
    "operation_id": {
      "type": "string",
      "description": "Optional. Return this one operation's parameters, request body, and per-status responses, ready for api_invoke_endpoint. Values come from the operation_id field on a returned operation."
    },
    "query": {
      "type": "string",
      "description": "Optional case-insensitive search across operation_id, path, summary, spec name, and tags. Under \"lexical\" ranking it is an AND filter: whitespace-separated tokens all have to appear, so \"gift list\" returns exactly the operations containing both \"gift\" and \"list\" in any of those fields. Under \"hybrid\" and \"semantic\" ranking those matches come first and up to five near neighbors by intent follow them, each row carrying a score and lexical_match, with matched_lexical and shown_semantic on the result saying where the matches ended. On a multi-spec catalog a query with no spec ranks operations across every spec. Empty returns the full list (capped by limit), unscored. Ignored with operation_id."
    },
    "limit": {
      "type": "integer",
      "minimum": 1,
      "maximum": 500,
      "description": "Optional cap on the number of operations returned. Defaults to 50. Pass a higher value when exploring large APIs."
    },
    "ranking": {
      "type": "string",
      "enum": ["lexical", "semantic", "hybrid"],
      "description": "Optional ranking algorithm for query. Defaults to \"hybrid\" whenever this connection has an embedding index available (the platform default), otherwise \"lexical\". \"hybrid\" blends embedding cosine similarity with per-token substring match: best for free-form intent queries that may also share path/tag vocabulary, and the recommended choice. \"semantic\" ranks by embedding cosine similarity only, which finds endpoints by intent (\"create order\" finds POST /v1/orders) even when no words overlap. \"lexical\" is a fast, deterministic per-token substring match with no embedding dependency; pass it explicitly to opt out of semantic ranking. semantic and hybrid require an embedding provider; if unavailable they fall back to lexical and a note explains the reason. Neither ranks the whole catalog into the answer: a non-lexical result is the operations that matched every token plus at most five scored neighbors, so a query that matches nothing returns those few or none at all rather than a page of unrelated operations."
    }
  }
}`)

// paginateSchemaProperty is the `paginate` block both api_invoke_endpoint
// and api_export take (issue #1535). One fragment spliced into both
// schemas, so the two tools cannot drift on the block they share.
const paginateSchemaProperty = `
    "paginate": {
      "type": "object",
      "required": ["items"],
      "additionalProperties": false,
      "description": "Walk every page of a paginated collection inside this one call and merge the array that items names from each page. How the next page is reached is decided per page from the response: an RFC 5988 Link rel=\"next\" header, @odata.nextLink, or a URL-valued next field is followed (pinned to the connection's host and re-checked against the route policy on every page); a next_cursor / nextCursor / next_page_token / nextPageToken / next value is sent back as the parameter cursor_param names; cursor_field names the response field to read instead when the API keeps its cursor anywhere else; with neither signal, page_param is advanced by page_step from its starting value until a page has no items. in says whether those parameters are in the query string or in the JSON request body. The walk stops at the first page with no next signal or no items, at max_pages, or at the byte cap, and reports pages_fetched, items_merged, and stopped_by (end, max_pages, max_bytes); pagination_note names a field that may lead to more pages and was not followed. A cursor that repeats the one just sent fails the call. A 429 or 503 with Retry-After pauses the walk for that interval and retries the page; any other failed page fails the call, naming the page. Omit to fetch one page and have its pagination signal reported without being followed.",
      "properties": {
        "items": {
          "type": "string",
          "description": "Key of the array merged across pages (data, items, results, value), a dotted path to a nested one (result.items), or \"$\" when the page body itself is the array. Required."
        },
        "cursor_param": {
          "type": "string",
          "description": "Parameter a body cursor is sent back as (cursor, page_token, starting_after). Required when the API pages by cursor and page_param is not named."
        },
        "cursor_field": {
          "type": "string",
          "description": "Response field the next page is read from, when it is not one of the top-level names above: a top-level name (continuation), or a dotted path to a nested one (paging.next.after). A cursor in it is sent back as cursor_param; a URL in it is followed. It alone decides the next page: the walk ends at the first page without it. Not together with page_param."
        },
        "page_param": {
          "type": "string",
          "description": "Parameter advanced when a page carries no next signal (page, offset). Its starting value must be in query_params or path's query, or in body with in \"body\"; the first page is requested exactly as given."
        },
        "page_step": {
          "type": "integer",
          "minimum": 1,
          "description": "What page_param is advanced by per page. Defaults to 1 (page numbers); set the page size for an offset parameter."
        },
        "in": {
          "type": "string",
          "enum": ["query", "body"],
          "description": "Where cursor_param and page_param are: \"query\" (the default), or \"body\" for an operation that pages by a field of its JSON request body, such as a POST search (page_param \"offset\", or a dotted name for a nested field, \"page.offset\"). body must then be a JSON object, or a string of one."
        },
        "max_pages": {
          "type": "integer",
          "minimum": 1,
          "maximum": 10000,
          "description": "Upper bound on pages walked. Defaults to 100. Reaching it is reported as stopped_by max_pages with the signal for the next page in pagination."
        }
      }
    }`

// selectSchemaProperty is the `select` parameter the same two tools take
// (#3014).
const selectSchemaProperty = `
    "select": {
      "type": "string",
      "description": "Optional JMESPath expression (jmespath.org), at most 4096 characters, applied on the server to the parsed response before anything is returned, cut or exported, so only the fields you name come back: \"entries[].{name: name, type: \\\".tag\\\", size: size}\". A name with characters other than letters, digits and _ is written in double quotes, text in single quotes ('open'), and a JSON value in backticks. With paginate it is applied to each page's whole body before the pages are merged, and must give a list. It applies to a 2xx JSON answer, or one read as an XML tree; any other body is an error, and an answer that is not a 2xx is returned as it is. An expression that does not parse is refused with nothing sent. A field no object of the response has is named in select_note, with the closest key it does have."
    },`

// hostSchemaProperty is the `host` parameter api_invoke_endpoint and
// api_export take (#3130).
const hostSchemaProperty = `
    "host": {
      "type": "string",
      "description": "Optional: one of the connection's additional hosts (list_connections shows them) to send the call to, with its authentication. Empty sends it to the base URL's host. A path written as a whole URL names its host instead. Any other host is refused."
    },`

// bodyRefSchemaProperty is the `body_ref` parameter api_invoke_endpoint and
// api_export take (#3201).
const bodyRefSchemaProperty = `
    "body_ref": {
      "type": "string",
      "description": "Optional: a stored file sent as the whole request body, in place of body: a resource or an asset by reference (mcp:resource:<id>, mcp:asset:<id>), or a resource by its address. It is read as you, streamed, and sent under a Content-Type in headers or else the file's own. Send body or body_ref, not both. On an operation that takes multipart/form-data the file goes in a part instead (content_ref in body). The answer's files_sent names the version sent, its size and its SHA-256. The connection's max_file_mb is the largest file it sends. Not with paginate."
    },`

// findSchemaProperties are the `find` and `pattern` parameters of
// api_invoke_endpoint (#3118).
const findSchemaProperties = `
    "find": {
      "type": "string",
      "description": "Optional text to search the response for, matched exactly. It is applied after select and before the answer is cut, so a match deep inside one long field is found: every string of the response, each number and boolean as written, or a body that is text as one field. The answer then returns matches instead of the body: each with path (the field's JSONPath), offset (in characters), match, and context (up to 300 characters around it); at most 50, with matches_total and matches_note when there are more; no match is matches: []. Send find or pattern, not both."
    },
    "pattern": {
      "type": "string",
      "description": "Optional RE2 regular expression to search the response for, answered the same way as find. A pattern that does not compile, or matches empty text, is refused with nothing sent."
    },`

// Export is the JSON Schema for the api_export tool
// input. Mirrors Invoke for connection/method/path/
// query/headers/body and adds the portal-asset metadata fields
// (name, description, tags, idempotency_key, create_public_link)
// matched to trino_export's surface.
var Export = json.RawMessage(`{
  "type": "object",
  "required": ["connection", "name"],
  "additionalProperties": false,
  "properties": {
    "connection": {
      "type": "string",
      "description": "Name of the registered API connection (kind=api). Required."
    },
    "operation_id": {
      "type": "string",
      "description": "The operation_id returned by api_discover. Address the operation by this stable identifier instead of method+path; the platform resolves it to method and path from the connection's catalog. Supply either operation_id or method+path, not both. For a templated path, pass the placeholder values in path_params."
    },
    "path_params": {
      "type": "object",
      "description": "Values for the {placeholder} holes in the resolved operation's path template, e.g. {\"id\": \"123\"} for /v1/users/{id}. One segment may carry more than one placeholder or mix a placeholder with literal text (/points/{latitude},{longitude}, /files/{name}.json); name each placeholder separately. Only valid with operation_id. Every template placeholder must have a value; give each value as it is, not encoded: its reserved characters are percent-encoded for you.",
      "additionalProperties": {"type": "string"}
    },` + hostSchemaProperty + `
    "spec": {
      "type": "string",
      "description": "Optional component spec name, used only with operation_id to disambiguate when the same operation_id is defined by more than one spec in the connection's catalog."
    },
    "method": {
      "type": "string",
      "enum": ["GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "PROPFIND", "REPORT", "MKCOL", "MOVE", "COPY"],
      "description": "HTTP method. Required unless operation_id is supplied."
    },
    "path": {
      "type": "string",
      "description": "Request path joined to the connection's base URL. Required unless operation_id is supplied. Must start with \"/\", or be a whole https URL on one of the connection's hosts (list_connections shows them), whose path starts with the base URL's path. A query may follow it after \"?\": it is sent as it is written, with query_params after it."
    },
    "query_params": {
      "type": "object",
      "description": "Optional HTTP query-string parameters sent to the upstream, encoded for you. A name path's own query has too is refused. Distinct from api_discover's \"query\" field (which is search text).",
      "additionalProperties": true
    },
    "headers": {
      "type": "object",
      "description": "Optional custom request headers. Sending Authorization or the connection's api_key header is rejected.",
      "additionalProperties": {"type": "string"}
    },
    "body": {
      "description": "Optional request body. Same encoding rules as api_invoke_endpoint, content_ref in a multipart part included."
    },` + bodyRefSchemaProperty + `
    "timeout_seconds": {
      "type": "integer",
      "minimum": 1,
      "maximum": 1800,
      "description": "Optional per-call timeout override. Capped at 30 minutes."
    },
    "name": {
      "type": "string",
      "description": "Asset display name; doubles as download filename. Keep short and ASCII-only (letters, digits, spaces, hyphens, dots). Required. With a resource destination it is the file's display name in the library and the filename comes from resource.filename instead."
    },
    "description": {
      "type": "string",
      "description": "Optional asset description shown in the portal."
    },
    "tags": {
      "type": "array",
      "items": {"type": "string"},
      "description": "Optional asset tags."
    },
    "idempotency_key": {
      "type": "string",
      "description": "Optional idempotency key. When supplied, a prior export by this user with the same key returns the existing asset's metadata, and one naming the key of a background export (async) reads that run without re-running the upstream call."
    },
    "async": {
      "type": "boolean",
      "description": "Run the export in the background and answer at once with run_id and idempotency_key; call this tool again with that idempotency_key to read how far it has come (pages_fetched, items_merged) and, once done, its answer. A page walk from a model client runs in the background unless this is false: a long walk outlasts the client's own tool-call timeout. In the background, timeout_seconds defaults to the deployment's export maximum. A call naming the key of an export still running joins it rather than starting a second walk."
    },
    "create_public_link": {
      "type": "boolean",
      "description": "When true, also create a public share link for the resulting asset. Returns share_url alongside the asset metadata."
    },
    "resource": ` + toolkit.ResourceDestinationSchema + `,` + selectSchemaProperty + paginateSchemaProperty + `,` +
	exporttrunc.WalkSchemaProperties + `
  }
}`)

// Invoke is the JSON Schema for the api_invoke_endpoint tool input.
var Invoke = json.RawMessage(`{
  "type": "object",
  "required": ["connection"],
  "additionalProperties": false,
  "properties": {
    "connection": {
      "type": "string",
      "description": "Name of the registered API connection (kind=api). Required. Use list_connections to discover available connections."
    },
    "operation_id": {
      "type": "string",
      "description": "The operation_id returned by api_discover. Address the operation by this stable identifier instead of method+path; the platform resolves it to the method and path template from the connection's catalog. Supply either operation_id or method+path, not both. For a templated path (e.g. /v1/users/{id}), pass the placeholder values in path_params rather than substituting them by hand."
    },
    "path_params": {
      "type": "object",
      "description": "Values for the {placeholder} holes in the resolved operation's path template, e.g. {\"id\": \"123\"} for /v1/users/{id}. One segment may carry more than one placeholder or mix a placeholder with literal text (/points/{latitude},{longitude}, /files/{name}.json); name each placeholder separately. Only valid with operation_id. Every template placeholder must have a value; give each value as it is, not encoded: its reserved characters are percent-encoded for you.",
      "additionalProperties": {"type": "string"}
    },` + hostSchemaProperty + `
    "spec": {
      "type": "string",
      "description": "Optional component spec name, used only with operation_id to disambiguate when the same operation_id is defined by more than one spec in the connection's catalog. The ambiguity error names the candidate specs."
    },
    "method": {
      "type": "string",
      "enum": ["GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "PROPFIND", "REPORT", "MKCOL", "MOVE", "COPY"],
      "description": "HTTP method. Required unless operation_id is supplied. Use for raw or uncataloged calls."
    },
    "path": {
      "type": "string",
      "description": "Request path joined to the connection's base URL. Examples: \"/v1/users/123\", \"/api/items\". Required unless operation_id is supplied. Must start with \"/\", or be a whole https URL on one of the connection's hosts (list_connections shows them), whose path starts with the base URL's path. When you use method+path you substitute and percent-encode any path parameters yourself. A query may follow the path after \"?\": it is sent as it is written, with query_params after it."
    },
    "query_params": {
      "type": "object",
      "description": "Optional HTTP query-string parameters sent to the upstream. Values may be strings, numbers, or booleans; arrays send the parameter once per value. They are encoded for you; a name path's own query has too is refused. Distinct from api_discover's \"query\" field (which is search text).",
      "additionalProperties": true
    },
    "headers": {
      "type": "object",
      "description": "Optional custom request headers. Sending Authorization or the connection's api_key header is rejected.",
      "additionalProperties": {"type": "string"}
    },
    "body": {
      "description": "Optional request body. When the connection's OpenAPI catalog declares application/json on the resolved operation, objects/arrays are JSON-encoded and strings that parse as JSON pass through verbatim, both with Content-Type: application/json. Strings that do not parse as JSON, and bodies on operations the catalog does not declare, fall back to: objects/arrays as application/json, strings as text/plain. When the catalog declares multipart/form-data, pass an object of form fields: a scalar becomes a text field, an array becomes one part per element, and a file part is {\"filename\": \"data.csv\", \"content_type\": \"text/csv\", \"content\": \"...\"} — use \"content_base64\" instead of \"content\" for binary, or \"content_ref\" for a stored file: {\"content_ref\": \"mcp:resource:<id>\"} sends that resource or asset, read as you, under its own filename and type unless you set them. The platform generates the multipart boundary, so never assemble a multipart body by hand or set its Content-Type. An explicit Content-Type in headers otherwise wins. Ignored for GET, HEAD, and MKCOL."
    },` + bodyRefSchemaProperty + `
    "decode": {
      "type": "string",
      "enum": ["auto", "json", "xml", "text"],
      "description": "How to read the response body. Default \"auto\": JSON when the response declares JSON, a parsed XML tree when the connection's catalog declares an XML media type on the operation's success response, and raw text otherwise. \"xml\" parses the body as XML whatever it declares — use it for a SOAP, WebDAV PROPFIND or REPORT, RSS or Atom response on a connection with no catalog. An XML tree is nested objects of {tag, ns, attrs, text, children}: tag and attribute names are local names, so the upstream's namespace prefix does not matter, text is the element's own character data, and children are the child elements in document order. \"json\" and \"text\" force those readings. A body that does not parse under a decode you passed is returned as text with the reason in hint; \"auto\" falls back to text silently."
    },
    "timeout_seconds": {
      "type": "integer",
      "minimum": 1,
      "maximum": 600,
      "description": "Optional per-call timeout override in seconds. Capped to 600 (10 minutes). Defaults to the connection's call_timeout."
    },` + selectSchemaProperty + findSchemaProperties + paginateSchemaProperty + `
  }
}`)
