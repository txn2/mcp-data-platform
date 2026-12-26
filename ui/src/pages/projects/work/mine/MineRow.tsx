import { useState } from "react";
import { FolderKanban, Undo2 } from "lucide-react";

import type { WorkItem } from "@/api/portal/hooks/work";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu } from "@/components/ui/action-menu";
import { Refused } from "@/components/ui/board-parts";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { actions, toProject, toWork, type Navigate } from "../../words";
import { StateMenu } from "../StateMenu";
import type { Desk } from "../useDesk";
import { capital, outcomeWord, sayDue, short } from "../workWords";

const LINK = "inline-flex min-h-6 max-w-full items-center rounded-sm outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11";
const LONG_REASON = 150;

function reasonOf(x: WorkItem): string {
  if (x.blocked_by) return `Waits for ${x.blocked_by.reference}, “${short(x.blocked_by.title)}”`;
  const why = x.blocked_reason ?? "";
  if (!why) return "What it waited for was deleted";
  return /^wait(s|ing)? (for|on)\b/i.test(why) ? why : `Waits for: ${why}`;
}

function Reason({ item }: { item: WorkItem }) {
  const [all, setAll] = useState(false);
  const text = reasonOf(item);
  return (
    <>
      <p className={cn("text-xs wrap-anywhere text-warn", !all && "line-clamp-2")}>{text}</p>
      {text.length > LONG_REASON && <Button type="button" variant="link" className="-ml-1 px-1 text-xs" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </>
  );
}

function Day({ item: x }: { item: WorkItem }) {
  if (x.state === "closed") return <span className="text-muted-foreground">{outcomeWord(x.outcome)} <When at={x.state_at} /></span>;
  return <span className={x.late ? "font-medium text-destructive" : "text-muted-foreground"}>{capital(sayDue(x))}</span>;
}

function RowMenu({ item: x, write, desk, onNavigate }: { item: WorkItem; write: boolean; desk: Desk; onNavigate: Navigate }) {
  const closed = x.state === "closed";
  return (
    <ActionMenu
      label={`More for ${short(x.title)}`}
      groups={[
        actions(closed && write && { id: "again", label: "Open it again", hint: "It goes to To Do", icon: Undo2, onSelect: () => void desk.go(x, "todo") }),
        desk.menu(x).filter((a) => !(closed && ["due", "who"].includes(a.id))),
        [{ id: "board", label: "Show it on the board", hint: `In “${short(x.project_name, 40)}”`, icon: FolderKanban, onSelect: () => onNavigate(toProject(x.project, `/work?q=${encodeURIComponent(x.reference)}`)) }],
      ]}
    />
  );
}

/** One of the reader's own work items, with the project it is in. */
export function MineRow({ item: x, can, archived, desk, find, grouped, onNavigate }: {
  item: WorkItem;
  can: boolean;
  /** Its project is archived. */
  archived: boolean;
  desk: Desk;
  find: string;
  /** Its project stands above it already. */
  grouped: boolean;
  onNavigate: Navigate;
}) {
  const phone = useIsMobile();
  const to = toWork(x.project, x.reference);
  const write = can && !x.archived_at;
  const state = <StateMenu item={x} can={write} busy={desk.isMoving(x.id)} word onState={(s) => void desk.go(x, s)} />;
  const day = <Day item={x} />;
  const menu = <RowMenu item={x} write={write} desk={desk} onNavigate={onNavigate} />;
  return (
    <li data-item={x.id} className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t py-1.5">
      <div className="flex min-w-0 items-start gap-2">
        {!phone && <span className="flex w-26 shrink-0">{state}</span>}
        <div className="min-w-0 flex-1 pt-1">
          <a href={inBase(to)} data-focus={`open-${x.id}`} onClick={openHere(() => onNavigate(to))} className={cn(LINK, "line-clamp-3 wrap-anywhere max-md:flex")}><span><Marked text={x.title} find={find} /></span></a>
          <p className="flex flex-wrap items-center gap-x-1 text-xs text-muted-foreground">
            <span className="mr-1"><Marked text={x.reference} find={find} /></span>
            {!grouped && <a href={inBase(toProject(x.project))} title={x.project_name} onClick={openHere(() => onNavigate(toProject(x.project)))} className={cn(LINK, "font-semibold")}><span className="truncate">{short(x.project_name, 48)}</span></a>}
            {!grouped && <span aria-hidden>›</span>}
            <span title={x.epic_title}>{short(x.epic_title, 48)}</span>
            {archived && <span className="ml-1 rounded-sm bg-muted px-1.5 font-medium">Archived project</span>}
          </p>
          {x.state === "blocked" && <Reason item={x} />}
          {!can && <p className="text-xs text-muted-foreground">You no longer have permission to edit this project. Ask a Lead to give it to someone else.</p>}
        </div>
        {!phone && <span className="flex shrink-0 items-center gap-1">{day}{menu}</span>}
      </div>
      {phone && <div className="flex items-center gap-1">{state}<span className="ml-auto">{day}</span>{menu}</div>}
      <Refused item={x.id} refusal={desk.refused[x.id]} onOk={() => { desk.dismiss(x.id); document.querySelector<HTMLElement>(`[data-focus="open-${CSS.escape(x.id)}"]`)?.focus(); }} />
    </li>
  );
}
