import { delay, http, HttpResponse } from "msw";

import type { CheckAnswer, Config, FileFacts, FileKind, SaveInput } from "@/api/admin/hooks/connectionEditor";
import type { ConnectionKind } from "@/api/admin/hooks/connectionList";
import { findMockConnection, mockConnectionStore, saveMockConnection } from "../data/connectionStore";
import { mockCatalogSeed } from "../data/apiCatalogs";
import { mockSecretOf } from "../data/secrets";
import { problem } from "./connectionList";
import { waitingSecrets } from "./secrets";

// Trying settings and saving them (#3470 to #3477, internal/admin/conneditapi).
// How a check ends stands in the address: wrong-key, down, no-host,
// certificate, no-list and no-tools in a host name give that answer.

const AT = "/api/v1/admin/connection-instances";
const HIDDEN = "[REDACTED]";
const ADDRESS: Record<string, string> = { trino: "host", appdb: "host", s3: "endpoint", mcp: "endpoint", graphql: "endpoint_url", api: "base_url" };

interface Sent {
  kind: ConnectionKind;
  name: string;
  config: Config;
}

const addressOf = ({ kind, config }: Sent) => String(config[ADDRESS[kind] ?? ""] ?? "");
const named = (config: Config) => [...JSON.stringify(config).matchAll(/\{\{secret:([\w.-]+)\}\}/g)].map((m) => m[1] ?? "");

const FAILS: [string, CheckAnswer["state"], string][] = [
  ["wrong-key", "refused", "401 Unauthorized: invalid token"],
  ["no-host", "down", "dial tcp: lookup no-host.example.com: no such host"],
  ["certificate", "down", "tls: failed to verify certificate: x509: certificate signed by unknown authority"],
  ["down", "down", "dial tcp 203.0.113.7:443: i/o timeout"],
];

/** What AWS says of a signature it does not accept: a secret access key has 40 characters, and the address names the region. */
function refusedByAws({ config }: Sent): string {
  if (config.auth_mode !== "aws_sigv4") return "";
  const region = /\.([a-z]{2}(?:-[a-z]+)+-\d)\.amazonaws\.com/.exec(String(config.base_url ?? config.endpoint_url))?.[1];
  if (region && region !== config.aws_region) return "SignatureDoesNotMatch: Credential should be scoped to a valid region.";
  const key = String(config.aws_secret_access_key ?? "");
  return key === HIDDEN || key.startsWith("{{") || key.length === 40 ? "" : "SignatureDoesNotMatch: The request signature we calculated does not match the signature you provided. Check your AWS Secret Access Key and signing method. Consult the service documentation for details.";
}

const TOOLS = ["send_message", "list_channels", "read_channel", "find_message", "add_reaction", "list_members", "create_channel", "archive_channel", "invite_member", "set_topic", "pin_message"];
const SCHEMAS: Record<string, string[]> = { hive: ["finance", "sales", "stock"], lake: ["raw", "shop"], memory: ["default"] };
const BUCKETS = ["reports-2025", "reports-2026", "reports-archive", "exports", "uploads", ...Array.from({ length: 12 }, (_, i) => `reports-store-${i + 1}`)];

function found({ kind, name, config }: Sent): Partial<CheckAnswer> {
  const address = addressOf({ kind, name, config });
  if (kind === "trino") return { detail: "the query engine answered SELECT 1", names: { catalogs: Object.keys(SCHEMAS), schemas: SCHEMAS[String(config.catalog)] } };
  if (kind === "s3") return { names: address.includes("no-list") ? { error: "AccessDenied: s3:ListAllMyBuckets" } : { buckets: BUCKETS } };
  if (kind === "mcp") return { tools: address.includes("no-tools") ? [] : TOOLS.map((t) => ({ name: t, local_name: `${name}__${t}`, description: `Does what its name says: ${t.replace("_", " ")}.` })) };
  return { detail: "it answered" };
}

const siteOf = ({ kind, config }: Sent) => { const at = addressOf({ kind, name: "", config }); return /^https?:\/\/[^/]+/.exec(at)?.[0] ?? at; };

/** Another host or port, or less protection: enough of the server's rule (internal/admin/connsave/places.go) for these pages. */
function isElsewhere(was: Sent, now: Sent): boolean {
  const [from, to] = [siteOf(was), siteOf(now)];
  const lost = ["ssl", "ssl_verify"].some((k) => now.config[k] === false && was.config[k] !== false) || (was.config.ssl === true && now.config.ssl === undefined);
  return lost || (from !== to && from.replace("http://", "https://") !== to) || (was.config.port ?? "") !== (now.config.port ?? "");
}

/** The kept secrets that these settings would send to another place, by their path. */
function keptElsewhere(sent: Sent): string[] {
  const saved = findMockConnection(sent.kind, sent.name);
  if (!saved || !isElsewhere({ ...sent, config: saved.config }, sent)) return [];
  return Object.entries(sent.config).flatMap(([k, v]) => v && typeof v === "object" ? Object.entries(v).filter(([, one]) => one === HIDDEN).map(([one]) => `${k}.${one}`) : v === HIDDEN ? [k] : []);
}

function answerTo(sent: Sent): CheckAnswer {
  const at = new Date().toISOString();
  const saved = findMockConnection(sent.kind, sent.name);
  const again = keptElsewhere(sent);
  if (again.length) return { state: "enter_again", fields: again, detail: "The address was changed, and a stored secret is only sent to the address it was saved for.", at };
  if (sent.config.oauth_grant === "authorization_code") return { state: "sign_in", at };
  const waits = named(sent.config).filter((n) => waitingSecrets().includes(n));
  if (waits.length) return { state: "waiting", waiting_for: waits, at };
  if (!saved && named(sent.config).length) return { state: "enter_again", detail: "Stored secrets are only sent to saved addresses. Save the connection first, or enter the secret here to test it.", at };
  const fails = FAILS.find(([sign]) => addressOf(sent).includes(sign));
  if (fails) return { state: fails[1], error: fails[2], at };
  const aws = refusedByAws(sent);
  if (aws) return { state: "refused", error: aws, at };
  const warnings = sent.kind === "api" && !sent.config.catalog_id ? ["No catalog is linked: api_discover returns no operations for this connection."] : undefined;
  return { state: "works", ...found(sent), warnings, at };
}

const FILES: Record<FileKind, (text: string) => FileFacts> = {
  certificate: (t) => t.includes("BEGIN CERTIFICATE") ? { ok: true, subject: "CN=portal-client", issuer: "CN=Example CA", not_after: t.includes("old") ? "2025-06-01T00:00:00Z" : "2027-06-01T00:00:00Z", certificates: 1 } : { ok: false, reason: "This is not a certificate in PEM form." },
  key: (t) => t.includes("PRIVATE KEY") ? { ok: true } : { ok: false, reason: "This is not a private key in PEM form." },
  google_key: () => ({ ok: true, google: { client_email: "reader@example.iam.gserviceaccount.com", project_id: "example", private_key_id: "3f9a" } }),
};

/** The refusal of a save that has to have secrets entered again. */
export const enterAgain = (fields: string[], detail: string) => problem(400, detail, { type: "urn:mcp-data-platform:problem:enter-secret-again", fields });

/** Why these settings are not saved, as the server says it. */
function refusal(sent: Sent) {
  const { kind, config } = sent;
  const again = keptElsewhere(sent);
  if (again.length) return enterAgain(again, `The address or the encryption was changed. Enter these values again: ${again.join(", ")}. Saved secrets are only sent to the address they were saved for.`);
  const address = String(config[ADDRESS[kind] ?? ""] ?? "");
  if (config.oauth_registration === "automatic" && address.includes("vendor.example.com")) {
    return problem(400, "vendor.example.com does not support client registration.", { type: "urn:mcp-data-platform:problem:registration-not-offered" });
  }
  return address.includes("not-allowed") ? problem(400, "host is not allowed") : null;
}

function isTaken(kind: string, name: string): string {
  if (findMockConnection(kind, name)) return `A connection of this type with this name already exists. Choose another name.`;
  const other = { trino: "appdb", appdb: "trino" }[kind];
  if (!other || !findMockConnection(other, name)) return "";
  return `“${name}” is already ${other === "trino" ? "a Trino connection" : "an application database"}. The two kinds cannot share a name, because automations use the name alone.`;
}

function allowSecrets(names: string[], connection: string) {
  names.map(mockSecretOf).forEach((s) => { if (s && !s.allow_connections.includes(connection)) s.allow_connections = [...s.allow_connections, connection]; });
}

export const connectionEditorHandlers = [
  http.get(`${AT}/editor`, () => HttpResponse.json({ servers: 2, redirect_url: "https://portal.example.com/api/v1/admin/oauth/callback" })),

  http.get(`${AT}/name-available`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const reason = isTaken(asked.get("kind") ?? "", asked.get("name") ?? "");
    return HttpResponse.json(reason ? { available: false, reason } : { available: true });
  }),

  http.post(`${AT}/check`, async ({ request }) => {
    const sent = (await request.json()) as Sent;
    await delay();
    return HttpResponse.json(answerTo(sent));
  }),

  http.post(`${AT}/try-sign-in`, async ({ request }) => {
    const answer = answerTo((await request.json()) as Sent);
    if (answer.state !== "works") return HttpResponse.json(answer);
    return HttpResponse.json({ ...answer, places: [
      { source: "body:user.name", kind: "text", length: 11 }, { source: "body:credentials.token", kind: "text", length: 212 }, { source: "body:credentials.site.id", kind: "text", length: 36 },
      { source: "body:expires_in", kind: "number" }, { source: "header:X-Session", kind: "text", length: 64 },
    ] });
  }),

  http.post(`${AT}/read-file`, async ({ request }) => {
    const { kind, text } = (await request.json()) as { kind: FileKind; text: string };
    return HttpResponse.json(FILES[kind](text));
  }),

  http.get(`${AT}/catalog-choices`, ({ request }) => {
    const address = new URL(request.url).searchParams.get("address") ?? "";
    const items = mockCatalogSeed().map((c) => ({ id: c.id, name: c.name, version: c.version, operations: c.api_descriptions.reduce((sum, d) => sum + d.operations, 0), fits: address.includes("shop") && /shop|ship/i.test(c.name) }));
    return HttpResponse.json({ items: [...items.filter((c) => c.fits), ...items.filter((c) => !c.fits)] });
  }),

  http.post(`${AT}/api/:name/description-to-catalog`, ({ params }) => {
    const connection = mockConnectionStore().find((c) => c.kind === "api" && c.name === decodeURIComponent(String(params.name)));
    if (!connection?.config.openapi_spec) return problem(409, "This connection has no earlier API description.");
    return HttpResponse.json({ id: "acme-shipping", name: "ACME Shipping" }, { status: 201 });
  }),

  http.put(`${AT}/:kind/:name`, async ({ params, request }) => {
    const sent = { kind: String(params.kind) as ConnectionKind, name: decodeURIComponent(String(params.name)) };
    const body = (await request.json()) as SaveInput & { allow_secrets?: string[] };
    const known = findMockConnection(sent.kind, sent.name);
    if (request.headers.get("If-None-Match") === "*" && known) return problem(409, isTaken(sent.kind, sent.name));
    const based = request.headers.get("If-Match")?.replace(/"/g, "");
    if (known && based !== undefined && based !== known.version) return problem(409, "Somebody changed it.", { type: "urn:mcp-data-platform:problem:changed-since", changed_by: known.added_by, changed_at: known.updated_at, version: known.version });
    const refused = refusal({ ...sent, config: body.config });
    if (refused) return refused;
    allowSecrets(body.allow_secrets ?? [], sent.name);
    const saved = saveMockConnection(sent.kind, sent.name, body.config, body.description);
    const waits = named(body.config).filter((n) => waitingSecrets().includes(n));
    return HttpResponse.json({ kind: sent.kind, name: sent.name, config: saved.config, description: saved.description, version: saved.version, ...(waits.length ? { waiting_for: waits } : {}) });
  }),
];
