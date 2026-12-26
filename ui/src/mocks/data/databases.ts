import type { Answered, Ran, SqlName } from "@/api/appdb/console";
import type { Finding, Health, HealthDay, TableStats } from "@/api/appdb/health";
import type { Compared, Migration, MigrationEvent, MigrationReport, SchemaRow, TakenOver, Tried } from "@/api/appdb/migrations";
import type { UpkeepDone } from "@/api/appdb/upkeep";
import type { TestLeftovers } from "@/api/admin/hooks";
import { ago, ME } from "./appMake";

// Two application databases of the mock portal. "acme-shop" has something of
// everything that can go wrong, one kind in each schema; "store-app", and any
// other, is well.

const ALEX = "david.park@example.com";
const MB = 1_000_000;

export interface MockSchema extends SchemaRow {
  report: MigrationReport;
  compared: Partial<Compared>;
  /** What a try of the waiting ones answers, or what the database said. */
  tried?: Tried | { failure: object };
  takeOver?: Partial<TakenOver>;
}

export interface MockDatabase {
  health: Health;
  days: HealthDay[];
  tables: TableStats[];
  schemas: MockSchema[];
  names: SqlName[];
  upkeep: UpkeepDone[];
  running: { pid: number; statement: string; since: number; item: UpkeepDone }[];
  left: TestLeftovers;
}

type Step = [name: string, up: string, down: string, alone?: boolean];
const STEPS: Step[] = [
  ["orders", "CREATE TABLE orders (\n  id bigint PRIMARY KEY,\n  customer_id bigint NOT NULL,\n  total numeric(10,2) NOT NULL\n);", "DROP TABLE orders;"],
  ["order_lines", "CREATE TABLE order_lines (\n  order_id bigint NOT NULL REFERENCES orders (id),\n  item text NOT NULL,\n  count integer NOT NULL\n);", "DROP TABLE order_lines;"],
  ["customers", "CREATE TABLE customers (\n  id bigint PRIMARY KEY,\n  name text NOT NULL,\n  phone text\n);", "DROP TABLE customers;"],
  ["orders_customer_idx", "CREATE INDEX CONCURRENTLY orders_customer_idx ON orders (customer_id);", "DROP INDEX CONCURRENTLY IF EXISTS orders_customer_idx;", true],
  ["coupons", "CREATE TABLE coupons (\n  code text PRIMARY KEY,\n  percent integer NOT NULL\n);", "DROP TABLE coupons;"],
  ["order_status", "ALTER TABLE orders ADD COLUMN status text NOT NULL DEFAULT 'open';", "ALTER TABLE orders DROP COLUMN status;"],
  ["payments", "CREATE TABLE payments (\n  id bigint PRIMARY KEY,\n  order_id bigint NOT NULL REFERENCES orders (id),\n  amount numeric(10,2) NOT NULL\n);", "DROP TABLE payments;"],
  ["old_notes", "ALTER TABLE orders DROP COLUMN IF EXISTS note_old;", ""],
];
const WAITING: Step[] = [
  ["delivery_day", "ALTER TABLE orders ADD COLUMN delivery_day date;\nALTER TABLE orders ADD CONSTRAINT delivery_day_ok CHECK (delivery_day > '2020-01-01') NOT VALID;", "ALTER TABLE orders DROP COLUMN delivery_day;"],
  ["deliveries", "CREATE TABLE deliveries (\n  id bigint PRIMARY KEY,\n  order_id bigint NOT NULL REFERENCES orders (id),\n  driver text\n);", "DROP TABLE deliveries;"],
  ["orders_day_idx", "CREATE INDEX CONCURRENTLY orders_day_idx ON orders (delivery_day);", "DROP INDEX CONCURRENTLY IF EXISTS orders_day_idx;", true],
];

function migration([name, up, down, alone]: Step, version: number, state: Migration["state"], before: number): Migration {
  const made = { version, name, up, down, transactional: !alone, state, author: ME, created_at: ago(before + 7) };
  return state === "pending" ? made : { ...made, applied_at: ago(before), applied_by: version % 3 ? ME : ALEX };
}

/** So many applied ones and so many that wait, with the history they have. */
function reportOf(applied: number, waiting: number, more: Partial<MigrationReport> = {}): MigrationReport {
  const migrations = [
    ...Array.from({ length: applied }, (_, i) => migration(STEPS[i] ?? [`region_${i - 7}_stock`, `CREATE TABLE region_${i - 7}_stock (\n  day date NOT NULL,\n  item text NOT NULL\n);`, `DROP TABLE region_${i - 7}_stock;`], i + 1, "applied", 9000 * (applied - i))),
    ...WAITING.slice(0, waiting).map((step, i) => migration(step, applied + i + 1, "pending", 400 - i * 5)),
  ];
  const events = migrations.flatMap((m): MigrationEvent[] => [
    ...(m.applied_at ? [{ event: "applied", version: m.version, actor: m.applied_by, at: m.applied_at, duration_ms: 40 + ((m.version * 37) % 900) }] : []),
    { event: "added", version: m.version, actor: m.author, at: m.created_at },
  ]).sort((a, b) => b.at.localeCompare(a.at));
  return { current_version: applied, migrations, drift: [], events, ...more };
}

const DIFFERENT: Compared["differences"] = [
  { kind: "index", object: "orders.orders_total_idx", change: "added", live: "CREATE INDEX orders_total_idx ON orders USING btree (total)" },
  { kind: "table", object: "orders_backup_november", change: "added" },
  { kind: "column", object: "customers.phone", change: "missing", expected: "text" },
  { kind: "column", object: "coupons.percent", change: "changed", live: "numeric(5,2) NOT NULL", expected: "integer NOT NULL" },
  { kind: "function", object: "order_total(bigint)", change: "changed", live: "SELECT sum(count * price) * 0.95 FROM order_lines WHERE order_id = $1", expected: "SELECT sum(count * price) FROM order_lines WHERE order_id = $1" },
];

const TRIED: Tried = {
  migrations: [9, 10], unplanned: [11],
  locks: [{ relation: "shop.orders", mode: "AccessExclusiveLock" }, { relation: "shop.orders", mode: "ShareRowExclusiveLock" }, { relation: "shop.deliveries", mode: "AccessExclusiveLock" }],
  objects: [
    { kind: "column", schema: "shop", table: "orders", name: "delivery_day", change: "new", definition: "date" },
    { kind: "constraint", schema: "shop", table: "orders", name: "delivery_day_ok", change: "new" },
    { kind: "table", schema: "shop", name: "deliveries", change: "new" },
  ],
};

const FAILS = {
  failure: { migration: 9, statement: 1, statements: 2, sql: "ALTER TABLE orders ADD COLUMN delivery_day date", sqlstate: "42701", condition: "duplicate_column", message: 'column "delivery_day" of relation "orders" already exists' },
};

const app = (id: string, name: string, ...environments: string[]) => ({ id, name, environments });
const managed = (name: string, application: SchemaRow["application"], report: MigrationReport, more: Partial<MockSchema> = {}): MockSchema =>
  ({ name, exists: true, tables: 7, migrations: report.migrations?.length ?? 0, application, report, compared: {}, ...more });
const unmanaged = (name: string, tables: number, takeOver: Partial<TakenOver>): MockSchema =>
  ({ name, exists: true, tables, migrations: 0, application: null, report: reportOf(0, 0), compared: { checked: false, why: "no_migrations" }, takeOver });

const troubled = (): MockSchema[] => {
  const failed = reportOf(8, 1);
  failed.events = [{ event: "failed", version: 9, actor: ME, at: ago(35), detail: "release: statement 1 of 2 (55P03, lock_not_available)" }, ...failed.events!];
  const changed = reportOf(8, 0, { drift: [{ version: 8, kind: "changed", reason: "the checksum differs" }] });
  changed.migrations![7]!.state = "drift";
  return [
    managed("shop", app("app-shop", "shop", "prod"), reportOf(8, 3), { tried: TRIED, compared: { differences: DIFFERENT } }),
    managed("shop_dev", app("app-shop", "shop", "dev"), reportOf(8, 3), { tried: FAILS }),
    managed("stock", app("app-stock", "stock-count", "test", "prod"), failed, { tried: { ...TRIED, migrations: [9], unplanned: [] } }),
    managed("loyalty", app("app-loyalty", "loyalty-cards", "prod"), changed, { compared: { checked: false, why: "record_differs" } }),
    managed("wh", app("app-warehouse", "warehouse", "prod"), reportOf(0, 1), { compared: { checked: false, why: "not_applied" } }),
    managed("regions", app("app-regions", "regions", "prod"), reportOf(214, 0), { compared: { checked: false, why: "may_not_create_databases" } }),
    managed("old_orders", null, reportOf(4, 0)),
    unmanaged("points", 11, { adopted: true, version: 1 }),
    unmanaged("members", 3, { adopted: false, unsupported: [{ kind: "aggregate", name: "points_total(integer)" }, { kind: "rule", name: "members_log" }] }),
    unmanaged("views", 2, { adopted: false, differences: [{ kind: "view", object: "members_with_points", change: "changed", live: "SELECT id, name, points FROM members WHERE points > 0 ORDER BY points", expected: "SELECT id, name, points FROM members WHERE points > 0" }] }),
  ];
};

const table = (name: string, size: number, rows: number, dead: number, cleaned: number): TableStats => ({
  schema: "public", name, size_bytes: size * MB, row_estimate: rows, dead_tuples: Math.round(rows * dead), dead_ratio: dead,
  ...(cleaned ? { last_autovacuum: ago(cleaned), last_autoanalyze: ago(cleaned + 30) } : {}),
});
const TABLES = () => [
  table("orders", 2100, 4_210_334, 0.04, 300), table("order_lines", 1400, 12_804_110, 0.03, 600), table("sessions", 620, 1_804_220, 0.06, 720), table("customers", 310, 402_118, 0.02, 1500),
  table("payments", 240, 980_440, 0.01, 2900), table("stock_moves", 180, 1_220_400, 0.05, 1100), table("addresses", 96, 388_204, 0.02, 4400), table("coupons", 12, 20_110, 0.08, 1500),
  table("stores", 0.9, 204, 0.1, 17_000), table("settings", 0.2, 38, 0, 0),
];
const COLUMNS: Record<string, string[]> = { orders: ["id", "customer_id", "total", "status"], customers: ["id", "name", "phone"], stores: ["id", "name", "region"], coupons: ["code", "percent"] };
const namesIn = (tables: TableStats[]): SqlName[] => tables.flatMap((t) => [
  { schema: t.schema, table: t.name, text: t.name },
  ...(COLUMNS[t.name] ?? []).map((column) => ({ schema: t.schema, table: t.name, column, type: column === "total" ? "numeric" : "text", text: column })),
]);

const FINDINGS: Finding[] = [
  { kind: "blocking", level: "critical", pid: 48_390, value: 120, blocked_by: [4242] },
  { kind: "idle_in_transaction", level: "warning", pid: 4242, value: 840, threshold: 300 },
  { kind: "long_running", level: "warning", pid: 5120, value: 240, threshold: 60 },
  { kind: "connections", level: "warning", value: 84, threshold: 80 },
  { kind: "transaction_id_age", level: "warning", value: 612_000_000, threshold: 500_000_000 },
  { kind: "dead_tuples", level: "warning", table: "public.sessions", value: 31, threshold: 20 },
  { kind: "invalid_index", level: "warning", table: "public.orders", index: "public.orders_day_idx", value: 1 },
  { kind: "drift", level: "warning", value: 5, threshold: 1 },
  { kind: "unused_index", level: "info", table: "public.orders", index: "public.orders_note_idx", value: 0, size_bytes: 118 * MB },
  { kind: "duplicate_index", level: "info", table: "public.coupons", value: 2, indexes: ["public.coupons_pkey", "public.coupons_code_idx"] },
];

const QUERIES = [
  { query_id: "101", calls: 184_220, total_ms: 2_026_420, mean_ms: 11, max_ms: 820, rows: 921_100, query: "SELECT *\nFROM orders\nWHERE customer_id = $1\nORDER BY placed_at DESC\nLIMIT $2" },
  { query_id: "102", calls: 912_044, total_ms: 820_840, mean_ms: 0.9, max_ms: 140, rows: 912_044, query: "UPDATE sessions SET seen_at = now() WHERE id = $1" },
  { query_id: "103", calls: 38, total_ms: 608_000, mean_ms: 16_000, max_ms: 21_000, rows: 76_000, query: "SELECT customer_id, sum(total) FROM orders JOIN order_lines USING (order_id) GROUP BY customer_id" },
  { query_id: "104", calls: 604_110, total_ms: 241_644, mean_ms: 0.4, max_ms: 95, rows: 604_110, query: "INSERT INTO order_lines (order_id, item, count, price) VALUES ($1, $2, $3, $4)" },
  { query_id: "105", calls: 21_040, total_ms: 42_080, mean_ms: 2, max_ms: 31, rows: 42_080, query: "SELECT id, name FROM stores WHERE region = $1" },
  { query_id: "106", calls: 402, total_ms: 30_954, mean_ms: 77, max_ms: 410, rows: 80_400, query: "DELETE FROM sessions WHERE seen_at < $1" },
  { query_id: "107", calls: 12, total_ms: 1200, mean_ms: 100, max_ms: 180, rows: 12, query: "SELECT count(*) FROM coupons" },
];

const healthOf = (trouble: boolean): Health => ({
  generated_at: ago(0.2), status: trouble ? "critical" : "healthy", findings: trouble ? FINDINGS : [],
  server: { version: "17.2", database: "store_app", size_bytes: 5_400 * MB, tables: 10, transaction_id_age: trouble ? 612_000_000 : 212_000_000, cache_hit_ratio: 0.993, in_recovery: false, stats_reset: ago(74_000) },
  connections: { max: 100, total: trouble ? 84 : 23 },
  sessions: trouble ? [
    { pid: 4242, user: "shop_app", application: "price-import", state: "idle in transaction", seconds: 900, state_seconds: 840, query: "UPDATE orders SET total = total WHERE id = 7", may_stop: true },
    { pid: 5120, user: "reporting", application: "", state: "active", seconds: 260, state_seconds: 240, query: "SELECT customer_id, sum(total) FROM orders GROUP BY customer_id", may_stop: false },
  ] : [],
  blocking: trouble ? [{
    pid: 48_390, user: "shop_app", application: "order-intake", query: "UPDATE orders SET status = 'sent' WHERE id = 7", seconds: 120, blocked_by: [4242], may_stop: true,
    holders: [{ pid: 4242, user: "shop_app", application: "price-import", state: "idle in transaction", seconds: 900, state_seconds: 840, query: "UPDATE orders SET total = total WHERE id = 7", may_stop: true }],
  }] : [],
  statements: { installed: true, since: ago(74_000), top: QUERIES, hidden_other_roles: trouble ? 14 : 0 },
  extensions: [{ name: "pgcrypto", version: "1.3" }, { name: "pg_trgm", version: "1.6" }, { name: "pg_stat_statements", version: "1.11" }],
  errors: [],
  drift: { checked_at: ago(6), differences: trouble ? 5 : 0, schemas: trouble ? ["shop"] : [], unchecked: [] },
});

const isoDay = (back: number) => {
  const at = new Date();
  at.setDate(at.getDate() - back);
  return `${at.getFullYear()}-${String(at.getMonth() + 1).padStart(2, "0")}-${String(at.getDate()).padStart(2, "0")}`;
};
const daysOf = (trouble: boolean): HealthDay[] =>
  [6, 5, 4, 3, 2, 1, 0].filter((back) => !trouble || back !== 4).map((back) => ({
    date: isoDay(back), size_bytes: (5400 - back * 35) * MB, idle_in_transaction: trouble && back < 2 ? 2 : 0, dead_percent: trouble ? 31 - back * 3 : 10, dead_table: trouble ? "public.sessions" : "public.stores", connections: 23,
  }));

const leftIn = (name: string, count: number): TestLeftovers => ({
  connection: name, limit: 20, stopped: false, tried_at: ago(6), every_seconds: 600, error: count ? 'database "mcpc_1797950000_a81f03c2" is being accessed by other users' : undefined,
  databases: Array.from({ length: count }, (_, i) => ({ name: `mcpc_179795${i}000_a81f03c${i}`, created_at: ago(120 + i * 47), size_bytes: (8 + i) * MB, half_removed: i === 1 })),
});

function make(name: string): MockDatabase {
  const trouble = name === "acme-shop";
  const tables = TABLES();
  if (trouble) tables[2] = table("sessions", 620, 1_804_220, 0.31, 9000);
  return {
    health: healthOf(trouble), days: daysOf(trouble), tables, names: namesIn(tables), running: [], left: leftIn(name, trouble ? 5 : 0),
    schemas: trouble ? troubled() : [managed("public", app("app-shop", "shop", "prod"), reportOf(8, 0)), managed("public_dev", app("app-shop", "shop", "dev"), reportOf(8, 0))],
    upkeep: trouble ? [
      { id: "up-1", at: ago(50), by: ME, command: "vacuum", table: "public.sessions", done: false, duration_ms: 5000, reason: "table_in_use" },
      { id: "up-2", at: ago(1500), by: ALEX, command: "analyze", done: true, duration_ms: 14_000 },
      { id: "up-3", at: ago(9000), by: ME, command: "reindex", table: "public.orders", done: false, duration_ms: 600_000, reason: "too_long" },
      { id: "up-4", at: ago(20_000), by: ME, command: "reindex", table: "public.customers", done: false, duration_ms: 41_000, reason: "failed", said: "postgres: statement failed with SQLSTATE 23505 (unique_violation); constraint customers_email_key; table customers" },
      { id: "up-5", at: ago(20_000), by: ME, command: "vacuum_full", table: "public.coupons", done: true, duration_ms: 65_000 },
    ] : [],
  };
}

const databases = new Map<string, MockDatabase>();
export function mockDatabase(name: string): MockDatabase {
  const found = databases.get(name) ?? make(name);
  databases.set(name, found);
  return found;
}
export const resetMockDatabases = () => databases.clear();

const PEOPLE = ["Dana Whitfield", "Lee Osei", "Morgan Reyes", "Ines Duarte"];
function rowsOf(name: string, count: number): Pick<Answered, "columns" | "rows"> {
  const columns = (COLUMNS[name] ?? ["id", "value"]).map((column) => ({ name: column, type: column.endsWith("id") ? "int8" : "text" }));
  const rows = Array.from({ length: count }, (_, i) => columns.map(({ name: column }) => {
    if (column === "phone") return i % 2 ? null : `+1 555 010 ${4100 + i}`;
    if (column === "name") return PEOPLE[i % 4];
    if (column === "total") return (18.5 + i * 3.25).toFixed(2);
    if (column === "status") return i % 3 ? "open" : "sent";
    return column === "region" ? ["North", "South"][i % 2] : 100 + i;
  }));
  return { columns, rows };
}

const WRITE = /^\s*(insert|update|delete|truncate|drop|alter|create)\b/i;

/** Answers SQL as far as the examples go: rows of a table, a change, and what the database refuses. */
export function runMockSql(queries: string[], readOnly: boolean): Ran {
  const out: Ran = { read_only: readOnly, committed: false, results: [] };
  for (const [index, sql] of queries.entries()) {
    const verb = WRITE.exec(sql)?.[1]?.toUpperCase();
    const from = /\b(?:from|into|update|table)\s+"?(\w+)/i.exec(sql)?.[1] ?? "";
    const fails = (detail: string) => ({ ...out, error: { index, code: "statement_failed", summary: "appdb: the statement failed", detail } });
    if (verb && readOnly) return fails(`cannot execute ${verb} in a read-only transaction`);
    if (from === "nothing_here") return fails('relation "nothing_here" does not exist');
    if (/WINTER/.test(sql) && verb === "INSERT") return fails('duplicate key value violates unique constraint "coupons_pkey"\nKey (code)=(WINTER) already exists.');
    if (verb) out.results!.push({ index, command: verb, rows_affected: /where/i.test(sql) ? 1 : 204, columns: [], rows: [], truncated: false });
    else {
      const limit = Number(/\blimit\s+(\d+)/i.exec(sql)?.[1] ?? 1000);
      const counts = /count\(/i.test(sql);
      const count = Math.min(limit, 1000);
      const answer = !counts ? rowsOf(from, count) : { columns: [{ name: "count", type: "int8" }], rows: [[4_210_334]] };
      out.results!.push({ index, command: "SELECT", rows_affected: answer.rows!.length, ...answer, truncated: !counts && count === 1000 });
    }
  }
  return { ...out, committed: !readOnly };
}
