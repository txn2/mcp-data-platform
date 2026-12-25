import type { IndexEnded, IndexFailure, Indexing, IndexKind, IndexReason, IndexRun, RunResult } from "@/api/admin/hooks/indexing";
import { mockAssets } from "./assets";
import { mockSpan } from "./dashboard";

// What is indexed for search, what failed and each run of it (#3438).

const NOW = Date.now();
const HOUR = 60;
const DAY = 24 * HOUR;
const ago = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString();

const KINDS: Record<string, [all: string, one: string]> = {
  resources: ["Resources", "Resource"], "portal-assets": ["Assets", "Asset"], "portal-knowledge-pages": ["Knowledge pages", "Knowledge page"], "catalog-datasets": ["Catalog tables", "Catalog"], calls: ["Calls", "Call"],
  memory: ["Memory", "Memory"], prompts: ["Prompts", "Prompt"], scripts: ["Automations", "Automation"], "portal-collections": ["Collections", "Collection"], api_catalog: ["API operations", "API catalog"], tools: ["Tools", "Tools"],
};

export const INDEX_REASONS: Record<string, [name: string, error: string]> = {
  too_long: ["The text is longer than the embedding service accepts", "embed failed: input length 9120 exceeds the context length of the model"],
  too_slow: ["The embedding service did not answer in time", "embed failed: context deadline exceeded"],
  unreadable: ["The content could not be read", "load items failed: the file is empty or damaged"],
};

const kindOne = (kind: string) => KINDS[kind]?.[1] ?? kind;

type Seed = [kind: string, id: string, name: string, reason: string, tries: number, last: number];

const SEEDS: Seed[] = [
  ["resources", "res-003", "Query playbook for 2026.pdf", "too_long", 15, 22],
  ["resources", "res-manual", "Store operations manual, 2026 edition, with the appendices of all regions and the checklists for opening and closing (final).pdf", "too_long", 12, 40],
  ["portal-assets", mockAssets[0]!.id, mockAssets[0]!.name, "too_long", 6, 55],
  ["memory", "mem-41", "Weeks start on Monday, and the last week of a year belongs to the year that has its Thursday.", "too_long", 5, 80],
  ["resources", "res-gone", "", "too_long", 5, 140],
  ["resources", "res-011", "Supplier contacts.xlsx", "too_long", 5, 190],
  ["resources", "res-012", "Returns policy.docx", "too_long", 5, 260],
  ["portal-knowledge-pages", "page-7", "How shrinkage is counted", "too_slow", 5, 12],
  ["api_catalog", "acme-erp", "ACME ERP", "too_slow", 7, 95],
  ["resources", "res-020", "scan-0412.tif", "unreadable", 5, 600],
];

let failures: IndexFailure[] = SEEDS.map(([kind, id, name, reason, tries, last]) => ({
  key: `${kind}/${id}`, kind, kind_name: kindOne(kind), id, name, reason, reason_name: INDEX_REASONS[reason]![0], error: INDEX_REASONS[reason]![1], tries,
  first_at: ago(last + 2 * DAY), last_at: ago(last), now: "" as const, next_at: ago(last - 6 * HOUR),
}));

export const mockFailures = () => failures;
export const mockFailedCount = () => failures.length;

/** Tries them again: they stay on the list, and wait. */
export function mockRetry(chosen: (f: IndexFailure) => boolean): string[] {
  const again = failures.filter((f) => chosen(f) && !f.now).map((f) => f.key);
  failures = failures.map((f) => (again.includes(f.key) ? { ...f, now: "pending" } : f));
  return again;
}

export function mockTakeOff(keys: string[]): string[] {
  const off = failures.filter((f) => keys.includes(f.key)).map((f) => f.key);
  failures = failures.filter((f) => !off.includes(f.key));
  return off;
}

export function mockReasons(): IndexReason[] {
  return Object.entries(INDEX_REASONS)
    .map(([value, [name]]) => ({ value, name, of: failures.filter((f) => f.reason === value) }))
    .filter((r) => r.of.length > 0)
    .map(({ of, ...r }) => ({ ...r, count: of.length, again: of.filter((f) => f.now).length, newest: of.slice(0, 25) }));
}

const COUNTS: Record<string, [indexed: number, expected: number, left: number, last: number, known?: boolean]> = {
  resources: [4180, 4236, 0, 22], "portal-assets": [1904, 1905, 0, 55], "portal-knowledge-pages": [861, 862, 0, 12], "catalog-datasets": [12_480, 12_480, 0, 300], calls: [9120, 9400, 280, 1], memory: [540, 541, 0, 80],
  prompts: [212, 212, 0, 900], scripts: [96, 96, 0, 1300], "portal-collections": [0, 0, 0, 5000], api_catalog: [3140, 3205, 0, 95], tools: [61, 61, 0, 2880, false],
};
const caught = new Set<string>();

/** Indexes what is missing of a kind. */
export function mockIndexMissing(kind: string): number {
  const [indexed = 0, expected = 0] = COUNTS[kind] ?? [];
  caught.add(kind);
  return expected - indexed;
}

export const mockKinds = (): IndexKind[] =>
  Object.entries(COUNTS).map(([kind, [indexed, expected, left, last, known = true]]) => {
    const failed = failures.filter((f) => f.kind === kind).length;
    const missing = expected - indexed;
    return { kind, name: KINDS[kind]![0], indexed, expected, known, missing, failed, left: caught.has(kind) ? missing : left, last_at: ago(last) };
  });

const RESULTS: Record<RunResult, string> = { succeeded: "Indexed", running: "Now", pending: "Waiting", failed: "Failed" };
const TRIGGERS = [["write", "It was saved or changed"], ["reconciler", "The platform found it missing"], ["manual_retry", "Someone asked for it"]] as const;
const NAMES = ["Weekly sales by region", "How shrinkage is counted", "Store manual 2026.pdf", "GET /v1/orders", "Daily sales report", "Returns by reason", "Supplier contacts.xlsx"];

function run(i: number, result: RunResult, minutes: number, more: Partial<IndexRun> = {}): IndexRun {
  const kind = ["portal-assets", "portal-knowledge-pages", "resources", "calls", "scripts"][i % 5]!;
  const [trigger, trigger_name] = TRIGGERS[i % 7 === 0 ? 2 : i % 3 === 0 ? 1 : 0];
  return { id: 88_000 - i, item_id: `item-${i % NAMES.length}`, kind, kind_name: kindOne(kind), name: i % 23 === 5 ? "" : NAMES[i % NAMES.length]!, result, result_name: RESULTS[result], trigger, trigger_name, tries: 1, parts: 0, at: ago(minutes), ...more };
}

const now = [run(0, "running", 1, { kind: "calls", kind_name: "Call", parts: 68, name: "Weekly sales report for the regional directors" }), run(1, "running", 2, { parts: 0 })];
const retrying = [run(2, "pending", 3, { tries: 3, next_at: ago(-2) })];

const runs: IndexRun[] = [
  ...now, ...retrying,
  ...SEEDS.map(([kind, item_id, name, reason, tries, last], i) => run(10 + i, "failed", last, { kind, item_id, kind_name: kindOne(kind), name, tries, reason, reason_name: INDEX_REASONS[reason]![0], error: INDEX_REASONS[reason]![1] })),
  ...Array.from({ length: 140 }, (_, i) => run(30 + i, "succeeded", 5 + i * 17)),
].sort((a, b) => b.at.localeCompare(a.at));

export const mockRuns = () => runs;
export const mockResultName = (value: string) => RESULTS[value as RunResult] ?? value;
export const mockKindOne = kindOne;
export const mockTriggerName = (value: string) => TRIGGERS.find(([t]) => t === value)?.[1] ?? value;

/** What ended in a time, counted from the runs, and as if each took a second or two. */
export function mockEnded(at: string, none: boolean): IndexEnded {
  const { step, starts, to } = mockSpan(at);
  const count = (from: number, until: number) => {
    const of = none ? [] : runs.filter((r) => Date.parse(r.at) >= from && Date.parse(r.at) < until);
    const [indexed, failed] = [of.filter((r) => r.result === "succeeded").length, of.filter((r) => r.result === "failed").length];
    const slow = 1 + (Math.round(from / 3_600_000) % 5) / 10;
    return { indexed, failed, ...(indexed > 0 && { median_ms: 1_400 * slow, p95_ms: 5_200 * slow }) };
  };
  return { step, now: count(starts[0]!, to), steps: starts.map((s, i) => ({ at: new Date(s).toISOString(), ...count(s, starts[i + 1] ?? to) })), kept_days: 14 };
}

export const mockIndexing = (): Indexing => ({
  service: { state: "ready", service: "ollama", model: "nomic-embed-text", last_at: ago(1) },
  failed: failures.length, reasons: mockReasons(), kinds: mockKinds(),
  work: { running: 2, waiting: 280 + failures.filter((f) => f.now).length, now, retrying, most_tries: 5 },
});
