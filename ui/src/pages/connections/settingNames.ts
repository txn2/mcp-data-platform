import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { compareOrdinal } from "@/lib/sortByName";
import { plural, sayCount } from "@/lib/values";

// What the settings of a connection are called, and how their values read. A
// setting without a name here is shown as it is written in the file.

const OAUTH: Record<string, string> = {
  oauth_authorization_url: "Authorization URL",
  oauth_token_url: "Token URL",
  oauth_client_id: "Client ID",
  oauth_client_secret: "Client secret",
  oauth_username: "Username",
  oauth_password: "Password",
  oauth_scope: "Scopes",
  oauth_prompt: "Sign-in prompt",
  oauth_endpoint_auth_style: "Client authentication",
  oauth_pkce: "Use PKCE",
  oauth_scope_placement: "Scope location",
  oauth_token_lifetime: "Access token lifetime",
};

const HMAC: Record<string, string> = {
  hmac_preset: "Signature format",
  hmac_algorithm: "Algorithm",
  hmac_encoding: "Signature encoding",
  hmac_signature_header: "Signature header",
  hmac_prefix: "Signature prefix",
  hmac_signed: "Signed content",
  hmac_header_format: "Header format",
  hmac_header_pattern: "Header pattern",
  hmac_secret_encoding: "Secret encoding",
  hmac_timestamp_header: "Timestamp header",
  hmac_timestamp_unit: "Timestamp unit",
  hmac_id_header: "ID header",
};

const SESSION: Record<string, string> = {
  session_login_url: "Sign-in URL",
  session_login_method: "Sign-in method",
  session_login_content_type: "Sign-in content type",
  session_login_body: "Sign-in request body",
  session_login_secret: "Sign-in secret",
  session_login_headers: "Sign-in headers",
  session_token_source: "Token location",
  session_token_header: "Token header",
  session_token_prefix: "Token prefix",
  session_capture: "Additional values to save",
  session_ttl: "Session lifetime",
  session_expired_statuses: "Status codes for an expired session",
  session_expired_marker: "Response text for an expired session",
  session_logout_url: "Sign-out URL",
  session_logout_method: "Sign-out method",
};

const AWS: Record<string, string> = {
  aws_region: "Region",
  aws_service: "Service",
  aws_access_key_id: "Access key ID",
  aws_secret_access_key: "Secret access key",
};

const WEB: Record<string, string> = {
  auth_mode: "Authentication",
  oauth_grant: "Grant type",
  credential: "Key or token",
  api_key_placement: "Key location",
  api_key_header: "Header name",
  api_key_param: "Parameter name",
  username: "Username",
  password: "Password",
  path_secret: "Secret part of the URL",
  ...OAUTH,
  jwt_algorithm: "Algorithm",
  jwt_client_secret: "Shared secret",
  jwt_private_key_pem: "Private key",
  jwt_key_id: "Key ID (kid)",
  jwt_issuer: "Issuer (iss)",
  jwt_subject: "Subject (sub)",
  jwt_audience: "Audience (aud)",
  jwt_token_lifetime: "Token lifetime",
  jwt_issued_at_skew: "Clock skew",
  google_service_account_json: "Service account key file",
  google_service_account_secret: "Service account key file from Secrets",
  google_service_account_identity: "Service account",
  ...HMAC,
  ...AWS,
  ...SESSION,
  mtls_client_cert_pem: "Client certificate",
  mtls_client_key_pem: "Private key of the client certificate",
  mtls_cert_not_after: "Client certificate expires",
  tls_ca_bundle_pem: "Trusted certificates (CA)",
  static_headers: "Additional headers",
  additional_hosts: "Additional hosts",
  catalog_id: "API description",
  trust_level: "Trust level",
  connect_timeout: "Connection timeout",
  call_timeout: "Call timeout",
  max_response_bytes: "Maximum response size",
  max_concurrent_calls: "Maximum concurrent calls",
  connection_name: "Name for assistants",
};

const NAMES: Record<ConnectionKind, Record<string, string>> = {
  api: { base_url: "URL", ...WEB, max_file_mb: "Maximum upload size", keep_call_arguments: "Log request data" },
  graphql: { endpoint_url: "URL", ...WEB, schema_validation: "Schema validation", max_query_depth: "Maximum query depth", namespace_depth: "Maximum namespace depth", read_only: "Read-only" },
  mcp: { endpoint: "URL", ...WEB, oauth_registration: "Client registration", oauth_registration_details: "Client registration details" },
  trino: { host: "Host", port: "Port", ssl: "Use TLS", ssl_verify: "Verify certificate", user: "Username", password: "Password", catalog: "Catalog", schema: "Schema", read_only: "Read-only", default_limit: "Default row limit", max_limit: "Maximum rows", timeout: "Query timeout", standalone: "Ignore the settings of the default connection", scratch: "Scratch tables", elicitation: "Confirm large queries", progress_enabled: "Report progress" },
  s3: { endpoint: "URL", region: "Region", access_key_id: "Access key ID", secret_access_key: "Secret access key", session_token: "Session token", profile: "Profile", bucket_prefix: "Bucket prefix", read_only: "Read-only", use_path_style: "Path-style URLs", max_get_size: "Maximum download size", max_put_size: "Maximum upload size", timeout: "Timeout" },
  appdb: { host: "Host", port: "Port", database: "Database", user: "Username", password: "Password", sslmode: "Encryption", tls_ca_bundle_pem: "Trusted certificates (CA)", mtls_client_cert_pem: "Client certificate", mtls_client_key_pem: "Private key of the client certificate", read_only: "Read-only", statement_timeout: "Query timeout", max_rows: "Maximum rows", max_conns: "Maximum connections" },
};

/** Old names of settings, whose values nothing reads any more. */
const OLD: Record<string, string> = { oauth2_client_id: "client ID", oauth2_client_secret: "client secret", oauth2_token_url: "token URL", oauth2_authorization_url: "authorization URL", oauth2_scopes: "scopes", oauth2_prompt: "sign-in prompt", oauth2_endpoint_auth_style: "client authentication" };

/** The settings of a kind that have a name. */
export const knownSettings = (kind: ConnectionKind): string[] => Object.keys(NAMES[kind]);

export const settingName = (kind: ConnectionKind, key: string): string => NAMES[kind][key] ?? key;
/** A secret by its place in the settings, as its field is called: "static_headers.X-Key" is one header. */
export function sayPath(kind: ConnectionKind, path: string): string {
  const [key = "", ...rest] = path.split(".");
  if (rest.length === 0) return settingName(kind, key);
  return key === "persona_role_passwords" ? `Password of the role for ${rest.join(".")}` : `Value of ${rest.join(".")}`;
}

/** The same inside a sentence. */
export const settingWord = (kind: ConnectionKind, key: string): string => OLD[key] ?? NAMES[kind][key]?.replace(/^[A-Z](?=[a-z])/, (l) => l.toLowerCase()) ?? key;

/** In the order the editor asks for them, and the ones it does not know at the end. */
export function settingKeys(kind: ConnectionKind, config: Record<string, unknown>): string[] {
  const order = Object.keys(NAMES[kind]);
  const at = (key: string) => (order.includes(key) ? order.indexOf(key) : order.length);
  return Object.keys(config).filter((key) => key !== "description").sort((a, b) => at(a) - at(b) || compareOrdinal(a, b));
}

const WORDS: Record<string, Record<string, string>> = {
  auth_mode: { none: "None", bearer: "Token", api_key: "API key", basic: "Username and password", oauth: "OAuth", oauth2_client_credentials: "OAuth (client credentials)", oauth2_authorization_code: "OAuth (user sign-in)", signed_jwt: "Signed token (JWT)", hmac: "Signed requests (HMAC)", aws_sigv4: "AWS", mtls: "Client certificate", session_login: "Session sign-in" },
  oauth_grant: { authorization_code: "User sign-in (authorization code)", client_credentials: "Client ID and secret (client credentials)", jwt_bearer: "Signed token (JWT bearer)", password: "Username and password" },
  oauth_registration: { automatic: "Automatic", manual: "Manual" },
  oauth_prompt: { login: "Always ask for the password", consent: "Always ask for consent", select_account: "Always ask for the account", none: "Never ask" },
  oauth_endpoint_auth_style: { header: "Header", params: "Request body" },
  api_key_placement: { header: "Header", query: "URL parameter" },
  trust_level: { trusted: "Trusted. Pages and automations of your organization can use this connection.", untrusted: "Not trusted" },
  schema_validation: { strict: "Reject the query", warn: "Send the query with a warning" },
  sslmode: { "verify-full": "TLS, verify certificate and host name", "verify-ca": "TLS, verify certificate only", require: "TLS, no verification", disable: "None" },
};

const LENGTHS: Record<string, string> = { ms: "millisecond", s: "second", m: "minute", h: "hour" };

/** "2m" and "1h30m" as people say them. */
function sayLength(value: string): string {
  const parts = value.match(/\d+(?:ms|s|m|h)/g);
  if (!parts || parts.join("") !== value) return value;
  return parts.map((p) => [Number.parseInt(p, 10), LENGTHS[p.replace(/\d+/, "")]] as const).filter(([n]) => n > 0).map(([n, unit]) => plural(n, unit ?? "")).join(" ");
}

function sayBytes(bytes: number): string {
  const unit = bytes >= 1 << 30 ? (["GB", 1 << 30] as const) : (["MB", 1 << 20] as const);
  return bytes >= 1 << 20 ? `${Number((bytes / unit[1]).toFixed(1))} ${unit[0]}` : `${Math.ceil(bytes / 1024)} KB`;
}

const SIZES = ["max_get_size", "max_put_size", "max_response_bytes"];
const LENGTH = /timeout|_ttl$|lifetime$|skew$/;

/** The value of a setting in words, "" for one that is not set. */
export function sayValue(key: string, value: unknown): string {
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (typeof value === "number") return sayNumber(key, value);
  if (typeof value === "string") return sayText(key, value);
  if (Array.isArray(value)) return value.join("\n");
  return Object.entries((value ?? {}) as Record<string, unknown>).map(([k, v]) => `${k}: ${sayInner(v)}`).join("\n");
}

const sayText = (key: string, value: string) => WORDS[key]?.[value] ?? (LENGTH.test(key) ? sayLength(value) : value);

function sayInner(value: unknown): string {
  if (value === HIDDEN) return "set, hidden";
  return typeof value === "string" ? value : JSON.stringify(value);
}

function sayNumber(key: string, value: number): string {
  if (SIZES.includes(key)) return sayBytes(value);
  if (key === "max_file_mb") return `${value} MB`;
  return key === "port" ? String(value) : sayCount(value);
}

/** What the server sends in place of a secret. */
export const HIDDEN = "[REDACTED]";

/** The stored secret that a value names, from `{{secret:name}}`. */
export const storedSecret = (value: unknown): string => (typeof value === "string" ? (/^\{\{secret:([\w.-]+)\}\}$/.exec(value)?.[1] ?? "") : "");
