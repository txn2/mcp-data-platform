import { http, HttpResponse } from "msw";

import { MINE, type PlannedLine, type RunDay, type TimelineLine, type TimelinePart, type TimelinePlanned, type TimelineSum } from "@/api/portal/hooks/projectTimeline";
import { mockNotifications } from "../data/inbox";
import { entries, entryView, logOf } from "../data/logStore";
import { plannedActivity } from "../data/planStore";
import { store } from "../data/projectStore";
import { mockDirectoryUsers } from "../data/users";
import { MOCKUPS } from "../isMockups";
import { bookingPages } from "../data/mockupFiles";
import { epics, epicView, itemView, live } from "../data/workStore";
import { datesOf } from "./projectPlan";
import { projectsWithin } from "./projects";

// A project's timeline (#3322), as internal/project/timeline answers it. The
// website project has a history; any other has its creation. Times stand at
// fixed distances before today, so that every range holds some.

const PORTAL = "/api/v1/portal";
const KEPT = 365;
const HOUR = 3_600_000;
const DAY = 24 * HOUR;
const [SARAH, MARCUS, LISA] = ["sarah.chen@example.com", "marcus.johnson@example.com", "lisa.chang@example.com"];

/** A time of day some days before today. */
const ago = (days: number, hour: number, minute = 0) => {
  const d = new Date();
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() - days, hour, minute).toISOString();
};

let n = 0;
const line = (at: string, kind: string, what: string, actor: string, said: TimelinePart[], more: Partial<TimelineLine> = {}): TimelineLine => ({ id: `t${++n}`, at, kind, what: `${kind}:${what}`, ...(actor && { actor }), ...(said.length > 0 && { said }), project: "prj_web", project_name: "Northwind website", ...more });

const site = (release: number) => ({ name: "northwind-www", path: `/portal/sites/northwind-www/releases/${release}`, detail: `release ${release}` });
const item = (ref: string, title: string) => ({ name: `${ref} ${title}`, path: `/portal/projects/prj_web/work/${ref}` });
const page = { name: "Opening day", path: "/portal/projects/prj_web/knowledge/kp_web_opening" };
const SYNC = { automation: "scr_sync", name: "Nightly inventory sync", path: "/portal/automations/scr_sync" };

function runDay(days: number, runs: number, failed: number): TimelineLine {
  const first = ago(days, 2);
  return line(failed ? ago(days, 1 + failed) : ago(days, runs === 1 ? 2 : 23), "automation", "ran", "", [], {
    wrong: failed > 0,
    runs: { ...SYNC, day: ago(days, 12).slice(0, 10), runs, failed, first_at: first, ...(failed > 0 && { failed_from: first, failed_to: ago(days, 1 + failed) }) },
  });
}

const LABELS: Record<string, string> = {
  "work:close": "closed", "work:create": "created", "work:due": "changed the due date", "work:comment": "commented", "knowledge_page:comment": "commented", "work:state": "moved to another state", "work:log_add": "recorded an entry", "work:log_change": "changed an entry", "site:release": "released", "site:roll_back": "rolled back",
  "application:release": "released", "automation:save": "saved", "automation:ran": "ran", "asset:save": "saved a new version", "knowledge_page:save": "saved", "project:create": "created", "project:link": "added", "project:member": "changed the team", "resource:add": "added", "prompt:save": "saved",
};

const WEB: TimelineLine[] = [
  ...Array.from({ length: 28 }, (_, i) => runDay(i, i < 9 ? 24 : 1, i === 1 ? 3 : i === 4 ? 1 : 0)),
  line(ago(0, 0, 40), "site", "release", SARAH, [{ text: "released " }, site(14), { text: " to live" }], { note: "Opening hours for the first week, and the new map." }),
  line(ago(0, 0, 25), "work", "close", MARCUS, [{ text: "closed " }, item("WEB-5", "Check the map on a phone"), { text: " as done" }]),
  line(ago(1, 16, 12), "work", "due", SARAH, [{ text: "changed the due date of " }, item("WEB-3", "Order the photos"), { text: " to " }, { day: "2027-01-04" }]),
  line(ago(1, 15, 5), "work", "create", LISA, [{ text: "created " }, item("WEB-9", "Print the price tags")]),
  line(ago(2, 11, 5), "site", "roll_back", SARAH, [{ text: "rolled " }, { name: "northwind-www", path: "/portal/sites/northwind-www" }, { text: " back to release 12" }], { wrong: true, note: "The form did not send." }),
  line(ago(3, 14, 30), "application", "release", MARCUS, [{ text: "released " }, { name: "booking", path: "/portal/applications/app-shop/releases", detail: "release 5" }, { text: " to live" }], { agent: true }),
  line(ago(3, 13, 10), "application", "release", MARCUS, [{ text: "released " }, { name: "booking", path: "/portal/applications/app-shop/releases", detail: "release 4" }, { text: " to test" }], { agent: true }),
  line(ago(6, 10, 20), "knowledge_page", "save", LISA, [{ text: "saved " }, page, { text: ", version 12" }]),
  line(ago(7, 9, 15), "automation", "save", MARCUS, [{ text: "saved " }, { name: SYNC.name, path: `${SYNC.path}?version=7`, detail: "version 7" }], { agent: true, note: "Tries again when a page is refused" }),
  line(ago(9, 9), "asset", "save", SARAH, [{ text: "saved a new version of " }, { name: "Store map" }]),
  line(ago(11, 12), "resource", "add", LISA, [{ text: "added " }, { name: "floor-plan.pdf" }]),
  line(ago(12, 8), "prompt", "save", MARCUS, [{ text: "saved " }, { name: "Reply to a supplier" }]),
  line(ago(12, 13), "project", "link", SARAH, [{ text: "added " }, { name: "northwind-www", path: "/portal/sites/northwind-www" }]),
  line(ago(13, 12, 50), "project", "member", SARAH, [{ text: "added " }, { person: MARCUS }, { text: " as a Member" }]),
  line(ago(15, 10), "site", "release", SARAH, [{ text: "released " }, site(12), { text: " to live" }], { before_link: true }),
];

const comment = (ref: string, title: string, event: string) => ({ name: `${ref} ${title}`, path: `/portal/projects/prj_web/work/${ref}#comment-${event}` });
const pictures = bookingPages.map((f) => ({ resource_id: f.id, name: f.display_name }));
const REPORT = { name: "Stock report", path: "/portal/assets/ast-001" };
const saves = (days: number, from: number, count: number) => Array.from({ length: count }, (_, i) => ({ at: ago(days, 23 - i), name: `Version ${from - i}`, path: `${REPORT.path}?version=${from - i}` }));

/** Comments, a move, and what an automation and an assistant saved over and over (#3735). */
const TALK: TimelineLine[] = [
  line(ago(0, 0, 50), "work", "comment", SARAH, [{ text: "commented on " }, comment("WEB-23", "Pick which locations take bookings", "thr-work-3-e1")], { note: "I went through it at Harbor Street this morning. Open the booking page and pick a location. The Pier is still offered.", pictures }),
  line(ago(0, 0, 35), "work", "comment", MARCUS, [{ text: "replied to a comment on " }, comment("WEB-23", "Pick which locations take bookings", "thr-work-1-e1")], { note: "January works for the desk." }),
  line(ago(0, 0, 30), "work", "state", SARAH, [{ text: "moved " }, item("WEB-26", "Confirmation text opens the booking"), { text: " from To Do to Blocked" }], { note: "The provider has to raise our limit first" }),
  line(ago(1, 23), "asset", "save", "", [{ text: "saved 24 versions of " }, REPORT], { automation: { name: "Hourly stock report", path: "/portal/automations/scr_sync" }, versions: saves(1, 212, 24) }),
  line(ago(1, 17, 40), "asset", "save", LISA, [{ text: "saved 6 versions of " }, { name: "Opening plan", path: "/portal/assets/ast-002" }], { agent: true, versions: saves(1, 9, 6) }),
  line(ago(1, 14, 20), "knowledge_page", "comment", LISA, [{ text: "commented on " }, { ...page, path: `${page.path}#thread-thr-opening` }], { note: "The first hour should be for the people on the list only." }),
];

/** What was recorded in a project (#3712), each value after the name of its field (#3736). A field for managers is left out. */
function loggedIn(project: string): TimelineLine[] {
  return entries.map((e) => ({ e, v: entryView(e) })).filter(({ v }) => v.on.project.id === project).flatMap(({ e, v }) => {
    const values = v.values.filter((x) => !logOf(e.log)?.fields.some((f) => f.key === x.field && f.visibility === "managers")).map((x) => `${x.label} ${x.text}`).join(", ");
    const said = (what: string): TimelinePart[] => [{ text: `${what} ${v.log_label} on ` }, v.on.kind === "project" ? { text: "the project" } : { name: `${v.on.reference} ${v.on.title}`, path: v.on.url }, { text: `: ${values}` }];
    return [line(e.created_at, "work", "log_add", e.by, said("recorded"), { agent: e.by_agent, note: v.note }), ...e.changes.map((c) => line(c.at, "work", "log_change", c.by.email, said("changed")))];
  });
}

/** What happened to the work items of a project with planned work: created, and closed. */
function workedIn(project: string): TimelineLine[] {
  return plannedActivity(project).flatMap((x) => {
    const v = itemView(x);
    const named = { name: `${v.reference} ${v.title}`, path: `/portal/projects/${project}/work/${v.reference}` };
    const closed = v.state === "closed" ? [line(v.state_at, "work", "close", v.assignee ?? SARAH, [{ text: "closed " }, named, { text: " as done" }])] : [];
    return [line(ago(29 - (v.number % 22), 9 + (v.number % 8), (v.number * 7) % 60), "work", "create", SARAH, [{ text: "created " }, named]), ...closed];
  });
}

const spanOfPlan = (q: URLSearchParams): [string, string] => { const [a, b] = period(q); const say = (t: number) => { const d = new Date(t); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`; }; return [say(a), say(b - 1)]; };

/** The projects a timeline is about: one with those below it, or all of the reader's that hold planned work. */
const inPlan = (id: string, sub: boolean) => (id !== MINE ? projectsWithin(id, sub).map((p) => p.id) : mineIsEmpty() ? [] : [...store.values()].filter((s) => s.summary.status === "active" && !["prj_pier", "prj_names"].includes(s.summary.id)).map((s) => s.summary.id));
const datesIn = (id: string, within: string[]) => (id !== MINE ? datesOf(id) : [...new Map(within.flatMap((p) => datesOf(p)).map((d) => [d.id, d])).values()].sort((a, b) => a.first.localeCompare(b.first)));

/** The epics, work items and dates of the projects asked for that have a day in this time (#3594). */
function planned(id: string, q: URLSearchParams): TimelinePlanned {
  const within = inPlan(id, q.get("include_sub_projects") === "true");
  const [first, last] = spanOfPlan(q);
  const [kinds, who, text] = [q.getAll("kind"), q.getAll("who"), (q.get("q") ?? "").toLowerCase()];
  if ((kinds.length && !kinds.includes("work")) || q.getAll("what").length || q.get("wrong") === "true") return { lines: [], dates: [], undated: 0 };
  const isIn = (x: { start?: string; due?: string; state?: string; status?: string }) => {
    const [from, to] = [x.start ?? x.due, x.due ?? x.start].sort();
    const goesOn = !x.due && ![x.state, x.status].some((s) => s === "closed" || s === "archived");
    return Boolean(from) && from! <= last && (goesOn || to! >= first);
  };
  const fits = (x: { title: string; assignee?: string }) => x.title.toLowerCase().includes(text) && (!who.length || who.includes(x.assignee ?? ""));
  const mine = (who?: string) => id !== MINE || who === SARAH;
  const own = within.flatMap((p) => live(p)).map((x) => itemView(x)).filter((x) => mine(x.assignee));
  const items: PlannedLine[] = own.filter((x) => isIn(x) && fits(x)).map((x) => ({ id: x.id, kind: "work_item", reference: x.reference, title: x.title, path: `/portal/projects/${x.project}/work/${x.reference}`, start: x.start, due: x.due, state: x.state, assignee: x.assignee, epic: x.epic, late: x.late, project: x.project, project_name: store.get(x.project)!.summary.name }));
  const over: PlannedLine[] = epics.filter((e) => within.includes(e.project)).map((e) => epicView(e)).filter((e) => mine(e.owner)).filter((e) => (isIn(e) && fits({ title: e.title, assignee: e.owner })) || items.some((x) => x.epic === e.id)).map((e) => ({ id: e.id, kind: "epic", reference: e.reference, title: e.title, path: `/portal/projects/${e.project}/work/${e.reference}`, start: e.start, due: e.due, assignee: e.owner, counts: { closed: e.counts.closed, total: e.counts.total }, ongoing: e.perpetual, closed: e.status === "closed", late: e.late, project: e.project, project_name: store.get(e.project)!.summary.name }));
  const byStart = (a: PlannedLine, b: PlannedLine) => (a.start ?? a.due ?? "9999").localeCompare(b.start ?? b.due ?? "9999");
  const chosen = kinds.length > 0 || who.length > 0;
  const undated = chosen || text || id === MINE ? [] : own.filter((x) => x.state !== "closed" && !x.start && !x.due);
  return { lines: [...over.sort(byStart), ...items.sort(byStart)], dates: chosen ? [] : datesIn(id, within).filter((d) => d.name.toLowerCase().includes(text) && d.first <= last && (d.last ?? d.first) >= first), undated: undated.length, undated_in: [...new Set(undated.map((x) => x.project))] };
}

/** The last day after today that something is planned for. */
function plannedTo(id: string, sub: boolean): string | undefined {
  const within = inPlan(id, sub);
  const now = ago(0, 12).slice(0, 10);
  const days = [...within.flatMap((p) => live(p)).filter((x) => x.state !== "closed").flatMap((x) => [x.start, x.due]), ...epics.filter((e) => within.includes(e.project) && e.status !== "closed").flatMap((e) => [e.start, e.due]), ...datesIn(id, within).flatMap((d) => [d.first, d.last])];
  return days.filter((d): d is string => Boolean(d) && d! > now).sort().pop();
}

/** Every line of the projects asked for, the newest first, a project's creation the last of its own. */
function linesOf(id: string, sub: boolean): TimelineLine[] {
  return projectsWithin(id, sub)
    .flatMap(({ id: at }) => {
      const s = store.get(at)!.summary;
      const made = line(at === "prj_web" || plannedActivity(at).length > 0 ? ago(at === "prj_web" ? 29 : 30, 9) : s.created_at, "project", "create", SARAH, [{ text: `created ${at === id ? "the project" : "the sub-project"}` }]);
      return [...(at === "prj_web" ? [...(MOCKUPS ? TALK : []), ...WEB] : []), ...loggedIn(at), ...workedIn(at), { ...made, id: `made:${at}` }].map((l) => ({ ...l, project: at, project_name: s.name }));
    })
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
}

const isDay = (v: string) => /^\d{4}-\d{2}-\d{2}$/.test(v);
function period(q: URLSearchParams): [number, number] {
  const [from, to] = [q.get("from"), q.get("to")];
  const end = to ? (isDay(to) ? Date.parse(`${to}T00:00:00`) + DAY : Date.parse(to)) : Date.parse(ago(-1, 0));
  return [from ? Date.parse(isDay(from) ? `${from}T00:00:00` : from) : 0, end];
}

const nameOf = (email = "") => { const u = mockDirectoryUsers.find((x) => x.email === email); return u ? `${u.first_name} ${u.last_name}` : ""; };
const textOf = (l: TimelineLine) => `${l.runs?.name ?? ""} ${nameOf(l.actor)} ${(l.said ?? []).map((p) => `${p.text ?? ""}${p.name ?? ""}`).join("")} ${l.note ?? ""}`.toLowerCase();

/** What the reader was told, as lines of their own timeline (#3598). */
const toldLines = (): TimelineLine[] => (mineIsEmpty() ? [] : mockNotifications().map((x) => {
  const by = x.actor && x.subject.startsWith(x.actor) ? x.actor : undefined;
  const rest = by ? x.subject.slice(by.length).trim() : x.subject;
  return line(x.received_at, x.category, "told", x.actor ?? "", [...(by ? [{ person: by }, { text: " " }] : []), { name: rest, path: x.link }], { whole: true, note: x.excerpt, project: MINE });
}));
const mineIsEmpty = () => { try { return localStorage.getItem("mock-plan") === "none"; } catch { return false; } };

function within(id: string, q: URLSearchParams): TimelineLine[] {
  const [from, to] = period(q);
  return (id === MINE ? toldLines() : linesOf(id, q.get("include_sub_projects") === "true")).filter((l) => Date.parse(l.at) >= from && Date.parse(l.at) < to);
}

function asked(id: string, q: URLSearchParams): TimelineLine[] {
  const [kinds, what, who, text] = [q.getAll("kind"), q.getAll("what"), q.getAll("who"), (q.get("q") ?? "").toLowerCase()];
  return within(id, q).filter((l) => (!kinds.length || kinds.includes(l.kind)) && (!what.length || what.includes(l.what)) && (!who.length || who.includes(l.actor || "-")) && (q.get("wrong") !== "true" || l.wrong) && textOf(l).includes(text));
}

const sumOf = (lines: TimelineLine[]): TimelineSum => ({
  changes: lines.filter((l) => !l.runs).length,
  runs: lines.reduce((x, l) => x + (l.runs?.runs ?? 0), 0),
  failed: lines.reduce((x, l) => x + (l.runs?.failed ?? 0), 0),
  rolled_back: lines.filter((l) => l.wrong && !l.runs).length,
});

/** As the server's: pieces shorter than a day only for a week or less. */
const STEPS: [string, number][] = [["15m", HOUR / 4], ["1h", HOUR], ["3h", 3 * HOUR], ["6h", 6 * HOUR], ["1d", DAY], ["3d", 3 * DAY], ["7d", 7 * DAY], ["14d", 14 * DAY], ["1mo", 30 * DAY], ["3mo", 91 * DAY], ["6mo", 182 * DAY], ["1y", 365 * DAY]];

function table(id: string, q: URLSearchParams) {
  const lines = asked(id, q);
  const [asks, to] = period(q);
  const from = asks || Math.min(to - DAY, Date.parse(lines[lines.length - 1]?.at ?? ago(0, 0)));
  const start = new Date(from).setHours(asks ? new Date(from).getHours() : 0, asks ? new Date(from).getMinutes() : 0, 0, 0);
  const [step, long] = STEPS.find(([, l]) => (l >= DAY || to - start <= 7 * DAY + HOUR) && (to - start) / l <= Number(q.get("columns") ?? 30)) ?? STEPS[STEPS.length - 1]!;
  const cuts: number[] = [];
  for (let t = start; t < to; t += long) cuts.push(t);
  const kinds = [...new Set(lines.map((l) => l.kind))];
  const rows = kinds.map((kind) => ({
    kind,
    cells: cuts.map((c, column) => ({ column, ...sumOf(lines.filter((l) => l.kind === kind && Date.parse(l.at) >= c && Date.parse(l.at) < c + long)) })).filter((c) => c.changes + c.runs > 0),
  }));
  return { from: new Date(start).toISOString(), to: new Date(to).toISOString(), step, cuts: [...cuts, to].map((c) => new Date(c).toISOString()), rows, sum: sumOf(lines), runs_kept_days: KEPT };
}

function runsOf({ automation, day, runs, failed }: RunDay) {
  const start = Date.parse(`${day}T02:00:00`);
  return Array.from({ length: runs }, (_, i) => ({ id: `run_${day}_${i}`, at: new Date(start + i * 0.9 * HOUR).toISOString(), status: i < failed ? "failed" : "succeeded", started: i === 7 ? "portal" : "schedule", ...(i === 7 && { by: SARAH }), ...(i < failed && { why: "The store system did not answer." }), path: `/portal/automations/${automation}/runs/run_${day}_${i}` }));
}

const counted = (values: string[]) => [...new Set(values)].map((value) => ({ value, label: LABELS[value], count: values.filter((v) => v === value).length }));

/** A route of a project the caller opens, given its id and the request's query. */
const serving = <T extends object>(part: string, answer: (id: string, q: URLSearchParams) => T) =>
  http.get(`${PORTAL}/projects/:id/timeline/${part}`, ({ params, request }) => {
    const id = String(params.id);
    return store.has(id) ? HttpResponse.json(answer(id, new URL(request.url).searchParams)) : HttpResponse.json({ detail: "no project by that id that you are on the team of" }, { status: 404 });
  });

/** And the same route of the reader's own timeline (#3598). */
const both = <T extends object>(part: string, answer: (id: string, q: URLSearchParams) => T) =>
  [http.get(`${PORTAL}/my-timeline/${part}`, ({ request }) => HttpResponse.json(answer(MINE, new URL(request.url).searchParams))), serving(part, answer)];

export const projectTimelineHandlers = [
  both("table", table),
  both("planned", planned),
  both("lines", (id, q) => {
    const all = asked(id, q);
    const every = q.get("all_runs") === "true" || q.get("q") || q.getAll("what").length > 0 || q.getAll("kind").includes("automation");
    const lines = every ? all : all.filter((l) => !l.runs || l.runs.failed > 0);
    const [from, to] = period(q);
    const [at, limit] = [Number(q.get("cursor") || 0), Number(q.get("limit") || 50)];
    return { lines: lines.slice(at, at + limit).map((l) => ({ ...l, what: l.what.split(":")[1]! })), ...(at + limit < lines.length && { next_cursor: String(at + limit) }), total: lines.length, sum: sumOf(all), quiet_runs: every ? 0 : all.reduce((x, l) => x + (l.runs && !l.runs.failed ? l.runs.runs : 0), 0), from: new Date(from).toISOString(), to: new Date(to).toISOString(), runs_kept_days: KEPT };
  }),
  both("offered", (id, q) => {
    const lines = within(id, q);
    const all = id === MINE ? toldLines() : linesOf(id, q.get("include_sub_projects") === "true");
    const before = all.find((l) => Date.parse(l.at) < period(q)[0]);
    return { kinds: counted(lines.map((l) => l.kind)), what: id === MINE ? [] : counted(lines.map((l) => l.what)), people: counted(lines.map((l) => l.actor || "-")), wrong: lines.filter((l) => l.wrong).length, before_at: before?.at, first_at: all[all.length - 1]?.at, all: all.length, planned_to: plannedTo(id, q.get("include_sub_projects") === "true") };
  }),
  serving("runs", (id, q) => {
    const day = linesOf(id, true).find((l) => l.runs?.automation === q.get("automation") && l.runs.day === q.get("from"))?.runs;
    const runs = day ? runsOf(day) : [];
    return { runs, total: runs.length };
  }),
].flat();
