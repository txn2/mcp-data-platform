package gateway

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/connoauth"
)

// ownConfigSchemaProperties are the keys this kind reads itself; the oauth_*
// keys are spliced from pkg/connoauth, which parses them.
const ownConfigSchemaProperties = `
    "endpoint": {"type": "string", "description": "The upstream MCP server's URL. Required."},
    "auth_mode": {"type": "string", "enum": ["none", "bearer", "api_key", "oauth"], "description": "How the platform authenticates to the upstream server. Defaults to none."},
    "credential": {"type": "string", "description": "The bearer token or API key, required when auth_mode is bearer or api_key. Encrypted at rest; read back as \"[REDACTED]\", and sending that placeholder keeps the stored value."},
    "trust_level": {"type": "string", "enum": ["untrusted", "trusted"], "description": "Whether this upstream's tool results are treated as data only. Defaults to untrusted."},
    "connect_timeout": {"type": ["string", "integer"], "description": "How long to wait for the upstream session to open, as a duration string or seconds."},
    "call_timeout": {"type": ["string", "integer"], "description": "How long one proxied tool call may take, as a duration string or seconds."},
    "connection_name": {"type": "string", "description": "The name calls bind this connection by, when it differs from the instance name it is stored under. It also prefixes the proxied tool names."},
    "oauth": {"type": "object", "description": "The oauth_* keys nested in one object without their prefix (token_url, client_id, client_secret, authorization_url, grant, scope, prompt, endpoint_auth_style, registration), the form the portal sends; a top-level oauth_* key wins over the same key here."},
    "oauth_registration": {"type": "string", "enum": ["automatic"], "description": "automatic: the platform finds the server's sign-in service from the endpoint and registers itself there when the connection is saved, so no address, client id or secret is entered. Needs oauth_grant authorization_code. Leave it out to enter a client id and secret registered by hand. A server that does not register clients is refused with 400."},
    "oauth_registration_details": {"type": "object", "description": "Written by the platform with an automatic registration: the sign-in service, when it was registered and by whom. A value sent here is ignored."},
    "oauth_registration_access_token": {"type": "string", "description": "Written by the platform with an automatic registration: what it deletes that client with. Encrypted at rest, read back as \"[REDACTED]\". A value sent here is ignored."},
    "tls_ca_bundle_pem": {"type": "string", "description": "PEM certificates trusted beside the system roots for the server and for its sign-in service."},
    "trace_propagation": {"type": "boolean", "description": "Whether every request to the upstream server carries the W3C traceparent and tracestate headers, so its own telemetry joins the caller's trace. Defaults to true; set false for an upstream that rejects unknown headers or must not see the deployment's trace ids."}`

// ConfigSchemaJSON declares what an mcp connection's config takes. See the same
// constant on the trino kind for why a kind declares this at all (#1805).
var ConfigSchemaJSON = fmt.Sprintf(`{
  "type": "object",
  "required": ["endpoint"],
  "properties": {%s,
    %s
  }
}`, ownConfigSchemaProperties,
	strings.TrimSuffix(strings.TrimPrefix(connoauth.ConfigSchemaPropertiesJSON, "{"), "}"))
