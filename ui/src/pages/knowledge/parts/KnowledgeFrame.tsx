import type { ReactNode } from "react";

import { useWaitingInsights } from "@/api/portal/hooks/insights";
import { SectionFrame } from "@/components/patterns/SectionFrame";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useReviews } from "@/lib/useReviews";
import { KNOWLEDGE_PARTS, type KnowledgePart, type KnowledgeTab } from "./knowledgeParts";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What every page of the section is given. */
export interface KnowledgePageProps {
  currentPath: string;
  onNavigate: Navigate;
}

/** The parts of the section this reader has. */
export function useKnowledgeParts(): KnowledgePart[] {
  const portal = usePortalAccess();
  const reviews = useReviews();
  return KNOWLEDGE_PARTS.filter((p) => p.shown(portal, reviews));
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
