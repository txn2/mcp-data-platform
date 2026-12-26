import type { Failure, RunResult, StartedBy } from "@/api/automations/types";
import type { Output, Post, RunDetail } from "@/api/automations/run";
import { givenOf } from "./asks";
import { ago, findAutomation, ME, runOf, runs, SAM, sortRuns, type MockRun } from "./store";

// What single runs were given, wrote, sent and printed. The runs of "Sales by
// region" show every way in which a run can end.

const FILES: Output[] = [
  { name: "weekly-sales.csv", asset_id: "ast-001", asset_version: 41, bytes: 120_400, row_count: 209 },
  { name: "Weekly sales by store", asset_id: "ast-002", asset_version: 41, bytes: 84_000, table_changes: ["The table “weekly_sales” now reads version 41."] },
  { name: "store-totals.xlsx", bucket: "reports", key: "weekly/store-totals.xlsx", destination: "reports", bytes: 210_000 },
];
const PRINTED = ["Week of December 14, 2026", "212 stores have sales", "3 stores are closed and are left out", "Stores in the report: 209", "Wrote weekly-sales.csv"];
const MANAGERS = ["david.park@example.com", "lisa.chang@example.com", SAM, "emily.watson@example.com"];

const message = (n: number): Post => ({
  title: "Weekly sales by store", status: "sent", queued_at: ago(1990), sent_at: ago(1990), deliveries: n, sent: n, failed: 0, asset_id: "ast-002", asset_version: 41,
  recipients: Array.from({ length: n }, (_, i) => ({ person: MANAGERS[i] ?? `store-manager-${100 + i}@example.com`, access: i === 1 ? "given" as const : "held" as const, email: i === 2 ? "daily" as const : i === 3 ? "off" as const : n > 9 && i >= n - 2 ? "failed" as const : "sent" as const, ...(n > 9 && i >= n - 2 && { error: "the address does not exist" }) })),
  ...(n > 9 && { not_sent: [{ person: "former.manager@example.com", reason: "this person has no account any more" }] }),
});
const CHANNELS: Post[] = [
  { title: "Weekly sales are ready", channel: "store-support", status: "sent", queued_at: ago(3000), sent_at: ago(3000), deliveries: 1, sent: 1, failed: 0 },
  { title: "Weekly sales are ready", channel: "store-managers", status: "failed", queued_at: ago(2999), deliveries: 4, sent: 3, failed: 1, last_error: "the mail server refused the address", opted_out: 2, reply_to: "sales@example.com", reply_to_from: "sender" },
];

interface Kind {
  id: string;
  result: RunResult;
  by?: StartedBy;
  failure?: Failure;
  more?: Partial<MockRun>;
  detail?: Partial<RunDetail>;
  posts?: Post[];
}

const NEXT = "The code needs no change. The next run will probably work.";
const failed = (id: string, cause: string, reason: string, advice: string, message: string, detail: Partial<RunDetail> = {}, more: Partial<MockRun> = {}): Kind => ({ id, result: "failed", failure: { cause, reason, advice, message }, detail, more: { files: 0, ...more } });
const UP = ["upstream", "A service did not respond.", NEXT, "platform.query: the connection “warehouse” did not answer within 30 seconds"] as const;
const TRACE = "Traceback (most recent call last):\n  sales-by-region:1:1: in <toplevel>\n  sales-by-region:29:44: in main\nError: key \"region\" is missing";

const KINDS: Kind[] = [
  { id: "ok", result: "done", detail: { outputs: FILES, result: { stores: 209, week: "2026-12-14" } }, posts: [message(4)] },
  { id: "nothing", result: "done", more: { files: 0 }, detail: { outputs: [], log: "", state_read: undefined, state_revision: undefined } },
  { id: "twice", result: "done", detail: { attempts: [{ attempt: 1, claimed_at: ago(3100), ended_at: ago(3095), outcome: "unresponsive", worker: "worker-2" }, { attempt: 2, claimed_at: ago(3094), ended_at: ago(3090), outcome: "finished", worker: "worker-1" }] } },
  { id: "people", result: "done", posts: [message(50)] },
  { id: "channels", result: "done", posts: CHANNELS },
  { id: "cut", result: "done", detail: { outputs: [{ ...FILES[0]!, truncated: true, limit_applied: 100_000, limit_unit: "rows" }, { ...FILES[1]!, tool: "trino_export" }] } },
  { id: "deleted", result: "done", detail: { outputs: [{ ...FILES[0]!, asset_id: "ast-gone" }, FILES[1]!] } },
  { id: "printed", result: "done", detail: { log: Array.from({ length: 1400 }, (_, i) => `${String(i + 1).padStart(5, "0")} store ${100 + (i % 900)}: sales read, returns taken off`).join("\n"), log_truncated: true } },
  { id: "mistake", result: "failed", failure: { cause: "script", message: "key \"region\" is missing", line: 29, reason: "The code stopped at line 29.", advice: "One run can fail because of its data, and the next one can work. If it fails again at the same line, the code needs a correction." }, more: { files: 0 }, detail: { error: TRACE, log: PRINTED.slice(0, 2).join("\n") } },
  failed("service", ...UP),
  failed("temporary", "transient", "The automation stopped itself, and says that the reason will pass.", NEXT, "The new prices are not there yet"),
  failed("memory", "memory", "It needed more memory than it may use.", "Read the data in smaller parts, and add each part to the file. Running it again without a change will probably fail too.", "the run held more than 256 MB", { metrics: { queries: 3, exports: 0, peak_memory_bytes: 301_000_000 } }),
  failed("lost", "worker_lost", "It stopped responding several times, so it is not started again.", "The most common reason is that it needs too much memory.", "the worker stopped reporting 3 times", { attempts: [1, 2, 3].map((n) => ({ attempt: n, ended_at: ago(9000 - n * 4), outcome: "lease_expired", worker: "worker-1" })) }),
  failed("portal", "platform", "The portal could not start it.", "The code needs no change. Run it again.", "no free worker", { started_at: undefined }),
  failed("conflict", "state_conflict", "Another run saved its memory first.", "What this run wrote stays. Its memory was not saved, so the next run may do some of the work again. You can choose that only one run works at a time.", "revision 41 is not the newest"),
  { id: "refused", result: "refused", failure: { cause: "refused", reason: "It did not run: the owner has no access to the connection “finance”.", advice: "Nothing in the code failed.", message: "the owner has no access to the connection “finance”" }, more: { files: 0 } },
  failed("saved", ...UP, { state_written: { week: "2026-12-14", done: 118 }, state_checkpoint: true }),
  failed("looked", ...UP, {}, { looked_at: ago(12_000), looked_by: SAM, note: "The warehouse was restarted at 7:00 AM. The next run worked.", attention: false }),
  { id: "running", result: "running", more: { progress: { done: 118, total: 212, message: "Stores read" } } },
  { id: "stopping", result: "running", more: { stopping: true } },
  { id: "silent", result: "not_responding", detail: { attempts: [{ attempt: 1, ended_at: ago(6), outcome: "unresponsive", worker: "worker-2" }], heartbeat_at: ago(4), locked_by: "worker-1" } },
  { id: "queued", result: "queued" },
  { id: "asks", result: "waiting", more: { request_id: "apr_plan_exact" }, detail: { plan: { calls: 6, items: 14, sent: 0, sent_items: 0 } } },
  { id: "file", result: "waiting", more: { request_id: "apr_file_v7" }, detail: { files: [{ name: "prices.csv", version: 5, reference: "mcp:resource:res-prices", approved: false }] } },
  { id: "approved", result: "approved", more: { request_id: "apr_plan_sent" }, detail: { plan: { calls: 6, items: 14, sent: 0, sent_items: 0 } } },
  { id: "declined", result: "declined", more: { request_id: "apr_plan_declined" }, detail: { plan: { calls: 6, items: 14, sent: 0, sent_items: 0 } } },
  { id: "expired", result: "expired", more: { request_id: "apr_plan_expired" }, detail: { plan: { calls: 6, items: 14, sent: 0, sent_items: 0 } } },
  { id: "withdrawn", result: "withdrawn", detail: { plan: { calls: 6, items: 14, sent: 0, sent_items: 0 } } },
  { id: "skipped", result: "skipped", by: "schedule", detail: { started_at: undefined } },
  { id: "stopped", result: "stopped", detail: { cancel_requested_by: SAM } },
  { id: "sent", result: "done", by: "approval", detail: { continues_run_id: "au-region-approved" } },
  { id: "event", result: "done", by: "event" },
  { id: "file-event", result: "done", by: "data", detail: { data: { name: "prices.csv", version: 6, reference: "mcp:resource:res-prices" } } },
  { id: "bare", result: "done", more: { files: 1 }, detail: { arguments_not_kept_on: ["crm", "payments"], environment: "dev" } },
];

const region = findAutomation("au-region")!;
const NOW: RunResult[] = ["running", "queued", "not_responding"];
runs.push(...KINDS.map((k, i) => runOf(region, `au-region-${k.id}`, k.result, NOW.includes(k.result) ? 4 - (i % 4) * 0.5 : 1500 + i * 2900, k.by ?? "portal", {
  ...(k.failure && { failure: k.failure, attention: k.id === "mistake" }),
  ...(k.id === "bare" && { environment: "dev" }),
  ...k.more,
})));
sortRuns();

const STATUS: Partial<Record<RunResult, string>> = { done: "succeeded", refused: "failed", not_responding: "running", queued: "pending", skipped: "skipped_overlap", stopped: "canceled" };
const kindOf = (r: MockRun) => KINDS.find((k) => `au-region-${k.id}` === r.id);

export function detailOf(r: MockRun): RunDetail {
  const kind = kindOf(r);
  const began = r.started_at !== undefined && r.result !== "skipped";
  const wrote = r.result === "done";
  return {
    id: r.id,
    script_id: r.automation.id,
    status: STATUS[r.result] ?? r.result,
    cause: r.result === "refused" ? "refused" : r.failure?.cause,
    trigger: r.started_by,
    version: r.version,
    environment: r.environment,
    requested_by: r.started_by === "portal" || r.started_by === "tool" ? ME : undefined,
    created_at: r.created_at,
    started_at: r.started_at,
    finished_at: r.finished_at,
    fire_time: r.created_at,
    duration_ms: r.duration_ms,
    liveness: r.result === "not_responding" ? "unresponsive" : r.result === "running" ? "executing" : undefined,
    progress: r.progress,
    cancel_requested: r.stopping,
    cancel_requested_by: r.stopping || r.result === "stopped" ? ME : undefined,
    error: r.failure?.message,
    looked_at: r.looked_at,
    looked_by: r.looked_by,
    looked_note: r.looked_at ? r.note : undefined,
    request_id: r.request_id,
    params: r.params ?? givenOf(r.automation.id),
    outputs: FILES.slice(0, wrote ? r.files : 0),
    ...(began && {
      log: (r.failure ? PRINTED.slice(0, 2) : PRINTED).join("\n"),
      metrics: { queries: 3, exports: r.files, steps: 1200, peak_memory_bytes: 38_000_000, slowest_statement: { elapsed_ms: 8400, limit_ms: 120_000 } },
      state_read: { week: "2026-12-07" },
      state_revision: 40,
      ...(wrote && { state_written: { week: "2026-12-14" }, state_revision_written: 41 }),
    }),
    ...kind?.detail,
  };
}

export const postsOf = (r: MockRun): Post[] => kindOf(r)?.posts ?? (r.id === "script-001-run" ? [message(4)] : []);
