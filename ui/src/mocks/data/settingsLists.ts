import type { Channel } from "@/api/admin/hooks/channels";
import type { CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import type { Candidates, Integration, IntegrationItem } from "@/api/admin/hooks/integrations";
import type { BotCheck } from "@/api/admin/types";
import { catalog } from "./attributeStore";
import { mockAdminEndpoints } from "./endpoints";
import { daysAgo, FIXED, hoursAgo, mockSays, mockSection } from "./settingsStore";

// The sections of Settings that are lists (#3505, #3519, #3521, #3522), with a
// version for each entry, and the two that cannot be changed (#3523, #3525).

const LISA = "lisa.chang@example.com";

/** The version of each entry of a list, "0" for one that nobody changed yet. */
const versions = new Map<string, number>();
const versionKey = (list: string, key: string) => `${list}/${key}`;
export const versionOf = (list: string, key: string) => String(versions.get(versionKey(list, key)) ?? 3);
export const changed = (list: string, key: string) => versions.set(versionKey(list, key), Number(versionOf(list, key)) + 1);
const versionsOf = (list: string, keys: string[]) => Object.fromEntries(keys.map((key) => [key, { key: `${list}/${key}`, version: versionOf(list, key), changed_by: LISA, changed_at: daysAgo(9) }]));

// --- Channels ---

const channel = (name: string, more: Partial<Channel>): Channel => ({ name, kind: "slack", enabled: true, mode: "immediate", repeat_after: "1h0m0s", max_per_hour: 60, updated_at: daysAgo(30), ...more });

export const channels: Channel[] = [
  channel("ops-alerts", { kind: "mattermost", description: "The room of whoever is on duty", connection: "team-chat", target: "ops-alerts", max_per_hour: 20 }),
  channel("ops-email", { kind: "email", description: "The mailing list of operations", recipients: ["ops@example.com", "david.park@example.com"], mode: "daily", repeat_after: "24h0m0s", max_per_hour: 5 }),
  channel("store-ops", { description: "News of the stores", connection: "slack-bot", target: "store-ops" }),
  channel("old-chat", { kind: "mattermost", connection: "old-chat", target: "town-square", enabled: false, warnings: ["its connection no longer exists"] }),
];

const state = (name: string, more: object) => ({ name, sent_last_hour: 0, waiting: 0, held_back: 0, used_by: [], ...more });
const channelStates = () => [
  state("ops-alerts", { last_delivered_at: hoursAgo(0.4), sent_last_hour: 7, held_back: 3, used_by: [{ kind: "setting", id: "script_run_alert", name: "Failed runs" }, { kind: "setting", id: "storage", name: "Storage" }, { kind: "script", id: "script-002", name: "Dormant Accounts" }] }),
  state("ops-email", { last_delivered_at: hoursAgo(9), waiting: 2 }),
  state("store-ops", { last_delivered_at: daysAgo(3), not_delivered: { at: hoursAgo(2), reason: "upstream answered HTTP 200: not_in_channel" } }),
  state("old-chat", {}),
];

mockSection({
  id: "channels",
  name: "Channels",
  saved: {},
  more: () => ({ channels: mockSays("none") ? [] : channels, kinds: ["slack", "mattermost", "webhook", "email"] }),
  facts: () => ({ channels: channelStates(), email_off: ["david.park@example.com"] }),
  versions: () => versionsOf("channels", channels.map((c) => c.name)),
  attention: () => "1 channel does not get its messages",
});

// --- Attributes ---

export const attributeGroups = (): CatalogGroup[] => catalog();

mockSection({ id: "attributes", name: "Attributes", saved: {}, more: () => ({ groups: mockSays("none") ? [] : attributeGroups() }), versions: () => versionsOf("attributes", attributeGroups().map((g) => g.key)) });

// --- Bot checks ---

export type StoredCheck = Omit<BotCheck, "used_by" | "usable">;
const POW = { site_key: "", secret_name: "", difficulty: 16, max_difficulty: 22, rate_threshold: 30, challenge_ttl_seconds: 300 };
export const newCheck = (name: string): StoredCheck => ({ name, provider: "pow", ...POW });

export const botChecks: StoredCheck[] = [
  newCheck("default"),
  { ...newCheck("signup"), provider: "turnstile", site_key: "0x4AAAAAAAexample", secret_name: "visitor-check-key" },
];

const signs = () => !mockSays("nokey");
export function checkView(c: StoredCheck): BotCheck {
  return { ...c, used_by: mockAdminEndpoints.filter((e) => e.bot_check === c.name).map((e) => e.name), usable: c.provider !== "pow" || signs() };
}
export const botCheckList = () => ({ checks: mockSays("none") ? [] : botChecks.map(checkView), key_available: signs() });

mockSection({
  id: "bot-checks",
  name: "Bot protection",
  saved: {},
  more: botCheckList,
  facts: () => Object.fromEntries(botChecks.map(checkView).map((c) => [c.name, c.used_by.map((name) => ({ kind: "form", id: name, name: name === "contact" ? "Contact form" : name }))])),
  versions: () => versionsOf("bot-checks", botChecks.map((c) => c.name)),
});

// --- Integrations ---

const address = (key: string, status: IntegrationItem["status"], entry: object, message?: string): IntegrationItem => ({ key, status, entry: { hostname: key, ...entry }, ...(message ? { message } : {}) });

export const routing: Integration = {
  operation: "site_routing",
  label: "Site routing",
  binding: { operation: "site_routing", script_id: "script-002", interval_seconds: 900, last_run_id: "run-900", last_status: "succeeded", last_reason: "timer", last_finished_at: hoursAgo(0.2) },
  script_name: "Dormant Accounts",
  running_version: 3,
  approved_by: LISA,
  items: [
    address("shop.pages.example.net", "ready", { kind: "pages", site: "shop", environment: "prod" }, "routed"),
    address("shop-dev.pages.example.net", "ready", { kind: "pages", site: "shop", environment: "dev" }, "routed"),
    address("www.example.com", "ready", { kind: "domain", site: "shop", environment: "prod", primary: true }, "routed"),
    { ...address("example.com", "pending", { kind: "domain", site: "shop", environment: "prod", redirects_to: "www.example.com" }, "Waiting for the certificate"), pending_since: hoursAgo(0.1) },
    address("visits.pages.example.net", "failed", { kind: "application", application: "store-visits" }, "The proxy did not take the address: the name is used by another service"),
  ],
};

/** The states that the address of the page asks for. */
function routingNow(): Integration {
  const { binding, ...rest } = routing;
  if (!binding || mockSays("free")) return { operation: rest.operation, label: rest.label, items: rest.items.map((i) => ({ ...i, status: "pending", message: undefined, pending_since: undefined })) };
  if (mockSays("never")) return { ...rest, binding: { operation: binding.operation, script_id: binding.script_id, interval_seconds: binding.interval_seconds }, items: rest.items.map((i) => ({ ...i, status: "pending", message: undefined, pending_since: undefined })) };
  if (mockSays("runfailed")) return { ...routing, binding: { ...binding, last_status: "failed", last_error: "Error: the proxy at 10.0.4.12 did not answer in 30 seconds" } };
  if (mockSays("running")) return { ...routing, binding: { ...binding, current_run_id: "run-901" } };
  if (mockSays("noversion")) return { ...routing, running_version: 0 };
  return routing;
}

export const integrationList = () => ({ integrations: [routingNow()] });

export const candidates: Candidates = {
  scripts: [
    { id: "script-002", name: "Dormant Accounts", owner_email: "kevin.wilson@example.com", version: 3, running_version: 3, running_serves: true },
    { id: "script-005", name: "Nightly Orders Load", owner_email: "sam.rivera@example.com", version: 4, running_version: 2, running_serves: false },
  ],
  not_fitting: [{ id: "script-001", name: "Daily Sales Report", owner_email: LISA, version: 5, kind: "not_written", reason: "It is not written for site addresses." }],
};

// The code to read before a version is approved, and the one saved while it was read.
const ROUTES = (more: string) => `# Tells the proxy about each address.
INTEGRATION = "site_routing"

def route(req):
    names = [h["hostname"] for h in req["hosts"]]
    platform.http(connection="proxy", method="PUT", path="/routes", body={"names": names})
${more}    return {n: {"status": "ready", "message": "routed"} for n in names}
`;
/** The code of one version of an automation that may do the job. */
export const codeOf = (id: string, version: number) => ({ version: { script_id: id, version, source: ROUTES(version > 4 ? `    platform.http(connection="proxy", method="POST", path="/reload")\n` : "") } });

mockSection({
  id: "integrations",
  name: "Integrations",
  saved: {},
  more: integrationList,
  versions: () => (routing.binding && !mockSays("free") ? versionsOf("integrations", ["site_routing"]) : {}),
  attention: () => (routing.binding ? "1 address could not be set up" : ""),
});

// --- What cannot be changed here ---

mockSection({ id: "references", name: "Link format", saved: {}, version: 0, why_not: () => FIXED, facts: () => (mockSays("canonical") ? { scheme: "mcp", canonical: "mcp" } : { scheme: "acme", canonical: "mcp" }) });

const kind = (reason: string, ranges: string[], names: string[] = []) => ({ reason, ranges, names });

mockSection({
  id: "refused-addresses",
  name: "Blocked addresses",
  saved: {},
  version: 0,
  why_not: () => FIXED,
  facts: () => ({
    denied: mockSays("none") ? [] : [{ range: "203.0.113.0/24", addresses: 256 }, { range: "2001:db8:42::/48", addresses: 2 ** 80 }],
    always: [
      kind("loopback", ["127.0.0.0/8", "::1/128"], ["localhost"]),
      kind("private", ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"]),
      kind("cgnat", ["100.64.0.0/10"]),
      kind("link_local", ["169.254.0.0/16", "fe80::/10"]),
      kind("multicast", ["224.0.0.0/4", "ff00::/8"]),
      kind("unspecified", ["0.0.0.0/8", "::/128"]),
      kind("embedded_ipv4", ["64:ff9b::/96", "2002::/16"]),
      kind("internal_hostname", [], ["*.local", "*.internal", "*.cluster.local"]),
    ],
  }),
});
