import { http, HttpResponse } from "msw";

import { mockAccess, mockConnectionsFor, mockPersonaOf, mockRef, mockToolsFor, type MockPersona } from "../data/access";
import { MOCK_ME, mockAutomationsOf, mockPeopleOf, mockPersonOf, mockRolesOf } from "../data/accessPeople";
import { forOf, mockAfter, mockCompared, mockEffect, mockLeftBehind, mockMember, mockMemberName, mockMembers, mockNewPersona, mockOperations, mockPersonaPage, mockPersonaRow, mockRemoval, mockReport, type Parts } from "../data/personaPages";
import { mockList, mockPlace, type MockList } from "../serverList";
import { noDatabase, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// Personas (#3479 to #3483, internal/admin/personaapi, internal/admin/personaaccess).

const ADMIN = "/api/v1/admin";
const PERSONAS = `${ADMIN}/personas`;
const LISA = "lisa.chang@example.com";
type Row = ReturnType<typeof mockPersonaRow>;
type Member = ReturnType<typeof mockMember>;

/** Every role: those of the personas, of the people and of the automations. */
function roles() {
  const all = [...mockAccess.personas.flatMap((p) => [...p.roles, ...p.mapped]), ...mockPeopleOf.all.flatMap(mockRolesOf), ...Object.keys(mockAutomationsOf)];
  return [...new Set(all)].sort().map((role) => {
    const people = mockPeopleOf.all.filter((p) => mockRolesOf(p).includes(role)).length;
    return { role, people, seen: people > 0, gives: mockAccess.personas.filter((p) => [...p.roles, ...p.mapped].includes(role)).map(mockRef), automations: mockAutomationsOf[role]?.length ?? 0 };
  });
}

const FOR: Record<string, string> = { internal: "Internal people", external: "External people", program: "A program" };
const SET_IN: Record<string, string> = { portal: "The portal", file: "The configuration file", both: "The portal, in place of the file" };
const PEOPLE: Record<string, string> = { somebody: "Someone has it", nobody: "Nobody has it", program: "A program" };
const orNone = (names: string[]) => (names.length ? names : ["none"]);
const usable = (names: (p: MockPersona[]) => string[]) => (r: Row) => orNone(names([mockPersonaOf(r.name)!]));
const named = (none: string) => (v: string) => (v === "none" ? none : v);

const list: MockList<Row> = {
  rows: "personas",
  id: (r) => r.name,
  text: (r) => [r.display_name, r.name, r.description, FOR[r.for], ...r.roles],
  filters: { role: (r) => orNone(r.roles), tool: usable(mockToolsFor), connection: usable(mockConnectionsFor), for: (r) => [r.for], people: (r) => [r.for === "program" ? "program" : r.people ? "somebody" : "nobody"], set_in: (r) => [r.set_in] },
  labels: { role: named("No role"), tool: named("No tool"), connection: named("No connection"), for: (v) => FOR[v]!, people: (v) => PEOPLE[v]!, set_in: (v) => SET_IN[v]! },
  sorts: {
    people: (a, b) => a.people - b.people, name: (a, b) => a.display_name.localeCompare(b.display_name), tools: (a, b) => a.use.tools - b.use.tools, connections: (a, b) => a.use.connections - b.use.connections,
    changed: (a, b) => (a.changed_at ?? "").localeCompare(b.changed_at ?? ""),
  },
  order: (a, b) => b.people - a.people,
};

const VIEWS: Record<string, string> = { everyone: "Everyone", by_role: "By a role", by_hand: "Added by hand", also: "Also has another", not_counted: "Not counted yet" };
const viewsOf = (m: Member) => [m.counted && "everyone", m.roles.length > 0 && "by_role", m.by_hand && m.counted && "by_hand", m.also.length > 0 && m.counted && "also", !m.counted && "not_counted"].filter(Boolean) as string[];

const members: MockList<Member> = {
  rows: "members",
  id: (m) => m.email,
  text: (m) => [mockMemberName(m), m.email, ...m.roles, ...m.also.map((a) => a.display_name)],
  filters: { view: viewsOf },
  labels: { view: (v) => VIEWS[v]! },
  sorts: { name: (a, b) => mockMemberName(a).localeCompare(mockMemberName(b)) },
  order: (a, b) => mockMemberName(a).localeCompare(mockMemberName(b)),
};

const gone = () => problem(404, "This persona was not found. It was deleted, or the link is wrong.");
const editable = () => !noDatabase();
const one = (params: { name?: string | readonly string[] }) => mockPersonaOf(decodeURIComponent(String(params.name)));

const page = (request: Request, p: MockPersona) => ({ ...mockPersonaPage(p), not_deletable: mockPersonaRow(p).not_deletable, editable: editable(), place: mockPlace(request, mockAccess.personas.map(mockPersonaRow), list, p.name) });

const touched = (p: MockPersona): MockPersona => ({ ...p, set_in: p.set_in === "file" ? "both" : p.set_in, version: p.version + 1, changed_at: new Date().toISOString(), changed_by: MOCK_ME });

function wrongName(name: string) {
  if (!/^[a-z0-9][a-z0-9-]*$/.test(name)) return "Only small letters, numbers and dashes, and it starts with a letter or a number.";
  if (["list", "roles", "compare", "new", "name-available", "effective-access"].includes(name)) return "The portal uses this short name itself. Type another one.";
  return mockPersonaOf(name) ? "Another persona has this name." : undefined;
}

/** Puts the personas and the people back as they are now. */
function undoOfNow() {
  const [personas, people] = [mockAccess.personas, mockPeopleOf.all];
  return mockUndo(() => { mockAccess.personas = personas; mockPeopleOf.all = people; });
}

function setHand(emails: string[], persona: string, add: boolean) {
  const at = new Date().toISOString();
  mockPeopleOf.all = mockPeopleOf.all.map((x) => {
    if (!emails.includes(x.email)) return x;
    const rest = x.hand.filter((h) => h.persona !== persona);
    return { ...x, version: x.version + 1, hand: add ? [...rest, { persona, assigned_by: MOCK_ME, assigned_at: at }] : rest };
  });
}

export const personaHandlers = [
  http.get(`${ADMIN}/api-route-connections`, () => HttpResponse.json(mockOperations())),
  http.get(PERSONAS, () => {
    const personas = mockAccess.personas.map((p) => ({ name: p.name, display_name: p.display_name, description: p.description, roles: p.roles, external: p.external, source: p.set_in === "portal" ? "database" : p.set_in, tool_count: mockToolsFor([p]).length }));
    return HttpResponse.json({ personas, total: personas.length });
  }),
  http.get(`${PERSONAS}/roles`, () => HttpResponse.json({ roles: roles() })),
  http.get(`${PERSONAS}/list`, ({ request }) => mockList(request, mockAccess.personas.map(mockPersonaRow), list, { editable: editable(), combined: mockAccess.combined })),
  http.get(`${PERSONAS}/name-available`, ({ request }) => {
    const name = new URL(request.url).searchParams.get("name") ?? "";
    const reason = wrongName(name);
    return HttpResponse.json({ available: !reason, reason, references: reason ? undefined : mockLeftBehind(name) });
  }),
  http.get(`${PERSONAS}/compare`, ({ request }) => {
    const asked = new URL(request.url).searchParams;
    const [a, b] = [mockPersonaOf(asked.get("a") ?? ""), mockPersonaOf(asked.get("b") ?? "")];
    return a && b ? HttpResponse.json({ a: mockCompared(a), b: mockCompared(b) }) : gone();
  }),
  http.post(`${PERSONAS}/effective-access`, async ({ request }) => HttpResponse.json(mockReport((await request.json()) as MockPersona))),
  http.post(`${PERSONAS}/new`, async ({ request }) => {
    const body = (await request.json()) as Parameters<typeof mockNewPersona>[0];
    const wrong = wrongName(body.name);
    if (wrong) return problem(mockPersonaOf(body.name) ? 409 : 400, mockPersonaOf(body.name) ? "Someone added a persona with this name a moment ago. Type another name." : wrong);
    const made = mockNewPersona(body, MOCK_ME);
    mockAccess.personas = [...mockAccess.personas, made];
    return HttpResponse.json(page(request, made), { status: 201 });
  }),
  http.get(`${PERSONAS}/:name/page`, ({ params, request }) => { const p = one(params); return p ? HttpResponse.json(page(request, p)) : gone(); }),
  http.get(`${PERSONAS}/:name/removal`, ({ params }) => { const p = one(params); return p ? HttpResponse.json(mockRemoval(p)) : gone(); }),
  http.post(`${PERSONAS}/:name/check`, async ({ params, request }) => { const p = one(params); return p ? HttpResponse.json(mockEffect(p, (await request.json()) as Parts)) : gone(); }),
  http.patch(`${PERSONAS}/:name`, async ({ params, request }) => {
    const p = one(params);
    if (!p) return gone();
    const parts = (await request.json()) as Parts;
    const old = stale(request, p.version, LISA);
    if (old) return old;
    const { refused } = mockEffect(p, parts);
    if (refused) return problem(409, refused);
    const undo = undoOfNow();
    mockAccess.personas = mockAfter(p, parts).map((x) => (x.name === p.name ? touched(x) : x));
    return HttpResponse.json({ ...page(request, mockPersonaOf(p.name)!), undo });
  }),
  http.delete(`${PERSONAS}/:name`, ({ params, request }) => {
    const p = one(params);
    if (!p) return gone();
    const old = stale(request, p.version, LISA);
    if (old) return old;
    const { to_file, references } = mockRemoval(p);
    mockAccess.personas = to_file ? mockAccess.personas.map((x) => (x === p ? { ...p, set_in: "file", roles: mockRemovalRoles(p), changed_at: undefined, changed_by: undefined, version: p.version + 1 } : x)) : mockAccess.personas.filter((x) => x !== p);
    return HttpResponse.json({ status: "deleted", references });
  }),
  http.get(`${PERSONAS}/:name/members`, ({ params, request }) => {
    const p = one(params);
    if (!p) return gone();
    const all = mockMembers(p);
    const added = new URL(request.url).searchParams.getAll("among").filter((e) => mockPersonOf(e)?.hand.some((h) => h.persona === p.name));
    return mockList(request, all, members, { people: all.filter((m) => m.counted).length, addable: !p.external, added });
  }),
  http.post(`${PERSONAS}/:name/members`, async ({ params, request }) => {
    const p = one(params);
    if (!p) return gone();
    if (forOf(p) === "external") return problem(409, "External people get it only by a role.");
    const { people } = (await request.json()) as { people: string[] };
    const undo = undoOfNow();
    const emails = people.flatMap((e) => mockPersonOf(e)?.email ?? []);
    setHand(emails, p.name, true);
    return HttpResponse.json({ changed: emails.length, members: mockMembers(p).filter((m) => emails.includes(m.email)), versions: {}, undo });
  }),
  http.get(`${PERSONAS}/:name/members/:email`, ({ params }) => {
    const [p, x] = [one(params), mockPersonOf(decodeURIComponent(String(params.email)))];
    return p && x ? HttpResponse.json(mockMember(p, x)) : gone();
  }),
  http.delete(`${PERSONAS}/:name/members/:email`, ({ params }) => {
    const [p, x] = [one(params), mockPersonOf(decodeURIComponent(String(params.email)))];
    if (!p || !x) return gone();
    const undo = undoOfNow();
    setHand([x.email], p.name, false);
    return HttpResponse.json({ changed: 1, members: mockMembers(p).filter((m) => m.email === x.email), versions: {}, undo });
  }),
  http.get(`${ADMIN}/resources/folder-grants`, ({ request }) => {
    const persona = new URL(request.url).searchParams.get("persona");
    const grants = persona === "data-engineer" || persona === "seasonal-staff" ? [{ id: "fg-1", folder: "reports", persona, created_by: LISA, created_at: "2026-10-02T09:00:00Z", inherited: false }] : [];
    return HttpResponse.json({ folder: "", grants, sites: [] });
  }),
];

/** The roles that the file gives it. */
const mockRemovalRoles = (p: MockPersona) => {
  const { roles_gone: out, roles_back: back } = mockRemoval(p);
  return [...p.roles.filter((r) => !out.includes(r)), ...back];
};
