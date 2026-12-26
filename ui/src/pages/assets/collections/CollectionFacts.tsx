import { useState } from "react";

import type { CollectionPageAnswer } from "@/api/portal/hooks/collectionList";
import { useKnowledgeBacklinks } from "@/api/portal/hooks";
import { useItemProjects } from "@/api/portal/hooks/projects";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Person } from "@/components/patterns/Person";
import { AddToProjectDialog } from "@/components/projects/AddToProjectDialog";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { When } from "@/components/ui/values";
import { refOf } from "@/lib/refScheme";
import { sayCount } from "@/lib/values";
import type { Navigate } from "../parts/AssetsFrame";
import { NamedLinks } from "../parts/NamedLinks";
import { WhoHas } from "../parts/who";
import { headingId } from "./Sections";
import { titleOf } from "./sizes";

/** Goes to a section, and puts the cursor on its title. */
export function goToSection(at: number) {
  const title = document.getElementById(headingId(at));
  title?.scrollIntoView({ block: "start" });
  title?.focus({ preventScroll: true });
}

function Contents({ sections }: Pick<CollectionPageAnswer, "sections">) {
  if (sections.length < 2) return null;
  return (
    <SideCard>
      <nav aria-label="Sections">
        <h2 className="font-semibold">Sections</h2>
        <ul className="max-h-96 overflow-y-auto">
          {sections.map((s, i) => (
            <li key={s.id} className="flex items-center gap-2">
              <Button type="button" variant="link" className="min-w-0 flex-1 justify-start px-0" onClick={() => goToSection(i)}><span className="truncate">{titleOf(s, i)}</span></Button>
              <span className="text-muted-foreground tabular-nums">{sayCount(s.assets)}</span>
            </li>
          ))}
        </ul>
      </nav>
    </SideCard>
  );
}

/** What is known about a collection, beside its assets. */
export function CollectionFacts({ page, admin, onOwner, onNavigate }: { page: CollectionPageAnswer; admin: boolean; onOwner: () => void; onNavigate: Navigate }) {
  const projects = useItemProjects("collection", page.id).data?.projects ?? [];
  const linked = useKnowledgeBacklinks(refOf("collection", page.id)).data?.pages ?? [];
  const [adding, setAdding] = useState(false);
  const pageOf = (id: string) => `/knowledge/pages/${encodeURIComponent(id)}`;
  return (
    <>
      <Contents sections={page.sections} />
      <SideCard>
        <h2 className="font-semibold">Details</h2>
        <SideFact label="Owner">
          {page.mine ? "You" : <Person email={page.owner_email} />}
          {admin && <Button type="button" variant="link" className="block px-0 md:h-6" onClick={onOwner}>Change the owner…</Button>}
        </SideFact>
        <SideFact label="Who can open it"><WhoHas who={page.who} mine={page.mine} noun="collection" /></SideFact>
        <SideFact label="Changed"><When at={page.updated_at} />{page.updated_by && <> by <Person email={page.updated_by} /></>}</SideFact>
        <SideFact label="Projects">
          <NamedLinks none="Not in a project" links={projects.map((p) => ({ id: p.id, name: p.name, path: `/projects/${encodeURIComponent(p.id)}` }))} onNavigate={onNavigate} />
          <Button type="button" variant="link" className="block px-0 md:h-6" onClick={() => setAdding(true)}>Add to a project…</Button>
        </SideFact>
        <SideFact label="Knowledge pages that link to this collection">
          <NamedLinks none="None" links={linked.map((p) => ({ id: p.id, name: p.title, path: pageOf(p.id) }))} onNavigate={onNavigate} />
        </SideFact>
      </SideCard>
      <Card className="gap-2 px-3.5 py-2.5 empty:hidden"><AttributesCard narrow kind="collection" id={page.id} onNavigate={onNavigate} /></Card>
      {adding && <AddToProjectDialog kind="collection" items={[{ id: page.id, name: page.name }]} onClose={() => setAdding(false)} onNavigate={onNavigate} />}
    </>
  );
}
