import { BookA, BookOpen, Database, FileText, FolderKanban, History, Layers, LayoutGrid, Lightbulb, ListChecks, MessageSquare, MessageSquareText, Plug, Sparkles, Tag, Terminal, Waypoints, Zap, type LucideIcon } from "lucide-react";

import type { Found, FoundKind } from "@/api/portal/hooks/knowledgeSearch";
import { hitDestination } from "@/pages/search/hitDestination";
import { STATUS, wordOf } from "../insights/words";

export interface KindWords {
  one: string;
  many: string;
  about: string;
  icon: LucideIcon;
  /** What the search of the whole portal calls it. */
  source: string;
}

export const KIND: Record<FoundKind, KindWords> = {
  page: { one: "Knowledge page", many: "Knowledge pages", about: "Pages your colleagues wrote about how your organization works", icon: BookOpen, source: "knowledge_pages" },
  table: { one: "Table", many: "Tables", about: "Tables, with a description of each column", icon: Database, source: "catalog" },
  term: { one: "Term", many: "Glossary and groups", about: "Definitions of business terms", icon: BookA, source: "governance" },
  tag: { one: "Tag or domain", many: "Tags and domains", about: "How tables are grouped", icon: Tag, source: "governance" },
  insight: { one: "Insight", many: "Insights", about: "What someone found out", icon: Lightbulb, source: "insights" },
  memory: { one: "Memory", many: "Memory", about: "Notes your assistant saved about you", icon: Sparkles, source: "memory" },
  asset: { one: "Asset", many: "Assets", about: "Reports, dashboards, pages and files made here", icon: LayoutGrid, source: "assets" },
  file: { one: "Resource", many: "Resources", about: "Files that people and assistants use as they are", icon: FileText, source: "resources" },
  prompt: { one: "Prompt", many: "Prompts", about: "Questions worth asking again", icon: MessageSquareText, source: "prompts" },
  automation: { one: "Automation", many: "Automations", about: "Scheduled and triggered jobs", icon: Zap, source: "scripts" },
  call: { one: "Call", many: "Queries and API calls", about: "Queries and API calls that people ran before", icon: Terminal, source: "calls" },
  session: { one: "Session", many: "Sessions", about: "Your past conversations with an assistant", icon: History, source: "sessions" },
  operation: { one: "API operation", many: "API operations", about: "Operations you can call in connected systems", icon: Waypoints, source: "endpoints" },
  connection: { one: "Connection", many: "Connections", about: "Connected databases, storage and services", icon: Plug, source: "connections" },
  attribute: { one: "Attribute", many: "Attributes", about: "Projects, clients, billing codes", icon: FolderKanban, source: "attributes" },
  feedback: { one: "Feedback", many: "Feedback", about: "Questions and comments about what is made here", icon: MessageSquare, source: "feedback" },
  work: { one: "Work item", many: "Work items", about: "What is to be done in the projects you are in", icon: ListChecks, source: "work" },
};

/** A domain is not a tag, though both are found together. */
export const pictureOf = (found: Found): LucideIcon => (found.reference?.startsWith("mcp:domain:") ? Layers : KIND[found.kind].icon);

/** What the records behind insights and memories call their states, in the words of their pages. */
const RECORD: Record<string, string> = { pending: "waiting", rejected: "declined", superseded: "outdated", stale: "outdated" };

export function sayStatus(found: Found): string | undefined {
  const status = RECORD[found.status ?? ""] ?? found.status;
  if (found.kind === "insight") return status && wordOf(STATUS, status);
  return found.kind === "memory" && status === "outdated" ? "May be out of date" : undefined;
}

/** Where a result opens, or null for one that has no page for this reader. */
export const placeOf = (found: Found, isAdmin: boolean): string | null =>
  hitDestination({ source: KIND[found.kind].source, ref: catalogRef(found) ?? found.id, portal_url: found.path }, isAdmin);

const catalogRef = (found: Found) => (["table", "term", "tag"].includes(found.kind) ? found.reference : undefined);
