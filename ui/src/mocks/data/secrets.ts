import type { EffectiveConnection, Secret } from "@/api/admin/types";
import type { SecretDetails, SecretReason, SecretRow, SecretState, SecretUse } from "@/api/admin/hooks/secrets";
import { mockAgo as ago, mockConnectionsOnce, mockPersonaOf } from "./access";
import { MOCK_ME } from "./accessPeople";

// Stored secrets for the demo portal (#2051, #3488). No value: the server never
// returns one. What uses a secret and what cannot is worked out from here when
// it is asked for.

/** What uses a secret: through which connection, and as which personas. */
interface MockUse {
  kind: SecretUse["kind"];
  name: string;
  via?: string;
  personas?: string[];
  /** It asks for a code. */
  code?: boolean;
  refused?: boolean;
}

export interface MockSecret extends Omit<Secret, "totp"> {
  totp?: Secret["totp"];
  value_set_at?: string;
  value_set_by?: string;
  value_ends_on?: string;
  last_used_at?: string;
  calls: number;
  uses: MockUse[];
  application?: string;
  people?: number;
  not_stored?: boolean;
  projects: { id: string; name: string; reasons: string[] }[];
  version: number;
}

const DANA = "dana.ruiz@example.com";
const OPS = "ops@example.com";
const secret = (name: string, description: string, more: Partial<MockSecret>): MockSecret => {
  const at = more.updated_at ?? ago(30);
  return { name, description, kind: "value", waiting: false, allow_connections: [], allow_personas: [], created_by: MOCK_ME, updated_by: MOCK_ME, created_at: at, updated_at: at, value_set_at: at, value_set_by: MOCK_ME, calls: 0, uses: [], projects: [], version: 1, ...more };
};
const con = (name: string, refused?: boolean): MockUse => ({ kind: "connection", name, via: name, refused });
const auto = (name: string, via: string, personas: string[] = [], code?: boolean): MockUse => ({ kind: "automation", name, via, personas, code });
const app = (name: string, via: string): MockUse => ({ kind: "application", name, via });
const day = (days: number) => ago(-days).slice(0, 10);
const TOTP = { algorithm: "SHA1", digits: 6, period: 30 };

const start = (): MockSecret[] => [
  secret("portal_password", "Sign-in for the ACME supplier portal, typed by the weekly invoice download automation.", { allow_connections: ["selenium-grid"], uses: [auto("Weekly invoice download", "selenium-grid")], updated_at: ago(79), last_used_at: ago(2), calls: 4 }),
  secret("billing_api_key", "Key the billing API wants in the request body of its export call.", { allow_connections: ["acme-billing-api"], allow_personas: ["admin", "finance-executive"], uses: [auto("Month end for finance", "acme-billing-api", ["finance-executive"])], updated_by: OPS, value_set_by: OPS, updated_at: ago(103), last_used_at: ago(1), calls: 41, projects: [{ id: "booking", name: "Booking", reasons: ["Named by BILLING_KEY in booking/prod"] }] }),
  secret("portal_mfa", "Authenticator for the ACME supplier portal's second sign-in step.", { kind: "totp", totp: TOTP, allow_connections: ["selenium-grid"], uses: [auto("Weekly invoice download", "selenium-grid", [], true)], updated_at: ago(78), last_used_at: ago(2), calls: 4 }),
  secret("reporting_service_account", "Service account reports-reader@acme-reporting.iam.gserviceaccount.com, key id 3f9a1c0be27d4a6f, backing the sheets, drive, drive exports and bigquery connections.", {
    allow_connections: ["google-sheets", "google-drive", "google-drive-exports", "bigquery-export", "search-console"], uses: ["google-sheets", "google-drive", "google-drive-exports", "bigquery-export"].map((n) => con(n)), updated_by: OPS, updated_at: ago(77), last_used_at: ago(0.1), calls: 2210,
  }),
  secret("acme-shipping-key", "API key of the shipping account", { waiting: true, allow_connections: ["acme-shipping", "acme-shipping-test"], uses: [con("acme-shipping")], created_by: DANA, created_by_agent: true, updated_by: DANA, created_at: ago(4), updated_at: ago(4), value_set_at: undefined, value_set_by: undefined }),
  secret("crm-token", "", { waiting: true, allow_connections: ["acme-crm-gateway"], created_by: OPS, updated_by: OPS, updated_at: ago(9), value_set_at: undefined, value_set_by: undefined }),
  secret("map-service-key", "Addresses and distances", { allow_connections: ["acme-maps"], uses: [con("acme-maps", true)], updated_at: ago(277), last_used_at: ago(0.02), calls: 212 }),
  secret("carrier-token", "Follows parcels on their way", { allow_connections: ["acme-courier"], uses: [con("acme-courier")], value_ends_on: day(19), updated_at: ago(6), last_used_at: ago(0.2), calls: 118 }),
  secret("old-mail-password", "Mailbox for answers to customers", { allow_connections: ["acme-crm-gateway"], uses: [auto("Refund reminders", "acme-crm-gateway", ["finance-executive"])], value_ends_on: day(-3), updated_by: OPS, updated_at: ago(368), last_used_at: ago(4), calls: 0 }),
  secret("shop-key", "Orders, returns and customers of the web shop", { allow_connections: ["acme-returns", "acme-shop"], uses: [con("acme-shop"), auto("Nightly export", "acme-shop", ["nightly-imports"])], updated_by: "lisa.chang@example.com", updated_at: ago(30), last_used_at: ago(0), calls: 9840, projects: [{ id: "prj_1", name: "Spring sale", reasons: ["The connection acme-shop uses it", "An administrator added it"] }] }),
  secret("ledger-key", "Password for the monthly export from the accounting system", { allow_connections: ["acme-ledger-api"], allow_personas: ["finance-executive"], uses: [auto("Month end for finance", "acme-ledger-api", ["data-engineer"])], updated_at: ago(215), last_used_at: ago(24), calls: 0 }),
  secret("portal-signing-key", "Signs links for customers", { allow_connections: ["script_token"], uses: [auto("Return labels", "script_token")], updated_at: ago(61), last_used_at: ago(0.05), calls: 1310 }),
  secret("visitor-check-key", "Checks that visitors of our forms are people", { allow_connections: ["bot_check"], uses: [{ kind: "bot_check", name: "Sign-up form", via: "bot_check" }], updated_at: ago(49), last_used_at: ago(0), calls: 3300 }),
  secret("spare-key", "", { allow_connections: ["acme-warehouse"], updated_at: ago(400), value_set_at: undefined }),
  secret("supplier-fax-key", "", { not_stored: true, uses: [app("Store app", "acme-shop")], projects: [{ id: "prj_2", name: "Store app", reasons: ["A variable of Store app names it"] }] }),
  secret("app/store-app/supplier-account", "", { application: "Store app", people: 3, allow_connections: ["acme-shop"], uses: [app("Store app", "acme-shop")], updated_at: ago(6), last_used_at: ago(0.1), calls: 55, projects: [{ id: "prj_2", name: "Store app", reasons: ["Store app keeps it for itself"] }] }),
  secret("key-of-the-regional-operations-and-store-support-reporting-shop", "Copies the orders, the stock and the prices of every district into the warehouse and reports what is missing. ".repeat(9).slice(0, 990), {
    allow_connections: [...mockConnectionsOnce.map((c) => c.name), ...Array.from({ length: 9 }, (_, i) => `regional-operations-and-store-support-${i + 1}`)], uses: [con("acme-orders-graphql"), ...Array.from({ length: 30 }, (_, i) => auto(`Copies the orders of district number ${i + 1} into the warehouse at night and checks them`, "acme-warehouse"))],
    value_ends_on: day(4), updated_at: ago(620), last_used_at: ago(0.4), calls: 12_400_000,
  }),
  ...Array.from({ length: 46 }, (_, i) => secret(`supplier-${i + 1}-key`, i % 4 ? `Prices and deliveries of supplier ${i + 1}` : "", { allow_connections: [`supplier-${i + 1}`], uses: i % 9 ? [con(`supplier-${i + 1}`)] : [], updated_by: [MOCK_ME, OPS, DANA][i % 3], updated_at: ago(3 + i * 9), last_used_at: i % 9 ? ago((i * 8) % 60) : undefined, calls: i % 9 ? (i * 37) % 900 : 0 })),
];

export const mockSecretsOf: { all: MockSecret[] } = { all: start() };
export const mockResetSecrets = () => { mockSecretsOf.all = start(); };

/** Everything that is stored and belongs to no application. */
export const mockStored = () => mockSecretsOf.all.filter((s) => !s.not_stored && !s.application);
export const mockSecretOf = (name: string) => mockStored().find((s) => s.name === name);

/** The first of them, which other fixtures link to projects. */
export const mockSecrets: Secret[] = start().slice(0, 4);
export const mockWaitingSecret: Secret = start()[4]!;

const USES: Record<string, string> = { application_identity: "Sign-in to applications", bot_check: "Bot protection of endpoints", script_token: "Tokens signed by automations" };
/** Connections that only the secrets know. */
const NAMED = new Set(["selenium-grid", "google-sheets", "google-drive", "google-drive-exports", "bigquery-export", "search-console", "acme-maps", "acme-courier", "acme-returns", "acme-shipping", "acme-shipping-test"]);
const kindOf = (name: string) => mockConnectionsOnce.find((c) => c.name === name)?.kind ?? (NAMED.has(name) || name.startsWith("supplier-") ? "api" : undefined);

function cannot(s: MockSecret, u: MockUse): SecretReason[] {
  const out: SecretReason[] = [];
  const connection = u.kind === "connection";
  const allowed = !u.via || s.allow_connections.includes(u.via);
  if (!allowed) out.push({ why: "not_allowed", text: connection ? "may not send it any more" : `may not send it through ${USES[u.via!] ?? u.via} any more` });
  if (connection && s.kind === "totp") out.push({ why: "codes", text: "cannot sign in with codes" });
  if (connection && s.allow_personas.length) out.push({ why: "personas", text: "serves everybody, and this secret is only for some personas" });
  if (u.personas?.length && s.allow_personas.length && !u.personas.some((p) => s.allow_personas.includes(p))) out.push({ why: "personas", text: `acts as ${u.personas.map((p) => mockPersonaOf(p)?.display_name ?? p).join(" or ")}, which may not use it` });
  if (!connection && u.kind !== "bot_check" && (s.kind === "totp") !== Boolean(u.code)) out.push({ why: "text_differs", text: `still uses the text for a ${u.code ? "code" : "value"}, so it has to use ${placeholder(s)} now` });
  return out;
}

const placeholder = (s: MockSecret) => `{{${s.kind === "totp" ? "totp" : "secret"}:${s.name}}}`;
const named = (names: string[]) => ({ names: [...new Set(names)].slice(0, 3), total: new Set(names).size });
const missing = (s: MockSecret) => s.waiting || s.not_stored;
const broken = (s: MockSecret) => (s.not_stored || s.application ? [] : s.uses.filter((u) => cannot(s, u).length > 0));
const refused = (s: MockSecret) => (missing(s) ? [] : s.uses.filter((u) => u.refused && cannot(s, u).length === 0));

const days = (s: MockSecret) => (new Date(`${s.value_ends_on}T23:59:59`).getTime() - Date.now()) / 86_400_000;
/** The states in their order: the first that holds. */
const STATES: [SecretState, (s: MockSecret) => boolean][] = [
  ["not_stored", (s) => Boolean(s.not_stored)],
  ["waiting", (s) => s.waiting],
  ["refused", (s) => refused(s).length > 0],
  ["cannot_use", (s) => broken(s).length > 0],
  ["ran_out", (s) => Boolean(s.value_ends_on) && days(s) < 0],
  ["runs_out_soon", (s) => Boolean(s.value_ends_on) && days(s) < 30],
  ["not_used", (s) => s.uses.length === 0],
];

const countOf = (s: MockSecret, kind: MockUse["kind"]) => s.uses.filter((u) => u.kind === kind).length;

export function mockSecretRow(s: MockSecret): SecretRow {
  const { uses, calls: _calls, not_stored: _gone, projects, version, ...stored } = s;
  return {
    ...stored,
    state: STATES.find(([, is]) => is(s))?.[0] ?? "works",
    placeholder: placeholder(s),
    use_known_since: ago(90),
    used_by: { ...named(uses.map((u) => u.name)), connections: countOf(s, "connection"), automations: countOf(s, "automation"), applications: countOf(s, "application"), bot_checks: countOf(s, "bot_check") },
    refused_by: named(refused(s).map((u) => u.name)),
    cannot_use: named(broken(s).map((u) => u.name)),
    projects: projects.map((p) => ({ ...p, reasons: p.reasons.map((text) => ({ text })) })),
    href: s.application ? "/portal/applications/store-app" : undefined,
    version: String(version),
  };
}

const HREF: Record<MockUse["kind"], (u: MockUse) => string | undefined> = {
  connection: (u) => `/portal/admin/connections/${kindOf(u.name) ?? "api"}/${u.name}`,
  automation: (u) => `/portal/automations/${u.name.toLowerCase().replace(/\W+/g, "-")}`,
  application: () => "/portal/applications/store-app",
  bot_check: () => "/portal/admin/settings/bot-checks",
};

/** What happens with it at one place it may be sent to. */
function statusAt(s: MockSecret, name: string): SecretDetails["sent_to"][number]["status"] {
  const signs = s.uses.find((u) => u.kind === "connection" && u.name === name);
  if (signs) {
    if (cannot(s, signs).length) return "cannot_use";
    if (s.waiting) return "waits";
    return signs.refused ? "refused" : "signs_in";
  }
  const other = s.uses.find((u) => u.via === name && cannot(s, u).length === 0);
  if (!other) return undefined;
  return USES[name] ? "in_use" : "automations_send";
}

function destination(s: MockSecret, name: string): SecretDetails["sent_to"][number] {
  const status = statusAt(s, name);
  if (USES[name]) return { name, label: USES[name], exists: true, use: true, status };
  const kind = kindOf(name);
  return { name, label: name, exists: Boolean(kind), kind, address: kind && `${name}.example.com/v1`, href: kind && `/portal/admin/connections/${kind}/${name}`, status };
}

export function mockSecretDetails(s: MockSecret): Omit<SecretDetails, "place"> {
  return {
    ...mockSecretRow(s),
    uses: s.uses.map((u, i) => ({ kind: u.kind, id: `${i}`, name: u.name, href: HREF[u.kind](u), cannot: cannot(s, u), refused: refused(s).includes(u) })),
    sent_to: s.allow_connections.map((name) => destination(s, name)).sort((a, b) => Number(Boolean(b.status)) - Number(Boolean(a.status)) || Number(b.exists) - Number(a.exists) || a.name.localeCompare(b.name)),
    persona_names: s.allow_personas.map((p) => mockPersonaOf(p)?.display_name ?? p),
    cannot_be_limited: s.allow_connections.includes("bot_check"),
    calls_7d: s.calls,
    calls_on: s.uses.filter((u) => u.kind === "connection" && ["trino", "s3", "appdb"].includes(kindOf(u.name) ?? "")).map((u) => u.name),
    can_store: true,
  };
}

/** mockShippingConnections are the two connections allowed that secret: one
 * that sends it, and waits while it has no value, and one that does not. */
export function mockShippingConnections(waiting: string[]): EffectiveConnection[] {
  const shared = { kind: "api", source: "database" as const, tools: [], created_by: DANA, updated_at: "2026-12-20T15:24:00Z" };
  return [
    {
      ...shared,
      name: "acme-shipping",
      connection: "acme-shipping",
      description: "Rates, labels and tracking for outbound orders.",
      config: {
        base_url: "https://api.shipping.example.com",
        auth_mode: "api_key",
        credential: "{{secret:acme-shipping-key}}",
        catalog_id: "acme-shipping",
      },
      waiting_for: waiting.filter((name) => name === mockWaitingSecret.name),
    },
    {
      ...shared,
      name: "acme-shipping-test",
      connection: "acme-shipping-test",
      description: "The shipping account's sandbox.",
      config: { base_url: "https://sandbox.shipping.example.com", auth_mode: "none", catalog_id: "acme-shipping" },
      waiting_for: [],
    },
  ];
}
