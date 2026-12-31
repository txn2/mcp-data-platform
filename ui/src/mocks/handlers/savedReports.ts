import { http, HttpResponse } from "msw";

import type { SavedInput, SavedReport } from "@/api/portal/hooks/savedReports";
import { DANA, ME, store } from "../data/projectStore";
import { nameOfPerson } from "../data/logStore";
import { MOCKUPS } from "../isMockups";
import { problem } from "./answers";
import { mockUndo } from "./shared";

// Reports kept under a name (#3739).

const AT = "/api/v1/portal/reports";
const by = (email: string) => ({ email, name: nameOfPerson(email) });

const SEED: SavedReport[] = [
  { id: "rep_open", name: "Open work by department", look: { log: "work_items", rows: "attribute:planning.department", columns: "state", states: "open", dates: "all" }, owner: by(ME), shared: "everyone", can_change: true, can_delete: true },
  { id: "rep_hours", name: "Hours by person, this month", look: { log: "time", rows: "person", columns: "field:activity", dates: "month" }, owner: by(ME), shared: "", can_change: true, can_delete: true },
  { id: "rep_web", name: "Website: hours by epic", look: { log: "time", rows: "epic", dates: "all", project: "prj_web" }, owner: by(DANA), shared: "project", shared_with: { id: "prj_web", name: "Northwind website" }, can_change: false, can_delete: false },
];
/** What is saved. A test puts its own here. */
export const kept: SavedReport[] = MOCKUPS ? structuredClone(SEED) : [];
let next = 0;

function filled(input: Partial<SavedInput>): Partial<SavedReport> {
  const { project, ...rest } = input;
  if (rest.shared === undefined) return rest;
  return { ...rest, shared_with: rest.shared === "project" && project ? { id: project, name: store.get(project)?.summary.name ?? "" } : undefined };
}

const mine = (r: SavedReport) => r.owner.email === ME;
const taken = (name: string | undefined, but?: string) => kept.some((r) => mine(r) && r.id !== but && r.name.toLowerCase() === name?.trim().toLowerCase());
const TAKEN = "You already have a report by that name";

export const savedReportHandlers = [
  http.get(AT, () => HttpResponse.json({ reports: kept })),
  http.post(AT, async ({ request }) => {
    const input = (await request.json()) as SavedInput;
    if (taken(input.name)) return problem(409, TAKEN);
    const made = { id: `rep_${++next}`, owner: by(ME), can_change: true, can_delete: true, ...filled(input) } as SavedReport;
    kept.push(made);
    return HttpResponse.json(made, { status: 201 });
  }),
  http.patch(`${AT}/:id`, async ({ params, request }) => {
    const r = kept.find((x) => x.id === params.id);
    const change = (await request.json()) as Partial<SavedInput>;
    if (!r) return problem(404, "no such report");
    if (!r.can_change) return problem(403, "only who saved a report changes it; save a copy of your own");
    if (taken(change.name, r.id)) return problem(409, TAKEN);
    return HttpResponse.json(Object.assign(r, filled(change)));
  }),
  http.delete(`${AT}/:id`, ({ params }) => {
    const at = kept.findIndex((x) => x.id === params.id);
    if (at < 0) return problem(404, "no such report");
    if (!kept[at]!.can_delete) return problem(403, "only who saved a report deletes it");
    const [gone] = kept.splice(at, 1);
    return HttpResponse.json({ undo: mockUndo(() => kept.splice(at, 0, gone!)) });
  }),
];
