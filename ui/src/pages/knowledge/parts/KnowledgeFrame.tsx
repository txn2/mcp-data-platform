import type { ReactNode } from "react";

import { useWaitingInsights } from "@/api/portal/hooks/insights";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import type { ResolvedPortal } from "@/lib/portalAccess";
import { useReviews } from "@/lib/useReviews";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What every page of the section is given. */
export interface KnowledgePageProps {
  currentPath: string;
  onNavigate: Navigate;
}

export type KnowledgeTab = "search" | "pages" | "catalog" | "insights" | "memory" | "changes";

interface Part {
  id: KnowledgeTab;
  label: string;
  path: string;
  about: string;
  shown: (portal: ResolvedPortal, reviews: boolean) => boolean;
}

const SEARCH = "Search pages, reviewed insights, catalog tables, assets and past queries in one place.";

const PARTS: Part[] = [
  { id: "search", label: "Search all", path: "/knowledge", about: SEARCH, shown: (p) => p.search },
  { id: "pages", label: "Pages", path: "/knowledge/pages", about: SEARCH, shown: (p) => p.knowledge !== "none" },
  { id: "catalog", label: "Catalog", path: "/knowledge/catalog", about: "The tables your assistant can read, and the terms, tags, domains and data products that describe them.", shown: (p) => p.catalog !== "none" },
  { id: "insights", label: "Insights", path: "/knowledge/insights", about: "Facts about your data that your assistant recorded for you. After a reviewer approves one and it is added to a page or the catalog, everyone can find it.", shown: (p) => p.memory },
  { id: "memory", label: "Memory", path: "/knowledge/memory", about: "Notes your assistant keeps about you and your work, such as your preferences. Each memory shows who can read it.", shown: (p) => p.memory },
  { id: "changes", label: "Changesets", path: "/knowledge/changes", about: "Changes made to Knowledge pages, table descriptions and glossary terms from approved insights. You can undo most of them here.", shown: (_, reviews) => reviews },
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
  return <span className="rounded-full bg-selected px-1.5 text-xs font-semibold text-link">{waiting > MOST ? `${MOST}+` : waiting}<span className="sr-only"> wait for a review</span></span>;
}

/** The title and the one row of tabs that every list of the section stands under. */
export function KnowledgeFrame({ tab, about, onNavigate, children }: { tab: KnowledgeTab; /** What the tab is for, where that depends on what it shows. */ about?: string; onNavigate: Navigate; children: ReactNode }) {
  const parts = useKnowledgeParts();
  const now = PARTS.find((p) => p.id === tab)!;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageHeader title="Knowledge" subtitle={<p className="max-w-[78ch]">{about ?? now.about}</p>} />
      <Tabs value={tab} onValueChange={(id) => onNavigate(PARTS.find((p) => p.id === id)!.path)}>
        <TabsList aria-label="Parts of Knowledge">
          {parts.map((p) => <TabsTrigger key={p.id} value={p.id}>{p.label}{p.id === "insights" && <WaitingBadge />}</TabsTrigger>)}
        </TabsList>
      </Tabs>
      {children}
    </div>
  );
}
