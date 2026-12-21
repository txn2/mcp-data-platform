import type {
  AuditEvent,
  TimeseriesBucket,
  BreakdownEntry,
  Overview,
  PerformanceStats,
} from "@/api/admin/types";

// ---------------------------------------------------------------------------
// Seeded PRNG (mulberry32) — deterministic mock data across page loads
// ---------------------------------------------------------------------------
function mulberry32(seed: number): () => number {
  let s = seed | 0;
  return () => {
    s = (s + 0x6d2b79f5) | 0;
    let t = Math.imul(s ^ (s >>> 15), 1 | s);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const rand = mulberry32(20240215); // fixed seed for screenshot consistency

function seededItem<T>(arr: T[]): T {
  return arr[Math.floor(rand() * arr.length)]!;
}

function seededInt(min: number, max: number): number {
  return Math.floor(rand() * (max - min + 1)) + min;
}

// ---------------------------------------------------------------------------
// ACME Corporation — Users, Personas, Tools, Connections
// ---------------------------------------------------------------------------

interface AcmeUser {
  email: string;
  persona: string;
  weight: number; // relative activity level
}

const acmeUsers: AcmeUser[] = [
  { email: "sarah.chen@example.com", persona: "admin", weight: 8 },
  { email: "marcus.johnson@example.com", persona: "data-engineer", weight: 15 },
  { email: "rachel.thompson@example.com", persona: "inventory-analyst", weight: 12 },
  { email: "david.park@example.com", persona: "regional-director", weight: 6 },
  { email: "jennifer.martinez@example.com", persona: "finance-executive", weight: 5 },
  { email: "kevin.wilson@example.com", persona: "store-manager", weight: 7 },
  { email: "amanda.lee@example.com", persona: "data-engineer", weight: 14 },
  { email: "carlos.rodriguez@example.com", persona: "regional-director", weight: 6 },
  { email: "emily.watson@example.com", persona: "inventory-analyst", weight: 10 },
  { email: "brian.taylor@example.com", persona: "finance-executive", weight: 4 },
  { email: "lisa.chang@example.com", persona: "data-engineer", weight: 11 },
  { email: "mike.davis@example.com", persona: "store-manager", weight: 3 },
];

function weightedUser(): AcmeUser {
  const totalWeight = acmeUsers.reduce((s, u) => s + u.weight, 0);
  let r = rand() * totalWeight;
  for (const u of acmeUsers) {
    r -= u.weight;
    if (r <= 0) return u;
  }
  return acmeUsers[0]!;
}

interface ToolDef {
  name: string;
  connection: string;
  kind: string;
  toolkit: string;
  weight: number; // usage frequency
}

const toolDefs: ToolDef[] = [
  // acme-warehouse (trino) — 35% of traffic
  { name: "trino_query", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse", weight: 22 },
  { name: "trino_describe_table", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse", weight: 7 },
  { name: "trino_browse", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse", weight: 5 },
  { name: "trino_explain", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse", weight: 1 },
  // acme-staging (trino) — 7% of traffic, and the only place a write runs
  { name: "trino_query", connection: "acme-staging", kind: "trino", toolkit: "acme-staging", weight: 4 },
  { name: "trino_describe_table", connection: "acme-staging", kind: "trino", toolkit: "acme-staging", weight: 1 },
  { name: "trino_execute", connection: "acme-staging", kind: "trino", toolkit: "acme-staging", weight: 2 },
  // acme-billing-api (api gateway) — 6% of traffic. pickSource biases these
  // toward the REST shim, which is the population that dropdown exists for.
  { name: "api_invoke_endpoint", connection: "acme-billing-api", kind: "api", toolkit: "acme-billing-api", weight: 5 },
  // search and fetch (the catalog and everything else the platform knows),
  // which belong to no connection — 28% of traffic
  { name: "search", connection: "", kind: "search", toolkit: "search", weight: 17 },
  { name: "fetch", connection: "", kind: "search", toolkit: "search", weight: 10 },
  // acme-data-lake (s3) — 8% of traffic
  { name: "s3_list", connection: "acme-data-lake", kind: "s3", toolkit: "acme-data-lake", weight: 5 },
  { name: "s3_object", connection: "acme-data-lake", kind: "s3", toolkit: "acme-data-lake", weight: 3 },
  // acme-reports (s3) — 4% of traffic
  { name: "s3_list", connection: "acme-reports", kind: "s3", toolkit: "acme-reports", weight: 2 },
  { name: "s3_object", connection: "acme-reports", kind: "s3", toolkit: "acme-reports", weight: 2 },
];

const totalToolWeight = toolDefs.reduce((s, t) => s + t.weight, 0);

function weightedTool(): ToolDef {
  let r = rand() * totalToolWeight;
  for (const t of toolDefs) {
    r -= t.weight;
    if (r <= 0) return t;
  }
  return toolDefs[0]!;
}

// ---------------------------------------------------------------------------
// Business-hours timestamp weighting
// ---------------------------------------------------------------------------

// Relative activity by hour (0-23). Peak at 9-11am and 2-4pm.
const hourlyPattern = [
  1, 1, 0, 0, 0, 1, 2, 5, 12, 18, 16, 14, // 0am-11am
  10, 11, 15, 17, 14, 8, 4, 3, 2, 2, 1, 1,  // 12pm-11pm
];
const hourlyTotal = hourlyPattern.reduce((s, v) => s + v, 0);

function businessHourTimestamp(baseDate: Date): Date {
  // Pick an hour weighted by business pattern
  let r = rand() * hourlyTotal;
  let hour = 0;
  for (let h = 0; h < 24; h++) {
    r -= hourlyPattern[h]!;
    if (r <= 0) { hour = h; break; }
  }
  const minute = seededInt(0, 59);
  const second = seededInt(0, 59);
  const result = new Date(baseDate);
  result.setHours(hour, minute, second, seededInt(0, 999));
  return result;
}

// ---------------------------------------------------------------------------
// Realistic parameters & error messages per tool type
// ---------------------------------------------------------------------------

const trinoSchemas = ["retail", "inventory", "finance", "analytics", "staging"];
const trinoCatalogs = ["iceberg", "hive", "memory"];
const trinoTables = [
  "daily_sales", "store_transactions", "inventory_levels", "product_catalog",
  "customer_segments", "regional_performance", "supply_chain_orders",
  "price_adjustments", "return_rates", "employee_schedules",
];
const searchQueries = [
  "daily_sales", "inventory", "customer", "revenue", "store performance",
  "supply chain", "product catalog", "regional", "forecast", "shrinkage",
];
const s3Buckets = [
  "acme-raw-transactions", "acme-analytics-output", "acme-ml-features",
  "acme-report-archive", "acme-data-exports",
];
const billingInvoices = ["inv-4192", "inv-7730", "inv-2081"];
const s3Prefixes = [
  "raw/2024/", "processed/daily/", "exports/regional/", "ml/features/",
  "reports/quarterly/", "archives/2023/",
];

function toolParameters(tool: ToolDef): Record<string, unknown> {
  switch (tool.name) {
    case "trino_query":
      return {
        sql: `SELECT * FROM ${seededItem(trinoSchemas)}.${seededItem(trinoTables)} LIMIT ${seededItem([100, 500, 1000])}`,
        catalog: seededItem(trinoCatalogs),
      };
    case "trino_describe_table":
      return {
        catalog: seededItem(trinoCatalogs),
        schema: seededItem(trinoSchemas),
        table: seededItem(trinoTables),
      };
    case "trino_browse":
      return { catalog: seededItem(trinoCatalogs), schema: seededItem(trinoSchemas) };
    case "trino_execute":
      // The write path: trino_execute is the tool that modifies data, and a
      // mutation is what makes it distinguishable from trino_query in every
      // surface that reads these events.
      return {
        sql: `INSERT INTO ${seededItem(trinoSchemas)}.${seededItem(trinoTables)} SELECT * FROM staging.${seededItem(trinoTables)}`,
        catalog: seededItem(trinoCatalogs),
      };
    case "api_invoke_endpoint":
      // Addressed the two ways the gateway accepts: an operation id whose path
      // template the call resolves with path_params, and one that is a name.
      // The resolved values are what tell one resource apart from another.
      return seededItem([
        { method: "GET", operation_id: "GET /v1/invoices/{id}", path_params: { id: seededItem(billingInvoices) } },
        { method: "GET", operation_id: "listInvoices", query_params: { status: "open" } },
        { method: "POST", operation_id: "POST /v1/invoices/{id}/void", path_params: { id: seededItem(billingInvoices) } },
      ]);
    case "trino_explain":
      return {
        sql: `SELECT region, SUM(revenue) FROM ${seededItem(trinoSchemas)}.${seededItem(trinoTables)} GROUP BY region`,
      };
    case "search":
      return { query: seededItem(searchQueries), limit: seededItem([10, 25, 50]) };
    case "fetch":
      return { ref: `mcp:dataset:(trino,acme-warehouse,iceberg.${seededItem(trinoSchemas)}.${seededItem(trinoTables)})` };
    case "s3_list":
      return { bucket: seededItem(s3Buckets), prefix: seededItem(s3Prefixes) };
    case "s3_object":
      return { action: "get", bucket: seededItem(s3Buckets), key: `${seededItem(s3Prefixes)}${seededItem(trinoTables)}.parquet` };
    default:
      return {};
  }
}

// The wider tasks an agent states as its `purpose` (#1317). They read as
// analyst work, not as restatements of the arguments, because that is the
// distinction the column exists to make legible.
const purposeSentences = [
  "Checking whether Q3 revenue fell in the western region for the board deck.",
  "Tracing which upstream table feeds the churn model before the retraining run.",
  "Confirming the inventory reorder threshold the store managers were briefed on.",
  "Answering whether the returns spike is concentrated in one product line.",
  "Reconciling the finance close against the warehouse totals for October.",
  "Finding which datasets carry customer email so they can be masked.",
  "Sizing the backfill needed after the ingestion gap last Tuesday.",
  "Establishing the current definition of an active account for the exec summary.",
];

// purposeGatedTools mirrors the platform's default purpose tool set: the
// data-access surface, not the orientation tools. A call on any other tool has
// no purpose, which is what the "-" in the events table means.
const purposeGatedTools = new Set([
  "search",
  "fetch",
  "trino_query",
  "trino_execute",
  "trino_export",
  "trino_describe_table",
  "api_invoke_endpoint",
  "api_export",
  "fetch",
  "s3_object",
  "s3_list",
]);

// toolPurpose returns the purpose a call carries. Only an MCP agent states one:
// the REST shim and portal tool runner cannot thread arguments, so their rows
// carry none — the same split the real platform produces.
function toolPurpose(tool: ToolDef, source: string): string {
  if (source !== "mcp" || !purposeGatedTools.has(tool.name)) return "";
  return seededItem(purposeSentences);
}

function errorMessage(tool: ToolDef): string {
  const trinoErrors = [
    "Query exceeded maximum execution time of 300s",
    "Query failed: Table does not exist",
    "Insufficient permissions on schema 'finance'",
    "Query cancelled by user",
    "Memory limit exceeded: 2.1GB of 2.0GB",
  ];
  const searchErrors = [
    "reference not found",
    "search index temporarily unavailable",
    "connection not reachable by this persona",
  ];
  const s3Errors = [
    "NoSuchKey: The specified key does not exist",
    "AccessDenied: User does not have s3:GetObject permission",
    "NoSuchBucket: The specified bucket does not exist",
    "SlowDown: Please reduce request rate",
  ];

  switch (tool.kind) {
    case "trino": return seededItem(trinoErrors);
    case "search": return seededItem(searchErrors);
    case "s3": return seededItem(s3Errors);
    default: return "Unknown error";
  }
}

// Duration depends on tool type
function toolDuration(tool: ToolDef): number {
  switch (tool.name) {
    case "trino_query": return seededInt(45, 2800);
    case "trino_describe_table": return seededInt(20, 250);
    case "trino_explain": return seededInt(30, 400);
    case "trino_browse": return seededInt(5, 80);
    case "search": return seededInt(25, 180);
    case "fetch": return seededInt(30, 200);
    case "s3_list": return seededInt(15, 100);
    case "s3_object": return seededInt(20, 500);
    default: return seededInt(10, 200);
  }
}

// ---------------------------------------------------------------------------
// Session ids
// ---------------------------------------------------------------------------

// Sessions are minted from small pools so a session holds many calls, which is
// what the sessions list reads back. The prefixes are the platform's own: dps_
// for an agent's handle, dpp_ for a portal run, dpx_ for a script run, and bare
// hex for a transport session. Every kind is represented so the dev UI and the
// screenshots show all four; the dpx_ ids are minted with the automations
// below, since a script-run session belongs to the run that made it and the
// corpus generated here is people at keyboards.
function hexPool(prefix: string, count: number): string[] {
  // Both halves vary with the index: the list shortens an id to its head and
  // tail, and a shared tail would make every row look like the same session.
  return Array.from({ length: count }, (_, i) => {
    const head = (0x9f2c1a4b + i * 0x1d3f7).toString(16).padStart(8, "0");
    const tail = (0xc5a4b3e2 - i * 0x517d3).toString(16).padStart(8, "0");
    return `${prefix}${head}d1c0f9e8${tail}`;
  });
}

export const agentSessions = hexPool("dps_", 8);
const portalSessions = hexPool("dpp_", 3);
const transportSessions = hexPool("", 2);

function sessionIDFor(source: string): string {
  if (source === "admin") return seededItem(portalSessions);
  // The REST shim's callers are cronjobs and pipelines holding a transport
  // session, not managed-script runs: those are the automations below, and
  // they record under a run id of their own.
  if (source === "rest") return seededItem(transportSessions);
  return seededItem(agentSessions);
}

// A session belongs to ONE caller: the platform mints a handle for a user and
// every call recorded under it is theirs. The pools above are drawn per event,
// so without this a session would hold calls from several people — which the
// user-scoped session surface (#1319) would then have nothing true to scope,
// and which the server can never produce.
//
// The first event to reach a session claims it for its user; every later call
// under that id is attributed to the claimant. No random draw happens here, so
// the seeded sequence is unchanged.
const sessionOwners = new Map<string, AcmeUser>();

// The signed-in mock user (GET /api/v1/portal/me) owns a few sessions outright,
// rather than whatever the draw happens to hand them. Every user-facing surface
// in the portal shows the caller their own work, so a dev dataset where the
// caller ran little shows a thin list of it; these four span three kinds so the
// list's kind facet has something to narrow. The first agent session is the one
// the mock assets are attributed to, which is what makes the walk from an asset
// to the session that made it reachable in dev and in the screenshots.
export const MOCK_CALLER_EMAIL = "sarah.chen@example.com";

for (const id of [
  agentSessions[0]!,
  agentSessions[4]!,
  portalSessions[1]!,
  transportSessions[0]!,
]) {
  sessionOwners.set(id, acmeUsers.find((u) => u.email === MOCK_CALLER_EMAIL)!);
}

function claimSession(sessionID: string, drawn: AcmeUser): AcmeUser {
  const owner = sessionOwners.get(sessionID);
  if (owner) return owner;
  sessionOwners.set(sessionID, drawn);
  return drawn;
}

// ---------------------------------------------------------------------------
// Generate audit events spread across the last 7 days
// ---------------------------------------------------------------------------

function generateEvents(count: number): AuditEvent[] {
  const events: AuditEvent[] = [];
  const now = new Date();

  for (let i = 0; i < count; i++) {
    const drawn = weightedUser();
    const tool = weightedTool();
    // 3.7% error rate → 96.3% success rate
    const success = rand() > 0.037;
    const duration = toolDuration(tool);

    // Spread across 7 days with quadratic bias toward recent days.
    // rand()*rand() clusters near 0, so most events land on today.
    const daysAgo = Math.floor(rand() * rand() * 7);
    const baseDate = new Date(now.getFullYear(), now.getMonth(), now.getDate() - daysAgo);
    const timestamp = businessHourTimestamp(baseDate);
    const source = pickSource(tool.kind);
    const sessionID = sessionIDFor(source);
    const user = claimSession(sessionID, drawn);

    events.push({
      id: `evt-${String(i).padStart(4, "0")}`,
      timestamp: timestamp.toISOString(),
      duration_ms: duration,
      request_id: `req-${String(seededInt(10000000, 99999999))}`,
      session_id: sessionID,
      user_id: user.email,
      user_email: user.email,
      persona: user.persona,
      tool_name: tool.name,
      toolkit_kind: tool.kind,
      toolkit_name: tool.toolkit,
      connection: tool.connection,
      purpose: toolPurpose(tool, source),
      parameters: toolParameters(tool),
      success,
      error_message: success ? "" : errorMessage(tool),
      error_category: success ? "" : "tool_error",
      response_chars: seededInt(200, 12000),
      request_chars: seededInt(50, 800),
      content_blocks: seededInt(1, 5),
      transport: "http",
      source,
      enrichment_applied: rand() > 0.22, // 78% enrichment rate
      authorized: true,
    });
  }

  return events.sort(
    (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime(),
  );
}

// pickSource biases api-toolkit tool calls toward "rest" (NiFi-class), other
// tools toward "mcp" (agents), and salts in occasional "admin" calls (portal
// runs) so the dropdown filter in dev shows all three populations.
function pickSource(kind: string): string {
  if (kind === "api") {
    const r = rand();
    if (r < 0.7) return "rest";
    if (r < 0.95) return "mcp";
    return "admin";
  }
  return rand() < 0.05 ? "admin" : "mcp";
}

// ---------------------------------------------------------------------------
// The automations
// ---------------------------------------------------------------------------

// A caller that is not a person: a managed script run (script:<name>, per
// pkg/script's PrincipalPrefix) or an API key (apikey:<name>). Each carries the
// address it acts for, which is the owner of the script or the person the key
// was issued to. That address is not an identity: three of the scripts below
// belong to one person, so four principals here share one address and only the
// kind and the name tell them apart (#1523).
interface Automation {
  principal: string;
  email: string;
  persona: string;
  source: string;
  // The calls one run makes, in order. The last is the run itself for a
  // script, which is the lifecycle row the runner writes.
  calls: { tool: string; connection: string; kind: string; toolkit: string }[];
}

// The script names are the fixture's own (see mocks/data/scripts.ts), so a run
// in the audit log is the same script the scripts surface lists.
const automations: Automation[] = [
  {
    principal: "script:daily-sales-report",
    email: "sarah.chen@example.com",
    persona: "admin",
    source: "script",
    calls: [
      { tool: "trino_query", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse" },
      { tool: "save_asset", connection: "", kind: "portal", toolkit: "portal" },
      { tool: "run_script", connection: "", kind: "", toolkit: "" },
    ],
  },
  {
    principal: "script:warehouse-freshness",
    email: "sarah.chen@example.com",
    persona: "admin",
    source: "script",
    calls: [
      { tool: "trino_describe_table", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse" },
      { tool: "trino_query", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse" },
      { tool: "run_script", connection: "", kind: "", toolkit: "" },
    ],
  },
  {
    principal: "script:my-margin-check",
    email: "sarah.chen@example.com",
    persona: "admin",
    source: "script",
    calls: [
      { tool: "trino_query", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse" },
      { tool: "run_script", connection: "", kind: "", toolkit: "" },
    ],
  },
  {
    principal: "script:dormant-accounts",
    email: "marcus.webb@example.com",
    persona: "data-engineer",
    source: "script",
    calls: [
      { tool: "trino_query", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse" },
      { tool: "run_script", connection: "", kind: "", toolkit: "" },
    ],
  },
  // The key the nightly load authenticates with. It configured no address, so
  // it authenticates as the synthetic one pkg/auth mints, which is an identity
  // rather than a mailbox.
  {
    principal: "apikey:nightly-warehouse-load",
    email: "nightly-warehouse-load@apikey.local",
    persona: "data-engineer",
    source: "rest",
    calls: [
      { tool: "trino_execute", connection: "acme-staging", kind: "trino", toolkit: "acme-staging" },
      { tool: "trino_query", connection: "acme-warehouse", kind: "trino", toolkit: "acme-warehouse" },
    ],
  },
];

const AUTOMATION_STATEMENTS: Record<string, string> = {
  "script:daily-sales-report":
    "SELECT region, SUM(amount) AS revenue FROM sales.orders WHERE order_date = current_date - interval '1' day GROUP BY region ORDER BY revenue DESC",
  "script:warehouse-freshness":
    "SELECT table_name, MAX(loaded_at) AS last_load FROM warehouse.load_audit GROUP BY table_name",
  "script:my-margin-check":
    "SELECT product_line, AVG(margin_pct) AS margin FROM sales.margins GROUP BY product_line",
  "script:dormant-accounts":
    "SELECT account_id, MAX(order_date) AS last_order FROM sales.orders GROUP BY account_id HAVING MAX(order_date) < current_date - interval '90' day",
  "apikey:nightly-warehouse-load":
    "INSERT INTO staging.orders_raw SELECT * FROM landing.orders_incoming",
};

// automationEvents renders one run per automation. Nothing here draws from the
// seeded sequence: the generated corpus above is unchanged by their presence,
// and a run's calls sit minutes apart under one session so the sessions list
// reads them as one run.
function automationEvents(): AuditEvent[] {
  const events: AuditEvent[] = [];
  // A session belongs to one caller, so each run gets its own: a run session
  // for a script, and a transport session the key holds alone, distinct from
  // the two the people above hold.
  const runSessions = hexPool("dpx_", automations.filter((a) => a.source === "script").length);
  const keySession = hexPool("", 3)[2]!;
  let run = 0;
  // The most recent early-morning slot that has already passed: a scheduled
  // report runs before the day starts, and a run in the future would sort
  // above every real event.
  const start = new Date();
  start.setHours(6, 5, 0, 0);
  if (start.getTime() > Date.now()) start.setDate(start.getDate() - 1);

  automations.forEach((automation, runIndex) => {
    const session = automation.source === "script" ? runSessions[run++]! : keySession;
    automation.calls.forEach((call, callIndex) => {
      const at = new Date(start.getTime() + (runIndex * 11 + callIndex * 2) * 60_000);
      const lifecycle = call.tool === "run_script";
      events.push({
        id: `evt-auto-${runIndex}-${callIndex}`,
        timestamp: at.toISOString(),
        duration_ms: lifecycle ? 4200 + runIndex * 900 : 260 + callIndex * 140,
        request_id: `req-auto-${runIndex}-${callIndex}`,
        session_id: session,
        user_id: automation.principal,
        user_email: automation.email,
        persona: automation.persona,
        tool_name: call.tool,
        toolkit_kind: call.kind,
        toolkit_name: call.toolkit,
        connection: call.connection,
        // A run threads no purpose: the caller is the script, and the platform
        // does not ask it why (see AuditEvent.purpose).
        parameters: call.tool.startsWith("trino_")
          ? { sql: AUTOMATION_STATEMENTS[automation.principal] ?? "" }
          : {},
        success: true,
        response_chars: 1800 + callIndex * 260,
        request_chars: 220,
        content_blocks: 1,
        transport: "http",
        source: automation.source,
        // Enrichment runs on what it has context for: a query against a
        // catalogued table, not a portal save or the run record itself.
        enrichment_applied: call.kind === "trino",
        authorized: true,
      });
    });
  });

  return events;
}

// Calls on a connection that does not keep what callers send (#3183): what was
// called and how it went, and the marker for each thing that was sent. One no
// operation of the catalog matches keeps its method alone.
function withheldEvents(): AuditEvent[] {
  const common = {
    request_id: "req-withheld",
    session_id: agentSessions[0]!,
    user_id: MOCK_CALLER_EMAIL,
    user_email: MOCK_CALLER_EMAIL,
    persona: "data-engineer",
    tool_name: "api_invoke_endpoint",
    toolkit_kind: "api",
    toolkit_name: "api",
    connection: "acme-ledger-api",
    arguments_not_kept: true,
    content_blocks: 1,
    transport: "http",
    source: "mcp",
    enrichment_applied: false,
    authorized: true,
  };
  const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
  return [
    {
      ...common,
      id: "evt-withheld-1",
      timestamp: ago(90),
      duration_ms: 412,
      purpose: "Posting the corrected payroll entry the controller approved.",
      parameters: {
        connection: "acme-ledger-api",
        operation_id: "createEntry",
        method: "POST",
        path: "/ledgers/{ledger}/entries",
        path_params: "[REDACTED]",
        body: "[REDACTED]",
      },
      success: true,
      request_chars: 640,
      response_chars: 210,
    },
    {
      ...common,
      id: "evt-withheld-2",
      timestamp: ago(95),
      duration_ms: 120,
      purpose: "Posting the corrected payroll entry the controller approved.",
      parameters: { connection: "acme-ledger-api", method: "POST", path: "[REDACTED]", body: "[REDACTED]" },
      success: false,
      error_category: "upstream_4xx",
      error_message: "The upstream answered 400. Its message is not kept, because it can repeat what was sent.",
      request_chars: 655,
      response_chars: 388,
    },
  ];
}

// Calls that sent a stored file (#3201): one part of a form, whose reader can
// open the file, and the whole body of a request, whose reader cannot.
function filesSentEvents(): AuditEvent[] {
  const common = {
    request_id: "req-files",
    session_id: agentSessions[0]!,
    user_id: MOCK_CALLER_EMAIL,
    user_email: MOCK_CALLER_EMAIL,
    persona: "data-engineer",
    tool_name: "api_invoke_endpoint",
    toolkit_kind: "api",
    toolkit_name: "api",
    connection: "acme-billing-api",
    purpose: "Send the signed-off playbook for signature",
    content_blocks: 1,
    transport: "http",
    source: "mcp",
    enrichment_applied: false,
    authorized: true,
    success: true,
    request_chars: 310,
    response_chars: 96,
  };
  const sent = { version: 3, size_bytes: 6396314, sha256: "9f2c41d07b6e4a1f8c3d5e2b7a9046f1c8d2e5b3a7f60914d8c2b1a5e3f7e07b" };
  const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
  return [
    {
      ...common,
      id: "evt-files-1",
      timestamp: ago(60),
      duration_ms: 1840,
      parameters: {
        connection: "acme-billing-api",
        method: "POST",
        path: "/envelopes",
        body: { subject: "Query playbook for 2026", signer: "lee@example.com", document: { content_ref: "mcp:resource:res-003" } },
        result: { files_sent: [{ part: "document", reference: "mcp:resource:res-003", ...sent }] },
      },
    },
    {
      ...common,
      id: "evt-files-2",
      timestamp: ago(64),
      duration_ms: 1210,
      parameters: {
        connection: "acme-billing-api",
        method: "PUT",
        path: "/files/contract-2026.pdf",
        body_ref: "mcp:resource:8c1f0b7e-2f4a-4c53-9a55-0d0a4f1f6a10",
        result: { files_sent: [{ reference: "mcp:resource:8c1f0b7e-2f4a-4c53-9a55-0d0a4f1f6a10", ...sent }] },
      },
    },
  ];
}

export const mockAuditEvents = [...generateEvents(500), ...automationEvents(), ...withheldEvents(), ...filesSentEvents()].sort(
  (a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime(),
);

// ---------------------------------------------------------------------------
// Timeseries — 24 hourly buckets with business-hours bell curve
// ---------------------------------------------------------------------------

function generateTimeseries(): TimeseriesBucket[] {
  const buckets: TimeseriesBucket[] = [];
  const now = new Date();
  now.setMinutes(0, 0, 0);

  // Target ~4,827 total calls distributed by hourly pattern
  const targetTotal = 4827;
  const scale = targetTotal / hourlyTotal;

  for (let i = 23; i >= 0; i--) {
    const bucket = new Date(now.getTime() - i * 60 * 60 * 1000);
    const hour = bucket.getHours();
    const baseCount = Math.round(hourlyPattern[hour]! * scale);
    // Add slight jitter
    const count = Math.max(1, baseCount + seededInt(-3, 3));
    const errorCount = Math.round(count * 0.037 + (rand() - 0.5) * 2);
    const errors = Math.max(0, Math.min(errorCount, count));
    buckets.push({
      bucket: bucket.toISOString(),
      count,
      success_count: count - errors,
      error_count: errors,
      avg_duration_ms: seededInt(80, 200) + rand() * 40,
    });
  }

  return buckets;
}

export const mockTimeseries = generateTimeseries();

// ---------------------------------------------------------------------------
// Breakdowns — tool, user, persona, connection, toolkit
// ---------------------------------------------------------------------------

export const mockToolBreakdown: BreakdownEntry[] = [
  { dimension: "trino_query", count: 1689, success_rate: 0.943, avg_duration_ms: 245.7 },
  { dimension: "search", count: 869, success_rate: 0.991, avg_duration_ms: 67.3 },
  { dimension: "trino_describe_table", count: 531, success_rate: 0.978, avg_duration_ms: 89.4 },
  { dimension: "fetch", count: 434, success_rate: 0.967, avg_duration_ms: 78.2 },
  { dimension: "s3_list", count: 362, success_rate: 0.994, avg_duration_ms: 42.1 },
  { dimension: "s3_object", count: 338, success_rate: 0.953, avg_duration_ms: 156.8 },
  { dimension: "trino_browse", count: 193, success_rate: 1.0, avg_duration_ms: 28.3 },
];

export const mockUserBreakdown: BreakdownEntry[] = [
  { dimension: "marcus.johnson@example.com", count: 724, success_rate: 0.958, avg_duration_ms: 167.2 },
  { dimension: "amanda.lee@example.com", count: 676, success_rate: 0.964, avg_duration_ms: 152.8 },
  { dimension: "rachel.thompson@example.com", count: 579, success_rate: 0.971, avg_duration_ms: 98.4 },
  { dimension: "lisa.chang@example.com", count: 531, success_rate: 0.952, avg_duration_ms: 178.3 },
  { dimension: "emily.watson@example.com", count: 483, success_rate: 0.983, avg_duration_ms: 87.6 },
  { dimension: "sarah.chen@example.com", count: 386, success_rate: 0.969, avg_duration_ms: 134.5 },
  { dimension: "kevin.wilson@example.com", count: 338, success_rate: 0.976, avg_duration_ms: 72.1 },
  { dimension: "david.park@example.com", count: 290, success_rate: 0.962, avg_duration_ms: 95.3 },
  { dimension: "carlos.rodriguez@example.com", count: 290, success_rate: 0.955, avg_duration_ms: 103.7 },
  { dimension: "jennifer.martinez@example.com", count: 241, success_rate: 0.979, avg_duration_ms: 68.9 },
  { dimension: "brian.taylor@example.com", count: 193, success_rate: 0.984, avg_duration_ms: 54.2 },
  { dimension: "mike.davis@example.com", count: 96, success_rate: 0.990, avg_duration_ms: 45.8 },
];

export const mockPersonaBreakdown: BreakdownEntry[] = [
  { dimension: "data-engineer", count: 1931, success_rate: 0.958, avg_duration_ms: 165.4 },
  { dimension: "inventory-analyst", count: 1062, success_rate: 0.977, avg_duration_ms: 93.1 },
  { dimension: "admin", count: 386, success_rate: 0.969, avg_duration_ms: 134.5 },
  { dimension: "store-manager", count: 434, success_rate: 0.980, avg_duration_ms: 64.7 },
  { dimension: "regional-director", count: 580, success_rate: 0.959, avg_duration_ms: 99.5 },
  { dimension: "finance-executive", count: 434, success_rate: 0.981, avg_duration_ms: 62.8 },
];

export const mockConnectionBreakdown: BreakdownEntry[] = [
  { dimension: "acme-warehouse", count: 2413, success_rate: 0.952, avg_duration_ms: 189.3 },
  { dimension: "acme-data-lake", count: 531, success_rate: 0.975, avg_duration_ms: 78.9 },
  { dimension: "acme-reports", count: 338, success_rate: 0.968, avg_duration_ms: 124.5 },
  { dimension: "acme-staging", count: 241, success_rate: 0.963, avg_duration_ms: 156.2 },
];

export const mockToolkitBreakdown: BreakdownEntry[] = [
  { dimension: "trino", count: 2654, success_rate: 0.954, avg_duration_ms: 185.2 },
  { dimension: "search", count: 1304, success_rate: 0.982, avg_duration_ms: 69.8 },
  { dimension: "s3", count: 869, success_rate: 0.972, avg_duration_ms: 95.4 },
];

// ---------------------------------------------------------------------------
// Overview & Performance — headline metrics
// ---------------------------------------------------------------------------

export const mockOverview: Overview = {
  total_calls: 4827,
  success_rate: 0.963,
  avg_duration_ms: 142,
  unique_users: 12,
  unique_tools: 20,
  enrichment_rate: 0.78,
  error_count: 178,
};

export const mockPerformance: PerformanceStats = {
  p50_ms: 67,
  p95_ms: 345,
  p99_ms: 892,
  avg_ms: 142,
  max_ms: 2847,
  avg_response_chars: 3842.6,
  avg_request_chars: 287.4,
};

// Re-export lists for handler filtering
export const mockToolNames = [...new Set(toolDefs.map((t) => t.name))];
export const mockUsers = acmeUsers.map((u) => u.email);
export const mockToolkitKinds = ["trino", "search", "s3"];
