import { useState } from "react";
import { Link2, Plus } from "lucide-react";

import { useMyWorkCount } from "@/api/portal/hooks/work";
import { SectionHiddenNotice } from "@/components/layout/RouteFallbacks";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import type { Navigate } from "../projects/words";
import { openPart, readLook, toLook, WORK_PARTS, type WorkLook, type WorkPart } from "./address";
import { NewWork } from "./NewWork";
import { Summary } from "./Summary";
import { WorkItems, type PartProps } from "./WorkItems";

/** What each part of the page draws. */
const DRAWS: Record<WorkPart, (props: PartProps) => React.ReactNode> = { "my-work": WorkItems, summary: Summary, "all-work": WorkItems };

/**
 * Work (#3709): the work items of every project the reader opens. What is
 * theirs, who has what, and all of it, to be sorted out where it is listed.
 */
export function WorkPage(props: { currentPath: string; onNavigate: Navigate }) {
  const { external } = usePortalAccess();
  return external ? <SectionHiddenNotice section="Work" path="/work" /> : <Page {...props} />;
}

function Page({ currentPath, onNavigate }: { currentPath: string; onNavigate: Navigate }) {
  const look = readLook(currentPath);
  const [adding, setAdding] = useState(false);
  const open = useMyWorkCount().data?.open ?? 0;
  const onLook = (next: Partial<WorkLook>) => onNavigate(toLook({ ...look, ...next }), { replace: true });
  const only = look.list.filters.project ?? [];
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <PageHeader
        title="Work"
        actions={<>
          <Button type="button" variant="outline" className="max-md:hidden" onClick={() => copyLink(inBase(toLook(look)))}><Link2 aria-hidden />Copy link</Button>
          <Button type="button" onClick={() => setAdding(true)}><Plus aria-hidden />New work item</Button>
        </>}
      />
      <Tabs value={look.part} onValueChange={(part) => onNavigate(toLook(openPart(look, part as WorkPart)))} className="gap-3">
        <TabsList aria-label="Work sections">
          {WORK_PARTS.map((p) => <TabsTrigger key={p.id} value={p.id}>{p.label}{p.id === "my-work" && open > 0 && <>{" "}<Badge variant="muted" className="font-semibold text-foreground">{sayCount(open)}</Badge></>}</TabsTrigger>)}
        </TabsList>
        {WORK_PARTS.map(({ id }) => {
          const Part = DRAWS[id];
          return <TabsContent key={id} value={id} className="grid grid-cols-[minmax(0,1fr)] gap-3"><Part look={look} onLook={onLook} onNavigate={onNavigate} /></TabsContent>;
        })}
      </Tabs>
      {adding && <NewWork only={only.length === 1 ? only[0] : undefined} onClose={() => setAdding(false)} />}
    </div>
  );
}
