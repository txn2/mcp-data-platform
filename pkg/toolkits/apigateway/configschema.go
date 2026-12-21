package apigateway

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/requestbody"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

// ownConfigSchemaProperties are the keys this kind reads itself. The
// credential, timeout, response-cap, static-header, TLS and OAuth keys are read
// from the same config map by internal/upstreamauth and pkg/connoauth, and are
// spliced from those packages rather than restated here — for the reason the
// parser does not restate them either: two packages must not come to disagree
// about a key's spelling.
const ownConfigSchemaProperties = `
    "base_url": {"type": "string", "description": "The upstream API root, for example https://api.example.com. Required unless handler is set."},
    "additional_hosts": {"type": "array", "items": {"type": "string"}, "maxItems": 10, "description": "Other hosts of the same vendor that accept this connection's sign-in: exact hostnames, no wildcards, scheme, port or path, up to 10, called over the base URL's https scheme and port. A call reaches one with a path written as a whole URL on it, or with host. A private or internal host is refused unless the base URL's host is one."},
    "catalog_id": {"type": "string", "description": "The api_catalogs row supplying this connection's OpenAPI specs. A catalog is shared: several connections to one vendor reference the same catalog rather than each carrying a copy. Empty means the connection has no spec surface, so api_discover answers with a note and no operations and search finds none of them; setting up an API is a catalog from the vendor's spec, then this field naming it."},
    "trust_level": {"type": "string", "enum": ["untrusted", "trusted"], "description": "Trusted lets this connection's API catalog import its vendor's knowledge pages and automations, for people whose persona reaches this connection. Untrusted (the default) imports nothing."},
    "handler": {"type": "string", "description": "Resolve this connection's operations with an in-process handler instead of dialing an upstream. Set by the platform's built-in connections; leave unset."},
    "description": {"type": "string", "description": "What this connection is, as list_connections and search report it. Falls back to the base URL."},
    "fill_secrets": {"type": "boolean", "description": "Fill a call's {{secret:<name>}} placeholders from the stored secrets as the request is sent. Defaults to true. false sends them as written, for a connection to the platform's own admin API, through which a connection configuration naming a stored secret is saved; the built-in platform-admin connection sets it."},
    "keep_call_arguments": {"type": "boolean", "description": "Whether the records of a call on this connection keep the path values, query, headers and body it was sent with. Defaults to true. false keeps who called, when, the operation, the result and the sizes, and not what was sent: set it when callers send personal data. It applies to calls made from then on."}`

// ConfigSchemaJSON declares what an api connection's config takes. See the same
// constant on the trino kind for why a kind declares this at all (#1805).
var ConfigSchemaJSON = fmt.Sprintf(`{
  "type": "object",
  "required": ["base_url"],
  "properties": {%s,%s,
    %s,
    %s
  }
}`, ownConfigSchemaProperties, requestbody.ConfigSchemaProperty,
	strings.TrimSuffix(strings.TrimPrefix(upstreamauth.ConfigSchemaPropertiesJSON, "{"), "}"),
	strings.TrimSuffix(strings.TrimPrefix(connoauth.ConfigSchemaPropertiesJSON, "{"), "}"))
