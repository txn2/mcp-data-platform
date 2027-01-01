import { http, HttpResponse } from "msw";

import type { DateInput, ProjectDate } from "@/api/portal/hooks/projectDates";
import { dates } from "../data/planStore";
import { roleOf, store } from "../data/projectStore";
import { epicView, findEpic } from "../data/workStore";
import { noProject, problem } from "./projectLists";
import { mockUndo } from "./shared";

// The dates of a project (#3592).

const P = "/api/v1/portal/projects/:id";
const mayWrite = (id: string) => ["lead", "member"].includes(roleOf(store.get(id)!));

/** The project's own dates, and those of the projects above it. */
export function datesOf(id: string): ProjectDate[] {
  const up: string[] = [];
  for (let at: string | undefined = id; at; at = store.get(at)?.summary.parent_id) up.push(at);
  return up.flatMap((p) => dates.get(p) ?? []).sort((a, b) => a.first.localeCompare(b.first));
}

const linkOf = (project: string, link?: string): ProjectDate["link"] => {
  const [kind, id = ""] = (link ?? "").split(":");
  const epic = kind === "epic" ? findEpic(project, id) : undefined;
  return epic && { kind: "epic", id: epic.id, reference: epicView(epic).reference, title: epic.title, path: `/portal/projects/${project}/work/${epicView(epic).reference}` };
};

/** Who saves while the reader edits. */
const SAVED_BY = "sam@example.com";

let next = 100;
const fill = (project: string, { link, base_version: _version, ...input }: DateInput) => ({ ...input, last: input.last || undefined, note: input.note || undefined, link: linkOf(project, link) });
const own = (id: string) => dates.get(id) ?? [];

export const projectPlanHandlers = [
  http.get(`${P}/dates`, ({ params }) => {
    const id = String(params.id);
    return store.has(id) ? HttpResponse.json({ dates: datesOf(id), can_write: mayWrite(id) }) : noProject();
  }),
  http.post(`${P}/dates`, async ({ params, request }) => {
    const id = String(params.id);
    if (!store.has(id)) return noProject();
    const input = (await request.json()) as DateInput;
    if (input.last && input.last < input.first) return problem(400, `The last day, ${input.last}, is before the first, ${input.first}.`);
    const made: ProjectDate = { id: `dat_${++next}`, project: id, project_name: store.get(id)!.summary.name, version: 1, ...fill(id, input) };
    dates.set(id, [...own(id), made]);
    return HttpResponse.json({ ...made, undo: mockUndo(() => dates.set(id, own(id).filter((d) => d.id !== made.id))) }, { status: 201 });
  }),
  http.patch(`${P}/dates/:date`, async ({ params, request }) => {
    const id = String(params.id);
    const was = own(id).find((d) => d.id === params.date);
    if (!was) return problem(404, "This date was deleted.");
    const input = (await request.json()) as DateInput;
    if (input.base_version && input.base_version !== was.version) return HttpResponse.json({ type: "urn:mcp-data-platform:problem:changed-since", title: "Conflict", status: 409, detail: `this was changed by ${SAVED_BY} since you opened it`, changed_by: SAVED_BY, version: String(input.base_version), latest_version: String(was.version) }, { status: 409 });
    const now = { ...was, ...fill(id, input), version: was.version + 1 };
    dates.set(id, own(id).map((d) => (d.id === was.id ? now : d)));
    return HttpResponse.json({ ...now, undo: mockUndo(() => dates.set(id, own(id).map((d) => (d.id === was.id ? was : d)))) });
  }),
  http.delete(`${P}/dates/:date`, ({ params }) => {
    const id = String(params.id);
    const was = own(id);
    dates.set(id, was.filter((d) => d.id !== params.date));
    return HttpResponse.json({ undo: mockUndo(() => dates.set(id, was)) });
  }),
];
