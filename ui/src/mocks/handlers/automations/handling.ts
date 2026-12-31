import { http, HttpResponse } from "msw";

import type { OfHandler } from "@/api/automations/of";
import type { HandlerType, StartedBy } from "@/api/automations/types";
import { asksOf } from "../../data/automations/asks";
import { approvalOf, approveVersion, callFailures, failedRequests, fileNow, sourceNamed } from "../../data/automations/handlerSettings";
import { automations, findAutomation, handlerOf, mayChange, newId, nextOf, runs, signedIn, type MockAutomation, type MockHandler } from "../../data/automations/store";
import { ago, isAnalyst } from "../../data/projectStore";
import { limits } from "./endpoints";
import { MISSED } from "./handlers";
import { historyOf } from "../../data/automations/versions";
import { approveForm } from "../approvals";
import { gone, PORTAL, problem, REFUSED } from "./shared";

// What starts one automation: reading, adding, changing and removing it (#3409 to #3414).

const SETTINGS_ONLY = ["kind", "cron", "timezone", "args", "ends_on", "approve", "version"];
/** An address, a connection or a file that is refused when it is saved. */
const TAKEN = /taken-just-now/;
/** Which runs a handler starts. The others are asked and start none. */
const BY: Partial<Record<HandlerType, StartedBy>> = { schedule: "schedule", webhook: "event", data: "data", project: "project", watch: "watch" };
const versionOf = (h: MockHandler) => `v${Date.parse(h.changed_at ?? h.added)}`;

/** What is said of a handler besides its settings, by its type. */
const FACTS: Partial<Record<HandlerType, (a: MockAutomation, h: MockHandler) => Partial<OfHandler>>> = {
  webhook: (_, h) => {
    const s = sourceNamed(h.settings.event_source);
    const missed = MISSED[h.id];
    return { source: s && { kind: s.kind, title: s.title, enabled: s.enabled, waiting: s.waiting ?? 0, skipped: s.skipped ?? 0 }, ...(missed && { events_not_run: { count: missed.count, received_at: missed.last_at, reason: "The code expected another kind of event." } }) };
  },
  data: (_, h) => {
    const now = fileNow(h.settings.file);
    return now ? { file_now: now, file_name: now.name, last_version: { version: now.version! - 1, run_id: "run", at: ago(9000) } } : { cannot_run: "the resource it watched was deleted" };
  },
  endpoint: (_, h) => addressOf(h),
  form: (_, h) => ({ ...addressOf(h), page_url: `https://portal.example.com/forms/${h.settings.name}`, form: { table: `webhook_form_${String(h.settings.name).replace(/-/g, "_")}`, connection: String(h.settings.connection ?? "store-database") } }),
};
const onCalls = (a: MockAutomation, h: MockHandler) => ({ ...approvalOf(a.id, a.version), script_id: a.id, ...(!isAnalyst() && { recent_failures: callFailures(h.id).slice(0, 10) }) });
for (const type of ["policy", "transform", "watch"] as const) FACTS[type] = onCalls;

function addressOf(h: MockHandler): Partial<OfHandler> {
  const { name, ...set } = limits(h);
  const page = h.settings.response_mode === "page";
  return { endpoint: name, ...set, url: `https://portal.example.com/endpoints/${name}`, ...(page && { page_address: `https://store.apps.example.com/endpoints/${name}` }), failures: failedRequests(h.id, h.type === "form") };
}

export function fullHandler(a: MockAutomation, h: MockHandler) {
  const own = runs.filter((r) => r.automation.id === a.id && (h.cron_spec ? r.schedule_id === h.id : h.type === "project" || r.started_by === BY[h.type]));
  const last = own[0];
  const { name: _name, ...settings } = h.settings;
  return {
    handler: h.id,
    type: h.type,
    kind: h.type === "form" ? "endpoint" : h.type,
    name: a.code,
    enabled: h.enabled,
    created_at: h.added,
    created_by: a.owner,
    updated_at: h.changed_at ?? h.added,
    updated_by: h.changed_by ?? a.owner,
    version: versionOf(h),
    runs_version: a.version,
    args: h.args ?? {},
    ...(h.cron_spec && { cron: h.cron_spec, timezone: h.timezone, ends_on: h.ends_on, missed_fires: a.overdue ? 2 : 0, next_run_at: h.enabled && !a.off ? nextOf(h) : undefined }),
    ...(BY[h.type] ? { runs: { total: own.length, ...(last && { last: { id: last.id, status: last.result === "done" ? "succeeded" : last.result, at: last.created_at } }) } } : { calls: h.changed_at || h.type === "policy" ? { days: 7, total: 0 } : { days: 7, total: 312, last: ago(3) } }),
    ...(a.cannot && { cannot_run: a.cannot }),
    ...settings,
    ...(FACTS[h.type]?.(a, h) ?? {}),
  };
}

/** What a schedule cannot be saved with, or nothing. */
function refusal(a: MockAutomation, settings: { cron?: string; timezone?: string; args?: Record<string, unknown> }, except?: string): string | undefined {
  const same = a.handlers.find((h) => h.id !== except && h.cron_spec === settings.cron && h.timezone === settings.timezone && JSON.stringify(h.args ?? {}) === JSON.stringify(settings.args ?? {}));
  if (same) return "This automation has a schedule with the same times and values already.";
  const missing = asksOf(a.id).find((p) => p.required && !p.bind && p.default === undefined && settings.args?.[p.name] === undefined);
  return missing && `The value “${missing.label ?? missing.name}” is needed.`;
}

const typeOf = (a: MockAutomation, kind: unknown): HandlerType => (kind === "endpoint" && FORMS.includes(a.id) ? "form" : (kind as HandlerType));

/** Refuses to approve a version that is not the newest one any more. */
function newerThan(a: MockAutomation, body: Body) {
  const { approve, version } = body;
  if (!(approve || opens(a, body)) || !version || version === a.version) return null;
  const last = historyOf(a)[0]!;
  return problem(409, `${a.name} has version ${a.version} now, and you looked at version ${version}. Look at version ${a.version} first. Nothing was changed.`, { type: "urn:mcp-data-platform:problem:newer-version", version, latest_version: a.version, changed_by: last.saved_by, changed_at: last.saved_at });
}

/** Whether a save opens a form to people who are not signed in here. */
const opens = (a: MockAutomation, { auth_mode: access }: Body) => FORMS.includes(a.id) && Boolean(access) && access !== "authenticated";
/** The version that such a save approved. */
const approvedWith = (a: MockAutomation, body: Body) => (opens(a, body) && body.version && approveForm(a.id, body.version) ? { approved_version: body.version } : {});

type Body = Record<string, unknown> & { approve?: boolean; version?: number; kind?: string; cron?: string; timezone?: string; args?: Record<string, unknown>; ends_on?: string };

function put(h: MockHandler, body: Body) {
  if (body.cron) Object.assign(h, { cron_spec: body.cron, timezone: body.timezone, ends_on: body.ends_on || undefined });
  if (body.args) h.args = body.args;
  const { endpoint, ...rest } = Object.fromEntries(Object.entries(body).filter(([k]) => !SETTINGS_ONLY.includes(k)));
  h.settings = { ...h.settings, ...rest, ...(endpoint !== undefined && { name: endpoint }), ...(body.personas ? { everyone: body.everyone === true } : {}) };
  Object.assign(h, { changed_at: new Date().toISOString(), changed_by: signedIn() });
}

/** The automations whose code is a form. */
export const FORMS = automations.filter((a) => a.handlers.some((h) => h.type === "form")).map((a) => a.id).concat("au-region", "script-004");

const guarded = (act: (a: MockAutomation, h: MockHandler, request: Request) => Promise<Response> | Response) => async ({ params, request }: { params: Record<string, unknown>; request: Request }) => {
  const h = handlerOf(String(params.handler));
  const a = h && findAutomation(h.automation);
  if (!a) return undefined;
  return mayChange(a.owner) ? act(a, h, request) : problem(403, REFUSED);
};

export const handlingHandlers = [
  http.post(`${PORTAL}/scripts/:id/handlers`, async ({ params, request }) => {
    const a = findAutomation(String(params.id));
    if (!a) return undefined;
    if (!mayChange(a.owner)) return gone();
    const body = (await request.json()) as Body;
    const refused = body.kind === "schedule" && refusal(a, body);
    if (refused) return problem(409, refused);
    if (TAKEN.test(String(body.endpoint))) return problem(409, `endpoint name ${String(body.endpoint)} is taken by another script`);
    const newer = newerThan(a, body);
    if (newer) return newer;
    const h: MockHandler = { id: newId("handler"), automation: a.id, type: typeOf(a, body.kind), enabled: true, added: new Date().toISOString(), settings: {} };
    put(h, body);
    if (body.approve) approveVersion(a.id, a.version);
    a.handlers.push(h);
    return HttpResponse.json({ ...fullHandler(a, h), ...approvedWith(a, body) }, { status: 201 });
  }),
  http.get(`${PORTAL}/handlers/:handler`, guarded((a, h) => HttpResponse.json(fullHandler(a, h)))),
  http.put(`${PORTAL}/handlers/:handler`, guarded(async (a, h, request) => {
    const based = request.headers.get("If-Match")?.replace(/"/g, "");
    if (based && based !== versionOf(h)) return problem(409, `this was changed by ${h.changed_by} since you opened it`, { type: "urn:mcp-data-platform:problem:changed-since", changed_by: h.changed_by, changed_at: h.changed_at });
    const body = (await request.json()) as Body;
    const refused = body.cron && refusal(a, body, h.id);
    if (refused) return problem(409, refused);
    const newer = newerThan(a, body);
    if (newer) return newer;
    put(h, body);
    if (body.approve) approveVersion(a.id, a.version);
    return HttpResponse.json({ ...fullHandler(a, h), ...approvedWith(a, body) });
  })),
  http.delete(`${PORTAL}/handlers/:handler`, guarded((a, h) => {
    if (runs.some((r) => r.schedule_id === h.id)) return problem(403, "This schedule has started runs, so it can only be paused.");
    a.handlers = a.handlers.filter((x) => x !== h);
    return HttpResponse.json({ deleted: h.id });
  })),
];
