import { useState } from "react";
import { Archive, ChevronDown, ChevronRight, TriangleAlert } from "lucide-react";

import { useAttributeGroups } from "@/api/portal/hooks/attributes";
import { useName } from "@/api/portal/hooks/names";
import type { Board, Epic, WorkItem } from "@/api/portal/hooks/work";
import { columnsInUse } from "@/components/attributes/workAttributes";
import { LoggedFigure } from "@/components/logs/Figures";
import { budgetIn } from "@/components/logs/logWords";
import { Button, IconButton } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { CheckField } from "@/components/ui/choice-field";
import { openHere } from "@/components/ui/list-name";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { inBase } from "@/lib/inApp";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { toWork, type Navigate } from "../words";
import { anyLogged, ItemRow, RowHead, type RowColumn } from "./ItemRow";
import type { Desk } from "./useDesk";
import { byDay, EPIC_ORDERS, isShut, orderEpics, sayDay, sayRisk, short, today, type EpicOrder, type Grouping } from "./workWords";

const FEW_EPICS = 3;
const FIRST = 5;
const MORE = 50;
const FLAT = 50;

/** "Show 50 more. 120 are left" */
export const ShowMore = ({ left, onMore }: { left: number; onMore: () => void }) =>
  left > 0 ? <Button type="button" variant="link" className="self-start justify-self-start" onClick={onMore}>Show {Math.min(MORE, left)} more{left > MORE && ` (${sayCount(left)} remaining)`}</Button> : null;

interface ListLook {
  group: Grouping;
  order: EpicOrder;
  closedEpics: boolean;
}

export interface WorkListProps {
  board: Board;
  /** What the filters leave. */
  items: WorkItem[];
  filtered: boolean;
  find: string;
  desk: Desk;
  look: ListLook;
  onLook: (keys: Record<string, string>) => void;
  onArchiveClosed: () => void;
  onNavigate: Navigate;
}

/** The work of a project epic by epic, or all of it by day (#3319). */
export function WorkList(given: WorkListProps) {
  const { board, onArchiveClosed } = given;
  const props = { ...given, logs: anyLogged(board.items), columns: columnsInUse(useAttributeGroups("work_item").data, board.items) };
  const archives = board.can_archive && (board.closed_hidden > 0 || board.items.some((x) => x.state === "closed"));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {props.look.group === "none" ? <Flat {...props} /> : <ByEpic {...props} />}
      {archives && <Button type="button" variant="link" className="self-start justify-self-start" onClick={onArchiveClosed}><Archive aria-hidden />Archive closed items…</Button>}
    </div>
  );
}

type Shown = WorkListProps & { /** The attributes that lists show. */ columns: RowColumn[]; logs: boolean };

/** How much there is, and how it is put together. */
function Head({ count, look, onLook, children }: { count: string; children?: React.ReactNode } & Pick<WorkListProps, "look" | "onLook">) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <p role="status" className="mr-auto font-semibold text-soft-foreground">{count}</p>
      {children}
      <Choose label="Group" value={look.group} options={[["epic", "By epic"], ["none", "No grouping"]]} onChange={(v) => onLook({ group: v === "none" ? v : "" })} />
      {look.group !== "none" && <Choose label="Sort epics" value={look.order} options={Object.entries(EPIC_ORDERS)} onChange={(v) => onLook({ order: v === "due" ? "" : v })} />}
    </div>
  );
}

function ByEpic(props: Shown) {
  const { board, items, filtered, look, onLook } = props;
  const shut = board.epics.filter(isShut).length;
  const withWork = new Set(items.map((x) => x.epic));
  const epics = orderEpics(board.epics.filter((e) => (filtered ? withWork.has(e.id) : look.closedEpics || !isShut(e))), look.order);
  // Few epics show their work at once. With more, or a filter gone again, it is
  // the reader's choice, kept while the page is open.
  const [folds, setFolds] = useState<Record<string, boolean>>({});
  const opened = filtered || board.epics.length - shut <= FEW_EPICS;
  const isOpen = (e: Epic) => folds[e.id] ?? opened;
  const all = epics.every(isOpen);
  return (
    <>
      <Head count={plural(epics.length, "epic")} look={look} onLook={onLook}>
        {epics.length > 1 && !filtered && <Button type="button" variant="link" className="max-md:hidden" onClick={() => setFolds(Object.fromEntries(epics.map((e) => [e.id, !all])))}>{all ? "Collapse all" : "Expand all"}</Button>}
      </Head>
      {epics.map((e) => <EpicCard key={e.id} epic={e} open={isOpen(e)} onFlip={() => setFolds({ ...folds, [e.id]: !isOpen(e) })} {...props} />)}
      {!filtered && shut > 0 && <CheckField label={`Show closed and archived epics (${sayCount(shut)})`} value={look.closedEpics} onChange={(on) => onLook({ epics: on ? "all" : "" })} />}
    </>
  );
}

function Choose({ label, value, options, onChange }: { label: string; value: string; options: [string, string][]; onChange: (value: string) => void }) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger aria-label={label} className="w-auto"><SelectValue /></SelectTrigger>
      <SelectContent align="end">{options.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}</SelectContent>
    </Select>
  );
}

function Flat({ board, items, columns, logs, find, desk, look, onLook, onNavigate }: Shown) {
  const [n, setN] = useState(FLAT);
  return (
    <>
      <Head count={plural(items.length, "work item")} look={look} onLook={onLook} />
      <Card className="gap-0 px-3 py-1">
        <RowHead columns={columns} logs={logs} menu={board.can_write} />
        <ul className="grid grid-cols-[minmax(0,1fr)]">{[...items].sort(byDay).slice(0, n).map((x) => <ItemRow key={x.id} item={x} columns={columns} logs={logs} can={board.can_write} desk={desk} find={find} onNavigate={onNavigate} />)}</ul>
        <ShowMore left={items.length - n} onMore={() => setN(n + MORE)} />
      </Card>
    </>
  );
}

function EpicCard({ epic: e, open, onFlip, board, items, columns, logs, find, desk, onNavigate }: Shown & { epic: Epic; open: boolean; onFlip: () => void }) {
  const [n, setN] = useState(FIRST);
  const mine = items.filter((x) => x.epic === e.id).sort(byDay);
  const risk = isShut(e) ? "" : sayRisk(e);
  const to = toWork(e.project, e.reference);
  const Fold = open ? ChevronDown : ChevronRight;
  return (
    <Card className="gap-0 px-2 py-2" role="region" aria-label={e.title}>
      <div className="flex items-start gap-1.5">
        <IconButton label={`${open ? "Hide" : "Show"} work items in ${short(e.title)}`} aria-expanded={open} onClick={onFlip}><Fold aria-hidden /></IconButton>
        <div className="flex min-w-0 flex-1 gap-x-3 gap-y-1 pt-0.5 max-md:flex-col md:items-center">
          <div className="min-w-0 flex-1">
            <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className="flex w-fit max-w-full items-center rounded-sm font-medium outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11"><span className="line-clamp-2 wrap-anywhere">{e.title}</span></a>
            <EpicLine epic={e} />
          </div>
          <EpicFigure epic={e} asks={board.epics.some((x) => budgetIn(x.logged))} />
          <EpicProgress epic={e} />
        </div>
      </div>
      {risk && <p className="flex gap-1.5 px-1 py-1 text-destructive md:pl-2.5"><TriangleAlert aria-hidden className="mt-0.5 size-3.5 shrink-0" /><span>{risk}.</span></p>}
      {open && (mine.length > 0
        ? <><div className="mt-1 border-t md:ml-7"><RowHead columns={columns} logs={logs} menu={board.can_write} /><ul className="grid grid-cols-[minmax(0,1fr)]">{mine.slice(0, n).map((x) => <ItemRow key={x.id} item={x} columns={columns} logs={logs} can={board.can_write} desk={desk} find={find} onNavigate={onNavigate} />)}</ul></div><div className="md:ml-7"><ShowMore left={mine.length - n} onMore={() => setN(n + MORE)} /></div></>
        : <p className="py-2 text-muted-foreground md:pl-10">{e.counts.total > 0 ? "No work items of this epic are on the board. Open the epic to see all of them." : "No work items yet."}</p>)}
    </Card>
  );
}

/** What is logged on the epic, against its budget. One without says so where others have one. */
function EpicFigure({ epic: { logged = [] }, asks }: { epic: Epic; asks: boolean }) {
  if (logged.length === 0 && !asks) return null;
  return (
    <span className="grid w-full shrink-0 md:w-56">
      <LoggedFigure logged={logged} />
      {asks && !budgetIn(logged) && <span className="text-xs text-muted-foreground">No budget</span>}
    </span>
  );
}

/** "Due Jan 18, 2027 · Jordan Lee" */
function EpicLine({ epic: e }: { epic: Epic }) {
  const owner = useName(e.owner) || e.owner;
  const late = !isShut(e) && Boolean(e.due) && e.due! < today();
  const when = e.perpetual ? "Ongoing" : e.due ? `${isShut(e) || late ? "Was due" : "Due"} ${sayDay(e.due)}` : "No due date";
  return <p className="text-xs wrap-anywhere text-muted-foreground"><span className={cn(late && "font-medium text-destructive")}>{when}</span> · {owner || "No owner"}</p>;
}

/** How far it is. An ongoing one has no end to count towards. */
export function EpicProgress({ epic: e, wide = false }: { epic: Epic; wide?: boolean }) {
  const { total, open, closed, closed_lately } = e.counts;
  if (isShut(e) && !wide) return <span className="self-start rounded-sm bg-muted px-1.5 text-xs font-medium">{e.status === "archived" ? "Archived" : "Closed"}</span>;
  if (total === 0) return <span className="text-xs text-muted-foreground">No work items yet</span>;
  if (e.perpetual) return <span className="text-xs text-muted-foreground">{plural(open, "item")} open, {sayCount(closed_lately)} closed in the last 14 days</span>;
  const part = Math.round((closed / total) * 100);
  const said = <><b className={wide ? "" : "font-normal"}>{sayCount(closed)} of {sayCount(total)}</b> closed</>;
  return (
    <span className={cn("grid shrink-0 gap-1", wide ? "w-full" : "w-28 md:text-right")}>
      {wide ? <span>{said}, {part}%</span> : <span className="text-xs text-muted-foreground">{said}</span>}
      <span role="img" aria-label={`${part} percent closed`} className="block h-1 overflow-hidden rounded-full bg-muted"><span className="block h-full bg-ok" style={{ width: `${part}%` }} /></span>
    </span>
  );
}
