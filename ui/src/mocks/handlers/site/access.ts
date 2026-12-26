import { http, HttpResponse } from "msw";

import type { AccessEntry, AccessTarget, AccessWay, SiteLevel } from "@/api/sites/access";
import { ago, event, ME, owns, remember, type MockGrant, type MockSite } from "../../data/siteStore";
import { mockDirectoryUsers } from "../../data/users";
import { mockList, type MockList } from "../../serverList";
import { problem } from "../answers";
import { mockUndo } from "../shared";
import { forSite, search, SITES_BASE } from "./about";

// Who can open a site, and sharing it (#3387, #3396).

const TEAM: Record<string, { email: string; role: string }[]> = { prj_acme: [{ email: ME, role: "lead" }, { email: "priya.patel@example.com", role: "member" }, { email: "amanda.lee@example.com", role: "viewer" }] };
const known = (email: string) => mockDirectoryUsers.some((u) => u.email.toLowerCase() === email.toLowerCase());
const outside = (email: string) => !/@example\.com$/i.test(email);
const names = (s: MockSite) => s.environments.map((e) => e.name);

function entryOf(s: MockSite, g: MockGrant): AccessEntry {
  const base = { kind: g.kind, level: g.level, environments: g.level === "manage" ? names(s) : g.environments, granted_by: g.by, granted_at: g.at };
  if (g.kind === "persona") return { ...base, persona: g.id, people: 14 };
  if (g.kind === "team") return { ...base, project_id: g.id, project_name: s.projects.find((p) => p.id === g.id)?.name, people: TEAM[g.id]?.length ?? 6 };
  return { ...base, email: g.id, external: g.external, closed: g.closed, not_signed_in: g.notSignedIn };
}

function entries(s: MockSite): AccessEntry[] {
  const inside = s.environments.filter((e) => e.internal).map((e) => e.name);
  const all: AccessEntry[] = [
    { kind: "owner", level: "manage", environments: names(s), email: s.owner },
    ...(inside.length ? [{ kind: "organization" as const, level: "view" as const, environments: inside, people: 212 }] : []),
    ...s.grants.map((g) => entryOf(s, g)),
  ];
  return all.map((e) => ({ ...e, also: e.email ? waysOf(s, e.email).filter((w) => w.kind !== e.kind) : undefined }));
}

/** Every way one person can open the site. */
function waysOf(s: MockSite, email: string): AccessWay[] {
  const inside = s.environments.filter((e) => e.internal).map((e) => e.name);
  return [
    ...(s.owner === email ? [{ kind: "owner" as const, level: "manage" as const, environments: names(s) }] : []),
    ...s.grants.filter((g) => g.kind === "person" && g.id === email).map((g) => ({ kind: "person" as const, level: g.level, environments: entryOf(s, g).environments })),
    ...s.grants.filter((g) => g.kind === "team" && TEAM[g.id]?.some((p) => p.email === email)).map((g) => ({ kind: "team" as const, level: g.level, environments: entryOf(s, g).environments, project_id: g.id, project_name: s.projects.find((p) => p.id === g.id)?.name, role: TEAM[g.id]!.find((p) => p.email === email)!.role })),
    ...(inside.length && known(email) ? [{ kind: "organization" as const, level: "view" as const, environments: inside }] : []),
  ];
}

const ORDER = ["owner", "administrator", "organization", "team", "persona", "person"];
const rank = (e: AccessEntry) => (e.kind === "owner" ? 0 : e.level === "manage" ? 1 : ORDER.indexOf(e.kind) + 1);
const nameOf = (e: AccessEntry) => e.email ?? e.persona ?? e.project_name ?? "";
const LIST: MockList<AccessEntry> = {
  text: (e) => [nameOf(e), mockDirectoryUsers.filter((u) => u.email === e.email).map((u) => `${u.first_name} ${u.last_name}`).join("")],
  filters: { level: (e) => [e.level], environment: (e) => e.environments, state: (e) => [...(e.not_signed_in ? ["not_signed_in"] : []), ...(e.external ? ["external"] : []), ...(e.closed ? ["closed"] : [])] },
  sorts: { name: (a, b) => nameOf(a).localeCompare(nameOf(b)) },
  order: (a, b) => rank(a) - rank(b) || nameOf(a).localeCompare(nameOf(b)),
};

const wantsOwner = "Only the owner, or an administrator, can add, change or remove people who manage the site.";
const keyOf = (t: AccessTarget): Pick<MockGrant, "kind" | "id"> => (t.persona ? { kind: "persona", id: t.persona } : t.project ? { kind: "team", id: t.project } : { kind: "person", id: t.email!.toLowerCase() });
const find = (s: MockSite, t: AccessTarget) => s.grants.find((g) => g.kind === keyOf(t).kind && g.id === keyOf(t).id);

function give(s: MockSite, t: AccessTarget, level: SiteLevel, environments: string[]) {
  const had = find(s, t);
  if (had) Object.assign(had, { level, environments });
  else s.grants.push({ ...keyOf(t), level, environments, by: ME, at: ago(0), external: Boolean(t.email && outside(t.email)), notSignedIn: Boolean(t.email && !known(t.email)) });
  const key = keyOf(t);
  s.events.push(event(0, "access", "shared", { environments: level === "manage" ? [] : environments, subject: key.id, subject_kind: key.kind, subject_name: s.projects.find((p) => p.id === key.id)?.name, detail: level }));
}

interface Sharing {
  emails: string[];
  personas: string[];
  project: string;
  level: SiteLevel;
  environments: string[];
  notify: boolean;
}

export const siteAccessHandlers = [
  http.get(`${SITES_BASE}/:site/access/list`, forSite("manage", (s, request) => mockList(request, entries(s), LIST))),
  http.get(`${SITES_BASE}/:site/access/person`, forSite("manage", (s, request) => {
    const email = (search(request).get("email") ?? "").toLowerCase();
    const reasons = waysOf(s, email);
    const level = reasons.some((r) => r.level === "manage") ? "manage" : reasons.length ? "view" : "";
    return HttpResponse.json({ email, level, environments: [...new Set(reasons.flatMap((r) => r.environments))], reasons });
  })),
  http.get(`${SITES_BASE}/:site/access/team`, forSite("manage", (_, request) => {
    const items = TEAM[search(request).get("project") ?? ""];
    return items ? HttpResponse.json({ items, total: items.length }) : problem(404, "there is no such project, or you cannot open it");
  })),
  http.get(`${SITES_BASE}/:site/access/without`, forSite("manage", (s, request) => {
    const [kind, id] = [search(request).get("kind"), search(request).get("id") ?? ""];
    if (kind === "person") {
      const reasons = waysOf(s, id).filter((r) => r.kind !== "person");
      const had = s.grants.find((g) => g.kind === "person" && g.id === id)?.environments ?? [];
      return HttpResponse.json({ environments: had.filter((e) => !reasons.some((r) => r.environments.includes(e))), lose: reasons.length ? 0 : 1, keep: reasons.length ? 1 : 0, reasons });
    }
    return HttpResponse.json({ environments: s.grants.find((g) => g.id === id)?.environments ?? s.environments.filter((e) => e.internal).map((e) => e.name), lose: kind === "organization" ? 204 : 4, keep: 3 });
  })),
  http.post(`${SITES_BASE}/:site/access/change`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as AccessTarget & { level: SiteLevel; environments: string[] };
    const back = remember(s);
    if (b.organization) s.environments.forEach((e) => (e.internal = b.environments.includes(e.name)));
    else {
      if (!owns(s) && (b.level === "manage" || find(s, b)?.level === "manage")) return problem(403, wantsOwner);
      give(s, b, b.level, b.environments);
    }
    const item = b.organization ? entries(s).find((e) => e.kind === "organization") : entryOf(s, find(s, b)!);
    return HttpResponse.json({ item, undo: mockUndo(back) });
  })),
  http.post(`${SITES_BASE}/:site/access/remove`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as AccessTarget;
    const back = remember(s);
    if (b.organization) s.environments.forEach((e) => (e.internal = false));
    else {
      const had = find(s, b);
      if (!owns(s) && had?.level === "manage") return problem(403, wantsOwner);
      s.grants = s.grants.filter((g) => g !== had);
      s.events.push(event(0, "access", "unshared", { subject: keyOf(b).id, subject_kind: keyOf(b).kind, environments: had?.environments ?? [] }));
    }
    return HttpResponse.json({ undo: mockUndo(back) });
  })),
  http.post(`${SITES_BASE}/:site/access/share`, forSite("manage", async (s, request) => {
    const b = (await request.json()) as Sharing;
    if (b.level === "manage" && !owns(s)) return problem(403, wantsOwner);
    if (b.level === "view" && b.environments.length === 0) return problem(422, "Select at least one environment.");
    const back = remember(s);
    const people = b.emails.map((id) => {
      if (id === s.owner) return { kind: "person", id, ok: false, error: "This is the owner of the site." };
      if (id.startsWith("fail")) return { kind: "person", id, ok: false, error: "The server did not respond. Try again." };
      give(s, { email: id }, b.level, b.environments);
      return { kind: "person", id, ok: true, level: b.level, not_signed_in: !known(id), told: b.notify };
    });
    const personas = b.personas.map((id) => {
      give(s, { persona: id }, "view", b.environments);
      return { kind: "persona", id, ok: true, level: "view", told: b.notify };
    });
    if (b.project) give(s, { project: b.project }, b.level, b.environments);
    return HttpResponse.json({ items: [...people, ...personas, ...(b.project ? [{ kind: "team", id: b.project, ok: true, level: b.level }] : [])], undo: mockUndo(back) });
  })),
  http.get(`${SITES_BASE}/:site/team-grants`, forSite("manage", (s) =>
    HttpResponse.json({
      grants: s.grants.filter((g) => g.kind === "team").map((g) => ({ project_id: g.id, project_name: s.projects.find((p) => p.id === g.id)?.name ?? "", level: g.level, environments: g.environments, granted_by: g.by, created_at: g.at, people: TEAM[g.id]?.map((p) => p.email) ?? [], personas: [], people_count: TEAM[g.id]?.length ?? 0, persona_count: 0 })),
      projects: s.projects,
    }))),
];
