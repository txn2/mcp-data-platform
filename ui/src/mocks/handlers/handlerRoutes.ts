import { http, HttpResponse } from "msw";
import type { ScriptEndpointInput } from "@/api/portal/hooks/scriptEndpoint";
import type { HandlerOffer } from "@/api/portal/hooks/scriptHandlers";
import { handlerStore, MOCK_SOURCES } from "../data/handlerStore";
import { mockAssets } from "../data/assets";
import { mockResources } from "../data/resources";
import { mockScripts } from "../data/scripts";
import { describeCron } from "@/pages/scripts/cadence";

const ADMIN_BASE = "/api/v1/admin";
const PORTAL_BASE = "/api/v1/portal";

// A script's handlers (#2441, #2434, #2435), mirroring
// internal/httpserver/scripthttp/handlerhttp. The mock caller is an
// administrator, so every kind is offered.

const MAX_PER_KIND = 20;

// MAX_LIST_LIMIT is the most handlers one page of Admin > Handlers holds.
const MAX_LIST_LIMIT = 500;

// LIST_TYPES are the types a handler list filters on; none matches no handler.
const LIST_TYPES = ["endpoint", "form", "schedule", "webhook", "data", "policy", "transform", "watch", "integration", "none"];

const OFFERS: HandlerOffer[] = [
  { kind: "endpoint", allowed: true, contract: "handle(req), or form_spec(req) and form_submit(req, values) on a form" },
  { kind: "schedule", allowed: true, contract: "main()" },
  { kind: "webhook", allowed: true, contract: "main()" },
  { kind: "data", allowed: true, contract: "main(), reading run.data" },
  { kind: "policy", allowed: true, contract: "decide(call)" },
  { kind: "transform", allowed: true, contract: "transform(call, result)" },
  { kind: "watch", allowed: true, contract: "main(), reading run.call" },
];

const CALL_KINDS = ["policy", "transform", "watch"];

// addCall adds a policy, transform or watch, as an administrator does.
function addCall(scriptID: string, body: Body & Record<string, unknown>) {
  const connection = String(body.connection ?? "").trim();
  if (!connection) {
    return HttpResponse.json({ detail: "a tool-call handler names its connection" }, { status: 400 });
  }
  const id = newID("ch");
  const kind = body.kind as "policy" | "transform" | "watch";
  handlerStore.addCall(scriptID, {
    handler: id,
    kind,
    type: kind,
    name: scriptOf(scriptID)?.name ?? scriptID,
    script_id: scriptID,
    connection,
    operations: (body.operations as string[] | undefined) ?? [],
    personas: (body.personas as string[] | undefined) ?? [],
    users: (body.users as string[] | undefined) ?? [],
    conditions: (body.conditions as never[] | undefined) ?? [],
    args: body.args ?? {},
    timeout_ms: Number(body.timeout_ms ?? 2000),
    on_failure: String(body.on_failure ?? (kind === "transform" ? "fail" : kind === "policy" ? "hold" : "")),
    items_path: String(body.items_path ?? ""),
    plan: body.plan === true,
    plan_margin: Number(body.plan_margin ?? 0),
    writes: {},
    protected: (body.protected as string[] | undefined) ?? [],
    order: 0,
    enabled: true,
    contract: OFFERS.find((o) => o.kind === kind)?.contract ?? "",
    created_by: "admin@example.com",
    running_version: body.approve ? 1 : 0,
    approved_by: body.approve ? "admin@example.com" : "",
    waiting_version: 0,
    recent_failures: [],
  });
  return HttpResponse.json(handlerStore.detail(id)?.detail, { status: 201 });
}

let nextID = 1;
const newID = (prefix: string) => `${prefix}-${nextID++}`;

// sameArgs reports whether two schedules bind the same args.
function sameArgs(a: Record<string, unknown> | undefined, b: Record<string, unknown> | undefined): boolean {
  return JSON.stringify(a ?? {}) === JSON.stringify(b ?? {});
}

function notFound() {
  return HttpResponse.json({ detail: "not found" }, { status: 404 });
}

function scriptOf(id: string) {
  return mockScripts.find((s) => s.id === id);
}

// repeated answers the refusal of a schedule that would fire with one the script
// holds, however its cadence is written, and null when there is none. The id is
// the schedule being changed.
function repeated(scriptID: string, body: Body, id?: string) {
  const zone = body.timezone?.trim() || "UTC";
  const environment = body.environment ?? "";
  const cadence = describeCron(body.cron ?? "", zone);
  const twin = handlerStore
    .schedules(scriptID)
    .find(
      (x) =>
        x.id !== id &&
        (x.environment ?? "") === environment &&
        describeCron(x.cron_spec, x.timezone) === cadence &&
        sameArgs(x.params, body.args),
    );
  if (!twin) return null;
  const where = environment ? `environment ${environment}` : "no environment";
  return HttpResponse.json(
    {
      detail: `the script already runs on this schedule: handler ${twin.id}, ${twin.cron_spec} in ${twin.timezone}, ${where}. A second one would run it twice each time`,
    },
    { status: 400 },
  );
}

type Body = ScriptEndpointInput & {
  kind?: string;
  cron?: string;
  environment?: string;
  timezone?: string;
  args?: Record<string, unknown>;
  event_source?: string;
  file?: string;
  approvers?: string[];
};

function addSchedule(scriptID: string, body: Body) {
  if (!body.cron?.trim()) {
    return HttpResponse.json(
      { detail: 'a schedule needs a cron expression, for example "0 7 * * 1-5" for 07:00 on weekdays' },
      { status: 400 },
    );
  }
  if (handlerStore.schedules(scriptID).length >= MAX_PER_KIND) {
    return HttpResponse.json({ detail: "this script already has 20 schedule handlers, the most a script may hold" }, { status: 403 });
  }
  const refusal = repeated(scriptID, body);
  if (refusal) return refusal;
  const id = newID("sched");
  handlerStore.addSchedule(scriptID, {
    id,
    script_id: scriptID,
    cron_spec: body.cron.trim(),
    timezone: body.timezone?.trim() || "UTC",
    environment: body.environment ?? "",
    params: body.args ?? {},
    enabled: true,
    next_run_at: new Date(Date.now() + 22 * 3_600_000).toISOString(),
    missed_fires: 0,
  });
  return HttpResponse.json(handlerStore.detail(id)?.detail, { status: 201 });
}

function addEndpoint(scriptID: string, body: Body) {
  const name = (body.endpoint ?? "").trim();
  if (!/^[a-z0-9][a-z0-9_-]*$/.test(name)) {
    return HttpResponse.json(
      { detail: `endpoint name "${name}" must be lowercase letters, digits, hyphens and underscores` },
      { status: 400 },
    );
  }
  const holder = handlerStore.rows().find((r) => r.kind === "endpoint" && r.target === name);
  // An endpoint named like one the script already has changes that one.
  if (holder && holder.script_id === scriptID) {
    const res = change(holder.id, body);
    return HttpResponse.json(handlerStore.detail(holder.id)?.detail, { status: res.status === 200 ? 201 : res.status });
  }
  if (holder) {
    return HttpResponse.json(
      { detail: `endpoint name "${name}" is taken by endpoint handler ${holder.id} of script ${holder.script_name}; choose another` },
      { status: 400 },
    );
  }
  const id = newID("ep");
  handlerStore.addEndpoint(scriptID, {
    ...body,
    handler: id,
    name: scriptOf(scriptID)?.name ?? scriptID,
    bound: true,
    endpoint: name,
    url: `https://data.example.com/endpoints/${name}${body.path ?? ""}`,
    methods: body.methods ?? ["GET"],
    auth_mode: body.auth_mode ?? "authenticated",
    enabled: true,
    failures: [],
    updated_by: "admin@example.com",
    updated_at: new Date().toISOString(),
  });
  return HttpResponse.json(handlerStore.detail(id)?.detail, { status: 201 });
}

function addWebhook(scriptID: string, body: Body) {
  const source = (body.event_source ?? "").trim();
  if (!MOCK_SOURCES.includes(source)) {
    return HttpResponse.json({ detail: `no webhook source is named "${source}"` }, { status: 403 });
  }
  const held = handlerStore.webhooks(scriptID).find((w) => w.event_source === source);
  if (held) {
    held.enabled = true;
    return HttpResponse.json(handlerStore.detail(held.id)?.detail, { status: 201 });
  }
  const id = newID("wh");
  handlerStore.addWebhook(scriptID, {
    id,
    script_id: scriptID,
    event_source: source,
    enabled: true,
    created_by: "sarah.chen@example.com",
    created_at: new Date().toISOString(),
  });
  return HttpResponse.json(handlerStore.detail(id)?.detail, { status: 201 });
}

// fileNamed is the name of the file a reference names, undefined for none.
function fileNamed(kind: string, id: string): string | undefined {
  if (kind === "resource") {
    const r = mockResources.resources.find((x) => x.id === id);
    return r && (r.original_filename || r.filename);
  }
  return mockAssets.find((a) => a.id === id)?.name;
}

// addDataEvent runs a script for each new version of a file; adding one for a
// file already held turns that handler on.
function addDataEvent(scriptID: string, body: Body) {
  const reference = (body.file ?? "").trim();
  const [, kind = "", fileID = ""] = /^mcp:(resource|asset):(.+)$/.exec(reference) ?? [];
  const name = fileNamed(kind, fileID);
  if (!name) {
    return HttpResponse.json(
      { detail: `only the owner of ${reference} or an administrator can run an automation from it: not allowed` },
      { status: 403 },
    );
  }
  const approvers = body.approvers ?? [];
  const environment = body.environment ?? "";
  const held = handlerStore.dataEvents(scriptID).find((d) => d.file === reference);
  if (held) {
    Object.assign(held, { approvers, environment, enabled: true });
    return HttpResponse.json(held, { status: 201 });
  }
  const id = newID("dh");
  handlerStore.addDataEvent(scriptID, {
    handler: id,
    kind: "data",
    type: "data",
    name: scriptOf(scriptID)?.name ?? scriptID,
    file: reference,
    file_kind: kind as "resource" | "asset",
    file_name: name,
    approvers,
    enabled: true,
    environment,
    created_by: "admin@example.com",
    created_at: new Date().toISOString(),
    runs_version: scriptOf(scriptID)?.version,
  });
  return HttpResponse.json(handlerStore.detail(id)?.detail, { status: 201 });
}

function change(id: string, body: Body) {
  const found = handlerStore.find(id);
  if (!found) return notFound();
  if (found.schedule) {
    if (!body.cron?.trim()) {
      return HttpResponse.json({ detail: "a schedule needs a cron expression" }, { status: 400 });
    }
    const environment = body.environment ?? found.schedule.environment ?? "";
    const refusal = repeated(found.scriptID, { ...body, environment }, id);
    if (refusal) return refusal;
    Object.assign(found.schedule, {
      cron_spec: body.cron.trim(),
      timezone: body.timezone?.trim() || "UTC",
      environment,
      params: body.args ?? {},
      next_run_at: new Date(Date.now() + 22 * 3_600_000).toISOString(),
    });
  }
  if (found.webhook && body.event_source && body.event_source !== found.webhook.event_source) {
    return HttpResponse.json(
      {
        detail: `webhook handler ${id} runs for ${found.webhook.event_source}, and a handler's source does not change: add a handler for ${body.event_source} and delete this one`,
      },
      { status: 400 },
    );
  }
  if (found.data) {
    Object.assign(found.data, { ...(body.approvers ? { approvers: body.approvers } : {}), environment: body.environment ?? found.data.environment });
  }
  if (found.call) {
    const { kind: _kind, approve, ...rest } = body as Body & Record<string, unknown>;
    Object.assign(found.call, rest);
    if (approve) {
      found.call.running_version = Math.max(found.call.running_version ?? 0, found.call.waiting_version ?? 0, 1);
      found.call.waiting_version = 0;
      found.call.approved_by = "admin@example.com";
    }
  }
  if (found.endpoint) {
    const { kind: _kind, cron: _c, timezone: _t, args: _a, event_source: _e, ...rest } = body;
    Object.assign(found.endpoint, rest, { updated_at: new Date().toISOString() });
    if (rest.endpoint) {
      found.endpoint.url = `https://data.example.com/endpoints/${rest.endpoint}${found.endpoint.path ?? ""}`;
    }
  }
  return HttpResponse.json(handlerStore.detail(id)?.detail);
}

function setEnabled(id: string, enabled: boolean) {
  const found = handlerStore.find(id);
  if (!found) return notFound();
  const target = found.schedule ?? found.endpoint ?? found.webhook ?? found.data ?? found.call;
  if (target) target.enabled = enabled;
  return HttpResponse.json(handlerStore.detail(id)?.detail);
}

export const handlerRouteMocks = [
  http.get(`${PORTAL_BASE}/scripts/:id/handlers`, ({ params }) => {
    const id = String(params.id);
    const sc = scriptOf(id);
    if (!sc) return HttpResponse.json({ detail: "script not found" }, { status: 404 });
    return HttpResponse.json({
      handlers: handlerStore.details(id),
      add: sc.library
        ? OFFERS.map((o) => ({ ...o, allowed: false, reason: "A library is loaded by other scripts and never runs." }))
        : OFFERS,
      endpoint: { name: sc.name, page_problem: "This deployment has no pages domain." },
      sources: MOCK_SOURCES,
      max_per_kind: MAX_PER_KIND,
    });
  }),

  http.post(`${PORTAL_BASE}/scripts/:id/handlers`, async ({ params, request }) => {
    const id = String(params.id);
    if (!scriptOf(id)) return HttpResponse.json({ detail: "script not found" }, { status: 404 });
    const body = (await request.json()) as Body;
    switch (body.kind) {
      case "schedule":
        return addSchedule(id, body);
      case "endpoint":
        return addEndpoint(id, body);
      case "webhook":
        return addWebhook(id, body);
      case "data":
        return addDataEvent(id, body);
    }
    if (body.kind && CALL_KINDS.includes(body.kind)) return addCall(id, body as Body & Record<string, unknown>);
    return HttpResponse.json(
      {
        detail: body.kind
          ? `unknown handler kind "${body.kind}": one of endpoint, schedule, webhook, data`
          : "kind is required: one of endpoint, schedule, webhook, data",
      },
      { status: 400 },
    );
  }),

  http.get(`${PORTAL_BASE}/handlers/:id`, ({ params }) => {
    const found = handlerStore.detail(String(params.id));
    return found ? HttpResponse.json(found.detail) : notFound();
  }),

  http.put(`${PORTAL_BASE}/handlers/:id`, async ({ params, request }) =>
    change(String(params.id), (await request.json()) as Body),
  ),

  http.delete(`${PORTAL_BASE}/handlers/:id`, ({ params }) => {
    const id = String(params.id);
    const found = handlerStore.detail(id);
    if (!found) return notFound();
    if (found.detail.kind === "schedule" && found.detail.last_fire_at) {
      return HttpResponse.json(
        { detail: `schedule handler ${id} produced runs, which name it, so it is kept: disable it with handler_disable` },
        { status: 403 },
      );
    }
    handlerStore.remove(id);
    return HttpResponse.json({ handler: id, kind: found.detail.kind, name: found.detail.name, deleted: true });
  }),

  // A connection's tool-call handlers (#2436): policies, transforms in
  // order, watches; the test panel; the transform order; a handler's failures.
  http.get(`${PORTAL_BASE}/connections/:connection/handlers`, ({ params }) => {
    const conn = callName(String(params.connection));
    const rank: Record<string, number> = { policy: 0, transform: 1, watch: 2 };
    const data = handlerStore
      .allCalls()
      .filter((c) => c.connection === conn)
      .sort((a, b) => (rank[a.kind] ?? 3) - (rank[b.kind] ?? 3) || a.order - b.order);
    return HttpResponse.json({ connection: conn, data });
  }),

  http.post(`${PORTAL_BASE}/connections/:connection/handlers/test`, async ({ params, request }) => {
    const conn = callName(String(params.connection));
    const body = (await request.json()) as { tool?: string; arguments?: Record<string, unknown> };
    if (!body.tool) return HttpResponse.json({ detail: "name the tool the call would be made with" }, { status: 400 });
    const on = handlerStore.allCalls().filter((c) => c.connection === conn && c.enabled);
    const policies = on.filter((c) => c.kind === "policy");
    if (policies.length === 0) {
      return HttpResponse.json({ outcome: "runs", handlers: [], not_applying: [], transforms: on.filter((c) => c.kind === "transform").length || undefined });
    }
    return HttpResponse.json({
      outcome: "held",
      handlers: policies.map((p) => ({ id: p.handler, kind: "policy", script: p.name, outcome: "require_approval", ms: 4, says: "5 items in one call; the limit is 3." })),
      not_applying: [],
      approvers: ["administrators"],
      message: "The call would not be sent: it waits for an administrator.",
    });
  }),

  http.put(`${PORTAL_BASE}/connections/:connection/handlers/order`, async ({ params, request }) => {
    const body = (await request.json()) as { ids?: string[] };
    (body.ids ?? []).forEach((id, i) => {
      const found = handlerStore.find(id);
      if (found?.call) found.call.order = i + 1;
    });
    const conn = callName(String(params.connection));
    return HttpResponse.json({ connection: conn, data: handlerStore.allCalls().filter((c) => c.connection === conn) });
  }),

  // The scripts a tool-call handler of a kind can run (#2650): only those
  // whose source defines the kind's entry.
  http.get(`${PORTAL_BASE}/handler-scripts`, ({ request }) => {
    const url = new URL(request.url);
    const kind = url.searchParams.get("kind") ?? "policy";
    const q = (url.searchParams.get("q") ?? "").toLowerCase();
    const entry: Record<string, string> = { policy: "decide(call)", transform: "transform(call, result)", watch: "main()" };
    const scripts = handlerScriptChoices.filter((s) => s.kinds.includes(kind) && s.name.includes(q)).map(({ kinds: _kinds, ...s }) => s);
    return HttpResponse.json({ kind, entry: entry[kind], scripts, looked: 41 });
  }),

  http.get(`${PORTAL_BASE}/handlers/:id/failures`, ({ params }) => {
    const found = handlerStore.find(String(params.id));
    return found?.call ? HttpResponse.json({ data: found.call.recent_failures ?? [] }) : notFound();
  }),

  http.post(`${PORTAL_BASE}/handlers/:id/enable`, ({ params }) => setEnabled(String(params.id), true)),
  http.post(`${PORTAL_BASE}/handlers/:id/disable`, ({ params }) => setEnabled(String(params.id), false)),

  // Admin > Handlers: every handler, narrowed as the server narrows them.
  http.get(`${ADMIN_BASE}/handlers`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const types = q.getAll("type");
    const unknown = types.find((t) => !LIST_TYPES.includes(t));
    if (unknown) {
      return HttpResponse.json({ detail: `unknown handler type "${unknown}": one of ${LIST_TYPES.join(", ")}` }, { status: 400 });
    }
    const search = (q.get("search") ?? "").trim().toLowerCase();
    const owner = (q.get("owner") ?? "").trim().toLowerCase();
    const enabled = q.get("enabled");
    if (enabled !== null && enabled !== "" && !["true", "false"].includes(enabled)) {
      return HttpResponse.json({ detail: "enabled must be true or false" }, { status: 400 });
    }
    const matched = handlerStore
      .rows()
      .filter((r) => types.length === 0 || types.includes(r.type))
      .filter((r) => !search || r.script_name.toLowerCase().includes(search) || r.target.toLowerCase().includes(search))
      .filter((r) => !owner || r.owner_email.toLowerCase() === owner)
      .filter((r) => !enabled || String(r.enabled) === enabled)
      // The server orders by script name, then kind, then creation.
      .sort((a, b) => a.script_name.localeCompare(b.script_name) || a.kind.localeCompare(b.kind) || a.created_at.localeCompare(b.created_at));
    const limit = Number(q.get("limit")) || MAX_LIST_LIMIT;
    const offset = Math.max(Number(q.get("offset")) || 0, 0);
    const data = matched.slice(offset, offset + Math.min(limit, MAX_LIST_LIMIT));
    return HttpResponse.json({ data, total: matched.length });
  }),
];

/** callName is the name a connection's calls carry, as the server resolves a
 * stored instance name to its connection_name (#2649). */
function callName(connection: string): string {
  return ({ "mcp-test-server": "mcptest" } as Record<string, string>)[connection] ?? connection;
}

/** handlerScriptChoices are the scripts the Add handler dialog finds, by the kinds whose entry each defines. */
const handlerScriptChoices = [
  { id: "script-001", name: "limit-subscribers", owner_email: "jane@example.com", version: 4, running_version: 0, running_defines: false, kinds: ["policy", "watch"] },
  { id: "script-002", name: "block-weekend-writes", owner_email: "ops@example.com", version: 2, running_version: 2, running_defines: true, kinds: ["policy"] },
  { id: "script-003", name: "vip-accounts-only", owner_email: "jane@example.com", version: 7, running_version: 3, running_defines: false, kinds: ["policy"] },
  { id: "script-004", name: "weekly-email", owner_email: "ops@example.com", version: 2, running_version: 0, running_defines: false, kinds: ["watch"] },
];
