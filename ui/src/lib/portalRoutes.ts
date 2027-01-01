// The set of paths the portal shell renders something for, in one module.
//
// The shell is a switch: each page is a condition on the path, and a path that
// matches no condition renders nothing. That is silent by construction, and
// what it produces is the worst of the three readings a person could take from
// it — /assets/ renders the chrome, the title "Assets", and an empty content
// area, which is indistinguishable from being told they own no assets. Nothing
// was even requested; the page never asked (#1359).
//
// So the shell asks this module first. A path with a canonical form redirects
// to it, a path with no page says so, and only a recognized path reaches the
// switch. Recognition lives here rather than as a final `else` inside the
// switch because the switch is spread across six section components that each
// own their own matching, and none of them can see whether another matched.

import { catalogRedirect, myWorkRedirect, promptRedirect, referenceRedirect } from "./oldAddresses";
import { peopleRedirect } from "./peopleRedirect";

/** ADMIN_PREFIX is the segment that makes a route the administrator's. */
const ADMIN_PREFIX = "/admin";

/** SITE_TABS are a site's tabs (#2559, #2590), in the order its page shows them. */
export const SITE_TABS = ["environments", "files", "media", "releases", "branches", "release", "traffic", "access", "domains", "history"] as const;

/** PROJECT_TABS are a project's tabs past Overview, each its own address under the project (#3558). */
export const PROJECT_TABS = ["work", "discussions", "timeline", "reports", "knowledge", "resources", "team", "details"] as const;

/**
 * PROJECT_PAGES are the addresses under a tab that name something in it: one
 * epic or work item by its reference, one topic, one knowledge page, and
 * each folder of Resources (#2996). A tab with none is only its own address.
 */
const PROJECT_PAGES: Partial<Record<(typeof PROJECT_TABS)[number], string>> = {
  work: "/[^/]+",
  discussions: "/[^/]+",
  knowledge: "/[^/]+",
  resources: "(?:/[^/]+)+",
};

/**
 * SITE_ROUTES are the Sites section's detail addresses: a site with one of its
 * tabs, one release, and one of dev's files opened to edit or to create
 * (#2590). The section matches with these same patterns (SiteRoutes), so every
 * page it renders is one the shell knows, and a tab it has no page for is not
 * found rather than shown as Environments (#2622).
 */
export const SITE_ROUTES = {
  site: new RegExp(`^/sites/([^/]+)(?:/(${SITE_TABS.join("|")}))?$`),
  release: /^\/sites\/([^/]+)\/releases\/(\d+)$/,
  /** One file of a release, read-only in the viewer (#2629). */
  releaseFile: /^\/sites\/([^/]+)\/releases\/(\d+)\/file\/(.+)$/,
  file: /^\/sites\/([^/]+)\/(file|newfile)\/(.+)$/,
} as const;

/** The tabs of an application, by the last part of their address. Its flow, which comes first, has none: "flow" and "diagram" are older addresses of it. */
export const APPLICATION_TABS = ["overview", "flow", "parts", "diagram", "releases", "variables", "secrets"] as const;
export const APPLICATION_ROUTE = new RegExp(`^/applications/([^/]+)(?:/(${APPLICATION_TABS.join("|")}))?$`);

/** The parts of an automation, by the last part of their address. Its flow has none, and a library's overview (#3405, #3630). */
export const AUTOMATION_PARTS = ["overview", "runs", "submissions", "handlers", "source", "tests", "flow", "versions", "libraries", "files", "access", "used-by"] as const;
const AUTOMATION_ROUTE = new RegExp(`^(?:/admin)?/automations/[^/]+(?:/(?:${AUTOMATION_PARTS.join("|")}))?$`);

/** CONNECTION_PARTS are the parts of a connection's page after its overview, each with an address of its own (#3462). */
export const CONNECTION_PARTS = ["sign-in", "operations", "tools", "enrichment", "schema", "health", "migrations", "maintenance", "console", "handlers", "test", "settings", "edit"] as const;

/** CONNECTION_ROUTE is one connection by its kind and name, with one of its parts. */
export const CONNECTION_ROUTE = new RegExp(`^/admin/connections/([^/]+)/([^/]+)(?:/(${CONNECTION_PARTS.join("|")}))?$`);

/** CATALOG_ROUTE is one API catalog with one of its parts, and one of its API descriptions (#3457). */
export const CATALOG_ROUTE = /^\/admin\/api-catalogs\/([^/]+)(?:\/(descriptions(?:\/([^/]+))?|knowledge))?$/;

// KNOWN_ROUTES are the paths the shell renders a page for exactly. A section
// with a detail view lists its index here and its detail pattern below.
export const KNOWN_ROUTES: readonly string[] = [
  "/",
  "/assets",
  "/unused",
  // Everything that matches some words, or an attribute (#3291).
  "/search",
  "/duplicates",
  "/trash",
  "/views",
  "/activity",
  "/apis",
  "/activity/sessions",
  "/activity/calls",
  "/collections",
  "/resources",
  "/feedback",
  "/settings",
  "/profile",
  "/knowledge",
  "/knowledge/pages",
  "/knowledge/trash",
  "/knowledge/new",
  "/knowledge/graph",
  "/knowledge/catalog",
  "/knowledge/catalog/glossary",
  "/knowledge/catalog/tags",
  "/knowledge/catalog/domains",
  "/knowledge/catalog/data-products",
  "/knowledge/insights",
  "/knowledge/changes",
  "/knowledge/memory",
  "/prompts",
  "/scratch-tables",
  "/automations",
  "/applications",
  "/chat",
  "/work",
  "/projects",
  "/sites",
  "/approvals",
  "/admin",
  "/admin/assets",
  "/admin/audit",
  "/admin/collections",
  "/admin/tools",
  "/admin/description",
  "/admin/agent-instructions",
  "/admin/api-catalogs",
  "/admin/api-reference",
  "/admin/apis",
  "/admin/connections",
  "/admin/personas",
  "/admin/prompts",
  "/admin/resources",
  "/admin/automations",
  "/admin/domains",
  "/admin/sessions",
  "/admin/calls",
  "/admin/keys",
  "/admin/users",
  "/admin/oauth-clients",
  "/admin/secrets",
  "/admin/platform-feedback",
  "/admin/webhooks",
  "/admin/catalog",
  "/admin/catalog/settings",
  "/admin/catalog/descriptions",
  "/admin/catalog/import",
  "/admin/changelog",
  "/admin/settings",
  "/admin/storage",
  "/admin/tags",
];

// KNOWN_PATTERNS are the detail routes: an index above plus an identifier. The
// identifier is matched as "anything non-empty" rather than as a uuid, because
// several of these carry an encoded session or call id rather than a uuid, and
// a page that loads and reports "no such record" is a better answer to a
// mistyped id than a not-found page that never asked.
const KNOWN_PATTERNS: readonly RegExp[] = [
  // One chat (#3602).
  /^\/chat\/[^/]+$/,
  // A site, one of its tabs, one release and one file (#2559, #2622).
  ...Object.values(SITE_ROUTES),
  /^\/assets\/.+$/,
  /^\/shared\/assets\/.+$/,
  // One saved view (#2505).
  /^\/views\/[^/]+$/,
  /^\/activity\/sessions\/.+$/,
  /^\/activity\/calls\/.+$/,
  /^\/collections\/[^/]+$/,
  /^\/collections\/[^/]+\/edit$/,
  /^\/collections\/[^/]+\/assets\/.+$/,
  /^\/knowledge\/pages\/.+$/,
  // One insight, changeset or memory (#3338 to #3341).
  /^\/knowledge\/(?:insights|changes|memory)\/[^/]+$/,
  /^\/prompts\/.+$/,
  // One managed resource is exactly one segment; browsing the library is at
  // least two, starting with "lib" (#1530). Keeping the two shapes disjoint is
  // what lets a folder path live in the route beside a resource id.
  /^\/resources\/[^/]+$/,
  /^\/resources\/lib\/[^/]+(\/[^/]+)*$/,
  // One registered table (#1472): the address the Scratch Tables listing opens
  // on row click, so a registration can be linked to rather than only found.
  /^\/scratch-tables\/[^/]+$/,
  // One automation and each of its parts, also among the administration pages (#3405).
  AUTOMATION_ROUTE,
  // One application, and each of its tabs (#2411, #3369).
  APPLICATION_ROUTE,
  // One project, and each of its tabs with what the tab opens.
  /^\/projects\/[^/]+$/,
  ...PROJECT_TABS.map((tab) => new RegExp(`^/projects/[^/]+/${tab}(?:${PROJECT_PAGES[tab] ?? ""})?$`)),
  // All work with one value of an attribute (#3156): group, attribute, value.
  /^\/attributes\/[^/]+\/[^/]+\/[^/]+$/,
  // One approval request (#2907): the page its email and the Inbox open.
  /^\/approvals\/[^/]+$/,
  // One run of one script (#1405): the address the cross-script Runs listing
  // links to, which opens that run in its script's history. Both script shapes
  // are matched exactly rather than as "anything under /automations", so a path
  // under a script that names no page gets the not-found page instead of a
  // blank one.
  /^\/automations\/[^/]+\/runs\/[^/]+$/,
  // One vendor template (#2880).
  /^\/automations\/templates\/[^/]+\/[^/]+$/,
  // One operation of the portal, and the addresses of the page before (#3460).
  /^\/admin\/api-reference\/.+$/,
  /^\/admin\/prompts\/[^/]+(?:\/edit)?$/,
  /^\/admin\/assets\/.+$/,
  /^\/admin\/collections\/.+$/,
  /^\/admin\/resources\/[^/]+$/,
  /^\/admin\/resources\/lib\/[^/]+(\/[^/]+)*$/,
  /^\/admin\/sessions\/.+$/,
  /^\/admin\/calls\/.+$/,
  // One run of one automation (#1407).
  /^\/admin\/automations\/[^/]+\/runs\/[^/]+$/,
  // One endpoint under the Endpoints tab (#2208); the tab itself is the
  // one-segment shape above.
  /^\/admin\/automations\/endpoints\/[^/]+$/,
  // One platform feedback post (#2820).
  /^\/admin\/platform-feedback\/[^/]+$/,
  // The tabs of the Dashboard, and one connection of its API Gateway tab.
  /^\/admin\/audit\/(api|health|indexing|events|delivery)$/,
  /^\/admin\/audit\/api\/[^/]+$/,
  // A tool, and the tabs of its page.
  /^\/admin\/tools\/[^/]+(\/(try|activity|enrichment|visibility))?$/,
  // One user, and what they can use (#3485).
  /^\/admin\/users\/[^/]+(\/use)?$/,
  // One persona, and the tabs of its page (#3480 to #3483).
  /^\/admin\/personas\/[^/]+(\/(people|instructions|tools|api|portal))?$/,
  // One secret; /admin/secrets/new is the same shape (#2051).
  /^\/admin\/secrets\/[^/]+$/,
  // One connection, one of its parts, its editor, and adding one (#3462, #3470).
  /^\/admin\/connections\/new$/,
  CONNECTION_ROUTE,
  CATALOG_ROUTE,
  // One webhook source, and its editor; /admin/webhooks/new is the first
  // shape, which the section tells apart from a source (#1870).
  /^\/admin\/webhooks\/[^/]+$/,
  /^\/admin\/webhooks\/[^/]+\/edit$/,
  // One section of Settings (#2093). Settings itself says that there is none of
  // a name, beside the list of those there are (#3502).
  /^\/admin\/settings\/[^/]+$/,
];

// ALIASES are paths that named a real surface and no longer do. Each redirects
// to where that surface lives now, so a bookmark, a link written before a route
// settled, and a guessed plural all land on the page the reader meant.
//
// The knowledge entries are the IA unification (#661): three surfaces became
// one hub with three tabs. "/shared" was the Shared With Me page, folded into
// the Assets scope filter; Assets has its own path since Home took the portal
// root (#2504).
// A Map rather than an object: this is looked up with a path off the address
// bar, and an object would answer "/constructor" or "/__proto__" out of its
// prototype if either ever became a route shape.
const ALIASES: ReadonlyMap<string, string> = new Map([
  ["/shared", "/assets"],
  ["/knowledge-pages", "/knowledge/pages"],
  ["/my-knowledge", "/knowledge/insights"],
  ["/admin/knowledge", "/knowledge/insights"],
  // Project fields became attribute groups (#3156).
  ["/admin/settings/projects", "/admin/settings/attributes"],
]);

// MOVED_PREFIXES are sections that moved to a new prefix with every path under
// them intact. The scripts section became Automations (#1912), and a run link
// mailed with a failed run and a bookmark were both built
// under the old prefix, so each has to land on the same script or run it named.
const MOVED_PREFIXES: readonly (readonly [string, string])[] = [
  ["/scripts", "/automations"],
  ["/admin/scripts", "/admin/automations"],
];

/** movedPrefixTarget rewrites a path under a moved section to its new prefix,
 * or returns null when the path is under none. */
function movedPrefixTarget(route: string): string | null {
  for (const [from, to] of MOVED_PREFIXES) {
    if (isInSection(route, from)) return to + route.slice(from.length);
  }
  return null;
}

/** isAdminRoute reports whether a path belongs to the administrator's section,
 * which the shell answers for before it answers whether the path exists. */
export function isAdminRoute(route: string): boolean {
  return route === ADMIN_PREFIX || route.startsWith(`${ADMIN_PREFIX}/`);
}

/**
 * isInSection reports whether a path belongs to the section mounted at prefix
 * — the prefix itself or anything under it.
 *
 * The shell uses this to decide whether to mount a section at all. Six of the
 * pages are section components that own their own matching and render null for
 * a path outside them (ActivityRoutes, PortalScriptRoutes,
 * AdminCollectionRoutes, SessionRoutes, CallRoutes, AdminScriptRoutes), so the
 * shell used to mount them all on every route and let the rest decline. That was
 * free when every page was in one bundle. It is not free now that each page is
 * its own chunk: mounting a section is what fetches it, so an unguarded section
 * would download six sections' code to render one (#1351).
 *
 * Each of the six owns exactly one prefix, which is what makes a prefix test
 * the right shape here rather than a second copy of their matching.
 */
export function isInSection(route: string, prefix: string): boolean {
  return route === prefix || route.startsWith(`${prefix}/`);
}

/** The addresses under the portal's own that the server answers itself: a shared page, signing in and out, and the end of an email. */
const SERVED = /^\/(?:view\/|auth\/|notifications\/unsubscribe$)/;

/**
 * isServedRoute reports an address the shell has no page for and the server
 * does. It is loaded in full: opened in the shell, a share's link said that the
 * page was not found.
 */
export function isServedRoute(route: string): boolean {
  return SERVED.test(route);
}

/** isKnownRoute reports whether the shell renders a page for this path. */
export function isKnownRoute(route: string): boolean {
  if (KNOWN_ROUTES.includes(route)) return true;
  return KNOWN_PATTERNS.some((pattern) => pattern.test(route));
}

/**
 * canonicalRoute is where a path should be sent instead of being rendered, or
 * null when the path is already the one to render.
 *
 * Three rules, in order. A retired or guessed name redirects to the surface it
 * meant. A path under a section that moved keeps everything after the section's
 * prefix and takes the new one. Otherwise a trailing slash is dropped when what
 * is left is a real route, because "/automations/" is a typing artifact rather
 * than a request for a script whose id is the empty string.
 *
 * A path that is neither is left alone: an unknown path is a not-found page,
 * not a redirect to somewhere the reader did not ask for.
 */
export function canonicalRoute(route: string): string | null {
  const alias = ALIASES.get(route);
  if (alias) return alias;
  const moved = movedPrefixTarget(route);
  if (moved) return canonicalRoute(moved) ?? moved;
  if (route.length > 1 && route.endsWith("/")) {
    const trimmed = route.replace(/\/+$/, "") || "/";
    const target = ALIASES.get(trimmed) ?? (isKnownRoute(trimmed) ? trimmed : null);
    if (target) return target;
  }
  return null;
}

/**
 * connectionRedirect is the page of the connection that an old address of the
 * list names (`?kind=mcp&name=chat`, with `rules=open` for its enrichment
 * rules), and the list with its filters under the names they have now.
 */
function connectionRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  if (url.pathname !== "/admin/connections") return null;
  const q = url.searchParams;
  const [kind, name] = [q.get("kind"), q.get("name")];
  if (kind && name) {
    const rules = q.get("rules") === "open" ? "/enrichment" : "";
    for (const key of ["kind", "name", "rules", "type", "project", "q"]) q.delete(key);
    const rest = q.toString();
    return `${url.pathname}/${encodeURIComponent(kind)}/${encodeURIComponent(name)}${rules}${rest ? `?${rest}` : ""}${url.hash}`;
  }
  if (!["type", "project"].some((key) => q.has(key))) return null;
  for (const [was, is] of [["type", "f.kind"], ["project", "f.project"]] as const) {
    for (const value of q.getAll(was)) q.append(is, value);
    q.delete(was);
  }
  return `${url.pathname}?${q}${url.hash}`;
}

// The parts of Knowledge were tabs named in the hash. The email about insights
// that wait names one of them, so each opens the page it has now.
const KNOWLEDGE_HASHES: ReadonlyMap<string, string> = new Map([
  ["#search", "/knowledge"],
  ["#knowledge", "/knowledge"],
  ["#insights", "/knowledge/insights"],
  ["#review", "/knowledge/insights?of=review"],
  ["#memory", "/knowledge/memory"],
  ["#changesets", "/knowledge/changes"],
]);

const CATALOG_PATH = "/knowledge/catalog";

/** The lists of the data catalog were tabs in the hash too. One table or definition is still named by `ref`. */
function dataCatalogRedirect({ search, searchParams, hash }: URL): string | null {
  const part = /^#(tables|glossary|tags|domains|data-products)$/.exec(hash)?.[1];
  if (!part) return null;
  if (searchParams.has("ref") || part === "tables") return CATALOG_PATH + search;
  return `${CATALOG_PATH}/${part}`;
}

/** The administrators' catalog had its tabs in the hash as well, and in `?tab=`. */
function scansRedirect(path: string): string | null {
  const { pathname, hash, searchParams } = new URL(path, "http://portal");
  if (pathname !== "/admin/catalog") return null;
  const tab = hash.slice(1) || searchParams.get("tab");
  if (tab === "scans") return pathname;
  const part = tab === "documents" ? "descriptions" : tab;
  return part === "settings" || part === "descriptions" || part === "import" ? `${pathname}/${part}` : null;
}

/** knowledgeRedirect is the page that a tab of Knowledge in an old address has now. */
function knowledgeRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  if (url.pathname === CATALOG_PATH) return dataCatalogRedirect(url);
  return url.pathname === "/knowledge" ? (KNOWLEDGE_HASHES.get(url.hash) ?? null) : null;
}

// The tabs of the Dashboard were named in the hash. Events could be narrowed to
// one tool and the Delivery history to one channel.
const DASHBOARD_HASHES: ReadonlyMap<string, string> = new Map([
  ["#overview", "/admin"],
  ["#apigateway", "/admin/audit/api"],
  ["#health", "/admin/audit/health"],
  ["#indexing", "/admin/audit/indexing"],
  ["#events", "/admin/audit/events"],
  ["#delivery", "/admin/audit/delivery"],
  ["#notifications", "/admin/audit/delivery"],
]);

/** dashboardRedirect is the address that a tab of the Dashboard in an old one has now. */
function dashboardRedirect(path: string): string | null {
  const { pathname, hash, searchParams: q } = new URL(path, "http://portal");
  if (pathname !== "/admin" && pathname !== "/admin/audit") return null;
  const to = DASHBOARD_HASHES.get(hash);
  if (!to) return null;
  for (const [was, is] of [["tool", "f.tool"], ["channel", "f.ch"]] as const) {
    const value = q.get(was);
    if (value) q.append(is, value);
    q.delete(was);
  }
  const query = q.toString();
  return query ? `${to}?${query}` : to;
}

/** toolRedirect is the page of the tool that an old address of the list names (`?selected=trino_query&tab=tryit`). */
function toolRedirect(path: string): string | null {
  const { pathname, searchParams: q } = new URL(path, "http://portal");
  const name = q.get("selected");
  if (pathname !== "/admin/tools" || !name) return null;
  const tab = q.get("tab") ?? "";
  const part = tab === "tryit" ? "/try" : ["activity", "enrichment", "visibility"].includes(tab) ? `/${tab}` : "";
  return `${pathname}/${encodeURIComponent(name)}${part}`;
}

/** The page of a library led to the automations that load an older version of it with `?behind_on=` (#3252). */
function automationListRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  const library = url.searchParams.get("behind_on");
  if (!library || !/^(\/admin)?\/(automations|scripts)$/.test(url.pathname)) return null;
  url.searchParams.delete("behind_on");
  url.searchParams.append("f.behind_on", library);
  return `${url.pathname.replace("scripts", "automations")}?${url.searchParams}${url.hash}`;
}

/** The list of sites used to name its project `?project=`. */
function siteListRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  const project = url.searchParams.get("project");
  if (url.pathname !== "/sites" || !project) return null;
  url.searchParams.delete("project");
  url.searchParams.delete("sub");
  url.searchParams.append("f.project", project);
  return `${url.pathname}?${url.searchParams}${url.hash}`;
}

const OLD_ENDS: Record<string, (v: string) => string> = { after: (v) => `${v}..`, before: (v) => `..${v}`, between: (v) => v };

/** "client.region:is:North|South" is two values of one filter. */
function attributeFilter(attr: string, prefix = "f.attr."): [string, string][] {
  const parts = attr.split(":");
  const key = prefix + parts[0]!;
  const value = parts.slice(2).join(":");
  const end = value && OLD_ENDS[parts[1]!];
  if (end) return [[key, end(value)]];
  if (parts[1] === "is" && value) return value.split("|").map((v) => [key, v]);
  return [parts[1] === "not_set" ? [key, ""] : ["old", parts[0]!]];
}

/**
 * The list of applications used to say `?show=attention`, `?project=` and `?attr=<group>.<attribute>:is:<value>|<value>`.
 * What the list cannot narrow by any more, such as `:set`, goes along as `?old=`, so that the page says so.
 */
function applicationListRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  const q = url.searchParams;
  if (url.pathname !== "/applications" || !["show", "project", "attr"].some((key) => q.has(key))) return null;
  if (q.get("show") === "attention") q.append("f.attention", "yes");
  for (const project of q.getAll("project")) q.append("f.project", project);
  for (const [key, value] of q.getAll("attr").flatMap((attr) => attributeFilter(attr))) q.append(key, value);
  for (const key of ["show", "project", "attr"]) q.delete(key);
  return `${url.pathname}${q.size ? `?${q}` : ""}${url.hash}`;
}

/**
 * The list of projects used to say `?attr=<group>.<attribute>:is:<value>|<value>` too, and the editor of a page of a
 * project had an address of its own.
 */
function projectRedirect(path: string): string | null {
  const url = new URL(path, "http://portal");
  const [, page] = /^(\/projects\/[^/]+\/knowledge\/[^/]+)\/edit$/.exec(url.pathname) ?? [];
  if (page) return `${page}?edit=1`;
  const q = url.searchParams;
  if (url.pathname !== "/projects" || !q.has("attr")) return null;
  for (const [key, value] of q.getAll("attr").flatMap((attr) => attributeFilter(attr, "f.a:"))) q.append(key, value);
  q.delete("attr");
  return `${url.pathname}${q.size ? `?${q}` : ""}${url.hash}`;
}

/** Older emails name a request `/approvals?request=<id>`. */
function approvalRedirect(path: string): string | null {
  const { pathname, searchParams } = new URL(path, "http://portal");
  const id = searchParams.get("request");
  return pathname === "/approvals" && id ? `/approvals/${encodeURIComponent(id)}` : null;
}

/** Old addresses that a page of its own took over, each with where it is now. */
const REDIRECTS = [approvalRedirect, applicationListRedirect, automationListRedirect, connectionRedirect, knowledgeRedirect, myWorkRedirect, scansRedirect, siteListRedirect, dashboardRedirect, toolRedirect, peopleRedirect, catalogRedirect, referenceRedirect, promptRedirect, projectRedirect];

/**
 * redirectFor is where a full path (route plus any query string and hash)
 * should be sent, or null when it is rendered where it is.
 *
 * The query string and hash the reader arrived with go along: a run link mailed under /scripts before the section
 * became Automations (#1912) keeps whatever it carried after the path.
 */
export function redirectFor(path: string): string | null {
  for (const redirect of REDIRECTS) {
    const moved = redirect(path);
    if (moved) return moved;
  }
  const cut = path.search(/[?#]/);
  const route = cut >= 0 ? path.slice(0, cut) : path;
  const target = canonicalRoute(route);
  if (!target || cut < 0) return target;
  return target + path.slice(cut);
}

/**
 * Routes that hide the docked panel: the detail, viewer and editor views,
 * where the content wants the width of the page.
 *
 * The resource shapes are matched by their own predicate rather than listed
 * here: browsing the library is a route under /resources too, and it is a list
 * page that keeps its panel (#1530).
 */
const COLLAPSING_ROUTES: readonly RegExp[] = [
  /^\/assets\/.+$/,
  /^\/admin\/assets\/.+$/,
  /^\/collections\/.+\/assets\/.+$/,
  /^\/shared\/assets\/.+$/,
  /^\/(?:admin\/)?prompts\/.+$/,
];

/**
 * True when this route wants the panel out of its way.
 *
 * The path arrives with its query string and hash (readPath keeps both), and
 * every pattern here is anchored, so they are stripped first or a deep link
 * carrying either would match nothing.
 */
export function isCollapsingRoute(path: string): boolean {
  const cut = path.search(/[?#]/);
  const route = cut >= 0 ? path.slice(0, cut) : path;
  return COLLAPSING_ROUTES.some((re) => re.test(route)) || isResourceViewerRoute(route);
}

/**
 * True for one managed resource's own page, and false for the library it was
 * opened from.
 *
 * A resource id is exactly one segment and never "lib", which is what the
 * library's browse routes start with (#1530), so the two shapes are disjoint
 * and neither can shadow the other.
 */
export function isResourceViewerRoute(route: string): boolean {
  const match = route.match(/^(?:\/admin)?\/resources\/([^/]+)$/);
  return match !== null && match[1] !== "lib";
}

/**
 * True for a resource library, at its root or at one of its folders, in either
 * section.
 *
 * A folder is a route under /resources that is not one file, which is what
 * separates it from the viewer: the two shapes are disjoint by construction
 * (#1530), and a caller that matched only on the prefix would head a folder
 * "Resource" and hide the panel over it.
 */
export function isResourceLibraryRoute(route: string): boolean {
  return (
    route === "/resources" ||
    route === "/admin/resources" ||
    route.startsWith("/resources/lib/") ||
    route.startsWith("/admin/resources/lib/")
  );
}

