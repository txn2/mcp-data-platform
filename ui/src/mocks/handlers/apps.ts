import { formsToApprove, type Bundle } from "@/api/applications/bundle";
import { http, HttpResponse } from "msw";

import type { AppNote, AppRow } from "@/api/applications/list";
import type { Release } from "@/api/applications/types";
import { addMockApp, ago, changesBetween, detailOf, dropMockApp, findApp, ME, mockApp, mockApps, newestPins, newMigrations, pinsAt, unreleased, waitingIn, type MockApp } from "../data/apps";
import { mockDirectoryUsers } from "../data/users";
import { mockList, type MockList } from "../serverList";
import { problem, stale } from "./answers";
import { answerWork, newestJob, refusedWork } from "./appJobs";

// The list of applications, one application, and what it is changed with
// (internal/application/apppages, apphttp).

export const BASE = "/api/v1/portal/applications";
export const signedInAsAdmin = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
export const mayEdit = (app: MockApp) => signedInAsAdmin() || app.application.owner_email === ME;

const NOT_THERE = "There is no application with this name.";
type Handle = (app: MockApp, request: Request, params: Record<string, string>) => Response | Promise<Response>;

/** The owner releases into the first environment of two or more and rolls it back (#3753). */
export function mayMove(app: MockApp, environment: string): boolean {
  const list = app.application.environments;
  return signedInAsAdmin() || (mayEdit(app) && list.length > 1 && list[0]!.name === environment);
}

const LATER = "Only an administrator can do this. The owner of an application can release into its first environment and roll it back when it has two or more.";

/** Finds the application of the address, and refuses who may not do it. "first": its owner too, in the environment of the address or the first one. */
export const forApp = (who: "all" | "owner" | "first" | "admin", handle: Handle) => async ({ params, request }: { params: Record<string, unknown>; request: Request }) => {
  const app = findApp(params.app);
  if (!app) return problem(404, NOT_THERE);
  if (who === "admin" && !signedInAsAdmin()) return problem(403, "Only an administrator can do this.");
  if (who === "first" && !mayMove(app, String(params.env ?? app.application.environments[0]!.name))) return problem(403, LATER);
  if (who === "owner" && !mayEdit(app)) return problem(403, "Only the owner and administrators can do this.");
  return handle(app, request, params as Record<string, string>);
};

const RANK: AppNote["kind"][] = ["nothing", "released", "reading", "unknown", "unreleased", "migrations", "blocked", "problems", "failed_migration"];

function notesOf(app: MockApp): AppNote[] {
  if (app.counts === "failed") return [{ kind: "unknown" }];
  if (app.counts === "reading") return [{ kind: "reading" }];
  const [stops, others] = [app.findings.filter((f) => f.blocks).length, app.findings.filter((f) => !f.blocks).length];
  const waiting = app.application.environments.map((e) => ({ kind: "migrations" as const, count: waitingIn(app, e.name).length, environment: e.name }));
  const changed = app.application.current_release ? unreleased(app).length : 0;
  const notes: AppNote[] = [
    ...Object.entries(app.failed ?? {}).map(([environment, { version }]) => ({ kind: "failed_migration" as const, version, environment })),
    ...(others ? [{ kind: "problems" as const, count: others }] : []),
    ...(stops ? [{ kind: "blocked" as const, count: stops }] : []),
    ...waiting.filter((w) => w.count > 0),
    ...(changed ? [{ kind: "unreleased" as const, count: changed }] : []),
  ];
  if (notes.length) return notes;
  return [{ kind: app.application.current_release ? "released" : "nothing" }];
}

const rowOf = (app: MockApp): AppRow => {
  const { id, name, description, owner_email, current_release, environments, updated_at } = app.application;
  return {
    id, name, description, owner_email, current_release, environments, updated_at, part_count: app.parts.length, counts_state: app.counts,
    counts_read_at: app.counts === "read" ? (app.counted ?? ago(1)) : undefined, notes: notesOf(app), projects: app.projects, attributes: app.attributes,
  };
};

const nameOf = (email: string) => {
  const u = mockDirectoryUsers.find((d) => d.email === email);
  return u ? `${u.first_name} ${u.last_name}` : email;
};
const SERIOUS = ["problems", "blocked", "failed_migration", "migrations", "unreleased", "unknown"];
const attributeNames = () => [...new Set(mockApps().flatMap((a) => a.attributes.map((x) => x.filter)))];

const LIST = (): MockList<AppRow> => ({
  named: (r) => r.name,
  text: (r) => [r.description],
  owners: (r) => [{ address: r.owner_email, name: nameOf(r.owner_email) }],
  filters: {
    project: (r) => (r.projects?.length ? r.projects.map((p) => p.id) : ["none"]),
    owner: (r) => [r.owner_email],
    status: (r) => (r.notes ?? []).map((n) => n.kind),
    attention: (r) => [(r.notes ?? []).some((n) => SERIOUS.includes(n.kind)) ? "yes" : "no"],
    schema: (r) => [findApp(r.id)?.application.schema ? "yes" : "no"],
    ...Object.fromEntries(attributeNames().map((f) => [f, (r: AppRow) => r.attributes?.find((a) => a.filter === f)?.values ?? []])),
  },
  times: { updated: (r) => r.updated_at },
  sorts: {
    name: (a, b) => a.name.localeCompare(b.name),
    status: (a, b) => RANK.indexOf(a.notes![0]!.kind) - RANK.indexOf(b.notes![0]!.kind),
    owner: (a, b) => nameOf(a.owner_email).localeCompare(nameOf(b.owner_email)),
    release: (a, b) => a.current_release - b.current_release,
    updated: (a, b) => a.updated_at.localeCompare(b.updated_at),
  },
  order: (a, b) => a.name.localeCompare(b.name),
  labels: { project: (id) => mockApps().flatMap((a) => a.projects).find((p) => p.id === id)?.name ?? "Not in a project" },
});

const NAME = /^[a-z](?!.*--)[a-z0-9-]*[a-z0-9]$|^[a-z]$/;
function nameProblem(name: string, own?: string): string {
  if (!NAME.test(name) || name.length > 63) return "Start with a letter. Use small letters, numbers and single dashes.";
  if (name !== own && findApp(name)) return "An application with this name exists. Choose another name.";
  return name === "store-web" ? "A site has this name. Choose another name." : "";
}

const DATABASES = () => ({
  connections: [
    { connection: "acme-shop", description: "The databases of the shop", schemas: [...["shop", "stock", "wh", "loyalty"].map((name) => ({ name, held_by: mockApps().find((a) => a.application.schema === name)?.application.name })), { name: "legacy_orders" }] },
    { connection: "acme-finance", description: "Only for the finance team", schemas: [{ name: "invoices" }] },
    { connection: "acme-archive", problem: "The database did not answer.", schemas: [] },
  ],
});

let version = 1;
export const newVersion = () => `app-${++version}`;
export const answerApp = (app: MockApp) => {
  Object.assign(app.application, { version: newVersion(), updated_at: new Date().toISOString() });
  return HttpResponse.json(app.application);
};

interface Sent {
  bundle: Bundle & { scripts: NonNullable<Bundle["scripts"]> };
  map: Record<string, string>;
}

function imported({ bundle }: Sent) {
  const { name, description = "" } = bundle.application;
  const there = findApp(name);
  const app = there ?? mockApp({ application: { id: `app-${name}`, name, description, owner_email: ME, environments: [{ name: "prod", release: 0, who_may_release: "people", released_only: true, schema: "", version: "v-prod-1" }] } });
  if (!there) addMockApp(app);
  const number = app.application.current_release + 1;
  app.releases.unshift({ number, action: "import", created_by: ME, created_at: new Date().toISOString(), changes: { parts: [], applied: (bundle.schema?.migrations ?? []).map((_, i) => i + 1) } } as Release);
  app.application.current_release = number;
  app.application.environments[0]!.release = number;
  return {
    status: 200,
    body: { application: name, created: !there, scripts: Object.fromEntries(bundle.scripts.map((s, i) => [s.name, there && i ? "new_version" : "created"])), assets: {}, schedules_off: 2, left_out: (bundle.sites ?? []).map((s) => ({ kind: "site", name: s })), forms_waiting: formsToApprove(bundle).map((f) => ({ script: f, script_id: "au-hours", endpoint: f, auth_mode: "public", version: there ? 2 : 1 })), release: app.releases[0] },
  };
}

const REFUSED_MIGRATION = { migration: 4, statement: 1, statements: 1, sql: "CREATE TABLE colors (id bigint PRIMARY KEY)", sqlstate: "42P07", condition: "duplicate_table", message: 'relation "colors" already exists' };

function importWork(request: Request, sent: Sent) {
  const { bundle, map } = sent;
  const needed = Object.values(bundle.names ?? {}).flatMap((names) => names ?? []);
  const missing = needed.find((n) => !map[n]);
  const migrations = bundle.schema?.migrations?.length ?? 0;
  const refuses = Object.values(map).includes("acme-crm-gateway") && migrations > 0;
  const breaks = bundle.application.name.includes("broken");
  return answerWork(request, {
    kind: "import",
    application: bundle.application.name,
    steps: [{ step: "checking" }, { step: "creating" }, { step: "parts", of: bundle.scripts.length }, ...(migrations ? [{ step: "migrations" as const, of: migrations }] : []), { step: "releasing" }],
    stopsAt: missing || refuses ? "checking" : breaks ? "migrations" : undefined,
    finish: () => {
      if (missing) return refusedWork(422, `${missing} has no match in this portal.`);
      if (refuses) return refusedWork(422, "The connection “acme-crm-gateway” is not a database that applications can use.");
      if (breaks) return refusedWork(422, "migration 4: postgres: statement failed with SQLSTATE 42P07 (duplicate_table)", { failure: REFUSED_MIGRATION, stays_applied: [], imported: { application: bundle.application.name, scripts: { "orders-api": "created" }, schedules_off: 1, left_out: [] } });
      return imported(sent);
    },
  });
}

export const appHandlers = [
  http.get("/api/v1/portal/application-list", ({ request }) => {
    const rows = mockApps().map(rowOf);
    const reading = mockApps().filter((a) => a.counts === "reading");
    // The slow one is counted by the time the list is asked for again.
    reading.forEach((a) => Object.assign(a, { counts: "read", counted: ago(0) }));
    return mockList(request, rows, LIST(), { reading: reading.length });
  }),
  // For the pages that still read every application by name.
  http.get(BASE, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const [offset, limit] = [Number(q.get("offset") ?? 0), Number(q.get("limit") ?? 100)];
    const all = mockApps().map(({ application, parts }) => ({ ...application, part_count: parts.length, counts_state: "read", counts: { known: true, problems: 0, blocking: 0, unreleased: 0, migrations: [] } }));
    return HttpResponse.json({ applications: all.slice(offset, offset + limit), total: all.length });
  }),
  http.get("/api/v1/portal/application-name-available", ({ request }) => {
    const reason = nameProblem(new URL(request.url).searchParams.get("name") ?? "");
    return HttpResponse.json({ available: !reason, ...(reason ? { reason } : {}) });
  }),
  http.get("/api/v1/portal/application-databases", () => HttpResponse.json(DATABASES())),

  http.post(`${BASE}/import`, async ({ request }) => {
    if (!signedInAsAdmin()) return problem(403, "Only an administrator can do this.");
    return importWork(request, (await request.json()) as Sent);
  }),
  http.post(BASE, async ({ request }) => {
    const { name, description, environments, connection = "", schema = "" } = (await request.json()) as { name: string; description: string; environments: string[]; connection?: string; schema?: string };
    const reason = nameProblem(name);
    if (reason) return problem(409, reason);
    const app = mockApp({
      application: {
        id: `app-${name}`, name, description, owner_email: ME, connection, schema, updated_at: new Date().toISOString(), created_at: new Date().toISOString(),
        environments: environments.map((e, i) => ({ name: e, release: 0, who_may_release: "anyone", released_only: false, version: `v-${e}-1`, schema: schema && (i === environments.length - 1 ? schema : `${schema}_${e}`) })),
      },
    });
    addMockApp(app);
    return HttpResponse.json(app.application);
  }),

  http.get(`${BASE}/:app`, forApp("all", (app) => HttpResponse.json(detailOf(app)))),
  http.patch(`${BASE}/:app`, forApp("owner", async (app, request) => {
    const refused = stale(request, app.application.version!, "david.park@example.com");
    if (refused) return refused;
    const { rename_to, ...sent } = (await request.json()) as { description?: string; owner_email?: string; contract_version?: number; rename_to?: string };
    if (rename_to) {
      const reason = nameProblem(rename_to);
      if (reason) return problem(409, reason);
      app.application.name = rename_to;
    }
    if (sent.contract_version !== undefined) app.sites = app.sites.map((s) => ({ ...s, contract: ">=2 <4", compatible: sent.contract_version! <= 3 }));
    Object.assign(app.application, sent);
    return answerApp(app);
  })),
  http.delete(`${BASE}/:app`, forApp("owner", (app) => {
    dropMockApp(app);
    return HttpResponse.json({ status: "deleted" });
  })),
  http.get(`${BASE}/:app/rename`, forApp("owner", (app, request) => {
    const to = new URL(request.url).searchParams.get("to") ?? "";
    const from = app.application.name;
    const reason = nameProblem(to, from) || (to === from ? "This is the current name." : "");
    const address = (name: string) => `https://${name}.pages.example.com`;
    return HttpResponse.json({
      application: from, to, problem: reason || undefined, address_now: app.application.current_release ? address(from) : "", address_after: app.application.current_release ? address(to) : "", waits_on_person: false,
      changes: app.application.current_release ? [
        `The old address will stop working immediately. Anyone can then create an application or site named ${from} and take that address, so update links people have saved.`,
        ...(from === "stock-count" ? [`prod signs people in through its own provider. Add ${address(to)}/_auth/app/callback to that provider's redirect addresses.`] : []),
        "People signed in on the old address sign in again on the new one.",
      ] : [],
      unchanged: ["Files that were exported before keep the old name.", "Descriptions and knowledge pages that mention the old name are not changed."],
    });
  })),
  http.get(`${BASE}/:app/job`, forApp("all", (app) => HttpResponse.json({ job: newestJob(app.application.name) }))),
  http.get(`${BASE}/:app/export`, forApp("admin", (app, request) => {
    const release = Number(new URL(request.url).searchParams.get("release") ?? app.application.current_release);
    const body = { format: "mcp-data-platform.application", format_version: 2, release, exported_at: new Date().toISOString(), application: { name: app.application.name, description: app.application.description }, scripts: [], names: { connections: [], secrets: [], sources: [], bot_checks: [] } };
    return HttpResponse.json(body, { headers: { "Content-Disposition": `attachment; filename="${app.application.name}-release-${release}.json"` } });
  })),
  http.get(`${BASE}/:app/next-release`, forApp("all", (app) => {
    const parts = changesBetween(app, pinsAt(app, app.application.current_release), { ...pinsAt(app, app.application.current_release), ...newestPins(app) });
    const migrations = newMigrations(app).map(({ version: v, name }) => (mayEdit(app) ? { version: v, name } : { version: v }));
    const first = app.application.environments[0]!.name;
    const coupled = app.sites.filter((s) => s.part_id.endsWith(`/${first}`) && s.serves !== s.step);
    const change = (s: (typeof coupled)[number]) => ({ kind: "site", id: s.part_id, from: s.serves, to: s.step });
    const moving = coupled.filter((s) => s.release_mode === "coupled").map(change);
    return HttpResponse.json({
      number: Math.max(app.application.current_release, ...app.releases.map((r) => r.number)) + 1, environment: first, since: app.application.current_release,
      migrations, parts: [...parts, ...moving], sites_to_choose: coupled.filter((s) => s.release_mode === "linked").map(change), total: migrations.length + parts.length + moving.length,
    });
  })),
];
