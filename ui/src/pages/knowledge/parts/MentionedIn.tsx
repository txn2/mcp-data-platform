import type { ReactNode } from "react";

import { useKnowledgeBacklinks } from "@/api/portal/hooks/knowledge-pages";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { refOf } from "@/lib/refScheme";
import { Few } from "./Few";
import type { Navigate } from "./KnowledgeFrame";
import { Lines, RefLink } from "./RefLink";
import { Part } from "./ThingPage";

/** The knowledge pages that name a thing. */
export function MentionedIn({ reference, act, onNavigate }: { reference: string; /** What else shows its connections. */ act?: ReactNode; onNavigate: Navigate }) {
  const { data, isError, refetch } = useKnowledgeBacklinks(reference);
  const pages = data?.pages ?? [];
  return (
    <Part title={<>Mentioned in {pages.length > 0 && <span className="font-normal text-muted-foreground">{pages.length}</span>}</>}>
      {!data && (isError ? <NotLoaded small what="The pages" onRetry={() => void refetch()} /> : <Loading><LoadingRows rows={1} /></Loading>)}
      {data && pages.length === 0 && <p className="text-muted-foreground">None yet.</p>}
      {pages.length > 0 && <Few items={pages}>{(shown) => <Lines label="Mentioned in">{shown.map((p) => <li key={p.id}><RefLink reference={refOf("knowledge_page", p.id)} name={p.title} kind="page" onNavigate={onNavigate} /></li>)}</Lines>}</Few>}
      {act}
    </Part>
  );
}
