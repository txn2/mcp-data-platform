import { delay, http, HttpResponse } from "msw";

import type { SiteRequest } from "@/api/sites/site";
import type { SiteGroup, SiteRow } from "@/api/sites/siteList";
import { drawing } from "../../data/siteFilesOf";
import { addSite, canOpen, changed, DAVID, dropSite, environment, envOf, findSite, isAdmin, makeSite, manages, ME, moveTo, openEnvironments, owns, PAGES, releaseOf, remember, sites, type MockSite } from "../../data/siteStore";
import { mockDirectoryUsers } from "../../data/users";
import { mockList, type MockList } from "../../serverList";
import { problem, stale } from "../answers";
import { mockUndo } from "../shared";
import { addressesFor, done, forSite, nameFrom, NOT_THERE, rowOf, search, siteFacts, SITES_BASE, siteView } from "./about";

// The list of sites, a new one, and the site itself (#3378, #3380).

const nameOf = (email: string) => {
  const u = mockDirectoryUsers.find((d) => d.email === email);
  return u ? `${u.first_name} ${u.last_name}` : email;
};
const RANK = ["new", "branch", "not_live", "behind", "redirect", "offline", "domain"];
const rank = (r: SiteRow) => (r.status[0] ? RANK.indexOf(r.status[0].kind) + 1 : 0);
const attention = (r: SiteRow) => r.status.some((n) => n.kind === "domain" || n.kind === "offline");

const LIST: MockList<SiteRow> = {
  named: (r) => r.name,
  text: (r) => [r.description, ...(r.own_addresses ?? [])],
  owners: (r) => [{ address: r.owner_email, name: nameOf(r.owner_email) }],
  filters: {
    attention: (r) => [attention(r) ? "yes" : "no"], open_to: (r) => [r.open_to], owner: (r) => [r.owner_email], project: (r) => (r.projects.length ? r.projects.map((p) => p.id) : ["none"]), status: (r) => (r.status.length ? r.status.map((n) => n.kind) : ["up_to_date"]),
  },
  labels: { project: (id) => sites.flatMap((s) => s.projects).find((p) => p.id === id)?.name ?? (id === "none" ? "No project" : id) },
  sorts: {
    name: (a, b) => a.name.localeCompare(b.name), status: (a, b) => rank(b) - rank(a) || a.name.localeCompare(b.name), address: (a, b) => a.address.localeCompare(b.address), open_to: (a, b) => a.open_to.localeCompare(b.open_to),
    requests: (a, b) => (a.requests_24h ?? 0) - (b.requests_24h ?? 0), owner: (a, b) => nameOf(a.owner_email).localeCompare(nameOf(b.owner_email)),
  },
  order: (a, b) => a.name.localeCompare(b.name),
};

function groupsOf(rows: SiteRow[]): SiteGroup[] {
  const projects = [...new Map(rows.flatMap((r) => r.projects).map((p) => [p.id, p])).values()].sort((a, b) => a.name.localeCompare(b.name));
  const group = (id: string, name: string, items: SiteRow[]): SiteGroup => ({ project_id: id, project: name, total: items.length, items: items.slice(0, 10) });
  const alone = rows.filter((r) => r.projects.length === 0);
  return [...projects.map((p) => group(p.id, p.name, rows.filter((r) => r.projects.some((x) => x.id === p.id)))), ...(alone.length ? [group("", "", alone)] : [])];
}

function listed(): SiteRow[] {
  if (mode() === "empty") return [];
  const rows = sites.filter((s) => canOpen(s) && s.name !== "ab").map(rowOf);
  return mode() === "many" ? Array.from({ length: 200 }, (_, i) => rows[i] ?? { ...rows[i % rows.length]!, id: `many-${i}`, name: `store-${i}`, own_addresses: [] }) : rows;
}

async function answerList(request: Request) {
  if (mode() === "many") await delay(400);
  const q = search(request);
  const rows = listed().filter((r) => q.getAll("attr").every((a) => r.attributes.some((x) => a.startsWith(`${x.filter}:`) && x.values.some((v) => a.endsWith(v)))));
  const more = { need_attention: rows.filter(attention).length, pages_domain: noDomain() ? "" : PAGES, can_create: isAdmin(), admin: isAdmin(), removed_filters: [] };
  const answer = mockList(request, rows, LIST, more);
  if (q.get("group") !== "project" || !answer.ok) return answer;
  const body = (await answer.json()) as Record<string, unknown>;
  const all = new URL(request.url);
  all.searchParams.set("per_page", "999");
  all.searchParams.delete("page");
  const { items } = (await mockList(new Request(all), rows, LIST).json()) as { items: SiteRow[] };
  return HttpResponse.json({ ...body, groups: groupsOf(items) });
}

/**
 * localStorage["mock-sites"] = "no-domain" is a server where sites have no address of their own, "empty" one without
 * sites, and "many" one with 200, whose list takes a while to answer.
 */
const mode = () => globalThis.localStorage?.getItem("mock-sites");
const noDomain = () => mode() === "no-domain";

/** The list the pages of other sections still read. */
function oldList(request: Request) {
  const q = search(request);
  const words = (q.get("q") ?? "").toLowerCase();
  const found = sites.filter((s) => canOpen(s) && `${s.name} ${s.description}`.toLowerCase().includes(words)).map(siteView);
  const [from, n] = [Number(q.get("offset") ?? 0), Number(q.get("limit") ?? 500)];
  const limits = { max_release_files: 20_000, max_file_bytes: 64 << 20, max_release_bytes: 2 ** 31, crawl_max_pages: 10_000, crawl_max_bytes: 5 * 2 ** 30 };
  return HttpResponse.json({ sites: found.slice(from, from + n), total: found.length, pages_domain: PAGES, limits, can_create: isAdmin(), admin: isAdmin() });
}

const change = (s: MockSite, sent: { description?: string; owner_email?: string; keep_previous_owner?: boolean }) => {
  if (sent.description !== undefined) s.description = sent.description;
  if (sent.owner_email && sent.owner_email !== s.owner) {
    const before = s.owner;
    s.owner = sent.owner_email;
    s.grants = s.grants.filter((g) => g.id !== s.owner);
    if (sent.keep_previous_owner) s.grants.push({ kind: "person", id: before, level: "manage", environments: s.environments.map((e) => e.name), by: ME, at: new Date().toISOString() });
  }
  s.version += 1;
};

function carryOut(s: MockSite, r: SiteRequest) {
  const env = envOf(s, r.environment);
  if (r.kind === "promote" && env) moveTo(s, env.name, r.release!, "promote");
  if (r.kind === "redirect" && env) { Object.assign(env, { status: "redirect", redirectTo: r.redirect_to, keepPath: r.keep_path }); changed(env); }
  const domain = s.domains.find((d) => d.hostname === r.domain);
  if (r.kind === "public_domain" && domain) Object.assign(domain, { public: true, request: undefined });
  s.requests = s.requests.filter((x) => x.id !== r.id);
}

/** What another site can be started from. */
const startsOf = (s: MockSite) => [...s.environments].reverse().filter((e) => e.release > 0).map((e) => ({ environment: e.name, release: e.release, files: Object.keys(releaseOf(s, e.release)?.files ?? {}).length }));

async function copySite(s: MockSite, request: Request) {
  const b = (await request.json()) as { name: string; description: string; from?: string };
  const { name, refusal } = nameFrom(b.name);
  if (refusal) return problem(422, refusal);
  const from = startsOf(s).find((x) => x.environment === b.from) ?? startsOf(s)[0];
  const made = makeSite({ name, description: b.description, envs: [environment("dev", from ? 1 : 0), environment("prod", 0)], folders: s.folders.map((f) => ({ ...f })), createdAt: new Date().toISOString(), releases: [] });
  if (from) made.releases.push({ number: 1, files: releaseOf(s, from.release)!.files, note: `Copied from ${from.environment} of ${s.name}`, by: ME, at: new Date().toISOString(), origin: { kind: "site", name: s.name, release: from.release } });
  addSite(made);
  return HttpResponse.json({ ...siteView(made), release: made.releases.length, files: from?.files ?? 0 }, { status: 201 });
}

/** Whom to ask, and nothing else. */
const toldOnly = (s: MockSite) => ({
  ...siteView(s), id: "", description: "", main_environment: "", created_by: "", created_at: "", address: "", more_domains: 0, address_note: "", domains: [], applications: [], branch: undefined, environment_name_room: 0,
});

const refusedAt = (s: MockSite, id: string) => s.requests.find((r) => r.id === id);

export const siteListHandlers = [
  http.get(`${SITES_BASE}/list`, ({ request }) => answerList(request)),
  http.get(SITES_BASE, ({ request }) => oldList(request)),
  http.post(`${SITES_BASE}/check-name`, async ({ request }) => {
    const { name: input } = (await request.json()) as { name: string };
    const { name, refusal } = nameFrom(input);
    return HttpResponse.json({ input, name, addresses: name && !noDomain() ? addressesFor(name) : {}, environment_name_room: 61 - name.length, refusal });
  }),
  http.post(SITES_BASE, async ({ request }) => {
    const b = (await request.json()) as { name: string; description: string };
    const { name, refusal } = nameFrom(b.name);
    if (refusal) return problem(422, refusal);
    const made = makeSite({ name, description: b.description, envs: [environment("dev", 0), environment("prod", 0)], createdAt: new Date().toISOString() });
    addSite(made);
    return HttpResponse.json(siteView(made), { status: 201 });
  }),
  http.get(`${SITES_BASE}/:site/copies/plan`, forSite("manage", (s) => HttpResponse.json({ from: startsOf(s), folders: { content: s.folders.filter((f) => f.content).length, media: s.folders.filter((f) => !f.content).length, own: s.environments.flatMap((e) => e.own).length } }))),
  http.post(`${SITES_BASE}/:site/copies`, forSite("manage", copySite)),
  // Somebody who can open nothing of a site is still told whose it is.
  http.get(`${SITES_BASE}/:site`, ({ params }) => {
    const s = findSite(params.site);
    if (!s) return problem(404, NOT_THERE);
    return HttpResponse.json(canOpen(s) ? siteView(s) : toldOnly(s));
  }),
  http.get(`${SITES_BASE}/:site/facts`, forSite("open", (s) => HttpResponse.json(siteFacts(s)))),
  http.patch(`${SITES_BASE}/:site`, forSite("own", async (s, request) => {
    const old = stale(request, s.version, DAVID);
    if (old) return old;
    const back = remember(s);
    change(s, (await request.json()) as Parameters<typeof change>[1]);
    return HttpResponse.json({ ...siteView(s), version: String(s.version), ...(owns(s) && { undo: mockUndo(back) }) });
  })),
  http.delete(`${SITES_BASE}/:site`, forSite("open", (s) => {
    if (!isAdmin()) return problem(403, "Only administrators can delete a site.");
    dropSite(s);
    return done();
  })),
  http.get(`${SITES_BASE}/:site/environments/:name/tile`, forSite("open", (s, _r, { name }) => {
    const e = openEnvironments(s).find((x) => x.name === name);
    if (!e || !e.release || e.drawFailure) return problem(404, "there is no picture yet");
    return new HttpResponse(drawing(s.name.length + (e.release % 2)), { headers: { "Content-Type": "image/svg+xml" } });
  })),
  http.post(`${SITES_BASE}/:site/environments/:name/tile`, forSite("manage", (s, _r, { name }) => {
    const e = envOf(s, name!);
    if (!e?.release) return problem(422, "This environment is not online with a release, so there is no page to show.");
    e.drawAsked = true;
    delete e.drawFailure;
    setTimeout(() => {
      e.drawAsked = false;
      e.drawnAt = new Date().toISOString();
    }, 1500);
    return new HttpResponse(null, { status: 204 });
  })),
  http.get(`${SITES_BASE}/:site/requests`, forSite("open", (s) => HttpResponse.json({ items: manages(s) ? s.requests.filter((r) => !r.hidden) : [] }))),
  http.post(`${SITES_BASE}/:site/requests/:id/carry-out`, forSite("manage", (s, _r, { id }) => {
    const r = refusedAt(s, id!);
    if (!r) return problem(404, "there is no such request");
    if (r.status !== "approved") return problem(422, "An administrator has not approved it yet.");
    carryOut(s, r);
    return HttpResponse.json({ ...r, status: "approved" });
  })),
  ...[true, false].map((hidden) => http[hidden ? "put" : "delete"](`${SITES_BASE}/:site/requests/:id/hidden`, forSite("manage", (s, _r, { id }) => {
    const r = refusedAt(s, id!);
    if (r) r.hidden = hidden;
    return done();
  }))),
  http.post(`${SITES_BASE}/:site/branch/close`, forSite("manage", (s) => {
    if (!s.branch || s.branch.status !== "open") return problem(422, "This branch is not open.");
    Object.assign(s.branch, { status: "closed", ended_by: ME, ended_at: new Date().toISOString() });
    return HttpResponse.json({ branch: s.name, original: s.branch.original, status: "closed" });
  })),
  // The approvals of the portal answer what is about something else.
  http.post("/api/v1/portal/approvals/:id/decide", async ({ params, request }) => {
    const s = sites.find((x) => x.requests.some((r) => r.id === params.id));
    const r = s?.requests.find((x) => x.id === params.id);
    if (!s || !r) return undefined;
    const { decision, comment } = (await request.clone().json()) as { decision: string; comment?: string };
    Object.assign(r, { status: decision === "approve" ? "approved" : "denied", decided_by: ME, decided_at: new Date().toISOString(), comment });
    return HttpResponse.json({ id: r.id, status: r.status });
  }),
];
