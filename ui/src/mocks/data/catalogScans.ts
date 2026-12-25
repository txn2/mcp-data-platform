import { nameId, type CatalogPart, type ConnectionName, type Exclusion, type ScanKind, type ScannedConnection, type ScanSettings } from "@/api/admin/hooks/catalogScans";
import { ago } from "./insights";

// The scans that fill the data catalog (#3454): connections with every result,
// what they leave out, and scans that take a few seconds.

const REFUSED = "opening connection: dial tcp 10.0.4.20:8080: connect: connection refused";
const DENIED = 'reading columns: trino: query failed (200 OK): "io.trino.spi.TrinoException: Failed to list tables: access denied for user portal"';
const LAST = 0.09;

type Row = Omit<ScannedConnection, "id" | "left_out">;

const row = (kind: ScanKind, connection: string, result: ScannedConnection["result"], found: number, took: number, more: Partial<Row> = {}): Row => ({
  connection_kind: kind, connection, result, found, removed: 0, unread: [], took_seconds: took, kept: 0,
  ...(result === "new" ? {} : { started_at: ago(LAST + 0.002), finished_at: ago(LAST) }), ...more,
});

const seeds = (): Row[] => [
  row("trino", "acme-warehouse", "partly", 5, 104.2, { removed: 2, unread: [{ path: "archive", error: DENIED }, ...Array.from({ length: 7 }, (_, i) => ({ path: `legacy.region_${i + 1}`, error: DENIED }))] }),
  row("trino", "acme-staging", "failed", 0, 30, { error: REFUSED, kept: 31 }),
  row("trino", "regional-operations-and-store-support-reporting-warehouse-read-only-replica-for-all-districts", "failed", 0, 30, { error: `${REFUSED}; `.repeat(24) }),
  row("api", "acme-billing-api", "complete", 48, 3.1),
  row("api", "acme-analytics-api", "nothing", 0, 0.8),
  row("api", "acme-erp-api", "complete", 1204, 61, { removed: 12 }),
  row("api", "acme-ledger-api", "new", 0, 0),
  row("graphql", "acme-orders-graphql", "complete", 212, 4.4),
  row("graphql", "acme-partners-graphql", "new", 0, 0),
  ...Array.from({ length: 52 }, (_, i) => row("trino", `store-server-${String(i + 1).padStart(3, "0")}`, i % 19 === 5 ? "failed" : "complete", i % 19 === 5 ? 0 : 12 + (i % 9), 4 + (i % 30), i % 19 === 5 ? { error: REFUSED, kept: 14 } : { removed: i % 7 === 3 ? 1 : 0 })),
];

const OLD: ConnectionName = { connection_kind: "trino", connection: "old-warehouse" };

const settingsSeed = (): ScanSettings => ({
  scan_interval: "6h0m0s",
  exclusions: [
    { connection_kind: "trino", connection: "acme-warehouse", entries: ["hive.scratch", "imports", "hive.sales.receipts_test"] },
    { connection_kind: "api", connection: "acme-billing-api", entries: ["deleteAccount", "pets.list"] },
    { ...OLD, entries: ["hive.tmp"] },
    ...Array.from({ length: 14 }, (_, i): Exclusion => ({ connection_kind: "trino", connection: `store-server-${String(i + 1).padStart(3, "0")}`, entries: Array.from({ length: 1 + (i % 9) }, (_x, j) => `hive.tmp_${j + 1}`) })),
  ],
  updated_by: "lisa.chang@example.com",
  updated_at: ago(12),
  version: "7",
  next_at: ago(-0.16),
  deleted_connections: [OLD],
});

let rows = seeds();
let settings = settingsSeed();
let lastRun: { started_at?: string; finished_at?: string } = { started_at: ago(LAST + 0.002), finished_at: ago(LAST) };
/** When each connection is ready, while it is scanned. */
let ready = new Map<string, number>();
let everything = false;

/** Puts the scans back as they were, for a test. */
export function resetScans() {
  rows = seeds();
  settings = settingsSeed();
  ready = new Map();
  everything = false;
  lastRun = { started_at: ago(LAST + 0.002), finished_at: ago(LAST) };
}

/** Before the first scan of anything. */
export function neverScanned() {
  rows = rows.map((r) => row(r.connection_kind, r.connection, "new", 0, 0));
  lastRun = {};
}

const ONE_TAKES = 2_500;
const EACH = 60;

/** What a scan finds: one that was refused answers now, and a new one is read. */
function scanned(r: Row): Row {
  const now = { started_at: new Date(Date.now() - 2_000).toISOString(), finished_at: new Date().toISOString() };
  if (r.result === "new" || (r.result === "failed" && r.kept > 0)) return { ...r, result: "complete", found: r.kept || 48, kept: 0, error: undefined, took_seconds: 4, ...now };
  return { ...r, ...now };
}

function settle() {
  const now = Date.now();
  rows = rows.map((r) => {
    const at = ready.get(nameId(r));
    if (at === undefined || at > now) return r;
    ready.delete(nameId(r));
    return scanned(r);
  });
  if (ready.size === 0 && everything) {
    everything = false;
    lastRun = { ...lastRun, finished_at: new Date().toISOString() };
  }
}

/** The connections now, and how far a scan is. */
export function scansNow() {
  settle();
  const soonest = Math.min(...ready.values());
  const items = rows.map((r): Omit<ScannedConnection, "id"> => {
    const at = ready.get(nameId(r));
    return { ...r, scanning: at === undefined ? undefined : at === soonest ? "reading" : "waiting", left_out: settings.exclusions.filter((x) => nameId(x) === nameId(r)).flatMap((x) => x.entries) };
  });
  const running = ready.size === 0 ? undefined : everything ? { everything, finished: rows.length - ready.size, total: rows.length } : { everything, finished: 0, total: ready.size };
  return { items, more: { state: { ...lastRun, next_at: settings.next_at, everything }, running, scan_interval: settings.scan_interval } };
}

/** Starts a scan. False when the connection is not there. */
export function startScan(of?: ConnectionName): boolean {
  if (of) {
    if (!rows.some((r) => nameId(r) === nameId(of))) return false;
    ready.set(nameId(of), Date.now() + ONE_TAKES);
    return true;
  }
  everything = true;
  lastRun = { started_at: new Date().toISOString() };
  ready = new Map(rows.map((r, i) => [nameId(r), Date.now() + ONE_TAKES + i * EACH]));
  return true;
}

export const scanSettings = () => settings;

const HOURS = /^(\d+)h/;

/** Saves the settings, as the next version. */
export function saveScanSettings(sent: Pick<ScanSettings, "scan_interval" | "exclusions">, by = "admin@example.com") {
  const hours = Number(HOURS.exec(sent.scan_interval)?.[1] ?? 0) || Number(/^(\d+)s$/.exec(sent.scan_interval)?.[1] ?? 21_600) / 3600;
  settings = {
    ...settings, ...sent, updated_by: by, updated_at: new Date().toISOString(), version: String(Number(settings.version) + 1),
    next_at: new Date(Date.now() + Math.max(hours - 2.2, 0) * 3_600_000).toISOString(),
    deleted_connections: sent.exclusions.some((x) => nameId(x) === nameId(OLD)) ? [OLD] : [],
  };
  return settings;
}

const SCHEMAS: Record<string, string[]> = {
  sales: ["receipts", "receipts_daily", "returns", "gift_cards"], retail: ["stores", "opening_hours", "visitors_by_hour"], finance: ["budget", "bonus"],
  scratch: ["trial_1", "trial_2"], goods: ["prices", "suppliers", "stock_by_store", "the_goods_that_are_on_their_way_from_the_warehouses_to_the_stores"],
};

/** The parts that the last scan found on a connection, the widest first. */
export function partsOf({ connection_kind: kind, connection }: ConnectionName): CatalogPart[] {
  const at = rows.find((r) => r.connection_kind === kind && r.connection === connection);
  if (!at || at.found === 0) return [];
  const each = (level: string, names: string[]) => names.map((entry) => ({ entry, level, found: 1 }));
  if (kind === "api") return each("operation", ["listInvoices", "createInvoice", "readInvoice", "cancelInvoice", "deleteAccount", "pets.list", "pets.create", "listPayments"]);
  if (kind === "graphql") return [{ entry: "query", level: "queries", found: 148 }, { entry: "mutation", level: "mutations", found: 64 }, ...each("query", ["query.orders", "query.order", "query.returns"]), ...each("mutation", ["mutation.createOrder", "mutation.cancelOrder"])];
  const tables = Object.entries(SCHEMAS).flatMap(([schema, names]) => names.map((name) => `hive.${schema}.${name}`));
  return [{ entry: "hive", level: "catalog", found: tables.length }, ...Object.entries(SCHEMAS).map(([schema, names]) => ({ entry: `hive.${schema}`, level: "schema", found: names.length })), ...each("table", tables)];
}
