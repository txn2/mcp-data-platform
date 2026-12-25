import { http, HttpResponse } from "msw";

import type { Mark, MarkKind, TimelineRow } from "@/api/automations/schedules";
import type { Schedule, ScheduleState } from "@/api/automations/types";
import { clockChanges, DAY, isEvery, nextRuns, readCron, runsBetween, startOfDay } from "@/lib/scheduleCron";
import { automations, mayChange, projectsOf, runs, scheduleOf, signedIn, type MockAutomation, type MockHandler } from "../../data/automations/store";
import { mockList, type MockList } from "../../serverList";
import { PORTAL } from "./shared";

// Every schedule in a list and over time (#3400).

function howOften(cron: string): string {
  const read = readCron(cron, { lastDay: true });
  if ("error" in read) return "unknown";
  if (isEvery(read)) return read.every < 3_600_000 ? "minutes" : "hours";
  const [minute, hour, date, , day] = cron.split(" ");
  if (minute!.includes("/")) return "minutes";
  if (hour === "*" || hour!.includes("/")) return "hours";
  if (date !== "*") return "months";
  return day === "*" || day!.includes("-") ? "days" : "weeks";
}

function stateOf(a: MockAutomation, h: MockHandler): ScheduleState {
  if ("error" in readCron(h.cron_spec!, { lastDay: true })) return "unreadable";
  if (a.off) return "off";
  if (a.cannot) return "cannot_run";
  if (!h.enabled) return "paused";
  if (runs.some((r) => r.schedule_id === h.id && r.result === "running")) return "running";
  return a.overdue ? "overdue" : "on";
}

export function scheduleRow(a: MockAutomation, h: MockHandler): Schedule {
  const state = stateOf(a, h);
  const read = readCron(h.cron_spec!, { lastDay: true });
  return {
    ...scheduleOf(a, h),
    automation: { id: a.id, name: a.code, display_name: a.name, owner: a.owner, category: a.category ?? "", tags: a.tags ?? [], projects: projectsOf(a) },
    how_often: howOften(h.cron_spec!),
    state,
    reason: "error" in read ? read.error : a.cannot,
    running_since: runs.find((r) => r.schedule_id === h.id && r.result === "running")?.started_at,
    has_run: runs.some((r) => r.schedule_id === h.id),
    can_change: mayChange(a.owner),
    runs_on_resume: !h.enabled && !a.off && a.id === "au-returns",
    changed_by: h.changed_by,
    changed_at: h.changed_at,
  };
}

const all = () => automations.flatMap((a) => a.handlers.filter((h) => h.cron_spec).map((h) => scheduleRow(a, h)));

const LIST: MockList<Schedule> = {
  text: (s) => [s.automation.display_name, s.automation.name, s.automation.owner, s.automation.category, ...s.automation.tags],
  filters: {
    show: (s) => [s.automation.owner === signedIn() ? "yours" : undefined, s.state === "paused" ? "paused" : undefined].filter(Boolean),
    owner: (s) => [s.automation.owner],
    project: (s) => (s.automation.projects.length ? s.automation.projects.map((p) => p.id) : ["none"]),
    state: (s) => [s.state],
    how_often: (s) => [s.how_often],
    category: (s) => [s.automation.category],
    tag: (s) => (s.automation.tags.length ? s.automation.tags : [""]),
    automation: (s) => [s.automation.id],
  },
  sorts: {
    next_run: (a, b) => (a.next_run_at ?? "9999").localeCompare(b.next_run_at ?? "9999"),
    name: (a, b) => a.automation.display_name.localeCompare(b.automation.display_name),
    owner: (a, b) => a.automation.owner.localeCompare(b.automation.owner),
    category: (a, b) => (a.automation.category || "~").localeCompare(b.automation.category || "~"),
  },
  order: (a, b) => (a.next_run_at ?? "9999").localeCompare(b.next_run_at ?? "9999"),
  labels: { project: (id) => (id === "none" ? "In no project" : (all().flatMap((s) => s.automation.projects).find((p) => p.id === id)?.name ?? id)) },
};

const BAND = 60;

function marksOf(s: Schedule, from: number, to: number): Mark[] {
  const read = readCron(s.cron_spec, { lastDay: true });
  if ("error" in read) return [];
  const own = runs.filter((r) => r.schedule_id === s.id);
  const known = new Map(own.map((r) => [Math.round(new Date(r.started_at ?? r.created_at).getTime() / 60_000), r]));
  const fires = isEvery(read) ? nextRuns(read, s.timezone, from, 500).filter((f) => f.at < to) : runsBetween(read, s.timezone, from, to);
  const past = own.filter((r) => r.result === "running").map((r): Mark => ({ at: r.started_at!, what: "running", run_id: r.id }));
  return [...past, ...fires.map(({ at }): Mark => {
    const run = known.get(Math.round(at / 60_000));
    const what: MarkKind = at > Date.now() ? (s.enabled && s.state !== "off" ? "planned" : "paused") : run?.result === "failed" ? "failed" : run?.result === "skipped" ? "skipped" : "done";
    return { at: new Date(at).toISOString(), what, run_id: run?.id };
  })].sort((a, b) => a.at.localeCompare(b.at));
}

function rowOf(s: Schedule, from: number, to: number): TimelineRow {
  const marks = marksOf(s, from, to);
  const counts: TimelineRow["counts"] = {};
  marks.forEach((m) => (counts[m.what] = (counts[m.what] ?? 0) + 1));
  const band = marks.length > BAND;
  return { schedule: s, band, counts, marks: band ? [] : marks };
}

function startsOf(rows: TimelineRow[], from: number, to: number, parts: number): number[] {
  return Array.from({ length: parts }, (_, i) => {
    const [a, b] = [from + (i * (to - from)) / parts, from + ((i + 1) * (to - from)) / parts];
    return rows.reduce((sum, r) => sum + (r.band ? Math.round((r.counts.planned ?? 0 + (r.counts.done ?? 0)) / parts) || 1 : r.marks.filter((m) => new Date(m.at).getTime() >= a && new Date(m.at).getTime() < b).length), 0);
  });
}

function busiest(rows: TimelineRow[]) {
  const minutes = new Map<string, string[]>();
  rows.forEach((r) => r.marks.forEach((m) => { if (m.what === "planned") minutes.set(m.at, [...(minutes.get(m.at) ?? []), r.schedule.id]); }));
  const [top] = [...minutes].sort((a, b) => b[1].length - a[1].length);
  return top && top[1].length >= 3 ? { at: top[0], schedules: top[1], automations: top[1].length } : undefined;
}

async function timeline(request: Request) {
  const url = new URL(request.url);
  const zone = url.searchParams.get("tz") ?? "UTC";
  const by = url.searchParams.get("by");
  const [days, parts] = by === "day" ? [1, 24] : by === "week" ? [7, 28] : [91, 13];
  const day = Math.round(new Date(`${url.searchParams.get("from")}T00:00:00Z`).getTime() / DAY);
  const [from, to] = [startOfDay(day, zone), startOfDay(day + days, zone)];
  url.searchParams.set("per_page", "1000");
  const found = (await mockList(new Request(url), all().sort(LIST.sorts!.name), { ...LIST, order: undefined }).json()) as { items: Schedule[]; total: number; all: number; filters: object };
  const rows = found.items.map((s) => rowOf(s, from, to));
  return HttpResponse.json({
    from: new Date(from).toISOString(),
    to: new Date(to).toISOString(),
    now: new Date().toISOString(),
    rows,
    starts: startsOf(rows, from, to, parts),
    busy: busiest(rows),
    clocks: clockChanges(zone, day, days).map((c) => ({ day: new Date(c.day * DAY).toISOString().slice(0, 10), forward: c.forward })),
    total: found.total,
    all: found.all,
    filters: found.filters,
  });
}

function preview(asked: URLSearchParams) {
  const read = readCron(asked.get("cron") ?? "", { lastDay: true });
  if ("error" in read) return { runs: [], refusal: read.error, also: [], also_total: 0 };
  const next = nextRuns(read, asked.get("timezone") ?? "UTC", Date.now(), 5).map((r) => new Date(r.at).toISOString());
  const also = all().filter((s) => s.id !== asked.get("except") && s.next_run_at === next[0]).map((s) => s.automation.display_name);
  return { runs: next, also: also.slice(0, 3), also_total: also.length };
}

export const scheduleHandlers = [
  http.get(`${PORTAL}/schedules/list`, ({ request }) => mockList(request, all(), LIST)),
  http.get(`${PORTAL}/schedules/timeline`, ({ request }) => timeline(request)),
  http.get(`${PORTAL}/schedules/preview`, ({ request }) => HttpResponse.json(preview(new URL(request.url).searchParams))),
];

