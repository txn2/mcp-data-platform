import { isResourceLibraryRoute } from "@/lib/portalRoutes";
import { navItemOf } from "./nav/navItems";

// pageTitles names each portal route the shell renders a page for exactly, as
// the header shows it. Kept apart from AppShell so the shell stays under its
// size budget as sections are added; the screenshot route manifest's sync test
// reads this file (ui/e2e/screenshots/route-sync.test.ts).
export const pageTitles: Record<string, string> = {
  "/activity": "Activity",
  "/activity/sessions": "Activity",
  "/activity/calls": "Activity",
  "/": "Home",
  "/assets": "Assets",
  "/unused": "Unused",
  "/duplicates": "Possible duplicates",
  "/trash": "Trash",
  "/views": "Views",
  "/apis": "APIs",
  "/applications": "Applications",
  "/projects": "Projects",
  "/work": "Work",
  "/chat": "Chat",
  "/sites": "Sites",
  "/approvals": "Approvals",
  "/collections": "Collections",
  "/resources": "Resources",
  "/scratch-tables": "Scratch tables",
  "/scratch-tables/reconcile": "Scratch tables",
  "/feedback": "Inbox",
  "/knowledge": "Knowledge",
  "/prompts": "Prompts",
  "/automations": "Automations",
  "/automations/schedules": "Automations",
  "/automations/runs": "Automations",
  "/settings": "Settings",
  "/search": "Search",
  "/profile": "Profile",
  "/admin": "Dashboard",
  "/admin/assets": "Assets",
  "/admin/collections": "Collections",
  "/admin/tools": "Tools",
  "/admin/audit": "Dashboard",
  "/admin/description": "Description",
  "/admin/domains": "Domains",
  "/admin/agent-instructions": "Agent instructions",
  "/admin/api-catalogs": "API catalogs",
  "/admin/api-reference": "API reference",
  "/admin/apis": "APIs",
  "/admin/connections": "Connections",
  "/admin/personas": "Personas",
  "/admin/prompts": "Prompts",
  "/admin/resources": "Resources",
  "/admin/automations": "Automations",
  "/admin/automations/schedules": "Automations",
  "/admin/automations/runs": "Automations",
  "/admin/automations/endpoints": "Automations",
  "/admin/automations/handlers": "Automations",
  "/admin/sessions": "Sessions",
  "/admin/calls": "Calls",
  "/admin/keys": "Keys",
  "/admin/users": "Users",
  "/admin/platform-feedback": "Platform feedback",
  "/admin/oauth-clients": "OAuth clients",
  "/admin/secrets": "Secrets",
  "/admin/webhooks": "Webhooks",
  "/admin/catalog": "Catalog",
  "/admin/changelog": "Change log",
  "/admin/settings": "Settings",
  "/admin/storage": "Storage",
  "/admin/tags": "Tags",
};

// detailTitles names what a section's detail route is showing, keyed by the
// prefix such a route starts with. A table rather than a run of conditions:
// every entry is one prefix and one word, and the list grows with each section
// that gains a detail view.
const detailTitles: readonly { prefix: string; title: string }[] = [
  // An automation's page, named as the section is (#1912, #1933).
  { prefix: "/automations/templates/", title: "Template" },
  { prefix: "/automations/", title: "Automation" },
  // One application (#2411).
  { prefix: "/applications/", title: "Application" },
  // One project (#2892).
  { prefix: "/projects/", title: "Project" },
  // One chat (#3602).
  { prefix: "/chat/", title: "Chat" },
  // Everything with one value of an attribute (#3156), which the title leaves out.
  { prefix: "/attributes/", title: "Attribute" },
  // One approval request, from the Inbox or its email (#2907).
  { prefix: "/approvals/", title: "Approval request" },
  { prefix: "/sites/", title: "Site" },
  { prefix: "/views/", title: "View" },
  { prefix: "/admin/automations/endpoints/", title: "Endpoint" },
  { prefix: "/admin/automations/", title: "Automation" },
  { prefix: "/admin/collections/", title: "Collection" },
  { prefix: "/admin/sessions/", title: "Session" },
  { prefix: "/activity/sessions/", title: "Session" },
  { prefix: "/admin/calls/", title: "Call" },
  { prefix: "/activity/calls/", title: "Call" },
  { prefix: "/resources/", title: "Resource" },
  { prefix: "/admin/resources/", title: "Resource" },
  { prefix: "/scratch-tables/", title: "Scratch table" },
  { prefix: "/admin/platform-feedback/", title: "Platform feedback" },
  { prefix: "/admin/users/", title: "User" },
  { prefix: "/admin/personas/", title: "Persona" },
  { prefix: "/admin/audit/", title: "Dashboard" },
  { prefix: "/admin/tools/", title: "Tool" },
  { prefix: "/admin/secrets/", title: "Secret" },
  { prefix: "/admin/connections/", title: "Connection" },
  { prefix: "/admin/webhooks/", title: "Webhook source" },
  // A settings section is the settings page, on one section (#2093).
  { prefix: "/admin/settings/", title: "Settings" },
];

// pageTitleFor resolves the header title for a route with no detail view of
// its own in the chain below: a section's own detail routes answer here rather
// than adding a branch to it.
//
// Browsing a resource library is a route under /resources that is not a detail
// view, so it is matched before the prefixes: a folder is the section, and
// heading it "Resource" would name one file (#1530).
export function pageTitleFor(route: string): string {
  if (isResourceLibraryRoute(route)) return "Resources";
  // A route with a title of its own answers before a detail prefix it falls
  // under: /admin/automations/endpoints is a tab, not an automation (#2208).
  if (pageTitles[route]) return pageTitles[route];
  const detail = detailTitles.find((d) => route.startsWith(d.prefix));
  return detail?.title ?? navItemOf(route)?.label ?? "Portal";
}

// VIEWS are the pages of one thing whose address shares its start with a list.
const VIEWS: readonly { shape: RegExp; title: string }[] = [
  { shape: /^\/collections\/[^/]+\/assets\/.+$/, title: "Asset" },
  { shape: /^\/(admin\/|shared\/)?assets\/.+$/, title: "Asset" },
  { shape: /^\/collections\/[^/]+\/edit$/, title: "Edit collection" },
  { shape: /^\/collections\/[^/]+$/, title: "Collection" },
  { shape: /^\/(admin\/)?prompts\/.+$/, title: "Prompt" },
  { shape: /^\/knowledge\/.+$/, title: "Knowledge" },
];

/**
 * titleOf decides the title from what the main area is showing.
 *
 * The two refusals answer first, because falling through to a section name for
 * either of them is what made a missing page read as an empty one (#1359). The
 * rest are the detail views that carry a title of their own; anything left is
 * a plain route and answers from pageTitleFor.
 */
export function titleOf({ route, notFound, noAccess }: { route: string; notFound: boolean; noAccess: boolean }): string {
  if (notFound) return "Page not found";
  if (noAccess) return "No access";
  return VIEWS.find((v) => v.shape.test(route))?.title ?? pageTitleFor(route);
}

/** ofOneThing reports whether a route is the page of one item, which draws the item's own name. */
export function ofOneThing(route: string): boolean {
  if (isResourceLibraryRoute(route) || route.startsWith("/admin/settings/") || pageTitles[route]) return false;
  return VIEWS.some((v) => v.shape.test(route) && v.title !== "Knowledge") || detailTitles.some((d) => route.startsWith(d.prefix));
}
