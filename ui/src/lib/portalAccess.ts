/**
 * A persona's portal permissions (#2225): one level per area, enforced by the
 * server on every route of the area and reported on /api/v1/portal/me so the
 * navigation shows only what the persona has. The server reports every area
 * resolved; resolvePortal fills what an older server leaves out with the
 * portal as it was before the setting existed, which was every area.
 */

export type AssetsLevel = "shared" | "own";
export type ResourcesLevel = "none" | "shared" | "own" | "persona";
export type ReadWriteLevel = "none" | "read" | "write";
export type APIsLevel = "none" | "browse";
export type ScratchTablesLevel = "none" | "list" | "register";
/** Every external person's personal folder (#2290). */
export type ExternalFilesLevel = "none" | "view" | "manage";

export interface PortalAccess {
  assets?: AssetsLevel;
  resources?: ResourcesLevel;
  knowledge?: ReadWriteLevel;
  catalog?: ReadWriteLevel;
  apis?: APIsLevel;
  /** The scratch-table routes and page (#2257). */
  scratch_tables?: ScratchTablesLevel;
  feedback?: boolean;
  prompts?: boolean;
  automations?: boolean;
  /** The Sites section (#2559). */
  sites?: boolean;
  search?: boolean;
  memory?: boolean;
  /** Exporting an asset or a file as PDF; the editor names it PDF export (#2257). */
  download?: boolean;
  /** The caller's persona is external (#2092): no people directory or keys. */
  external?: boolean;
  /** An external persona's people upload to their own folder (#2258, #2290). */
  uploads?: boolean;
  /** An asset's earlier versions, for people it is shared with (#2290). */
  history?: boolean;
  /** Every external person's personal folder (#2290). */
  external_files?: ExternalFilesLevel;
  /** Mark an asset Verified and remove the badge (#2503). */
  verify_assets?: boolean;
}

export type ResolvedPortal = Required<PortalAccess>;

/** Every area at its highest level: what an administrator has. */
export const FULL_PORTAL: ResolvedPortal = {
  assets: "own",
  resources: "persona",
  knowledge: "write",
  catalog: "write",
  apis: "browse",
  scratch_tables: "register",
  feedback: true,
  prompts: true,
  automations: true,
  sites: true,
  search: true,
  memory: true,
  download: true,
  external: false,
  uploads: false,
  history: true,
  external_files: "manage",
  verify_assets: true,
};

// What a setting added after the portal had every area reads when a server
// does not report it: what the server resolves it to unset (#2290).
const UNSET_LATER: Pick<ResolvedPortal, "history" | "external_files" | "verify_assets"> = {
  history: false,
  external_files: "none",
  verify_assets: false,
};

export function resolvePortal(p?: PortalAccess | null): ResolvedPortal {
  return { ...FULL_PORTAL, ...UNSET_LATER, ...stripUndefined(p ?? {}) };
}

function stripUndefined(p: PortalAccess): PortalAccess {
  return Object.fromEntries(Object.entries(p).filter(([, v]) => v !== undefined)) as PortalAccess;
}

/**
 * Whether a portal navigation section is part of the persona's portal. A path
 * no area governs is always shown, but Projects and Work, which belong to no
 * area, to a person of an external persona, whom the server refuses them
 * (#2892, #3709).
 */
export function portalSectionVisible(path: string, p: ResolvedPortal): boolean {
  if (NOT_FROM_OUTSIDE.includes(path)) return !p.external;
  const visible = SECTION_VISIBLE[path];
  return visible ? visible(p) : true;
}

const NOT_FROM_OUTSIDE = ["/projects", "/work"];

// SECTION_VISIBLE is each governed navigation section's rule.
const SECTION_VISIBLE: Record<string, (p: ResolvedPortal) => boolean> = {
  "/resources": (p) => p.resources !== "none",
  "/apis": (p) => p.apis !== "none",
  "/scratch-tables": (p) => p.scratch_tables !== "none",
  "/automations": (p) => p.automations,
  // Applications are made of automations, and share their switch (#2411).
  "/applications": (p) => p.automations,
  // A form's public use is approved here (#2494): forms are automations.
  "/approvals": (p) => p.automations,
  "/sites": (p) => p.sites,
  // The Inbox is every signed-in person's (#2907): each list in it keeps its
  // own area, so "/feedback" is governed by none.
  "/prompts": (p) => p.prompts,
  "/knowledge": (p) => p.knowledge !== "none" || p.catalog !== "none" || p.memory || p.search,
  // Nobody of an external persona is in a chat (#3602).
  "/chat": (p) => p.feedback && !p.external,
};

/**
 * The section a route belongs to, when an area governs it. One approval
 * request (/approvals/<id>) is opened by the people it names, whatever their
 * areas (#2907); the list is the Automations area's. The server's copy of
 * this table is internal/portal/portalperm/pages.go, held to this one by
 * TestPageSectionsAreThePortals.
 */
export function portalSectionOf(route: string): string | null {
  if (/^\/approvals\/[^/]+$/.test(route)) return null;
  for (const section of ["/resources", "/apis", "/scratch-tables", "/automations", "/applications", "/approvals", "/sites", "/prompts", "/knowledge", "/chat"]) {
    if (route === section || route.startsWith(section + "/")) return section;
  }
  return null;
}
