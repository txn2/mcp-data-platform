import { useState, type ReactNode, type RefObject } from "react";
import { ChevronRight, Plus } from "lucide-react";

import { usePageInsights } from "@/api/portal/hooks/pages";
import { useItemProjects, useProject } from "@/api/portal/hooks/projects";
import type { KnowledgePage } from "@/api/portal/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { NotLoaded } from "@/components/ui/say";
import { Fact, Facts, Gap, TagList } from "@/components/ui/values";
import { wordOf, KIND } from "../insights/words";
import { Few } from "../parts/Few";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Lines, RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";
import { PAGES_PATH } from "./address";
import { goToHeading, headingsOf } from "./headings";
import { sayFrom, vendorHelp } from "./words";

const LONG = 3;

/** The headings of a long page, each of which leads there. Over the text it is folded. */
export function OnThisPage({ text, shown, folded }: { text: string; shown: RefObject<HTMLDivElement | null>; folded?: boolean }) {
  const heads = headingsOf(text);
  if (heads.length <= LONG) return null;
  const list = <ul className="max-h-80 overflow-y-auto">{heads.map((h, i) => <li key={i}><Button type="button" variant="link" wrap className="-ml-1 px-1 text-left" onClick={() => goToHeading(shown.current, i)}>{h}</Button></li>)}</ul>;
  if (!folded) return <Part title="On this page">{list}</Part>;
  return (
    <Card className="px-3.5 py-1">
      <details className="group/heads">
        <summary className="flex min-h-control cursor-pointer items-center gap-1.5 font-semibold max-md:min-h-11"><ChevronRight aria-hidden className="size-4 group-open/heads:rotate-90" />On this page</summary>
        {list}
      </details>
    </Card>
  );
}

const Under = ({ children }: { children: ReactNode }) => <div className="text-xs text-muted-foreground">{children}</div>;

function OfVendor({ vendor }: { vendor?: string }) {
  return <>{vendor ?? sayFrom("vendor:")}<Under>{vendorHelp(vendor ?? "this API")}. It changes when {vendor ?? "its maker"} brings out a new version</Under></>;
}

function OfProject({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const project = useProject(id).data;
  return <>{project ? <RefLink to={`/projects/${encodeURIComponent(id)}`} name={project.name} kind="" onNavigate={onNavigate} /> : "A project"}<Under>It is a page of this project, and is changed there</Under></>;
}

function From({ page, onNavigate }: AboutProps) {
  if (page.project_id) return <OfProject id={page.project_id} onNavigate={onNavigate} />;
  if (page.vendor_catalog) return <OfVendor vendor={page.vendor} />;
  if (page.builtin) return <>Built-in<Under>It comes with the portal and explains it</Under></>;
  return <>Written here<Under>Everyone who can read Knowledge can read it</Under></>;
}

function InProjects({ page, onNavigate }: AboutProps) {
  const [adding, setAdding] = useState(false);
  const projects = useItemProjects("knowledge_page", page.id).data?.projects ?? [];
  return (
    <div className="grid justify-items-start gap-1.5">
      {projects.map((p) => <RefLink key={p.id} to={`/projects/${encodeURIComponent(p.id)}`} name={p.name} kind="" onNavigate={onNavigate} />)}
      <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAdding(true)}><Plus aria-hidden />{projects.length ? "Change the projects" : "Add to a project"}</Button>
      {adding && <AddToProjectDialog kind="knowledge_page" items={[{ id: page.id, name: page.title }]} onClose={() => setAdding(false)} onNavigate={onNavigate} />}
    </div>
  );
}

interface AboutProps {
  page: KnowledgePage;
  onNavigate: Navigate;
}

export function AboutPage(props: AboutProps) {
  const { page, onNavigate } = props;
  const tags = page.tags ?? [];
  return (
    <>
      <Part title="About this page">
        <Facts className="md:*:grid-cols-[5.5rem_minmax(0,1fr)]">
          <Fact label="From"><From {...props} /></Fact>
          <Fact label="Tags">{tags.length ? <TagList tags={tags} onOpen={(tag) => onNavigate(`${PAGES_PATH}?tag=${encodeURIComponent(tag)}`)} /> : <Gap kind="none" />}</Fact>
          {!page.project_id && <Fact label="In projects"><InProjects {...props} /></Fact>}
        </Facts>
      </Part>
      <Card className="gap-2 px-3.5 py-2.5 empty:hidden"><AttributesCard narrow kind="knowledge_page" id={page.id} onNavigate={onNavigate} /></Card>
    </>
  );
}

const CUT = 140;

/** The reviewed insights it was written from. Only those who write are told. */
export function BasedOn({ page, onNavigate }: { page: string; onNavigate: Navigate }) {
  const { data: insights = [], isError, refetch } = usePageInsights(page, true);
  if (isError) return <Part title="Based on these reviewed insights"><NotLoaded small what="The insights" still="The page itself is right." onRetry={() => void refetch()} /></Part>;
  if (insights.length === 0) return null;
  return (
    <Part title="Based on these reviewed insights">
      <Few items={insights}>
        {(shown) => (
          <Lines label="Insights">
            {shown.map((i) => <li key={i.id}><RefLink to={`/knowledge/insights/${encodeURIComponent(i.id)}`} name={i.text.length > CUT ? `${i.text.slice(0, CUT)}…` : i.text} kind="insight" onNavigate={onNavigate} /><Under>{wordOf(KIND, i.category)}</Under></li>)}
          </Lines>
        )}
      </Few>
    </Part>
  );
}

