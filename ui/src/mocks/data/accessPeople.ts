import { mockAccess, mockAdministers, mockAgo as ago, mockConnectionsFor, mockConnectionsOnce, mockPersonaOf, mockPersonasFor, mockRef, mockToolsFor, mockToolsOnce, type MockPersona } from "./access";

// Everyone who signed in or was added (#3484, #3485), with what gives them
// their access.

export interface MockPerson {
  email: string;
  first_name: string;
  last_name: string;
  /** The address to show, when that is not the first one. */
  main?: string;
  others: { address: string; added_by: string; added_at: string; last_sign_in?: string }[];
  /** From the sign-in system. */
  roles: string[];
  /** Added here. */
  here: { role: string; added_by: string; added_at: string }[];
  hand: { persona: string; assigned_by: string; assigned_at: string }[];
  no_access?: { by: string; at: string };
  last_sign_in?: string;
  not_confirmed?: boolean;
  messages_to?: string;
  owns: { assets: number; automations: number; api_keys: number; calls_7d: number };
  version: number;
}

const LISA = "lisa.chang@example.com";
export const MOCK_ME = "sarah.chen@example.com";

function person(first: string, last: string, more: Partial<MockPerson> = {}): MockPerson {
  return {
    email: `${first}.${last}@example.com`.toLowerCase().replace(/ /g, "."), first_name: first, last_name: last,
    others: [], roles: [], here: [], hand: [], owns: { assets: 0, automations: 0, api_keys: 0, calls_7d: 0 }, last_sign_in: ago(1), version: 1, ...more,
  };
}

/** The roles that automations are shared with. */
export const mockAutomationsOf: Record<string, string[]> = { "monthly-close": ["Monthly close", "Close the till reports"], store_manager: ["Weekly report for a store"], data_engineer: ["Refresh the sales tables"] };

const FIRST = ["Ada", "Ben", "Chloe", "Dario", "Elif", "Farah", "Goran", "Hanna", "Ivo", "Jana", "Kofi", "Lena", "Mila", "Noor", "Omar", "Pia"];
const LAST = ["Almeida", "Brandt", "Costa", "Diaz", "Eriksen", "Fischer", "Greco"];

const crowd = (): MockPerson[] => Array.from({ length: 96 }, (_, i) =>
  person(FIRST[i % FIRST.length]!, LAST[(i * 3 + Math.floor(i / 16)) % LAST.length]!, {
    email: `${FIRST[i % FIRST.length]!}.${LAST[(i * 3 + Math.floor(i / 16)) % LAST.length]!}${i}@example.com`.toLowerCase(),
    // The sign-in sent no name for this one.
    ...(i === 7 && { first_name: "", last_name: "" }),
    roles: i % 31 === 0 ? ["interns"] : [i % 5 === 0 ? "inventory_analyst" : "store_manager"], last_sign_in: ago(((i * 13) % 180) + 0.3),
  }));

const start = (): MockPerson[] => [
  person("Sarah", "Chen", { roles: ["admin"], last_sign_in: ago(0), owns: { assets: 12, automations: 9, api_keys: 2, calls_7d: 96 } }),
  person("Lisa", "Chang", { roles: ["admin", "data_engineer"], last_sign_in: ago(0.4), owns: { assets: 4, automations: 1, api_keys: 0, calls_7d: 31 } }),
  person("David", "Park", {
    roles: ["finance_executive"], last_sign_in: ago(0.02), messages_to: "d.park@old-example.com",
    here: [{ role: "monthly-close", added_by: LISA, added_at: ago(12) }], hand: [{ persona: "inventory-analyst", assigned_by: LISA, assigned_at: ago(12) }],
    others: [{ address: "d.park@old-example.com", added_by: LISA, added_at: ago(90), last_sign_in: ago(40) }, { address: "david@analytics.example.com", added_by: LISA, added_at: ago(8) }],
    owns: { assets: 31, automations: 3, api_keys: 1, calls_7d: 214 },
  }),
  person("Marcus", "Johnson", { hand: [{ persona: "finance-executive", assigned_by: LISA, assigned_at: ago(4) }], last_sign_in: undefined }),
  person("Emily", "Watson", { roles: ["data_engineer"], last_sign_in: ago(5), no_access: { by: LISA, at: ago(4) }, hand: [{ persona: "store-manager", assigned_by: LISA, assigned_at: ago(200) }], owns: { assets: 8, automations: 2, api_keys: 1, calls_7d: 0 } }),
  person("Amanda", "Lee", { not_confirmed: true, last_sign_in: ago(4), hand: [{ persona: "regional-director", assigned_by: LISA, assigned_at: ago(3) }], owns: { assets: 2, automations: 0, api_keys: 0, calls_7d: 0 } }),
  person("Kevin", "Wilson", { roles: ["contractor"], last_sign_in: ago(18) }),
  person("Priya", "Shah", { roles: ["delivery"], last_sign_in: ago(6), email: "priya@courier.example" }),
  person("Rosa", "Lind", { last_sign_in: undefined }),
  person("Maximiliana-Theodora Featherstonehaugh", "van der Westerlaken-Oudekerk", {
    email: "maximiliana.theodora.featherstonehaugh.van.der.westerlaken@regional-operations.example.com",
    roles: Array.from({ length: 14 }, (_, i) => `regional-operations-and-store-support-role-${i + 1}`).concat("regional_director"), last_sign_in: ago(400),
    hand: ["data-engineer", "seasonal-staff"].map((persona, i) => ({ persona, assigned_by: LISA, assigned_at: ago(i + 2) })),
  }),
  person("", "", { email: "warehouse.tablet@example.com", roles: ["store_manager"], last_sign_in: ago(0.2) }),
  ...crowd(),
];

export const mockPeopleOf: { all: MockPerson[] } = { all: start() };
export const mockResetPeople = () => { mockPeopleOf.all = start(); };

const addresses = (p: MockPerson) => [p.email, ...p.others.map((o) => o.address)];
export const mockPersonOf = (email: string) => mockPeopleOf.all.find((p) => addresses(p).some((a) => a.toLowerCase() === email.toLowerCase()));
export const mockFullName = (p: MockPerson) => `${p.first_name} ${p.last_name}`.trim();
export const mockRolesOf = (p: MockPerson) => [...p.roles, ...(p.not_confirmed ? [] : p.here.map((h) => h.role))];

export interface MockHeld {
  name: string;
  display_name: string;
  external?: boolean;
  /** The roles that give it. */
  roles: string[];
  by_hand: boolean;
  added_by?: string;
  added_at?: string;
}

/** What someone has when nothing stops them: what their roles give, and what was added by hand. */
export function mockHeld(p: MockPerson): MockHeld[] {
  const roles = mockRolesOf(p);
  const given = mockPersonasFor(roles);
  const hand = given[0]?.external || p.not_confirmed ? [] : p.hand;
  const all = mockAccess.personas.filter((x) => given.includes(x) || hand.some((h) => h.persona === x.name));
  return all.map((x) => {
    const added = hand.find((h) => h.persona === x.name);
    return { ...mockRef(x), external: x.external, roles: [...x.roles, ...x.mapped].filter((r) => given.includes(x) && roles.includes(r)), by_hand: added !== undefined, added_by: added?.assigned_by, added_at: added?.assigned_at };
  });
}

export const mockHeldNow = (p: MockPerson) => (p.no_access ? [] : mockHeld(p));
export const mockPersonasOf = (p: MockPerson): MockPersona[] => mockHeldNow(p).map((h) => mockPersonaOf(h.name)!);

export function mockAccessOf(p: MockPerson) {
  if (p.no_access) return "no_access";
  if (mockHeld(p).length > 0) return "has_persona";
  if (p.not_confirmed && p.hand.length + p.here.length > 0) return "not_confirmed";
  return p.last_sign_in ? "no_persona" : "not_signed_in";
}

/** One row of the list. */
export function mockUserRow(p: MockPerson) {
  const personas = mockHeldNow(p);
  return {
    email: p.email, address: p.main ?? p.email, first_name: p.first_name, last_name: p.last_name, aliases: p.others.map((o) => o.address), access: mockAccessOf(p),
    personas, roles: [...new Set([...p.roles, ...p.here.map((h) => h.role)])], roles_added: p.here.map((h) => h.role), last_sign_in: p.last_sign_in,
    no_access: p.no_access, administrator: mockAdministers(personas), version: String(p.version),
  };
}

const roleRow = (p: MockPerson, role: string) => {
  const gives = mockAccess.personas.filter((x) => [...x.roles, ...x.mapped].includes(role)).map(mockRef);
  const has = mockHeld(p).map((h) => h.name);
  return { role, gives, first: gives.length > 0 && !gives.some((g) => has.includes(g.name)) ? mockHeld(p).map(mockRef)[0] : undefined, automations: mockAutomationsOf[role]?.length ?? 0 };
};

const whyNot = (p: MockPerson, persona: string) => {
  if (!mockPersonaOf(persona)) return "deleted";
  return p.not_confirmed ? "not_confirmed" : "external";
};

/** The page of one user. */
export function mockUserPage(p: MockPerson) {
  const personas = mockPersonasOf(p);
  // With No access it still says what counts again when that is cleared.
  const held = mockHeld(p);
  const main = p.main ?? p.email;
  return {
    ...mockUserRow(p), personas: held,
    not_counted: p.hand.filter((h) => !held.some((x) => x.name === h.persona && x.by_hand)).map((h) => ({ persona: h.persona, display_name: mockPersonaOf(h.persona)?.display_name ?? h.persona, assigned_by: h.assigned_by, assigned_at: h.assigned_at, why: whyNot(p, h.persona) })),
    sign_in_roles: p.roles.map((r) => roleRow(p, r)),
    here_roles: p.here.map((h) => ({ ...roleRow(p, h.role), added_by: h.added_by, added_at: h.added_at })),
    addresses: [{ address: p.email, main: main === p.email, first: true, last_sign_in: p.last_sign_in, not_confirmed: p.not_confirmed ?? false }, ...p.others.map((o) => ({ ...o, main: main === o.address, first: false, not_confirmed: false }))].sort((a, b) => Number(b.main) - Number(a.main)),
    messages_to: p.messages_to ?? main, messages_chosen: p.messages_to !== undefined,
    tools: { can: mockToolsFor(personas).length, of: mockToolsOnce.length }, connections: { can: mockConnectionsFor(personas).length, of: mockConnectionsOnce.length },
    owns: p.owns,
  };
}
