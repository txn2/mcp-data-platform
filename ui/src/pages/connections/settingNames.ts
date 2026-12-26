import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { compareOrdinal } from "@/lib/sortByName";
import { plural, sayCount } from "@/lib/values";

// What the settings of a connection are called, and how their values read. A
// setting without a name here is shown as it is written in the file.

const OAUTH: Record<string, string> = {
  oauth_authorization_url: "Page to sign in on",
  oauth_token_url: "Token address",
  oauth_client_id: "Client ID",
  oauth_client_secret: "Client secret",
  oauth_username: "User",
  oauth_password: "Password",
  oauth_scope: "Rights to ask for",
  oauth_prompt: "When someone signs in",
  oauth_endpoint_auth_style: "The client secret is sent",
  oauth_pkce: "Protect the sign-in with PKCE",
  oauth_scope_placement: "The rights are written",
  oauth_token_lifetime: "An access token works for",
};

const HMAC: Record<string, string> = {
  hmac_preset: "Sign as this system does",
  hmac_algorithm: "Method",
  hmac_encoding: "The signature is written in",
  hmac_signature_header: "Header with the signature",
  hmac_prefix: "Text before the signature",
  hmac_signed: "What is signed",
  hmac_header_format: "Whole text of the header",
  hmac_header_pattern: "Whole text of the header, as a pattern",
  hmac_secret_encoding: "The secret is written in",
  hmac_timestamp_header: "Header with the time",
  hmac_timestamp_unit: "The time is in",
  hmac_id_header: "Header with the ID",
};

const SESSION: Record<string, string> = {
  session_login_url: "Sign-in address",
  session_login_method: "Method of the sign-in",
  session_login_content_type: "Form of the text",
  session_login_body: "Text that is sent to sign in",
  session_login_secret: "Secret of the sign-in",
  session_login_headers: "Headers of the sign-in",
  session_token_source: "Place of the token",
  session_token_header: "Header with the token",
  session_token_prefix: "Text before the token",
  session_capture: "Other values to keep",
  session_ttl: "Sign in again after",
  session_expired_statuses: "Numbers that mean “sign in again”",
  session_expired_marker: "Text that means “sign in again”",
  session_logout_url: "Sign-out address",
  session_logout_method: "Method of the sign-out",
};

const WEB: Record<string, string> = {
  auth_mode: "Signs in with",
  oauth_grant: "What the other system gives",
  credential: "Key or token",
  api_key_placement: "The key is sent in",
  api_key_header: "Name of the header",
  api_key_param: "Name in the address",
  username: "User",
  password: "Password",
  path_secret: "Secret part of the address",
  ...OAUTH,
  jwt_algorithm: "Signed with",
  jwt_client_secret: "Shared secret",
  jwt_private_key_pem: "Private key",
  jwt_key_id: "Key ID (kid)",
  jwt_issuer: "Issuer (iss)",
  jwt_subject: "Subject (sub)",
  jwt_audience: "Audience (aud)",
  jwt_token_lifetime: "A token works for",
  jwt_issued_at_skew: "It starts earlier by",
  google_service_account_json: "Key file",
  google_service_account_secret: "Key file from a stored secret",
  google_service_account_identity: "Account of the key file",
  ...HMAC,
  ...SESSION,
  mtls_client_cert_pem: "Certificate",
  mtls_client_key_pem: "Private key of the certificate",
  mtls_cert_not_after: "The certificate works until",
  tls_ca_bundle_pem: "Certificates to trust",
  static_headers: "Sent with each request",
  additional_hosts: "Other hosts of the same company",
  catalog_id: "API description",
  trust_level: "Trust",
  connect_timeout: "Longest wait for a connection",
  call_timeout: "Longest call",
  max_response_bytes: "Largest answer",
  max_concurrent_calls: "Calls at the same time",
  connection_name: "Name for assistants",
};

const NAMES: Record<ConnectionKind, Record<string, string>> = {
  api: { base_url: "Address", ...WEB, max_file_mb: "Largest file that is sent", keep_call_arguments: "Keep what is sent" },
  graphql: { endpoint_url: "Address", ...WEB, schema_validation: "When a query does not fit the schema", max_query_depth: "Most levels in a query", namespace_depth: "Most parts in the name of an operation", read_only: "Only reading" },
  mcp: { endpoint: "Address", ...WEB, oauth_registration: "The app at the other system", oauth_registration_details: "What the other system told the app" },
  trino: { host: "Host", port: "Port", ssl: "Encrypted", ssl_verify: "Check of the certificate", user: "User", password: "Password", catalog: "Catalog", schema: "Schema", read_only: "Only reading", default_limit: "Rows, when a query sets no limit", max_limit: "Most rows in one answer", timeout: "Longest query", standalone: "Takes nothing from the default connection", scratch: "Scratch tables", elicitation: "Ask before a large query", progress_enabled: "Report progress" },
  s3: { endpoint: "Address", region: "Region", access_key_id: "Access key ID", secret_access_key: "Secret access key", session_token: "Session token", profile: "Profile", bucket_prefix: "Only buckets that start with", read_only: "Only reading", use_path_style: "The name of the bucket is part of the path", max_get_size: "Largest file that is read", max_put_size: "Largest file that is written", timeout: "Longest wait for an answer" },
  appdb: { host: "Host", port: "Port", database: "Database", user: "User", password: "Password", sslmode: "Encryption", tls_ca_bundle_pem: "Certificates to trust", mtls_client_cert_pem: "Client certificate", mtls_client_key_pem: "Private key of the client certificate", read_only: "Only reading", statement_timeout: "Longest query", max_rows: "Most rows in one result", max_conns: "Most connections at the same time" },
};

/** Old names of settings, whose values nothing reads any more. */
const OLD: Record<string, string> = { oauth2_client_id: "client ID", oauth2_client_secret: "client secret", oauth2_token_url: "token address", oauth2_authorization_url: "page to sign in on", oauth2_scopes: "rights to ask for", oauth2_prompt: "when someone signs in", oauth2_endpoint_auth_style: "how the client secret is sent" };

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
  auth_mode: { none: "No sign-in", bearer: "Token", api_key: "API key", basic: "User and password", oauth: "OAuth", oauth2_client_credentials: "OAuth, without a person", oauth2_authorization_code: "OAuth, a person signs in", signed_jwt: "Signed token (JWT)", hmac: "Signed requests (HMAC)", mtls: "Client certificate", session_login: "Sign in for a session" },
  oauth_grant: { authorization_code: "A person signs in", client_credentials: "A client ID and a secret", jwt_bearer: "A registered signing key", password: "A user and a password" },
  oauth_registration: { automatic: "The portal registers itself", manual: "Registered by hand" },
  oauth_prompt: { login: "Always ask for the password", consent: "Always ask for agreement", select_account: "Always ask which account", none: "Never ask" },
  oauth_endpoint_auth_style: { header: "In a header", params: "In the text of the request" },
  api_key_placement: { header: "A header", query: "The address" },
  trust_level: { trusted: "Trusted. Pages and automations of the company can be used.", untrusted: "Not trusted" },
  schema_validation: { strict: "Refuse it", warn: "Send it, and say what does not fit" },
  sslmode: { "verify-full": "Encrypted, and the server is checked", "verify-ca": "Encrypted, and only the certificate is checked", require: "Encrypted, without a check", disable: "Not encrypted" },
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
  if (value === HIDDEN) return "set, not shown";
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
