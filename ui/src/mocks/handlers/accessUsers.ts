import { http, HttpResponse } from "msw";

import type { AccessChange, NewUser } from "@/api/admin/hooks/users";
import { mockAccess, mockAdministers, mockAgo, mockCanUse, mockConnection, mockConnectionsFor, mockConnectionsOnce, mockDifference, mockLastAdministrator, mockPersonaOf, mockRef, mockTool, mockToolsFor, mockToolsOnce, type MockPersona } from "../data/access";
import { MOCK_ME, mockAccessOf, mockAutomationsOf, mockHeld, mockHeldNow, mockPeopleOf, mockPersonasOf, mockPersonOf, mockUserPage, mockUserRow, type MockPerson } from "../data/accessPeople";
import { mockAreas, mockAreasOf } from "../data/portalAreas";
import { mockList, type MockList } from "../serverList";
import { lastUsed, LAST_USED, noDatabase, problem, stale } from "./answers";
import { mockUndo } from "./shared";

// Users (#3484, #3485, internal/admin/usersapi, internal/admin/peopleapi).

const PEOPLE = "/api/v1/admin/people";
const LISA = "lisa.chang@example.com";
type Row = ReturnType<typeof mockUserRow>;

const ACCESS: Record<string, string> = { has_persona: "Has a persona", no_persona: "No persona", no_access: "No access", not_signed_in: "Not signed in yet", not_confirmed: "Email address not confirmed" };
const GIVEN: Record<string, string> = { role: "A role", hand: "Added by hand", nothing: "Nothing" };

const givenBy = (u: Row) => {
  const by = [u.personas.some((p) => p.roles.length > 0) && "role", u.personas.some((p) => p.by_hand) && "hand"].filter(Boolean) as string[];
  return by.length ? by : ["nothing"];
};
const signIn = (u: Row) => (u.last_sign_in && Date.now() - new Date(u.last_sign_in).getTime() < 86_400_000 ? "24h" : lastUsed(u.last_sign_in));
const names = (u: Row) => u.personas.map((p) => p.display_name).join(", ");
const text = (a: string, b: string) => a.localeCompare(b);

const list: MockList<Row> = {
  rows: "users",
  id: (u) => u.email,
  text: (u) => [u.first_name, u.last_name, u.email, ...u.aliases, names(u), ...u.roles],
  filters: { access: (u) => [u.access], persona: (u) => (u.personas.length ? u.personas.map((p) => p.name) : ["none"]), given_by: givenBy, last_sign_in: (u) => [signIn(u)], role: (u) => (u.roles.length ? u.roles : ["none"]) },
  labels: { access: (v) => ACCESS[v]!, persona: (v) => (v === "none" ? "None" : (mockPersonaOf(v)?.display_name ?? v)), given_by: (v) => GIVEN[v]!, last_sign_in: (v) => LAST_USED[v]!, role: (v) => (v === "none" ? "None" : v) },
  sorts: {
    last_sign_in: (a, b) => text(a.last_sign_in ?? "", b.last_sign_in ?? ""),
    name: (a, b) => text(`${a.first_name} ${a.last_name}`.trim() || a.email, `${b.first_name} ${b.last_name}`.trim() || b.email),
    personas: (a, b) => text(names(a), names(b)),
    given_by: (a, b) => text(givenBy(a).join(), givenBy(b).join()),
  },
  order: (a, b) => text(b.last_sign_in ?? "", a.last_sign_in ?? ""),
};

const nobody = () => problem(404, "there is no such user");
const changed = (p: MockPerson) => { p.version += 1; };

/** Somebody after a change, for "what would it do" and for the change itself. */
function after(p: MockPerson, c: AccessChange): MockPerson {
  const now = mockAgo(0);
  const added = (c.add_personas ?? []).filter((name) => !p.hand.some((h) => h.persona === name));
  const roles = (c.add_roles ?? []).filter((role) => !p.here.some((h) => h.role === role));
  return {
    ...p,
    hand: [...p.hand.filter((h) => !c.remove_personas?.includes(h.persona)), ...added.map((persona) => ({ persona, assigned_by: MOCK_ME, assigned_at: now }))],
    here: [...roles.map((role) => ({ role, added_by: MOCK_ME, added_at: now })), ...p.here.filter((h) => !c.remove_roles?.includes(h.role))],
    ...(c.no_access === undefined ? {} : { no_access: c.no_access ? { by: MOCK_ME, at: now } : undefined }),
  };
}

const administers = (p: MockPerson) => !p.no_access && Boolean(p.last_sign_in) && mockAdministers(mockHeld(p));

/** Why a change is refused: somebody has to administer after it. */
function refusedFor(c: AccessChange) {
  const asked = new Set(c.people.map(mockPersonOf));
  const left = mockPeopleOf.all.some((p) => administers(asked.has(p) ? after(p, c) : p));
  return left ? undefined : mockLastAdministrator;
}

const personasIf = (p: MockPerson) => mockHeld(p).map((h) => mockPersonaOf(h.name)!);

function effectOf(p: MockPerson, c: AccessChange) {
  const sure = (x: MockPerson): MockPerson => ({ ...x, not_confirmed: false, no_access: c.no_access === undefined ? undefined : x.no_access });
  const [was, will] = [sure({ ...p, no_access: undefined }), sure(after(p, c))];
  const held = (x: MockPerson) => (x.no_access ? [] : personasIf(x));
  const [before, then] = [held(was), held(will)];
  return {
    before: mockHeldNow(was), after: mockHeldNow(will),
    tools: mockDifference(mockToolsFor(before), mockToolsFor(then)), connections: mockDifference(mockConnectionsFor(before), mockConnectionsFor(then)), portal: mockDifference(mockAreasOf(before), mockAreasOf(then)),
    roles: [...(c.add_roles ?? []), ...(c.remove_roles ?? [])].map((role) => {
      const gives = mockAccess.personas.filter((x) => [...x.roles, ...x.mapped].includes(role));
      const theirs = gives.some((g) => then.includes(g));
      return { role, gives: gives.map(mockRef), first: gives.length && !theirs && then[0] ? mockRef(then[0]) : undefined, automations: mockAutomationsOf[role] ?? [] };
    }),
  };
}

function check(c: AccessChange) {
  const users = c.people.map(mockPersonOf).filter((p): p is MockPerson => p !== undefined);
  const count = (is: (p: MockPerson) => boolean) => users.filter(is).length;
  const same = (p: MockPerson) => {
    const n = after(p, c);
    return n.hand.length === p.hand.length && n.here.length === p.here.length && Boolean(n.no_access) === Boolean(p.no_access);
  };
  return {
    refused: refusedFor(c), changes: count((p) => !same(p)), external: count((p) => Boolean(mockHeld(p)[0]?.external)), no_access: count((p) => Boolean(after(p, c).no_access)),
    not_confirmed: count((p) => Boolean(p.not_confirmed)), not_signed_in: count((p) => !p.last_sign_in),
    makes_administrators: count((p) => mockAdministers(mockHeld({ ...after(p, c), not_confirmed: false })) && !mockAdministers(mockHeld({ ...p, not_confirmed: false }))),
    effect: users.length === 1 ? effectOf(users[0]!, c) : undefined,
  };
}

const decided = (p: MockPersona, d: { why?: string; rule?: string }) => ({ ...mockRef(p), rule: d.rule, why: d.why ?? "no_rule" });

function toolLine(personas: MockPersona[], t: (typeof mockToolsOnce)[number]) {
  const by = personas.filter((p) => mockCanUse(p, t));
  const line = { name: t.name, title: t.title, kind: t.kind, can: by.length > 0, by: by.map((p) => ({ ...mockRef(p), rule: mockTool(p, t.name).rule })), not: personas.filter((p) => !by.includes(p) && !mockTool(p, t.name).can).map((p) => decided(p, mockTool(p, t.name))) };
  const allow = personas.filter((p) => mockTool(p, t.name).can);
  if (line.can || allow.length === 0) return line;
  const other = personas.flatMap((p) => t.connections.map((c) => ({ p, c, d: mockConnection(p, c) }))).find((x) => x.d.can);
  return { ...line, tool_by: allow.map((p) => ({ ...mockRef(p), rule: mockTool(p, t.name).rule })), connection: other?.c ?? (t.connections.length === 1 ? t.connections[0] : undefined), connection_by: other && { ...mockRef(other.p), rule: other.d.rule } };
}

function use(p: MockPerson) {
  const personas = mockPersonasOf(p);
  return {
    email: p.email, access: mockAccessOf(p), personas: mockHeldNow(p), tools: mockToolsOnce.map((t) => toolLine(personas, t)),
    connections: mockConnectionsOnce.map((c) => {
      const by = personas.filter((x) => mockConnection(x, c.name).can);
      return { ...c, can: by.length > 0, by: by.map((x) => ({ ...mockRef(x), rule: mockConnection(x, c.name).rule })), not: personas.filter((x) => !by.includes(x)).map((x) => decided(x, mockConnection(x, c.name))) };
    }),
    portal: personas.length ? mockAreas.map((name) => {
      const by = personas.filter((x) => mockAreasOf([x]).includes(name));
      const level = by.map((x) => x.portal[name as keyof typeof x.portal]).find((v) => typeof v === "string");
      return { name, title: name, can: by.length > 0, level, by: by.map(mockRef), not: personas.filter((x) => !by.includes(x)).map((x) => ({ ...mockRef(x), why: "off" })) };
    }) : [],
  };
}

function sorted(emails: string[]) {
  const asked = [...new Set(emails.map((e) => e.trim().toLowerCase()).filter(Boolean))];
  const already = asked.flatMap((e) => { const p = mockPersonOf(e); return p ? [{ asked: e, user: mockUserRow(p) }] : []; });
  const rest = asked.filter((e) => !mockPersonOf(e));
  const whole = (e: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(e);
  return { new: rest.filter(whole), wrong: rest.filter((e) => !whole(e)), already };
}

const NO_MOVES = { shares: 0, view_shares: 0, site_grants: 0, addresses: 0, directory_entry: false };

/** What adding an address finds: one that is somebody's, or, with "shared" in it, what would move. */
function addressAnswer(address: string, to: MockPerson) {
  const holder = mockPersonOf(address);
  if (holder === to) return { address, moves: NO_MOVES, refused: { code: "own_address", detail: "this is already one of the person's addresses" } };
  if (holder && holder.email !== address) return { address, moves: NO_MOVES, refused: { code: "address_held", detail: `this address belongs to ${holder.email}; remove it from them first`, alias: { signed_in: false, held_by: holder.email, moves: NO_MOVES } } };
  if (holder?.last_sign_in) return { address, moves: NO_MOVES, refused: { code: "address_signed_in", detail: "someone has signed in with this address", alias: { signed_in: true, last_seen_at: holder.last_sign_in, moves: NO_MOVES } } };
  return { address, moves: address.includes("shared") ? { shares: 3, view_shares: 1, site_grants: 1, addresses: 0, directory_entry: Boolean(holder) } : { ...NO_MOVES, directory_entry: Boolean(holder) } };
}

const emailOf = (params: { email?: string | readonly string[] }) => mockPersonOf(decodeURIComponent(String(params.email)));

export const accessUserHandlers = [
  http.get(`${PEOPLE}/list`, ({ request }) => {
    if (noDatabase()) return problem(503, "users are kept in the database, which this server does not have");
    const all = mockPeopleOf.all.map(mockUserRow);
    return mockList(request, all, list, { without_persona: all.filter((u) => u.access === "no_persona").length });
  }),
  http.post(`${PEOPLE}/known`, async ({ request }) => HttpResponse.json(sorted(((await request.json()) as { emails: string[] }).emails))),
  http.post(`${PEOPLE}/new`, async ({ request }) => {
    const { users, personas = [] } = (await request.json()) as { users: NewUser[]; personas?: string[] };
    const { already } = sorted(users.map((u) => u.email));
    const at = mockAgo(0);
    const added: MockPerson[] = users.filter((u) => !mockPersonOf(u.email)).map((u) => ({
      ...u, others: [], roles: [], here: [], hand: personas.map((persona) => ({ persona, assigned_by: MOCK_ME, assigned_at: at })), owns: { assets: 0, automations: 0, api_keys: 0, calls_7d: 0 }, version: 1,
    }));
    mockPeopleOf.all = [...added, ...mockPeopleOf.all];
    return HttpResponse.json({ added: added.map(mockUserRow), already, undo: mockUndo(() => { mockPeopleOf.all = mockPeopleOf.all.filter((p) => !added.includes(p)); }) }, { status: 201 });
  }),
  http.post(`${PEOPLE}/access/check`, async ({ request }) => {
    const c = (await request.json()) as AccessChange;
    return c.people.some(mockPersonOf) ? HttpResponse.json(check(c)) : nobody();
  }),
  http.post(`${PEOPLE}/access`, async ({ request }) => {
    const c = (await request.json()) as AccessChange;
    const users = c.people.map(mockPersonOf);
    if (users.some((p) => !p)) return nobody();
    const refused = refusedFor(c);
    if (refused) return problem(409, refused, { code: "last_administrator" });
    const old = users.length === 1 ? stale(request, users[0]!.version, LISA) : undefined;
    if (old) return old;
    const before = users.map((p) => ({ ...p! }));
    users.forEach((p) => { Object.assign(p!, { no_access: undefined }, after(p!, c)); changed(p!); });
    const undo = mockUndo(() => users.forEach((p, i) => { Object.assign(p!, { no_access: undefined }, before[i]); changed(p!); }));
    return HttpResponse.json({ changed: users.length, users: users.map((p) => mockUserRow(p!)), undo });
  }),
  http.get(`${PEOPLE}/:email/page`, ({ params }) => { const p = emailOf(params); return p ? HttpResponse.json(mockUserPage(p)) : nobody(); }),
  http.get(`${PEOPLE}/:email/use`, ({ params }) => { const p = emailOf(params); return p ? HttpResponse.json(use(p)) : nobody(); }),
  http.get(`${PEOPLE}/:email/addresses/check`, ({ params, request }) => {
    const p = emailOf(params);
    return p ? HttpResponse.json(addressAnswer((new URL(request.url).searchParams.get("address") ?? "").trim().toLowerCase(), p)) : nobody();
  }),
  http.post(`${PEOPLE}/:email/addresses`, async ({ params, request }) => {
    const p = emailOf(params);
    if (!p) return nobody();
    const address = ((await request.json()) as { address: string }).address.trim().toLowerCase();
    const { refused } = addressAnswer(address, p);
    if (refused) return problem(409, refused.detail, { code: refused.code });
    mockPeopleOf.all = mockPeopleOf.all.filter((x) => x.email !== address);
    p.others = [...p.others, { address, added_by: MOCK_ME, added_at: mockAgo(0) }];
    changed(p);
    return HttpResponse.json(mockUserPage(p), { status: 201 });
  }),
  http.delete(`${PEOPLE}/:email/addresses/:address`, ({ params }) => {
    const p = emailOf(params);
    const address = decodeURIComponent(String(params.address));
    if (!p) return nobody();
    if ((p.main ?? p.email) === address) return problem(409, "make another address primary before removing this one", { code: "remove_primary" });
    p.others = p.others.filter((o) => o.address !== address);
    if (p.messages_to === address) p.messages_to = undefined;
    changed(p);
    return HttpResponse.json(mockUserPage(p));
  }),
  http.put(`${PEOPLE}/:email/primary`, async ({ params, request }) => {
    const p = emailOf(params);
    if (!p) return nobody();
    p.main = ((await request.json()) as { address: string }).address;
    changed(p);
    return HttpResponse.json(mockUserPage(p));
  }),
];
