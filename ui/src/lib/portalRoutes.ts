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

import { SETTINGS_SECTIONS } from "@/pages/settings/settingsSections";

/** ADMIN_PREFIX is the segment that makes a route the administrator's. */
const ADMIN_PREFIX = "/admin";

/** SITE_TABS are a site's tabs (#2559, #2590), in the order its page shows them. */
export const SITE_TABS = ["environments", "files", "media", "releases", "branches", "release", "traffic", "access", "domains", "history"] as const;

/** PROJECT_TABS are a project's tabs past Overview, each its own address under the project (#3558). */
export const PROJECT_TABS = ["work", "timeline", "knowledge", "resources", "team", "details"] as const;

/**
 * PROJECT_PAGES are the addresses under a tab that name something in it: one
 * epic or work item by its reference, one knowledge page and its editor, and
 * each folder of Resources (#2996). A tab with none is only its own address.
 */
const PROJECT_PAGES: Partial<Record<(typeof PROJECT_TABS)[number], string>> = {
  work: "/[^/]+",
  knowledge: "/[^/]+(?:/edit)?",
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
  "/knowledge/catalog",
  "/prompts",
  "/scratch-tables",
  "/automations",
  "/applications",
  "/projects",
  "/my-work",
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
  /^\/prompts\/.+$/,
  // One managed resource is exactly one segment; browsing the library is at
  // least two, starting with "lib" (#1530). Keeping the two shapes disjoint is
  // what lets a folder path live in the route beside a resource id.
  /^\/resources\/[^/]+$/,
  /^\/resources\/lib\/[^/]+(\/[^/]+)*$/,
  // One registered table (#1472): the address the Scratch Tables listing opens
  // on row click, so a registration can be linked to rather than only found.
  /^\/scratch-tables\/[^/]+$/,
  /^\/automations\/[^/]+$/,
  // One application (#2411).
  /^\/applications\/[^/]+$/,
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
  // A tag, operation or section of the API reference: ReDoc 3 gives each an
  // address under the page (#2769).
  /^\/admin\/api-reference\/.+$/,
  /^\/admin\/assets\/.+$/,
  /^\/admin\/collections\/.+$/,
  /^\/admin\/resources\/[^/]+$/,
  /^\/admin\/resources\/lib\/[^/]+(\/[^/]+)*$/,
  /^\/admin\/sessions\/.+$/,
  /^\/admin\/calls\/.+$/,
  // The administrator's script section matches the same two shapes the
  // owner's does (#1407): one script, and one run of one script. Both are
  // matched exactly rather than as "anything under /admin/automations", so a path
  // under a script that names no page gets the not-found page instead of a
  // blank one.
  /^\/admin\/automations\/[^/]+$/,
  /^\/admin\/automations\/[^/]+\/runs\/[^/]+$/,
  // One endpoint under the Endpoints tab (#2208); the tab itself is the
  // one-segment shape above.
  /^\/admin\/automations\/endpoints\/[^/]+$/,
  // One platform feedback post (#2820).
  /^\/admin\/platform-feedback\/[^/]+$/,
  // One person under Users (#2269).
  /^\/admin\/users\/[^/]+$/,
  // One secret's editor; /admin/secrets/new is the same shape (#2051).
  /^\/admin\/secrets\/[^/]+$/,
  // One webhook source, and its editor; /admin/webhooks/new is the first
  // shape, which the section tells apart from a source (#1870).
  /^\/admin\/webhooks\/[^/]+$/,
  /^\/admin\/webhooks\/[^/]+\/edit$/,
  // One settings section (#2093), matched by name so a path naming no section
  // gets the not-found page.
  new RegExp(`^/admin/settings/(${SETTINGS_SECTIONS.map((s) => s.id).join("|")})$`),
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
  ["/knowledge-pages", "/knowledge#knowledge"],
  ["/my-knowledge", "/knowledge#insights"],
  ["/admin/knowledge", "/knowledge#insights"],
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
 * redirectFor is where a full path (route plus any query string and hash)
 * should be sent, or null when it is rendered where it is.
 *
 * The query string and hash the reader arrived with go along, unless the
 * target names its own tab: a run link mailed under /scripts before the section
 * became Automations (#1912) keeps whatever it carried after the path.
 */
export function redirectFor(path: string): string | null {
  const cut = path.search(/[?#]/);
  const route = cut >= 0 ? path.slice(0, cut) : path;
  const target = canonicalRoute(route);
  if (!target || cut < 0 || target.includes("#")) return target;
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
  /^\/prompts\/.+$/,
  /^\/admin\/personas$/,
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

/** isProjectsRoute reports whether the Projects section answers a path: a
 * project, the list, or My work, the reader's work across projects (#3261). */
export function isProjectsRoute(route: string): boolean {
  return isInSection(route, "/projects") || route === "/my-work";
}
