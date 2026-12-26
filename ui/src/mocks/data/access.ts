import { FULL_PORTAL, type PortalAccess } from "@/lib/portalAccess";
import { matcher } from "@/lib/rulePattern";
import { mockPersonaDetails } from "./personas";
import { mockConnections, mockTools } from "./system";

// Who may use what (#3479 to #3489): the personas, tools and connections that
// the mock pages of people, personas, keys and secrets all decide from, as the
// server does. A change on one page is seen on the others.

export interface MockRoute {
  connection: string;
  methods?: string[];
  paths?: string[];
  action?: string;
}

export interface MockPersona {
  name: string;
  display_name: string;
  description: string;
  external: boolean;
  service_account: boolean;
  roles: string[];
  /** Roles that the configuration file maps to it. */
  mapped: string[];
  allow_tools: string[];
  deny_tools: string[];
  allow_connections: string[];
  deny_connections: string[];
  api_routes: MockRoute[];
  portal: PortalAccess;
  allow_sharing: boolean;
  message_people: boolean;
  description_prefix?: string;
  description_override?: string;
  agent_instructions_suffix?: string;
  agent_instructions_override?: string;
  set_in: "portal" | "file" | "both";
  changed_at?: string;
  changed_by?: string;
  version: number;
}

export interface MockThing {
  name: string;
  title: string;
  kind: string;
}

const ago = (days: number) => new Date(Date.now() - days * 86_400_000).toISOString();
export const mockAgo = ago;

const TITLES: Record<string, string> = {
  trino_query: "Run a query", trino_describe_table: "Describe a table", trino_browse: "Browse tables", trino_explain: "Explain a query",
  api_invoke_endpoint: "Call an API", graphql_query: "Ask a GraphQL service", search: "Search", fetch: "Open a result", s3_list: "List files", s3_object: "Read a file", save_asset: "Save an asset", memory_capture: "Remember something",
  crm_search_accounts: "Search accounts", crm_get_account: "Read an account", crm_list_opportunities: "List opportunities",
};

/** The tools of the platform beside those that a connection brings. */
const OWN_TOOLS = [
  { name: "search", kind: "search", connections: [] }, { name: "fetch", kind: "search", connections: [] },
  { name: "api_invoke_endpoint", kind: "api", connections: ["acme-billing-api", "acme-ledger-api"] }, { name: "graphql_query", kind: "graphql", connections: ["acme-orders-graphql"] },
];

/** Every tool once, with the connections that have it. */
export const mockToolsOnce: (MockThing & { connections: string[] })[] = [
  ...[...new Set(mockTools.map((t) => t.name))].map((name) => {
    const all = mockTools.filter((t) => t.name === name);
    return { name, kind: all[0]!.kind, connections: all.map((t) => t.connection).filter((c) => c !== "" && c !== "acme-platform") };
  }),
  ...OWN_TOOLS.filter((o) => !mockTools.some((t) => t.name === o.name)),
].sort((a, b) => a.name.localeCompare(b.name)).map((t) => ({ ...t, title: TITLES[t.name] ?? t.name }));

/** The connections that tools use, and the ones whose operations are called. */
export const mockConnectionsOnce: MockThing[] = [
  ...mockConnections.filter((c) => c.kind !== "platform").map((c) => ({ name: c.connection, title: c.connection, kind: c.kind })),
  ...["acme-billing-api", "acme-ledger-api"].map((name) => ({ name, title: name, kind: "api" })),
  { name: "acme-orders-graphql", title: "acme-orders-graphql", kind: "graphql" },
  { name: "acme-shop", title: "acme-shop", kind: "appdb" },
].sort((a, b) => a.name.localeCompare(b.name));

const CONNECTIONS: Record<string, { allow: string[]; deny?: string[] }> = {
  admin: { allow: ["*"] },
  "data-engineer": { allow: ["acme-*"], deny: ["acme-crm-gateway"] },
  "inventory-analyst": { allow: ["acme-warehouse", "acme-data-lake", "acme-billing-api"] },
  "regional-director": { allow: ["acme-warehouse"] },
  "finance-executive": { allow: ["acme-billing-api", "acme-ledger-api"] },
  "store-manager": { allow: ["acme-warehouse"] },
};

function seeded(name: string, i: number): MockPersona {
  const d = mockPersonaDetails[name]!;
  const { allow, deny = [] } = CONNECTIONS[name] ?? { allow: [] };
  return {
    name, display_name: d.display_name, description: d.description ?? "", external: false, service_account: false,
    roles: [...d.roles], mapped: name === "data-engineer" ? ["etl-team"] : [],
    allow_tools: [...d.allow_tools], deny_tools: [...d.deny_tools], allow_connections: allow, deny_connections: deny,
    api_routes: name === "finance-executive" ? [{ connection: "acme-billing-api", methods: ["GET"], action: "allow" }, { connection: "acme-ledger-api", methods: ["DELETE"], paths: ["/entries/*"], action: "deny" }] : [],
    portal: { ...FULL_PORTAL, ...(name === "admin" ? {} : { external_files: "none", verify_assets: false, scratch_tables: "list" }) },
    allow_sharing: true, message_people: name === "data-engineer",
    description_prefix: d.context?.description_prefix, agent_instructions_suffix: d.context?.agent_instructions_suffix,
    set_in: (["file", "both", "portal"] as const)[i % 3]!, changed_at: i % 3 === 0 ? undefined : ago(i * 9 + 1), changed_by: i % 3 === 0 ? undefined : "lisa.chang@example.com", version: 1,
  };
}

const plain = { mapped: [], allow_tools: [], deny_tools: [], allow_connections: [], deny_connections: [], api_routes: [], allow_sharing: false, message_people: false, version: 1 };

const start = (): MockPersona[] => [
  ...["admin", "data-engineer", "finance-executive", "regional-director", "inventory-analyst", "store-manager"].map(seeded),
  { ...plain, name: "delivery-partner", display_name: "Delivery Partner", description: "The people of the companies that deliver for us.", external: true, service_account: false, roles: ["delivery"], portal: { assets: "shared", resources: "shared", knowledge: "none", catalog: "none", apis: "none", scratch_tables: "none", feedback: true, prompts: false, automations: false, sites: false, search: false, memory: false, download: true, uploads: true, history: false, external_files: "none", verify_assets: false }, set_in: "portal", changed_at: ago(40), changed_by: "sarah.chen@example.com" },
  { ...plain, name: "nightly-imports", display_name: "Nightly imports", description: "For the programs that load the files of the suppliers.", external: false, service_account: true, roles: ["imports"], allow_tools: ["trino_*", "s3_*"], allow_connections: ["acme-staging", "acme-data-lake"], portal: { ...FULL_PORTAL, external_files: "none", verify_assets: false }, set_in: "portal", changed_at: ago(3), changed_by: "sarah.chen@example.com" },
  { ...plain, name: "seasonal-staff", display_name: "Seasonal staff", description: "", external: false, service_account: false, roles: [], allow_tools: ["search", "trino_query", "crm_*"], allow_connections: ["acme-staging"], portal: { ...FULL_PORTAL, automations: false, external_files: "none", verify_assets: false }, set_in: "portal", changed_at: ago(200), changed_by: "david.park@example.com" },
];

/** The personas in their order: the first that a role gives comes first. */
export const mockAccess: { personas: MockPersona[]; combined: boolean } = { personas: start(), combined: true };

export const mockResetPersonas = () => { mockAccess.personas = start(); };
export const mockPersonaOf = (name: string) => mockAccess.personas.find((p) => p.name === name);
export const mockRef = (p: { name: string; display_name: string }) => ({ name: p.name, display_name: p.display_name });

const shapes = new Map<string, (name: string) => boolean>();
/** Whether a rule fits a name, as the server reads it. */
export function mockFits(rule: string, name: string) {
  const fits = shapes.get(rule) ?? matcher(rule);
  shapes.set(rule, fits);
  return fits(name);
}

export interface MockDecision {
  can: boolean;
  why?: "no_rule" | "denies" | "external";
  rule?: string;
}

const decide = (allow: string[], deny: string[], name: string): MockDecision => {
  const no = deny.find((r) => mockFits(r, name));
  if (no) return { can: false, why: "denies", rule: no };
  const yes = allow.find((r) => mockFits(r, name));
  return yes ? { can: true, rule: yes } : { can: false, why: "no_rule" };
};

type Rules = Pick<MockPersona, "allow_tools" | "deny_tools" | "allow_connections" | "deny_connections" | "external">;
export const mockTool = (p: Rules, name: string) => (p.external ? { can: false, why: "external" as const } : decide(p.allow_tools, p.deny_tools, name));
export const mockConnection = (p: Rules, name: string) => (p.external ? { can: false, why: "external" as const } : decide(p.allow_connections, p.deny_connections, name));

/** A tool can be used when the same persona allows it and one of its connections. */
export const mockCanUse = (p: Rules, tool: { name: string; connections: string[] }) =>
  mockTool(p, tool.name).can && (tool.connections.length === 0 || tool.connections.some((c) => mockConnection(p, c).can));

export const mockToolsFor = (personas: Rules[]) => mockToolsOnce.filter((t) => personas.some((p) => mockCanUse(p, t))).map((t) => t.name);
export const mockConnectionsFor = (personas: Rules[]) => mockConnectionsOnce.filter((c) => personas.some((p) => mockConnection(p, c.name).can)).map((c) => c.name);

export const mockUse = (personas: Rules[]) => ({
  tools: mockToolsFor(personas).length, tools_total: mockToolsOnce.length, connections: mockConnectionsFor(personas).length, connections_total: mockConnectionsOnce.length,
});

/** The personas that these roles give. An external one stands alone. */
export function mockPersonasFor(roles: string[]): MockPersona[] {
  const all = mockAccess.personas.filter((p) => [...p.roles, ...p.mapped].some((r) => roles.includes(r)));
  const external = all[0]?.external ? all.slice(0, 1) : [];
  return external.length > 0 ? external : all.filter((p) => !p.external);
}

export const mockAdministers = (personas: { name: string }[]) => personas.some((p) => p.name === "admin");

/** What is gained and lost between two sets of names. */
export const mockDifference = (before: string[], after: string[]) => ({ gains: after.filter((x) => !before.includes(x)), loses: before.filter((x) => !after.includes(x)) });

/** What a persona or a role called something else is refused with. */
export const mockLastAdministrator = "At least one administrator is required. Assign the persona “Administrator” to another person first.";
