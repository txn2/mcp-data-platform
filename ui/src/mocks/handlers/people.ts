import { http, HttpResponse } from "msw";
import type {
  AccessReport,
  Account,
  AddPersonInput,
  CombineMode,
  CombinePreview,
  PeopleList,
  PersonDetail,
  PersonaPeople,
  PersonasSettings,
} from "@/api/admin/types";
import { mockPeople } from "../data/people";
import { mockPersonas } from "../data/personas";

// People (#2269, #2882, #2883): the admin routes under /api/v1/admin/people,
// Settings > Personas, a persona's People tab, and the caller's own account.

const ADMIN = "/api/v1/admin";
const people: PersonDetail[] = structuredClone(mockPeople);
let combine: CombineMode = "all";

function find(email: string): PersonDetail | undefined {
  const e = decodeURIComponent(email).toLowerCase();
  return people.find((p) => p.email === e || p.aliases.includes(e) || p.primary_email === e);
}

const NO_MOVES = { shares: 0, view_shares: 0, site_grants: 0, addresses: 0, directory_entry: false };

/**
 * aliasCheck is what adding address finds (#2894): a person's own address,
 * one held as another's alias, or, for an address with "shared" in it, what
 * would move.
 */
function aliasCheck(address: string): { moves: typeof NO_MOVES; refusal?: { code: string; detail: string; alias: object } } {
  const holder = people.find((x) => x.aliases.includes(address));
  if (holder) {
    return { moves: NO_MOVES, refusal: { code: "address_held", detail: `this address belongs to ${holder.email}; remove it from them first`, alias: { signed_in: false, held_by: holder.email, moves: NO_MOVES } } };
  }
  if (find(address)) {
    const alias = { signed_in: true, last_seen_at: "2026-11-30T10:00:00Z", moves: NO_MOVES };
    return { moves: NO_MOVES, refusal: { code: "address_signed_in", detail: "someone has signed in with this address, so it is a person of its own and can't become another person's address", alias } };
  }
  if (address.includes("shared")) return { moves: { shares: 3, view_shares: 1, site_grants: 1, addresses: 1, directory_entry: true } };
  return { moves: NO_MOVES };
}

function refused(status: number, code: string, detail: string, seen?: object) {
  return HttpResponse.json({ type: "about:blank", title: "Refused", status, detail, code, seen }, { status });
}

const ref = (name: string) => {
  const p = mockPersonas.find((x) => x.name === name);
  return { name, display_name: p?.display_name ?? name, external: p?.external || undefined };
};

/**
 * resolve works out what p holds: the identity provider's personas, and for an
 * address that is not unverified the ones assigned here and the ones roles
 * added here give (#3561).
 */
function resolve(p: PersonDetail): PersonDetail {
  p.role_grants = [
    ...p.role_grants.filter((g) => !g.assigned),
    ...p.assigned_roles.map((a) => ({ role: a.role, persona: mockPersonas.find((x) => x.roles.includes(a.role))?.name, assigned: true })),
  ];
  const added = p.email_verified === false ? [] : [...p.assigned_personas, ...p.role_grants.filter((g) => g.assigned && g.persona).map((g) => ref(g.persona!))];
  p.source = p.no_access ? "no_access" : p.assigned_personas.length > 0 ? "assigned" : "identity_provider";
  p.personas = p.no_access
    ? []
    : [...p.identity_provider_personas, ...added].filter((r, i, all) => all.findIndex((x) => x.name === r.name) === i);
  return p;
}

function assign(p: PersonDetail, personas: string[]): void {
  p.assigned_personas = personas.map(ref);
  p.persona_assignments = personas.map((persona) => ({ persona, assigned_by: "lisa.chang@example.com", assigned_at: new Date().toISOString() }));
}

function matches(p: PersonDetail, filter: string): boolean {
  switch (filter) {
    case "assigned":
      return p.source === "assigned";
    case "identity_provider":
      return p.source === "identity_provider";
    case "not_signed_in":
      return !p.signed_in;
    case "no_access":
      return p.source === "no_access";
    default:
      return true;
  }
}

function list(url: URL): PeopleList {
  const q = url.searchParams.get("q")?.toLowerCase() ?? "";
  const filter = url.searchParams.get("filter") ?? "all";
  const searched = people.filter(
    (p) => !q || `${p.first_name} ${p.last_name} ${p.email} ${p.aliases.join(" ")}`.toLowerCase().includes(q),
  );
  const shown = searched.filter((p) => matches(p, filter));
  return {
    people: shown,
    total: shown.length,
    combine,
    counts: {
      all: searched.length,
      assigned: searched.filter((p) => matches(p, "assigned")).length,
      identity_provider: searched.filter((p) => matches(p, "identity_provider")).length,
      not_signed_in: searched.filter((p) => matches(p, "not_signed_in")).length,
      no_access: searched.filter((p) => matches(p, "no_access")).length,
    },
  };
}

function holdsAdmin(p: PersonDetail): boolean {
  return p.source !== "no_access" && p.personas.some((r) => r.name === "admin");
}

function lastAdmin(p: PersonDetail): boolean {
  return holdsAdmin(p) && people.filter(holdsAdmin).length === 1;
}

function access(p: PersonDetail): AccessReport {
  const names = p.personas.map((r) => r.name);
  const first = names[0] ?? "";
  const second = names[1] ?? first;
  return {
    email: p.email,
    personas: p.personas,
    combined: names.length > 1,
    tools: [
      { name: "trino_query", granted_by: first ? [first] : [], rule: "allow trino_*", not_granted: [] },
      { name: "save_asset", granted_by: names, rule: "allow *", not_granted: [] },
      { name: "manage_site", granted_by: [], not_granted: names.map((n, i) => ({ persona: n, why: i === 0 ? "denies" : "not_allowed", rule: "deny manage_*" })) },
    ],
    connections: [
      { name: "warehouse", granted_by: first ? [first] : [], not_granted: [] },
      { name: "inventory-api", granted_by: second ? [second] : [], not_granted: [] },
      { name: "erp", granted_by: [], not_granted: [] },
    ],
    portal: [
      { area: "Resources", level: "Manage", granted_by: [second].filter(Boolean) },
      { area: "Knowledge", level: "Read", granted_by: names },
    ],
    split: names.length > 1 ? { tool: "trino_query", connection: "inventory-api", tool_from: first, connection_from: second } : undefined,
  };
}

const ROLE_SHAPE = /^[A-Za-z0-9._:-]{1,128}$/;

/** roleRefusal is the refusal adding role meets (#2902), if any. */
function roleRefusal(role: string): { code: string; detail: string } | undefined {
  if (role.startsWith("platform-persona:")) {
    return { code: "reserved_role", detail: "roles starting with platform-persona: are how the platform marks assigned personas; assign the persona instead" };
  }
  if (!ROLE_SHAPE.test(role)) return { code: "role_shape", detail: "a role is 1 to 128 letters, digits and . _ - : as an identity provider would send it" };
  return undefined;
}

/** roleCheck is what adding role to p would change: a persona listing it, and automations for a role naming "report". */
function roleCheck(p: PersonDetail, role: string) {
  const assigned = p.source === "assigned";
  const unverified = p.email_verified === false;
  const personas = unverified
    ? []
    : mockPersonas.filter((x) => x.roles.includes(role) && !p.personas.some((h) => h.name === x.name)).map((x) => ref(x.name));
  const automations = role.includes("report") ? ["Month-end export", "Ledger check"] : role.includes("pipeline") ? ["Weekly pipeline"] : [];
  const persona_folders = mockPersonas.filter((x) => x.roles.includes(role)).map((x) => ref(x.name));
  return { role, personas, personas_assigned: assigned, unverified_address: unverified, persona_folders, automations };
}

export const peopleHandlers = [
  http.get(`${ADMIN}/people`, ({ request }) => HttpResponse.json(list(new URL(request.url)))),

  http.post(`${ADMIN}/people`, async ({ request }) => {
    const in_ = (await request.json()) as AddPersonInput;
    const email = in_.email.trim().toLowerCase();
    if (!email.includes("@")) return refused(400, "not_an_address", "enter an email address");
    if (find(email)) return refused(409, "address_seen", "this address already signs in as someone; open their page instead", { person: true, signed_in: true, alias: false, primary: false, bound_keys: 0, shares: 0 });
    const p: PersonDetail = {
      email, primary_email: email, first_name: in_.first_name, last_name: in_.last_name, aliases: [],
      personas: [], assigned_personas: [], persona_assignments: [], source: "identity_provider",
      identity_provider_roles: [], signed_in: false, addresses: [], notify_to: "", role_grants: [], identity_provider_personas: [], assigned_roles: [],
    };
    assign(p, in_.personas);
    people.push(resolve(p));
    return HttpResponse.json(p, { status: 201 });
  }),

  http.get(`${ADMIN}/people/:email`, ({ params }) => {
    const p = find(String(params.email));
    return p ? HttpResponse.json(p) : refused(404, "", "no such person");
  }),

  http.put(`${ADMIN}/people/:email/personas`, async ({ params, request }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const { personas } = (await request.json()) as { personas: string[] };
    if (personas.length === 0) return refused(400, "no_personas", "choose at least one persona; to take every assigned persona away, remove the assigned personas");
    if (lastAdmin(p) && !personas.includes("admin") && !p.identity_provider_personas.some((r) => r.name === "admin")) return refused(409, "last_administrator", "this is the only person who can reach Administrator; give Administrator to someone else first");
    assign(p, personas);
    return HttpResponse.json(resolve(p));
  }),

  http.delete(`${ADMIN}/people/:email/personas`, ({ params }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    assign(p, []);
    return HttpResponse.json(resolve(p));
  }),

  http.put(`${ADMIN}/people/:email/no-access`, ({ params }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    if (lastAdmin(p)) return refused(409, "last_administrator", "this is the only person who can reach Administrator; give Administrator to someone else first");
    p.no_access = { by: "lisa.chang@example.com", at: new Date().toISOString() };
    return HttpResponse.json(resolve(p));
  }),

  http.delete(`${ADMIN}/people/:email/no-access`, ({ params }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    p.no_access = undefined;
    return HttpResponse.json(resolve(p));
  }),

  http.get(`${ADMIN}/people/:email/roles/check`, ({ params, request }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const role = (new URL(request.url).searchParams.get("role") ?? "").trim();
    const refusal = roleRefusal(role);
    if (refusal) return HttpResponse.json({ role, personas: [], personas_assigned: p.source === "assigned", unverified_address: p.email_verified === false, persona_folders: [], automations: [], refused: refusal });
    return HttpResponse.json(roleCheck(p, role));
  }),

  http.post(`${ADMIN}/people/:email/roles`, async ({ params, request }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const role = ((await request.json()) as { role: string }).role.trim();
    const refusal = roleRefusal(role);
    if (refusal) return refused(400, refusal.code, refusal.detail);
    if (!p.assigned_roles.some((r) => r.role === role)) {
      p.assigned_roles = [...p.assigned_roles, { role, assigned_by: "lisa.chang@example.com", assigned_at: new Date().toISOString() }].sort((a, b) => a.role.localeCompare(b.role));
    }
    return HttpResponse.json(resolve(p));
  }),

  http.delete(`${ADMIN}/people/:email/roles/:role`, ({ params }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const role = decodeURIComponent(String(params.role));
    if (!p.assigned_roles.some((r) => r.role === role)) return refused(400, "role_not_held", `${p.email} was not assigned "${role}" in the platform`);
    if (role === "admin" && lastAdmin(p)) return refused(409, "last_administrator", "this is the only person who can reach Administrator; give Administrator to someone else first");
    p.assigned_roles = p.assigned_roles.filter((r) => r.role !== role);
    return HttpResponse.json(resolve(p));
  }),

  http.get(`${ADMIN}/people/:email/addresses/check`, ({ params, request }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const address = (new URL(request.url).searchParams.get("address") ?? "").trim().toLowerCase();
    const check = aliasCheck(address);
    return HttpResponse.json({ address, moves: check.moves, ...(check.refusal ? { refused: check.refusal } : {}) });
  }),

  http.post(`${ADMIN}/people/:email/addresses`, async ({ params, request }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const address = ((await request.json()) as { address: string }).address.trim().toLowerCase();
    const check = aliasCheck(address);
    if (check.refusal) {
      return HttpResponse.json({ type: "about:blank", title: "Conflict", status: 409, detail: check.refusal.detail, code: check.refusal.code, alias: check.refusal.alias }, { status: 409 });
    }
    p.aliases.push(address);
    p.addresses.push({ address, added_by: "lisa.chang@example.com", added_at: new Date().toISOString() });
    return HttpResponse.json(p, { status: 201 });
  }),

  http.delete(`${ADMIN}/people/:email/addresses/:address`, ({ params }) => {
    const p = find(String(params.email));
    const address = decodeURIComponent(String(params.address));
    if (!p || !p.aliases.includes(address)) return refused(404, "", "no such person");
    if (p.primary_email === address) return refused(409, "remove_primary", "make another address primary before removing this one");
    p.aliases = p.aliases.filter((a) => a !== address);
    p.addresses = p.addresses.filter((a) => a.address !== address);
    return HttpResponse.json(p);
  }),

  http.put(`${ADMIN}/people/:email/primary`, async ({ params, request }) => {
    const p = find(String(params.email));
    if (!p) return refused(404, "", "no such person");
    const address = ((await request.json()) as { address: string }).address;
    if (address !== p.email && !p.aliases.includes(address)) return refused(400, "not_an_address", "this is not one of the person's addresses");
    p.primary_email = address;
    return HttpResponse.json(p);
  }),

  http.get(`${ADMIN}/people/:email/access`, ({ params }) => {
    const p = find(String(params.email));
    return p ? HttpResponse.json(access(p)) : refused(404, "", "no such person");
  }),

  http.get(`${ADMIN}/personas/:name/people`, ({ params }) => {
    const name = String(params.name);
    const holders = people.filter((p) => p.source !== "no_access" && p.personas.some((r) => r.name === name));
    const body: PersonaPeople = {
      persona: name,
      assigned: people.filter((p) => !p.no_access && p.assigned_personas.some((r) => r.name === name)).map((p) => p.email),
      roles: mockPersonas.find((p) => p.name === name)?.roles ?? [],
      signed_in_with: people.filter((p) => !p.no_access && p.identity_provider_personas.some((r) => r.name === name)).length,
      held_with: holders
        .filter((p) => p.personas.length > 1)
        .map((p) => ({ email: p.email, also: p.personas.filter((r) => r.name !== name).map((r) => r.name) })),
    };
    return HttpResponse.json(body);
  }),

  http.get(`${ADMIN}/settings/personas`, () => HttpResponse.json({ combine } satisfies PersonasSettings)),

  http.put(`${ADMIN}/settings/personas`, async ({ request }) => {
    combine = ((await request.json()) as { combine: CombineMode }).combine;
    return HttpResponse.json({ combine, updated_by: "lisa.chang@example.com", updated_at: new Date().toISOString() } satisfies PersonasSettings);
  }),

  http.get(`${ADMIN}/settings/personas/preview`, ({ request }) => {
    const to = (new URL(request.url).searchParams.get("combine") ?? "all") as CombineMode;
    const several = people.filter((p) => !p.no_access && p.identity_provider_personas.length > 1);
    const body: CombinePreview = {
      combine: to,
      changes: several.map((p) => ({
        email: p.email,
        name: `${p.first_name} ${p.last_name}`.trim(),
        personas: p.identity_provider_personas.map((r) => r.name),
        gains_connections: to === "all" ? ["inventory-api"] : [],
        loses_connections: to === "all" ? [] : ["inventory-api"],
        gains_tools: to === "all" ? 4 : 0,
        loses_tools: to === "all" ? 0 : 4,
      })),
    };
    return HttpResponse.json(body);
  }),

  http.get("/api/v1/portal/me/account", () => {
    const p = people[0]!;
    const body: Account = {
      email: p.email, primary_email: p.primary_email, personas: p.personas,
      source: p.source === "assigned" ? "assigned" : "identity_provider",
      addresses: p.addresses, notify_to: p.notify_to,
    };
    return HttpResponse.json(body);
  }),

  http.put("/api/v1/portal/me/notify-to", async ({ request }) => {
    const p = people[0]!;
    const address = ((await request.json()) as { address: string }).address;
    p.notify_to = address === p.primary_email ? "" : address;
    return HttpResponse.json({
      email: p.email, primary_email: p.primary_email, personas: p.personas,
      source: p.source === "assigned" ? "assigned" : "identity_provider", addresses: p.addresses, notify_to: p.notify_to,
    } satisfies Account);
  }),
];
