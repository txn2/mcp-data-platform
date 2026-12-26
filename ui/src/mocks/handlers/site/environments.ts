import { http, HttpResponse } from "msw";

import type { EnvironmentChange } from "@/api/sites/environments";
import { changesOf } from "../../data/siteFilesOf";
import { addressOf, changed, environment, envOf, event, isAdmin, ME, moveTo, nextId, releaseOf, remember, type MockEnvironment, type MockSite } from "../../data/siteStore";
import { problem, stale } from "../answers";
import { mockUndo } from "../shared";
import { forSite, search, SITES_BASE, siteView } from "./about";

// The environments of a site: their settings, what is online in them, and
// going back (#3381, #3382, #3384).

const waitsFor = (e: MockEnvironment) => e.requiresApproval && !isAdmin();

function ask(s: MockSite, request: Omit<MockSite["requests"][number], "id" | "status" | "requested_by" | "requested_at">) {
  const made = { ...request, id: nextId("apr"), status: "pending" as const, requested_by: ME, requested_at: new Date().toISOString() };
  s.requests.push(made);
  return { status: "awaiting_approval", approval: { id: made.id } };
}

const FIELDS: [keyof EnvironmentChange, keyof MockEnvironment][] = [["message", "message"], ["back_at", "backAt"], ["redirect_to", "redirectTo"], ["keep_path", "keepPath"], ["internal_view", "internal"], ["access", "access"], ["who_may_release", "mayRelease"], ["requires_approval", "requiresApproval"], ["shared_cache_seconds", "cache"]];

function setFields(e: MockEnvironment, b: EnvironmentChange) {
  FIELDS.filter(([from]) => b[from] !== undefined).forEach(([from, to]) => Object.assign(e, { [to]: b[from] }));
  if (b.status) Object.assign(e, { status: b.status, ...(b.status === "online" && { message: undefined, backAt: undefined, redirectTo: undefined }) });
  if (b.keep_releases !== undefined) Object.assign(e, { keepDefault: b.keep_releases === "default", keep: b.keep_releases === "default" ? 50 : Number(b.keep_releases) });
}

function setFolders(e: MockEnvironment, media: NonNullable<EnvironmentChange["media"]>) {
  e.own = [...e.own.filter((o) => !media.some((m) => m.prefix === o.prefix)), ...media.filter((m) => m.scope).map((m) => ({ prefix: m.prefix, scope: m.scope!, scope_id: m.scope_id ?? "", folder: m.folder ?? "", content: m.content ?? false }))];
}

function place(s: MockSite, e: MockEnvironment, after: string) {
  const rest = s.environments.filter((x) => x !== e);
  const i = rest.findIndex((x) => x.name === after) + 1;
  s.environments = [...rest.slice(0, i), e, ...rest.slice(i)];
}

function rename(s: MockSite, e: MockEnvironment, to: string) {
  const from = e.name;
  e.name = to;
  if (s.main === from) s.main = to;
  s.domains.filter((d) => d.environment === from).forEach((d) => (d.environment = to));
  s.grants.forEach((g) => (g.environments = g.environments.map((n) => (n === from ? to : n))));
}

const EVENTS: [keyof EnvironmentChange, "settings" | "access" | "online", string][] = [["status", "online", ""], ["internal_view", "access", "internal_view"], ["rename_to", "settings", "rename"], ["who_may_release", "settings", "who_may_release"], ["keep_releases", "settings", "keep_releases"], ["shared_cache_seconds", "settings", "shared_cache_seconds"], ["access", "settings", "access"], ["media", "settings", "folders"]];
function tell(s: MockSite, name: string, b: EnvironmentChange) {
  EVENTS.filter(([key]) => b[key] !== undefined).forEach(([key, kind, action]) => {
    const detail = kind === "online" ? (b.redirect_to ?? b.message) : String(b[key]);
    s.events.push(event(0, kind, action || b.status!, { environments: [name], detail: key === "media" ? b.media!.map((m) => m.prefix).join(", ") : detail }));
  });
}

function refusedName(s: MockSite, name: string) {
  if (s.environments.some((e) => e.name === name)) return problem(422, `The site already has an environment called ${name}.`);
  return s.environments.length >= 10 ? problem(422, "A site can have up to 10 environments.") : undefined;
}

const answer = (s: MockSite, e: MockEnvironment, back?: () => void, more: object = {}) =>
  HttpResponse.json({ site: siteView(s), status: "done", version: String(e.version), site_version: String(s.version), ...(back && { undo: mockUndo(back) }), ...more });

const moved = (s: MockSite, env: string, status: string, back?: () => void) => HttpResponse.json({ environment: env, release: envOf(s, env)!.release, address: addressOf(s, env), status, ...(back && { undo: mockUndo(back) }) });

export const siteEnvironmentHandlers = [
  http.put(`${SITES_BASE}/:site/environments/:name`, forSite("manage", async (s, request, { name }) => {
    const b = (await request.json()) as EnvironmentChange;
    const e = envOf(s, name);
    const back = remember(s);
    if (!e) {
      const refused = refusedName(s, name!);
      if (refused) return refused;
      const made = environment(name!, 0);
      place(s, made, b.after ?? "dev");
      s.events.push(event(0, "settings", "environment_added", { environments: [name!] }));
      return answer(s, made, back);
    }
    const old = stale(request, e.version, ME);
    if (old) return old;
    if (b.status === "redirect" && waitsFor(e)) return answer(s, e, undefined, ask(s, { kind: "redirect", environment: e.name, redirect_to: b.redirect_to, keep_path: b.keep_path, reason: b.reason }));
    if (b.media && waitsFor(e)) return answer(s, e, undefined, ask(s, { kind: "folder", environment: e.name, folders: b.media.map((m) => `${m.prefix} shows ${m.folder ?? "the folder of the site"}`) }));
    if (b.rename_to) {
      const refused = refusedName(s, b.rename_to);
      if (refused) return refused;
      rename(s, e, b.rename_to);
    }
    if (b.after) place(s, e, b.after);
    if (b.media) setFolders(e, b.media);
    setFields(e, b);
    changed(e);
    tell(s, e.name, b);
    return answer(s, e, back);
  })),
  http.delete(`${SITES_BASE}/:site/environments/:name`, forSite("manage", (s, _r, { name }) => {
    const e = envOf(s, name);
    if (!e) return problem(404, "there is no such environment");
    if (s.domains.some((d) => d.environment === name)) return problem(422, "Remove its domains first, or move them to another environment.");
    if (s.main === name) return problem(422, "The main address of the site opens it. Choose another environment for the main address first.");
    s.environments = s.environments.filter((x) => x !== e);
    s.events.push(event(0, "settings", "environment_removed", { environments: [name!], removed: true }));
    return HttpResponse.json(siteView(s));
  })),
  http.put(`${SITES_BASE}/:site/main-environment`, forSite("own", async (s, request) => {
    s.main = ((await request.json()) as { environment: string }).environment;
    s.events.push(event(0, "settings", "main_address", { environments: s.main ? [s.main] : [] }));
    return HttpResponse.json(siteView(s));
  })),
  http.post(`${SITES_BASE}/:site/promote`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { from: string; to: string; release: number; reason?: string };
    const e = envOf(s, b.to);
    if (!e || !releaseOf(s, b.release)) return problem(422, "This release cannot be put there.");
    if (waitsFor(e)) return HttpResponse.json({ environment: b.to, release: e.release, ...ask(s, { kind: "promote", environment: b.to, release: b.release, reason: b.reason }) });
    const back = e.release ? remember(s) : undefined;
    moveTo(s, b.to, b.release, "promote");
    return moved(s, b.to, "promoted", back);
  })),
  http.post(`${SITES_BASE}/:site/rollback`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as { environment: string; release: number };
    if (!envOf(s, b.environment) || !releaseOf(s, b.release)) return problem(422, "This release is not kept any more.");
    const back = remember(s);
    moveTo(s, b.environment, b.release, "rollback");
    return moved(s, b.environment, "rolled_back", back);
  })),
  http.get(`${SITES_BASE}/:site/environments/:name/earlier`, forSite("manage", (s, request, { name }) => {
    const e = envOf(s, name);
    if (!e) return problem(404, "there is no such environment");
    const [offset, limit] = [Number(search(request).get("offset") ?? 0), Number(search(request).get("limit") ?? 5)];
    const now = releaseOf(s, e.release);
    const was = [...new Set(s.moves.filter((m) => m.environment === name && m.to !== e.release).reverse().map((m) => m.to))].map((n) => releaseOf(s, n)!);
    const items = was.filter((r) => !r.deleted).map((r, i) => ({
      number: r.number, note: r.note, created_by: r.by, created_at: r.at, by_agent: r.byAgent, files: Object.keys(r.files).length, bytes: Object.values(r.files).reduce((n, f) => n + f.size, 0), served_at: s.moves.filter((m) => m.environment === name && m.to === r.number).pop()!.at,
      files_back: changesOf(now?.files ?? {}, r.files).length, default: i === 0,
    }));
    return HttpResponse.json({ items: items.slice(offset, offset + limit), total: items.length, deleted: was.filter((r) => r.deleted).length, keeps: e.keep });
  })),
];
