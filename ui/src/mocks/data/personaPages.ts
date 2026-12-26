import { FULL_PORTAL, type ResolvedPortal } from "@/lib/portalAccess";
import { mockAPIRouteConnections } from "./apis";
import { mockAccess, mockAdministers, mockCanUse, mockConnection, mockConnectionsFor, mockConnectionsOnce, mockDifference, mockFits, mockPersonaOf, mockRef, mockTool, mockToolsFor, mockToolsOnce, mockUse, type MockPersona, type MockRoute } from "./access";
import { mockAutomationsOf, mockFullName, mockHeld, mockHeldNow, mockPeopleOf, mockRolesOf, type MockPerson } from "./accessPeople";
import { mockApiKeys } from "./apiKeys";

// One persona as the server describes it (#3479 to #3483,
// internal/admin/personaapi, internal/admin/personaaccess).

export type Parts = {
  about?: { display_name: string; description: string; for: string };
  roles?: string[];
  order?: { after: string };
  description?: { mode: string; text: string };
  instructions?: { mode: string; text: string };
  rules?: Pick<MockPersona, "allow_tools" | "deny_tools" | "allow_connections" | "deny_connections">;
  api_routes?: MockRoute[];
  portal?: { portal: MockPersona["portal"]; sharing: boolean; messages: boolean };
};

export const PLATFORM_TEXTS = {
  description: "Sales, stock and visitors of the ACME stores, and the reports made from them.",
  instructions: "- Search before you query.\n- Name the table and the day of the data in every answer.",
};

/** The API connections with the operations their catalogs list. */
export function mockOperations() {
  const { connections } = mockAPIRouteConnections();
  const op = (method: string, path: string, summary: string) => ({ operation_id: `${method} ${path}`, method, path, summary });
  const more = [
    { name: "acme-ledger-api", kind: "api", description: "The ledger", operations: [op("GET", "/entries", "List entries"), op("GET", "/entries/{entry_id}", "Read one entry"), op("POST", "/entries", "Add an entry"), op("DELETE", "/entries/{entry_id}", "Delete an entry")] },
    { name: "acme-orders-graphql", kind: "graphql", description: "Orders", operations: [op("QUERY", "/orders", "Orders of a day"), op("QUERY", "/customers", "Customers"), op("MUTATION", "/cancelOrder", "Cancel an order")] },
  ];
  const all = [...connections.map((c) => ({ ...c, kind: "api" })), ...more];
  return { connections: all, total: all.length };
}

export const forOf = (p: MockPersona) => (p.external ? "external" : p.service_account ? "program" : "internal");
const keysOf = (p: MockPersona) => mockApiKeys.all.filter((k) => k.roles.some((r) => [...p.roles, ...p.mapped].includes(r))).length;

const holders = (p: MockPersona) => mockPeopleOf.all.filter((x) => mockHeldNow(x).some((h) => h.name === p.name));
const handOf = (x: MockPerson, name: string) => x.hand.find((h) => h.persona === name);

/** What somebody has when this persona is not given to them by hand. */
const instead = (x: MockPerson, name: string) => mockHeld({ ...x, hand: x.hand.filter((h) => h.persona !== name) }).filter((h) => h.name !== name).map(mockRef);

const reasonToKeep = (p: MockPersona) => {
  if (p.name === "admin") return "Every portal needs it";
  return p.set_in === "file" ? "It is set in the configuration file" : undefined;
};

export function mockPersonaRow(p: MockPersona) {
  const people = holders(p);
  return {
    name: p.name, display_name: p.display_name, description: p.description, for: forOf(p), roles: p.roles, set_in: p.set_in, administrator: p.name === "admin",
    people: people.length, only: people.filter((x) => mockHeldNow(x).length === 1).length, by_hand: people.filter((x) => handOf(x, p.name)).length, api_keys: keysOf(p),
    use: mockUse([p]), changed_at: p.changed_at, changed_by: p.changed_by, version: String(p.version), not_deletable: reasonToKeep(p),
  };
}

export function mockReferences(p: MockPersona) {
  const many = p.name === "data-engineer";
  return {
    secrets: { named: many ? ["crm-token", "mailbox-password"] : [], unrestricted: 6 }, script_grants: many ? 9 : 0, script_versions: many ? 31 : 0, prompts: many ? 6 : 0, shares: p.external ? 5 : many ? 4 : 0,
    webhook_sources: many ? ["store-orders"] : [], endpoints: many ? ["orders/late", "orders/new"] : [], api_keys: keysOf(p), people: [],
  };
}

/** What a deleted persona of this name still has: the people it was given to by hand. */
export function mockLeftBehind(name: string) {
  const people = mockPeopleOf.all.filter((x) => handOf(x, name)).map((x) => x.email);
  if (people.length === 0) return undefined;
  return { secrets: { named: [], unrestricted: 0 }, script_grants: 0, script_versions: 0, prompts: 0, shares: 2, webhook_sources: [], endpoints: [], api_keys: 0, people };
}

/** Runs something as if the personas were these. */
function as<T>(personas: MockPersona[], run: () => T): T {
  const was = mockAccess.personas;
  mockAccess.personas = personas;
  try {
    return run();
  } finally {
    mockAccess.personas = was;
  }
}

const automationsOf = (role: string) => mockAutomationsOf[role]?.length ?? 0;

/** The roles that give a persona, with who has each and gets another one that comes first. */
export function mockGivenBy(p: MockPersona, roles = p.roles) {
  return roles.map((role) => {
    const people = mockPeopleOf.all.filter((x) => mockRolesOf(x).includes(role));
    const gives = mockAccess.personas.filter((x) => x.name !== p.name && [...x.roles, ...x.mapped].includes(role)).map(mockRef);
    return { role, people: people.length, seen: people.length > 0, gives, automations: automationsOf(role), other_first: people.filter((x) => !x.no_access && !mockHeld(x).some((h) => h.name === p.name)).length };
  });
}

const textOf = (own: string | undefined, instead: string | undefined, platform: string, first: boolean) => {
  if (instead) return { mode: "replace", text: instead, platform, read: instead };
  return { mode: "add", text: own ?? "", platform, read: (first ? [own, platform] : [platform, own]).filter(Boolean).join("\n\n") };
};

/** The persona as its own page has it, without the place in a list. */
export function mockPersonaPage(p: MockPersona) {
  const at = mockAccess.personas.indexOf(p);
  return {
    ...mockPersonaRow(p),
    rank: { position: at + 1, of: mockAccess.personas.length }, order: mockAccess.personas.map(mockRef), combined: mockAccess.combined,
    given_by: mockGivenBy(p), mapped: mockGivenBy(p, p.mapped),
    texts: { description: textOf(p.description_prefix, p.description_override, PLATFORM_TEXTS.description, true), instructions: textOf(p.agent_instructions_suffix, p.agent_instructions_override, PLATFORM_TEXTS.instructions, false) },
    persona: {
      name: p.name, display_name: p.display_name, description: p.description, external: p.external, service_account: p.service_account, roles: p.roles,
      allow_tools: p.allow_tools, deny_tools: p.deny_tools, allow_connections: p.allow_connections, deny_connections: p.deny_connections, api_routes: p.api_routes, portal: p.portal, allow_sharing: p.allow_sharing, message_people: p.message_people,
    },
    references: mockReferences(p),
  };
}

const ownText = (kind: "description" | "instructions", { mode, text }: { mode: string; text: string }): Partial<MockPersona> => {
  const [add, replace] = mode === "replace" ? [undefined, text || undefined] : [text || undefined, undefined];
  return kind === "description" ? { description_prefix: add, description_override: replace } : { agent_instructions_suffix: add, agent_instructions_override: replace };
};

function changed(p: MockPersona, parts: Parts): MockPersona {
  const { about, roles, rules, api_routes, portal } = parts;
  return {
    ...p,
    ...(about && { display_name: about.display_name, description: about.description, external: about.for === "external", service_account: about.for === "program" }),
    ...(roles && { roles }), ...rules, ...(api_routes && { api_routes }),
    ...(portal && { portal: { ...portal.portal, external: undefined }, allow_sharing: portal.sharing, message_people: portal.messages }),
    ...(parts.description && ownText("description", parts.description)), ...(parts.instructions && ownText("instructions", parts.instructions)),
  };
}

/** All personas after a change of one of them. */
export function mockAfter(p: MockPersona, parts: Parts): MockPersona[] {
  const now = changed(p, parts);
  const all = mockAccess.personas.map((x) => (x === p ? now : x));
  if (!parts.order) return all;
  const rest = all.filter((x) => x !== now);
  const at = rest.findIndex((x) => x.name === parts.order!.after) + 1;
  return [...rest.slice(0, at), now, ...rest.slice(at)];
}

const emails = (name: string) => mockPeopleOf.all.filter((x) => mockHeldNow(x).some((h) => h.name === name)).map((x) => x.email);
/** The first five of them, as the list of members has them. */
const firstOnes = (some: string[]) =>
  mockPeopleOf.all.filter((x) => some.includes(x.email)).map((x) => ({ email: x.email, name: mockFullName(x) || x.email })).sort((a, b) => a.name.localeCompare(b.name)).slice(0, 5);
const administrators = () => mockPeopleOf.all.filter((x) => x.last_sign_in && mockAdministers(mockHeldNow(x))).length;

const REFUSED = {
  roles: "At least one administrator is required. Keep a role that someone has, or add a person manually first.",
  other: "At least one administrator is required. This persona has a higher priority and shares the roles of the administrators. Remove a role or change the order.",
  order: "At least one administrator is required. Choose another position, or add an administrator manually first.",
};

export function mockEffect(p: MockPersona, parts: Parts) {
  const then = mockAfter(p, parts);
  const now = then.find((x) => x.name === p.name)!;
  const [had, will] = [emails(p.name), as(then, () => emails(p.name))];
  const [before, after] = [administrators(), as(then, administrators)];
  const { gains, loses } = mockDifference(had, will);
  const place = (all: MockPersona[]) => all.findIndex((x) => x.name === "admin");
  const ahead = (all: MockPersona[]) => all.slice(0, place(all)).map((x) => x.name);
  const refusal = parts.order ? REFUSED.order : p.name === "admin" ? REFUSED.roles : REFUSED.other;
  return {
    refused: after === 0 ? refusal : undefined, people: will.length, gain: gains.length, gain_first: firstOnes(gains), lose: loses.length, lose_first: firstOnes(loses),
    by_hand: as(then, () => mockPeopleOf.all.filter((x) => will.includes(x.email) && handOf(x, p.name)).length),
    administrators_now: before, administrators_after: after, given_by: as(then, () => mockGivenBy(now)), use: mockUse([now]),
    tools: mockDifference(mockToolsFor([p]), mockToolsFor([now])), connections: mockDifference(mockConnectionsFor([p]), mockConnectionsFor([now])),
    before_administrator: then.filter((x) => ahead(then).includes(x.name) && !ahead(mockAccess.personas).includes(x.name)).map(mockRef), renumbered: [], from_file: [],
  };
}

const rolesInFile = (p: MockPersona) => (p.name === "data-engineer" ? ["data_engineer", "analytics"] : p.roles);

/** What deleting does, or going back to the file. */
export function mockRemoval(p: MockPersona) {
  const toFile = p.set_in === "both";
  const then = toFile ? mockAccess.personas.map((x) => (x === p ? { ...p, roles: rolesInFile(p) } : x)) : mockAccess.personas.filter((x) => x !== p);
  const had = holders(p);
  const { gains, loses } = mockDifference(had.map((x) => x.email), as(then, () => emails(p.name)));
  return {
    to_file: toFile, people: had.length, lose: loses.length, lose_first: firstOnes(loses), gain: gains.length, gain_first: firstOnes(gains), no_other: as(then, () => had.filter((x) => mockHeldNow(x).length === 0).length), by_hand: had.filter((x) => handOf(x, p.name)).length,
    roles_gone: toFile ? p.roles.filter((r) => !rolesInFile(p).includes(r)) : [], roles_back: toFile ? rolesInFile(p).filter((r) => !p.roles.includes(r)) : [], references: mockReferences(p), for: forOf(p),
  };
}

export function mockMember(p: MockPersona, x: MockPerson) {
  const held = mockHeld(x);
  const here = held.find((h) => h.name === p.name);
  const roles = here?.roles ?? [];
  const last = p.name === "admin" && administrators() === 1 && mockAdministers(held);
  return {
    email: x.email, first_name: x.first_name || undefined, last_name: x.last_name || undefined, roles, by_hand: handOf(x, p.name), also: held.filter((h) => h.name !== p.name).map(mockRef), counted: here !== undefined, instead: instead(x, p.name),
    not_removable: last ? "At least one administrator is required. Add another person to this persona first." : roles.length ? `The role ${roles.join(" or ")} assigns this persona. Remove the role in your sign-in system or on the page of the user` : undefined,
    version: String(x.version),
  };
}

/** Everybody who has it, and those who were added and do not have it yet. */
export const mockMembers = (p: MockPersona) => mockPeopleOf.all.filter((x) => mockHeldNow(x).some((h) => h.name === p.name) || (handOf(x, p.name) && x.not_confirmed)).map((x) => mockMember(p, x));
export const mockMemberName = (m: { first_name?: string; last_name?: string; email: string }) => `${m.first_name ?? ""} ${m.last_name ?? ""}`.trim() || m.email;

export function mockCompared(p: MockPersona) {
  const at = mockAccess.personas.indexOf(p);
  return {
    ...mockPersonaRow(p), tools: mockToolsFor([p]), connections: mockConnectionsFor([p]), portal: effectivePortal(p), sharing: p.allow_sharing && !p.external, messages: p.message_people && !p.external, api_rules: p.api_routes.length,
    own_description: Boolean(p.description_prefix ?? p.description_override), own_instructions: Boolean(p.agent_instructions_suffix ?? p.agent_instructions_override), rank: { position: at + 1, of: mockAccess.personas.length },
  };
}

function effectivePortal(p: MockPersona): ResolvedPortal {
  if (p.name === "admin") return FULL_PORTAL;
  const set = { ...FULL_PORTAL, uploads: false, ...p.portal, external: p.external };
  if (!p.external) return set;
  return { ...set, assets: "shared", resources: set.resources === "none" ? "none" : "shared", knowledge: "none", catalog: "none", apis: "none", scratch_tables: "none", external_files: "none", search: false, prompts: false, automations: false, sites: false, memory: false, verify_assets: false };
}

const NEEDS: Record<string, string> = { api: "api_invoke_endpoint", graphql: "graphql_query" };

const routeFits = (r: MockRoute, op: { method: string; path: string }) =>
  (!r.methods?.length || r.methods.some((m) => mockFits(m, op.method))) && (!r.paths?.length || r.paths.some((x) => x === op.path || mockFits(x, op.path)));

function routeDecision(p: MockPersona, connection: string, op: { method: string; path: string }) {
  const about = p.api_routes.map((r, i) => ({ r, i })).filter(({ r }) => mockFits(r.connection, connection));
  if (about.length === 0) return { decision: "open", rule_index: -1 };
  const no = about.find(({ r }) => r.action === "deny" && routeFits(r, op));
  if (no) return { decision: "rule_deny", rule_index: no.i };
  const yes = about.find(({ r }) => r.action !== "deny" && routeFits(r, op));
  return yes ? { decision: "rule_allow", rule_index: yes.i } : { decision: "rule_nomatch", rule_index: -1 };
}

const says = (d: { can: boolean; why?: string; rule?: string }) => {
  if (d.can) return "allow";
  return d.why === "denies" ? "deny" : d.why === "external" ? "external" : "none";
};

/** What a persona, saved or not, lets its people reach. */
export function mockReport(body: Partial<MockPersona> & { name: string }) {
  const p = { ...plain, ...body } as MockPersona;
  const connections = mockConnectionsOnce.map((c) => {
    const d = mockConnection({ ...p, external: false }, c.name);
    return { name: c.name, kind: c.kind, decision: says(d), matched: d.rule, exact: d.rule === c.name, scratch: c.name === "acme-warehouse" ? { catalog: "scratch", schema: "uploads" } : undefined, used_by_channels: c.name === "acme-legacy-hive" ? ["store-alerts"] : [] };
  });
  const allowed = (name: string) => !p.external && connections.some((c) => c.name === name && c.decision === "allow");
  const tools = mockToolsOnce.map((t) => {
    const d = mockTool(p, t.name);
    return { name: t.name, kind: t.kind, decision: says(d), matched: d.rule, exact: d.rule === t.name, connections: t.connections.map((name) => ({ name, allowed: allowed(name) })), callable: mockCanUse(p, t) };
  });
  const operations = mockOperations().connections.filter((c) => p.external || allowed(c.name)).flatMap((c) => c.operations.map((op) => {
    const d = p.external ? { decision: "external", rule_index: -1 } : routeDecision(p, c.name, op);
    return { connection: c.name, method: op.method, path: op.path, ...d, callable: (d.decision === "open" || d.decision === "rule_allow") && mockTool(p, NEEDS[c.kind]!).can };
  }));
  return {
    is_admin: p.name === "admin", admin_persona: "admin", account_type: p.external ? "external" : p.service_account ? "automated" : "internal", calls_excluded_by_config: false,
    assignment: { roles: p.roles, role_mapping: [], folder_reader_roles: p.roles, members_write_folder: true, role_overlaps: [] },
    tools: { total: tools.length, callable: tools.filter((t) => t.callable).length, items: tools },
    connections: { total: connections.length, allowed: connections.filter((c) => c.decision === "allow").length, items: connections },
    api_operations: { total: operations.length, callable: operations.filter((o) => o.callable).length, items: operations },
    scratch: [], portal: { stored: p.portal, effective: effectivePortal(p), capped_by_external: [] }, sharing: p.name === "admin" || (p.allow_sharing && !p.external), message_people: p.name === "admin" || (p.message_people && !p.external), people_per_hour: 100, resource_scopes: [],
    references: mockPersonaOf(p.name) ? mockReferences(mockPersonaOf(p.name)!) : mockReferences(p), unscoped: { any_caller_endpoints: 3, anyone_endpoints: 2 },
  };
}

const plain = { external: false, service_account: false, roles: [], mapped: [], allow_tools: [], deny_tools: [], allow_connections: [], deny_connections: [], api_routes: [], portal: {}, allow_sharing: true, message_people: false };

/** A new persona, empty or with what another one has. */
export const mockNewPersona = (b: { name: string; display_name: string; description: string; for: string; from?: string; roles: string[] }, by: string): MockPersona => {
  const from = b.from ? mockPersonaOf(b.from) : undefined;
  return {
    ...plain, portal: { ...FULL_PORTAL, external_files: "none", verify_assets: false }, ...from, name: b.name, display_name: b.display_name, description: b.description, external: b.for === "external", service_account: b.for === "program",
    roles: b.roles, mapped: [], set_in: "portal", changed_at: new Date().toISOString(), changed_by: by, version: 1,
  };
};
