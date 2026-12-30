import { useState } from "react";
import { Copy, Link, Pencil, SquareKanban } from "lucide-react";

import type { Board, Epic } from "@/api/portal/hooks/work";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { copyLink, copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { LogButton } from "../../logs/LogButton";
import { LoggedCard } from "../../logs/LoggedCard";
import { ofEpic } from "../../logs/targets";
import { actions, toProject, toWork, type May, type Navigate } from "../../words";
import { NewEpicSheet } from "../NewEpicSheet";
import { NewItemSheet } from "../NewItemSheet";
import { useDesk } from "../useDesk";
import { isShut } from "../workWords";
import { EndEpicSheet } from "./EndEpicSheet";
import { AtRisk, EpicWork } from "./EpicWork";
import { Facts, FactSheet, isLate, type FactOf } from "./EpicFacts";
import { ItemStory } from "./ItemStory";
import { News } from "./News";
import { LateTag, OnlyRead, Tag, ThingBody, ThingHead } from "./ThingHead";
import { useEpicChange } from "./useEpicChange";
import { Written } from "./Written";

type Opened = "end" | "ongoing" | "item" | FactOf | null;

const TEAM_WORD = { closed: "Closed", archived: "Archived" } as const;

/** One epic: whether it will be ready, what it is for, and the work in it (#3321). */
export function EpicPage({ epic: e, board, whole, onWhole, may, onNavigate }: { epic: Epic; board: Board; whole: boolean; onWhole: (whole: boolean) => void; may: May; onNavigate: Navigate }) {
  const [editing, setEditing] = useState(false);
  const [opened, setOpened] = useState<Opened>(null);
  const can = may.write;
  const desk = useDesk({ mayWrite: () => can, mayArchive: () => may.lead, epics: board.epics });

  const menu = [actions(
    { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(toWork(e.project, e.reference))) },
    { id: "number", label: `Copy ${e.reference}`, icon: Copy, onSelect: () => copyText(e.reference, "The number", `${e.reference} copied`) },
    { id: "board", label: "Show on board", icon: SquareKanban, onSelect: () => onNavigate(toProject(e.project, `/work?epic=${encodeURIComponent(e.id)}`)) },
    can && { id: "edit", label: "Edit name and description", icon: Pencil, onSelect: () => setEditing(true) },
  )];
  return (
    <>
      <ThingHead
        project={e.project}
        reference={e.reference}
        title={e.title}
        tags={<Tags epic={e} />}
        onNavigate={onNavigate}
        actions={<><LogButton on={ofEpic(e)} project={e.project} />{can && <End epic={e} onEnd={() => setOpened("end")} />}<ActionMenu label="More actions for this epic" groups={menu} /></>}
      />
      <News told={{ id: e.id, epic: true, epics: board.epics }} history={e.history} />
      {isShut(e) && e.counts.open > 0 && <StillOpen epic={e} />}
      <ThingBody facts={<Facts epic={e} can={can} onOpen={setOpened} onNavigate={onNavigate} />}>
        <AtRisk epic={e} items={board.items} onNavigate={onNavigate} />
        <Written thing={e} can={can} editing={editing && can} onEditing={setEditing} onNavigate={onNavigate} />
        <EpicWork epic={e} board={board} whole={whole} onWhole={onWhole} can={can} desk={desk} onNew={() => setOpened("item")} onNavigate={onNavigate} />
        <LoggedCard kind="epic" id={e.id} onNavigate={onNavigate} />
        <ItemStory id={e.id} project={e.project} reference={e.reference} epic history={e.history} epics={board.epics} writes={can} onNavigate={onNavigate} />
      </ThingBody>
      <OnlyRead may={may} />
      {desk.sheets}
      {opened && <Sheets opened={opened} epic={e} board={board} onOpen={setOpened} />}
    </>
  );
}

function Sheets({ opened, epic: e, board, onOpen }: { opened: NonNullable<Opened>; epic: Epic; board: Board; onOpen: (what: Opened) => void }) {
  const close = () => onOpen(null);
  switch (opened) {
    case "end": return <EndEpicSheet epic={e} epics={board.epics} onNew={() => onOpen("ongoing")} onClose={close} />;
    case "ongoing": return <NewEpicSheet project={e.project} ongoing said=". You can now archive the other epic" onClose={close} />;
    case "item": return <NewItemSheet project={e.project} epics={board.epics} start={{ epic: e.id }} onClose={close} />;
    default: return <FactSheet what={opened} epic={e} board={board} onClose={close} />;
  }
}

const Tags = ({ epic: e }: { epic: Epic }) => <><Tag>Epic</Tag>{isShut(e) && <Tag>{TEAM_WORD[e.status as "closed"]}</Tag>}{isLate(e) && <LateTag />}</>;

/** Ends an epic, or opens it again. */
function End({ epic: e, onEnd }: { epic: Epic; onEnd: () => void }) {
  const change = useEpicChange(e);
  const words = e.perpetual ? { end: "Archive…", again: "Reactivate", status: "active" as const, said: "Epic reactivated" } : { end: "Close…", again: "Reopen", status: "open" as const, said: "Epic reopened" };
  if (!isShut(e)) return <Button type="button" variant="outline" onClick={onEnd}>{words.end}</Button>;
  const again = () => void change.setStatus(words.status, words.said).catch((error: unknown) => toast({ text: `The epic could not be reopened. ${change.why(error)}` }));
  return <Button type="button" variant="outline" busy={change.busy && "Saving…"} onClick={again}>{words.again}</Button>;
}

function StillOpen({ epic: { perpetual, counts: { open } } }: { epic: Epic }) {
  if (perpetual) return <Note>Its {plural(open, "open item")} {open === 1 ? "stays" : "stay"} on the board. New work items cannot be added.</Note>;
  return <Note>{plural(open, "item")} {open === 1 ? "is" : "are"} open in this closed epic. Reopen the epic, or move {open === 1 ? "the item" : "the items"} to another epic.</Note>;
}
