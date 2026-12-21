import type { RunFile, ScriptContract, ScriptRun, ScriptRunOutput } from "@/api/portal/hooks/scripts";
import { countOf } from "@/pages/approvals/planWords";

// Shared rendering rules for a script's runs and its execution state, so the
// listing and the detail page say the same thing about the same row.

// runStatusVariant maps a run status onto the badge tints. A skipped overlap is
// neither a success nor a failure: it names a fire that was never executed
// because the previous run was still going, which is a fact about the cadence
// rather than an error. A canceled run is somebody's decision, not a fault,
// so it is muted rather than red.
export function runStatusVariant(status: string): "success" | "danger" | "warning" | "info" | "muted" {
  switch (status) {
    case "succeeded":
      return "success";
    case "failed":
      return "danger";
    case "approved":
      return "success";
    case "declined":
      return "danger";
    case "running":
      return "info";
    case "waiting":
    case "skipped_overlap":
    case "skipped_backlog":
      return "warning";
    default:
      return "muted";
  }
}

// runStatusLabel renders a status for a human. The two skips and a run that
// waits for its plan to be approved (#2438) need translating; the rest are
// already words. A skipped backlog is an event the
// script's source stored while as many event runs as the deployment allows
// were already waiting (#2332).
export function runStatusLabel(status: string, cause?: string): string {
  // A run the platform would not execute: nothing in the script failed (#2936).
  if (status === "failed" && cause === "refused") return "refused";
  if (status === "skipped_overlap") return "Skipped (overlap)";
  if (status === "skipped_backlog") return "Skipped (backlog)";
  if (status === "waiting") return "Waiting for approval";
  return status;
}

// runBadge is the badge a run row carries: its status, except that a running
// run whose worker has stopped reporting says so (#1860) rather than reading as
// a run being executed.
export function runBadge(run: Pick<ScriptRun, "status" | "liveness" | "cause">): {
  label: string;
  variant: "success" | "danger" | "warning" | "info" | "muted";
} {
  if (run.status === "running" && run.liveness === "unresponsive") {
    return { label: "worker not responding", variant: "warning" };
  }
  if (run.status === "running" && run.liveness === "lease_expired") {
    return { label: "worker gone", variant: "warning" };
  }
  return { label: runStatusLabel(run.status, run.cause), variant: runStatusVariant(run.status) };
}

// livenessNote says what happens to a running run whose worker has stopped
// reporting, and empty for one whose worker is executing it.
export function livenessNote(run: Pick<ScriptRun, "status" | "liveness">): string {
  if (run.status !== "running") return "";
  switch (run.liveness) {
    case "unresponsive":
      return "The worker executing this run stopped reporting, most likely a replica that was killed. It is taken over when its lease ends, or failed if it has been taken over too often; stopping it ends it now.";
    case "lease_expired":
      return "The worker that held this run stopped reporting and its lease has ended. The next worker takes it over, or fails it if it has been taken over too often; stopping it ends it now.";
    default:
      return "";
  }
}

// causeNote says what a failure means for the owner (#1859): only a script
// error asks for a fix, and a temporary one says the next run should succeed.
// Empty for a script error, whose message is the error itself.
export function causeNote(run: Pick<ScriptRun, "status" | "cause">): string {
  if (run.status !== "failed") return "";
  switch (run.cause) {
    case "upstream":
      return "Temporary: a service the script called was unavailable or answered with an error. Nothing in the script needs fixing, and the next run should succeed.";
    case "transient":
      return "Temporary: the script reported this failure as temporary. The next run should succeed.";
    case "state_conflict":
      return "Temporary: another run saved the script's state first. Its outputs stand, and the next run reads the newer state.";
    case "memory":
      return "The run held more memory than it is allowed. Page the work and export each page with append=True.";
    case "worker_lost":
      return "Its workers kept stopping without a result, most often from running out of memory, so it is not run again.";
    case "platform":
      return "The platform could not execute it. Nothing in the script needs fixing; run it again.";
    case "refused":
      return "Not run: what started it may not run the script now. Nothing in the script failed.";
    default:
      return "";
  }
}

// attemptOutcomeLabel names how one attempt of a run ended.
export function attemptOutcomeLabel(outcome: string): string {
  switch (outcome) {
    case "finished":
      return "finished";
    case "retried":
      return "retried after a platform fault";
    case "released":
      return "released at shutdown";
    case "shed":
      return "requeued to relieve memory";
    case "lease_expired":
      return "worker stopped reporting (lease expired)";
    case "unresponsive":
      return "worker stopped reporting";
    default:
      return outcome;
  }
}

// formatBytes renders a size in the unit a memory budget is written in.
export function formatBytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GiB`;
  if (n >= 1 << 20) return `${Math.round(n / (1 << 20))} MiB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KiB`;
  return `${n} bytes`;
}

// progressText renders a platform.progress report as one line: the count when
// the script gave one, then its message (#1847).
export function progressText(progress?: { message: string; done?: number; total?: number }): string {
  if (!progress) return "";
  let count = "";
  if (progress.done !== undefined && progress.total !== undefined) {
    count = `${progress.done} of ${progress.total}`;
  } else if (progress.done !== undefined) {
    count = `${progress.done}`;
  }
  if (count && progress.message) return `${count} · ${progress.message}`;
  return count || progress.message;
}

// formatWhen renders a timestamp in the reader's own locale, or a dash when
// there is none — a run that has not started has no start time, and inventing
// one would read as though it had.
export function formatWhen(iso?: string): string {
  if (!iso) return "—";
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "—";
  return at.toLocaleString();
}

// runWhen is the time a run row is read against: when it finished, falling back
// to when it started and then to the fire it was created for. A pending run has
// only the last of those, and it is the honest answer to "when is this for".
export function runWhen(run: Pick<ScriptRun, "finished_at" | "started_at" | "fire_time">): string {
  return formatWhen(run.finished_at ?? run.started_at ?? run.fire_time);
}

// dryRunOutputPhrase says what one previewed output IS — a data-region
// refresh, a document, or a table — with its size and destination. One phrase,
// because the draft-checks panel and the review drawer both describe the same
// preview and must not drift.
export function dryRunOutputPhrase(o: {
  format: string;
  row_count: number;
  document?: boolean;
  refresh?: boolean;
  bytes: number;
  destination?: string;
}): string {
  if (o.refresh) {
    return `a data-region refresh (${o.bytes} bytes of JSON)`;
  }
  const shape = o.document
    ? `a ${o.format} document`
    : `${o.row_count} row${o.row_count === 1 ? "" : "s"} as ${o.format}`;
  return `${shape} (${o.bytes} bytes) to ${o.destination || "the portal"}`;
}

// OutputLink is how one output of a run is presented: an asset the platform
// still serves carries a path to it, a file in the resource library carries a
// path to the file and the version this run wrote of it, and an object
// delivered to a bucket carries only where it was written, because the bytes
// left the platform and nothing here will serve them back.
export interface OutputLink {
  label: string;
  detail: string;
  href?: string;
}

// assetDetail reads an asset output's line: a whole write, or the data-region
// refresh that replaced part of one.
function assetDetail(output: ScriptRunOutput): string {
  const version = output.asset_version ?? 1;
  return output.refresh ? `data refresh, asset version ${version}` : `asset version ${version}`;
}

// outputLink describes one recorded output of a run. Which locator the record
// carries decides the line: an asset, a file in the resource library, an object
// in a bucket, or none of the three.
export function outputLink(output: LibraryOutput): OutputLink {
  const link = outputLocation(output);
  // An output an export tool wrote says which (#1854): a trino_export file is
  // a new asset every run, where a platform.export output is one asset
  // versioned run after run.
  if (output.tool) link.detail = `${link.detail} · via ${output.tool}`;
  return link;
}

function outputLocation(output: LibraryOutput): OutputLink {
  if (output.asset_id) {
    return { label: output.name, detail: assetDetail(output), href: `/assets/${output.asset_id}` };
  }
  if (output.resource_id) {
    return {
      label: output.name,
      detail: `library file ${output.key ?? ""}${libraryOf(output)}, version ${output.resource_version ?? 1}`,
      href: `/resources/${output.resource_id}`,
    };
  }
  if (output.bucket) {
    return { label: output.name, detail: `delivered to ${output.bucket}/${output.key ?? ""}` };
  }
  return { label: output.name, detail: output.format || "output" };
}

// LibraryOutput is a library output with the library its file is in (#2080).
type LibraryOutput = ScriptRunOutput & { landed_scope?: string; landed_scope_id?: string };

// libraryOf names a shared library a library output is in (#2080); a file in
// a person's own library reads as it always has.
function libraryOf(output: LibraryOutput): string {
  switch (output.landed_scope) {
    case "global":
      return " in the global library";
    case "persona":
      return ` in the ${output.landed_scope_id ?? ""} persona library`;
    default:
      return "";
  }
}

// executionState is what a script is doing, in the one form both the listing
// and the detail page report it.
//
// The refusal is the run gate's own answer to "would a run requested now be
// admitted", so a page never has to re-derive runnability from a status and an
// enabled flag and reach a different conclusion from the platform.
export function executionState(contract: Pick<ScriptContract, "version" | "refusal">): {
  label: string;
  variant: "success" | "muted" | "warning";
  detail?: string;
} {
  if (contract.refusal) {
    return {
      label: "Not running",
      variant: "warning",
      detail: contract.refusal,
    };
  }
  return { label: `Runs v${contract.version}`, variant: "success" };
}

// RunSummary is what a stretch of run history adds up to. It is computed from
// the runs a page actually loaded, and carries the count it was computed over,
// because "92% succeeded" means nothing without it (#1307).
export interface RunSummary {
  total: number;
  succeeded: number;
  failed: number;
  skipped: number;
  canceled: number;
  /** waiting and unapproved are planned runs (#2438): one whose plan nobody has
   * decided, and one whose plan was declined, withdrawn or left to expire. */
  waiting: number;
  unapproved: number;
  /** medianMs is the median duration of the runs that recorded one. */
  medianMs: number;
  /** lastFailure is the most recent failed run, if the window holds one. */
  lastFailure?: ScriptRun;
}

// OUTCOME_COUNTER names the summary count each terminal status adds to. A
// status not listed (pending, running) is still in flight and counts only
// toward the total.
const OUTCOME_COUNTER: Record<string, "succeeded" | "failed" | "skipped" | "canceled" | "waiting" | "unapproved"> = {
  succeeded: "succeeded",
  approved: "succeeded",
  waiting: "waiting",
  declined: "unapproved",
  withdrawn: "unapproved",
  expired: "unapproved",
  failed: "failed",
  skipped_overlap: "skipped",
  skipped_backlog: "skipped",
  canceled: "canceled",
};

/** summarize folds a run history into what it adds up to. */
export function summarize(runs: ScriptRun[]): RunSummary {
  const out: RunSummary = { total: runs.length, succeeded: 0, failed: 0, skipped: 0, canceled: 0, waiting: 0, unapproved: 0, medianMs: 0 };
  const durations: number[] = [];
  for (const run of runs) {
    const counter = OUTCOME_COUNTER[run.status];
    if (counter) out[counter]++;
    if (run.duration_ms > 0) durations.push(run.duration_ms);
    if (run.status === "failed" && !out.lastFailure) out.lastFailure = run;
  }
  durations.sort((a, b) => a - b);
  if (durations.length > 0) {
    const mid = Math.floor(durations.length / 2);
    out.medianMs =
      durations.length % 2 === 0 ? Math.round((durations[mid - 1]! + durations[mid]!) / 2) : durations[mid]!;
  }
  return out;
}

/** planProduced is what a run that planned its writes (#2438) came to, in the
 * place a run's outputs are counted: what it planned, what it sent, or both.
 * Empty for a run no policy planned. */
export function planProduced(run: Pick<ScriptRun, "plan" | "status">): string {
  if (!run.plan) return "";
  const { calls = 0, approved = 0, sent } = run.plan;
  if (run.status === "failed") return `${sent} of ${countOf(approved || calls, "call")} sent`;
  // What it planned is still to send when it waits, or had already sent some.
  const waits = run.status !== "succeeded" && calls > 0;
  if (waits && sent === 0) return `Plan of ${countOf(calls, "call")}`;
  return `${countOf(sent, "call")} sent${waits ? `, plan of ${calls.toLocaleString("en-US")} more` : ""}`;
}

// readsApproved is the approved versions a finished run read (#2439).
function readsApproved(run: Pick<ScriptRun, "files" | "status">): string {
  if (run.status !== "succeeded") return "";
  const files = (run.files ?? []).filter((f) => f.approved);
  return files.length > 0 ? `Read ${files.map((f) => `${f.name} v${f.version}`).join(", ")}` : "";
}

/** runProduced is what a run came to, in words: the plan it made or sent, the
 * approved versions it read, then the outputs it wrote. A count on its own is
 * the least informative thing the column could hold: "0" and "2" both need the
 * noun to mean anything, and the noun is what the reader is scanning for. */
export function runProduced(run: ScriptRun): string {
  const n = run.output_count;
  const parts = [planProduced(run), readsApproved(run), n > 0 ? countOf(n, "output") : ""].filter(Boolean);
  if (parts.length > 0) return parts.join(", ");
  return awaitedFile(run) ? "" : "nothing";
}

/** awaitedFile is the version a run stopped at because it was not approved. */
export function awaitedFile(run: Pick<ScriptRun, "files">): RunFile | undefined {
  return (run.files ?? []).find((f) => !f.approved);
}

/** successRate is the share of runs that succeeded, or undefined when the
 * window holds none — no runs is not a 0% success rate. A run whose plan waits
 * or was not approved neither succeeded nor failed, and is not counted. */
export function successRate(summary: RunSummary): number | undefined {
  const ended = summary.total - summary.waiting - summary.unapproved;
  if (ended === 0) return undefined;
  return Math.round((summary.succeeded / ended) * 100);
}

// runTrigger is how a run was started, in a word (#1972): a schedule fired it,
// or somebody asked for it, on the page or through an agent.
export function runTrigger(trigger: string): string {
  return trigger === "schedule" ? "scheduled" : "manual";
}

// RUN_TRIGGER_LABELS name what started a run by the handler that did, in the
// handlers' own words, and the two ways a person starts one.
const RUN_TRIGGER_LABELS: Record<string, string> = {
  schedule: "Schedule",
  event: "Webhook",
  data: "Data event",
  watch: "Watch",
  integration: "Integration",
  portal: "Portal",
  tool: "Agent",
  approval: "Approval",
};

/** runTriggerLabel is what started a run, as a column of runs names it. */
export function runTriggerLabel(trigger: string): string {
  return RUN_TRIGGER_LABELS[trigger] ?? trigger;
}

// runPickerLabel is a run as the Flow tab's picker lists it (#1972): when and
// how it happened first, then how it ended and the version it ran, as
// "Sep 28, 10:57 PM · manual · failed · v10".
export function runPickerLabel(
  run: Pick<ScriptRun, "finished_at" | "started_at" | "fire_time" | "trigger" | "status" | "version" | "cause">,
  locale?: string,
): string {
  const iso = run.finished_at ?? run.started_at ?? run.fire_time;
  const at = iso ? new Date(iso) : null;
  const when =
    at && !Number.isNaN(at.getTime())
      ? at.toLocaleString(locale, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" })
      : "—";
  return `${when} · ${runTrigger(run.trigger)} · ${runStatusLabel(run.status, run.cause)} · v${run.version}`;
}
