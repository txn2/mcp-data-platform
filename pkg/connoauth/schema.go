package connoauth

// ConfigSchemaPropertiesJSON declares the oauth_* keys this package parses, as
// JSON Schema properties for the kinds that delegate their OAuth to it.
//
// The keys stay top-level rather than nested under an "oauth" object because
// the platform's field encryptor walks only the top level of a connection
// config, which is what keeps oauth_client_secret encrypted at rest.
const ConfigSchemaPropertiesJSON = `{
  "oauth_grant": {
    "type": "string",
    "enum": ["client_credentials", "authorization_code", "jwt_bearer", "password"],
    "description": "Which OAuth grant this connection uses (auth_mode=oauth). password (api and graphql connections) is the legacy resource owner password grant, for an upstream that offers no other: it sends oauth_username and oauth_password."
  },
  "oauth_token_url": {
    "type": "string",
    "description": "Token endpoint the grant is exchanged at."
  },
  "oauth_authorization_url": {
    "type": "string",
    "description": "Authorization endpoint a person is sent to (authorization_code grant)."
  },
  "oauth_client_id": {
    "type": "string",
    "description": "OAuth client identifier."
  },
  "oauth_client_secret": {
    "type": "string",
    "description": "OAuth client secret. Encrypted at rest; read back as \"[REDACTED]\", and sending that placeholder keeps the stored value."
  },
  "oauth_scope": {
    "type": "string",
    "description": "Space-separated scopes requested."
  },
  "oauth_prompt": {
    "type": "string",
    "description": "prompt parameter sent on the authorization request (for example consent or select_account)."
  },
  "oauth_endpoint_auth_style": {
    "type": "string",
    "description": "How the client credentials are presented at the token endpoint."
  },
  "oauth2_refresh_max_lifetime": {
    "type": "string",
    "description": "The longest a sign-in lasts at the provider, as a duration (\"90d\", \"720h\"), for a provider that ends it after a fixed time without saying when. The platform renews before it."
  },
  "oauth_pkce": {
    "type": "boolean",
    "description": "Whether an authorization_code sign-in uses PKCE. Defaults to true. Set false only for a provider that refuses PKCE from a web app. An mcp connection refuses the key: MCP authorization requires PKCE."
  }
}`
