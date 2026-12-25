import type { StorageFile, StorageHistory, StorageReport, StorageTable, StoreView } from "@/api/admin/types";

// Where the demo platform stores data (#2148, #3448): a database that is
// getting full, the disks of a SeaweedFS cluster, buckets with and without a
// budget, and the webhook buffers of three servers, one of them silent.

const GIB = 1024 ** 3;
const HOUR = 3_600_000;
const DAY = 24 * HOUR;

const inDays = (n: number): string => new Date(Date.now() + n * DAY).toISOString();

type Seed = [store: string, kind: StoreView["kind"], name: string, used: number, total: number | null, rate7: number | null, rate30: number | null, more?: Partial<StoreView>];

function storeOf([store, kind, name, used, total, rate7, rate30, more]: Seed): StoreView {
  const full = (rate: number | null) => (total !== null && rate !== null && rate > 0 ? inDays((total - used) / rate) : null);
  return {
    store, kind, name,
    used_bytes: used * GIB,
    total_bytes: total === null ? null : total * GIB,
    free_bytes: total === null ? null : (total - used) * GIB,
    percent_used: total === null ? null : (100 * used) / total,
    rate_7d_bytes_per_day: rate7 === null ? null : rate7 * GIB,
    rate_30d_bytes_per_day: rate30 === null ? null : rate30 * GIB,
    history_hours: 180 * 24, rate_7d_min_history_hours: 48, rate_30d_min_history_hours: 15 * 24,
    days_left: null, exhaustion_at: null,
    full_at_7d: full(rate7), full_at_30d: full(rate30),
    ...more,
  };
}

const LONG = "regional-operations-and-store-support-files-of-all-districts";
const TIB = 1024;
const STORES: Seed[] = [
  ["database", "database", "Database", 38.2, 50, 0.42, 0.31, { level: "warning" }],
  ["seaweedfs", "seaweedfs", "SeaweedFS cluster", 1.24 * TIB, 4 * TIB, 6.1, 5.2],
  ["bucket:acme-portal-assets", "bucket", "Bucket acme-portal-assets", 371, 500, 1.9, 1.7, { capacity_from: "budget" }],
  ["bucket:acme-resources", "bucket", "Bucket acme-resources", 64, 64 + 2.76 * TIB, 0.8, 0.7, { capacity_from: "seaweedfs" }],
  [`bucket:${LONG}`, "bucket", `Bucket ${LONG}`, 12, null, 0, 0],
  ["bucket:acme-maps", "bucket", "Bucket acme-maps", 3, 20, null, null, { capacity_from: "budget", history_hours: 9 }],
  ["spool:mcp-data-platform-0", "spool", "Webhook spool on mcp-data-platform-0", 12.4, 100, 0, 0],
  ["spool:mcp-data-platform-1", "spool", "Webhook spool on mcp-data-platform-1", 12.7, 100, 0.02, 0.05],
];

const TABLES: [name: string, gib: number, rows: number, holds: string][] = [
  ["audit_logs", 14.2, 48_210_334, "The record of events"], ["search_embeddings", 7.9, 1_204_120, "What search needs"], ["search_embeddings_vector_idx", 5.1, 0, ""],
  ["script_runs", 3.3, 2_210_455, "Runs of automations"], ["audit_logs_created_at_idx", 2.2, 0, ""], ["webhook_events", 1.4, 912_004, "Webhooks"],
  ["portal_asset_versions", 0.9, 88_310, "Assets"], ["memory_records", 0.6, 40_122, "Memory"], ["notifications", 0.4, 310_877, "Messages"], ["script_run_logs", 0.3, 1_500_220, "Runs of automations"],
  ["knowledge_pages", 0.09, 1_240, "Knowledge"], ["config_changelog", 0.01, 62, "Settings and the Change log"], ["api_keys", 0.001, 1, "API keys"],
];
const tableOf = ([name, gib, rows, holds]: (typeof TABLES)[number]): StorageTable => ({ name, index: name.endsWith("_idx"), bytes: gib * GIB, rows, holds });

const BUCKETS: [bucket: string, purpose: string, gib: number, objects: number, unused?: number, missing?: number][] = [
  ["acme-portal-assets", "portal_assets", 190, 48_210, 37, 2], ["acme-portal-assets", "sites", 41, 30_415, 1_204, 0], ["acme-portal-assets", "script_outputs", 14, 2_210, 0, 0],
  ["acme-portal-assets", "exports", 6, 340, 0, 0], ["acme-portal-assets", "thumbnails", 2, 39_870, 0, 3], ["acme-resources", "resources", 118, 9_120, 0, 0],
  ["acme-resources", "webhooks", 64, 20_860], [LONG, "resources", 12, 812, 0, 0], ["acme-maps", "maps", 3, 4, 0, 0],
];

const DIR = "/var/spool/webhooks";
const spool = (n: number, bytes: number, free: number, minutes: number, reporting = true) => ({
  replica: `mcp-data-platform-${n}`, dir: DIR, bytes, max_bytes: GIB, fs_total_bytes: 100 * GIB, fs_free_bytes: free * GIB, reporting, updated_at: inDays(-minutes / 1440),
});

export function mockStorageReport(): StorageReport {
  return {
    generated_at: new Date().toISOString(),
    history_days: 180,
    stores: STORES.map(storeOf),
    database: { bytes: 38.2 * GIB, limit_bytes: 50 * GIB, tables: TABLES.map(tableOf) },
    buckets: BUCKETS.map(([bucket, purpose, gib, objects, unused, missing]) => ({ bucket, purpose, bytes: gib * GIB, objects, listed_at: inDays(-0.2), unused, missing })),
    reconciles: [],
    last_scan: { duration_seconds: 412.5, objects: 151_841, finished_at: inDays(-0.2) },
    seaweedfs: { master_url: "http://seaweedfs-master:9333", capacity: { total_bytes: 4 * TIB * GIB, used_bytes: 1.24 * TIB * GIB, free_bytes: 2.76 * TIB * GIB, servers: 4, unreached: [] } },
    seaweedfs_buckets: ["acme-resources"],
    spools: [spool(0, 12_000, 87.6, 1), spool(1, 19_000, 87.3, 1), spool(2, 4_000, 70, 41, false)],
    unread: [{ store: "spool:mcp-data-platform-2", kind: "spool", name: "Webhook spool on mcp-data-platform-2", why: "not_reporting", used_bytes: 30 * GIB, total_bytes: 100 * GIB, at: inDays(-41 / 1440) }],
    deletes_unused: true,
    unused_after_hours: 24,
  };
}

/** The last measurement of each day. A store that is new has only today's. */
export function mockStorageHistory(store: string, days: number): StorageHistory {
  const s = mockStorageReport().stores.find((x) => x.store === store);
  if (!s) return { store, days, points: [] };
  const [rate7, rate30] = [s.rate_7d_bytes_per_day ?? 0, s.rate_30d_bytes_per_day ?? 0];
  const count = s.history_hours < 24 ? 1 : days;
  const points = Array.from({ length: count }, (_, i) => {
    const back = count - 1 - i;
    const at = new Date(Date.now() - back * DAY);
    if (back > 0) at.setHours(23, 45);
    const used = s.used_bytes - Math.min(back, 7) * rate7 - Math.max(0, back - 7) * rate30;
    return { at: at.toISOString(), used_bytes: Math.max(Math.round(used), Math.round(s.used_bytes * 0.12)), total_bytes: s.total_bytes };
  });
  return { store, days, points };
}

const LISTED = 1000;
const NAMES = ["Returns by region", "Holiday staffing plan", "Store map of the north"];
const ENDS = ["html", "csv", "png"];

/** How many files a bucket's number stands for, and those that can be listed. */
export function mockStorageFiles(of: "unused" | "missing", bucket: string, purpose: string): { counted: number; files: StorageFile[] } {
  const counted = mockStorageReport().buckets.find((b) => b.bucket === bucket && b.purpose === purpose)?.[of] ?? 0;
  const files = Array.from({ length: Math.min(counted, LISTED) }, (_, i): StorageFile => {
    const key = `artifacts/${(0x3f9a1000 + i * 7919).toString(16)}/content.${ENDS[i % ENDS.length]}`;
    if (of === "unused") return { key, bytes: Math.round(4.2e6 / (i + 1) + 900), saved_at: inDays(-(i % 30) - 0.3) };
    return { key, entry: { kind: "asset", id: `asset-${i + 1}`, name: NAMES[i % NAMES.length]!, part: purpose === "thumbnails" ? "picture" : "content", saved_at: inDays(-80 - i * 46), in_trash: i === 2 } };
  });
  return { counted, files };
}
