import { http, HttpResponse } from "msw";

import type { CalendarDays, CalendarItem, CalendarKind } from "@/api/portal/hooks/calendar";
import { compareOrdinal } from "@/lib/sortByName";
import { ME, roleOf, store } from "../data/projectStore";
import { epics, epicView, items, itemView } from "../data/workStore";
import { plannedRuns } from "./automations/schedules";
import { problem } from "./projectLists";

// What has a day (#3657), as internal/automation/calendar answers it: the open
// work and epics of active projects the reader is on, and the runs to come of
// their automations.

const DAYS_AT_MOST = 42;

/** The active projects asked for, or undefined for one that is not the reader's to open. */
function projectsAsked(id: string): string[] | undefined {
  const mine = [...store.values()].filter((s) => roleOf(s));
  if (id && !mine.some((s) => s.summary.id === id)) return undefined;
  return mine.filter((s) => s.summary.status === "active" && (!id || s.summary.id === id)).map((s) => s.summary.id);
}

function dated(projects: string[]): CalendarItem[] {
  const place = (x: { project: string; project_name: string }) => ({ id: x.project, name: x.project_name });
  const work = items.filter((x) => x.due && !x.archived_at && x.state !== "closed" && projects.includes(x.project)).map((x) => itemView(x));
  const open = epics.filter((e) => e.due && e.status === "open" && projects.includes(e.project)).map((e) => epicView(e));
  return [
    ...work.map((x): CalendarItem => ({ kind: x.assignee === ME ? "work" : "team", id: x.id, name: x.title, reference: x.reference, project: place(x), person: x.assignee, day: x.due! })),
    ...open.map((e): CalendarItem => ({ kind: "epic", id: e.id, name: e.title, reference: e.reference, project: place(e), person: e.owner, day: e.due! })),
  ];
}

const dayIn = (at: string, zone: string) => new Date(at).toLocaleDateString("en-CA", { timeZone: zone });

function calendarOf(asked: URLSearchParams): CalendarDays {
  const [from, to, project, zone] = [asked.get("from")!, asked.get("to")!, asked.get("project") ?? "", asked.get("tz") ?? "UTC"];
  const kinds = asked.has("kind") ? asked.getAll("kind") : ["work", "epic"];
  const answer: CalendarDays = { from, to, kinds: ["work", "team", "epic", "run"] as CalendarKind[], items: [] };
  const projects = projectsAsked(project);
  if (!projects) return { ...answer, project_gone: true };
  const runs = kinds.includes("run") ? plannedRuns(from, to, zone, project).sort((a, b) => compareOrdinal(a.at, b.at)).map((r): CalendarItem => ({ kind: "run", id: r.id, name: r.name, day: dayIn(r.at, zone), at: r.at })) : [];
  const inTime = (x: CalendarItem) => x.day <= to && (x.day >= from || (asked.get("late") === "true" && x.kind === "work"));
  return { ...answer, items: [...dated(projects).filter((x) => kinds.includes(x.kind) && inTime(x)), ...runs].sort((a, b) => compareOrdinal(a.day, b.day)) };
}

export const calendarHandlers = [
  http.get("/api/v1/portal/calendar", ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const days = (Date.parse(asked.get("to") ?? "") - Date.parse(asked.get("from") ?? "")) / 86_400_000;
    if (!(days >= 0 && days < DAYS_AT_MOST)) return problem(400, `to is a day from the first one on, at most ${DAYS_AT_MOST} days in all`);
    return HttpResponse.json(calendarOf(asked));
  }),
];
