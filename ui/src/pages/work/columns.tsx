import type { ReactNode } from "react";
import { CalendarDays, CircleUserRound } from "lucide-react";

import type { WorkItem } from "@/api/portal/hooks/work";
import { LoggedFigure } from "@/components/logs/Figures";
import { Marked } from "@/components/patterns/Marked";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { toProject, toWork, type Navigate } from "../projects/words";
import { StateMenu } from "../projects/work/StateMenu";
import type { Desk } from "../projects/work/useDesk";
import { capital, outcomeWord, sayDue, short } from "../projects/work/workWords";
import type { WorkPart } from "./address";
import { NOBODY } from "./groups";

// The columns of the Work page. Each is one entry of COLUMNS: its heading, how
// wide it is, what the list is ordered by when it is pressed, and what it
// draws for an item. A phone draws the same cells under each other.

export interface CellProps {
  item: WorkItem;
  /** The reader may change it. */
  can: boolean;
  /** Its project is archived. */
  shelved: boolean;
  desk: Desk;
  /** Words to mark in it. */
  find: string;
  onNavigate: Navigate;
}

export interface WorkColumn {
  id: string;
  label: string;
  /** A column of a CSS grid. */
  width: string;
  /** The same where there is less room. */
  tight?: string;
  /** The order the list has when its heading is pressed. */
  sort?: string;
  /** Pressed first, it starts with the last: the newest. */
  lastFirst?: boolean;
  /** Where it is, when that is not everywhere. */
  parts?: WorkPart[];
  /** Only where one of the items has something to show in it. */
  asks?: (item: WorkItem) => boolean;
  /** Left out where there is less room. */
  spare?: boolean;
  /** Drawn on a phone all the same, where the cells are under each other. */
  stacks?: boolean;
  Cell: (props: CellProps) => ReactNode;
}

const LINK = "rounded-sm outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring";
/** A fact that is changed where it stands. */
const FACT = "-ml-1.5 h-auto min-h-control max-w-full justify-start px-1.5 py-1 text-left font-normal whitespace-normal";
const DAY = 86_400_000;

function sayBlocked({ blocked_by: by, blocked_reason: why = "" }: WorkItem): string {
  if (by) return `Blocked by ${by.reference}, “${short(by.title)}”`;
  if (!why) return "Blocked: the blocking item was deleted";
  return /^(blocked|wait(s|ing)?)\b/i.test(why) ? why : `Blocked: ${why}`;
}

/** "since today", "for 9 days" */
function sayHowLong({ state_at: at }: WorkItem): string {
  const days = Math.floor((Date.now() - new Date(at).getTime()) / DAY);
  return days < 1 ? "since today" : `for ${plural(days, "day")}`;
}

function Title({ item: x, shelved, find, onNavigate }: CellProps) {
  const to = toWork(x.project, x.reference);
  return (
    <div className="min-w-0 md:pt-1.5">
      <a href={inBase(to)} data-focus={`open-${x.id}`} onClick={openHere(() => onNavigate(to))} className={cn(LINK, "flex min-h-6 w-fit items-center font-medium max-md:min-h-11")}><span className="line-clamp-3 wrap-anywhere"><Marked text={x.title} find={find} /></span></a>
      <p className="text-xs wrap-anywhere text-muted-foreground">
        <span className="mr-2"><Marked text={x.reference} find={find} /></span>
        <a href={inBase(toProject(x.project))} title={x.project_name} onClick={openHere(() => onNavigate(toProject(x.project)))} className={cn(LINK, "font-medium")}><Marked text={short(x.project_name, 48)} find={find} /></a>
        <span aria-hidden> › </span>
        <span title={x.epic_title}>{short(x.epic_title, 48)}</span>
        {shelved && <span className="ml-2 rounded-sm bg-muted px-1.5 font-medium">Archived project</span>}
      </p>
      {x.state === "blocked" && <p className="text-xs wrap-anywhere text-warn">{sayBlocked(x)} · {sayHowLong(x)}</p>}
    </div>
  );
}

function Assignee({ item: x, can, desk }: CellProps) {
  const who = (
    <>
      {x.assignee ? <Person email={x.assignee} /> : <span className="flex items-center gap-1.75 text-muted-foreground"><CircleUserRound aria-hidden className="size-5" />{NOBODY}</span>}
      {x.assignee_off_team && <span className="text-xs text-warn">not on the team</span>}
    </>
  );
  if (!can) return <span className="grid min-w-0 py-1">{who}</span>;
  return <Button type="button" variant="ghost" aria-haspopup="dialog" className={cn(FACT, "flex-wrap gap-x-1.5 gap-y-0")} onClick={() => desk.open("who", x)}><span className="sr-only">Assignee of {short(x.title)}:</span>{" "}{who}</Button>;
}

function Due({ item: x, can, desk }: CellProps) {
  if (x.state === "closed") return <span className="block py-1.5 text-muted-foreground">{outcomeWord(x.outcome)} <When at={x.state_at} /></span>;
  const day = <span className={x.late ? "font-medium text-destructive" : x.due ? "" : "text-muted-foreground"}>{x.due ? capital(sayDue(x)) : "No due date"}</span>;
  if (!can) return <span className="block py-1.5">{day}</span>;
  return <Button type="button" variant="ghost" aria-haspopup="dialog" className={FACT} onClick={() => desk.open("due", x)}><CalendarDays aria-hidden className="size-3.5 text-muted-foreground md:hidden" /><span className="sr-only">Due date of {short(x.title)}:</span>{" "}{day}</Button>;
}

export const COLUMNS: WorkColumn[] = [
  { id: "state", label: "Status", width: "7.25rem", sort: "state", Cell: ({ item, can, desk }) => <StateMenu item={item} can={can} busy={desk.isMoving(item.id)} word onState={(state) => void desk.go(item, state)} /> },
  { id: "title", label: "Work item", width: "minmax(0,1fr)", sort: "title", Cell: Title },
  { id: "person", label: "Person", width: "10.5rem", tight: "8.5rem", sort: "person", parts: ["all-work"], Cell: Assignee },
  { id: "due", label: "Due", width: "9.5rem", tight: "7.5rem", sort: "due", Cell: Due },
  { id: "logged", label: "Logged", width: "8.5rem", spare: true, stacks: true, asks: ({ logged = [] }) => logged.length > 0, Cell: ({ item }) => <LoggedFigure logged={item.logged} className="py-1.5" /> },
  { id: "changed", label: "Changed", width: "6.5rem", sort: "changed", lastFirst: true, spare: true, Cell: ({ item }) => <span className="block py-1.5 text-muted-foreground"><When at={item.updated_at} /></span> },
];

export const columnsOf = (part: WorkPart, items: WorkItem[] = []) => COLUMNS.filter((c) => (!c.parts || c.parts.includes(part)) && (!c.asks || items.some(c.asks)));
