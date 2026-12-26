import type { AutomationState, Failure, HandlerType, LastRun, ListedAutomation } from "@/api/automations/types";
import { homeZone } from "@/lib/fieldTime";
import { timeOf } from "@/lib/scheduleWords";
import type { Tone } from "@/lib/status";
import { plural, sayWhen } from "@/lib/values";
import { HANDLER, saySchedule } from "../words";

// What the list says about an automation: what starts it, and how it went last time.

export interface Said {
  text: string;
  more?: string;
  tone?: Tone;
}

export const STATES: Record<AutomationState, string> = {
  working: "Working",
  failed: "Failed last time",
  cannot_run: "Cannot run",
  running: "Running now",
  waiting: "Waiting for approval",
  not_responding: "Not responding",
  paused: "Paused",
  off: "Turned off",
  outdated: "Outdated",
  library: "Library",
};

/** They answer whoever calls them, so there is no run to look at. */
const DIRECT: HandlerType[] = ["form", "endpoint", "policy", "transform"];

const ago = (at: string | undefined) => (at ? sayWhen(new Date(at)) : "");

function main(a: ListedAutomation): string {
  const [first] = a.schedules;
  if (first) return saySchedule(first);
  return a.starts[0] ? HANDLER[a.starts[0].type].when : "Only by hand";
}

/** How many other ways there are to start it, after the one that is named. */
const others = (a: ListedAutomation) => {
  const kinds = a.starts.filter((s) => s.type !== "schedule").length;
  return a.schedules.length > 0 ? a.schedules.length - 1 + kinds : Math.max(0, a.starts.length - 1);
};

function sayNext(at: string | undefined): string {
  if (!at) return "No run planned";
  const next = new Date(at);
  return next.getTime() < Date.now() ? `Overdue since ${timeOf(next.getTime(), homeZone())}` : `Next run ${sayWhen(next)}`;
}

const silent = (a: ListedAutomation) => a.starts.length > 0 && a.starts.every((s) => s.on === 0);

function standing(a: ListedAutomation): string {
  if (a.state === "off") return "Turned off";
  if (a.state === "outdated") return a.superseded_by ? `Outdated. Use “${a.superseded_by}” instead` : "Outdated";
  if (a.state === "cannot_run") return "";
  if (silent(a)) return a.schedules.length ? "Paused" : "Handler is off";
  return a.schedules.length ? sayNext(a.next_run_at) : "";
}

export function sayStarts(a: ListedAutomation): Said {
  if (a.library) return { text: "Used by other automations" };
  const n = others(a);
  return { text: `${main(a)}${n > 0 ? `, and ${plural(n, "other way", "other ways")}` : ""}`, more: standing(a) };
}

const RUNS: Record<string, Said> = {
  running: { text: "Running now", tone: "go" },
  pending: { text: "Waiting to start", tone: "wait" },
  queued: { text: "Waiting to start", tone: "wait" },
};

/** "Line 18: the field is missing". Where the message is for administrators only, the reason names the line. */
export function sayFailure(f: Failure | undefined): string | undefined {
  if (!f?.message) return f?.reason;
  return f.line ? `Line ${f.line}: ${f.message}` : f.message;
}

function sayRun(run: LastRun): Said {
  const at = ago(run.finished_at ?? run.started_at ?? run.created_at);
  if (RUNS[run.status]) return RUNS[run.status]!;
  if (run.status === "succeeded" || run.status === "done") return { text: `Done ${at}`, tone: "ok" };
  if (run.status === "failed" || run.failure) return { text: `Failed ${at}${run.looked_at ? ", looked at" : ""}`, more: sayFailure(run.failure), tone: "bad" };
  return { text: `Stopped ${at}`, tone: "off" };
}

export function sayLast(a: ListedAutomation): Said {
  const run = a.last_run;
  if (a.library) return { text: "Libraries do not run" };
  if (a.cannot_run) return { text: "Cannot run", more: a.cannot_run, tone: "bad" };
  if (!run) return { text: a.starts.length > 0 && a.starts.every((s) => DIRECT.includes(s.type)) ? "Answers directly, without runs" : "Has not run yet" };
  if (a.state === "waiting") return { text: "Waiting for approval", tone: "warn" };
  if (a.state === "not_responding") return { text: "Not responding", more: "Another attempt starts later by itself.", tone: "warn" };
  return sayRun(run);
}

/** Something about the whole automation that changes what its row means. */
export const markOf = (a: ListedAutomation): string | undefined => (["off", "outdated", "library"].includes(a.state) ? STATES[a.state] : undefined);
export const lookedAt = (a: ListedAutomation) => Boolean(a.last_run?.looked_at);
