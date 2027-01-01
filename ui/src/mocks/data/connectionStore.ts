import type { ConnectionKind, ConnectionProblem, ConnectionState, ListedConnection } from "@/api/admin/hooks/connectionList";
import { mockConnectionInstances } from "./connections";
import { mockShippingConnections } from "./secrets";

// The connections of the mock portal and how each one stands (#3461,
// internal/admin/connlistapi). The pages that changed a connection read it
// back from here.

export interface MockConnection extends Omit<ListedConnection, "state" | "needs_attention"> {
  config: Record<string, unknown>;
  /** The old settings its kind does not read. */
  unused: string[];
  /** How a test of it ends. */
  answers: "yes" | "refused" | "no";
}

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;
export const ago = (minutes: number) => new Date(Date.now() - minutes * MINUTE).toISOString();
const inDays = (days: number) => new Date(Date.now() + days * DAY).toISOString();

const SARAH = "sarah.chen@example.com";
const LISA = "lisa.chang@example.com";
const DAVID = "david.park@example.com";

type Given = Partial<MockConnection> & Pick<MockConnection, "kind" | "name">;

function made({ kind, name, ...given }: Given): MockConnection {
  return {
    id: `${kind}/${name}`, kind, name,
    description: "", address: "", problems: [], waiting_for: [], sign_in: null, tools: 0, projects: [],
    set_in: "portal", added_by: SARAH, updated_at: ago(20_000), can_change: given.set_in === undefined || given.set_in === "portal",
    version: "1", config: {}, unused: [], answers: "yes",
    ...given,
  };
}

const problem = (state: ConnectionState, reason = "", minutes = 180): ConnectionProblem => ({ state, reason, since: ago(minutes) });
const SPRING = { id: "proj-spring", name: "Spring sale" };
const HOURS = { id: "proj-hours", name: "Store opening hours" };
const REDACTED = "[REDACTED]";

const signedIn = (service: string, more: object = {}) => ({ state: "ok" as const, service, by: SARAH, at: ago(44_000), renewed_at: ago(26), ends_at: inDays(86), ends_soon: false, renews: true, ...more });

const OAUTH = (host: string, more: object = {}) => ({
  auth_mode: "oauth", oauth_grant: "authorization_code", oauth_authorization_url: `https://login.${host}/authorize`, oauth_token_url: `https://login.${host}/token`,
  oauth_client_id: "portal-4711", oauth_client_secret: REDACTED, oauth_scope: "orders customers offline_access", ...more,
});

/** The ones every state of the pages is seen on. */
const STORY: Given[] = [
  {
    kind: "trino", name: "warehouse", address: "trino.example.com:8443", tools: 5, projects: [SPRING, HOURS], last_answer_at: ago(3), default: true,
    description: "Sales, stock and staff of all stores. Start here for questions about numbers.\n\n- The sales of a day are complete at **6 AM**.\n- Amounts are in dollars.",
    config: { host: "trino.example.com", port: 8443, user: "portal", password: REDACTED, catalog: "hive", schema: "", ssl: true, ssl_verify: true, read_only: true, default_limit: 1000, max_limit: 10000, timeout: "2m" },
  },
  { kind: "trino", name: "warehouse-test", address: "trino-test.example.com:8443", description: "A copy with last month’s data.", tools: 5, problems: [problem("unknown")], config: { host: "trino-test.example.com", port: 8443, user: "portal", ssl: true, read_only: true } },
  { kind: "s3", name: "reports", address: "s3.example.com", description: "Finished reports and exports.", tools: 2, projects: [SPRING], added_by: DAVID, last_answer_at: ago(60), config: { endpoint: "https://s3.example.com", region: "us-east-1", access_key_id: "AKIAEXAMPLE", secret_access_key: REDACTED, bucket_prefix: "reports-", read_only: false, max_get_size: 10485760, max_put_size: 104857600 } },
  {
    kind: "api", name: "shop", address: "https://api.shop.example.com", description: "Orders, returns, customers and stores of the web shop.", tools: 3, projects: [SPRING], last_answer_at: ago(2),
    sign_in: signedIn("login.shop.example.com"), unused: ["oauth2_client_id", "oauth2_token_url"],
    config: { base_url: "https://api.shop.example.com", catalog_id: "acme-shipping", ...OAUTH("shop.example.com"), oauth2_client_id: "changeme", oauth2_token_url: "https://old.shop.example.com/token", static_headers: { "X-Shop-Region": "north", "X-Shop-Channel": "portal" }, connect_timeout: "10s", call_timeout: "30s", trust_level: "trusted" },
  },
  {
    kind: "api", name: "shop-test", address: "https://test.shop.example.com", description: "The test system of the web shop.", tools: 3, problems: [problem("sign_in", "invalid_grant"), problem("no_description")],
    sign_in: { state: "ended", reason: "invalid_grant", service: "login.shop.example.com", by: SARAH, at: ago(43_000), changed_at: ago(185), renews: true },
    config: { base_url: "https://test.shop.example.com", ...OAUTH("shop.example.com") },
  },
  { kind: "api", name: "courier", address: "https://courier.example.com", description: "Parcels on their way.", tools: 3, added_by: LISA, last_answer_at: ago(200), problems: [problem("no_description")], config: { base_url: "https://courier.example.com", auth_mode: "none" } },
  {
    kind: "api", name: "invoices", address: "https://erp.example.com/Invoices.svc", description: "Invoices of the accounting system.", tools: 3, added_by: DAVID, last_answer_at: ago(35), problems: [problem("not_renewed", "temporarily_unavailable", 10)],
    sign_in: { ...signedIn("login.erp.example.com"), state: "not_renewed", reason: "temporarily_unavailable", changed_at: ago(10) },
    config: { base_url: "https://erp.example.com/Invoices.svc", ...OAUTH("erp.example.com") },
  },
  {
    kind: "graphql", name: "crm", address: "https://crm.example.com/graphql", description: "Notes and contacts of the sales team.", tools: 3, added_by: LISA, last_answer_at: ago(7),
    sign_in: signedIn("login.crm.example.com", { ends_at: undefined }), config: { endpoint_url: "https://crm.example.com/graphql", ...OAUTH("crm.example.com", { oauth_scope: "notes" }), schema_validation: "strict", max_query_depth: 12 },
  },
  {
    kind: "mcp", name: "calendar", address: "https://calendar.example.com/mcp", description: "Calendars of the stores.", tools: 9, projects: [HOURS], added_by: LISA, last_answer_at: ago(12),
    sign_in: signedIn("login.calendar.example.com", { ends_at: inDays(5), ends_soon: true }),
    config: { endpoint: "https://calendar.example.com/mcp", auth_mode: "oauth", oauth_grant: "authorization_code", oauth_registration: "automatic", oauth_client_id: "c-8f41d0", oauth_scope: "calendar.read calendar.write", connect_timeout: "10s", call_timeout: "60s", trust_level: "untrusted" },
  },
  {
    kind: "mcp", name: "chat", address: "https://chat.example.com/mcp", description: "Team chat.", tools: 0, added_by: LISA, problems: [problem("sign_in", "never")],
    sign_in: { state: "never", service: "login.chat.example.com", renews: false }, config: { endpoint: "https://chat.example.com/mcp", auth_mode: "oauth", oauth_grant: "authorization_code", oauth_registration: "automatic" },
  },
  { kind: "mcp", name: "old-chat", address: "https://old-chat.example.com/mcp", added_by: LISA, answers: "no", last_answer_at: ago(52_000), problems: [problem("down", "dial tcp: lookup old-chat.example.com: no such host")], config: { endpoint: "https://old-chat.example.com/mcp", auth_mode: "none" } },
  { kind: "api", name: "maps", address: "https://maps.example.com/v2", description: "Addresses and distances.", tools: 3, added_by: DAVID, answers: "refused", last_answer_at: ago(9000), problems: [problem("refused", "http_401")], config: { base_url: "https://maps.example.com/v2", auth_mode: "api_key", api_key_header: "X-Api-Key", credential: REDACTED } },
  { kind: "graphql", name: "suppliers", address: "https://suppliers.example.com/graphql", description: "Prices of the suppliers.", tools: 3, added_by: DAVID, last_answer_at: ago(90), problems: [problem("no_schema", "The API does not give its schema")], config: { endpoint_url: "https://suppliers.example.com/graphql", auth_mode: "bearer", credential: REDACTED } },
  { kind: "appdb", name: "store-app", address: "db.example.com:5432/store_app", description: "Orders that customers place in the store app.", added_by: DAVID, last_answer_at: ago(8), database: { status: "healthy", checked_at: ago(4) }, projects: [{ id: "proj-app", name: "Store app" }], config: { host: "db.example.com", port: 5432, database: "store_app", user: "store_app", password: REDACTED, sslmode: "verify-full", max_conns: 10, statement_timeout: "30s", max_rows: 1000 } },
  { kind: "api", name: "platform-admin", address: "https://portal.example.com/api/v1", description: "The administration of this portal, for assistants of administrators.", tools: 3, set_in: "system", added_by: "", updated_at: undefined, last_answer_at: ago(30), config: { base_url: "https://portal.example.com/api/v1" } },
  { kind: "trino", name: "finance", address: "finance-db.example.com:8443", description: "Bookings and budgets. Only for the finance team.", tools: 5, set_in: "file", added_by: "", updated_at: undefined, problems: [problem("unknown")], config: { host: "finance-db.example.com", port: 8443, user: "portal", password: REDACTED, ssl: true } },
  {
    kind: "api", name: "regional-operations-and-store-support-reporting-shop-read-only-1", address: `https://${"regional-operations.".repeat(6)}example.com/api/v3`, tools: 3, answers: "no",
    description: "Everything about the stores of all regions, their opening hours, their staff, and the reports the support team reads before it answers a customer who called. ".repeat(8),
    projects: ["Regional operations and store support in the north", "Regional operations and store support in the south", "Spring sale", "Store opening hours"].map((name, i) => ({ id: `proj-long-${i}`, name })),
    problems: [problem("down", "dial tcp: lookup regional-operations.example.com: no such host; ".repeat(6).trim()), problem("no_description")], config: { base_url: "https://regional-operations.example.com/api/v3", auth_mode: "none" },
  },
];

const ADDRESS: Record<string, string> = { trino: "host", appdb: "host", s3: "endpoint", mcp: "endpoint", graphql: "endpoint_url", api: "base_url" };
const FROM_FILE = ["acme-warehouse", "acme-data-lake", "acme-reports"];

const addressOf = (kind: string, config: Record<string, unknown>) => {
  const host = String(config[ADDRESS[kind]!] ?? "");
  return config.port ? `${host}:${String(config.port)}${config.database ? `/${String(config.database)}` : ""}` : host;
};

/** The ones the other pages of the mock portal name. */
const others = (): Given[] =>
  mockConnectionInstances.map(({ kind, name, config = {}, description = "" }, i) => ({
    kind: kind as ConnectionKind, name, config, description, address: addressOf(kind, config), tools: kind === "appdb" ? 0 : 3, last_answer_at: ago(20 + i * 7),
    unused: name === "acme-analytics-api" ? ["oauth2_client_id", "oauth2_client_secret", "oauth2_scopes"] : [],
    problems: name === "acme-partners-graphql" ? [problem("no_schema")] : name === "acme-shop" ? [problem("trouble", "critical", 4)] : [],
    database: name === "acme-shop" ? { status: "critical", checked_at: ago(4) } : undefined,
    sign_in: config.oauth_grant === "authorization_code" ? signedIn("auth.acme.example.com") : null,
    ...(FROM_FILE.includes(name) ? { set_in: "file" as const, added_by: "", updated_at: undefined } : {}),
  }));

const KINDS: ConnectionKind[] = ["api", "api", "mcp", "graphql", "trino", "s3"];
const suppliers = (): Given[] =>
  Array.from({ length: 30 }, (_, i) => ({
    kind: KINDS[i % KINDS.length]!, name: `supplier-${i + 1}`, description: `Prices and deliveries of supplier ${i + 1}.`, address: `https://supplier-${i + 1}.example.com`, tools: 3,
    added_by: [SARAH, LISA, DAVID][i % 3], updated_at: ago(4000 + i * 900), last_answer_at: i % 3 ? ago(5 + i * 3) : undefined, problems: i % 3 ? [] : [problem("unknown")],
    projects: i % 4 ? [] : [SPRING], config: { base_url: `https://supplier-${i + 1}.example.com`, auth_mode: "none" },
  }));

let store: MockConnection[] | undefined;

/** A test starts from the first state again. */
export const resetMockConnections = () => { store = undefined; };

export function mockConnectionStore(): MockConnection[] {
  store ??= [...STORY, ...others(), ...suppliers(), ...mockShippingConnections([]).map((c) => ({
    kind: "api" as const, name: c.name, description: c.description, config: c.config ?? {}, address: String(c.config?.base_url), tools: 3, added_by: c.created_by,
  }))].map(made);
  return store;
}

const ORDER: ConnectionState[] = ["waiting", "down", "refused", "sign_in", "not_renewed", "no_schema", "trouble", "no_description", "sign_in_unknown", "unknown", "works"];
const CALM: ConnectionState[] = ["no_description", "sign_in_unknown", "unknown", "works"];
export const mockStateOrder = (state: ConnectionState) => ORDER.indexOf(state);

const waitsFor = (config: Record<string, unknown>, waiting: string[]) => waiting.filter((name) => JSON.stringify(config).includes(`{{secret:${name}}}`));

/** One connection as the server lists it, with the secrets that have no value now. */
export function listed({ config, unused: _unused, answers: _answers, ...row }: MockConnection, waiting: string[]): ListedConnection {
  const waits = waitsFor(config, waiting);
  const problems = [...(waits.length ? [problem("waiting")] : []), ...row.problems].sort((a, b) => mockStateOrder(a.state) - mockStateOrder(b.state));
  const state = problems[0]?.state ?? "works";
  return { ...row, waiting_for: waits, problems: problems.length ? problems : [{ state: "works" }], state, needs_attention: !CALM.includes(state) };
}

export const findMockConnection = (kind: string, name: string) => mockConnectionStore().find((c) => c.kind === kind && c.name === name);

/** Asks the connection, and keeps the answer as its last test. */
export function testMockConnection(connection: MockConnection) {
  const at = new Date().toISOString();
  const { answers } = connection;
  const error = { yes: undefined, refused: "401 Unauthorized", no: connection.problems.find((p) => p.state === "down")?.reason ?? "connection timed out after 10 seconds" }[answers];
  connection.last_test = { at, ok: answers === "yes", refused: answers === "refused", error, by: SARAH };
  const kept = connection.problems.filter((p) => !["down", "refused", "unknown"].includes(p.state));
  if (answers === "yes") {
    connection.last_answer_at = at;
    connection.problems = kept;
  } else connection.problems = [...kept, { state: answers === "refused" ? "refused" : "down", reason: error, since: at }];
  return { kind: connection.kind, name: connection.name, ok: answers === "yes", refused: answers === "refused", error, detail: answers === "yes" ? "It answered." : undefined };
}

/** Somebody changed it: a new version, and who did it. */
export function touchMockConnection(connection: MockConnection, by = SARAH): void {
  connection.version = String(Number(connection.version) + 1);
  connection.updated_at = new Date().toISOString();
  connection.added_by ||= by;
}

const HOST = /^[a-z][a-z0-9+.-]*:\/\//;

/** Saves settings: a secret that was not typed again stays. A new name is a new connection. */
export function saveMockConnection(kind: ConnectionKind, name: string, config: Record<string, unknown>, description: string): MockConnection {
  const hidden = Object.fromEntries(Object.entries(config).map(([k, v]) => [k, hide(k, v)]));
  const known = findMockConnection(kind, name);
  const person = config.oauth_grant === "authorization_code";
  const connection = known ?? made({ kind, name, version: "0", config: {}, tools: 3, problems: [{ state: "unknown", reason: "", since: new Date().toISOString() }] });
  const moved = known !== undefined && addressOf(kind, known.config) !== addressOf(kind, config);
  Object.assign(connection, { config: hidden, description, address: addressOf(kind, hidden), unused: connection.unused.filter((k) => k in config) });
  if (person && (moved || !connection.sign_in)) {
    connection.sign_in = { state: "never", service: `login.${addressOf(kind, config).replace(HOST, "").replace(/[/:].*$/, "")}`, renews: false };
    connection.problems = [problem("sign_in", "never", 0)];
  }
  if (!person) connection.sign_in = null;
  if (!known) mockConnectionStore().unshift(connection);
  touchMockConnection(connection);
  return connection;
}

/** The settings the server never shows again. */
const SECRET = /^(password|credential|path_secret|secret_access_key|session_token|session_login_secret|oauth_client_secret|oauth_password|jwt_client_secret|jwt_private_key_pem|mtls_client_key_pem|google_service_account_json|aws_secret_access_key)$/;
function hide(key: string, value: unknown): unknown {
  if (key === "static_headers") return Object.fromEntries(Object.entries(value as object).map(([k, v]) => [k, hide("credential", v)]));
  return SECRET.test(key) && typeof value === "string" && !value.startsWith("{{secret:") ? REDACTED : value;
}

/** What records of calls keep, where it was turned off and on again (#3198). */
const keeping = (name: string) => (name === "courier" ? { kept: false, changes: [{ kept: false, by: SARAH, at: ago(21_000) }] } : { kept: true, changes: name === "shop" ? [{ kept: false, by: SARAH, at: ago(21_000) }, { kept: true, by: DAVID, at: ago(17_000) }] : [] });

/** The connections with their settings, as the server lists everything that it serves. */
export const mockEffectiveConnections = () =>
  mockConnectionStore().map((c) => ({
    kind: c.kind, name: c.name, connection: c.name, description: c.description, config: c.config, created_by: c.added_by, updated_at: c.updated_at, tools: [],
    source: c.set_in === "file" ? "file" : "database", file_declared: c.set_in === "file", ...(c.kind === "api" ? { call_arguments: keeping(c.name) } : {}),
    ...(c.kind === "appdb" ? { statement_timeout_seconds: 30, statement_timeout_source: "connection", max_rows: 1000, max_rows_source: "default" } : {}),
  }));
