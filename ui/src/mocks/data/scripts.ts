import type { Script, ScriptVersion, VersionDetail } from "@/api/admin/types";
import type {
  ScriptConnectionChoice,
  ScriptContract,
  ScriptRun,
  ScriptRunDetail,
  ScriptSchedule,
  ScriptState,
} from "@/api/portal/hooks/scripts";
import { mockFileRunDetails, mockFileRuns } from "./fileVersions";
import { mockPlannedRunDetails, mockPlannedRuns } from "./plans";

// Managed-script fixtures. The set is chosen to show the states the surfaces
// exist for: a scheduled report with a mixed run history, a second owner's
// script that has never run, a personal script, and a paused freshness check.

const now = new Date("2026-08-14T09:00:00Z");
/** MOCK_SCRIPTS_NOW is the instant the script fixtures are written around, so
 * a surface that cuts windows around "now" draws them against the fixtures. */
export const MOCK_SCRIPTS_NOW = now;
const daysAgo = (n: number) => new Date(now.getTime() - n * 86_400_000).toISOString();

const salesSource = `# Yesterday's sales by region, refreshed every weekday morning.
rows = platform.query(
    connection="acme-warehouse",
    sql="""
        SELECT region, SUM(amount) AS revenue, COUNT(*) AS orders
          FROM sales.orders
         WHERE order_date = :report_date
         GROUP BY region
         ORDER BY revenue DESC
    """,
    params={"report_date": run["params"]["report_date"]},
)

platform.export(name="daily-sales", format="csv", rows=rows["rows"])

# The day this run covered, carried to the next run as run.state so a fire
# missed to downtime is visible to the run that follows it (#1537).
platform.save_state({"synced_through": run["params"]["report_date"], "rows": rows["row_count"]})
`;

const churnSource = `# Accounts with no orders in 90 days, for the retention review.
rows = platform.query(
    connection="acme-warehouse",
    sql="SELECT account_id, last_order_at FROM sales.accounts WHERE last_order_at < :cutoff",
    params={"cutoff": run["params"]["cutoff"]},
)

print("dormant accounts: %d" % len(rows["rows"]))
platform.export(name="dormant-accounts", format="csv", rows=rows["rows"])
platform.export(
    name="dormant-accounts",
    format="csv",
    rows=rows["rows"],
    destination="acme-crm-drop",
    key="retention/dormant.csv",
)
`;

// A nightly loader with the shape the Flow tab (#1906) exists for: a function
// per stage, a one-call helper used twice, a loop, a table registered over an
// export, a notification, and state carried to the next run.
export const ordersLoadSource = `# Nightly orders load: stage each day's orders, look up the customers behind
# them, and publish a summary for the sales dashboard.

WAREHOUSE = "acme-warehouse"
CRM = "acme-crm"

def crm(path, why):
    return platform.call("api_invoke_endpoint", {
        "connection": CRM,
        "method": "GET",
        "path": path,
        "purpose": "Orders load: " + why,
    })

# Stage one day's orders as a JSON-lines file with a table over it.
def stage(day):
    rows = platform.query("SELECT id, customer_id, total FROM sales.orders WHERE order_date = '" + day + "'",
                          connection=WAREHOUSE)
    customers = crm("/v2/customers", "look up the customers who ordered on this day.")
    joined = [dict(r, customer=customers["rows"]) for r in rows["rows"]]
    platform.export("orders-" + day, joined, format="jsonl", destination="resources",
                    key="orders/" + day + ".jsonl",
                    register={"connection": WAREHOUSE, "table_name": "staged_orders"})
    return joined

# Summarize the staged days and refresh the dashboard.
def summarize(days):
    totals = platform.query("SELECT order_date, sum(total) AS total FROM sales.orders GROUP BY order_date",
                            connection=WAREHOUSE)
    regions = crm("/v2/regions", "read the region each customer belongs to.")
    platform.export("orders-summary", totals["rows"] + regions["rows"], format="html")
    platform.notify("sales", "Orders loaded", body=str(len(days)) + " days")

since = run.state.get("last_day", run.params.get("start", "2026-08-01"))
days = [since]
for day in days:
    stage(day)
if run.params.get("summary", True):
    summarize(days)
platform.save_state({"last_day": days[-1]})
`;

// A real script description is a document rather than a caption (#1369): what
// it produces, what its parameters mean, and what it assumes about the data. It
// is markdown, and the script page renders it as markdown.
const salesDescription = [
  "Yesterday's sales by region, exported for the morning review.",
  "",
  "## What it produces",
  "",
  "One CSV asset, `daily-sales`, with a row per region: revenue and order count",
  "for the requested day.",
  "",
  "## Parameters",
  "",
  "- `report_date` — the day to report on. The schedule binds `${fire_date}`, so a",
  "  scheduled fire reports the day it runs.",
  "",
  "## What it assumes",
  "",
  "`sales.orders` is loaded for the requested day by 06:00 in the warehouse's",
  "timezone. A run before the load completes reports a partial day rather than",
  "failing, so check the load before reading a surprising number.",
].join("\n");

export const mockScripts: Script[] = [
  {
    id: "script-001",
    name: "daily-sales-report",
    display_name: "Daily Sales Report",
    description: salesDescription,
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    version: 2,
    category: "reporting",
    tags: ["sales", "weekly"],
    library: false,
    loads: ["date-windows@2"],
    updated_at: daysAgo(4),
  },
  {
    id: "script-002",
    name: "dormant-accounts",
    display_name: "Dormant Accounts",
    description: "Accounts with no orders in 90 days, for the retention review.",
    owner_email: "marcus.webb@example.com",
    status: "active",
    enabled: true,
    version: 1,
    category: "reporting",
    tags: ["retention"],
    updated_at: daysAgo(9),
  },
  {
    id: "script-004",
    name: "my-margin-check",
    display_name: "My Margin Check",
    description: "Margin by product line, for my own morning read.",
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    version: 1,
    category: "finance",
    tags: ["margins"],
    updated_at: daysAgo(1),
  },
  {
    id: "script-005",
    name: "nightly-orders-load",
    display_name: "Nightly Orders Load",
    description: "Stages each day's orders with the customers behind them, and refreshes the sales summary.",
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    version: 1,
    category: "ingestion",
    tags: ["sales", "orders"],
    updated_at: daysAgo(2),
  },
  {
    id: "script-003",
    name: "warehouse-freshness",
    display_name: "Warehouse Freshness Check",
    description: "Row counts and max load timestamps per warehouse table.",
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    version: 5,
    category: "operations",
    tags: ["freshness"],
    updated_at: daysAgo(21),
  },
  // A library (#1941): code the sales report loads, never run or scheduled
  // itself. It has no schedule, no runs and no state in any fixture below.
  {
    id: "script-006",
    name: "date-windows",
    display_name: "Date Windows",
    description: "The reporting windows the sales automations share.",
    owner_email: "sarah.chen@example.com",
    status: "active",
    enabled: true,
    version: 2,
    tags: [],
    library: true,
    loads: [],
    updated_at: daysAgo(6),
  },
  // One whose writes wait for a person to approve them (#2438).
  {
    id: "script-008",
    name: "audience-export",
    display_name: "Audience Export",
    description: "Copies the campaign's audience to the mailing service each night.",
    owner_email: "sam@example.com",
    status: "active",
    enabled: true,
    version: 5,
    category: "operations",
    tags: [],
    updated_at: daysAgo(3),
  },
  // One started by the files it reads, each version approved before it does
  // (#2439).
  {
    id: "script-007",
    name: "sync-templates",
    display_name: "Sync Query Templates",
    description: "Checks each new version of the query templates and files the ones that changed.",
    owner_email: "sam@example.com",
    status: "active",
    enabled: true,
    version: 1,
    category: "operations",
    tags: [],
    updated_at: daysAgo(3),
  },
];

// audienceExportSource sends each batch of the audience it queries.
const audienceExportSource = `def main():
    people = platform.query("acme-warehouse", "SELECT email FROM marketing.audience").rows
    for i in range(0, len(people), 500):
        platform.call("api_invoke_endpoint", {
            "connection": "acme-mailing", "operation_id": "addMembers",
            "body": {"members": [p["email"] for p in people[i:i + 500]]},
        })
`;

// syncTemplatesSource reads the version that started its run, once approved.
const syncTemplatesSource = `def main():
    ref = run.data["reference"]
    version = platform.require_approved(ref)
    templates = platform.read_resource(ref)
    print(len(templates.text), "characters in version", version)
`;

// dateWindowsSource is the library's code: definitions and no main().
const dateWindowsSource = `# The reporting windows the sales automations share.

def trailing_days(end, days):
    """The days-long window ending on end, as (start, end) ISO dates."""
    return (date.add_days(end, -(days - 1)), end)
`;

export const mockScriptVersions: Record<string, ScriptVersion[]> = {
  "script-008": [
    {
      id: "sver-008-v5",
      script_id: "script-008",
      version: 5,
      display_name: "Audience Export",
      description: "Copies the campaign's audience to the mailing service each night.",
      source: audienceExportSource,
      author: "sam@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(3),
    },
  ],
  "script-007": [
    {
      id: "sver-007-v1",
      script_id: "script-007",
      version: 1,
      display_name: "Sync Query Templates",
      description: "Checks each new version of the query templates and files the ones that changed.",
      source: syncTemplatesSource,
      author: "sam@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(3),
    },
  ],
  "script-006": [
    {
      id: "sver-006-v2",
      script_id: "script-006",
      version: 2,
      display_name: "Date Windows",
      description: "The reporting windows the sales automations share.",
      source: dateWindowsSource,
      author: "sarah.chen@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(6),
    },
    {
      id: "sver-006-v1",
      script_id: "script-006",
      version: 1,
      display_name: "Date Windows",
      description: "The reporting windows the sales automations share.",
      source: dateWindowsSource,
      author: "sarah.chen@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(40),
    },
  ],
  "script-001": [
    {
      id: "sver-001-v2",
      script_id: "script-001",
      version: 2,
      display_name: "Daily Sales Report",
      description: "Yesterday's sales by region.",
      source: salesSource,
      author: "sarah.chen@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(31),
      // v2 changed what the report does, agreed with the person it runs for
      // before it was saved (#1942), which the script page reads (#1943).
      change_summary:
        "The report now lists the regions by revenue, highest first, and remembers the last day it covered so a missed day is reported the next morning.",
      change_agreed_by: "sarah.chen@example.com",
      change_agreed_at: daysAgo(31),
      by_agent: true,
      // One change across three automations (#3200), one of them since deleted.
      saved_together: {
        scripts: [
          { id: "script-001", name: "daily-sales-report", version: 2 },
          { id: "script-006", name: "date-windows", version: 2 },
        ],
        others: 1,
      },
    },
    {
      id: "sver-001-v1",
      script_id: "script-001",
      version: 1,
      display_name: "Daily Sales Report",
      description: "First draft.",
      // The first draft ordered by region and carried nothing to the next run;
      // v2 added the state (#1537), which is what comparing the two shows
      // (#1908).
      source: salesSource.replace("ORDER BY revenue DESC", "ORDER BY region").split("\n# The day this run covered")[0] ?? "",
      author: "sarah.chen@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(61),
    },
  ],
  "script-002": [
    {
      id: "sver-002-v1",
      script_id: "script-002",
      version: 1,
      display_name: "Dormant Accounts",
      description: "Accounts with no orders in 90 days.",
      source: churnSource,
      author: "marcus.webb@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(9),
    },
  ],
  "script-004": [
    {
      id: "sver-004-v1",
      script_id: "script-004",
      version: 1,
      display_name: "My Margin Check",
      description: "Margin by product line.",
      source: `rows = platform.query(connection="acme-finance", sql="SELECT line, margin_pct FROM finance.margins")\nplatform.export(name="my-margins", format="csv", rows=rows["rows"])\n`,
      author: "sarah.chen@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(1),
    },
  ],
  "script-005": [
    {
      id: "sver-005-v1",
      script_id: "script-005",
      version: 1,
      display_name: "Nightly Orders Load",
      description: "Stages each day's orders and refreshes the sales summary.",
      source: ordersLoadSource,
      author: "sarah.chen@example.com",
      author_roles: ["analyst"],
      status: "applied",
      created_at: daysAgo(2),
    },
  ],
  "script-003": [
    {
      id: "sver-003-v5",
      script_id: "script-003",
      version: 5,
      display_name: "Warehouse Freshness Check",
      description: "Row counts and max load timestamps.",
      source: `rows = platform.query(connection="acme-warehouse", sql="SELECT table_name, loaded_at FROM ops.loads")\nplatform.export(name="freshness", format="csv", rows=rows["rows"])\n`,
      author: "sarah.chen@example.com",
      author_roles: ["data_engineer"],
      status: "applied",
      created_at: daysAgo(22),
    },
  ],
};

// One detail payload per version the history points at, keyed "<scriptID>/<n>":
// the snapshot, what a static read of its source found, and — where somebody
// has executed this exact source — the account of that run (#1364).
export const mockScriptVersionDetails: Record<string, VersionDetail> = {
  "script-001/2": {
    version: mockScriptVersions["script-001"]![0]!,
    referenced: {
      capabilities: ["platform.query", "platform.export"],
      connections: ["acme-warehouse"],
      destinations: ["portal"],
      dynamic_connections: false,
      dynamic_destinations: false,
    },
    dry_run: {
      id: "dpx_draft_001",
      script_id: "script-001",
      requested_by: "sarah.chen@example.com",
      status: "succeeded",
      log: "reading yesterday's rows\n1,284 rows for 2026-08-17",
      metrics: { steps: 1042, duration_ms: 1830, queries: 1, exports: 1 },
      outputs: [
        {
          name: "daily_sales",
          destination: "portal",
          format: "csv",
          row_count: 1_284,
          bytes: 48_213,
        },
      ],
      created_at: daysAgo(3),
    },
  },
  "script-001/1": {
    version: mockScriptVersions["script-001"]![1]!,
    referenced: {
      capabilities: ["platform.query", "platform.export"],
      connections: ["acme-warehouse"],
      destinations: ["portal"],
      dynamic_connections: false,
      dynamic_destinations: false,
    },
  },
  "script-002/1": {
    version: mockScriptVersions["script-002"]![0]!,
    referenced: {
      capabilities: ["platform.query", "platform.export"],
      connections: ["acme-warehouse"],
      destinations: ["acme-crm-drop", "portal"],
      dynamic_connections: false,
      dynamic_destinations: false,
    },
    findings: [
      {
        severity: "warning",
        line: 8,
        message: "print() output is captured on the run record and truncated at 64KB.",
        hint: "Anything larger than a log belongs in an export.",
      },
    ],
  },
  "script-003/5": {
    version: mockScriptVersions["script-003"]![0]!,
    referenced: {
      capabilities: ["platform.query", "platform.export"],
      connections: ["acme-warehouse"],
      destinations: ["portal"],
      dynamic_connections: false,
      dynamic_destinations: false,
    },
  },
};

// mockReachableConnections is the deployment's connection inventory as the
// enumerator reports it (#1361).
//
// It carries one name under two kinds, which is legitimate and is what made the
// route answer differently on each call (#1384). The server serves only the
// kind a connection parameter can name, so "acme-lake" appears here and never
// in a response.
export const mockReachableConnections: ScriptConnectionChoice[] = [
  { name: "acme-warehouse", kind: "trino", description: "Production Trino warehouse" },
  { name: "acme-reporting", kind: "trino", description: "Reporting replica" },
  { name: "acme-lake", kind: "s3", description: "Raw object store" },
  { name: "acme-warehouse", kind: "s3", description: "Warehouse exports bucket" },
];

// mockBindableConnections is what the connections route actually serves: the
// inventory narrowed to the kind a connection parameter binds to.
export const mockBindableConnections: ScriptConnectionChoice[] = mockReachableConnections.filter(
  (c) => c.kind === "trino",
);

// mockConnectionNames is the distinct names the inventory holds. The static
// validator reports the connection names a script's SOURCE references, with no
// kind narrowing — that narrowing belongs to the picker — so the names are what
// it works from, deduplicated because one name may be carried by two kinds.
export const mockConnectionNames: string[] = [
  ...new Set(mockReachableConnections.map((c) => c.name)),
];

// ---------------------------------------------------------------------------
// Portal script pages (#1290): the owner's view of the same scripts — their
// cadence, their runs, and what those runs produced.
// ---------------------------------------------------------------------------

const hoursAgo = (n: number) => new Date(now.getTime() - n * 3_600_000).toISOString();
const minutesAgo = (n: number) => new Date(now.getTime() - n * 60_000).toISOString();
const hoursAhead = (n: number) => new Date(now.getTime() + n * 3_600_000).toISOString();

export const mockScriptSchedules: Record<string, ScriptSchedule> = {
  "script-001": {
    id: "sched-001",
    script_id: "script-001",
    cron_spec: "0 7 * * 1-5",
    timezone: "America/Los_Angeles",
    // The binding a fire passes, with the token as written: it expands to the
    // day of the fire, which is what makes a scheduled run reproducible.
    params: { report_date: "${fire_date}" },
    enabled: true,
    next_run_at: hoursAhead(22),
    last_fire_at: hoursAgo(2),
    missed_fires: 0,
  },
  // Somebody else's monthly review, in another zone: what the Schedules tab
  // (#1891) files under its long-term axis, drawn at the viewer's local time.
  "script-002": {
    id: "sched-002",
    script_id: "script-002",
    cron_spec: "0 6 1 * *",
    timezone: "America/New_York",
    params: { cutoff: "${fire_date}" },
    enabled: true,
    next_run_at: hoursAhead(12 * 24),
    missed_fires: 0,
  },
  "script-003": {
    id: "sched-003",
    script_id: "script-003",
    cron_spec: "*/30 * * * *",
    timezone: "UTC",
    enabled: false,
    last_fire_at: daysAgo(6),
    missed_fires: 2,
  },
};

// The run history of the daily report: a success this morning, the failure that
// woke somebody yesterday, a fire skipped because the previous run was still
// going, and an older success. Between them they are every terminal state a run
// history has to be able to show.
export const mockScriptRuns: Record<string, ScriptRun[]> = {
  // A run left from an automation that was deleted (#3226).
  "3f2b6c1e-8d4a-4b8e-9f1a-19c04e770000": [
    {
      id: "run-gone-001",
      status: "succeeded",
      trigger: "schedule",
      version: 1,
      fire_time: hoursAgo(8),
      started_at: hoursAgo(8),
      finished_at: hoursAgo(8),
      duration_ms: 41_000,
      output_count: 0,
    },
  ],
  "script-001": [
    {
      id: "run-001",
      status: "succeeded",
      trigger: "schedule",
      version: 2,
      fire_time: hoursAgo(2),
      started_at: hoursAgo(2),
      finished_at: hoursAgo(2),
      duration_ms: 8_420,
      output_count: 1,
    },
    {
      id: "run-002",
      status: "failed",
      trigger: "schedule",
      version: 2,
      fire_time: hoursAgo(26),
      started_at: hoursAgo(26),
      finished_at: hoursAgo(26),
      duration_ms: 3_110,
      error: "platform.query: connection \"acme-warehouse\" refused the query: relation \"sales.orders\" does not exist",
      output_count: 0,
      looked_at: hoursAgo(25),
      looked_by: "sarah.chen@example.com",
      looked_note: "The nightly load had dropped sales.orders and was still running. It finished at 4 AM and a new run succeeded.",
    },
    {
      id: "run-003",
      status: "skipped_overlap",
      trigger: "schedule",
      version: 2,
      fire_time: hoursAgo(50),
      duration_ms: 0,
      output_count: 0,
    },
    {
      id: "run-004",
      status: "succeeded",
      trigger: "tool",
      version: 2,
      fire_time: hoursAgo(74),
      started_at: hoursAgo(74),
      finished_at: hoursAgo(74),
      duration_ms: 9_050,
      output_count: 1,
      requested_by: "sarah.chen@example.com",
    },
  ],
  "script-002": [],
  "script-008": mockPlannedRuns,
  "script-007": mockFileRuns,
  // A run whose worker stopped reporting (#1860), a run failed by an upstream
  // that was briefly unavailable (#1859), and a success. The newest is still
  // running, so the listing does not count the script as failing.
  "script-004": [
    {
      id: "run-201",
      status: "running",
      trigger: "schedule",
      version: 1,
      fire_time: minutesAgo(24),
      started_at: minutesAgo(24),
      duration_ms: 0,
      output_count: 0,
      liveness: "unresponsive",
    },
    {
      id: "run-200",
      status: "failed",
      trigger: "schedule",
      version: 1,
      fire_time: hoursAgo(24),
      started_at: hoursAgo(24),
      finished_at: hoursAgo(24),
      duration_ms: 54_000,
      error: "in platform.call: upstream request: context deadline exceeded (Client.Timeout exceeded while awaiting headers)",
      output_count: 0,
      cause: "upstream",
      retryable: true,
    },
    {
      id: "run-199",
      status: "succeeded",
      trigger: "schedule",
      version: 1,
      fire_time: hoursAgo(48),
      started_at: hoursAgo(48),
      finished_at: hoursAgo(48),
      duration_ms: 41_000,
      output_count: 1,
    },
  ],
  "script-003": [
    // Its most recent run failed, which is what the listing's health line
    // counts and the one number a person opens that page to find (#1795). A
    // freshness check that cannot reach the warehouse is the ordinary shape of
    // that: the schedule keeps firing and the answer stops arriving.
    {
      id: "run-102",
      status: "failed",
      trigger: "schedule",
      version: 5,
      fire_time: hoursAgo(3),
      started_at: hoursAgo(3),
      finished_at: hoursAgo(3),
      duration_ms: 1_180,
      error:
        'platform.query: connection "acme-warehouse" refused the query: relation "ops.loads" does not exist',
      output_count: 0,
    },
    {
      id: "run-101",
      status: "succeeded",
      trigger: "schedule",
      version: 5,
      fire_time: daysAgo(6),
      started_at: daysAgo(6),
      finished_at: daysAgo(6),
      duration_ms: 2_400,
      output_count: 1,
    },
  ],
};

const salesRunLog = `binding report_date=2026-08-13
querying acme-warehouse
1,420 rows in 6.8s
exporting daily-sales as csv
wrote asset version 42
`;

export const mockScriptRunDetails: Record<string, ScriptRunDetail> = {
  ...mockPlannedRunDetails,
  ...mockFileRunDetails,
  // The run whose worker stopped reporting: taken over once already, its
  // second holder silent for six minutes with twelve left on its lease.
  "run-201": {
    id: "run-201",
    script_id: "script-004",
    version: 1,
    status: "running",
    trigger: "schedule",
    duration_ms: 0,
    output_count: 0,
    fire_time: minutesAgo(24),
    scheduled_for: minutesAgo(24),
    started_at: minutesAgo(24),
    params: {},
    log: "",
    metrics: { steps: 0, duration_ms: 0, queries: 0, exports: 0 },
    outputs: [],
    attempt: 2,
    liveness: "unresponsive",
    reclaims: 1,
    locked_by: "worker-7f3a91c2d4e5b608",
    locked_until: minutesAgo(-12),
    claimed_at: minutesAgo(8),
    heartbeat_at: minutesAgo(6),
    attempts: [
      {
        attempt: 1,
        worker: "worker-0c1d2e3f4a5b6c7d",
        claimed_at: minutesAgo(24),
        ended_at: minutesAgo(9),
        outcome: "lease_expired",
      },
    ],
    created_at: minutesAgo(24),
  },
  "run-200": {
    id: "run-200",
    script_id: "script-004",
    version: 1,
    status: "failed",
    trigger: "schedule",
    duration_ms: 54_000,
    output_count: 0,
    fire_time: hoursAgo(24),
    scheduled_for: hoursAgo(24),
    started_at: hoursAgo(24),
    finished_at: hoursAgo(24),
    params: {},
    error: "in platform.call: upstream request: context deadline exceeded (Client.Timeout exceeded while awaiting headers)",
    cause: "upstream",
    retryable: true,
    log: "upstream answered 429 Too Many Requests to api_export; waited 1s and retried (1 of 3)\n",
    metrics: { steps: 910, duration_ms: 54_000, queries: 0, exports: 0, peak_memory_bytes: 48_234_496 },
    outputs: [],
    attempt: 1,
    reclaims: 0,
    attempts: [
      {
        attempt: 1,
        worker: "worker-7f3a91c2d4e5b608",
        claimed_at: hoursAgo(24),
        ended_at: hoursAgo(24),
        outcome: "finished",
        error: "in platform.call: upstream request: context deadline exceeded",
      },
    ],
    created_at: hoursAgo(24),
  },
  "run-001": {
    id: "run-001",
    script_id: "script-001",
    version: 2,
    status: "succeeded",
    trigger: "schedule",
    duration_ms: 8_420,
    output_count: 1,
    fire_time: hoursAgo(2),
    scheduled_for: hoursAgo(2),
    started_at: hoursAgo(2),
    finished_at: hoursAgo(2),
    params: { report_date: "2026-08-13" },
    log: salesRunLog,
    metrics: { steps: 1_284, duration_ms: 8_420, queries: 1, exports: 1 },
    arguments_not_kept_on: ["acme-ledger-api"],
    state_revision: 40,
    state_read: { synced_through: "2026-08-12", rows: 1_388 },
    state_written: { synced_through: "2026-08-13", rows: 1_420 },
    state_revision_written: 41,
    // The answer the run handed back with platform.result (#1845).
    result: { rows: 1_420, net_sales: "98304.50", report_date: "2026-08-13" },
    outputs: [
      {
        name: "daily-sales",
        destination: "portal",
        asset_id: "asset-1",
        asset_version: 42,
        format: "csv",
        row_count: 1_420,
        bytes: 98_304,
      },
    ],
    attempt: 1,
    created_at: hoursAgo(2),
  },
  "run-002": {
    id: "run-002",
    script_id: "script-001",
    version: 2,
    status: "failed",
    trigger: "schedule",
    duration_ms: 3_110,
    output_count: 0,
    looked_at: hoursAgo(25),
    looked_by: "sarah.chen@example.com",
    looked_note: "The nightly load had dropped sales.orders and was still running. It finished at 4 AM and a new run succeeded.",
    fire_time: hoursAgo(26),
    scheduled_for: hoursAgo(26),
    started_at: hoursAgo(26),
    finished_at: hoursAgo(26),
    params: { report_date: "2026-08-12" },
    error:
      'platform.query: connection "acme-warehouse" refused the query: relation "sales.orders" does not exist\n  at daily-sales-report.star:3:9 in <toplevel>',
    log: "binding report_date=2026-08-12\nquerying acme-warehouse\n",
    metrics: { steps: 61, duration_ms: 3_110, queries: 1, exports: 0 },
    outputs: [],
    attempt: 1,
    created_at: hoursAgo(26),
  },
  "run-003": {
    id: "run-003",
    script_id: "script-001",
    version: 2,
    status: "skipped_overlap",
    trigger: "schedule",
    duration_ms: 0,
    output_count: 0,
    fire_time: hoursAgo(50),
    scheduled_for: hoursAgo(50),
    metrics: { steps: 0, duration_ms: 0, queries: 0, exports: 0 },
    outputs: [],
    attempt: 0,
    created_at: hoursAgo(50),
  },
  "run-004": {
    id: "run-004",
    script_id: "script-001",
    version: 2,
    status: "succeeded",
    trigger: "tool",
    duration_ms: 9_050,
    output_count: 2,
    fire_time: hoursAgo(74),
    scheduled_for: hoursAgo(74),
    started_at: hoursAgo(74),
    finished_at: hoursAgo(74),
    requested_by: "sarah.chen@example.com",
    params: { report_date: "2026-08-11" },
    log: salesRunLog.replace("2026-08-13", "2026-08-11").replace("version 42", "version 41"),
    log_truncated: true,
    metrics: { steps: 1_301, duration_ms: 9_050, queries: 1, exports: 1 },
    outputs: [
      {
        name: "daily-sales",
        destination: "portal",
        asset_id: "asset-1",
        asset_version: 41,
        format: "csv",
        row_count: 1_402,
        bytes: 97_112,
      },
      {
        name: "daily-sales",
        destination: "acme-crm-drop",
        bucket: "acme-exports",
        key: "sales/2026/08/11/daily-sales.csv",
        format: "csv",
        row_count: 1_402,
        bytes: 97_112,
      },
    ],
    attempt: 1,
    created_at: hoursAgo(74),
  },
  "run-101": {
    id: "run-101",
    script_id: "script-003",
    version: 5,
    status: "succeeded",
    trigger: "schedule",
    duration_ms: 2_400,
    output_count: 1,
    fire_time: daysAgo(6),
    scheduled_for: daysAgo(6),
    started_at: daysAgo(6),
    finished_at: daysAgo(6),
    log: "checked 38 tables\n",
    metrics: { steps: 402, duration_ms: 2_400, queries: 1, exports: 1 },
    outputs: [
      {
        name: "freshness",
        destination: "portal",
        asset_id: "asset-2",
        asset_version: 12,
        format: "csv",
        row_count: 38,
        bytes: 4_096,
      },
    ],
    attempt: 1,
    created_at: daysAgo(6),
  },
};

// The contract each script resolves to. It is the same document an agent's
// fetch of an mcp:script reference returns, which is why the page reads it
// rather than assembling its own answer. The version is the latest saved one —
// the version a run executes — and the refusal is empty because every fixture
// script is in service.
export const mockScriptContracts: Record<string, ScriptContract> = {
  // The library (#1941). Its refusal is the run gate's own text, and used_by
  // is the scripts whose current source loads it.
  "script-006": {
    id: "script-006",
    name: "date-windows",
    display_name: "Date Windows",
    description: "The reporting windows the sales automations share.",
    owner_email: "sarah.chen@example.com",
    tags: [],
    status: "active",
    enabled: true,
    params: [],
    version: 2,
    refusal:
      'the script is a library, which other scripts load as load("lib:<name>@<version>", ...) and which is never run or scheduled itself; run its tests with manage_script command=test',
    library: true,
    loads: [],
    used_by: [
      {
        script_id: "script-001",
        name: "daily-sales-report",
        display_name: "Daily Sales Report",
        owner_email: "sarah.chen@example.com",
        version: 2,
      },
    ],
  },
  "script-001": {
    id: "script-001",
    name: "daily-sales-report",
    display_name: "Daily Sales Report",
    description: salesDescription,
    owner_email: "sarah.chen@example.com",
    category: "reporting",
    tags: ["sales", "weekly"],
    status: "active",
    enabled: true,
    params: [
      {
        name: "report_date",
        type: "date",
        description: "The business date to report on; the schedule pins it to the fire time.",
        required: true,
      },
      {
        name: "source",
        type: "connection",
        description: "Which warehouse the day's rows are read from.",
        required: true,
      },
    ],
    version: 2,
    schedules: [{
      cron_spec: "0 7 * * 1-5",
      timezone: "America/Los_Angeles",
      enabled: true,
      next_run_at: hoursAhead(22),
    }],
    last_successful_run: {
      run_id: "run-001",
      version: 2,
      finished_at: hoursAgo(2),
      outputs: [
        {
          name: "daily-sales",
          kind: "portal_asset",
          destination: "portal",
          format: "csv",
          row_count: 1_420,
          bytes: 98_304,
          asset_id: "asset-1",
          asset_version: 42,
        },
      ],
    },
    state: { reads_state: false, saves_state: true, revision: 41, updated_at: hoursAgo(2) },
  },
  "script-002": {
    id: "script-002",
    name: "dormant-accounts",
    display_name: "Dormant Accounts",
    description: "Accounts with no orders in 90 days, for the retention review.",
    owner_email: "marcus.webb@example.com",
    category: "reporting",
    tags: ["retention"],
    status: "active",
    enabled: true,
    params: [
      { name: "cutoff", type: "date", description: "Accounts idle since this date.", required: true },
    ],
    version: 1,
  },
  "script-004": {
    id: "script-004",
    name: "my-margin-check",
    display_name: "My Margin Check",
    description: "Margin by product line, for my own morning read.",
    owner_email: "sarah.chen@example.com",
    category: "finance",
    tags: ["margins"],
    status: "active",
    enabled: true,
    params: [],
    version: 1,
  },
  "script-008": {
    id: "script-008",
    name: "audience-export",
    display_name: "Audience Export",
    description: "Copies the campaign's audience to the mailing service each night.",
    owner_email: "sam@example.com",
    category: "operations",
    tags: [],
    status: "active",
    enabled: true,
    params: [],
    version: 5,
    state: { reads_state: false, saves_state: false, revision: 0 },
  },
  "script-007": {
    id: "script-007",
    name: "sync-templates",
    display_name: "Sync Query Templates",
    description: "Checks each new version of the query templates and files the ones that changed.",
    owner_email: "sam@example.com",
    category: "operations",
    tags: [],
    status: "active",
    enabled: true,
    params: [],
    version: 1,
    state: { reads_state: false, saves_state: false, revision: 0 },
  },
  "script-005": {
    id: "script-005",
    name: "nightly-orders-load",
    display_name: "Nightly Orders Load",
    description: "Stages each day's orders with the customers behind them, and refreshes the sales summary.",
    owner_email: "sarah.chen@example.com",
    category: "ingestion",
    tags: ["sales", "orders"],
    status: "active",
    enabled: true,
    params: [
      { name: "start", type: "date", description: "The first day to load when nothing has been saved yet.", required: false, default: "2026-08-01" },
      { name: "summary", type: "boolean", description: "Refresh the sales summary after staging.", required: false, default: true },
    ],
    version: 1,
    state: { reads_state: true, saves_state: true, revision: 0 },
  },
  "script-003": {
    id: "script-003",
    name: "warehouse-freshness",
    display_name: "Warehouse Freshness Check",
    description: "Row counts and max load timestamps per warehouse table.",
    owner_email: "sarah.chen@example.com",
    category: "operations",
    tags: ["freshness"],
    status: "active",
    enabled: true,
    params: [],
    version: 5,
    schedules: [{ cron_spec: "*/30 * * * *", timezone: "UTC", enabled: false }],
    last_successful_run: {
      run_id: "run-101",
      version: 5,
      finished_at: daysAgo(6),
      outputs: [
        {
          name: "freshness",
          kind: "portal_asset",
          destination: "portal",
          format: "csv",
          row_count: 38,
          bytes: 4_096,
          asset_id: "asset-2",
          asset_version: 12,
        },
      ],
    },
  },
};

// The state each script carries between runs (#1537), keyed by script id. A
// script absent here has never saved any and reads as revision 0 and {}.
export const mockScriptStates: Record<string, ScriptState> = {
  "script-001": {
    state: { synced_through: "2026-08-13", rows: 1_420 },
    revision: 41,
    updated_at: hoursAgo(2),
    run_id: "run-001",
  },
};
