import { http, HttpResponse } from "msw";

import type { Candidate } from "@/api/applications/parts";
import type { Part, PartKind, SiteMode } from "@/api/applications/types";
import { mockDiagram } from "../data/appDiagram";
import { ago, ME, pinsAt, type MockApp } from "../data/apps";
import { mockList, type MockList } from "../serverList";
import { bulkAnswer, problem } from "./answers";
import { answerApp, BASE, forApp, signedInAsAdmin } from "./apps";

// What an application is made of: its parts, what can become one, and the
// drawing of how they are linked.

const CANDIDATES: Candidate[] = [
  ...["Welcome new suppliers", "Send price changes", "Count returned items", "Check supplier contacts", "Plan deliveries", "Answer questions about orders"].map((name, i) => ({ kind: "script" as const, id: `free-${i}`, name, owner_email: ME, updated_at: ago(500 * (i + 1)) })),
  { kind: "script", id: "taken-1", name: "Shift reminders", owner_email: ME, updated_at: ago(90), application: "shift-planner" },
  { kind: "source", id: "delivery-status", name: "delivery-status", updated_at: ago(9000) },
  { kind: "site", id: "supplier-pages/dev", name: "supplier-pages/dev", owner_email: ME, updated_at: ago(4000) },
  { kind: "site", id: "supplier-pages/staging", name: "supplier-pages/staging", owner_email: ME, updated_at: ago(4000), missing_environment: "staging" },
  ...Array.from({ length: 80 }, (_, i) => ({ kind: "script" as const, id: `report-${i + 1}`, name: `Store report ${i + 1}`, owner_email: ME, updated_at: ago(20_000 + i) })),
];

const LIST: MockList<Candidate> = {
  text: (c) => [c.name, c.owner_email],
  filters: { kind: (c) => [c.kind], free: (c) => [c.application || c.missing_environment ? "no" : "yes"] },
  sorts: { name: (a, b) => a.name.localeCompare(b.name), updated: (a, b) => (a.updated_at ?? "").localeCompare(b.updated_at ?? "") },
  order: (a, b) => a.name.localeCompare(b.name),
  id: (c) => `${c.kind}:${c.id}`,
};

const keyOf = (p: { kind: string; id: string }) => `${p.kind}:${p.id}`;

/** Parts that were taken out in this visit, so that putting one back brings the same one. */
const takenOut = new Map<string, Part>();

function add(app: MockApp, kind: PartKind, id: string, release_mode: SiteMode = "linked"): string | undefined {
  const known = CANDIDATES.find((c) => c.kind === kind && c.id === id);
  if (kind === "asset") return "an asset can no longer be added to an application; pages belong in a site";
  if (known?.application) return `it is a part of the application ${known.application}`;
  if (app.parts.some((p) => p.kind === kind && p.id === id)) return "it is a part already";
  const back = takenOut.get(keyOf({ kind, id }));
  app.parts.push(back ?? { kind, id, name: known?.name ?? id.split("/").pop(), state: "ok", latest_version: kind === "script" ? 3 : null, owner_email: known?.owner_email, updated_at: known?.updated_at, added_by: ME, added_at: ago(0) });
  if (kind === "site") app.sites.push({ part_id: id, release_mode, serves: 1, step: 1, compatible: true });
  if (kind === "schema") {
    const [connection = "", schema = ""] = id.split("/");
    const all = app.application.environments;
    Object.assign(app.application, { connection, schema });
    all.forEach((e, i) => { e.schema = i === all.length - 1 ? schema : `${schema}_${e.name}`; });
  }
  return undefined;
}

function remove(app: MockApp, kind: string, id: string): string | undefined {
  const at = app.parts.findIndex((p) => p.kind === kind && p.id === id);
  if (at < 0) return "it is not a part of the application";
  if (!signedInAsAdmin() && pinsAt(app, app.application.current_release)[`${kind}:${id}`]) return "only an administrator can take out a part that is in a release";
  const [part] = app.parts.splice(at, 1);
  takenOut.set(keyOf(part!), part!);
  app.sites = app.sites.filter((s) => s.part_id !== id);
  if (kind === "schema") Object.assign(app.application, { connection: "", schema: "" });
  return undefined;
}

const split = (id: string): [PartKind, string] => [id.slice(0, id.indexOf(":")) as PartKind, id.slice(id.indexOf(":") + 1)];

export const appPartHandlers = [
  http.get(`${BASE}/:app/candidates/list`, forApp("owner", (app, request) => {
    const free = CANDIDATES.filter((c) => !app.parts.some((p) => p.kind === c.kind && p.id === c.id));
    return mockList(request, signedInAsAdmin() ? free : free.filter((c) => c.kind !== "source"), LIST);
  })),
  http.post(`${BASE}/:app/parts/bulk`, forApp("owner", async (app, request) => {
    const sent = (await request.json()) as { action: string; ids: string[]; args?: { release_mode?: SiteMode } };
    return bulkAnswer(sent, (id) => (sent.action === "add" ? add(app, ...split(id), sent.args?.release_mode) : remove(app, ...split(id))));
  })),
  http.post(`${BASE}/:app/parts`, forApp("owner", async (app, request) => {
    const { kind, id } = (await request.json()) as { kind: PartKind; id: string };
    const refused = add(app, kind, id);
    return refused ? problem(409, refused) : answerApp(app);
  })),
  http.patch(`${BASE}/:app/parts/site/:id`, forApp("owner", async (app, request, { id }) => {
    const site = app.sites.find((s) => s.part_id === decodeURIComponent(id!));
    if (!site) return problem(404, "It is not a part of the application.");
    Object.assign(site, await request.json());
    return answerApp(app);
  })),
  http.delete(`${BASE}/:app/parts/:kind/:id`, forApp("owner", (app, _request, { kind, id }) => {
    const refused = remove(app, kind!, decodeURIComponent(id!));
    return refused ? problem(403, refused) : answerApp(app);
  })),
  http.get(`${BASE}/:app/diagram`, forApp("all", (app, request) => {
    const q = new URL(request.url).searchParams;
    return HttpResponse.json(mockDiagram(app, q.get("version") ?? "current", q.get("compare")));
  })),
];
