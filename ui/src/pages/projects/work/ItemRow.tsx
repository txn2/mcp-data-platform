import type { WorkItem } from "@/api/portal/hooks/work";
import { useName } from "@/api/portal/hooks/names";
import { Marked } from "@/components/patterns/Marked";
import { sayShown } from "@/components/attributes/workAttributes";
import { ActionMenu } from "@/components/ui/action-menu";
import { Refused } from "@/components/ui/board-parts";
import type { ListColumn } from "@/components/ui/list-columns";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { toWork, type Navigate } from "../words";
import { StateMenu } from "./StateMenu";
import type { Desk } from "./useDesk";
import { useMe } from "./usePeople";
import { capital, outcomeWord, sayWait, sayDue, short, stateOf } from "./workWords";

export type RowColumn = ListColumn<WorkItem>;

export interface ItemRowProps {
  item: WorkItem;
  /** The attributes that lists show. */
  columns?: RowColumn[];
  can: boolean;
  desk: Desk;
  /** Words to mark in it. */
  find?: string;
  /** Who does it stands in the second line: there is less room, or it is the reader. */
  tight?: boolean;
  /** Said after its number, in place of who does it: the project, in a list over several. */
  about?: string;
  onNavigate: Navigate;
}

function When({ item, className }: { item: WorkItem; className?: string }) {
  const said = item.state === "closed" ? outcomeWord(item.outcome) : capital(sayDue(item));
  return said ? <span className={cn(item.late ? "font-medium text-destructive" : "text-muted-foreground", className)}>{said}</span> : null;
}

function useWho({ assignee }: WorkItem): string {
  const name = useName(assignee);
  const me = useMe();
  if (!assignee) return "Unassigned";
  return assignee.toLowerCase() === me ? "You" : name || assignee;
}

/** The most attributes with a column of their own. The others stand in the second line. */
const COLUMNS = 3;
const COLUMN = "w-24 shrink-0 truncate text-xs max-xl:hidden";
const NONE: RowColumn[] = [];

/** The names of the columns, where the rows below have some of attributes. */
export function RowHead({ columns, menu }: { columns: RowColumn[]; /** Each row ends with a menu. */ menu: boolean }) {
  if (columns.length === 0) return null;
  return (
    <div aria-hidden className="flex items-center gap-2 pt-1.5 text-xs text-muted-foreground max-xl:hidden">
      <span className="w-26 shrink-0 pl-2">Status</span>
      <span className="min-w-0 flex-1">Work item</span>
      <span className="w-38 shrink-0">Assignee</span>
      {columns.slice(0, COLUMNS).map((c) => <span key={c.id} className={COLUMN}>{c.label}</span>)}
      <span className="w-32 shrink-0 text-right">Due</span>
      {menu && <span className="w-control shrink-0" />}
    </div>
  );
}

const Cell = ({ column, item }: { column: RowColumn; item: WorkItem }) => {
  const said = item.shown?.some((a) => a.filter === column.id && a.values.length > 0) ? column.text(item) : "";
  return <span className={COLUMN} title={said || undefined}>{said && <><span className="sr-only">{column.label}: </span>{said}</>}</span>;
};

/** The line under its title: its number, and what has no column where there is less room. */
function Second({ item: x, columns, middle, find, tight }: { item: WorkItem; columns: RowColumn[]; middle: string; find: string; tight: boolean }) {
  const [narrow, wide] = [sayShown(columns, x), sayShown(columns.slice(COLUMNS), x)];
  return (
    <p className="text-xs wrap-anywhere text-muted-foreground">
      <Marked text={x.reference} find={find} />
      <span className="md:hidden"> · {stateOf(x.state).title}</span>
      <span className={tight ? "" : "md:hidden"}> · {middle}</span>
      {x.state === "blocked" && ` · ${short(sayWait(x), 120)}`}
      {x.assignee_off_team && <span className="text-warn"> · not on the team</span>}
      <When item={x} className="font-normal before:mx-1 before:text-muted-foreground before:content-['·'] md:hidden" />
      {narrow && <span className="xl:hidden"> · {narrow}</span>}
      {wide && <span className="max-xl:hidden"> · {wide}</span>}
    </p>
  );
}

/** One work item in a list. Its state, person and day are changed where it stands. */
export function ItemRow({ item: x, columns = NONE, can, desk, find = "", tight = false, about, onNavigate }: ItemRowProps) {
  const who = useWho(x);
  const to = toWork(x.project, x.reference);
  const middle = about ?? who;
  return (
    <li data-item={x.id} className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t py-1 first:border-t-0">
      <div className="flex min-w-0 items-center gap-2 max-md:gap-1">
        <span className="flex w-26 shrink-0 max-md:w-11"><StateMenu item={x} can={can} busy={desk.isMoving(x.id)} onState={(state) => void desk.go(x, state)} /></span>
        <div className="min-w-0 flex-1 py-1">
          <a href={inBase(to)} data-focus={`open-${x.id}`} onClick={openHere(() => onNavigate(to))} className="flex w-fit max-w-full items-center rounded-sm outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">
            <span className="line-clamp-3 wrap-anywhere"><Marked text={x.title} find={find} /></span>
          </a>
          <Second item={x} columns={columns} middle={middle} find={find} tight={tight} />
        </div>
        {!tight && <span className="w-38 shrink-0 truncate text-xs text-muted-foreground max-md:hidden">{middle}</span>}
        {columns.slice(0, COLUMNS).map((c) => <Cell key={c.id} column={c} item={x} />)}
        <When item={x} className="shrink-0 text-right text-xs max-md:hidden md:w-32" />
        {can && <ActionMenu label={`More actions for ${short(x.title)}`} groups={[[...desk.menu(x)], desk.states(x)]} />}
      </div>
      <Refused item={x.id} refusal={desk.refused[x.id]} onOk={() => { desk.dismiss(x.id); document.querySelector<HTMLElement>(`[data-focus="open-${CSS.escape(x.id)}"]`)?.focus(); }} />
    </li>
  );
}
