import type { SiteDomain, FolderPlace, SiteBranch, SiteRequest, MayRelease, EnvironmentStatus } from "@/api/sites/site";
import type { SiteRow } from "@/api/sites/siteList";
import type { SiteJob } from "@/api/sites/jobs";
import { filesOf, type MockFile } from "./siteFilesOf";

// The sites of the mock portal, with everything their pages change. A site
// holds its releases with their files, so that publishing, going back and
// comparing answer what the page did before.

export const ME = "sarah.chen@example.com";
export const PRIYA = "priya.patel@example.com";
export const DAVID = "david.park@example.com";
export const MARCUS = "marcus.johnson@example.com";
export const AMANDA = "amanda.lee@example.com";
export const RACHEL = "rachel.thompson@example.com";
export const CLIENT = "dana.reyes@client-a.example.com";
export const PAGES = "pages.example.net";
export const EDGE = "edge.example.net";

export const isAdmin = () => globalThis.localStorage?.getItem("mock-persona") !== "analyst";
export const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();
const HOUR = 60;
const DAY = 24 * HOUR;

export interface MockRelease {
  number: number;
  note: string;
  by: string;
  at: string;
  byAgent?: boolean;
  files: Record<string, MockFile>;
  base?: number;
  deleted?: string;
  origin?: { kind: "website" | "branch" | "site"; name: string; release?: number };
}

export interface MockMove {
  id: number;
  environment: string;
  from: number;
  to: number;
  action: "publish" | "promote" | "rollback" | "branch" | "application";
  by: string;
  at: string;
  byAgent?: boolean;
}

export interface MockEnvironment {
  name: string;
  release: number;
  version: number;
  changedBy: string;
  changedAt: string;
  status: EnvironmentStatus;
  message?: string;
  backAt?: string;
  redirectTo?: string;
  keepPath?: boolean;
  requiresApproval: boolean;
  mayRelease: MayRelease;
  internal: boolean;
  access: "platform" | "application";
  keep: number;
  keepDefault: boolean;
  cache: number;
  /** Its picture: when it was drawn, what failed last, and that a new one was asked for. */
  drawnAt?: string;
  drawFailure?: string;
  drawAsked?: boolean;
  /** What its application lacks for a release that is promoted here. */
  behind?: string;
  /** Folders of its own, by address. */
  own: (FolderPlace & { prefix: string })[];
}

export type DomainKind = "expired" | "routing_failed" | "private_address" | "other_server" | "no_record" | "not_checked" | "no_certificate" | "expiring" | "ok";
export interface MockDomain extends SiteDomain {
  environment: string;
  kind: DomainKind;
  addedBy: string;
  addedAt: string;
  checkedAt?: string;
  daysLeft?: number;
  request?: SiteRequest;
  /** When a check was asked for last, and whether a script connects it now. */
  askedAt?: number;
  connecting?: boolean;
  /** Since when that script says that the domain is not ready yet. */
  waitingSince?: string;
}

export interface MockGrant {
  kind: "person" | "persona" | "team";
  id: string;
  level: "manage" | "view";
  environments: string[];
  by: string;
  at: string;
  external?: boolean;
  closed?: boolean;
  notSignedIn?: boolean;
}

export interface MockFolder extends FolderPlace {
  prefix: string;
  addedBy: string;
  addedAt: string;
  state: "open" | "gone" | "closed";
}

export interface MockEvent {
  id: string;
  kind: "releases" | "online" | "access" | "domains" | "settings";
  action: string;
  environments: string[];
  detail?: string;
  subject?: string;
  subject_kind?: "person" | "persona" | "team" | "domain";
  subject_name?: string;
  by: string;
  by_agent: boolean;
  approved_by?: string;
  removed: boolean;
  at: string;
  from_release?: number;
  to_release?: number;
  note?: string;
}

/** Work that goes on by the clock, as it does on the server. */
export interface MockJob extends SiteJob {
  seen?: boolean;
  /** What it does when it ends. An error, when it fails. */
  apply?: () => Partial<SiteJob>;
}

export interface MockSite {
  id: string;
  name: string;
  description: string;
  owner: string;
  createdBy: string;
  createdAt: string;
  version: number;
  main: string;
  environments: MockEnvironment[];
  releases: MockRelease[];
  moves: MockMove[];
  domains: MockDomain[];
  grants: MockGrant[];
  folders: MockFolder[];
  foldersVersion: number;
  requests: (SiteRequest & { hidden?: boolean })[];
  events: MockEvent[];
  projects: { id: string; name: string }[];
  attributes: SiteRow["attributes"];
  applications: { id: string; name: string; environments: string[] }[];
  requests24h: number;
  branch?: SiteBranch;
  /** Redirects chosen for a branch, and pages left without one. */
  chosen: Record<string, string>;
  leftGone: string[];
  jobs: MockJob[];
}

export let sites: MockSite[] = [];
let ids = 1;
export const nextId = (prefix: string) => `${prefix}_${(ids++).toString().padStart(4, "0")}`;
export const findSite = (name: unknown) => sites.find((s) => s.name === name || s.id === name);
export const addSite = (s: MockSite) => { sites = [s, ...sites]; };
export const dropSite = (s: MockSite) => { sites = sites.filter((x) => x !== s); };

export const environment = (name: string, release: number, more: Partial<MockEnvironment> = {}): MockEnvironment => ({
  name, release, version: 1, changedBy: ME, changedAt: ago(90), status: "online", requiresApproval: false, mayRelease: name === "prod" ? "people" : "anyone", internal: false, access: "platform", keep: 50, keepDefault: true, cache: 0, own: [], ...more,
});

const NOTES = ["New opening hours", "Corrected a phone number", "The map shows the parking lots", "", "Prices for spring", "Text of the contact page", "Smaller pictures", "The search finds postal codes", "", "New page about returns"];
const PEOPLE = [ME, PRIYA, DAVID, ME, MARCUS];

/** The releases 1 to n. Every one changes a file or two, and the oldest have lost their files. */
export function releasesOf(name: string, n: number, kept = 30): MockRelease[] {
  let files = filesOf(name, 1);
  return Array.from({ length: n }, (_, i) => {
    const number = i + 1;
    if (i > 0) files = { ...files, ...filesOf(name, number, true) };
    return {
      number, files, note: n - i === 1 ? "The nearest store is shown first" : NOTES[i % NOTES.length]!, by: PEOPLE[i % PEOPLE.length]!, byAgent: i % 4 === 2, base: i || undefined,
      at: ago((n - i - 1) * 19 * HOUR + 35), ...(n - i > kept && { deleted: ago(3 * DAY) }), ...(i === 0 && { origin: { kind: "website" as const, name: "https://www.example.org" } }),
    };
  });
}

interface Seed extends Partial<Omit<MockSite, "environments" | "domains">> {
  name: string;
  envs: MockEnvironment[];
  domains?: MockDomain[];
}

const movesOf = (envs: MockEnvironment[], releases: MockRelease[]): MockMove[] =>
  envs.flatMap((e, i) =>
    releases
      .filter((r) => r.number <= e.release && (i === 0 || r.number % 2 === e.release % 2))
      .map((r, j, all) => ({ id: 0, environment: e.name, from: all[j - 1]?.number ?? 0, to: r.number, action: i === 0 ? ("publish" as const) : ("promote" as const), by: r.by, byAgent: r.byAgent, at: new Date(new Date(r.at).getTime() + i * 25 * 60_000).toISOString() })),
  ).sort((a, b) => a.at.localeCompare(b.at)).map((m, i) => ({ ...m, id: i + 1 }));

export function makeSite({ name, envs, domains = [], ...more }: Seed): MockSite {
  const releases = more.releases ?? releasesOf(name, Math.max(0, ...envs.map((e) => e.release)));
  return {
    id: nextId("site"), name, description: "", owner: ME, createdBy: more.owner ?? ME, createdAt: ago(240 * DAY), version: 1, main: "prod", environments: envs, releases, moves: movesOf(envs, releases), domains, grants: [], folders: [], foldersVersion: 1,
    requests: [], events: [], projects: [], attributes: [], applications: [], requests24h: 0, chosen: {}, leftGone: [], jobs: [], ...more,
  };
}

export const domain = (hostname: string, env: string, kind: DomainKind, more: Partial<MockDomain> = {}): MockDomain => ({
  hostname, environment: env, public: true, mode: "serve", kind, addedBy: ME, addedAt: ago(40 * DAY), checkedAt: ago(4), daysLeft: kind === "expiring" ? 6 : 71, ...more,
});
export const grant = (kind: MockGrant["kind"], id: string, level: MockGrant["level"], environments: string[], more: Partial<MockGrant> = {}): MockGrant => ({ kind, id, level, environments, by: ME, at: ago(12 * DAY), ...more });

export const event = (minutes: number, kind: MockEvent["kind"], action: string, more: Partial<MockEvent> = {}): MockEvent => ({ id: nextId("h"), kind, action, environments: [], by: ME, by_agent: false, removed: false, at: ago(minutes), ...more });

const SALE = { id: "prj_acme", name: "ACME website relaunch" };
const REPORT = { id: "prj_report", name: "Quarterly report" };
const REGION = (value: string) => [{ filter: "delivery.region", label: "Region", values: [value] }];

const WORDS = ["store", "event", "campaign", "help", "training", "survey", "news", "menu"];
/** Enough sites for a second page of the list. */
function others(): MockSite[] {
  return Array.from({ length: 58 }, (_, i) => {
    const word = WORDS[i % WORDS.length]!;
    const prod = (i * 7) % 9;
    return makeSite({
      name: `${word}-${String(i + 1).padStart(2, "0")}`, description: `The ${word} pages of district ${(i % 12) + 1}.`, owner: [PRIYA, DAVID, MARCUS, AMANDA, RACHEL][i % 5]!, requests24h: prod ? (i * 397) % 48_000 : 0,
      envs: [environment("dev", prod + (i % 4), {}), environment("prod", prod, { status: i % 29 === 3 && prod ? "offline" : "online" })],
      domains: i % 6 === 1 && prod ? [domain(`${word}${i + 1}.example.com`, "prod", (["ok", "ok", "other_server", "ok", "private_address", "ok", "routing_failed", "ok"] as const)[(i - 1) / 6 % 8]!, { primary: true })] : [], projects: i % 5 === 0 ? [REPORT] : [], releases: releasesOf(word, prod + (i % 4), 6),
      grants: i % 7 === 0 ? [grant("person", ME, "view", ["prod"])] : [],
    });
  });
}

const DAYS = (n: number) => n * DAY;

function marketing(): MockSite {
  const s = makeSite({
    name: "marketing", description: "The website of the company. The marketing team changes it every week, and the web team looks after how it is built.", owner: ME, requests24h: 48_210, projects: [SALE], attributes: REGION("North"),
    envs: [environment("dev", 42, { cache: 0 }), environment("stage", 41, { internal: true }), environment("prod", 39, { cache: 10, keep: 0, keepDefault: false })],
    releases: releasesOf("marketing", 42, 20),
    domains: [
      domain("www.example.com", "prod", "ok", { primary: true }), domain("example.com", "prod", "expiring", { mode: "redirect", redirects_to: "www.example.com" }), domain("spring.example.com", "prod", "no_record", { addedAt: ago(30) }),
      domain("preview.example.com", "stage", "ok", { public: false, primary: true }),
    ],
    grants: [
      grant("person", PRIYA, "manage", ["dev", "stage", "prod"]), grant("person", AMANDA, "view", ["dev", "stage"]), grant("person", CLIENT, "view", ["stage"], { external: true, by: PRIYA }), grant("person", "new.colleague@example.com", "view", ["dev"], { notSignedIn: true }),
      grant("person", "jordan.lee@example.com", "view", ["prod"], { closed: true }), grant("persona", "finance-team", "view", ["stage"]), grant("team", "prj_acme", "view", ["dev", "stage"]),
    ],
    folders: [
      { prefix: "/photos/", scope: "global", scope_id: "", folder: "photos of stores", content: false, state: "open", addedBy: ME, addedAt: ago(DAYS(60)) },
      { prefix: "/news/", scope: "global", scope_id: "", folder: "newsroom", content: true, state: "open", addedBy: PRIYA, addedAt: ago(DAYS(21)) },
      { prefix: "/downloads/", scope: "global", scope_id: "", folder: "price lists 2024", content: false, state: "gone", addedBy: DAVID, addedAt: ago(DAYS(200)) },
      { prefix: "/private/", scope: "project", scope_id: "prj_board", folder: "drafts", content: false, state: "closed", addedBy: DAVID, addedAt: ago(DAYS(3)) },
    ],
    requests: [
      { id: "apr_ready", kind: "redirect", status: "denied", environment: "stage", redirect_to: "https://sale.example.com", keep_path: true, requested_by: ME, requested_at: ago(DAYS(2)), decided_by: DAVID, decided_at: ago(DAYS(1)), comment: "Not before the sale starts. Ask again in March." },
    ],
    events: [
      event(52, "access", "shared", { environments: ["stage"], subject: CLIENT, subject_kind: "person", detail: "view", by: PRIYA }), event(DAY + 80, "domains", "domain_added", { environments: ["prod"], subject: "spring.example.com", subject_kind: "domain" }),
      event(DAYS(2), "online", "offline", { environments: ["prod"], detail: "We are moving to a new server.", by: PRIYA }), event(DAYS(2) - 45, "online", "online", { environments: ["prod"], by: PRIYA }), event(DAYS(3), "access", "shared", { environments: ["dev", "stage"], subject: "prj_acme", subject_kind: "team", subject_name: SALE.name, detail: "view" }),
      event(DAYS(4), "settings", "keep_releases", { environments: ["prod"], detail: "0" }), event(DAYS(5), "settings", "environment_removed", { environments: ["training"], removed: true, by: DAVID }), event(DAYS(6), "access", "owner", { subject: ME, subject_kind: "person", by: DAVID }),
      event(DAYS(7), "domains", "domain_public", { environments: ["prod"], subject: "www.example.com", subject_kind: "domain", approved_by: DAVID }),
    ],
  });
  s.environments[0]!.own = [{ prefix: "/news/", scope: "global", scope_id: "", folder: "newsroom drafts", content: true }];
  return s;
}

/** The website before it was a branch of anything, and one branch open, one released. */
function branches(from: MockSite): MockSite[] {
  const base = { original_id: from.id, original: from.name, started_from: "dev" as const, created_by: ME, created_at: ago(DAYS(6)) };
  const files = from.releases[39]!.files;
  const next = { ...files, ...filesOf(from.name, 97, true) };
  delete next["jobs.html"];
  delete next["prices.html"];
  const made = (n: number): MockRelease[] => [
    { number: 1, files, note: "Started from dev of marketing", by: ME, at: ago(DAYS(6)), origin: { kind: "site", name: from.name, release: 40 } },
    ...Array.from({ length: n - 1 }, (_, i) => ({ number: i + 2, files: next, note: ["Two columns on the start page", "New colors", "Shorter menu"][i % 3]!, by: ME, at: ago(DAYS(5 - i) + 20), base: i + 1 })),
  ];
  return [
    makeSite({ name: "marketing-new-look", description: "Two columns and new colors.", projects: [SALE], envs: [environment("dev", 4), environment("prod", 0)], releases: made(4), branch: { ...base, start_release: 40, status: "open" }, createdAt: ago(DAYS(6)) }),
    makeSite({ name: "marketing-easter", description: "Pages for Easter.", owner: PRIYA, envs: [environment("dev", 3), environment("prod", 0)], releases: made(3), branch: { ...base, start_release: 31, status: "released", released: 33, created_by: PRIYA, created_at: ago(DAYS(24)), ended_by: PRIYA, ended_at: ago(DAYS(17)) }, createdAt: ago(DAYS(24)) }),
    makeSite({ name: "marketing-menu", description: "A menu at the side. Not used.", owner: DAVID, envs: [environment("dev", 2), environment("prod", 0)], releases: made(2), branch: { ...base, started_from: "prod", start_release: 28, status: "closed", created_by: DAVID, created_at: ago(DAYS(44)), ended_by: DAVID, ended_at: ago(DAYS(40)) }, createdAt: ago(DAYS(44)) }),
  ];
}

const pending = (more: Partial<SiteRequest>): SiteRequest => ({ id: nextId("apr"), kind: "promote", status: "pending", requested_by: ME, requested_at: ago(70), ...more });

function seed(): MockSite[] {
  const website = marketing();
  return [
    website,
    ...branches(website),
    makeSite({ name: "store-finder", description: "Shows the nearest store and its opening hours.", owner: ME, requests24h: 20_400, projects: [SALE], attributes: REGION("South"), envs: [environment("dev", 19), environment("prod", 18)], domains: [domain("stores.example.com", "prod", "ok", { primary: true }), domain("find.example.com", "prod", "ok", { mode: "redirect", redirects_to: "stores.example.com" })], grants: [grant("person", PRIYA, "manage", ["dev", "prod"]), grant("person", DAVID, "view", ["prod"])] }),
    makeSite({ name: "annual-report", description: "The annual report, as pages.", owner: ME, projects: [REPORT], envs: [environment("dev", 2), environment("prod", 0)], applications: [{ id: "app-shop", name: "booking", environments: ["dev"] }] }),
    makeSite({ name: "spring-sale", description: "Offers of the spring sale. Opens on March 1.", owner: ME, requests24h: 96, projects: [SALE], envs: [environment("dev", 7), environment("prod", 5, { status: "offline", message: "The sale opens on March 1. See you then.", backAt: new Date(Date.now() + 9 * DAY * 60_000).toISOString() })], domains: [domain("sale.example.com", "prod", "ok", { primary: true })] }),
    makeSite({ name: "old-shop", description: "The former shop. Visitors are sent to the new one.", owner: ME, requests24h: 5120, envs: [environment("dev", 31), environment("prod", 31, { status: "redirect", redirectTo: "https://shop.example.com", keepPath: true })], domains: [domain("oldshop.example.com", "prod", "ok", { primary: true })] }),
    makeSite({ name: "opening-hours", description: "Opening hours of all stores, by day.", owner: PRIYA, requests24h: 1310, envs: [environment("dev", 12), environment("prod", 12)], domains: [domain("hours.example.com", "prod", "expired", { primary: true, addedBy: PRIYA })], grants: [grant("person", ME, "manage", ["dev", "prod"], { by: PRIYA })] }),
    makeSite({ name: "supplier-portal", description: "Suppliers see their orders and send invoices.", owner: ME, requests24h: 8800, envs: [environment("dev", 9), environment("test", 9), environment("prod", 8, { requiresApproval: true })], requests: [pending({ environment: "prod", release: 9, reason: "Corrects the invoice form." })] }),
    makeSite({ name: "staff-handbook", description: "Rules, contacts and forms for everyone who works in a store.", owner: DAVID, requests24h: 1310, envs: [environment("dev", 44), environment("test", 42), environment("prod", 42, { internal: true })], grants: [grant("person", ME, "view", ["test", "prod"], { by: DAVID })], projects: [REPORT], releases: releasesOf("staff-handbook", 44, 12) }),
    makeSite({ name: "careers", description: "Open jobs in the stores and in the office.", owner: ME, envs: [environment("dev", 0), environment("prod", 0)] }),
    makeSite({ name: "ab", description: "Annual benefits guide", owner: MARCUS, main: "dev", envs: [environment("dev", 5), environment("staging", 4), environment("prod", 3)], domains: [domain("ab.example.com", "prod", "ok", { primary: true })] }),
    makeSite({ name: "weekly-sales-by-store-region-and-district-with-returns-20", description: `${"Landing pages for the regions, with the numbers of each week and the returns of the stores in each district. ".repeat(5)}`.trim(), owner: AMANDA, requests24h: 12_480_000, envs: [environment("dev", 1204), environment("development-and-integration-tests", 1190), environment("training", 1189), environment("acceptance", 1188), environment("preview", 1187), environment("prod", 1186)], releases: longest(), domains: [domain("www.weekly-sales-by-store-region-and-district.regional-operations-and-store-support.example.com", "prod", "other_server", { primary: true }), domain("sales.example.org", "prod", "ok", { mode: "redirect" })] }),
    ...others(),
  ];
}

/** Only the newest releases of a site with a long history. */
const longest = (): MockRelease[] => releasesOf("weekly", 20).map((r) => ({ ...r, number: r.number + 1184, base: r.number + 1183, note: r.number === 20 ? "Weekly numbers of all stores by region and district, with the returns of the last four weeks and the correction of the totals for the stores that were closed for a day" : r.note }));

export function resetSites() {
  ids = 1;
  sites = seed();
}
resetSites();

// ---------------------------------------------------------------------------
// What is worked out from them.

export const releaseOf = (s: MockSite, n: number) => s.releases.find((r) => r.number === n);
export const envOf = (s: MockSite, name: unknown) => s.environments.find((e) => e.name === name);
export const newest = (s: MockSite) => s.releases[s.releases.length - 1];
export const myGrant = (s: MockSite) => s.grants.find((g) => g.kind === "person" && g.id === ME);
export const manages = (s: MockSite) => isAdmin() || s.owner === ME || myGrant(s)?.level === "manage";
export const owns = (s: MockSite) => isAdmin() || s.owner === ME;
/** The environments the signed-in person can open. */
export const openEnvironments = (s: MockSite) => (manages(s) ? s.environments : s.environments.filter((e) => e.internal || myGrant(s)?.environments.includes(e.name)));
export const canOpen = (s: MockSite) => openEnvironments(s).length > 0;

export const pagesAddress = (s: MockSite, env: string) => (env === s.main ? `https://${s.name}.${PAGES}` : s.name.length === 2 ? "" : `https://${s.name}--${env}.${PAGES}`);
export function addressOf(s: MockSite, env: string): string {
  const own = s.domains.filter((d) => d.environment === env).sort((a, b) => Number(b.primary ?? false) - Number(a.primary ?? false) || Number(b.public) - Number(a.public));
  return own[0] ? `https://${own[0].hostname}` : pagesAddress(s, env);
}
export const domainWorks = (d: MockDomain) => ["ok", "expiring"].includes(d.kind);

/** A new release of dev, the way every change of files makes one. */
export function publish(s: MockSite, files: Record<string, MockFile>, note: string, more: Partial<MockRelease> = {}): MockRelease {
  const dev = s.environments[0]!;
  const release: MockRelease = { number: (newest(s)?.number ?? 0) + 1, files, note, by: ME, at: new Date().toISOString(), base: dev.release || undefined, ...more };
  s.releases.push(release);
  moveTo(s, dev.name, release.number, release.origin?.kind === "branch" ? "branch" : "publish");
  return release;
}

/** Puts a release online in an environment, and says so in the history. */
export function moveTo(s: MockSite, env: string, to: number, action: MockMove["action"]) {
  const e = envOf(s, env)!;
  s.moves.push({ id: s.moves.length + 1, environment: env, from: e.release, to, action, by: ME, at: new Date().toISOString() });
  e.release = to;
  changed(e);
}

export function changed(e: MockEnvironment) {
  e.version += 1;
  e.changedBy = ME;
  e.changedAt = new Date().toISOString();
}

/** Remembers a site as it is, for Undo. */
export function remember(s: MockSite): () => void {
  const { jobs, ...rest } = s;
  const before = structuredClone(rest);
  return () => Object.assign(s, before, { version: s.version + 1, foldersVersion: s.foldersVersion + 1, jobs });
}
