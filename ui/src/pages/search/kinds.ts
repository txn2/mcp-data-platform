import { BookA, BookOpen, Boxes, Cable, Database, FileText, FolderKanban, FolderOpen, Globe, History, LayoutGrid, Lightbulb, ListChecks, MessageSquare, MessageSquareText, PhoneCall, Rows3, SquareFunction, Sparkles, Waypoints, Zap, Search, type LucideIcon } from "lucide-react";
import type { AttributeKind } from "@/api/portal/hooks/attributes";
import type { SearchHit } from "@/api/portal/types";
import { KINDS } from "@/components/attributes/attributeFormat";

/** One kind of thing search finds. `source` is what the search service calls it. */
export interface SearchKind {
  source: string;
  one: string;
  many: string;
  icon: LucideIcon;
  group: string;
}

/** Every kind the search service answers with, by subject (#3291). */
export const SEARCH_KINDS: SearchKind[] = [
  { source: "projects", one: "Project", many: "Projects", icon: FolderKanban, group: "Work" },
  { source: "work", one: "Work item", many: "Epics and work items", icon: ListChecks, group: "Work" },
  { source: "sites", one: "Site", many: "Sites", icon: Globe, group: "Work" },
  { source: "applications", one: "Application", many: "Applications", icon: Boxes, group: "Work" },
  { source: "collections", one: "Collection", many: "Collections", icon: FolderOpen, group: "Content" },
  { source: "assets", one: "Asset", many: "Assets", icon: LayoutGrid, group: "Content" },
  { source: "prompts", one: "Prompt", many: "Prompts", icon: MessageSquareText, group: "Content" },
  { source: "scripts", one: "Automation", many: "Automations", icon: Zap, group: "Content" },
  { source: "knowledge_pages", one: "Knowledge page", many: "Knowledge pages", icon: BookOpen, group: "Knowledge" },
  { source: "insights", one: "Insight", many: "Insights", icon: Lightbulb, group: "Knowledge" },
  { source: "memory", one: "Memory", many: "Memories", icon: Sparkles, group: "Knowledge" },
  { source: "resources", one: "Resource", many: "Resources", icon: FileText, group: "Knowledge" },
  { source: "catalog", one: "Table", many: "Tables in the catalog", icon: Database, group: "Knowledge" },
  { source: "governance", one: "Term", many: "Glossary terms", icon: BookA, group: "Knowledge" },
  { source: "endpoints", one: "API call", many: "API calls", icon: Waypoints, group: "Connections" },
  { source: "connections", one: "Connection", many: "Connections", icon: Cable, group: "Connections" },
  { source: "tools", one: "Tool", many: "Tools", icon: SquareFunction, group: "Connections" },
  { source: "feedback", one: "Feedback", many: "Feedback", icon: MessageSquare, group: "Activity" },
  { source: "calls", one: "Call", many: "Calls", icon: PhoneCall, group: "Activity" },
  { source: "sessions", one: "Session", many: "Sessions", icon: History, group: "Activity" },
];

export const KIND_GROUPS = [...new Set(SEARCH_KINDS.map((k) => k.group))];

/** A kind the service gains later is shown by its own name, in words. */
function unnamed(source: string): SearchKind {
  const words = source.replace(/_/g, " ");
  const name = words.charAt(0).toUpperCase() + words.slice(1);
  return { source, one: name, many: name, icon: Search, group: "Other" };
}

const OTHERS: SearchKind[] = [{ source: "attributes", one: "Item", many: "Items with the attribute", icon: Search, group: "Content" }];

export const kindOf = (source: string): SearchKind => [...SEARCH_KINDS, ...OTHERS].find((k) => k.source === source) ?? unnamed(source);

/** What one result is, in a word, and its icon. */
export function hitKind(hit: SearchHit): Pick<SearchKind, "one" | "icon"> {
  // An item found by an attribute says itself what it is.
  return (hit.source === "attributes" && KINDS[hit.dimension as AttributeKind]) || kindOf(hit.source);
}

/** What can be opened lately or be a favorite, in a word, and its icon. */
export const LIBRARY_KINDS = {
  asset: { one: "Asset", icon: LayoutGrid },
  collection: { one: "Collection", icon: FolderOpen },
  view: { one: "Saved view", icon: Rows3 },
  project: { one: "Project", icon: FolderKanban },
  page: { one: "Knowledge page", icon: BookOpen },
  file: { one: "File", icon: FileText },
  prompt: { one: "Prompt", icon: MessageSquareText },
  automation: { one: "Automation", icon: Zap },
  application: { one: "Application", icon: Boxes },
  site: { one: "Site", icon: Globe },
} as const;
