import { http, HttpResponse } from "msw";

import type { Environment, Release } from "@/api/applications/types";
import { ago, changesBetween, ME, newMigrations, pinsAt, unreleased, type MockApp } from "../data/apps";
import { asked } from "../data/appsOwner";
import { mockList, type MockList } from "../serverList";
import { problem, stale } from "./answers";
import { answerWork, refusedWork, type Outcome } from "./appJobs";
import { answerApp, BASE, forApp, mayEdit, signedInAsAdmin } from "./apps";

// What puts versions into use and takes them back: releases, environments and
// getting an application ready for a second one.

const now = () => new Date().toISOString();
const envOf = (app: MockApp, name: string) => app.application.environments.find((e) => e.name === name);
const migrationsOf = (app: MockApp, release: number) => app.releases.find((r) => r.number === release)?.migration_version ?? 0;
const newestRelease = (app: MockApp) => Math.max(0, ...app.releases.map((r) => r.number));

const SHELVES = { migration: 9, statement: 1, statements: 2, sql: "ALTER TABLE stock ADD COLUMN shelf text", sqlstate: "42701", condition: "duplicate_column", message: 'column "shelf" of relation "stock" already exists' };

function release(app: MockApp, sent: { note?: string; contract?: number; force?: boolean }): Outcome {
  const { application: a } = app;
  const first = a.environments[0]!;
  const wrong = app.sites.filter((s) => !s.compatible && s.part_id.endsWith(`/${first.name}`));
  if (wrong.length && !sent.force) return refusedWork(422, `nothing was released: contract ${a.contract_version} breaks a site part`, {
    type: "urn:mcp-data-platform:problem:site-contract", can_force: true,
    sites: wrong.map((s) => ({ part_id: s.part_id, release: s.serves, works_with: s.contract, contract: a.contract_version })),
  });
  const migrations = newMigrations(app).map((m) => m.version);
  const number = newestRelease(app) + 1;
  const made: Release = {
    number, action: "release", note: sent.note, created_by: ME, created_at: now(), migration_version: Math.max(app.applied[first.name] ?? 0, ...migrations),
    changes: { parts: unreleased(app).map(({ kind, id, from, to }) => ({ kind, part_id: id, from, to })), applied: migrations, forced: wrong.map((s) => `site part ${s.part_id} works with contract 3`) },
  };
  app.releases.unshift(made);
  app.applied[first.name] = made.migration_version ?? 0;
  first.release = number;
  a.current_release = number;
  app.sites = app.sites.map((s) => (s.release_mode === "coupled" && s.part_id.endsWith(`/${first.name}`) ? { ...s, serves: s.step } : s));
  return { status: 200, body: made };
}

/** Migrations applied there that none of the releases taken back brought. */
const othersIn = (app: MockApp, target: Environment) =>
  app.migrations.filter((m) => m.version > migrationsOf(app, target.release) && m.version <= (app.applied[target.name] ?? 0)).map(({ version, name }) => ({ version, name }));

function moveOf(app: MockApp, target: Environment, to: number, action: "promote" | "rollback", from?: string) {
  const last = app.application.environments[app.application.environments.length - 1];
  const shared = app.shares?.[target.name];
  const [running, wanted] = [action === "promote" ? (app.applied[target.name] ?? 0) : migrationsOf(app, target.release), action === "promote" ? (app.applied[from!] ?? 0) : migrationsOf(app, to)];
  const between = app.migrations.filter((m) => m.version > Math.min(running, wanted) && m.version <= Math.max(running, wanted));
  const parts = changesBetween(app, pinsAt(app, target.release), pinsAt(app, to));
  const sites = app.sites.filter((s) => s.release_mode === "coupled" && s.part_id.endsWith(`/${target.name}`)).map((s) => ({ kind: "site", id: s.part_id, from: s.serves, to: s.serves - 1 }));
  const down = action === "rollback" && !shared && app.application.schema !== "";
  return {
    action, environment: target.name, from, release: to, running: target.release, parts, sites: action === "rollback" ? sites : [],
    migrations: { schema: target.schema, apply: action === "promote" && app.application.schema ? between : [], revert: down ? [...between, ...othersIn(app, target)].reverse() : [], others: down ? othersIn(app, target) : [], missing: action === "rollback" ? app.missing : undefined, shared_with: action === "rollback" ? shared : undefined, kept: shared && action === "rollback" ? "another environment uses the same tables" : undefined },
    same: parts.length === 0 && between.length === 0, recorded_as: action === "rollback" && target === last ? newestRelease(app) + 1 : undefined,
  };
}

/** Another release came to the environment than the one the person was asked about. */
function newerIn(app: MockApp, from: Environment, asked: number, at?: Outcome["at"]): Outcome | undefined {
  if (!asked || asked === from.release) return undefined;
  const made = app.releases.find((r) => r.number === from.release);
  return { ...refusedWork(409, "newer", { type: "urn:mcp-data-platform:problem:newer-version", version: asked, latest_version: from.release, changed_by: made?.created_by, changed_at: made?.created_at }), at };
}

function promote(app: MockApp, from: Environment, target: Environment, asked: number, wanted: number, release = from.release): Outcome {
  if (app.application.name === "stock-count") {
    app.failed = { ...app.failed, [target.name]: { version: 9, name: "add shelves", by: ME, at: now() } };
    return refusedWork(422, "migration 9: postgres: statement failed with SQLSTATE 42701 (duplicate_column)", { failure: SHELVES, stays_applied: [] });
  }
  const replaced = target.release;
  app.applied[target.name] = Math.max(app.applied[target.name] ?? 0, wanted);
  const newer = newerIn(app, from, asked, { step: "migrations", done: 1, of: 1 });
  if (newer) return newer;
  target.release = release;
  const left = siteLeft(app, 22, `promoting release ${from.release} again does (in the portal: the menu of ${target.name})`);
  if (left) return left;
  return { status: 200, body: { from: from.name, to: target.name, release, replaced, applied: [] } };
}

/** The move is made, and the site it names is not updated. */
function siteLeft(app: MockApp, release: number, how: string): Outcome | undefined {
  const site = app.leaves;
  app.leaves = undefined;
  return site ? { ...refusedWork(500, `the release was recorded, but site ${site} was not pointed at release ${release}, which ${how}: the site is being published`, { type: "urn:mcp-data-platform:problem:site-not-moved" }), at: { step: "switching" } } : undefined;
}

interface Back { to_release: number; running?: number; reverts?: number[] }

function rollback(app: MockApp, target: Environment, { to_release: to, running = 0, reverts }: Back): Outcome {
  const newer = newerIn(app, target, running, { step: "checking" });
  if (newer) return newer;
  const wanted = moveOf(app, target, to, "rollback").migrations.revert.map((m) => m.version);
  const unseen = reverts ? wanted.filter((v) => !reverts.includes(v)) : [];
  if (unseen.length) return { ...refusedWork(422, `migration ${unseen.join(", ")} would be taken back too, and was not shown; nothing was rolled back`, {}), at: { step: "checking" } };
  if (!app.releases.some((r) => r.number === to)) return refusedWork(404, `There is no release ${to}.`);
  const last = app.application.environments[app.application.environments.length - 1];
  app.applied[target.name] = Math.min(app.applied[target.name] ?? 0, migrationsOf(app, to));
  if (target !== last) {
    target.release = to;
    return { status: 200, body: app.releases.find((r) => r.number === to)! };
  }
  const made: Release = { number: newestRelease(app) + 1, action: "rollback", restored: to, created_by: ME, created_at: now(), migration_version: app.applied[target.name], changes: { parts: [], applied: [] } };
  app.releases.unshift(made);
  target.release = made.number;
  const left = siteLeft(app, 21, "rolling back the site itself does (on its page in the portal, or manage_site)");
  if (left) return left;
  return { status: 200, body: made };
}

const steps = (app: MockApp, migrates: boolean) => [{ step: "checking" as const }, ...(migrates && app.application.schema ? [{ step: "migrations" as const, of: 1 }] : []), { step: "switching" as const }];

const RELEASES = (app: MockApp): MockList<Release> => ({
  text: (r) => [`release ${r.number}`, r.note, r.created_by, r.created_by.split("@")[0]!.replace(".", " ")],
  filters: {
    action: (r) => [r.action], by: (r) => [r.created_by], assistant: (r) => [r.by_agent ? "yes" : "no"],
    environment: (r) => app.application.environments.filter((e) => e.release === r.number).map((e) => e.name),
  },
  times: { released: (r) => r.created_at },
  sorts: { number: (a, b) => a.number - b.number },
  order: (a, b) => b.number - a.number,
});

const facts = (app: MockApp) => app.application.environments.map((e, i, all) => {
  const before = all[i - 1];
  const by = app.releases.find((r) => r.number === e.release);
  const hosts = [...new Set((app.endpoints[e.name] ?? []).flatMap((x) => x.urls.map((u) => new URL(u).origin)))];
  return {
    name: e.name, release: e.release, before: before?.name, behind: before ? Math.max(0, before.release - e.release) : 0, same: before ? before.release === e.release : true,
    promote: before && before.release > e.release ? before.release : undefined, addresses: hosts, shares_with: app.shares?.[e.name] ?? [], connections: mayEdit(app) ? (e.release && app.application.schema ? ["supplier-api"] : []) : null,
    moved: e.release ? { action: i ? "promote" : (by?.action ?? "release"), by: (i > 0 && app.promotedBy) || ME, by_agent: false, at: by?.created_at ?? ago(4300) } : undefined,
    failed: app.failed?.[e.name], waiting: mayEdit(app) ? app.waiting?.[e.name] : undefined, approved: mayEdit(app) ? app.approved?.[e.name] : undefined,
  };
});

function preparePlan(app: MockApp) {
  const schema = app.application.schema || "wh";
  const { scripts = 0, libraries = 0, migrations = 0 } = app.prepare ?? {};
  const code = (verb: string) => ["def handler(event):", "    limit = event.params[\"day\"]", `    rows = db.query("${verb} ${schema}.orders WHERE sent = false")`, "    return rows"].join("\n");
  const file = (kind: string, id: string, name: string, before: string, more: object = {}) => ({ kind, id, name, version: 4, names: 1, before, after: before.split(`${schema}.`).join(""), replayed: ["run-1", "run-2"], differences: [], ...more });
  const files = [
    ...(scripts ? [file("script", "wh-01", "Load orders", code("SELECT * FROM")), file("script", "wh-05", "Sync products", code("DELETE FROM"), { replayed: [] })] : []),
    ...(libraries ? [file("library", "lib-dates", "dates", `days = db.query("SELECT day FROM ${schema}.holidays")`)] : []),
    ...(migrations ? [file("migration", "1", "tables of the warehouse", `CREATE TABLE ${schema}.orders (\n  id bigint PRIMARY KEY\n);\nGRANT SELECT ON ${schema}.orders TO ${schema}_run;`, { version: 1, replayed: [] })] : []),
  ];
  return { application: app.application.name, schema, files, values: files.length ? [{ kind: "script", name: "Load orders", line: 31, text: `source = ${schema}.orders` }] : [], counts: { scripts, libraries, migrations }, ready: files.length === 0, saved: false, version: `plan-${files.length}` };
}

function edited(app: MockApp, env: Environment, sent: Partial<Environment> & { own_schema?: boolean }) {
  const { own_schema, ...rules } = sent;
  if (own_schema) {
    env.schema = `${app.application.schema}_${env.name}`;
    app.shares = {};
  }
  Object.assign(env, rules, { version: `v-${env.name}-${Date.now()}`, updated_by: ME, updated_at: now() });
  return answerApp(app);
}

const ENV = `${BASE}/:app/environments/:env`;

export const appMoveHandlers = [
  http.get(`${BASE}/:app/releases/list`, forApp("all", (app, request) => {
    const items = app.releases.map((r) => ({ ...r, environments: app.application.environments.filter((e) => e.release === r.number).map((e) => e.name) }));
    return mockList(request, items, RELEASES(app));
  })),
  http.post(`${BASE}/:app/release`, forApp("first", async (app, request) => {
    const sent = (await request.json()) as { note?: string; contract?: number; force?: boolean };
    if (app.findings.some((f) => f.blocks)) return problem(422, app.findings.find((f) => f.blocks)!.message);
    return answerWork(request, { kind: "release", application: app.application.name, environment: app.application.environments[0]!.name, steps: steps(app, newMigrations(app).length > 0), finish: () => release(app, sent) });
  })),
  http.get(`${BASE}/:app/rollback-preview`, forApp("admin", (app, request) => {
    const target = app.application.environments[app.application.environments.length - 1]!;
    return HttpResponse.json(moveOf(app, target, Number(new URL(request.url).searchParams.get("release") ?? target.release - 1), "rollback"));
  })),
  http.post(`${BASE}/:app/rollback`, forApp("admin", async (app, request) => {
    const sent = (await request.json()) as Back;
    const target = app.application.environments[app.application.environments.length - 1]!;
    return answerWork(request, { kind: "rollback", application: app.application.name, environment: target.name, steps: steps(app, true), finish: () => rollback(app, target, sent) });
  })),

  http.get(`${BASE}/:app/environment-facts`, forApp("all", (app) => HttpResponse.json({ environments: facts(app) }))),
  http.get(`${ENV}/preview`, forApp("owner", (app, request, { env }) => {
    const q = new URL(request.url).searchParams;
    const list = app.application.environments;
    const at = list.findIndex((e) => e.name === env);
    if (at < 0) return problem(404, "There is no such environment.");
    if (q.get("action") === "promote") return HttpResponse.json(moveOf(app, list[at + 1]!, Number(q.get("release") ?? list[at]!.release), "promote", env));
    return HttpResponse.json(moveOf(app, list[at]!, Number(q.get("release") ?? list[at]!.release - 1), "rollback"));
  })),
  http.post(`${ENV}/promote`, forApp("owner", async (app, request, { env }) => {
    const { release: wantedRelease = 0, ask = false } = (await request.json()) as { release?: number; ask?: boolean };
    const list = app.application.environments;
    const at = list.findIndex((e) => e.name === env);
    const [from, target] = [list[at], list[at + 1]];
    if (!from || !target) return problem(404, "There is no environment after this one.");
    const approved = !signedInAsAdmin() && app.approved?.[target.name]?.release === (wantedRelease || from.release);
    const [early, wanted] = [approved ? undefined : newerIn(app, from, wantedRelease, { step: "checking" }), app.applied[from.name] ?? 0];
    if (!signedInAsAdmin() && !approved) {
      if (at > 0) return problem(403, "Only an administrator can do this. The owner of an application asks for the environment after the first one.");
      if (early) return HttpResponse.json(early.body, { status: early.status });
      if (!ask) return problem(409, "This promotion needs an approval. Ask an administrator for it first.");
      app.waiting = { ...app.waiting, [target.name]: asked(app, target.name) };
      return HttpResponse.json({ waiting: app.waiting[target.name] }, { status: 202 });
    }
    if (approved) delete app.approved?.[target.name];
    return answerWork(request, { kind: "promote", application: app.application.name, environment: target.name, steps: steps(app, true), stopsAt: app.application.name === "stock-count" ? "migrations" : early && "checking", finish: () => early ?? promote(app, from, target, approved ? 0 : wantedRelease, wanted, approved ? wantedRelease : from.release) });
  })),
  http.post(`${ENV}/rollback`, forApp("first", async (app, request, { env }) => {
    const target = envOf(app, env!);
    const sent = (await request.json()) as Back;
    if (!target) return problem(404, "There is no such environment.");
    return answerWork(request, { kind: "rollback", application: app.application.name, environment: env, steps: steps(app, true), finish: () => rollback(app, target, sent) });
  })),
  http.post(`${BASE}/:app/environments`, forApp("owner", async (app, request) => {
    const sent = (await request.json()) as { name: string; after: string; who_may_release: "anyone" | "people"; released_only: boolean; schema?: string };
    const list = app.application.environments;
    if (!signedInAsAdmin() && (list.length > 1 || sent.after)) return problem(403, "Only an administrator can do this. The owner of an application can add a first environment when it has one.");
    if (envOf(app, sent.name)) return problem(409, `This application has an environment called ${sent.name}.`);
    if (sent.schema === "public") return problem(422, `The schema ${sent.schema} already exists.`);
    const at = sent.after ? list.findIndex((e) => e.name === sent.after) + 1 : 0;
    const { schema } = app.application;
    list.splice(at, 0, { name: sent.name, release: 0, who_may_release: sent.who_may_release, released_only: sent.released_only, schema: schema && (sent.schema || `${schema}_${sent.name}`), version: `v-${sent.name}-1` });
    app.applied[sent.name] = app.applied[list[list.length - 1]!.name] ?? 0;
    return answerApp(app);
  })),
  http.patch(ENV, forApp("admin", async (app, request, { env }) => {
    const target = envOf(app, env!);
    if (!target) return problem(404, "There is no such environment.");
    return stale(request, target.version!, "david.park@example.com") ?? edited(app, target, (await request.json()) as Partial<Environment>);
  })),
  http.delete(ENV, forApp("admin", (app, _request, { env }) => {
    const list = app.application.environments;
    if (list[list.length - 1]!.name === env) return problem(422, "The last environment cannot be removed.");
    app.application.environments = list.filter((e) => e.name !== env);
    return answerApp(app);
  })),

  http.get(`${BASE}/:app/prepare`, forApp("owner", (app) => HttpResponse.json(preparePlan(app)))),
  http.post(`${BASE}/:app/prepare`, forApp("admin", (app, request) => {
    const plan = preparePlan(app);
    const refused = stale(request, plan.version, "david.park@example.com");
    if (refused) return refused;
    return answerWork(request, {
      kind: "prepare", application: app.application.name, steps: [{ step: "testing", of: plan.files.length }, { step: "saving" }],
      finish: () => {
        app.prepare = { scripts: 0, libraries: 0, migrations: 0 };
        app.parts = app.parts.map((p) => (plan.files.some((f) => f.id === p.id) ? { ...p, latest_version: (p.latest_version ?? 0) + 1 } : p));
        return { status: 200, body: { ...plan, saved: true, ready: true } };
      },
    });
  })),
];

