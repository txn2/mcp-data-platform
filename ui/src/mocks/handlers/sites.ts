import { http, HttpResponse } from "msw";
import type { Certificate, DomainMode, Site, SiteEnvironment, SiteGrant, SiteJob, SiteDeployment, SiteRelease } from "@/api/portal/hooks/sites";
import { comparedPage, comparedPages } from "../data/siteComparePages";
import { BRANCHES, resetSiteBranches, siteBranchHandlers } from "./siteBranches";
import { siteCopyHandlers } from "./siteCopies";
import { siteFileHandlers, resetSiteFiles } from "./siteFiles";
import { siteOpsHandlers } from "./siteOps";
import { domainAddresses, domainDNS, resetSiteDNS, setDomainAddresses, signedIn, siteDNSHandlers } from "./siteDNS";
import { siteTypecheckHandlers } from "./siteTypecheck";

// Sites (#2559, #2604): the routes the portal's Sites section reads and writes,
// over module state so a write in one mock session is what the page reads back.
// `?state=` on the document's URL selects a state of the list for a screenshot.

const at = "2026-11-08T13:52:00Z";
const DEFAULT_KEEP = 50;
/** An environment; keep is its own release limit, undefined for the deployment's default. Its public domains come from the site's domains (withAddresses). */
const env = (name: string, release: number, requires_approval = false, internal_view = false, keep?: number, kept?: number): SiteEnvironment => ({
  name, release, requires_approval, who_may_release: name === "dev" ? "anyone" : "people", public_domains: [], internal_view, updated_by: "jane.doe@example.com", updated_at: at,
  keep_releases: keep ?? DEFAULT_KEEP, keep_releases_default: keep === undefined, releases_kept: kept ?? Math.min(release, keep || DEFAULT_KEEP),
});
const PAGES = "pages.example.net";
const PERSONAS = ["admin", "analyst", "finance-team", "management-team", "web-team"];

/** Every environment's pages address, the main one at the bare name; none for a two-character name, whose <site>--<env> DNS reserves (#2611). */
function pagesAddressesOf(s: Pick<Site, "name" | "main_environment" | "environments">, pages: string): Record<string, string> {
  const at = (env: string) => (!pages ? "" : env === s.main_environment ? `https://${s.name}.${pages}` : s.name.length === 2 ? "" : `https://${s.name}--${env}.${pages}`);
  return Object.fromEntries(s.environments.map((e) => [e.name, at(e.name)]));
}

/** The addresses the server answers with (#2607): each environment's first domain, else its pages address. */
/** manySites is a deployment of 60 sites, for the pager (#2658). */
function manySites(): Site[] {
  return Array.from({ length: 60 }, (_, i) => ({ ...sites[0]!, id: `site_many_${i}`, name: `site-${String(i).padStart(2, "0")}`, domains: [] }));
}

function withAddresses(s: Site, pages = PAGES): Site {
  const own = pagesAddressesOf(s, pages);
  // The server's rule (#2658): a public domain first, then another domain,
  // then the pages address.
  const domains = [...s.domains].sort((a, b) => Number(b.public) - Number(a.public) || a.hostname.localeCompare(b.hostname));
  const addresses = Object.fromEntries(
    s.environments.map((e) => {
      const d = domains.find((x) => x.environment === e.name);
      return [e.name, d ? `https://${d.hostname}` : own[e.name]!];
    }),
  );
  const onMain = domains.filter((d) => d.environment === s.main_environment).length;
  const note = pages && s.name.length === 2 ? addressNote(s.name, pages) : undefined;
  const environments = s.environments.map((e) => ({ ...e, public_domains: domains.filter((d) => d.environment === e.name && d.public).map((d) => d.hostname) }));
  const address = s.main_environment ? (addresses[s.main_environment] ?? "") : "";
  return {
    ...s, environments, address: pages || onMain ? address : "", more_domains: Math.max(0, onMain - 1), addresses, pages_addresses: own,
    ...(note ? { address_note: note } : {}),
  };
}

/** What the server tells a two-character site (#2611), word for word. */
function addressNote(name: string, pages: string): string {
  return (
    `A two-character site name puts "--" in the 3rd and 4th characters of an address like ${name}--prod.${pages}. ` +
    "DNS reserves that form, so certificate authorities refuse it. The main address still works; give each other environment people use a domain."
  );
}
const domain = (hostname: string, site: string, environment: string, isPublic = false) => ({
  hostname, site, environment, public: isPublic, primary: false, mode: "serve" as DomainMode, created_by: "jane.doe@example.com", created_at: at,
});

type MockDomain = Site["domains"][number];

// The certificates the marketing site's domains serve (#3114).
const certIssued: Certificate = { state: "issued", issuer: "Let's Encrypt (R11)", not_after: "2027-03-03T08:14:00Z", days_left: 77, addresses: ["198.51.100.4"], checked_at: at };
const certExpiring: Certificate = {
  state: "expiring", issuer: "Let's Encrypt (R10)", not_after: "2026-12-22T08:14:00Z", days_left: 6, addresses: ["198.51.100.4"], checked_at: at,
  last_error: "the certificate authority refused the renewal: the CAA record for example.com allows only another certificate authority",
};
const certNotServed: Certificate = {
  state: "not_served", addresses: ["203.0.113.9"], expected: ["198.51.100.4"], checked_at: at,
  last_error: "the TLS handshake failed: the server offered no certificate for go.example.com",
};

// roleRefusal applies a role to d as the server does (#2687), or names why it
// refuses: a redirect needs a primary, a primary never redirects, and a
// primary others redirect to is not given up.
function roleRefusal(s: Site, d: MockDomain, primary?: boolean, mode?: DomainMode): string {
  const peers = s.domains.filter((x) => x.environment === d.environment && x.hostname !== d.hostname);
  const nextPrimary = primary ?? !!d.primary;
  const nextMode = mode ?? (primary ? "serve" : (d.mode ?? "serve"));
  const redirecting = peers.filter((x) => x.mode === "redirect").map((x) => x.hostname);
  if (nextPrimary && nextMode === "redirect") return `${d.hostname} cannot be the primary and redirect`;
  if (nextMode === "redirect" && !peers.some((x) => x.primary)) return `${d.hostname} cannot redirect: environment "${d.environment}" has no primary domain to redirect to`;
  if (d.primary && !nextPrimary && redirecting.length) return `${d.hostname} is the primary that ${redirecting.join(", ")} redirect to`;
  if (nextPrimary) peers.forEach((x) => (x.primary = false));
  Object.assign(d, { primary: nextPrimary, mode: nextMode });
  const p = s.domains.find((x) => x.environment === d.environment && x.primary);
  s.domains.forEach((x) => (x.redirects_to = x.mode === "redirect" && x.environment === d.environment ? p?.hostname : x.redirects_to));
  return "";
}

function makeSites(): Site[] {
  const site = (name: string, description: string, owner: string, environments: Site["environments"], domains: Site["domains"], permissions: Site["permissions"], main = "prod"): Site =>
    withAddresses({
      id: `site_${name}`, name, description, owner_email: owner, main_environment: main, environments, domains, permissions,
      created_by: owner, created_at: "2026-09-14T18:20:00Z", updated_at: at, address: "", addresses: {}, pages_addresses: {},
    });
  const admin = { manage: true, own: true, delete: true };
  return [
    site("annual-report", "2026 annual report", "priya.nair@example.com", [env("dev", 2), env("prod", 0)], [], admin),
    // The caller only views docs, so the server sends only the environments that open for them.
    site("docs", "Product documentation", "sam.lee@example.com", [env("prod", 30, true)], [domain("docs.example.com", "docs", "prod")], { manage: false, own: false, delete: false }, ""),
    site(
      "marketing", "Company website", "jane.doe@example.com",
      // dev keeps its last 3, stage the deployment's default, prod every release it served (#2602).
      [env("dev", 12, false, false, 3, 3), env("stage", 11, false, true, undefined, 1), env("prod", 9, true, false, 0, 2)],
      [{ ...domain("go.example.com", "marketing", "stage"), certificate: certNotServed }, { ...domain("example.com", "marketing", "prod", true), primary: true, certificate: certIssued }, { ...domain("www.example.com", "marketing", "prod"), mode: "redirect" as DomainMode, redirects_to: "example.com", certificate: certExpiring }],
      admin,
    ),
  ].map((st) => ({
    ...st,
    media: st.name === "marketing" ? [media("/media/", "sites/marketing/media"), media("/downloads/", "sites/marketing/downloads"), media("/news/", "Newsroom/live", true)] : [],
    ...withApplication(st, st.name === "annual-report" ? { id: "app_reports", name: "reports" } : undefined),
  })).map((st) => (st.name === "marketing" ? { ...st, environments: st.environments.map(withContent) } : st));
}

// withApplication makes every environment of st a part of app (#2735), as the
// server reads an application's site parts back; [] when app is absent.
function withApplication(st: Site, app?: { id: string; name: string }): Pick<Site, "environments" | "applications"> {
  if (!app) return { environments: st.environments, applications: [] };
  return {
    environments: st.environments.map((e) => ({ ...e, application: app })),
    applications: [{ ...app, environments: st.environments.map((e) => e.name) }],
  };
}

// crowdedSite is the row that ran the Sites list off its card (#2612): a long
// name and description, a long owner address, an address of about 60
// characters, four environments and two domains on each. `?state=crowded`
// adds it to the list.
function crowdedSite(): Site {
  const name = "marketing-launch-fall-2026-regional-pages";
  const envs = [env("dev", 7), env("stage", 6), env("preview", 0), env("prod", 5, true)];
  return withAddresses({
    id: `site_${name}`, name, owner_email: "priya.ramanathan-oconnell@example.com", main_environment: "prod",
    description:
      "Landing pages for the fall launch: the pricing table, the signup form, the regional variants the field team asked for in September, the partner pages, the press kit and the event schedule, kept apart from the company website until the launch date so the regional teams can review every page before it goes out.",
    environments: envs,
    domains: envs.filter((e) => e.name !== "dev").flatMap((e) => [domain(`${e.name}.fall-launch.example.com`, name, e.name, e.name === "prod"), domain(`${e.name}.launch.example.org`, name, e.name)]),
    permissions: { manage: true, own: true, delete: true },
    created_by: "priya.ramanathan-oconnell@example.com", created_at: at, updated_at: at, address: "", addresses: {}, pages_addresses: {}, media: [],
  });
}

// twoCharSite is a site named before two-character names were refused (#2611):
// dev holds the main address, staging has no address and prod answers at its
// domain. It is not in the list; /portal/sites/ab opens it.
function twoCharSite(): Site {
  const owner = "mina.kowalski@example.com";
  return withAddresses({
    id: "site_ab", name: "ab", description: "Annual benefits guide", owner_email: owner, main_environment: "dev",
    environments: [env("dev", 15), env("staging", 14), env("prod", 13)],
    domains: [domain("ab.example.com", "ab", "prod", true)], permissions: { manage: true, own: true, delete: true },
    created_by: owner, created_at: at, updated_at: at, address: "", addresses: {}, pages_addresses: {}, media: [],
  });
}

/** An environment's pages from content (#2955): dev reads a folder of its own (#2956), and one of prod's records does not render. */
function withContent(e: SiteEnvironment): SiteEnvironment {
  const failures = e.name === "prod" ? [{ record: "posts/launch.json", line: 4, message: 'date: "next Tuesday" is not a date', since: at }] : [];
  return {
    ...e,
    media: e.name === "dev" ? [media("/news/", "Newsroom/drafts", true)] : [],
    shared_cache_seconds: e.name === "prod" ? 10 : 0,
    content: { records: 1204, pages: 1318, rendered_at: at, failures },
  };
}

function media(prefix: string, folder: string, content = false) {
  return { prefix, scope: "global" as const, scope_id: "", folder, content, created_by: "jane.doe@example.com", created_at: at };
}

/** The folder an environment serves at a prefix, the site's with no environment. */
function folderNow(s: Site, e: SiteEnvironment | undefined, prefix: string): string {
  return (e?.media?.find((m) => m.prefix === prefix) ?? s.media?.find((m) => m.prefix === prefix))?.folder ?? "";
}

/** What an approval says a folder change goes to, with how it is served when that changes (#3162). */
function folderChangedTo(s: Site, e: SiteEnvironment, m: { prefix: string; folder: string; content?: boolean }): string {
  const site = s.media?.find((x) => x.prefix === m.prefix);
  const was = !!(e.media?.find((x) => x.prefix === m.prefix) ?? site)?.content;
  const is = !!(m.folder ? m.content : site?.content);
  return `global:${m.folder || (site?.folder ?? "")}${is === was ? "" : is ? " as pages" : " as files"}`;
}

/** The folder each environment serves at each address (#3162), as the server reads a site back. */
function withFolders(s: Site): Site {
  const foldersOf = (e: SiteEnvironment) =>
    (s.media ?? []).map((m) => {
      const own = e.media?.find((x) => x.prefix === m.prefix);
      const { prefix, scope, scope_id, folder, content } = own ?? m;
      return { prefix, scope, scope_id, folder, content: !!content, own: !!own };
    });
  return { ...s, environments: s.environments.map((e) => ({ ...e, folders: foldersOf(e) })) };
}

/** A media address as the server stores it, or why it cannot be one. */
function mediaPrefix(raw: string): string | { detail: string } {
  const p = `/${raw.trim().replace(/^\/+|\/+$/g, "")}/`;
  if (p === "//" || p.startsWith("/_") || p.startsWith("/.well-known/")) return { detail: `media prefix ${raw}: "/", a path under /_ and /.well-known/ are the platform's` };
  return p;
}

/** Puts an environment after another in the site's order, last before prod with none named (#2617). */
function placeEnv(s: Site, e: SiteEnvironment, after?: string) {
  const at = after ? s.environments.findIndex((x) => x.name === after) + 1 : s.environments.findIndex((x) => x.name === "prod");
  const i = at <= 0 ? s.environments.length : at;
  s.environments = [...s.environments.slice(0, i), e, ...s.environments.slice(i)];
  Object.assign(s, withAddresses(s));
}

/** The deployment's branches (#2893), opened by address and from their original; the list leaves them out, so its rows stay as they were. */
function makeBranches(): Site[] {
  return Object.entries(BRANCHES).map(([name, b]) =>
    withAddresses({
      id: `site_${name}`, name, description: b.description, owner_email: b.owner, main_environment: "prod", environments: [env("dev", b.release), env("prod", 0)], domains: [],
      permissions: { manage: true, own: true, delete: true }, created_by: b.owner, created_at: b.branch.created_at, updated_at: at, address: "", addresses: {}, pages_addresses: {}, media: [], applications: [],
      branch: { ...b.branch },
    }),
  );
}

let branchSites = makeBranches();
let sites = makeSites();
const grant = (g: Partial<SiteGrant> & Pick<SiteGrant, "level">): SiteGrant => ({ email: "", persona: "", environments: [], granted_by: "jane.doe@example.com", created_at: at, ...g });
const makeGrants = (): Record<string, SiteGrant[]> => ({
  marketing: [
    grant({ email: "david.park@example.com", level: "manage" }),
    grant({ email: "pat.rivera@client.example", level: "view", environments: ["stage"], granted_by: "david.park@example.com" }),
    grant({ persona: "web-team", level: "view", environments: ["dev"] }),
  ],
});
let grants = makeGrants();
const jobs = new Map<string, SiteJob>();

const release = (number: number, note: string, served_in: string[], kept_by: string[], base = number - 1, source = `patch index.html`): SiteRelease => ({
  id: `srel_${number}`, number, source, note, file_count: 418, total_bytes: 61_200_000, base,
  redirects: [{ from: "/old", to: "/new", status: 301 }], created_by: "jane.doe@example.com", created_at: at, served_in, kept_by,
  changes: number === 5 ? { added: 418, changed: 0, removed: 0, size_change: 61_200_000 } : { added: 1, changed: 2, removed: 1, size_change: 1843 },
});
const removed = (number: number, note: string): SiteRelease => ({ ...release(number, note, [], []), pruned: true, pruned_at: "2026-11-10T03:00:00Z" });
const releases: SiteRelease[] = [
  release(12, "New pricing page", ["dev"], ["dev"], 11, "edit pricing/index.html"),
  release(11, "Footer links, new logo", ["stage"], ["dev", "stage"]),
  release(10, "Header spacing", [], ["dev"], 0, "upload"),
  release(9, "Fall homepage", ["prod"], ["prod", "application shop"]),
  removed(8, "Try a new header"),
  removed(7, "Fix a typo"),
  release(5, "Launch", [], ["prod"], 0, "branch holiday-pages release 6"),
];
// Release 9's previous release, 8, was removed before it was counted.
delete releases[3]!.changes;

/** What release 12's source holds or reads to no effect (#2960). */
const WARNINGS = [
  { file: "_data/authors.json", message: "Not read: a collection is a folder under _data. Move it into _data/authors/." },
  { file: "blog/index.html", line: 14, message: "site.data.post has no folder _data/post. Did you mean posts?" },
];

/** The moves each release's page lists (#2895), newest first, as the server sends them. */
const releaseMoves = (n: number) =>
  deploymentRows().filter((d) => d.to_release === n || d.from_release === n);

/** The site's moves, newest first. */
function deploymentRows(): SiteDeployment[] {
  return [
    { environment: "dev", action: "publish", from_release: 11, to_release: 12, actor: "jane.doe@example.com", created_at: at },
    { environment: "dev", action: "publish", from_release: 10, to_release: 11, actor: "jane.doe@example.com", created_at: at },
    { environment: "dev", action: "publish", from_release: 8, to_release: 10, actor: "jane.doe@example.com", created_at: at },
    { environment: "dev", action: "publish", from_release: 7, to_release: 8, actor: "jane.doe@example.com", created_at: at },
    { environment: "stage", action: "promote", from_release: 0, to_release: 11, actor: "jane.doe@example.com", decided_by: "elicitation", created_at: at },
    { environment: "prod", action: "promote", from_release: 5, to_release: 9, actor: "sarah.chen@example.com", created_at: at },
    { environment: "prod", action: "promote", from_release: 0, to_release: 5, actor: "sarah.chen@example.com", created_at: at },
    { environment: "dev", action: "branch", from_release: 4, to_release: 5, actor: "sam.lee@example.com", detail: "holiday-pages release 6", created_at: at },
  ];
}

const page = () => new URLSearchParams(window.location.search).get("state");
const find = (name: string) => [...sites, ...branchSites].find((s) => s.name === name);
const missing = () => HttpResponse.json({ detail: "no such site" }, { status: 404 });
const LIMITS = { max_release_files: 20000, max_file_bytes: 67108864, max_release_bytes: 2147483648, crawl_max_pages: 2000, crawl_max_bytes: 536870912 };

export function resetSitesMock() {
  sites = makeSites();
  branchSites = makeBranches();
  resetSiteBranches();
  grants = makeGrants();
  jobs.clear();
  dns.text = DNS_TEXT;
  resetSiteDNS();
  resetSiteFiles();
}

const REFUSED =
  "nothing was published: 2 files can't be served: .env and .git/HEAD have a segment starting with a dot. A release is public, so only .well-known may. Leave them out of the archive or the prefix.";

/**
 * publishJob starts a publish (#2593): running, in its second phase. In mock
 * mode a note naming "done", "refuse" or "stop" ends it that way at once, so
 * each ending can be looked at; a test ends one with endSiteJob.
 */
function publishJob(source: string, note: string): SiteJob {
  const j: SiteJob = {
    id: `sjob_${jobs.size + 1}`, kind: "publish", status: "running", phase: "Writing files", environment: "dev", source,
    done: 3020, total: 5214, pages: 0, bytes: 1_181_116_006, skipped_count: 0, redirects: 0, skipped: [], release: 0, created_by: "admin@example.com", created_at: at,
  };
  jobs.set(j.id, j);
  if (/\bdone\b/i.test(note)) endSiteJob(j.id, "done");
  else if (/\brefuse\b/i.test(note)) endSiteJob(j.id, "failed", REFUSED);
  else if (/\bstop\b/i.test(note)) endSiteJob(j.id, "stopped");
  return j;
}

/** newSite is a site just created, owned by the caller. */
function newSite(name: string, description: string): Site {
  return withAddresses({
    id: `site_${name}`, name, description, owner_email: "admin@example.com", main_environment: "prod", environments: [env("dev", 0), env("prod", 0)], domains: [],
    permissions: { manage: true, own: true, delete: true }, created_by: "admin@example.com", created_at: at, updated_at: at, address: "", addresses: {}, pages_addresses: {},
  });
}

/** addBranch creates the site a new branch is. */
function addBranch(name: string, description: string): Site {
  const s = newSite(name, description);
  branchSites = [...branchSites, s];
  return s;
}

/** endSiteJob ends a mocked job: published as release 13 with 6,118 pages, refused with error, or stopped. */
export function endSiteJob(id: string, status: "done" | "failed" | "stopped", error?: string) {
  const j = jobs.get(id);
  if (!j) return;
  Object.assign(j, { status, phase: "", ...(status === "done" ? { release: 13, done: j.total, pages: 6118 } : {}), ...(error ? { error } : {}) });
}

/** advanceSiteJob moves a running mocked job to another phase. */
export function advanceSiteJob(id: string, phase: string, done: number) {
  const j = jobs.get(id);
  if (j) Object.assign(j, { phase, done });
}

function job(kind: SiteJob["kind"], environment: string): SiteJob {
  const j: SiteJob = {
    id: `sjob_${jobs.size + 1}`, kind, status: "done", phase: "", environment, source: "site.zip", done: 418, total: 418, pages: kind === "crawl" ? 42 : 0, bytes: 1048576, skipped_count: kind === "crawl" ? 1 : 0,
    redirects: 3, skipped: kind === "crawl" ? [{ address: "/members/login", reason: "answered 403" }] : [], release: 13, created_by: "admin@example.com", created_at: at,
  };
  jobs.set(j.id, j);
  return j;
}

const base = "/api/v1/portal/sites";

export const siteHandlers = [
  http.get("/api/v1/portal/shared-sites", () =>
    HttpResponse.json({
      environments: [
        { site: "partner-review", environment: "dev", address: "https://partner-review--dev.pages.example.net", online: true },
        { site: "partner-review", environment: "staging", address: "https://staging.partner.example.com", online: false, message: "Back Monday" },
      ],
    }),
  ),
  http.get("/api/v1/portal/application-addresses/:name", () => HttpResponse.json({ page_origin: "https://shop.pages.example.net", domains: ["shop.example.com"] })),
  http.get(base, ({ request }) => {
    const state = page();
    const all = state === "empty" ? [] : state === "crowded" ? [...sites, crowdedSite()] : state === "many" ? manySites() : sites;
    const off = state === "previews-off";
    // q, limit and offset as the server reads them (#2658).
    const url = new URL(request.url);
    const q = (url.searchParams.get("q") ?? "").toLowerCase();
    const limit = Number(url.searchParams.get("limit") ?? 0);
    const offset = Number(url.searchParams.get("offset") ?? 0);
    const matched = all.filter(
      (s) => !q || [s.name, s.description, s.owner_email, ...s.domains.map((d) => d.hostname)].some((f) => f.toLowerCase().includes(q)),
    );
    const list = limit > 0 ? matched.slice(offset, offset + limit) : matched.slice(offset);
    return HttpResponse.json({
      sites: list.map((s) => withAddresses(s, off ? "" : PAGES)), total: matched.length, pages_domain: off ? "" : PAGES, limits: LIMITS, can_create: true, admin: true,
    });
  }),
  http.get(`${base}/:site/environments/:env/tile`, () => new HttpResponse(null, { status: 404 })),
  http.post(base, async ({ request }) => {
    const b = (await request.json()) as { name: string; description: string };
    if (b.name.length === 2) {
      return HttpResponse.json(
        {
          detail: `address ${b.name}--dev has "--" in its 3rd and 4th characters, the form DNS reserves for an encoded international domain name (RFC 5891), so certificate authorities refuse it: a site name cannot be two characters`,
        },
        { status: 422 },
      );
    }
    const s = newSite(b.name, b.description);
    sites = [...sites, s];
    return HttpResponse.json(s, { status: 201 });
  }),
  http.get(`${base}/:site`, ({ params }) => {
    const s = find(params.site as string) ?? (params.site === "ab" ? twoCharSite() : undefined);
    if (!s) return missing();
    const manage = s.permissions.manage && dns.text ? { dns_instructions: dns.text, domain_dns: domainDNS(dns.text, s.domains) } : {};
    return HttpResponse.json({ ...withFolders(withAddresses(s)), ...manage, ...(s.permissions.manage ? { domain_addresses: domainAddresses() } : {}) });
  }),
  http.patch(`${base}/:site`, async ({ params, request }) => {
    const s = find(params.site as string);
    if (!s) return missing();
    const b = (await request.json()) as Partial<Site> & { media?: { prefix: string; scope: string; scope_id: string; folder: string; content?: boolean }[] };
    if (b.media) {
      if (!s.permissions.manage) return HttpResponse.json({ detail: "you do not have permission to do this on this site" }, { status: 403 });
      const next = [];
      for (const m of b.media) {
        const prefix = mediaPrefix(m.prefix);
        if (typeof prefix !== "string") return HttpResponse.json(prefix, { status: 422 });
        if (m.folder.startsWith("reports/")) return HttpResponse.json({ detail: `there is no folder ${m.folder} in that library that you can read` }, { status: 422 });
        const kept = s.media?.find((x) => x.prefix === prefix && x.folder === m.folder);
        next.push(kept && kept.content === !!m.content ? kept : { ...media(prefix, m.folder, m.content), scope: m.scope as "global", scope_id: m.scope_id, created_by: "admin@example.com" });
      }
      s.media = next;
      delete b.media;
    }
    Object.assign(s, b);
    return HttpResponse.json(s);
  }),
  http.delete(`${base}/:site`, ({ params }) => {
    sites = sites.filter((s) => s.name !== params.site);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${base}/:site/releases`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const find = (q.get("find") ?? "").toLowerCase();
    const environment = q.get("environment") ?? "";
    const limit = Number(q.get("limit") ?? 0) || 20;
    const offset = Number(q.get("offset") ?? 0);
    if (limit < 0 || limit > 200 || offset < 0) return HttpResponse.json({ detail: "limit is 0 to 200 (0 or none is 20) and offset is 0 or more" }, { status: 400 });
    const served = new Set(deploymentRows().filter((d) => d.environment === environment).flatMap((d) => [d.to_release, d.from_release]));
    const matching = releases.filter((r) => (!find || `${r.note} ${r.source}`.toLowerCase().includes(find)) && (!environment || served.has(r.number)));
    return HttpResponse.json({ releases: matching.slice(offset, offset + limit), total: matching.length, limit, offset });
  }),
  http.post(`${base}/:site/releases/:n/export`, async ({ params, request }) => {
    const b = (await request.json()) as { rendered?: boolean; path?: string; filename?: string };
    const n = Number(params.n);
    const filename = b.filename || `${String(params.site)}-${n}.zip`;
    if (filename === "taken.zip") return HttpResponse.json({ detail: `A file named ${filename} is already in ${b.path}. Choose another name.` }, { status: 422 });
    const path = b.path || `exports/sites/${String(params.site)}`;
    return HttpResponse.json({
      site: params.site, release: n, rendered: b.rendered !== false, files: 61, bytes: 4_400_000, reference: "mcp:resource:res_export", served: false,
      resource: { resource_id: "res_export", filename, path, uri: `mcp://user/${path}/${filename}`, size_bytes: 4_200_000 },
      left_out: { content_folders: ["posts"], pages: 25, paths: ["blog/a/index.html"], note: "Pages made from the content folder posts are not part of a release, so they are not in the zip." },
      message: "",
    });
  }),
  http.get(`${base}/:site/releases/:n`, ({ params }) => {
    const r = releases.find((x) => x.number === Number(params.n));
    if (!r) return HttpResponse.json({ detail: "no such release" }, { status: 404 });
    if (r.pruned) return HttpResponse.json({ ...r, files: [], deployments: releaseMoves(r.number) });
    const files = [
      { path: "index.html", content_type: "text/html", size: 38000, gzip_size: 9000, brotli_size: 7000 },
      { path: "404.html", content_type: "text/html", size: 6000 },
    ];
    return HttpResponse.json({ ...r, files, deployments: releaseMoves(r.number), warnings: params.site === "marketing" && r.number === 12 ? WARNINGS : [] });
  }),
  http.get(`${base}/:site/compare`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const from = Number(q.get("from") ?? 0);
    const to = Number(q.get("to") ?? 0);
    if (releases.find((r) => r.number === from || r.number === to)?.pruned) {
      return HttpResponse.json({ detail: "release 8 was removed by the release limit (dev keeps the last 3, prod keeps every release, keep_releases)" }, { status: 422 });
    }
    return HttpResponse.json({ from, to, changed: ["pricing/index.html", "css/site.css"], added: ["images/logo-2026.svg"], removed: ["images/logo.svg"], redirects_added: [{ from: "/a", to: "/b", status: 301 }], redirects_removed: [] });
  }),
  http.get(`${base}/:site/compare-pages`, ({ request }) => {
    const q = new URL(request.url).searchParams;
    const removed = [q.get("from"), q.get("to")].map(Number).find((n) => releases.find((r) => r.number === n)?.pruned);
    if (removed) {
      return HttpResponse.json({ detail: `release ${removed} was removed by the release limit, so it cannot be compared` }, { status: 422 });
    }
    return HttpResponse.json(comparedPages(q.getAll("change"), Number(q.get("offset") ?? 0)));
  }),
  http.get(`${base}/:site/compare-pages/diff`, ({ request }) => {
    const path = new URL(request.url).searchParams.get("path") ?? "";
    return HttpResponse.json(comparedPage(path));
  }),
  http.get(`${base}/:site/deployments`, ({ request }) => {
    const all = deploymentRows();
    const environment = new URL(request.url).searchParams.get("environment");
    return HttpResponse.json({ deployments: environment ? all.filter((d) => d.environment === environment) : all });
  }),
  http.post(`${base}/:site/publish`, async ({ request }) => {
    const b = (await request.json()) as { note?: string; archive?: string; folder?: string; source?: string; from_bucket?: { connection: string; bucket: string; prefix?: string } };
    if ([b.archive, b.folder, b.from_bucket].filter(Boolean).length !== 1) {
      return HttpResponse.json({ detail: "publish names one source: an archive, a folder or from_bucket" }, { status: 422 });
    }
    const from = b.from_bucket;
    if (from?.connection === "locked-s3") {
      return HttpResponse.json(
        { detail: `nothing was published: ${from.connection} refused to list ${from.bucket}/${from.prefix ?? ""}: access denied. The connection's credentials can't read that prefix.` },
        { status: 422 },
      );
    }
    const label = b.source ?? (from ? `s3://${from.bucket}/${from.prefix ?? ""} on connection ${from.connection}` : (b.archive ?? b.folder ?? ""));
    return HttpResponse.json(publishJob(label, b.note ?? ""), { status: 202 });
  }),
  http.post(`${base}/:site/copy`, () => HttpResponse.json(job("crawl", "dev"), { status: 202 })),
  http.get(`${base}/:site/forms`, () => HttpResponse.json({ forms: ["contact-us", "newsletter"] })),
  http.get(`${base}/:site/jobs`, () => HttpResponse.json({ jobs: [...jobs.values()].filter((j) => j.status === "running") })),
  http.get(`${base}/:site/jobs/:id`, ({ params }) => HttpResponse.json(jobs.get(params.id as string))),
  http.post(`${base}/:site/jobs/:id/stop`, ({ params }) => {
    endSiteJob(params.id as string, "stopped");
    return new HttpResponse(null, { status: 204 });
  }),
  http.post(`${base}/:site/promote`, async ({ request }) => {
    const b = (await request.json()) as { to: string };
    return HttpResponse.json({ environment: b.to, release: 11, status: "promoted" });
  }),
  http.post(`${base}/:site/rollback`, async ({ request }) => {
    const b = (await request.json()) as { environment: string; release: number };
    return HttpResponse.json({ environment: b.environment, release: b.release, status: "rollback" });
  }),
  http.post(`${base}/:site/domains`, async ({ params, request }) => {
    const b = (await request.json()) as { hostname: string; environment: string; public?: boolean; after?: string; primary?: boolean; mode?: DomainMode };
    const s = find(params.site as string);
    if (!s) return missing();
    if (b.environment === "dev") return HttpResponse.json({ detail: "dev is where changes are made and cannot have a domain: add the domain to the environment people use, and promote dev's release to it" }, { status: 422 });
    if (s.domains.some((d) => d.hostname === b.hostname)) return HttpResponse.json({ detail: "that domain is already in use" }, { status: 409 });
    if (!s.environments.some((e) => e.name === b.environment)) placeEnv(s, env(b.environment, 0), b.after);
    const gated = !!s.environments.find((e) => e.name === b.environment)?.requires_approval;
    const waits = !!b.public && gated && !s.permissions.delete;
    const d: MockDomain = domain(b.hostname, s.name, b.environment, !!b.public && !waits);
    s.domains.push(d);
    const refusal = b.primary !== undefined || b.mode ? roleRefusal(s, d, b.primary, b.mode) : "";
    if (refusal) {
      s.domains = s.domains.filter((x) => x !== d);
      return HttpResponse.json({ detail: refusal }, { status: 422 });
    }
    Object.assign(s, withAddresses(s));
    return HttpResponse.json({ ...d, status: waits ? "awaiting_approval" : "done", ...(waits ? { approval: { id: "apr_public1" } } : {}) }, { status: 201 });
  }),
  http.put(`${base}/:site/domains/:hostname`, async ({ params, request }) => {
    const b = (await request.json()) as { public?: boolean; primary?: boolean; mode?: DomainMode };
    const s = find(params.site as string);
    const d = s?.domains.find((x) => x.hostname === params.hostname);
    if (!s || !d) return HttpResponse.json({ detail: "no such domain" }, { status: 404 });
    if (b.primary !== undefined || b.mode) {
      const refusal = roleRefusal(s, d, b.primary, b.mode);
      if (refusal) return HttpResponse.json({ detail: refusal }, { status: 422 });
      if (b.public === undefined) return HttpResponse.json({ ...d, status: "done" });
    }
    const gated = !!s.environments.find((e) => e.name === d.environment)?.requires_approval;
    if (b.public && !d.public && gated && !s.permissions.delete) return HttpResponse.json({ ...d, status: "awaiting_approval", approval: { id: "apr_public1" } });
    d.public = !!b.public;
    Object.assign(s, withAddresses(s));
    return HttpResponse.json({ ...d, status: "done" });
  }),
  // Check again (#3114): a second within a minute answers the last result.
  http.post(`${base}/:site/domains/:hostname/check`, ({ params }) => {
    const s = find(params.site as string);
    const d = s?.domains.find((x) => x.hostname === params.hostname);
    if (!s || !d) return HttpResponse.json({ detail: "no such domain" }, { status: 404 });
    const now = new Date();
    if (d.certificate && now.getTime() - new Date(d.certificate.checked_at).getTime() < 60_000) {
      return HttpResponse.json({ hostname: d.hostname, certificate: d.certificate, checked: false, next_check_at: new Date(new Date(d.certificate.checked_at).getTime() + 60_000).toISOString() });
    }
    d.certificate = { ...(d.certificate ?? { state: "not_served", addresses: ["203.0.113.9"], expected: ["198.51.100.4"] }), checked_at: now.toISOString() };
    return HttpResponse.json({ hostname: d.hostname, certificate: d.certificate, checked: true });
  }),
  http.delete(`${base}/:site/domains/:hostname`, ({ params }) => {
    const s = find(params.site as string);
    const d = s?.domains.find((x) => x.hostname === params.hostname);
    const redirecting = d?.primary ? s!.domains.filter((x) => x.environment === d.environment && x.mode === "redirect").map((x) => x.hostname) : [];
    if (d && redirecting.length) {
      return HttpResponse.json({ detail: `${d.hostname} is the primary that ${redirecting.join(", ")} redirect to: make another domain of environment "${d.environment}" primary, or set those to serve, before removing it` }, { status: 422 });
    }
    if (s) s.domains = s.domains.filter((x) => x.hostname !== params.hostname);
    return new HttpResponse(null, { status: 204 });
  }),
  http.get(`${base}/:site/access`, ({ params }) => {
    const s = find(params.site as string);
    if (!s) return missing();
    const list = grants[s.name] ?? [];
    const notSignedIn = [...new Set(list.filter((g) => g.email && !signedIn(g.email)).map((g) => g.email))];
    return HttpResponse.json({ owner_email: s.owner_email, grants: list, personas: PERSONAS, not_signed_in: notSignedIn });
  }),
  http.put(`${base}/:site/access`, async ({ params, request }) => {
    const b = (await request.json()) as { email?: string; persona?: string; level: SiteGrant["level"]; environments?: string[] };
    const key = params.site as string;
    const g = grant({ email: b.email ?? "", persona: b.persona ?? "", level: b.level, environments: b.environments ?? [], granted_by: "admin@example.com" });
    grants[key] = [...(grants[key] ?? []).filter((x) => (g.persona ? x.persona !== g.persona : x.email !== g.email)), g];
    if (!g.email) return HttpResponse.json(g);
    const known = signedIn(g.email);
    const note = `${g.email} has not signed in to the platform yet. The grant is saved and takes effect the first time that address signs in. Check the spelling if you expected someone who already uses the platform.`;
    return HttpResponse.json({ ...g, account_exists: known, ...(known ? {} : { note }) });
  }),
  http.delete(`${base}/:site/access`, ({ params, request }) => {
    const q = new URL(request.url).searchParams;
    const email = q.get("email");
    const persona = q.get("persona");
    grants[params.site as string] = (grants[params.site as string] ?? []).filter((g) => (persona ? g.persona !== persona : g.email !== email));
    return new HttpResponse(null, { status: 204 });
  }),
  http.put(`${base}/:site/environments/:name`, async ({ params, request }) => {
    const s = find(params.site as string);
    if (!s) return missing();
    const b = (await request.json()) as {
      requires_approval?: boolean; public?: boolean; internal_view?: boolean; keep_releases?: number | "default"; after?: string;
      status?: "online" | "offline" | "redirect"; message?: string; back_at?: string; redirect_to?: string; keep_path?: boolean; rename_to?: string; who_may_release?: "anyone" | "people";
      access?: "platform" | "application"; shared_cache_seconds?: number;
      media?: { prefix: string; scope: "global" | "user" | "persona" | "project" | ""; scope_id: string; folder: string; content?: boolean }[];
    };
    const name = params.name as string;
    const named = s.environments.find((x) => x.name === name);
    if (b.rename_to && named) {
      named.name = b.rename_to;
      Object.assign(s, withAddresses(s));
      return HttpResponse.json({ site: s, status: "done" });
    }
    if (b.status && named) {
      Object.assign(named, { status: b.status, message: b.message, back_at: b.back_at, redirect_to: b.redirect_to, keep_path: b.keep_path, status_changed_by: "admin@example.com", status_changed_at: new Date().toISOString() });
      return HttpResponse.json({ site: s, status: "done" });
    }
    if (b.public !== undefined) {
      return HttpResponse.json(
        {
          detail: `public is a setting of a domain, not of an environment: every address of ${name} on the pages domain asks for a sign-in. Add a domain to ${name} and set public on it (add_domain with public, or set_domain).`,
        },
        { status: 422 },
      );
    }
    if (b.access === "application" && named) {
      // #2878: opening an environment to its application's people needs it
      // to be part of an application, and waits in Approvals where it
      // requires approval.
      if (!named.application) {
        return HttpResponse.json({ detail: `access application: ${s.name}/${name} is not a part of an application with an environment named ${name}` }, { status: 422 });
      }
      if (named.requires_approval) {
        return HttpResponse.json({
          site: s, status: "awaiting_approval",
          approval: { id: "apr_site_app", subject_kind: "site_environment", purpose: "site_application", status: "pending" },
        });
      }
    }
    if (b.media && named) {
      const changes = b.media.map((m) => `${m.prefix} from global:${folderNow(s, named, m.prefix)} to ${folderChangedTo(s, named, m)}`);
      if (named.requires_approval && !s.permissions.delete) {
        return HttpResponse.json({
          site: s, status: "awaiting_approval",
          approval: { id: "apr_site_folder", subject_kind: "site_environment", purpose: "site_folder", status: "pending", rendering: changes.join("\n") },
        });
      }
      for (const m of b.media) {
        named.media = (named.media ?? []).filter((x) => x.prefix !== m.prefix);
        if (m.folder) named.media.push({ ...media(m.prefix, m.folder, m.content), scope: m.scope || "global", scope_id: m.scope_id });
      }
    }
    if (b.shared_cache_seconds !== undefined && named) named.shared_cache_seconds = b.shared_cache_seconds;
    if (b.access !== undefined && named) named.access = b.access;
    if (b.keep_releases !== undefined && !s.permissions.own) return HttpResponse.json({ detail: "you do not have permission to do this on this site" }, { status: 403 });
    let e = s.environments.find((x) => x.name === name);
    if (!e) {
      e = env(name, 0);
      placeEnv(s, e, b.after);
    } else if (b.after) {
      if (name === "dev" || name === "prod") return HttpResponse.json({ detail: `${name} is always ${name === "dev" ? "first" : "last"}, so it cannot be moved. Move an environment between dev and prod instead.` }, { status: 422 });
      s.environments = s.environments.filter((x) => x.name !== name);
      placeEnv(s, e, b.after);
    }
    Object.assign(e, {
      ...(b.requires_approval !== undefined ? { requires_approval: b.requires_approval } : {}),
      ...(b.internal_view !== undefined ? { internal_view: b.internal_view } : {}),
      ...(b.who_may_release ? { who_may_release: b.who_may_release } : {}),
    });
    if (b.keep_releases !== undefined) {
      const keep = b.keep_releases === "default" ? DEFAULT_KEEP : b.keep_releases;
      Object.assign(e, { keep_releases: keep, keep_releases_default: b.keep_releases === "default", releases_kept: keep === 0 ? e.releases_kept : Math.min(e.releases_kept, keep) });
    }
    Object.assign(s, withAddresses(s));
    return HttpResponse.json({ site: s, status: "done" });
  }),
  http.put(`${base}/:site/main-environment`, async ({ params, request }) => {
    const s = find(params.site as string);
    if (!s) return missing();
    const b = (await request.json()) as { environment: string };
    s.main_environment = b.environment;
    Object.assign(s, withAddresses(s));
    return HttpResponse.json(s);
  }),
  http.get("/api/v1/admin/sites/domains", () =>
    HttpResponse.json({
      addresses: [
        { hostname: "example.com", kind: "domain", site: "marketing", environment: "prod", primary: true, mode: "serve", created_by: "jane.doe@example.com", created_at: at, certificate: certIssued },
        { hostname: "www.example.com", kind: "domain", site: "marketing", environment: "prod", mode: "redirect", redirects_to: "example.com", created_by: "jane.doe@example.com", created_at: at, certificate: certExpiring },
        { hostname: "marketing.pages.example.net", kind: "site_address", site: "marketing", environment: "dev", created_by: "jane.doe@example.com", created_at: at },
        { hostname: "shop.example.com", kind: "application", application: "shop", created_by: "sarah.chen@example.com", created_at: at },
      ],
      ...(dns.text ? { dns_instructions: dns.text } : {}),
      domain_addresses: domainAddresses(),
    }),
  ),
  http.post("/api/v1/admin/sites/domains", () => HttpResponse.json({}, { status: 201 })),
  http.delete("/api/v1/admin/sites/domains/:hostname", () => new HttpResponse(null, { status: 204 })),
  http.get("/api/v1/admin/settings/sites", () =>
    HttpResponse.json({ pages_domain: "pages.example.net", dns_instructions: dns.text, domain_addresses: domainAddresses(), ...LIMITS, releases_keep: retention.keep_default, releases_mode: retention.mode, updated_by: "sarah.chen@example.com", updated_at: at }),
  ),
  http.put("/api/v1/admin/settings/sites", async ({ request }) => {
    const b = (await request.json()) as { pages_domain: string; dns_instructions?: string; domain_addresses?: string[]; releases_keep?: number; releases_mode?: "delete" | "report" };
    const host = (b.domain_addresses ?? []).find((a) => /[g-z]/i.test(a));
    if (host) return HttpResponse.json({ detail: `sites.domain_addresses: "${host}" is not an IP address. Enter an IPv4 or IPv6 address, not a hostname` }, { status: 422 });
    if (b.pages_domain.includes("portal.")) {
      return HttpResponse.json({ detail: "sites.pages_domain holds the portal's host, so a page could be served where the portal is" }, { status: 422 });
    }
    if (b.releases_keep !== undefined && b.releases_keep < 0) {
      return HttpResponse.json({ detail: "sites.releases.keep_default: 0 (keep every release) to 100000, not -1" }, { status: 422 });
    }
    if (Array.from(b.dns_instructions ?? "").length > 4000) {
      return HttpResponse.json({ detail: "DNS instructions can be at most 4,000 characters" }, { status: 422 });
    }
    if (b.dns_instructions !== undefined) dns.text = b.dns_instructions;
    if (b.domain_addresses !== undefined) setDomainAddresses(b.domain_addresses);
    if (b.releases_keep !== undefined) retention.keep_default = b.releases_keep;
    if (b.releases_mode) retention.mode = b.releases_mode;
    return HttpResponse.json({ ...b, updated_by: "admin@example.com", updated_at: at });
  }),
  http.get("/api/v1/admin/sites/retention", () => {
    const sweep = { ...SWEEP, mode: retention.mode };
    return HttpResponse.json({ keep_default: retention.keep_default, mode: retention.mode, orphan_grace: "24h0m0s", every: "24h0m0s", sweeps: page() === "no-cleanup" ? [] : [sweep] });
  }),
  ...siteFileHandlers,
  ...siteTypecheckHandlers,
  ...siteBranchHandlers(find, () => [...branchSites, ...sites], addBranch),
  ...siteCopyHandlers(find, addBranch),
  ...siteOpsHandlers(find, () => sites.map((s) => s.name)),
  ...siteDNSHandlers(() => dns.text),
  // Where a file answers on sites (#3568): one whose original name differs.
  http.get("/api/v1/resources/:id/site-addresses", ({ params }) => {
    const id = String(params.id);
    if (id !== "res-005") return HttpResponse.json({ addresses: [], others: false });
    const path = "handbook/runbooks/etl-runbook.md";
    return HttpResponse.json({
      addresses: [
        { site: "acme-docs", environment: "dev", address: `https://acme-docs--dev.pages.example.com/${path}` },
        { site: "acme-docs", environment: "prod", address: `https://docs.example.com/${path}` },
      ],
      others: true,
    });
  }),
  // A file a site serves from a mounted media folder goes only with force (#2591).
  http.delete("/api/v1/resources/:id", ({ params, request }) => {
    const served = String(params.id).startsWith("res-media-");
    if (served && new URL(request.url).searchParams.get("force") !== "true") {
      return HttpResponse.json(
        { detail: "1 site(s) serve this file from a mounted media folder; delete it with force=true to take it off their pages" },
        { status: 409 },
      );
    }
    return HttpResponse.json({ status: "deleted" });
  }),
];

const DNS_TEXT = "For a name such as `docs.example.com`, create a **CNAME** to `edge.example.net`.\n\nFor a bare domain, create an **A** record to `203.0.113.10`.\n\nQuestions: it-help@example.com";
const dns = { text: DNS_TEXT };

const retention: { keep_default: number; mode: "delete" | "report" } = { keep_default: DEFAULT_KEEP, mode: "delete" };
const SWEEP = {
  mode: "delete", sites_swept: 23, releases: 1284, rewritten: 4, files: 312, bytes: 3_435_973_837, orphans: 6, orphan_bytes: 1_200_000,
  skipped: 0, refused: 0, failed: 0, started_at: "2026-11-11T03:00:00Z", finished_at: "2026-11-11T03:00:41Z",
};
