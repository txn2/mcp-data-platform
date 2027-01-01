import {
  Activity,
  BadgeCheck,
  BookMarked,
  BookOpen,
  Bot,
  Boxes,
  Cable,
  Contact,
  Database,
  Fingerprint,
  FolderKanban,
  FileText,
  Gauge,
  Globe,
  HardDrive,
  History,
  House,
  Inbox,
  KeyRound,
  KeySquare,
  LayoutGrid,
  Library,
  Link2,
  MessageSquareText,
  MessageSquareWarning,
  MessagesSquare,
  Network,
  PhoneCall,
  ScrollText,
  Settings,
  SquareCheck,
  Table2,
  Tags,
  TextQuote,
  UserRound,
  Users,
  Waypoints,
  Webhook,
  Wrench,
  Zap,
  type LucideIcon,
} from "lucide-react";

export interface NavItem {
  path: string;
  label: string;
  icon: LucideIcon;
}

export type SectionGroup = "Your work" | "Projects and content" | "Knowledge and data";

/** A section of the portal, with the one sentence that says what it is for. */
export interface PortalSection extends NavItem {
  purpose: string;
  group: SectionGroup;
}

/** The portal's sections, by subject, in the order the bar and "All sections" show them (#3290). */
export const portalNavItems: PortalSection[] = [
  { path: "/", label: "Home", icon: House, group: "Your work", purpose: "Your pending tasks, recent items, favorites and drafts." },
  { path: "/feedback", label: "Inbox", icon: Inbox, group: "Your work", purpose: "Requests that need your answer, conversations and notifications." },
  { path: "/chat", label: "Chat", icon: MessagesSquare, group: "Your work", purpose: "Messages with the people of your projects, or with anyone here." },
  { path: "/work", label: "Work", icon: SquareCheck, group: "Your work", purpose: "Your work items and those of everyone, in all your projects." },
  { path: "/approvals", label: "Approvals", icon: BadgeCheck, group: "Your work", purpose: "Requests for your approval and requests you sent." },
  { path: "/activity", label: "Activity", icon: History, group: "Your work", purpose: "Your sessions, queries and API calls, including those of your assistants." },
  { path: "/projects", label: "Projects", icon: FolderKanban, group: "Projects and content", purpose: "A shared space for a team, with its work items, files, assets, sites and pages." },
  { path: "/assets", label: "Assets", icon: LayoutGrid, group: "Projects and content", purpose: "Reports, charts and pages created by you, your assistants and automations." },
  { path: "/prompts", label: "Prompts", icon: MessageSquareText, group: "Projects and content", purpose: "Saved instructions for an assistant that you can reuse." },
  { path: "/automations", label: "Automations", icon: Zap, group: "Projects and content", purpose: "Tasks that run on a schedule, after an event or when you start them." },
  { path: "/applications", label: "Applications", icon: Boxes, group: "Projects and content", purpose: "Web applications built on this platform." },
  { path: "/sites", label: "Sites", icon: Globe, group: "Projects and content", purpose: "Websites published from this platform." },
  { path: "/knowledge", label: "Knowledge", icon: BookOpen, group: "Knowledge and data", purpose: "Pages, reviewed insights and the data catalog of your organization." },
  { path: "/resources", label: "Resources", icon: FileText, group: "Knowledge and data", purpose: "Files for people and assistants, such as templates, logos and lists." },
  { path: "/scratch-tables", label: "Scratch tables", icon: Table2, group: "Knowledge and data", purpose: "Tables created from uploaded files. You can query them with SQL." },
  { path: "/apis", label: "APIs", icon: Waypoints, group: "Knowledge and data", purpose: "The services your assistants can use, with their operations." },
];

export const SECTION_GROUPS: SectionGroup[] = ["Your work", "Projects and content", "Knowledge and data"];

/** The two pages about the person, reached from the account menu. */
export const accountNavItems: (NavItem & { purpose: string })[] = [
  { path: "/profile", label: "Profile", icon: UserRound, purpose: "Your account details and what you have access to." },
  { path: "/settings", label: "Settings", icon: Settings, purpose: "Notifications, email addresses and API keys." },
];

export const ADMIN_PURPOSE = "Manage the platform. Only administrators can open these pages. Changes apply to everyone.";

/** The administration pages, by subject. */
export const adminNavGroups: { label: string; items: NavItem[] }[] = [
  {
    label: "Monitoring",
    items: [
      { path: "/admin", label: "Dashboard", icon: Gauge },
      { path: "/admin/calls", label: "Calls", icon: PhoneCall },
      { path: "/admin/sessions", label: "Sessions", icon: Activity },
      { path: "/admin/changelog", label: "Change log", icon: ScrollText },
      { path: "/admin/storage", label: "Storage", icon: HardDrive },
      { path: "/admin/platform-feedback", label: "Platform feedback", icon: MessageSquareWarning },
    ],
  },
  {
    label: "People and access",
    items: [
      { path: "/admin/users", label: "Users", icon: Contact },
      { path: "/admin/personas", label: "Personas", icon: Users },
      { path: "/admin/keys", label: "Keys", icon: KeyRound },
      { path: "/admin/oauth-clients", label: "OAuth clients", icon: Fingerprint },
    ],
  },
  {
    label: "Connections",
    items: [
      { path: "/admin/connections", label: "Connections", icon: Cable },
      { path: "/admin/api-catalogs", label: "API catalogs", icon: Library },
      { path: "/admin/secrets", label: "Secrets", icon: KeySquare },
      { path: "/admin/webhooks", label: "Webhooks", icon: Webhook },
      { path: "/admin/domains", label: "Domains", icon: Link2 },
    ],
  },
  {
    label: "Assistants",
    items: [
      { path: "/admin/tools", label: "Tools", icon: Wrench },
      { path: "/admin/agent-instructions", label: "Agent instructions", icon: Bot },
      { path: "/admin/description", label: "Description", icon: TextQuote },
    ],
  },
  {
    label: "All content",
    items: [
      { path: "/admin/assets", label: "Assets", icon: LayoutGrid },
      { path: "/admin/prompts", label: "Prompts", icon: MessageSquareText },
      { path: "/admin/automations", label: "Automations", icon: Zap },
      { path: "/admin/resources", label: "Resources", icon: FileText },
      { path: "/admin/apis", label: "APIs", icon: Network },
      { path: "/admin/tags", label: "Tags", icon: Tags },
      { path: "/admin/catalog", label: "Catalog", icon: Database },
    ],
  },
  {
    label: "Settings",
    items: [
      { path: "/admin/settings", label: "Settings", icon: Settings },
      // The platform's own REST surface (#1742).
      { path: "/admin/api-reference", label: "API reference", icon: BookMarked },
    ],
  },
];

export const adminNavItems: NavItem[] = adminNavGroups.flatMap((g) => g.items);

/**
 * Sections with no routes beneath them: a deeper path is a different section,
 * so these match the route exactly rather than by prefix.
 *
 * Activity is not among them: it gained My Sessions and the session detail
 * beneath it (#1319), and those are the same section rather than a new one.
 */
const EXACT_MATCH_ONLY = new Set(["/prompts"]);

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

const under = (route: string, section: string) => route === section || route.startsWith(section + "/");

/** Sections that hold other addresses than their own. */
const SECTIONS: Record<string, (route: string) => boolean> = {
  "/": (route) => route === "/",
  "/assets": isAssetsSection,
  // Everything with one value of an attribute is reached from a project (#3328).
  "/projects": (route) => under(route, "/projects") || route.startsWith("/attributes/"),
  "/admin/assets": isAdminAssetsSection,
  "/admin": (route) => route === "/admin" || under(route, "/admin/audit"),
};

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

  const holds = SECTIONS[itemPath];
  if (holds) return holds(route);
  if (EXACT_MATCH_ONLY.has(itemPath)) return route === itemPath;
  // Knowledge keeps its nav item active across the URL-addressable page routes
  // (/knowledge/pages and /knowledge/pages/:id), so the wiki view stays anchored
  // to the Knowledge section (#709).
  return under(route, itemPath);
}

/** The section, account page or administration page a route belongs to. */
export function navItemOf(route: string): NavItem | undefined {
  return [...portalNavItems, ...accountNavItems, ...adminNavItems].find((item) => isNavActive(item.path, route));
}
