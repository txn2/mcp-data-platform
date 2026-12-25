import { useState } from "react";

import { useKnowledgeBacklinks } from "@/api/portal/hooks";
import { useItemAttributes } from "@/api/portal/hooks/attributes";
import { useName } from "@/api/portal/hooks/names";
import type { PromptDetail } from "@/api/prompts/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard, SideLinks } from "@/components/ui/detail-parts";
import { CopyId, TagList, When, Who } from "@/components/ui/values";
import { entityHref } from "@/lib/entityRefs";
import { inBase } from "@/lib/inApp";
import { refOf } from "@/lib/refScheme";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import type { Navigate } from "../parts/words";

interface Props {
  prompt: PromptDetail;
  personaOf: (name: string) => string;
  onCollection: () => void;
  onNavigate: Navigate;
}

/** What is known about the prompt, beside its text. */
export function AboutSide(props: Props) {
  const { prompt: p, onNavigate } = props;
  const pages = useKnowledgeBacklinks(refOf("prompt", p.id)).data?.pages ?? [];
  const links = pages.map((k) => ({ id: k.id, name: k.title, kind: "", href: entityHref("knowledge_page", k.id) ?? "/knowledge" }));
  const [all, setAll] = useState(false);
  return (
    <>
      <SideCard>
        <h2 className="font-semibold">About</h2>
        <Facts {...props} />
      </SideCard>
      <Attributes id={p.id} onNavigate={onNavigate} />
      <SideLinks title="Knowledge pages that mention it" links={links.map((l) => ({ ...l, href: inBase(l.href), onOpen: () => onNavigate(l.href) }))} onAll={all ? undefined : () => setAll(true)} />
    </>
  );
}

const sayFor = (p: PromptDetail, personaOf: Props["personaOf"]) => {
  if (p.scope === "global") return "Everyone";
  return p.scope === "persona" ? p.personas.map(personaOf).join(", ") : "Only the owner, and people it is shared with";
};

function Facts(props: Props) {
  const { prompt: p, personaOf } = props;
  return (
    <>
      <SideFact label="For">{sayFor(p, personaOf)}</SideFact>
      {p.system && <SideFact label="Comes from">The setup of this portal. It cannot be changed here.</SideFact>}
      {!p.system && <Owner p={p} />}
      <SideFact label="Runs">{p.last_run_at ? <>{plural(p.runs, "run")}, last <When at={p.last_run_at} className={IN_LINE} /></> : "Not run yet"}</SideFact>
      {!p.system && <SideFact label="Changed"><When at={p.updated_at} /></SideFact>}
      <Places {...props} />
      <SideFact label="Name for assistants"><CopyId id={p.name} what="the name for assistants" whole /></SideFact>
    </>
  );
}

/** Where the prompt is found. */
function Places({ prompt: p, onCollection, onNavigate }: Props) {
  const tagged = (tag: string) => onNavigate(`/prompts?${p.library ? "tab=library&" : ""}f.tag=${encodeURIComponent(tag)}`);
  return (
    <>
      {!p.system && <SideFact label="Collection" button={p.may_change && <Button type="button" variant="link" className="px-1" aria-label="Change the collection" onClick={onCollection}>Change…</Button>}>{p.collection || "None"}</SideFact>}
      {p.projects.length > 0 && <SideFact label={p.projects.length === 1 ? "Project" : "Projects"}>{p.projects.map((x) => <InnerLink key={x.id} to={`/projects/${encodeURIComponent(x.id)}`} go={onNavigate} className="mr-2">{x.name}</InnerLink>)}</SideFact>}
      {p.category && <SideFact label="Category">{p.category}</SideFact>}
      {p.tags.length > 0 && <SideFact label="Tags"><TagList tags={p.tags} onOpen={tagged} /></SideFact>}
    </>
  );
}

function Owner({ p }: { p: PromptDetail }) {
  const name = useName(p.owner);
  return <SideFact label="Owner"><Who email={p.owner} name={name} you={p.mine} /></SideFact>;
}

/** The attributes, when there are any or the reader can add some. */
function Attributes({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const card = useItemAttributes("prompt", id).data;
  const any = card && (card.groups.some((g) => card.can_manage || g.attributes.length > 0) || (card.can_manage && card.addable.length > 0));
  return any ? <SideCard><AttributesCard kind="prompt" id={id} onNavigate={onNavigate} narrow /></SideCard> : null;
}
