import { http, HttpResponse } from "msw";

import type { Mark, MarkKind, TimelineRow } from "@/api/automations/schedules";
import type { Schedule, ScheduleState } from "@/api/automations/types";
import { clockChanges, DAY, isEvery, nextRuns, readCron, runsBetween, startOfDay } from "@/lib/scheduleCron";
import { automations, mayChange, projectsOf, runs, scheduleOf, signedIn, type MockAutomation, type MockHandler } from "../../data/automations/store";
import { failedToday, manySchedules, wantsMany } from "../../data/automations/manySchedules";
import { mockList, type MockList } from "../../serverList";
import { PORTAL } from "./shared";

// Every schedule in a list and over time (#3400).

function howOften(cron: string): string {
  const read = readCron(cron, { lastDay: true });
  if ("error" in read) return "unknown";
  if (isEvery(read)) return read.every < 3_600_000 ? "minutes" : "hours";
  const [minute, hour, date, , day] = cron.split(" ");
  if (minute === "*" || minute!.includes("/")) return "minutes";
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
  const row: Schedule = {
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
  return withRhythm(row);
}

const all = (): Schedule[] => (wantsMany() ? manySchedules().map((s) => withRhythm({ ...s, how_often: howOften(s.cron_spec) })) : own());
const withRhythm = (s: Schedule): Schedule => ({ ...s, runs_per_day: perDay(s) });
const own = () => automations.flatMap((a) => a.handlers.filter((h) => h.cron_spec).map((h) => scheduleRow(a, h)));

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
  labels: { project: (id) => (id === "none" ? "No project" : (all().flatMap((s) => s.automation.projects).find((p) => p.id === id)?.name ?? id)) },
};

/** How many runs of one schedule the server names, by the days of the timeline. */
const NAMED: Record<number, number> = { 1: 24, 7: 56, 91: 45 };
const isOften = (s: Schedule) => s.how_often === "minutes" || s.how_often === "hours";
const isOdd = (m: Mark) => m.what === "failed" || m.what === "skipped";

function marksOf(s: Schedule, from: number, to: number): Mark[] {
  const read = readCron(s.cron_spec, { lastDay: true });
  if ("error" in read) return [];
  const own = runs.filter((r) => r.schedule_id === s.id);
  const known = new Map(own.map((r) => [Math.round(new Date(r.started_at ?? r.created_at).getTime() / 60_000), r]));
  const fires = isEvery(read) ? nextRuns(read, s.timezone, from, 3000).filter((f) => f.at < to) : runsBetween(read, s.timezone, from, to);
  const past = own.filter((r) => r.result === "running").map((r): Mark => ({ at: r.started_at!, what: "running", run_id: r.id }));
  return [...past, ...fires.map(({ at }): Mark => {
    const run = known.get(Math.round(at / 60_000));
    const what: MarkKind = at > Date.now() ? (s.enabled && s.state !== "off" ? "planned" : "paused") : run?.result === "failed" || failedToday(s, at) ? "failed" : run?.result === "skipped" ? "skipped" : "done";
    return { at: new Date(at).toISOString(), what, run_id: run?.id };
  })].sort((a, b) => a.at.localeCompare(b.at));
}

function linesOf(marks: Mark[], from: number): TimelineRow["lines"] {
  const lines: Partial<Record<MarkKind, number[]>> = {};
  for (const m of marks) (lines[m.what] ??= []).push(Math.floor((new Date(m.at).getTime() - from) / 60_000));
  return lines;
}

const barOf = (what: MarkKind, own: Mark[]) => (own.length ? [{ what, from: own[0]!.at, to: own[own.length - 1]!.at }] : []);

/** The runs of a schedule as the server gives them: each, as minutes, or the first and the last. */
export function timelineRow(schedule: Schedule, marks: Mark[], from: number, days: number): TimelineRow {
  const counts: TimelineRow["counts"] = {};
  marks.forEach((m) => (counts[m.what] = (counts[m.what] ?? 0) + 1));
  if (marks.length <= NAMED[days]!) return { schedule, counts, marks };
  const [odd, others] = [marks.filter(isOdd), marks.filter((m) => !isOdd(m))];
  if (marks.length <= (isOften(schedule) ? 300 : 800)) return { schedule, counts, band: true, marks: odd, lines: linesOf(others, from) };
  const coming = (m: Mark) => m.what === "planned" || m.what === "paused";
  const bars = [...barOf("done", others.filter((m) => !coming(m))), ...barOf("planned", others.filter((m) => m.what === "planned")), ...barOf("paused", others.filter((m) => m.what === "paused"))];
  return { schedule, counts, band: true, marks: odd.slice(0, 100), bars };
}

export type WithMarks = [schedule: Schedule, marks: Mark[]];

/** How many runs at set times start in each part of the drawing. */
export function mockStarts(all: WithMarks[], from: number, to: number, parts: number): number[] {
  const out = Array.from({ length: parts }, () => 0);
  for (const [s, marks] of all) if (!isOften(s)) for (const m of marks) if (m.what !== "paused") out[Math.min(parts - 1, Math.floor(((new Date(m.at).getTime() - from) / (to - from)) * parts))]! += 1;
  return out;
}

/** The minute at which the most automations with a set time start, from five on. */
export function mockBusiest(all: WithMarks[]) {
  const minutes = new Map<string, Schedule[]>();
  const each = (often: boolean, take: (at: string, s: Schedule) => void) => all.forEach(([s, marks]) => isOften(s) === often && marks.forEach((m) => m.what !== "paused" && take(m.at, s)));
  each(false, (at, s) => minutes.set(at, [...(minutes.get(at) ?? []), s]));
  const automationsOf = (list: Schedule[]) => new Set(list.map((s) => s.automation.id)).size;
  const [top] = [...minutes].sort((a, b) => automationsOf(b[1]) - automationsOf(a[1]) || a[0].localeCompare(b[0]));
  if (!top || automationsOf(top[1]) < 5) return undefined;
  const others: Schedule[] = [];
  each(true, (at, s) => at === top[0] && others.push(s));
  return { at: top[0], schedules: top[1].map((s) => s.id), automations: automationsOf(top[1]), others: automationsOf(others) || undefined };
}

/** The most runs on one day, for a schedule that runs every few minutes or hours. */
function perDay(s: Schedule): number | undefined {
  const read = readCron(s.cron_spec, { lastDay: true });
  if ("error" in read || !isOften(s)) return undefined;
  if (isEvery(read)) return Math.floor(DAY / read.every);
  const today = Math.floor(Date.now() / DAY);
  return Math.max(...[1, 2, 3, 4, 5, 6, 7].map((d) => runsBetween(read, s.timezone, startOfDay(today + d, s.timezone), startOfDay(today + d + 1, s.timezone)).length));
}

/** The runs to come of the reader's automations that run once a day or less, from one day to another, both included. */
export function plannedRuns(from: string, to: string, zone: string, project: string) {
  const dayOf = (day: string) => Math.floor(Date.parse(day) / DAY);
  const [start, end] = [startOfDay(dayOf(from), zone), startOfDay(dayOf(to) + 1, zone)];
  const mine = all().filter((s) => s.automation.owner === signedIn() && s.state !== "cannot_run" && (!project || s.automation.projects.some((p) => p.id === project)));
  const read = mine.map((s) => ({ id: s.automation.id, name: s.automation.display_name, often: isOften(s), zone: s.timezone, runs: marksOf(s, start, end).filter((m) => m.what === "planned") }));
  // An automation that runs twice on a day, by one schedule or by several, is left out.
  const often = new Set(read.filter((s) => s.often).map((s) => s.id));
  const held = new Set<string>();
  for (const s of read.filter((r) => !r.often)) {
    for (const m of s.runs) {
      const day = `${s.id} ${new Date(m.at).toLocaleDateString("en-CA", { timeZone: s.zone })}`;
      if (held.has(day)) often.add(s.id);
      held.add(day);
    }
  }
  return read.filter((s) => !often.has(s.id)).flatMap((s) => s.runs.map((m) => ({ id: s.id, name: s.name, at: m.at })));
}

async function timeline(request: Request) {
  const url = new URL(request.url);
  const zone = url.searchParams.get("tz") ?? "UTC";
  const by = url.searchParams.get("by");
  const [days, parts]: [number, number] = by === "day" ? [1, 24] : by === "week" ? [7, 28] : [91, 13];
  const day = Math.round(new Date(`${url.searchParams.get("from")}T00:00:00Z`).getTime() / DAY);
  const [from, to] = [startOfDay(day, zone), startOfDay(day + days, zone)];
  url.searchParams.set("per_page", "1000");
  const found = (await mockList(new Request(url), all().sort(LIST.sorts!.name), { ...LIST, order: undefined }).json()) as { items: Schedule[]; total: number; all: number; filters: object };
  const read = found.items.map((s): WithMarks => [s, marksOf(s, from, to)]);
  return HttpResponse.json({
    from: new Date(from).toISOString(),
    to: new Date(to).toISOString(),
    now: new Date().toISOString(),
    rows: read.map(([s, marks]) => timelineRow(s, marks, from, days)),
    starts: mockStarts(read, from, to, parts),
    busy: by === "quarter" ? undefined : mockBusiest(read),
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

