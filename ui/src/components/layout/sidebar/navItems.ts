import {
  FolderKanban,
  ListChecks,
  Fingerprint,
  KeySquare,
  Home,
  Wrench,
  Users,
  Webhook,
  LayoutGrid,
  Activity,
  FileText,
  Bot,
  Clock,
  Cable,
  KeyRound,
  MessageSquare,
  MessageSquareWarning,
  MessageCircle,
  FileUp,
  FileCode2,
  BookOpen,
  Contact,
  PhoneCall,
  Settings,
  HardDrive,
  Tags,
  History,
  Table2,
  Network,
  BookMarked,
  Library,
  Boxes,
  type LucideIcon,
  BadgeCheck,
  Globe,
  House,
} from "lucide-react";

export interface NavItem {
  path: string;
  label: string;
  icon: LucideIcon;
}

// The portal rail opens with Home, the landing page (#2504), and the two
// sections people come for, Assets and Resources, set apart as their own
// group; every other section follows, alphabetized by label
// (case-insensitive), so a new one has one place to go.
export const portalPinnedNavItems: NavItem[] = [
  { path: "/", label: "Home", icon: House },
  { path: "/assets", label: "Assets", icon: LayoutGrid },
  { path: "/resources", label: "Resources", icon: FileUp },
];

export const portalMoreNavItems: NavItem[] = [
  { path: "/activity", label: "Activity", icon: Activity },
  { path: "/apis", label: "APIs", icon: Network },
  { path: "/applications", label: "Applications", icon: Boxes },
  { path: "/approvals", label: "Approvals", icon: BadgeCheck },
  { path: "/automations", label: "Automations", icon: FileCode2 },
  { path: "/feedback", label: "Inbox", icon: MessageCircle },
  { path: "/knowledge", label: "Knowledge", icon: BookOpen },
  { path: "/my-work", label: "My work", icon: ListChecks },
  { path: "/projects", label: "Projects", icon: FolderKanban },
  { path: "/prompts", label: "Prompts", icon: MessageSquare },
  { path: "/scratch-tables", label: "Scratch Tables", icon: Table2 },
  { path: "/settings", label: "Settings", icon: Settings },
  { path: "/sites", label: "Sites", icon: Globe },
];

/** Every portal section, in rail order. */
export const portalNavItems: NavItem[] = [...portalPinnedNavItems, ...portalMoreNavItems];

// Alphabetized by label (case-insensitive). Dashboard is pinned at
// the top because it's the admin landing view; everything else sorts.
export const adminNavItems: NavItem[] = [
  { path: "/admin", label: "Dashboard", icon: Home },
  { path: "/admin/agent-instructions", label: "Agent Instructions", icon: Bot },
  { path: "/admin/api-catalogs", label: "API Catalogs", icon: BookOpen },
  // The platform's own REST surface (#1742), rendered from the document the
  // server serves at /api/v1/admin/docs/doc.json.
  { path: "/admin/api-reference", label: "API Reference", icon: BookMarked },
  { path: "/admin/apis", label: "APIs", icon: Network },
  { path: "/admin/assets", label: "Assets", icon: LayoutGrid },
  { path: "/admin/automations", label: "Automations", icon: FileCode2 },
  { path: "/admin/calls", label: "Calls", icon: PhoneCall },
  { path: "/admin/catalog", label: "Catalog", icon: Library },
  { path: "/admin/changelog", label: "Change Log", icon: Clock },
  { path: "/admin/connections", label: "Connections", icon: Cable },
  { path: "/admin/description", label: "Description", icon: FileText },
  { path: "/admin/domains", label: "Domains", icon: Globe },
  { path: "/admin/keys", label: "Keys", icon: KeyRound },
  { path: "/admin/oauth-clients", label: "OAuth clients", icon: Fingerprint },
  { path: "/admin/personas", label: "Personas", icon: Users },
  { path: "/admin/platform-feedback", label: "Platform feedback", icon: MessageSquareWarning },
  { path: "/admin/prompts", label: "Prompts", icon: MessageSquare },
  { path: "/admin/resources", label: "Resources", icon: FileUp },
  { path: "/admin/secrets", label: "Secrets", icon: KeySquare },
  { path: "/admin/sessions", label: "Sessions", icon: History },
  { path: "/admin/settings", label: "Settings", icon: Settings },
  { path: "/admin/storage", label: "Storage", icon: HardDrive },
  { path: "/admin/tags", label: "Tags", icon: Tags },
  { path: "/admin/tools", label: "Tools", icon: Wrench },
  { path: "/admin/users", label: "Users", icon: Contact },
  { path: "/admin/webhooks", label: "Webhooks", icon: Webhook },
];

/**
 * Sections with no routes beneath them: a deeper path is a different section,
 * so these match the route exactly rather than by prefix.
 *
 * Activity is not among them: it gained My Sessions and the session detail
 * beneath it (#1319), and those are the same section rather than a new one.
 */
const EXACT_MATCH_ONLY = new Set(["/admin", "/prompts"]);

/**
 * The Assets item covers more than its own path: Collections lives under
 * Assets, as do the asset and collection viewers, so all of them keep the
 * Assets item lit.
 */
function isAssetsSection(route: string): boolean {
  return (
    route === "/assets" ||
    route === "/unused" ||
    route === "/duplicates" ||
    route === "/trash" ||
    route === "/views" ||
    route.startsWith("/views/") ||
    route === "/collections" ||
    route.startsWith("/collections/") ||
    route.startsWith("/assets/") ||
    route.startsWith("/shared/assets/")
  );
}

/**
 * The admin Assets item covers the same ground on the admin side: the
 * cross-owner collection list and the collection it opens are the Collections
 * face of that one section, not a section of their own (#1292).
 */
function isAdminAssetsSection(route: string): boolean {
  return (
    route === "/admin/assets" ||
    route.startsWith("/admin/assets/") ||
    route === "/admin/collections" ||
    route.startsWith("/admin/collections/")
  );
}

/**
 * isNavActive says whether `itemPath` is the section the reader is in.
 *
 * `currentPath` carries the query string and hash; the bare pathname is what
 * a nav item matches. A search-param deep link (e.g.
 * /admin/tools?selected=x&tab=tryit) would otherwise match no item at all and
 * the Tools item would lose its highlight until the next refresh.
 */
export function isNavActive(itemPath: string, currentPath: string): boolean {
  // Hash-based sub-routes (e.g. /admin/settings#description) — compare against
  // the full path including hash.
  if (itemPath.includes("#")) return currentPath === itemPath;

  const route = currentPath.split(/[?#]/)[0] ?? "/";

  if (itemPath === "/") return route === "/";
  if (itemPath === "/assets") return isAssetsSection(route);
  if (itemPath === "/admin/assets") return isAdminAssetsSection(route);
  if (EXACT_MATCH_ONLY.has(itemPath)) return route === itemPath;
  // Knowledge keeps its nav item active across the URL-addressable page routes
  // (/knowledge/pages and /knowledge/pages/:id), so the wiki view stays anchored
  // to the Knowledge section (#709).
  return route === itemPath || route.startsWith(itemPath + "/");
}
