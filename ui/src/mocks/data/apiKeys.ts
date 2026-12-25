import type { ApiKey, KeyAccess, KeyState } from "@/api/admin/hooks/apiKeys";
import { mockAccess, mockAdministers, mockAgo as ago, mockPersonasFor, mockRef, mockUse, type MockPersona } from "./access";
import { MOCK_ME, mockFullName, mockPersonOf, mockPersonasOf } from "./accessPeople";

// Keys (#3486). What a key can do is worked out from its roles, or from its
// owner, when it is asked for.

export interface MockKey {
  name: string;
  description: string;
  owner?: string;
  contact?: string;
  roles: string[];
  set_in: "portal" | "file";
  expires_at?: string;
  last_used_at?: string;
  calls: number;
  created_at?: string;
  created_by?: string;
  reserved_name?: boolean;
  attention?: ApiKey["attention"];
  attributes?: Record<string, string>;
  version: number;
}

const key = (name: string, description: string, more: Partial<MockKey>): MockKey => ({ name, description, roles: [], set_in: "portal", calls: 0, version: 1, created_by: MOCK_ME, created_at: ago(20), ...more });
const LONG = "Copies the orders, the stock and the prices of every district from the store systems into the warehouse, checks them against the day before and reports what is missing. ";

const start = (): MockKey[] => [
  key("shop-sync", "Copies new orders from the shop every minute", { contact: "ops@example.com", roles: ["store_manager"], set_in: "file", last_used_at: ago(0), calls: 9840, created_at: undefined, created_by: undefined }),
  key("release-pipeline", "Puts new versions of our sites online", { contact: "david.park@example.com", roles: ["admin"], expires_at: ago(-21), last_used_at: ago(0.13), calls: 46, created_at: ago(69) }),
  key("Nightly export", "Writes the sales files at night", { contact: "exports@example.com", roles: ["data_engineer"], expires_at: ago(-3), last_used_at: ago(0.62), calls: 312, created_by: "lisa.chang@example.com", created_at: ago(87) }),
  key("Store tablet", "The tablet at the desk of each store", { contact: "marcus.johnson@example.com", roles: ["store_manager"], expires_at: ago(-200), last_used_at: ago(0.01), calls: 5310, created_at: ago(165) }),
  key("old-dashboard", "", { roles: ["bi-viewer"], created_by: "lisa.chang@example.com", created_at: ago(640) }),
  key("courier-trial", "Trial with the courier company in October", { contact: "dispatch@courier.example", roles: ["inventory_analyst"], expires_at: ago(52), last_used_at: ago(55), created_at: ago(82) }),
  key("partner-portal", "For the companies that deliver for us", { roles: ["delivery"], created_at: ago(30) }),
  key("Spreadsheet on my laptop", "", { owner: "david.park@example.com", expires_at: ago(-61), last_used_at: ago(0.02), calls: 214, created_by: "david.park@example.com", created_at: ago(29) }),
  key("Editor on the work computer", "", { owner: MOCK_ME, expires_at: ago(-80), last_used_at: ago(0), calls: 58, created_at: ago(10) }),
  key("Script for the shelf labels", "", { owner: MOCK_ME, expires_at: ago(-12), last_used_at: ago(19), created_at: ago(78) }),
  key("Notebook", "", { owner: "emily.watson@example.com", last_used_at: ago(10), created_by: "emily.watson@example.com", created_at: ago(120) }),
  key("phone-sync", "", { owner: "marcus.johnson@example.com", expires_at: ago(-60), created_by: "marcus.johnson@example.com", created_at: ago(40), attention: "unconfirmed" }),
  key("store-reports", "Sends the weekly numbers to the stores", { contact: "lisa.chang@example.com", roles: ["store_manager"], last_used_at: ago(0.3), calls: 21, created_at: ago(210), attention: "was_contact" }),
  key("Contractor import", "", { owner: "kevin.wilson@example.com", expires_at: ago(-40), created_at: ago(18) }),
  key("stock-check", "For the test of the new stock report. Lena needs more than usual", { owner: "lisa.chang@example.com", roles: ["inventory_analyst"], expires_at: ago(-9), last_used_at: ago(2), calls: 17, created_at: ago(5), attributes: { tenant: "north" } }),
  key("user:legacy-laptop", "Made before names that begin with user: were kept for people’s own keys", { contact: "ops@example.com", roles: ["data_engineer"], last_used_at: ago(1), calls: 40, created_by: "lisa.chang@example.com", created_at: ago(700), reserved_name: true }),
  key("regional-operations-and-store-support-for-all-districts-nightly-synchronization-of-orders-and-stock", (LONG.repeat(3)).slice(0, 498), {
    contact: "maximiliana.theodora.featherstonehaugh.van.der.westerlaken@regional-operations.example.com",
    roles: Array.from({ length: 12 }, (_, i) => `regional-operations-and-store-support-role-${i + 1}`).concat("regional_director"), last_used_at: ago(400), calls: 12_400_000, created_at: ago(640),
    attributes: Object.fromEntries(Array.from({ length: 9 }, (_, i) => [`name-of-value-${i + 1}`, `Regional operations ${i + 1}`])),
  }),
  ...Array.from({ length: 48 }, (_, i) => key(`import-${`${i + 1}`.padStart(3, "0")}`, i % 3 ? "Loads one file of a supplier" : "", { contact: "imports@example.com", roles: ["imports"], expires_at: i % 9 === 4 ? undefined : ago(-(20 + ((i * 13) % 300))), last_used_at: i % 7 ? ago((i * 7) % 90) : undefined, calls: i % 7 ? (i * 37) % 900 : 0, created_at: ago(95 + ((i * 11) % 500)) })),
];

export const mockApiKeys: { all: MockKey[] } = { all: start() };
export const mockResetKeys = () => { mockApiKeys.all = start(); };

/** What a key with these personas can do. */
function accessOf(personas: MockPersona[], owned: boolean, blocked = false): KeyAccess {
  const at = blocked ? [] : personas;
  const external = at.some((p) => p.external);
  const none = owned ? "owner_no_persona" : "no_persona";
  return { personas: at.map(mockRef), ...mockUse(at), administrator: mockAdministers(at), nothing: external ? "external_persona" : at.length === 0 ? none : undefined };
}

export function mockKeyAccess({ owner, roles }: { owner?: string; roles: string[] }): KeyAccess {
  const person = owner ? mockPersonOf(owner) : undefined;
  if (roles.length > 0 || !person) return accessOf(mockPersonasFor(roles), false, Boolean(person?.no_access));
  return accessOf(mockPersonasOf(person), true);
}

/** The role that gives only this persona. */
export const mockOnlyRole = (persona: MockPersona) => persona.roles.find((r) => mockPersonasFor([r]).length === 1 && mockPersonasFor([r])[0] === persona);

const WEEK = 7 * 86_400_000;

function stateOf(k: MockKey, access: KeyAccess): KeyState {
  const left = k.expires_at ? new Date(k.expires_at).getTime() - Date.now() : Infinity;
  if (left <= 0) return "ended";
  if (k.owner && mockPersonOf(k.owner)?.no_access) return "owner_no_access";
  if (access.nothing) return "nothing";
  return left < WEEK ? "ends_soon" : "works";
}

export const mockOwnerOf = (email?: string): ApiKey["owner"] => {
  const p = email ? mockPersonOf(email) : undefined;
  return p && { email: p.email, first_name: p.first_name, last_name: p.last_name, no_access: p.no_access !== undefined };
};

/** One key, as the server answers it. */
export function mockKeyRow(k: MockKey): Omit<ApiKey, "id"> & { id: string } {
  const access: KeyAccess = k.attention === "unconfirmed" ? { ...accessOf([], true), nothing: "not_confirmed" } : mockKeyAccess(k);
  return {
    id: `00000000-0000-4000-8000-${`${mockApiKeys.all.indexOf(k)}`.padStart(12, "0")}`, name: k.name, label: k.name, description: k.description, belongs_to: k.owner ? "person" : "program",
    owner: mockOwnerOf(k.owner), contact: k.contact, address: k.owner ? undefined : `${k.name.toLowerCase().replace(/[^a-z0-9._-]+/g, "-")}@apikey.local`, attention: k.attention, roles: k.roles, access, state: stateOf(k, access), set_in: k.set_in, expires_at: k.expires_at, last_used_at: k.last_used_at,
    use_known_since: ago(500), calls: k.calls, created_at: k.created_at, created_by: k.created_by, made_by_owner: Boolean(k.owner) && k.owner === k.created_by, reserved_name: k.reserved_name, attributes: k.attributes, version: String(k.version),
  };
}

export const mockKeyPersonas = () => mockAccess.personas.map((p) => {
  const role = mockOnlyRole(p);
  return { ...mockRef(p), role, access: accessOf(role ? [p] : [], false) };
}).sort((a, b) => a.display_name.localeCompare(b.display_name));

/** Everything a search looks through. */
export const mockKeyText = (k: ApiKey) => {
  const maker = k.created_by ? mockPersonOf(k.created_by) : undefined;
  return [k.name, k.description, k.owner?.email, k.owner?.first_name, k.owner?.last_name, k.contact, ...k.roles, ...k.access.personas.map((p) => p.display_name), maker && mockFullName(maker)];
};
