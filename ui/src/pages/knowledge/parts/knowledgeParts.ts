import type { ResolvedPortal } from "@/lib/portalAccess";

// The lists of Knowledge, which its tabs and the search of the portal are made from.

export type KnowledgeTab = "search" | "pages" | "graph" | "catalog" | "insights" | "memory" | "changes";

export interface KnowledgePart {
  id: KnowledgeTab;
  label: string;
  path: string;
  about: string;
  shown: (portal: ResolvedPortal, reviews: boolean) => boolean;
}

export const KNOWLEDGE_PARTS: KnowledgePart[] = [
  { id: "search", label: "Search all", path: "/knowledge", about: "Search pages, approved insights, tables, assets and past queries.", shown: (p) => p.search },
  { id: "pages", label: "Pages", path: "/knowledge/pages", about: "Articles about your data and how your organization works. Your assistant uses them to answer questions.", shown: (p) => p.knowledge !== "none" },
  { id: "graph", label: "Graph", path: "/knowledge/graph", about: "How pages, tables, glossary terms, assets and automations are linked.", shown: (p) => p.knowledge !== "none" },
  { id: "catalog", label: "Catalog", path: "/knowledge/catalog", about: "Tables your assistant can read, with the glossary terms, tags, domains and data products that describe them.", shown: (p) => p.catalog !== "none" },
  { id: "insights", label: "Insights", path: "/knowledge/insights", about: "Facts your assistant recorded about your data. An approved insight is added to a page or the catalog, where everyone can find it.", shown: (p) => p.memory },
  { id: "memory", label: "Memory", path: "/knowledge/memory", about: "Information your assistant remembers about you and your work.", shown: (p) => p.memory },
  { id: "changes", label: "Changesets", path: "/knowledge/changes", about: "Changes made to pages, tables and glossary terms from approved insights. Most changes can be undone.", shown: (_, reviews) => reviews },
];

/** The pages that were deleted, which Pages leads to. */
export const KNOWLEDGE_TRASH = { label: "Trash", path: "/knowledge/trash", about: "Deleted pages, and built-in pages that were hidden." };
