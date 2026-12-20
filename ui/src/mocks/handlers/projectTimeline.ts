import { http, HttpResponse } from "msw";
import type { TimelineChoices, TimelineEntry, TimelineKind, TimelineMarks, TimelinePage, TimelineRun } from "@/api/portal/hooks/projectTimeline";
import { projectNamed, projectsWithin } from "./projects";

// A project's timeline (#3159), as internal/project/timeline answers it. The
// website project has a history; any other has its creation. Times stand at
// fixed distances before today, so the drawing's ranges always hold some.
//   GET /portal/projects/:id/timeline, /timeline/marks, /timeline/runs, /timeline/filters

const PORTAL = "/api/v1/portal";
const KEPT = 365;
const DAY = 24 * 60 * 60 * 1000;

/** ago is a time of day some days before today. */
function ago(days: number, hour: number, minute = 0): string {
  const d = new Date();
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() - days, hour, minute).toISOString();
}

const DANA = "dana@example.com";
const SAM = "sam@example.com";

let n = 0;
const entry = (at: string, kind: TimelineKind, action: string, actor: string, summary: string, more: Partial<TimelineEntry> = {}): TimelineEntry => ({
  id: `e${++n}`,
  at,
  kind,
  action,
  actor,
  agent: false,
  who: more.agent ? `agent for ${actor}` : actor,
  summary,
  project: "prj_web",
  project_name: "",
  ...more,
});

const site = (release: number) => ({ name: "northwind-www", path: `/portal/sites/northwind-www/releases/${release}`, link: "release" });

/** The nightly sync's day: one run each ten minutes for the last day, one a night before it. */
function runDay(days: number, runs: number, failed: number): TimelineEntry {
  const from = ago(days, 0);
  const to = ago(days - 1, 0);
  const how = failed ? `${failed} failed` : runs === 1 ? "succeeded" : "all succeeded";
  return {
    ...entry(new Date(Date.parse(to) - 1).toISOString(), "automation", "ran", "", `Nightly inventory sync: ${runs === 1 ? "1 run" : `${runs} runs`}, ${how}`, {
      name: "Nightly inventory sync",
      path: "/portal/automations/scr_sync",
      link: "automation",
      runs: { automation: "scr_sync", day: from.slice(0, 10), from, to, runs, failed, succeeded: runs - failed },
    }),
    actor: undefined,
    who: "Schedule",
  };
}

const WEB: TimelineEntry[] = [
  runDay(1, 24, 1),
  runDay(2, 24, 0),
  runDay(3, 1, 0),
  entry(ago(3, 16, 12), "site", "promoted", DANA, "northwind-www promoted to prod, release 14", { ...site(14), note: "Booking form on the home page" }),
  entry(ago(3, 15, 40), "site", "published", DANA, "northwind-www published to dev, release 14", { ...site(14), agent: true, note: "Booking form on the home page" }),
  entry(ago(3, 11, 5), "site", "published", DANA, "northwind-www published to dev, release 13", { ...site(13), agent: true, note: "Spacing on phones" }),
  entry(ago(5, 14, 30), "application", "rolled_back", SAM, "booking prod rolled back from release 5 to release 4", { name: "booking", path: "/portal/applications/app-shop/releases", link: "release" }),
  entry(ago(5, 13, 10), "application", "promoted", SAM, "booking promoted to prod, release 5", { name: "booking", path: "/portal/applications/app-shop/releases", link: "release" }),
  entry(ago(8, 10, 20), "knowledge_page", "saved", SAM, "Brand voice saved, version 3", { name: "Brand voice", path: "/portal/projects/prj_web/knowledge/kp_prj_web_brand", link: "page" }),
  entry(ago(9, 9, 15), "automation", "saved", DANA, "Nightly inventory sync saved, version 7", { name: "Nightly inventory sync", path: "/portal/automations/scr_sync?version=7", link: "version", agent: true, note: "Retries a refused page" }),
  entry(ago(12, 13), "project", "linked", DANA, "Linked northwind-www", { name: "northwind-www", path: "/portal/sites/northwind-www", link: "site" }),
  entry(ago(12, 12, 50), "project", "member_added", DANA, `${SAM} added as a Member`, { name: SAM, path: "/portal/projects/prj_web/team", link: "Team" }),
  entry(ago(15, 10), "site", "published", DANA, "northwind-www published to prod, release 12", { ...site(12), before_link: true }),
];

/** madeAt is when a project was made: before its history, where it has one here. */
const madeAt = (id: string) => (id === "prj_web" ? ago(13, 9) : projectNamed(id)!.created_at);

/** entriesOf is every entry of the projects asked for, newest first, each one's creation the last of its own. */
function entriesOf(id: string, sub: boolean): TimelineEntry[] {
  return projectsWithin(id, sub)
    .flatMap((p) => {
      const made = projectNamed(p.id)!;
      const created = { ...entry(madeAt(p.id), "project", "created", made.created_by, `Created ${p.name}`, { name: p.name, path: `/portal/projects/${p.id}`, link: "project" }), id: `c:${p.id}` };
      return [...(p.id === "prj_web" ? WEB : []), created].map((e) => ({ ...e, project: p.id, project_name: p.name }));
    })
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
}

const words = (q: URLSearchParams, key: string) => (q.get(key) ?? "").split(",").filter(Boolean);

/** asked is the entries a request's filters leave. */
function asked(id: string, q: URLSearchParams): TimelineEntry[] {
  const [kinds, actions, actor] = [words(q, "kinds"), words(q, "actions"), q.get("actor")];
  const from = q.get("from") ? Date.parse(q.get("from")!) : -Infinity;
  const to = q.get("to") ? Date.parse(q.get("to")!) : Infinity;
  return entriesOf(id, q.get("include_sub_projects") === "true").filter(
    (e) => (!kinds.length || kinds.includes(e.kind)) && (!actions.length || actions.includes(e.action)) && (!actor || e.actor === actor) && Date.parse(e.at) >= from && Date.parse(e.at) < to,
  );
}

function marksOf(id: string, q: URLSearchParams): TimelineMarks {
  const entries = asked(id, q);
  const made = projectNamed(id)!;
  const changes = entries.filter((e) => !e.runs);
  const days = entries.flatMap((e) => (e.runs ? [e.runs] : [])).reverse();
  const kinds = [...new Set(changes.map((e) => e.kind))];
  return {
    from: q.get("from") ?? entries[entries.length - 1]?.at ?? madeAt(id),
    to: q.get("to") ?? new Date().toISOString(),
    created_at: madeAt(id),
    created_by: made.created_by,
    lanes: kinds.map((kind) => ({
      kind,
      marks: changes
        .filter((e) => e.kind === kind)
        .reverse()
        .map((e) => ({ from: e.at, to: e.at, count: 1, rolled_back: e.action === "rolled_back" ? 1 : 0 })),
    })),
    days: days.map((d) => ({ from: d.from, to: d.to, runs: d.runs, failed: d.failed })),
    failures: days.flatMap((d) => runsOf(d.from, d.runs, d.failed).flatMap((r) => (r.status === "failed" ? [r.at] : []))),
    runs_kept_days: KEPT,
  };
}

/** runsOf is a day's runs, newest first, the earliest ones failed. */
function runsOf(from: string, runs: number, failed: number): TimelineRun[] {
  return Array.from({ length: runs }, (_, i) => ({
    id: `run_${from.slice(0, 10)}_${i}`,
    at: new Date(Date.parse(from) + (i + 0.5) * (DAY / runs)).toISOString(),
    status: i < failed ? "failed" : "succeeded",
    path: `/portal/automations/scr_sync/runs/run_${from.slice(0, 10)}_${i}`,
  })).reverse();
}

const unknown = (id: string) => HttpResponse.json({ detail: `no project "${id}" that you are on the team of` }, { status: 404 });

/** serving is a route of a project the caller opens, given its id and the request's query. */
const serving = <T extends object>(part: string, answer: (id: string, q: URLSearchParams) => T) =>
  http.get(`${PORTAL}/projects/:id/timeline${part}`, ({ params, request }) => {
    const id = String(params.id);
    return projectNamed(id) ? HttpResponse.json(answer(id, new URL(request.url).searchParams)) : unknown(id);
  });

export const projectTimelineHandlers = [
  serving("", (id, q): TimelinePage => {
    const entries = asked(id, q);
    const at = Number(q.get("cursor") || 0);
    const limit = Number(q.get("limit") || 50);
    return { entries: entries.slice(at, at + limit), runs_kept_days: KEPT, ...(at + limit < entries.length ? { next_cursor: String(at + limit) } : {}) };
  }),
  serving("/marks", marksOf),
  serving("/runs", (id, q) => {
    const day = entriesOf(id, true).find((e) => e.runs && e.runs.automation === q.get("automation") && e.runs.from === q.get("from"))?.runs;
    const runs = day ? runsOf(day.from, day.runs, day.failed) : [];
    return { runs, total: runs.length };
  }),
  serving("/filters", (id, q): TimelineChoices => {
    const entries = entriesOf(id, q.get("include_sub_projects") === "true");
    const of = <T,>(pick: (e: TimelineEntry) => T | undefined) => [...new Set(entries.flatMap((e) => pick(e) ?? []))] as T[];
    return { kinds: of((e) => e.kind), actions: of((e) => e.action), people: of((e) => e.actor || undefined) };
  }),
];
