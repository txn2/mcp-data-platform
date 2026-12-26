import type { ReactNode } from "react";

import { useWaitingInsights } from "@/api/portal/hooks/insights";
import { SectionFrame } from "@/components/patterns/SectionFrame";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import type { ResolvedPortal } from "@/lib/portalAccess";
import { useReviews } from "@/lib/useReviews";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What every page of the section is given. */
export interface KnowledgePageProps {
  currentPath: string;
  onNavigate: Navigate;
}

export type KnowledgeTab = "search" | "pages" | "graph" | "catalog" | "insights" | "memory" | "changes";

interface Part {
  id: KnowledgeTab;
  label: string;
  path: string;
  about: string;
  shown: (portal: ResolvedPortal, reviews: boolean) => boolean;
}

const PARTS: Part[] = [
  { id: "search", label: "Search all", path: "/knowledge", about: "Search pages, approved insights, tables, assets and past queries.", shown: (p) => p.search },
  { id: "pages", label: "Pages", path: "/knowledge/pages", about: "Articles about your data and how your organization works. Your assistant uses them to answer questions.", shown: (p) => p.knowledge !== "none" },
  { id: "graph", label: "Graph", path: "/knowledge/graph", about: "How pages, tables, glossary terms, assets and automations are linked.", shown: (p) => p.knowledge !== "none" },
  { id: "catalog", label: "Catalog", path: "/knowledge/catalog", about: "Tables your assistant can read, with the glossary terms, tags, domains and data products that describe them.", shown: (p) => p.catalog !== "none" },
  { id: "insights", label: "Insights", path: "/knowledge/insights", about: "Facts your assistant recorded about your data. An approved insight is added to a page or the catalog, where everyone can find it.", shown: (p) => p.memory },
  { id: "memory", label: "Memory", path: "/knowledge/memory", about: "Information your assistant remembers about you and your work.", shown: (p) => p.memory },
  { id: "changes", label: "Changesets", path: "/knowledge/changes", about: "Changes made to pages, tables and glossary terms from approved insights. Most changes can be undone.", shown: (_, reviews) => reviews },
];

/** The parts of the section this reader has. */
export function useKnowledgeParts(): Part[] {
  const portal = usePortalAccess();
  const reviews = useReviews();
  return PARTS.filter((p) => p.shown(portal, reviews));
}

const MOST = 999;

function WaitingBadge() {
  const waiting = useWaitingInsights(useReviews());
  if (waiting === 0) return null;
  return <span className="rounded-full bg-selected px-1.5 text-xs font-semibold text-link">{waiting > MOST ? `${MOST}+` : waiting}<span className="sr-only"> to review</span></span>;
}

/** The title and the one row of tabs of every list of the section. */
export function KnowledgeFrame({ tab, ...rest }: {
  tab: KnowledgeTab;
  /** What the tab is for, where that depends on what it shows. */
  about?: string;
  /** Which list of the tab is shown. */
  bar?: ReactNode;
  onNavigate: Navigate;
  children: ReactNode;
}) {
  const parts = useKnowledgeParts().map((p) => ({ ...p, badge: p.id === "insights" && <WaitingBadge /> }));
  return <SectionFrame title="Knowledge" parts={parts} open={tab} {...rest} />;
}
