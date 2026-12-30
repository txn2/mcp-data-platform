import { ArrowRight, Settings, type LucideIcon } from "lucide-react";

import { accountNavItems, adminNavItems, portalNavItems, type NavItem } from "@/components/layout/nav/navItems";
import { plain } from "@/lib/picker";
import { portalSectionVisible, type ResolvedPortal } from "@/lib/portalAccess";
import { ACTIVITY_TABS } from "@/pages/activity/routes";
import { nameOfPart, REQUEST_PARTS, requestsPath } from "@/pages/approvals/words";
import { ADMIN_ASSETS_PARTS, ASSETS_PARTS } from "@/pages/assets/parts/assetsParts";
import { automationsParts } from "@/pages/automations/parts/automationsParts";
import { ADMIN as ADMIN_AUTOMATIONS, HOME as AUTOMATIONS } from "@/pages/automations/routes";
import { TABS as SCAN_TABS } from "@/pages/catalog/address";
import { DASHBOARD_TABS } from "@/pages/dashboard/address";
import { hasTab, INBOX_TABS, inboxTabPath } from "@/pages/inbox/address";
import { CATALOG_PARTS, partPath as catalogPath } from "@/pages/knowledge/parts/catalogPlaces";
import { KNOWLEDGE_PARTS, KNOWLEDGE_TRASH } from "@/pages/knowledge/parts/knowledgeParts";
import { FEEDBACK_TABS } from "@/pages/platform-feedback/words";
import { PROMPT_TABS, promptTabPath } from "@/pages/prompts/list/address";
import { TABLE_PARTS } from "@/pages/scratch-tables/words";
import { SEARCH_WORDS } from "@/pages/settings/searchWords";
import { SECTION_GROUPS, sectionPath, settingPath, type SectionId } from "@/pages/settings/sectionList";
import { partPath as webhookPath, PARTS as WEBHOOK_PARTS, USUAL, type Part as WebhookPart } from "@/pages/webhooks/list/address";
import { WORK_PARTS } from "@/pages/work/address";
import { OTHER_WORDS } from "./otherWords";

// Every place of the portal with an address of its own, for the search (#3640).
// It is made from the lists that draw the menus and the tabs, so a new one is
// found by its name without being added here.

/** What the search calls these places, in its list, in its types and in its numbers. */
export const PORTAL = "Portal";

export interface Place {
  path: string;
  label: string;
  /** "Section", "In Knowledge", "In Settings, Email" */
  where: string;
  icon: LucideIcon;
  /** Other words people have for it. */
  words: string;
  /** One setting, and not a page. */
  setting?: boolean;
}

interface Reader {
  portal: ResolvedPortal;
  isAdmin: boolean;
  /** Decides about insights. */
  reviews: boolean;
}

interface Tab {
  label: string;
  path: string;
}

type TabsOf = (reader: Reader) => Tab[];

/** The tabs of each section, by its address. */
const SECTION_TABS: Record<string, TabsOf> = {
  "/feedback": ({ portal }) => INBOX_TABS.filter((t) => hasTab(t.id, portal.feedback)).map((t) => ({ label: t.label, path: inboxTabPath(t.id) })),
  "/work": () => WORK_PARTS.map((p) => ({ label: p.label, path: `/work#${p.id}` })),
  // Whether somebody else is ever asked to decide, only the server knows: they find the page.
  "/approvals": ({ isAdmin }) => REQUEST_PARTS.filter((p) => isAdmin || p === "asked").map((p) => ({ label: nameOfPart(p), path: requestsPath(p) })),
  "/activity": () => ACTIVITY_TABS,
  "/assets": () => ASSETS_PARTS,
  "/prompts": () => PROMPT_TABS.map((t) => ({ label: t.label, path: promptTabPath(t.id) })),
  "/automations": ({ isAdmin }) => automationsParts(AUTOMATIONS, isAdmin),
  "/knowledge": ({ portal, reviews }) => [
    ...KNOWLEDGE_PARTS.filter((p) => p.shown(portal, reviews)),
    ...(portal.knowledge === "none" ? [] : [KNOWLEDGE_TRASH]),
  ],
  "/scratch-tables": ({ isAdmin }) => (isAdmin ? [...TABLE_PARTS] : []),
};

const ADMIN_TABS: Record<string, Tab[]> = {
  "/admin": DASHBOARD_TABS.map((t) => ({ label: t.name, path: t.path })),
  "/admin/platform-feedback": FEEDBACK_TABS,
  "/admin/webhooks": (Object.entries(WEBHOOK_PARTS) as [WebhookPart, string][]).map(([part, label]) => ({ label, path: webhookPath({ part, range: USUAL, source: "" }) })),
  "/admin/assets": ADMIN_ASSETS_PARTS,
  "/admin/automations": automationsParts(ADMIN_AUTOMATIONS, true),
  "/admin/catalog": SCAN_TABS,
};

const wordsFor = (path: string) => OTHER_WORDS[path] ?? "";

const page = ({ path, label }: Tab, where: string, words = wordsFor(path)): Place => ({ path, label, where, words, icon: ArrowRight });

/** A page with what is in it. Its first tab often is the page itself, by the same name. */
const withTabs = (item: NavItem, where: string, inside: string, tabs: Tab[]): Place[] => [
  page(item, where),
  ...tabs.filter((t) => t.path !== item.path || t.label !== item.label).map((t) => page(t, inside, t.path === item.path ? "" : undefined)),
];

/** The lists of the catalog, of which the first is its tab. */
const catalogLists = ({ portal }: Reader): Place[] =>
  portal.catalog === "none" ? [] : CATALOG_PARTS.map((p) => page({ label: p.label, path: catalogPath(p.id) }, "In Knowledge, Catalog", p.id === "tables" ? "" : undefined));

/** Every section of Settings, and each of its settings. */
const settingsPlaces = (): Place[] =>
  SECTION_GROUPS.flatMap((g) => Object.entries(g.sections) as [SectionId, string][]).flatMap(([id, label]) => {
    const { words, settings } = SEARCH_WORDS[id];
    return [
      page({ path: sectionPath(id), label }, "In Settings", words),
      ...settings.map((s): Place => ({ path: settingPath(id, s.id), label: s.label, where: `In Settings, ${label}`, words: s.words ?? "", icon: Settings, setting: true })),
    ];
  });

const adminPlaces = (): Place[] => [...adminNavItems.flatMap((i) => withTabs(i, "In Admin", `In Admin, ${i.label}`, ADMIN_TABS[i.path] ?? [])), ...settingsPlaces()];

/** Every place the reader can open. */
export function placesFor(portal: ResolvedPortal, isAdmin: boolean, reviews = isAdmin): Place[] {
  const reader = { portal, isAdmin, reviews };
  const sections = portalNavItems.filter((s) => portalSectionVisible(s.path, portal));
  const all = [
    ...sections.flatMap((s) => withTabs(s, "Section", `In ${s.label}`, SECTION_TABS[s.path]?.(reader) ?? [])),
    ...(sections.some((s) => s.path === "/knowledge") ? catalogLists(reader) : []),
    ...accountNavItems.map((i) => page(i, "Your account")),
    ...(isAdmin ? adminPlaces() : []),
  ];
  // Two lists of an administrator are both in Automations and in its administration page.
  return [...new Map(all.reverse().map((p) => [`${p.path} ${p.label}`, p])).values()].reverse();
}

const startsWord = (text: string, start: string) => text.split(/[^\p{L}\p{N}]+/u).some((word) => word.startsWith(start));

/** How well a place fits, 0 for best: its whole name, the start of it, the start of a word in it, a part of it, then other words. */
function rank(p: Place, typed: string): number | undefined {
  const name = plain(p.label);
  if (name === typed) return 0;
  if (name.startsWith(typed)) return 1;
  if (name.split(/\s+/).some((_, i, all) => all.slice(i).join(" ").startsWith(typed))) return 2;
  if (typed.length < 2) return undefined;
  if (name.includes(typed)) return 3;
  const own = (word: string) => name.includes(word) || startsWord(plain(p.words), word);
  const asked = typed.split(/\s+/);
  // Where it is helps to tell two apart, but does not find a place by itself.
  return asked.some(own) && asked.every((word) => own(word) || startsWord(plain(p.where), word)) ? 4 : undefined;
}

/** The places that fit what was typed, the closest first, and a page before a setting that fits as well. */
export function matchPlaces(places: Place[], typed: string): Place[] {
  const text = plain(typed).replace(/\s+/g, " ");
  if (!text) return [];
  return places
    .flatMap((place, at) => {
      const fits = rank(place, text);
      return fits === undefined ? [] : [{ place, at, by: fits * 2 + (place.setting ? 1 : 0) }];
    })
    .sort((a, b) => a.by - b.by || a.at - b.at)
    .map((f) => f.place);
}
