import { http, HttpResponse } from "msw";

import type { PromptDetail, PromptFields, PromptGroup, PromptRow } from "@/api/prompts/types";
import { compareNames } from "@/lib/sortByName";
import { mockAgo as ago, mockPersonaOf } from "../data/access";
import { MOCK_ME as ME, mockFullName, mockPersonOf } from "../data/accessPeople";
import { holding } from "../data/attributeStore";
import { mockAddPrompt, mockInLibrary, mockIsAdmin, mockIsMine, mockPromptDetail, mockPromptStore as store, type MockPrompt } from "../data/promptStore";
import { mockList, type MockList } from "../serverList";
import { promptFileHandlers } from "./promptFiles";
import { bulkAnswer, changedBy, noDatabase, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// Prompts (#3426 to #3429, #3451), as internal/prompt answers them.

const PORTAL = "/api/v1/portal/prompts";
const ADMIN = "/api/v1/admin/prompts";
const GROUPS = "/api/v1/portal/prompt-collections";
const WEEK = 7;
const OLD = 60;

const nameOf = (email: string) => { const p = mockPersonOf(email); return (p && mockFullName(p)) || email; };
const daysSince = (at?: string) => (at ? (Date.now() - new Date(at).getTime()) / 86_400_000 : Infinity);
const persona = (name: string) => mockPersonaOf(name)?.display_name ?? name;
const notThere = () => problem(404, "This prompt was not found.");

function forOf(r: PromptRow): string[] {
  if (r.scope === "global") return ["everyone"];
  if (r.scope === "persona") return r.personas;
  return [r.shared_by ? "shared" : "owner"];
}

function useOf(r: PromptRow): string {
  if (r.runs === 0) return daysSince(r.created_at) <= WEEK ? "new" : "never";
  return daysSince(r.last_run_at) > OLD ? "old" : "recent";
}

const statusOf = (r: PromptRow) => [r.status, ...(r.request ? ["waiting"] : []), ...(r.enabled ? [] : ["off"])];
const WORDS: Record<string, string> = { draft: "Draft", approved: "Approved", deprecated: "Outdated", superseded: "Replaced", waiting: "Waiting for review", off: "Turned off" };
const FOR: Record<string, string> = { everyone: "Everyone", owner: "Only you", shared: "Shared with you", people: "People with a persona" };
const text = (a?: string, b?: string) => compareNames(a ?? "", b ?? "");
const latest = (a?: string, b?: string) => new Date(a ?? 0).getTime() - new Date(b ?? 0).getTime();

const LIST: MockList<PromptRow & { content?: string }> = {
  text: (r) => [r.name, r.display_name, r.description, r.content, ...r.tags],
  filters: {
    collection: (r) => [r.collection_id ?? ""], status: statusOf, owner: (r) => [r.system ? "portal" : r.owner], use: (r) => [useOf(r)],
    for: (r) => [...forOf(r), ...(r.scope === "persona" ? ["people"] : [])], project: (r) => (r.projects.length ? r.projects.map((p) => p.id) : ["none"]), tag: (r) => (r.tags.length ? r.tags : [""]), category: (r) => [r.category],
  },
  labels: {
    collection: (v) => store.collections.find((c) => c.id === v)?.name ?? "", status: (v) => WORDS[v] ?? v, for: (v) => FOR[v] ?? persona(v),
    project: (v) => store.prompts.flatMap((p) => p.projects).find((p) => p.id === v)?.name ?? "None",
  },
  sorts: {
    name: (a, b) => text(a.display_name, b.display_name), status: (a, b) => text(a.status, b.status), runs: (a, b) => (a.runs ?? 0) - (b.runs ?? 0), last_run: (a, b) => latest(a.last_run_at, b.last_run_at),
    owner: (a, b) => text(nameOf(a.owner), nameOf(b.owner)), for: (a, b) => text(forOf(a)[0], forOf(b)[0]), collection: (a, b) => text(a.collection, b.collection), changed: (a, b) => latest(a.updated_at, b.updated_at),
    tags: (a, b) => text(a.tags[0], b.tags[0]), asked: (a, b) => latest(a.request?.asked_at, b.request?.asked_at),
  },
  order: (a, b) => text(a.display_name, b.display_name),
};

const byGroup = (list: typeof LIST): typeof LIST => {
  const key = (r: PromptRow) => r.collection ?? "￿";
  const within = (by: (a: PromptRow, b: PromptRow) => number) => (a: PromptRow, b: PromptRow) => text(key(a), key(b)) || by(a, b);
  return { ...list, order: within(list.order!), sorts: Object.fromEntries(Object.entries(list.sorts!).map(([k, by]) => [k, within(by)])) };
};

const SHOWS: Record<string, (p: MockPrompt) => boolean> = {
  mine: mockIsMine, library: mockInLibrary, requests: (p) => p.request !== undefined, "owner-left": (p) => p.owner_left === true,
};

/** What a person has for use today, as promptlist's usable. */
const isForUse = (p: PromptDetail) => (p.mine || p.shared_by || p.library) && p.enabled && !(p.mine && p.request && p.request.kind !== "text") && p.status !== "deprecated" && p.status !== "superseded";

function answerList(request: Request, admin: boolean) {
  if (noDatabase()) return problem(503, "Prompts need a database.");
  const asked = new URL(request.url).searchParams;
  const seen = store.prompts.filter((p) => admin || mockIsMine(p) || mockInLibrary(p));
  const show = asked.get("show") ?? "";
  const having = asked.getAll("attr").map((term) => holding(term)).map((h) => new Set(typeof h === "string" ? [] : h.filter((x) => x.kind === "prompt").map((x) => x.id)));
  const usable = asked.get("usable") === "true";
  const rows = seen.filter((p) => (SHOWS[show]?.(p) ?? true) && having.every((h) => h.has(p.id))).map(mockPromptDetail).filter((p) => !usable || isForUse(p));
  const count = (key: string) => seen.filter(SHOWS[key]!).length;
  const shows = admin ? { all: seen.length, requests: count("requests"), "owner-left": count("owner-left") } : { all: seen.length, mine: count("mine"), library: count("library") };
  return mockList(request, rows, asked.get("group") === "collection" ? byGroup(LIST) : LIST, { shows, use_known: true, removed_filters: [] });
}

const find = (id: unknown) => store.prompts.find((p) => p.id === id);
const canChange = (p: MockPrompt) => mockPromptDetail(p).may_change;
const whyNot = (p: MockPrompt) => {
  if (p.system) return "This prompt belongs to the setup of the portal.";
  return mockInLibrary(p) ? "Only an administrator can edit prompts in the library." : "Only the owner can do this.";
};

const keep = (p: MockPrompt): MockPrompt => ({ ...p, versions: [...p.versions] });
const bump = (p: MockPrompt) => { p.base_version = String(Number(p.base_version) + 1); p.updated_at = new Date().toISOString(); };

type Args = Partial<PromptFields> & { project_id?: string; by?: string; versions?: Record<string, string> };
/** What each action does to one prompt, or why it does not. */
const DOES: Record<string, (p: MockPrompt, args: Args) => string | undefined | void> = {
  collection: (p, { collection_id }) => { p.collection_id = collection_id || undefined; },
  project: (p, { project_id = "" }) => { p.projects = [...p.projects.filter((x) => x.id !== project_id), { id: project_id, name: "Website relaunch" }]; },
  delete: (p) => { store.prompts = store.prompts.filter((x) => x !== p); },
  owner: (p, { owner = "", keep_access }) => { if (keep_access) p.shared_with = [...(p.shared_with ?? []), p.owner]; p.owner = owner; p.owner_left = false; },
  people: (p, { scope, personas = [] }) => { p.scope = scope ?? p.scope; p.personas = personas; if (scope !== "personal") p.status = "approved"; },
  off: (p) => { p.enabled = false; },
  on: (p) => { p.enabled = true; },
  outdated: (p) => { p.status = "deprecated"; },
  replace: (p, { by }) => { const other = find(by); p.status = "superseded"; p.replacement = other && { id: other.id, name: other.name, display_name: other.display_name }; },
  again: (p) => { p.status = "approved"; p.replacement = undefined; },
  approve: (p) => { if (p.status !== "draft") return "It is already approved."; p.status = "approved"; return undefined; },
};

/** Whether an action puts a text in use as approved, which needs the version that was read. */
const approves = (p: MockPrompt, action: string, { scope }: Args) => action === "approve" || action === "again" || (action === "people" && (p.status === "draft" || p.scope === "personal") && scope !== "personal");

/** Why the version that was read is not enough for an action. */
function unread(p: MockPrompt, action: string, args: Args, alone: boolean): string | undefined {
  const read = args.versions?.[p.id];
  if (action === "people" && approves(p, action, args) && !alone) return p.status === "draft" ? "It is a draft. Review it first." : "Only the owner has access. Review it first.";
  return (read ? read !== p.base_version : approves(p, action, args)) ? "It has been changed since you opened it." : undefined;
}

async function answerBulk(request: Request) {
  const { action, ids, args = {} } = (await request.json()) as { action: string; ids: string[]; args?: Args };
  const alone = ids.length === 1;
  const only = alone ? find(ids[0]) : undefined;
  if (only && unread(only, action, args, true)) return changedBy("lisa.chang@example.com");
  const was = store.prompts.map(keep);
  const done = bulkAnswer({ action, ids }, (id) => {
    const p = find(id);
    if (!p) return "This automation no longer exists.";
    if (action !== "project" && !canChange(p)) return whyNot(p);
    const old = unread(p, action, args, alone);
    if (old) return old;
    const no = DOES[action]?.(p, args);
    bump(p);
    return no || undefined;
  });
  if (action === "delete" || action === "project") return done;
  const body = (await done.json()) as object;
  return HttpResponse.json({ ...body, undo: mockUndo(() => { store.prompts = was; }) });
}

const NAME = /^[a-z0-9][a-z0-9_-]*$/;
function nameTaken({ name, id, admin, scope }: { name: string; id: string; admin: boolean; scope: string }): string {
  if (!NAME.test(name)) return "Use small letters, numbers, - and _.";
  const others = store.prompts.filter((p) => p.id !== id && p.name === name);
  if (admin && scope !== "personal") return others.some(mockInLibrary) ? "The library has a prompt with this name." : "";
  return others.some((p) => p.owner === ME) ? "You have a prompt with this name." : "";
}

const answerName = (request: Request, admin: boolean) => {
  const q = new URL(request.url).searchParams;
  const reason = nameTaken({ name: q.get("name") ?? "", id: q.get("id") ?? "", admin, scope: q.get("scope") ?? "" });
  return HttpResponse.json(reason ? { available: false, reason } : { available: true });
};

const FIELDS = ["name", "display_name", "description", "category", "tags", "collection_id", "scope", "personas", "owner", "enabled", "arguments", "content"] as const;

function refused(fields: PromptFields, id: string, admin: boolean) {
  const taken = fields.name ? nameTaken({ name: fields.name, id, admin, scope: fields.scope ?? "personal" }) : "";
  if (taken) return problem(409, taken, { field: "name" });
  if (fields.content !== undefined && fields.content.trim() === "") return problem(400, "Enter the prompt text.", { field: "content" });
  return undefined;
}

async function create(request: Request, admin: boolean) {
  const fields = (await request.json()) as PromptFields;
  const no = refused(fields, "", admin);
  if (no) return no;
  const { note: _note, approve_text: _approve, keep_access: _keep, ...rest } = fields;
  const p = mockAddPrompt({ ...rest, status: fields.scope && fields.scope !== "personal" ? "approved" : "draft", owner: fields.owner ?? ME });
  return HttpResponse.json(mockPromptDetail(p), { status: 201 });
}

/** A new text of the library waits until somebody else approves it. */
function newText(p: MockPrompt, fields: PromptFields): { pending_version?: number; waits?: string[] } {
  const content = fields.content ?? p.content;
  const values = fields.arguments ?? p.arguments;
  if (content === p.content && JSON.stringify(values) === JSON.stringify(p.arguments)) return {};
  const version = Math.max(...p.versions.map((v) => v.version)) + 1;
  const waits = mockInLibrary(p) && !fields.approve_text;
  p.versions = [{ version, state: waits ? "waiting" : "in_use", author: ME, created_at: new Date().toISOString(), note: fields.note || undefined, readable: true, content, arguments: values }, ...p.versions.map((v) => (v.state === "in_use" && !waits ? { ...v, state: "earlier" as const } : v))];
  if (!waits) { Object.assign(p, { content, arguments: values, version, waiting: undefined }); if (p.request?.kind === "text") p.request = undefined; return {}; }
  p.waiting = { version, author: ME, created_at: new Date().toISOString(), note: fields.note, content, arguments: values };
  p.request = { kind: "text", asked_by: ME, asked_at: new Date().toISOString(), version };
  return { pending_version: version, waits: ["text"] };
}

async function change(request: Request, id: string, admin: boolean) {
  const p = find(id);
  if (!p) return notThere();
  if (!canChange(p)) return problem(403, whyNot(p));
  const fields = (await request.json()) as PromptFields;
  const no = stale(request, p.base_version, "lisa.chang@example.com") ?? refused(fields, id, admin);
  if (no) return no;
  const more = newText(p, fields);
  FIELDS.filter((k) => k !== "content" && k !== "arguments" && fields[k] !== undefined).forEach((k) => Object.assign(p, { [k]: fields[k] }));
  bump(p);
  return HttpResponse.json({ ...mockPromptDetail(p), ...more });
}

const detail = (id: unknown, admin: boolean) => {
  const p = find(id);
  return p && (admin || mockIsAdmin() || mockIsMine(p) || mockInLibrary(p)) ? HttpResponse.json(mockPromptDetail(p)) : notThere();
};

const remove = (id: unknown) => {
  const p = find(id);
  if (!p) return notThere();
  if (!canChange(p)) return problem(403, whyNot(p));
  store.prompts = store.prompts.filter((x) => x !== p);
  return new HttpResponse(null, { status: 204 });
};

const DECIDED = "urn:mcp-data-platform:problem:already-decided";
const decidedBefore = () => problem(409, "Marcus Johnson answered this request.", { type: DECIDED, changed_by: "marcus.johnson@example.com", changed_at: ago(0), approved: true });

async function decide(request: Request, id: unknown) {
  const p = find(id);
  const { approve, reason, version } = (await request.json()) as { approve: boolean; reason?: string; version?: number };
  if (!p) return notThere();
  if (!p.request) return decidedBefore();
  const no = stale(request, p.base_version, "lisa.chang@example.com");
  if (no) return no;
  if (!approve && !reason?.trim()) return problem(400, "Say why, so that the owner can fix it.", { field: "reason" });
  if (approve && p.request.name_taken) return problem(409, "The library has a prompt with this name. Change the name first.", { field: "name" });
  const by = { by: ME, at: new Date().toISOString() };
  if (version) {
    const of = p.versions.find((v) => v.version === version);
    if (of) Object.assign(of, approve ? { state: "in_use", approved_by: by.by, approved_at: by.at, readable: true } : { state: "refused", refused_by: by.by, refused_at: by.at, refusal: reason });
    if (approve && p.waiting) Object.assign(p, { content: p.waiting.content, arguments: p.waiting.arguments, version });
    p.waiting = undefined;
  } else if (approve) Object.assign(p, { scope: p.request.kind === "everyone" ? "global" : "persona", personas: p.request.personas ?? [], status: "approved" });
  if (!approve) p.refusal = { ...by, reason: reason ?? "" };
  p.request = undefined;
  bump(p);
  return HttpResponse.json(mockPromptDetail(p));
}

const groupOf = (id: unknown) => store.collections.find((c) => c.id === id);
const counted = (c: PromptGroup): PromptGroup => ({ ...c, prompt_count: store.prompts.filter((p) => p.collection_id === c.id && (mockIsMine(p) || mockInLibrary(p))).length });
const groupNameTaken = (name: string, id = "") => store.collections.some((c) => c.id !== id && c.name.toLowerCase() === name.trim().toLowerCase());
const SAME_NAME = "There is a collection with this name. Choose another name.";

const groupHandlers = [
  http.get(GROUPS, () => HttpResponse.json({ data: [...store.collections].sort((a, b) => compareNames(a.name, b.name)).map(counted), total: store.collections.length })),
  http.get(`${GROUPS}/name-available`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    return HttpResponse.json(groupNameTaken(q.get("name") ?? "", q.get("id") ?? "") ? { available: false, reason: SAME_NAME } : { available: true });
  }),
  http.post(GROUPS, async ({ request }) => {
    const { name, description } = (await request.json()) as PromptGroup;
    if (groupNameTaken(name)) return problem(409, "Someone made a collection with this name a moment ago. Choose another name.", { field: "name" });
    const made: PromptGroup = { id: `pcol-${store.collections.length + 100}`, name, description, created_by: ME, prompt_count: 0, base_version: "1" };
    store.collections.push(made);
    return HttpResponse.json(made, { status: 201 });
  }),
  http.put(`${GROUPS}/:id`, async ({ params, request }) => {
    const c = groupOf(params.id);
    if (!c) return problem(404, "This collection was not found.");
    const no = stale(request, c.base_version, "lisa.chang@example.com");
    if (no) return no;
    const { name, description } = (await request.json()) as PromptGroup;
    if (groupNameTaken(name, c.id)) return problem(409, SAME_NAME, { field: "name" });
    Object.assign(c, { name, description, base_version: String(Number(c.base_version) + 1) });
    return HttpResponse.json(counted(c));
  }),
  http.delete(`${GROUPS}/:id`, ({ params }) => {
    store.collections = store.collections.filter((c) => c.id !== params.id);
    store.prompts.filter((p) => p.collection_id === params.id).forEach((p) => { p.collection_id = undefined; });
    return HttpResponse.json({ status: "deleted" });
  }),
];

const history = [
  http.get(`${PORTAL}/:id/history`, ({ params }) => {
    const p = find(params.id);
    if (!p) return notThere();
    if (!mockPromptDetail(p).can.history) return problem(403, "Only the owner can view the versions of this prompt.");
    return HttpResponse.json({ items: p.versions.map(({ content: _c, arguments: _a, ...v }) => v) });
  }),
  http.get(`${PORTAL}/:id/history/:version`, ({ params }) => {
    const v = find(params.id)?.versions.find((x) => x.version === Number(params.version));
    return v?.readable ? HttpResponse.json(v) : problem(403, "The text can be read after approval.");
  }),
  http.post(`${PORTAL}/:id/history/:version/use`, ({ params, request }) => {
    const p = find(params.id);
    const v = p?.versions.find((x) => x.version === Number(params.version));
    if (!p || !v) return notThere();
    const no = stale(request, p.base_version, "lisa.chang@example.com");
    if (no) return no;
    const more = newText(p, { content: v.content, arguments: v.arguments, note: `The text of version ${v.version} again` });
    bump(p);
    return HttpResponse.json({ ...mockPromptDetail(p), ...more });
  }),
];

const offers = [
  http.post(`${PORTAL}/:id/offer`, async ({ params, request }) => {
    const p = find(params.id);
    if (!p) return notThere();
    const { scope, personas, message } = (await request.json()) as { scope: string; personas: string[]; message: string };
    p.request = { kind: scope === "global" ? "everyone" : "personas", personas, message, asked_by: ME, asked_at: new Date().toISOString() };
    p.refusal = undefined;
    return HttpResponse.json(mockPromptDetail(p));
  }),
  http.delete(`${PORTAL}/:id/offer`, ({ params }) => {
    const p = find(params.id);
    if (!p) return notThere();
    if (!p.request) return decidedBefore();
    p.request = undefined;
    return HttpResponse.json(mockPromptDetail(p));
  }),
];

export const promptHandlers = [
  ...groupHandlers,
  ...promptFileHandlers,
  http.get(`${PORTAL}/list`, ({ request }) => answerList(request, false)),
  http.get(`${ADMIN}/list`, ({ request }) => answerList(request, true)),
  http.get(`${PORTAL}/name-available`, ({ request }) => answerName(request, false)),
  http.get(`${ADMIN}/name-available`, ({ request }) => answerName(request, true)),
  http.post(`${PORTAL}/bulk`, ({ request }) => answerBulk(request)),
  http.post(`${ADMIN}/bulk`, ({ request }) => answerBulk(request)),
  http.post(`${PORTAL}/create`, ({ request }) => create(request, false)),
  http.post(`${ADMIN}/create`, ({ request }) => create(request, true)),
  http.get(`${PORTAL}/:id/detail`, ({ params }) => detail(params.id, false)),
  http.get(`${ADMIN}/:id/detail`, ({ params }) => detail(params.id, true)),
  ...history,
  ...offers,
  http.post(`${ADMIN}/:id/decide`, ({ params, request }) => decide(request, params.id)),
  http.patch(`${PORTAL}/:id`, ({ params, request }) => change(request, String(params.id), false)),
  http.patch(`${ADMIN}/:id`, ({ params, request }) => change(request, String(params.id), true)),
  http.delete(`${PORTAL}/:id`, ({ params }) => remove(params.id)),
  http.delete(`${ADMIN}/:id`, ({ params }) => remove(params.id)),
];
