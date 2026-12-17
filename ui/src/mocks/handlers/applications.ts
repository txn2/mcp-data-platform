import type { ApplicationSecretsPanel } from "@/api/portal/hooks/applicationSecrets";
import { http, HttpResponse } from "msw";
import type {
  Application,
  ApplicationDetail,
  ApplicationPartKind,
  ApplicationRelease,
} from "@/api/portal/hooks/applications";
import type { ApplicationPreparePlan, ApplicationVariable } from "@/api/portal/hooks/applicationEnvironments";
import { shopDiagram } from "../data/applicationDiagram";
import {
  candidateOf,
  mockApplicationBundle,
  mockApplicationDetails,
  mockApplicationVariables,
  mockPartCatalog,
  mockWarehousePrepare,
  partView,
  schemaViewOf,
} from "../data/applications";

// Applications (#2411): the portal routes the Applications pages read and
// write. Module state, so a write within one mock session is what the page
// reads back.
//   GET    /portal/applications, POST /portal/applications
//   GET    /portal/applications/:app, PATCH (rename_to too, #2875), DELETE
//   GET    /portal/applications/:app/rename?to= (#2875)
//   POST   /portal/applications/:app/parts, DELETE .../parts/:kind/:id
//   GET    /portal/applications/:app/candidates
//   POST   /portal/applications/:app/release, POST .../rollback
//   GET    /portal/applications/:app/export
//   GET    /portal/applications/:app/diagram
//   POST   /portal/applications/import
//   GET    /portal/application-databases
//   POST   /portal/applications/:app/environments, PATCH/DELETE .../environments/:env
//   POST   /portal/applications/:app/environments/:env/promote, .../rollback
//   GET    /portal/applications/:app/variables, PUT/DELETE .../variables/:name
//   GET    /portal/applications/:app/prepare, POST .../prepare (#2709)

const BASE = "/api/v1/portal/applications";

/** What each application's status reports (#2950): shop has work, warehouse's could not be read. */
function countsOf(name: string) {
  const none = { known: true, problems: 0, blocking: 0, unreleased: 0, migrations: [] as { environment: string; pending: number }[] };
  if (name === "shop") return { ...none, problems: 2, blocking: 1, unreleased: 3, migrations: [{ environment: "dev", pending: 2 }, { environment: "prod", pending: 1 }] };
  if (name === "warehouse") return { ...none, known: false };
  return none;
}

const details: Record<string, ApplicationDetail> = JSON.parse(
  JSON.stringify(mockApplicationDetails),
) as Record<string, ApplicationDetail>;

function find(ref: string): ApplicationDetail | undefined {
  return details[ref] ?? Object.values(details).find((d) => d.application.name === ref);
}

// What prepare changes in each application that still names its schema
// (#2709); one not listed names nothing.
const prepares: Record<string, ApplicationPreparePlan> = {
  "app-warehouse": JSON.parse(JSON.stringify(mockWarehousePrepare)) as ApplicationPreparePlan,
};

function prepareTotal(d: ApplicationDetail): number {
  const c = d.prepare;
  return c ? c.scripts + c.libraries + c.migrations : 0;
}

const variables: Record<string, ApplicationVariable[]> = JSON.parse(
  JSON.stringify(mockApplicationVariables),
) as Record<string, ApplicationVariable[]>;

function problem(status: number, detail: string) {
  return HttpResponse.json({ status, detail }, { status });
}

function notFound(ref: string) {
  return problem(404, `application "${ref}" not found`);
}

function now(): string {
  return new Date().toISOString();
}

function touch(d: ApplicationDetail): Application {
  d.application.updated_at = now();
  d.parts = d.application.parts.map(partView);
  return d.application;
}

function owningApp(kind: string, id: string): ApplicationDetail | undefined {
  return Object.values(details).find((d) =>
    d.application.parts.some((p) => p.kind === kind && p.id === id),
  );
}

// The application database connections the mock caller reaches.
const APPDB_CONNECTIONS = ["acme-shop", "inventory"];

function holderOf(connection: string, schema: string): ApplicationDetail | undefined {
  return Object.values(details).find(
    (d) => d.application.connection === connection && d.application.schema === schema,
  );
}

// holdSchema makes an application hold a schema (#2539): the schema part, the
// application's connection and schema, and the schema view the page reads.
function holdSchema(d: ApplicationDetail, connection: string, schema: string) {
  d.application.connection = connection;
  d.application.schema = schema;
  d.application.schema_adopted_version = 0;
  d.application.parts.push({ kind: "schema", id: `${connection}/${schema}`, added_by: "sarah.chen@example.com", added_at: now() });
  d.schema = schemaViewOf(connection, schema);
  // Every environment it has runs in the schema it took on (#2709).
  d.schema.environments = (d.application.environments ?? []).map((e) => {
    e.schema = schema;
    return { environment: e.name, schema, migration_version: 0, pending: [] };
  });
  d.prepare = { scripts: 0, libraries: 0, migrations: 0 };
  d.migrations = { applied: 0, pending: [] };
}

// addSchema refuses what the server refuses, in its words, and otherwise
// makes the application hold the schema.
function addSchema(d: ApplicationDetail, id: string) {
  const at = id.indexOf("/");
  const named = at >= 0 ? id.slice(0, at) : "";
  const schema = at >= 0 ? id.slice(at + 1) : id;
  if (schema === "") return problem(422, 'part_id names the schema: "<connection>/<schema>", or the schema alone');
  const a = d.application;
  if (a.schema !== "") {
    return problem(
      409,
      `application "${a.name}" holds schema ${a.connection}/${a.schema} already, and an application holds one schema; remove it first with remove_part`,
    );
  }
  if (named === "") {
    return problem(
      422,
      `you reach several application database connections; name one as part_id "<connection>/${schema}": ${APPDB_CONNECTIONS.join(", ")}`,
    );
  }
  if (!APPDB_CONNECTIONS.includes(named)) {
    return problem(
      422,
      `connection "${named}" is not an application database connection (kind appdb) you reach; name one of: ${APPDB_CONNECTIONS.join(", ")}, as part_id "<connection>/${schema}"`,
    );
  }
  const other = holderOf(named, schema);
  if (other) return problem(409, `schema ${named}/${schema} belongs to application "${other.application.name}"`);
  holdSchema(d, named, schema);
  return HttpResponse.json(touch(d));
}

function releaseSchema(d: ApplicationDetail) {
  d.application.parts = d.application.parts.filter((p) => p.kind !== "schema");
  d.application.connection = "";
  d.application.schema = "";
  d.application.schema_adopted_version = 0;
  delete d.schema;
  delete d.migrations;
  delete d.prepare;
  for (const e of d.application.environments ?? []) e.schema = "";
}

// blockingProblems is what refuses a release: every problem but the message
// of a finding that does not block (#2540), which is advice.
function blockingProblems(d: ApplicationDetail): string[] {
  const advice = new Set((d.findings ?? []).filter((f) => !f.blocks).map((f) => f.message));
  return d.problems.filter((p) => !advice.has(p));
}

// diagramPins reads a version or compare parameter as the server does: the
// pins it names, or null for a value that is not current, latest or a
// release's number.
function diagramPins(d: ApplicationDetail, version: string): Map<string, number> | null {
  const pins = (r: ApplicationRelease | null | undefined) =>
    new Map((r?.pins ?? []).map((p) => [`${p.kind}/${p.part_id}`, p.version]));
  if (version === "latest") {
    return new Map(d.parts.filter((p) => p.latest_version !== null).map((p) => [`${p.kind}/${p.id}`, p.latest_version!]));
  }
  if (version === "current") return d.current_release ? pins(d.current_release) : diagramPins(d, "latest");
  if (!/^[1-9]\d*$/.test(version)) return null;
  return pins(d.releases.find((r) => r.number === Number(version)));
}

function recordRelease(d: ApplicationDetail, rel: ApplicationRelease): ApplicationRelease {
  d.releases.unshift(rel);
  d.current_release = rel;
  d.application.current_release = rel.number;
  d.pending = [];
  touch(d);
  return rel;
}

export const applicationHandlers = [
  http.get("/api/v1/portal/application-databases", () => {
    const held = (connection: string, schema: string) => holderOf(connection, schema)?.application.name;
    const schemas = (connection: string, names: string[]) =>
      names.map((n) => ({ name: n, ...(held(connection, n) ? { held_by: held(connection, n) } : {}) }));
    return HttpResponse.json({
      connections: [
        { connection: "acme-shop", description: "The storefront database", schemas: schemas("acme-shop", ["public", "shop"]) },
        { connection: "inventory", schemas: schemas("inventory", ["public"]) },
      ],
    });
  }),

  http.get(BASE, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const limit = Number(q.get("limit") ?? "100");
    const offset = Number(q.get("offset") ?? "0");
    const all = Object.values(details).map(({ application: { parts, ...a } }) => ({ ...a, part_count: parts.length, counts: countsOf(a.name) }));
    return HttpResponse.json({ applications: all.slice(offset, offset + limit), total: all.length });
  }),

  http.post(BASE, async ({ request }) => {
    const body = (await request.json()) as {
      name?: string;
      description?: string;
      connection?: string;
      schema?: string;
    };
    const name = (body.name ?? "").trim();
    if (name === "") return problem(422, "an application needs a name");
    if (find(name)) return problem(409, `an application named "${name}" already exists`);
    const id = `app-${name}`;
    const application: Application = {
      id,
      name,
      description: body.description ?? "",
      owner_email: "sarah.chen@example.com",
      connection: "",
      schema: "",
      schema_adopted_version: 0,
      current_release: 0,
      created_by: "sarah.chen@example.com",
      created_at: now(),
      updated_at: now(),
      parts: [],
    };
    const d: ApplicationDetail = {
      application,
      parts: [],
      current_release: null,
      pending: [],
      problems: [],
      findings: [],
      releases: [],
    };
    if (body.connection && body.schema) holdSchema(d, body.connection, body.schema);
    details[id] = d;
    touch(d);
    return HttpResponse.json(application, { status: 201 });
  }),

  http.post(`${BASE}/import`, async ({ request }) => {
    const body = (await request.json()) as {
      bundle?: typeof mockApplicationBundle;
      map?: Record<string, string>;
    };
    const name = body.bundle?.application?.name ?? "";
    if (name === "") return problem(422, "the bundle names no application");
    const d = find(name);
    const created = !d;
    const target: ApplicationDetail = d ?? {
      application: {
        id: `app-${name}`,
        name,
        description: body.bundle?.application?.description ?? "",
        owner_email: "admin@example.com",
        connection: body.map?.[body.bundle?.names?.connections?.[0] ?? ""] ?? "",
        schema: "",
        schema_adopted_version: 0,
        current_release: 0,
        created_by: "admin@example.com",
        created_at: now(),
        updated_at: now(),
        parts: [],
      },
      parts: [],
      current_release: null,
      pending: [],
      problems: [],
      findings: [],
      releases: [],
    };
    if (created) details[target.application.id] = target;
    const rel = recordRelease(target, {
      number: (target.releases[0]?.number ?? 0) + 1,
      action: "import",
      migration_version: 0,
      changes: { parts: [], applied: [], reverted: [] },
      created_by: "admin@example.com",
      created_at: now(),
      pins: target.current_release?.pins ?? [],
    });
    return HttpResponse.json({
      application: name,
      created,
      release: rel,
      scripts: {},
      assets: {},
    });
  }),

  http.get(`${BASE}/:app`, ({ params }) => {
    const d = find(String(params.app));
    return d ? HttpResponse.json(d) : notFound(String(params.app));
  }),

  http.patch(`${BASE}/:app`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const body = (await request.json()) as { description?: string; owner_email?: string; rename_to?: string };
    if (body.rename_to) {
      const problem = renameProblem(d, body.rename_to);
      if (problem) return HttpResponse.json({ detail: problem }, { status: 409 });
      d.application.name = body.rename_to;
    }
    d.application.description = body.description ?? d.application.description;
    if (body.owner_email) d.application.owner_email = body.owner_email;
    return HttpResponse.json(touch(d));
  }),

  // What renaming an application changes (#2875), worded as the platform words it.
  http.get(`${BASE}/:app/rename`, ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const name = d.application.name;
    const to = new URL(request.url).searchParams.get("to") ?? "";
    const problem = renameProblem(d, to);
    const unchanged = [
      `A bundle exported before the rename imports as a new application named ${name}.`,
      `Descriptions, knowledge pages, prompts and code that mention ${name} aren't changed.`,
    ];
    if (problem) return HttpResponse.json({ application: name, to, problem, changes: [], unchanged, waits_on_person: false });
    return HttpResponse.json({
      application: name,
      to,
      address_now: `https://${name}.pages.example.net`,
      address_after: `https://${to}.pages.example.net`,
      changes: [
        `The old address stops working at once. Anyone can then create an application or site named ${name} and take that address, so update links people have saved.`,
        `The new address's front page serves the endpoint named ${to}, and there is none. The endpoint ${name} keeps answering at /endpoints/${name}/.`,
        "People signed in on the old address sign in again on the new one.",
      ],
      unchanged,
      waits_on_person: false,
    });
  }),

  http.delete(`${BASE}/:app`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    delete details[d.application.id];
    return HttpResponse.json({ deleted: String(params.app) });
  }),

  http.get(`${BASE}/:app/candidates`, ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const q = (new URL(request.url).searchParams.get("q") ?? "").toLowerCase();
    const candidates = Object.values(mockPartCatalog)
      .filter((v) => (v.name ?? v.id).toLowerCase().includes(q))
      .filter((v) => !d.application.parts.some((p) => p.kind === v.kind && p.id === v.id))
      .map((v) => {
        const owner = owningApp(v.kind, v.id);
        const c = candidateOf(v);
        return owner ? { ...c, application: { id: owner.application.id, name: owner.application.name } } : c;
      });
    const counts: Partial<Record<ApplicationPartKind, number>> = {};
    for (const c of candidates) counts[c.kind] = (counts[c.kind] ?? 0) + 1;
    return HttpResponse.json({ candidates, counts });
  }),

  http.post(`${BASE}/:app/parts`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const body = (await request.json()) as { kind?: ApplicationPartKind; id?: string };
    const kind = body.kind;
    const id = (body.id ?? "").trim();
    if (!kind || id === "") return problem(422, "a part needs a kind and an id");
    if (kind === "schema") return addSchema(d, id);
    const owner = owningApp(kind, id);
    if (owner) return problem(409, `${kind} ${id} already belongs to application "${owner.application.name}"`);
    d.application.parts.push({ kind, id, added_by: "sarah.chen@example.com", added_at: now() });
    if (kind === "script" || kind === "asset") d.pending.push({ kind, part_id: id, from: 0, to: 1 });
    return HttpResponse.json(touch(d));
  }),

  http.delete(`${BASE}/:app/parts/:kind/:id`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const kind = String(params.kind);
    const id = decodeURIComponent(String(params.id));
    if (kind === "schema") {
      const held = `${d.application.connection}/${d.application.schema}`;
      if (d.application.schema === "" || (id !== held && id !== d.application.schema)) {
        return problem(404, `application "${d.application.name}" holds no schema ${id}`);
      }
      releaseSchema(d);
      return HttpResponse.json(touch(d));
    }
    d.application.parts = d.application.parts.filter((p) => !(p.kind === kind && p.id === id));
    d.pending = d.pending.filter((p) => !(p.kind === kind && p.part_id === id));
    return HttpResponse.json(touch(d));
  }),

  http.post(`${BASE}/:app/release`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const blocking = blockingProblems(d);
    if (blocking.length > 0) return problem(422, blocking.join("; "));
    const body = (await request.json().catch(() => ({}))) as { note?: string };
    const pins = new Map((d.current_release?.pins ?? []).map((p) => [`${p.kind}/${p.part_id}`, p]));
    for (const c of d.pending) pins.set(`${c.kind}/${c.part_id}`, { kind: c.kind, part_id: c.part_id, version: c.to });
    const applied = d.migrations?.pending ?? [];
    const rel = recordRelease(d, {
      number: (d.releases[0]?.number ?? 0) + 1,
      action: "release",
      migration_version: applied[applied.length - 1] ?? d.migrations?.applied ?? 0,
      changes: { parts: d.pending, applied, reverted: [] },
      note: body.note || undefined,
      created_by: "admin@example.com",
      created_at: now(),
      pins: [...pins.values()],
    });
    if (d.migrations) d.migrations = { applied: rel.migration_version, pending: [] };
    if (d.schema) {
      d.schema = { ...d.schema, migration_version: rel.migration_version, released_version: rel.migration_version, pending: [] };
    }
    // A release lands in the first environment and applies its migrations to
    // that environment's schema (#2696, #2709).
    const landing = d.application.environments?.[0];
    if (landing) {
      landing.release = rel.number;
      landing.updated_at = now();
      const es = d.schema?.environments?.find((e) => e.environment === landing.name);
      if (es) Object.assign(es, { migration_version: rel.migration_version, pending: [] });
    }
    return HttpResponse.json(rel);
  }),

  http.post(`${BASE}/:app/rollback`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const body = (await request.json().catch(() => ({}))) as { to_release?: number };
    const current = d.current_release;
    if (!current) return problem(409, "the application has no release to roll back");
    const to =
      body.to_release ?? d.releases.find((r) => r.number < current.number)?.number ?? 0;
    const target = d.releases.find((r) => r.number === to);
    if (!target) return problem(404, `release ${to} not found`);
    const before = new Map(current.pins.map((p) => [`${p.kind}/${p.part_id}`, p.version]));
    const parts = target.pins
      .filter((p) => before.get(`${p.kind}/${p.part_id}`) !== p.version)
      .map((p) => ({ kind: p.kind, part_id: p.part_id, from: before.get(`${p.kind}/${p.part_id}`) ?? 0, to: p.version }));
    const rel = recordRelease(d, {
      number: (d.releases[0]?.number ?? 0) + 1,
      action: "rollback",
      migration_version: current.migration_version,
      restored: to,
      changes: { parts, applied: [], reverted: [], migrations_kept: "Migrations stay applied: a rollback does not revert the schema." },
      created_by: "admin@example.com",
      created_at: now(),
      pins: target.pins,
    });
    return HttpResponse.json(rel);
  }),

  http.get(`${BASE}/:app/diagram`, ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const q = new URL(request.url).searchParams;
    const version = q.get("version") || "current";
    const compare = q.get("compare") || "";
    for (const v of compare ? [version, compare] : [version]) {
      if (diagramPins(d, v) === null) return problem(422, `version "${v}": current, latest or a release's number`);
      if (/^\d+$/.test(v) && !d.releases.some((r) => r.number === Number(v))) return problem(404, `release ${v} not found`);
    }
    return HttpResponse.json(shopDiagram(d, version, diagramPins(d, version)!, compare, diagramPins(d, compare)));
  }),

  http.get(`${BASE}/:app/export`, ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const release = Number(new URL(request.url).searchParams.get("release")) || d.application.current_release;
    if (!release) return problem(409, "the application has no release to export");
    const bundle = {
      ...mockApplicationBundle,
      application: { name: d.application.name, description: d.application.description },
      release,
    };
    return new HttpResponse(JSON.stringify(bundle, null, 2), {
      headers: {
        "Content-Type": "application/json",
        "Content-Disposition": `attachment; filename="${d.application.name}-release-${release}.json"`,
      },
    });
  }),

  // Environments (#2696).
  http.post(`${BASE}/:app/environments/:env/promote`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const envs = d.application.environments ?? [];
    const at = envs.findIndex((e) => e.name === params.env);
    if (at < 0) return problem(422, `no environment "${String(params.env)}"`);
    const next = envs[at + 1];
    if (!next) return problem(422, `${String(params.env)} is the last environment; there is nothing to promote it to`);
    const src = envs[at]!;
    if (!src.release) return problem(422, `${src.name} runs no release yet`);
    const replaced = next.release;
    next.release = src.release;
    next.updated_at = now();
    if (at + 1 === envs.length - 1) d.application.current_release = src.release;
    // The target's schema applies what the release recorded (#2709).
    const upTo = d.releases.find((r) => r.number === src.release)?.migration_version ?? 0;
    const target = d.schema?.environments?.find((e) => e.environment === next.name);
    const applied = (target?.pending ?? []).filter((v) => v <= upTo);
    if (target) {
      target.pending = target.pending.filter((v) => v > upTo);
      target.migration_version = Math.max(target.migration_version, ...applied);
    }
    return HttpResponse.json({ from: src.name, to: next.name, release: src.release, replaced, applied });
  }),

  http.post(`${BASE}/:app/environments/:env/rollback`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const env = (d.application.environments ?? []).find((e) => e.name === params.env);
    if (!env) return problem(422, `no environment "${String(params.env)}"`);
    const body = (await request.json().catch(() => ({}))) as { to_release?: number };
    const to = body.to_release ?? env.release - 1;
    const target = d.releases.find((r) => r.number === to);
    if (!target || to >= env.release) return problem(422, `${env.name} has no earlier release to roll back to`);
    env.release = to;
    env.updated_at = now();
    return HttpResponse.json(target);
  }),

  http.post(`${BASE}/:app/environments`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const body = (await request.json()) as { name: string; after: string; who_may_release?: "anyone" | "people"; released_only?: boolean; schema?: string };
    const envs = d.application.environments ?? [];
    const a = d.application;
    if (envs.some((e) => e.name === body.name)) return problem(422, `application "${a.name}" already has an environment "${body.name}"`);
    if (a.schema === "" && body.schema) {
      return problem(422, `application "${a.name}" holds no schema, so environment ${body.name} cannot be given one; add the application's schema first`);
    }
    const c = d.prepare;
    if (c && prepareTotal(d) > 0) {
      return problem(
        422,
        `application "${a.name}" is not ready for an environment of its own: ${c.scripts} scripts, ${c.libraries} libraries and ${c.migrations} pending ` +
          `migrations name schema ${a.schema} or its roles, which from a new environment would reach this one's data. Prepare the application first ` +
          `(manage_application command prepare, or Prepare on the application's page): it removes them, replays each changed script's recent runs ` +
          `to show the answers are the same, and saves new versions to release`,
      );
    }
    const schema = a.schema === "" ? "" : body.schema || `${a.schema}_${body.name.replace(/-/g, "_")}`;
    if (schema !== "" && envs.some((e) => (e.schema || a.schema) === schema)) {
      const owner = envs.find((e) => (e.schema || a.schema) === schema)!.name;
      return problem(422, `schema ${schema} is environment ${owner}'s; each new environment runs in a schema of its own`);
    }
    const at = body.after ? envs.findIndex((e) => e.name === body.after) + 1 : 0;
    envs.splice(at, 0, {
      name: body.name,
      release: 0,
      who_may_release: body.who_may_release ?? "people",
      released_only: body.released_only ?? false,
      schema,
      updated_by: "admin@example.com",
      updated_at: now(),
    });
    d.application.environments = envs;
    if (schema !== "" && d.schema) {
      const last = d.schema.environments?.[d.schema.environments.length - 1];
      d.schema.environments = [...(d.schema.environments ?? [])];
      d.schema.environments.splice(at, 0, { environment: body.name, schema, migration_version: last?.migration_version ?? 0, pending: [] });
    }
    return HttpResponse.json(touch(d));
  }),

  http.patch(`${BASE}/:app/environments/:env`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const env = (d.application.environments ?? []).find((e) => e.name === params.env);
    if (!env) return problem(422, `no environment "${String(params.env)}"`);
    Object.assign(env, await request.json());
    return HttpResponse.json(touch(d));
  }),

  http.delete(`${BASE}/:app/environments/:env`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const name = String(params.env);
    const envs = d.application.environments ?? [];
    const env = envs.find((e) => e.name === name);
    if (!env) return problem(422, `application "${d.application.name}" has no environment "${name}"`);
    if (envs[envs.length - 1] === env) {
      return problem(422, `${name} is application "${d.application.name}"'s last environment, which /endpoints serves, and cannot be removed`);
    }
    const caller = d.application.parts.find((p) => p.kind === "site" && p.id.slice(p.id.indexOf("/") + 1) === name);
    if (caller) {
      const own = env.schema && env.schema !== d.application.schema ? `. Its schema ${env.schema} is kept until an administrator drops it` : "";
      return problem(422, `${name} can't be removed: site part ${caller.id} calls it. Remove that site part first${own}`);
    }
    d.application.environments = envs.filter((e) => e !== env);
    if (d.schema?.environments) d.schema.environments = d.schema.environments.filter((e) => e.environment !== name);
    return HttpResponse.json(touch(d));
  }),

  // Prepare (#2709).
  http.get(`${BASE}/:app/prepare`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const plan = prepares[d.application.id];
    if (plan) return HttpResponse.json(plan);
    return HttpResponse.json({
      application: d.application.name, schema: d.application.schema, files: [], values: [],
      counts: { scripts: 0, libraries: 0, migrations: 0 }, ready: true, saved: false,
    } satisfies ApplicationPreparePlan);
  }),

  http.post(`${BASE}/:app/prepare`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const plan = prepares[d.application.id];
    if (!plan) {
      return HttpResponse.json({
        application: d.application.name, schema: d.application.schema, files: [], values: [],
        counts: { scripts: 0, libraries: 0, migrations: 0 }, ready: true, saved: true,
      } satisfies ApplicationPreparePlan);
    }
    if (plan.files.some((f) => f.refusal)) {
      return HttpResponse.json(
        { status: 422, detail: "prepare saves nothing while the save gate refuses a file; see each file's refusal and differences", plan },
        { status: 422 },
      );
    }
    const saved: ApplicationPreparePlan = {
      ...plan,
      saved: true,
      files: plan.files.map((f) => ({ ...f, saved: f.kind === "migration" ? f.version : f.version + 1 })),
    };
    delete prepares[d.application.id];
    d.prepare = { scripts: 0, libraries: 0, migrations: 0 };
    return HttpResponse.json(saved);
  }),

  http.get(`${BASE}/:app/variables`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    return HttpResponse.json({ variables: variables[d.application.id] ?? [] });
  }),

  http.put(`${BASE}/:app/variables/:name`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const body = (await request.json()) as { environment: string; value: string };
    const list = (variables[d.application.id] ??= []);
    const name = String(params.name);
    const held = list.find((v) => v.name === name && v.environment === body.environment);
    if (held) {
      held.value = body.value;
      held.updated_at = now();
    } else {
      list.push({ environment: body.environment, name, value: body.value, updated_by: "admin@example.com", updated_at: now() });
    }
    return HttpResponse.json({ variables: list });
  }),

  http.delete(`${BASE}/:app/variables/:name`, ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const env = new URL(request.url).searchParams.get("environment") ?? "";
    variables[d.application.id] = (variables[d.application.id] ?? []).filter(
      (v) => !(v.name === params.name && v.environment === env),
    );
    return HttpResponse.json({ variables: variables[d.application.id] });
  }),

  // An application's secrets (#3116): listed, never a value.
  http.get(`${BASE}/:app/secrets`, ({ params }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    return HttpResponse.json(secretsOf(d.application.id, d.application.name));
  }),

  http.delete(`${BASE}/:app/secrets/:secret`, ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const person = new URL(request.url).searchParams.get("person") ?? "";
    const panel = secretsOf(d.application.id, d.application.name);
    panel.secrets = panel.secrets.filter((s) => !(s.secret === params.secret && s.person === person));
    return HttpResponse.json(panel);
  }),

  http.put(`${BASE}/:app/secret-connections`, async ({ params, request }) => {
    const d = find(String(params.app));
    if (!d) return notFound(String(params.app));
    const body = (await request.json()) as { connections: string[] };
    const panel = secretsOf(d.application.id, d.application.name);
    panel.connections = body.connections;
    return HttpResponse.json(panel);
  }),
];

const secretPanels: Record<string, ApplicationSecretsPanel> = {};

/** secretsOf is an application's Secrets panel, one stored per person and one of its own. */
function secretsOf(id: string, name: string): ApplicationSecretsPanel {
  return (secretPanels[id] ??= {
    prefix: `app/${name}/`,
    connections: ["zendesk-api"],
    secrets: [
      { name: `app/${name}/ticket-key`, secret: "ticket-key", person: "lee@example.com", kind: "value", set_by: "lee@example.com", set_at: now() },
      { name: `app/${name}/sync-token`, secret: "sync-token", person: "", kind: "value", set_by: "admin@example.com", set_at: now() },
    ],
  });
}

/** renameProblem is why the mock refuses a rename, "" when it does not. */
function renameProblem(d: ApplicationDetail, to: string): string {
  if (to === d.application.name) return `the application is already named ${to}`;
  if (!/^[a-z][a-z0-9-]{0,62}$/.test(to) || to.includes("--")) return `name "${to}" breaks the naming rule`;
  if (Object.values(details).some((o) => o !== d && o.application.name === to)) return `an application named ${to} exists: an application with that name exists`;
  return "";
}
