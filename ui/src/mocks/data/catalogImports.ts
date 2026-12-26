import type { DataHubImport, ImportReport, SkipCode, SkippedItem } from "@/api/admin/hooks/catalogImports";
import { ago } from "./insights";

// Imports from DataHub (#3456): one of each status, and one that runs when it is started.

export const CONFIGURED = "https://datahub.example.com:8080";
const ELSEWHERE = "https://datahub-test.example.com";
const BY_PORTAL = "platform (upgrade from DataHub)";
const [SAM, LISA] = ["sarah.chen@example.com", "lisa.chang@example.com"] as const;
const NO_HOST = 'reading DataHub’s definitions: Post "https://datahub.example.com:8080/api/graphql": dial tcp: lookup datahub.example.com: no such host';
const CUT = "the run stopped before it finished, when the replica running it stopped; start the import again";

const report = (codes: ImportReport["skipped_by_code"], more: Partial<ImportReport> = {}): ImportReport => ({
  definitions: { glossary_term: 42, glossary_node: 6, tag: 18, domain: 5, data_product: 3 },
  datasets: { read: 131, imported: 119, from_removed: 2, skipped: 12 },
  aspects_written: 396, aspects_unchanged: 0, aspects_kept: 4, lineage_edges: 27, skipped_by_code: codes,
  rewrite: { rewritten: { "memory_records.content": 41, "knowledge_page_entity_refs.entity_urn": 20 }, unmapped: 2 }, ...more,
});
const AGAIN = { aspects_written: 3, aspects_unchanged: 393, rewrite: { rewritten: {}, unmapped: 0 } };
const FEW: ImportReport["skipped_by_code"] = { not_cataloged: 5, kept: 4, not_scanned: 3, not_imported: 2 };
const MANY: ImportReport["skipped_by_code"] = { not_cataloged: 74, not_scanned: 21, kept: 9, not_imported: 8, tableau: 5, unsupported: 3, no_column: 2, unreadable: 1, invalid: 1 };

const sum = (codes: ImportReport["skipped_by_code"]) => Object.values(codes).reduce((a, b) => a + b, 0);

function run(id: string, url: string, by: string, days: number, status: DataHubImport["status"], more: Partial<DataHubImport> = {}): DataHubImport {
  const started = new Date(ago(days));
  const minutes = status === "failed" ? 1 : 7;
  return { id, source_url: url, started_by: by, started_at: started.toISOString(), finished_at: new Date(started.getTime() + minutes * 60_000).toISOString(), status, starts_again: false, not_imported: more.report ? sum(more.report.skipped_by_code) : 0, ...more };
}

const seeds = (): DataHubImport[] => [
  run("import-1", CONFIGURED, SAM, 2, "finished", { report: report(FEW, AGAIN) }),
  run("import-2", CONFIGURED, SAM, 6.4, "finished", { report: report(MANY) }),
  run("import-3", CONFIGURED, BY_PORTAL, 6.6, "failed", { error: NO_HOST }),
  run("import-4", ELSEWHERE, LISA, 14, "interrupted", { error: CUT }),
  run("import-5", ELSEWHERE, LISA, 15, "stopped", { stopped_by: SAM }),
  run("import-6", ELSEWHERE, LISA, 16, "finished", { report: report({}, { definitions: {}, lineage_edges: 0, datasets: { read: 1, imported: 1, from_removed: 0, skipped: 0 } }) }),
  run("import-7", `https://${"a-very-long-name.".repeat(9)}example.com:8443/gms`, LISA, 20, "failed", { error: `${NO_HOST}; `.repeat(12) }),
  ...Array.from({ length: 48 }, (_, i) => run(`import-${i + 8}`, `https://datahub-${i + 1}.example.com`, [SAM, LISA][i % 2]!, 24 + i * 3, i % 11 === 4 ? "failed" : "finished", i % 11 === 4 ? { error: "reading DataHub’s datasets: the server answered 502 Bad Gateway" } : { report: report(i % 3 ? {} : FEW, i % 2 ? AGAIN : {}) })),
];

let runs = seeds();
let made = 0;
let configured: string | undefined = CONFIGURED;

export function resetImports() {
  runs = seeds();
  configured = CONFIGURED;
}

/** Another past, for a test: no imports, or no DataHub in the configuration. */
export function setImports(to: { runs?: DataHubImport[]; configured?: string | null }) {
  if (to.runs) runs = to.runs;
  if (to.configured !== undefined) configured = to.configured ?? undefined;
}

const STEP = 2_500;
const TABLES = 131;

/** A run goes through its three steps by itself. */
function now(r: DataHubImport): DataHubImport {
  if (r.status !== "running") return r;
  const gone = Date.now() - new Date(r.started_at).getTime();
  const step = Math.floor(gone / STEP) + 1;
  if (step > 3) return { ...r, status: "finished", finished_at: new Date().toISOString(), progress: undefined, report: report(FEW, AGAIN), not_imported: sum(FEW) };
  const detail = (["definitions", "datasets", "references"] as const)[step - 1]!;
  return { ...r, progress: { step, steps: 3, detail, done: detail === "datasets" ? Math.floor(((gone % STEP) / STEP) * TABLES) : 0, total: detail === "datasets" ? TABLES : 0 } };
}

export function importsNow() {
  runs = runs.map(now);
  return { runs, configured, configured_imported: runs.some((r) => r.source_url === configured && r.status === "finished") };
}

/** Starts one, or answers null when one is running. */
export function startImport(url: string): DataHubImport | null {
  if (importsNow().runs.some((r) => r.status === "running")) return null;
  const started: DataHubImport = { id: `import-new-${++made}`, source_url: url, started_by: SAM, started_at: new Date().toISOString(), status: "running", not_imported: 0, starts_again: false };
  runs = [now(started), ...runs];
  return runs[0]!;
}

export function stopImport(id: string): boolean {
  const on = importsNow().runs.find((r) => r.id === id);
  if (on?.status !== "running") return false;
  runs = runs.map((r) => (r.id === id ? { ...r, status: "stopped", stopped_by: SAM, finished_at: new Date().toISOString(), progress: undefined } : r));
  return true;
}

const PLACES: NonNullable<SkippedItem["place"]>[] = [
  { kind: "knowledge_page", id: "kp-seed-1", name: "How we count a sale" }, { kind: "memory", id: "memory-3", name: "Closed stores are not counted" },
  { kind: "insight", id: "insight-7", name: "Sales fall on holidays" }, { kind: "call", id: "call-1", name: "trino_query, December 14" }, { kind: "changeset", id: "change-2", name: "" },
];
const table = (name: string, platform = "trino") => `urn:li:dataset:(urn:li:dataPlatform:${platform},${name},PROD)`;

type Made = Pick<SkippedItem, "kind" | "name" | "urn"> & Partial<SkippedItem>;
const ITEMS: Record<SkipCode, (i: number) => Made> = {
  not_cataloged: (i) => { const name = `${["sales", "finance", "people"][i % 3]}.${["budget_2023", "old_receipts", "bonus", "offers", "tills_test"][i % 5]}_${i + 1}`; return { kind: "dataset", name, urn: table(`main.${name}`) }; },
  not_scanned: (i) => ({ kind: "dataset", name: `orders_stream_${i + 1}`, urn: table(`orders_stream_${i + 1}`, "kafka") }),
  tableau: (i) => ({ kind: "dashboard", name: `Sales overview ${i + 1}`, urn: `urn:li:dashboard:(tableau,${8200 + i})` }),
  not_imported: (i) => ({ kind: "dataset", name: `stores_backup_${i + 1}`, urn: table(`stores_backup_${i + 1}`, "hive"), place: PLACES[i % PLACES.length] }),
  unsupported: (i) => ({ kind: "dataJob", name: `load_receipts_${i + 1}`, urn: `urn:li:dataJob:(urn:li:dataFlow:(airflow,nightly,PROD),load_receipts_${i + 1})` }),
  kept: (i) => ({ kind: "dataset", name: `sales.receipts_${i + 1}`, urn: table(`main.sales.receipts_${i + 1}`), aspect: ["description", "tags", "ownership"][i % 3], place: { kind: "table", id: "mcp:dataset:(trino,acme-warehouse,retail.receipts_daily)", name: "receipts_daily" } }),
  no_column: (i) => ({ kind: "schemaField", name: `receipts_daily.old_column_${i + 1}`, urn: `urn:li:schemaField:(${table("main.sales.receipts_daily")},old_column_${i + 1})` }),
  unreadable: (i) => ({ kind: "dataset", name: `visitors_${i + 1}`, urn: table(`main.places.visitors_${i + 1}`) }),
  invalid: (i) => ({ kind: "mlModel", name: `forecast_${i + 1}`, urn: `urn:li:mlModel:(urn:li:dataPlatform:science,forecast_${i + 1},PROD)` }),
};

/** What an import left out, one line each. */
export function skippedBy({ report: of }: DataHubImport): SkippedItem[] {
  const codes = Object.entries(of?.skipped_by_code ?? {}) as [SkipCode, number][];
  return codes.flatMap(([code, n]) => Array.from({ length: n }, (_, i) => ({ code, reason: code, ...ITEMS[code](i) }))).map((item, i) => ({ ...item, position: i + 1 }));
}
