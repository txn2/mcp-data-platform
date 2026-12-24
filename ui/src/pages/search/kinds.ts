import { BookA, BookOpen, Cable, Database, FileText, FolderOpen, History, LayoutGrid, Lightbulb, MessageSquare, MessageSquareText, PhoneCall, Rows3, SquareFunction, Sparkles, Waypoints, Zap, Search, type LucideIcon } from "lucide-react";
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
  { source: "assets", one: "Asset", many: "Assets", icon: LayoutGrid, group: "What people make" },
  { source: "prompts", one: "Prompt", many: "Prompts", icon: MessageSquareText, group: "What people make" },
  { source: "scripts", one: "Automation", many: "Automations", icon: Zap, group: "What people make" },
  { source: "knowledge_pages", one: "Knowledge page", many: "Knowledge pages", icon: BookOpen, group: "What is known" },
  { source: "insights", one: "Insight", many: "Insights", icon: Lightbulb, group: "What is known" },
  { source: "memory", one: "Memory", many: "Memories", icon: Sparkles, group: "What is known" },
  { source: "resources", one: "Resource", many: "Resources", icon: FileText, group: "What is known" },
  { source: "catalog", one: "Table", many: "Tables in the catalog", icon: Database, group: "What is known" },
  { source: "governance", one: "Word", many: "Words in the catalog", icon: BookA, group: "What is known" },
  { source: "endpoints", one: "API call", many: "API calls", icon: Waypoints, group: "How it is connected" },
  { source: "connections", one: "Connection", many: "Connections", icon: Cable, group: "How it is connected" },
  { source: "tools", one: "Tool", many: "Tools", icon: SquareFunction, group: "How it is connected" },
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

const OTHERS: SearchKind[] = [{ source: "attributes", one: "Item", many: "Items with the attribute", icon: Search, group: "What people make" }];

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
} as const;
