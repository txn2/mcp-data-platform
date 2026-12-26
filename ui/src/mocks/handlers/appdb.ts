import { http, HttpResponse } from "msw";

import type { AppDBHealthSettings } from "@/api/admin/hooks";
import type { TableStats } from "@/api/appdb/health";
import type { UpkeepCommand } from "@/api/appdb/upkeep";
import { splitSql } from "@/pages/app-database/console/sql";
import { ago, ME } from "../data/appMake";
import { mockDatabase, runMockSql, type MockDatabase } from "../data/databases";
import { mockList, type MockList } from "../serverList";
import { problem } from "./answers";
import { mockPace } from "./appJobs";

// Application databases as the server answers for them: health, migrations,
// the console and upkeep (#3467 to #3469), and the settings of the alerts.

const ADMIN = "/api/v1/admin";
const AT = `${ADMIN}/connection-instances/appdb/:name`;

export const mockAppDBHealthSettings: AppDBHealthSettings = {
  recipients: { people: ["david.park@example.com", "lisa.chang@example.com"], personas: [], channels: ["store-operations"] }, interval_seconds: 300, history_days: 30, long_running_seconds: 60,
  transaction_id_age: { warning: 500_000_000, critical: 1_000_000_000 },
  idle_in_transaction_seconds: { warning: 300, critical: 1800 },
  connections_percent: { warning: 80, critical: 95 },
  invalid_indexes: { warning: 1, critical: 0 },
  dead_tuple_percent: { warning: 20, critical: 50 },
  drift_objects: { warning: 1, critical: 0 },
};

type Params = Record<string, string | readonly string[] | undefined>;
const of = (answer: (database: MockDatabase, request: Request, params: Params) => Response | Promise<Response>) =>
  ({ request, params }: { request: Request; params: Params }) => answer(mockDatabase(decodeURIComponent(String(params["name"]))), request, params);

const cleaned = (t: TableStats) => t.last_vacuum ?? t.last_autovacuum ?? "";
const counted = (t: TableStats) => t.last_analyze ?? t.last_autoanalyze ?? "";
const TABLES: MockList<TableStats> = {
  text: (t) => [t.schema, t.name],
  filters: { schema: (t) => [t.schema] },
  sorts: {
    name: (a, b) => a.name.localeCompare(b.name), size: (a, b) => a.size_bytes - b.size_bytes, rows: (a, b) => a.row_estimate - b.row_estimate, dead: (a, b) => a.dead_ratio - b.dead_ratio,
    vacuumed: (a, b) => cleaned(a).localeCompare(cleaned(b)), analyzed: (a, b) => counted(a).localeCompare(counted(b)),
  },
  id: (t) => `${t.schema}.${t.name}`,
};

const schemaIn = (database: MockDatabase, request: Request) => database.schemas.find((s) => s.name === (new URL(request.url).searchParams.get("schema") ?? "public"));

const STATEMENTS: Record<UpkeepCommand, string> = { analyze: "ANALYZE", vacuum: "VACUUM (ANALYZE)", vacuum_full: "VACUUM (FULL, ANALYZE)", reindex: "REINDEX TABLE CONCURRENTLY" };
let pid = 9000;

/** A run goes on for some looks at it, and then it is in the list of what was done. */
function settle(database: MockDatabase) {
  const over = database.running.filter((r) => r.since >= mockPace.looks);
  database.running = database.running.filter((r) => !over.includes(r));
  database.upkeep.unshift(...over.map((r) => r.item));
  database.running.forEach((r) => { r.since += 1; });
}

export const appdbHandlers = [
  http.get(`${AT}/health`, of((d) => HttpResponse.json({ ...d.health, generated_at: ago(0) }))),
  http.get(`${AT}/health/days`, of((d) => HttpResponse.json({ days: d.days }))),
  http.get(`${AT}/tables/list`, of((d, request) => mockList(request, d.tables, TABLES, { capped: false }))),
  http.post(`${AT}/backends/:pid/:signal`, of((d, _request, params) => {
    const its = Number(params["pid"]);
    const there = d.health.sessions?.some((s) => s.pid === its) || d.running.some((r) => r.pid === its);
    const stopped = d.running.find((r) => r.pid === its);
    if (stopped) {
      d.running = d.running.filter((r) => r !== stopped);
      d.upkeep.unshift({ ...stopped.item, done: false, reason: "stopped" });
    }
    d.health = {
      ...d.health, sessions: (d.health.sessions ?? []).filter((s) => s.pid !== its), blocking: (d.health.blocking ?? []).filter((b) => !b.blocked_by?.includes(its)),
      findings: (d.health.findings ?? []).filter((f) => f.pid !== its && !f.blocked_by?.includes(its)),
    };
    return HttpResponse.json({ signal: params["signal"], pid: its, sent: there });
  })),

  http.get(`${AT}/schemas`, of((d) => HttpResponse.json({ items: d.schemas.map(({ name, exists, tables, migrations, application }) => ({ name, exists, tables, migrations, application })) }))),
  http.get(`${AT}/migrations`, of((d, request) => {
    const schema = schemaIn(d, request);
    return schema ? HttpResponse.json(schema.report) : problem(400, "the database has no such schema");
  })),
  http.post(`${AT}/migrations/plan`, of((d, request) => {
    const tried = schemaIn(d, request)?.tried;
    if (!tried) return problem(400, "no migration waits");
    return "failure" in tried ? problem(400, "migration 9 failed: statement 1 of 2 (42701, duplicate_column)", tried) : HttpResponse.json(tried);
  })),
  http.get(`${AT}/drift`, of((d, request) => {
    const schema = schemaIn(d, request);
    return HttpResponse.json({ schemas: schema ? [{ schema: schema.name, checked: true, checked_at: ago(0), differences: [], ...schema.compared }] : [] });
  })),
  http.post(`${AT}/adopt`, of((d, request) => {
    const schema = schemaIn(d, request);
    if (!schema || schema.migrations > 0) return problem(409, "the schema is already managed by migrations");
    if (schema.takeOver?.adopted) {
      const at = ago(0);
      schema.migrations = 1;
      schema.compared = {};
      schema.report = {
        current_version: 1, drift: [], events: [{ event: "adopted", version: 1, actor: ME, at }],
        migrations: [{ version: 1, name: "baseline", state: "applied", up: "CREATE TABLE members (\n  id bigint PRIMARY KEY,\n  points integer NOT NULL\n);", transactional: true, applied_at: at, applied_by: ME, author: ME, created_at: at }],
      };
    }
    return HttpResponse.json({ schema: schema.name, version: 0, unsupported: [], differences: [], ...schema.takeOver });
  })),

  http.post(`${AT}/console`, of(async (_d, request) => {
    const { sql, read_only } = (await request.json()) as { sql: string; read_only?: boolean };
    return HttpResponse.json(runMockSql(splitSql(sql), read_only !== false));
  })),
  http.get(`${AT}/names`, of((d, request) => {
    const words = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    return HttpResponse.json({ items: d.names.filter((n) => `${n.table}.${n.column ?? ""}`.includes(words)), more: false });
  })),

  http.get(`${AT}/maintenance`, of((d) => {
    settle(d);
    return HttpResponse.json({ running: d.running.map((r) => ({ pid: r.pid, user: "store_app", statement: r.statement, seconds: 4 + r.since * 3, may_stop: true })), running_known: true, items: d.upkeep });
  })),
  http.post(`${AT}/maintenance`, of(async (d, request) => {
    const { command, table } = (await request.json()) as { command: UpkeepCommand; table?: string };
    pid += 1;
    const statement = `${STATEMENTS[command]}${table ? ` ${table.split(".").map((part) => `"${part}"`).join(".")}` : ""}`;
    const inUse = table === "public.sessions";
    const item = { id: `up-${pid}`, at: ago(0), by: ME, command, table, done: !inUse, duration_ms: 9000, reason: inUse ? ("table_in_use" as const) : undefined };
    d.running.push({ pid, statement, since: 0, item });
    return HttpResponse.json({ id: item.id, status: "running", statement, started_at: ago(0), stops_after_seconds: 600 }, { status: 202 });
  })),
  http.get(`${AT}/test-databases`, of((d) => HttpResponse.json(d.left))),
  http.post(`${AT}/test-databases/remove`, of((d) => {
    d.left = { ...d.left, databases: [], error: undefined, tried_at: ago(0) };
    return HttpResponse.json(d.left);
  })),

  http.get(`${ADMIN}/appdb-health/settings`, () => HttpResponse.json(mockAppDBHealthSettings)),
];
