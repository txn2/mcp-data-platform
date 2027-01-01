import type { ApplicationDetail, Endpoint, PartChange, PartKind, Release } from "@/api/applications/types";
import { added, ago, env, keyOf, ME, mockApp, part, plainReleases, scriptIn, type MockApp } from "./appMake";
import { WAREHOUSE_FINDINGS, WAREHOUSE_PARTS } from "./appsWarehouse";
import { MORE_APPS } from "./appsMore";
import { visitsNow } from "./appsOwner";

const STEPS = ["add delivery notes", "add the phone number of a store", "add the reason of a refund", "sort orders by day", "add the time a store opens"];

// The applications of the mock portal. "shop" shows most of what there is:
// parts of every kind, a release that prod does not have yet, changes that no
// release has, a problem. "warehouse" is large and has still to be prepared for
// a second environment, "stock-count" has a migration that failed and a
// promotion that waits for a person, "loyalty-cards" cannot be released, and
// "intake" never was. The rest fill the list.

const SHOP_NOTES = [
  "Delivery notes on the order page", "Refunds in the daily report", "Orders over the limit wait for a manager", "Faster search for orders", "Prices with tax", "Stock is checked before an order",
  "New page for returns", "Orders from the phone", "Fix the total of split orders", "Customers can cancel", "Report by region", "Payment by invoice", "Order confirmation by email", "First pages",
];
/** Which part each release of the shop changed, from the second on. */
const SHOP_CHANGES: [PartKind, string][] = [["script", "script-001"], ["script", "script-002"], ["asset", "ast-001"], ["script", "script-005"]];

/** Release 1 brings every part, each later one a new version of one part and now and then a migration. */
function shopReleases(): Release[] {
  const versions: Record<string, number> = { "script:script-001": 1, "script:script-002": 1, "asset:ast-001": 1, "script:script-005": 1 };
  const out: Release[] = [{
    number: 1, action: "release", created_by: ME, created_at: ago(520_000), note: "First version for the stores", migration_version: 40,
    changes: { parts: SHOP_CHANGES.map(([kind, id]) => added(kind, id, 1)), applied: Array.from({ length: 40 }, (_, i) => i + 1) },
  }];
  let migration = 40;
  for (let n = 2; n <= 15; n++) {
    const [kind, id] = SHOP_CHANGES[n % 4]!;
    const from = versions[`${kind}:${id}`]!;
    if (n === 12) {
      out.push({ number: n, action: "rollback", restored: 10, created_by: "admin@example.com", created_at: ago((16 - n) * 11_000), note: "The total of split orders was wrong", migration_version: migration, changes: { parts: [], reverted: [], migrations_kept: "No migration is taken back when the tables hold newer data." } });
      continue;
    }
    versions[`${kind}:${id}`] = from + 1;
    const applied = n % 2 ? [++migration] : [];
    out.push({
      number: n, action: "release", created_by: n % 3 ? ME : "david.park@example.com", created_at: ago((16 - n) * (n === 15 ? 45 : 11_000)), note: SHOP_NOTES[15 - n] ?? "", migration_version: migration,
      by_agent: n === 14 || n === 9, decided_by: n === 14 ? "elicitation" : n === 9 ? "approval" : "",
      changes: { parts: [added(kind, id, from + 1, from)], applied },
    });
  }
  return out.reverse();
}

const HOSTS = { dev: "https://shop-dev.pages.example.com", prod: "https://shop.pages.example.com" };
const endpoint = (host: string, name: string, script: string, methods: string[], path = ""): Endpoint => ({ name, script, methods, path, auth_mode: "authenticated", urls: [`${host}/endpoints/${name}${path}`] });
const SHOP_ENDPOINTS = Object.fromEntries(Object.entries(HOSTS).map(([name, host]) => [name, [endpoint(host, "orders", "Order intake API", ["GET", "POST"], "/{id}"), endpoint(host, "stock", "Order intake API", ["GET"])]]));

const shop = () => mockApp({
  application: {
    id: "app-shop", name: "shop", description: "Takes the orders of stores and sends them to suppliers.", owner_email: ME, connection: "acme-shop", schema: "shop", current_release: 15, contract_version: 3,
    environments: [env("dev", 15, { schema: "shop_dev" }), env("prod", 14, { schema: "shop" })], updated_at: ago(20), secret_connections: ["supplier-api"],
  },
  parts: [
    part("script", "script-001", "Daily sales report", 5, { description: "Sums up the sales of yesterday by region", schedules: [{ cron_spec: "0 7 * * *", timezone: "UTC", enabled: true }], updated_at: ago(30) }),
    part("script", "script-002", "Order intake API", 5, { description: "Answers the pages of the shop", updated_at: ago(9000) }),
    part("script", "script-005", "Monthly revenue close", 5, { description: "Closes the month and sends the numbers to finance", owner_email: "david.park@example.com", updated_at: ago(100), event_sources: ["billing-events"] }),
    part("script", "script-006", "Cancel old orders", 2, { description: "Cancels orders that nobody has paid for in 14 days", updated_at: ago(55) }),
    part("asset", "ast-001", "Sales dashboard", 5, { updated_at: ago(20_000) }),
    part("source", "billing-events", "billing-events", null, { requests_last_day: 1284, owner_email: "admin@example.com" }),
    part("schema", "acme-shop/shop", "shop", null),
    part("site", "shop-web/dev", "shop-web/dev", null), part("site", "shop-web/prod", "shop-web/prod", null),
  ],
  releases: shopReleases(),
  migrations: [...Array.from({ length: 47 }, (_, i) => ({ version: i + 1, name: STEPS[i % STEPS.length]!, reversible: true })), { version: 48, name: "add the reason of a cancellation", reversible: true }],
  applied: { dev: 47, prod: 46 },
  findings: [{
    kind: "unwritten_table", node: "table:acme-shop/shop.refunds", blocks: false,
    message: "“Daily sales report” reads the table “refunds”, but no part of this application is known to write it. “Cancel old orders” may, because it chooses a table when it runs.",
    parts: [scriptIn("reads", "script-001", "Daily sales report"), { role: "table", node: "table:acme-shop/shop.refunds", kind: "table", label: "refunds" }, scriptIn("may_write", "script-006", "Cancel old orders")],
  }],
  sites: [
    { part_id: "shop-web/dev", release_mode: "coupled", serves: 31, step: 32, compatible: true },
    { part_id: "shop-web/prod", release_mode: "linked", serves: 31, step: 31, compatible: true },
  ],
  endpoints: SHOP_ENDPOINTS,
  projects: [{ id: "prj-openings", name: "Store openings" }],
  attributes: [{ filter: "attr.client-project.region", label: "Region", values: ["North"] }],
});

const seeds = (): MockApp[] => [
  shop(),
  mockApp({
    application: { id: "app-intake", name: "intake", description: "The customer intake form and where its answers are filed.", owner_email: "jennifer.martinez@example.com", environments: [env("prod", 0, { who_may_release: "anyone", released_only: false })], updated_at: ago(44) },
    parts: [part("script", "script-004", "Intake form", 1, { owner_email: "jennifer.martinez@example.com", event_sources: ["intake-form"] })],
  }),
  mockApp({
    application: { id: "app-warehouse", name: "warehouse", description: "Keeps the tables of the warehouse in step with the stores, and reports on them.", owner_email: ME, connection: "acme-shop", schema: "wh", environments: [env("prod", 0, { schema: "wh" })], updated_at: ago(1500) },
    parts: WAREHOUSE_PARTS,
    migrations: [{ version: 1, name: "tables of the warehouse", reversible: true }],
    findings: WAREHOUSE_FINDINGS,
    prepare: { scripts: 2, libraries: 1, migrations: 1 },
    projects: [{ id: "prj-reporting", name: "Weekly reporting" }, { id: "prj-openings", name: "Store openings" }],
  }),
  mockApp({
    application: { id: "app-loyalty", name: "loyalty-cards", description: "Points and rewards of customers.", owner_email: "emily.watson@example.com", connection: "acme-shop", schema: "loyalty", current_release: 6, environments: [env("dev", 6, { schema: "loyalty_dev" }), env("prod", 6, { schema: "loyalty" })], updated_at: ago(1500) },
    parts: [part("script", "loyalty-points", "Count the points", 4), part("script", "loyalty-mail", "Send the rewards", 2)],
    releases: plainReleases(6, "loyalty-points", 3),
    findings: [{
      kind: "library_version", node: "script:loyalty-points", blocks: true,
      message: "“Count the points” uses version 2 of the library “point-rules”. This application has version 3. Change the number in the automation to 3.",
      parts: [scriptIn("uses", "loyalty-points", "Count the points"), { role: "library", node: "script:point-rules", kind: "library", label: "point-rules", id: "point-rules" }],
    }],
    projects: [{ id: "prj-spring", name: "Spring sale" }],
  }),
  mockApp({
    application: { id: "app-stock", name: "stock-count", description: "Counts stock with a phone.", owner_email: ME, connection: "acme-shop", schema: "stock", current_release: 18, environments: [env("dev", 18, { schema: "stock_dev" }), env("test", 18, { schema: "stock" }), env("prod", 17, { schema: "stock" })], updated_at: ago(400) },
    parts: [part("script", "stock-save", "Save a count", 7), part("schema", "acme-shop/stock", "stock", null)],
    releases: plainReleases(18, "stock-save", 7),
    migrations: [{ version: 9, name: "add shelves", reversible: false }],
    applied: { dev: 9, test: 0, prod: 0 },
    failed: { prod: { version: 9, name: "add shelves", by: ME, at: ago(35) } },
    shares: { test: ["prod"], prod: ["test"] },
  }),
  ...MORE_APPS(),
  ...visitsNow(),
];

export { ago, keyOf, ME, mockApp, type MockApp } from "./appMake";

let apps: MockApp[] = seeds();

/** Puts every application back as it was, for a test. */
export function resetMockApps() {
  apps = seeds();
}

export const mockApps = () => apps;
export const findApp = (idOrName: unknown) => apps.find((a) => a.application.id === idOrName || a.application.name === idOrName);
export const addMockApp = (app: MockApp) => apps.push(app);
export const dropMockApp = (app: MockApp) => { apps = apps.filter((a) => a !== app); };

/** Which version of each part a release has. */
export function pinsAt(app: MockApp, number: number): Record<string, number> {
  const pins: Record<string, number> = {};
  for (const r of [...app.releases].reverse()) {
    if (r.number > number) break;
    if (r.action === "rollback" && r.restored) {
      Object.keys(pins).forEach((k) => delete pins[k]);
      Object.assign(pins, pinsAt(app, r.restored));
    } else for (const c of r.changes?.parts ?? []) pins[keyOf(c.kind, c.part_id)] = c.to;
  }
  return pins;
}

export const nameOfPart = (app: MockApp, kind: string, id: string) => app.parts.find((p) => p.kind === kind && p.id === id)?.name ?? id;

/** What differs between two sets of parts. */
export function changesBetween(app: MockApp, before: Record<string, number>, after: Record<string, number>): PartChange[] {
  return [...new Set([...Object.keys(before), ...Object.keys(after)])].flatMap((key) => {
    const [from, to] = [before[key] ?? 0, after[key] ?? 0];
    const cut = key.indexOf(":");
    const [kind, id] = [key.slice(0, cut) as PartKind, key.slice(cut + 1)];
    return from === to ? [] : [{ kind, id, name: nameOfPart(app, kind, id), from, to }];
  });
}

/** The newest version of each part that a release puts into use. */
export const newestPins = (app: MockApp) => Object.fromEntries(app.parts.filter((p) => p.latest_version !== null).map((p) => [keyOf(p.kind, p.id), p.latest_version!]));

export const unreleased = (app: MockApp) => changesBetween(app, pinsAt(app, app.application.current_release), newestPins(app)).filter((c) => c.to > 0);
export const waitingIn = (app: MockApp, environment: string) => {
  const upTo = app.releases[0]?.migration_version ?? 0;
  return app.migrations.filter((m) => m.version > (app.applied[environment] ?? 0) && m.version <= Math.max(upTo, app.application.name === "stock-count" ? 99 : 0));
};
export const newMigrations = (app: MockApp) => app.migrations.filter((m) => m.version > (app.applied[app.application.environments[0]!.name] ?? 0));

export function detailOf(app: MockApp): ApplicationDetail {
  const { application: a } = app;
  const current = app.releases.find((r) => r.number === a.current_release) ?? null;
  const schema = a.schema ? {
    connection: a.connection, schema: a.schema, migration_version: Math.max(0, ...Object.values(app.applied)), released_version: current?.migration_version ?? 0, pending: newMigrations(app).map((m) => m.version),
    environments: a.environments.map((e) => ({ environment: e.name, schema: e.schema, migration_version: app.applied[e.name] ?? 0, pending: waitingIn(app, e.name).map((m) => m.version) })),
  } : undefined;
  return {
    application: a, parts: app.parts, current_release: current, pending: unreleased(app).map(({ kind, id, from, to }) => ({ kind, part_id: id, from, to })), schema,
    script_parts: app.parts.filter((p) => p.kind === "script" && p.latest_version !== null).map((p) => ({
      id: p.id, name: p.name ?? p.id, latest_version: p.latest_version!, pinned: Object.fromEntries(a.environments.map((e) => [e.name, pinsAt(app, e.release)[keyOf("script", p.id)] ?? 0])),
    })),
    findings: app.findings, problems: app.findings.map((f) => f.message), site_parts: app.sites, endpoints: app.endpoints, prepare: app.prepare,
  };
}
