import { http, HttpResponse } from "msw";

import type { ProjectHandler } from "@/api/portal/hooks/projectHandlers";
import { nameOfPerson } from "../data/logStore";
import { ago, DANA, LEE, ME } from "../data/projectStore";
import { MOCKUPS } from "../isMockups";

// The automations that something in a project starts (#3740).

const by = (email: string) => ({ email, name: nameOfPerson(email) });
const OF: Record<string, ProjectHandler[]> = {
  prj_web: [
    { handler: "au-blocked-h1", enabled: true, events: ["state", "late"], only_when: [{ what: "State", is: "Blocked" }], sub_projects: true, automation: { id: "au-blocked", name: "Tell the team about blocked work", can_open: true }, owner: by(ME), runs: 31, last: { id: "run_1", status: "succeeded", at: ago(26) } },
    { handler: "h2", enabled: true, events: ["entry"], only_when: [{ what: "Logbook", is: "Site visits" }], automation: { id: "au-visits", name: "Add up the travel costs", can_open: false }, owner: by(LEE), runs: 8, last: { id: "run_2", status: "failed", at: ago(190), error: "Line 12: the field “cost” is empty." } },
    { handler: "h3", enabled: false, events: ["comment"], automation: { id: "au-notes", name: "Copy comments to the client portal", can_open: false }, owner: by(DANA), runs: 112, stopped: "Marcus Johnson no longer leads this project. A Lead can add it again." },
  ],
  // One whose last events started nothing.
  prj_survey: [
    { handler: "h4", enabled: true, events: ["assigned"], automation: { id: "au-notes", name: "Tell people about new work", can_open: false }, owner: by(DANA), runs: 40, last: { id: "run_4", status: "succeeded", at: ago(3) }, not_run: { count: 2, at: ago(3), reason: "a chain of automations stopped after 5 steps: each of them ran for what the one before it changed" } },
  ],
};

export const projectHandlerHandlers = [
  http.get("/api/v1/portal/projects/:id/handlers", ({ params }) => HttpResponse.json({ handlers: MOCKUPS ? (OF[String(params.id)] ?? []) : [] })),
];
