import type { ReactNode } from "react";
import { Check, EyeOff, Link, Pencil, Trash2, Undo2 } from "lucide-react";

import { useMemoryRecord, type MemoryDetail } from "@/api/portal/hooks/memories";
import { PersonName } from "@/components/patterns/Person";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { SideFact } from "@/components/ui/detail-fact";
import { Note } from "@/components/ui/say";
import { Status } from "@/components/ui/status";
import { ItemLink } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { plural, sayDateAndHour } from "@/lib/values";
import { insightPath } from "../insights/address";
import { Few } from "../parts/Few";
import { listOf } from "../parts/listOf";
import type { KnowledgePageProps, Navigate } from "../parts/KnowledgeFrame";
import { Lines, RefLink } from "../parts/RefLink";
import { loadOf, Part, ThingPage, upTo } from "../parts/ThingPage";
import { memoryPath, MEMORY_PATH } from "./address";
import { memoryMenu, useMemoryActions, type MemoryActions } from "./useMemoryActions";
import { KIND, sayInsight, sayKept, sayReaders, STATUS } from "./words";

const NAME = "Memory";
const GONE = { text: "This memory was deleted or belongs to someone else.", go: "Go to Memory" };

function Buttons({ memory, actions }: { memory: MemoryDetail; actions: MemoryActions }) {
  const { may } = memory;
  const { running, step } = actions;
  return (
    <div className="flex flex-wrap gap-2">
      {may.still_right && <Button type="button" variant="outline" busy={running === "still-right" && "Saving…"} onClick={() => step(memory, "still-right")}><Check aria-hidden />Confirm</Button>}
      {may.correct && <Button type="button" variant="outline" onClick={() => actions.correct(memory)}><Pencil aria-hidden />Edit</Button>}
      {may.forget && <Button type="button" variant="outline" busy={running === "forget" && "Forgetting…"} onClick={() => step(memory, "forget")}><EyeOff aria-hidden />Forget</Button>}
      {may.remember && <Button type="button" variant="outline" busy={running === "remember" && "Saving…"} onClick={() => step(memory, "remember")}><Undo2 aria-hidden />Restore</Button>}
      {may.delete && <Button type="button" variant="outline" onClick={() => actions.remove(memory)}><Trash2 aria-hidden />Delete permanently…</Button>}
    </div>
  );
}

function Newer({ newer, onNavigate }: { newer: NonNullable<MemoryDetail["newer"]>; onNavigate: Navigate }) {
  if (newer.deleted) return <p>This memory was replaced by a newer one, which was deleted.</p>;
  const path = memoryPath(newer.id);
  return <p>Replaced by a newer memory{newer.status === "in_use" ? "" : ", which is not in use"}: <ItemLink name={newer.name} href={inBase(path)} onOpen={() => onNavigate(path)} /></p>;
}

function whatItMeans(memory: MemoryDetail, onNavigate: Navigate): ReactNode {
  switch (memory.status) {
    case "in_use":
      return <p>Your assistant uses this memory when it is relevant to your question.</p>;
    case "out_of_date":
      return <p>{memory.why ?? "A related table changed."} Your assistant will not use this memory until you confirm or correct it.</p>;
    case "forgotten":
      return <p>Your assistant no longer uses it. {sayKept(memory.deleted_at)}</p>;
    case "replaced":
      return memory.newer ? <Newer newer={memory.newer} onNavigate={onNavigate} /> : <p>This memory was replaced by a newer one.</p>;
  }
}

/** Says that somebody else than its owner changed a memory. */
function ChangedByAdministrator({ changed }: Pick<MemoryDetail, "changed">) {
  if (!changed) return null;
  return <p>Changed by an administrator, <PersonName email={changed.by} />, on {sayDateAndHour(new Date(changed.at))}.</p>;
}

function insightText({ status, insight }: MemoryDetail): string {
  const applied = insight === "applied";
  if (status === "forgotten") {
    return applied || insight === "approved"
      ? "This memory is forgotten, so its insight is no longer visible to others. Text already added to pages and tables is kept."
      : "This memory is marked Forgotten, so its insight was removed from review. Choose “Restore” to send the insight back to review.";
  }
  if (applied) return "It is available to everyone. To change the published text, edit the page or table it was added to.";
  if (insight === "declined") return "A reviewer declined it. You can edit the insight and submit it again.";
  return insight === "outdated" ? "It was replaced by something newer." : "It is waiting for review. Edit it on the insight page.";
}

function AlsoInsight({ memory, onNavigate }: { memory: MemoryDetail; onNavigate: Navigate }) {
  if (!memory.insight) return null;
  const path = insightPath(memory.id);
  return (
    <Part title="Linked insight">
      <Status {...sayInsight(memory.insight)} />
      <p>{insightText(memory)}</p>
      {memory.insight !== "taken_back" && <div><Button type="button" variant="outline" onClick={() => onNavigate(path)}>Open insight</Button></div>}
    </Part>
  );
}

function AboutMemory({ memory }: { memory: MemoryDetail }) {
  const { readers, kind } = memory;
  return (
    <Part title="About this memory">
      <div className="grid gap-1.5">
        <SideFact label="Type">{KIND[kind].word}<div className="text-muted-foreground">{KIND[kind].help}</div></SideFact>
        <SideFact label="Saved">{sayDateAndHour(new Date(memory.since))}</SideFact>
        <SideFact label="Visible to">
          {sayReaders(memory)}
          {readers.who !== "everyone" && <div className="text-muted-foreground">Administrators can also read it.{readers.persona && " Assistants of people with your persona can also use it."}</div>}
        </SideFact>
      </div>
    </Part>
  );
}

/** A memory about a table reaches more people than its owner may expect. */
function NotOnlyYou({ memory: { readers, tables } }: { memory: MemoryDetail }) {
  if (!readers.persona) return null;
  const one = tables.length === 1;
  return <Note><b>Shared with your persona.</b> This memory is about {one ? tables[0]!.name : plural(tables.length, "table")}. Assistants of people with the same persona can also use it when they work with {one ? "that table" : "one of them"}.</Note>;
}

/** One memory: what it says, how it stands, and correcting, forgetting or deleting it. */
export function MemoryPage({ id, currentPath, onNavigate }: KnowledgePageProps & { id: string }) {
  const { data: memory, error, refetch } = useMemoryRecord(id);
  const list = listOf(MEMORY_PATH, currentPath);
  const actions = useMemoryActions(() => onNavigate(list, { replace: true }));
  const shared = { up: upTo(onNavigate, "Memory", list), word: "memory", load: loadOf(memory !== undefined, error), onAgain: () => void refetch(), gone: GONE };
  if (!memory) return <ThingPage {...shared} name="" />;
  const menu = memoryMenu(memory, actions);
  return (
    <>
      <ThingPage
        {...shared}
        name={NAME}
        line={<><span>Saved {sayDateAndHour(new Date(memory.since))}</span><span>{KIND[memory.kind].word}</span></>}
        actions={<ActionMenu label="More actions" groups={[[{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(memoryPath(memory.id))) }], menu.actions]} destructive={menu.destructive} />}
        first={<><Part title="Memory" quiet><MarkdownRenderer content={memory.text} bare /></Part><NotOnlyYou memory={memory} /></>}
        top={<><Part title={<Status word={STATUS[memory.status].word} />}>{whatItMeans(memory, onNavigate)}<ChangedByAdministrator changed={memory.changed} /><Buttons memory={memory} actions={actions} /></Part><AlsoInsight memory={memory} onNavigate={onNavigate} /></>}
        main={memory.tables.length > 0 && (
          <Part title="Related tables">
            <Few items={memory.tables}>{(shown) => <Lines label="Tables">{shown.map((t) => <li key={t.reference}><RefLink reference={t.reference} name={t.name} kind="table" onNavigate={onNavigate} /></li>)}</Lines>}</Few>
          </Part>
        )}
        side={<AboutMemory memory={memory} />}
      />
      {actions.dialogs}
    </>
  );
}
