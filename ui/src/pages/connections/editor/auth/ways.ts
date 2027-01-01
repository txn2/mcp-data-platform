import { Circle, Clock, Cloud, FileText, KeyRound, Link, Server, Shield, User, type LucideIcon } from "lucide-react";

import type { Config } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import type { PickItem } from "@/lib/picker";
import { AUTH_MODE_OAUTH, storedOAuthGrant } from "@/pages/settings/connections/oauthVocabulary";
import { textOf, without } from "../config";

// The ways to sign in, by what the other system gave the person (#3471).

export type Way = "none" | "bearer" | "apikey" | "basic" | "path" | "person" | "machine" | "google" | "jwt" | "hmac" | "aws" | "cert" | "session";

interface WayWords {
  name: string;
  /** What the other system gives. */
  gives: string;
  group: string;
  icon: LucideIcon;
  /** Other words that find it, such as names of systems that use it. */
  words?: string;
}

export const WAYS: Record<Way, WayWords> = {
  none: { name: "None", gives: "The API can be used without credentials.", group: "No authentication", icon: Circle },
  bearer: { name: "Token", gives: "A token sent as “Authorization: Bearer …”.", group: "Key or password", icon: KeyRound, words: "bearer access token header notion hubspot" },
  apikey: { name: "API key", gives: "A key sent in a header or in the URL.", group: "Key or password", icon: KeyRound, words: "x-api-key" },
  basic: { name: "Username and password", gives: "A username and a password (basic authentication).", group: "Key or password", icon: User, words: "login username basic auth" },
  path: { name: "Secret URL", gives: "A URL that contains a secret, such as an incoming webhook.", group: "Key or password", icon: Link, words: "webhook url incoming" },
  person: { name: "OAuth (user sign-in)", gives: "A client ID and secret. Someone signs in once.", group: "Registered app", icon: User, words: "oauth authorization code login pkce connect salesforce google microsoft hubspot slack" },
  machine: { name: "OAuth (client credentials)", gives: "A client ID and secret, and a token URL.", group: "Registered app", icon: Server, words: "oauth client credentials m2m jwt bearer salesforce microsoft" },
  google: { name: "Google service account", gives: "A JSON key file.", group: "Registered app", icon: FileText, words: "json key gcp workspace" },
  jwt: { name: "Signed token (JWT)", gives: "A key that signs short-lived tokens.", group: "Signing key or certificate", icon: FileText, words: "rs256 hs256 es256 private key" },
  hmac: { name: "Signed requests (HMAC)", gives: "A secret that signs each request.", group: "Signing key or certificate", icon: FileText, words: "signature webhook secret" },
  aws: { name: "AWS", gives: "An access key ID and a secret access key that sign each request (Signature Version 4).", group: "Signing key or certificate", icon: Cloud, words: "amazon web services sigv4 signature sqs sns ses lambda api gateway dynamodb iam" },
  cert: { name: "Client certificate", gives: "A certificate and its private key (mTLS).", group: "Signing key or certificate", icon: Shield, words: "mtls tls pem x509" },
  session: { name: "Session sign-in", gives: "A sign-in URL that returns a temporary token.", group: "Sign-in URL", icon: Clock, words: "login cookie" },
};

const FOR_MCP: Way[] = ["none", "bearer", "apikey", "person", "machine"];

export const waysOf = (kind: ConnectionKind): PickItem[] =>
  (Object.keys(WAYS) as Way[])
    .filter((id) => kind !== "mcp" || FOR_MCP.includes(id))
    .map((id) => ({ id, name: WAYS[id].name, detail: WAYS[id].gives, group: WAYS[id].group, icon: WAYS[id].icon, words: WAYS[id].words }));

const MODES: Record<string, Way> = { bearer: "bearer", api_key: "apikey", basic: "basic", signed_jwt: "jwt", hmac: "hmac", aws_sigv4: "aws", mtls: "cert", session_login: "session" };

/** How saved settings sign in. */
export function wayOf(config: Config): Way {
  if ("google_service_account_json" in config || "google_service_account_secret" in config) return "google";
  const mode = textOf(config, "auth_mode");
  if (mode === AUTH_MODE_OAUTH) return config.oauth_registration === "automatic" || storedOAuthGrant(config) === "authorization_code" ? "person" : "machine";
  return MODES[mode] ?? ("path_secret" in config ? "path" : "none");
}

const OF_WAY = [
  "auth_mode", "credential", "api_key_header", "api_key_param", "api_key_placement", "username", "password", "oauth",
  "oauth_grant", "oauth_authorization_url", "oauth_token_url", "oauth_client_id", "oauth_client_secret", "oauth_username", "oauth_password",
  "oauth_scope", "oauth_scope_placement", "oauth_prompt", "oauth_endpoint_auth_style", "oauth_pkce", "oauth_token_lifetime",
  "oauth_registration", "oauth_registration_details", "oauth_registration_access_token", "oauth2_refresh_max_lifetime",
  "jwt_algorithm", "jwt_client_secret", "jwt_private_key_pem", "jwt_key_id", "jwt_issuer", "jwt_subject", "jwt_audience", "jwt_token_lifetime", "jwt_issued_at_skew",
  "google_service_account_json", "google_service_account_secret", "google_service_account_identity",
  "hmac_preset", "hmac_algorithm", "hmac_encoding", "hmac_signature_header", "hmac_prefix", "hmac_signed", "hmac_header_format", "hmac_header_pattern",
  "hmac_secret_encoding", "hmac_timestamp_header", "hmac_timestamp_unit", "hmac_id_header",
  "session_login_url", "session_login_method", "session_login_body", "session_login_content_type", "session_login_secret", "session_login_headers",
  "session_token_source", "session_token_header", "session_token_prefix", "session_ttl", "session_logout_url", "session_logout_method",
  "session_capture", "session_expired_statuses", "session_expired_marker",
  "aws_region", "aws_service", "aws_access_key_id", "aws_secret_access_key",
];
const CERT = ["mtls_client_cert_pem", "mtls_client_key_pem", "mtls_cert_not_after"];

/** The settings that belong to a way and to no other part of the page. */
const ownKeys = (way: Way): string[] => [...OF_WAY, ...(way === "cert" ? CERT : []), ...(way === "path" ? ["path_secret"] : [])];

const START: Record<Way, Config> = {
  none: { auth_mode: "none" },
  bearer: { auth_mode: "bearer" },
  apikey: { auth_mode: "api_key" },
  basic: { auth_mode: "basic" },
  path: { auth_mode: "none" },
  person: { auth_mode: "oauth", oauth_grant: "authorization_code" },
  machine: { auth_mode: "oauth", oauth_grant: "client_credentials" },
  // The server reads the mode from the key file, and one that is set goes before it.
  google: {},
  jwt: { auth_mode: "signed_jwt", jwt_algorithm: "HS256" },
  hmac: { auth_mode: "hmac" },
  aws: { auth_mode: "aws_sigv4" },
  cert: { auth_mode: "mtls" },
  session: { auth_mode: "session_login" },
};

/** What a way starts with. An MCP server that a person signs in to is asked to take the portal by itself first. */
export const startOf = (way: Way, kind: ConnectionKind): Config => ({ ...START[way], ...(way === "person" && kind === "mcp" ? { oauth_registration: "automatic" } : {}) });

/** The settings with another way to sign in: what belongs to the old one is gone. */
export const changeWay = (config: Config, from: Way | null, to: Way, kind: ConnectionKind): Config => ({
  ...without(config, from ? ownKeys(from) : OF_WAY),
  ...startOf(to, kind),
});

/** Whether something was entered for the way, beyond what it starts with. */
export function hasEntries(config: Config, way: Way, kind: ConnectionKind): boolean {
  const start = startOf(way, kind);
  return ownKeys(way).some((k) => k in config && config[k] !== start[k]);
}
