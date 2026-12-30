import type { CSSProperties } from "react";
import { FolderKanban, Lock, Undo2 } from "lucide-react";

import type { WorkItem } from "@/api/portal/hooks/work";
import { ActionMenu } from "@/components/ui/action-menu";
import { Refused } from "@/components/ui/board-parts";
import { Button } from "@/components/ui/button";
import { Tick } from "@/components/ui/list-rows";
import type { ListState } from "@/lib/list";
import { cn } from "@/lib/utils";
import { actions, toProject, type Navigate } from "../projects/words";
import type { Desk } from "../projects/work/useDesk";
import { short } from "../projects/work/workWords";
import type { CellProps, WorkColumn } from "./columns";

const TICK = "2rem";
const MENU = "2.25rem";
/** The width of the list from which a column that can be spared is shown. */
const LINE = "grid grid-cols-(--narrow) items-start gap-x-3 @min-[1000px]:grid-cols-(--wide)";
const SPARE = "@max-[1000px]:hidden";

/** The columns of the grid, with and without the ones that can be spared. */
export function gridOf(columns: WorkColumn[]): CSSProperties {
  const of = (widths: string[]) => [TICK, ...widths, MENU].join(" ");
  return { "--wide": of(columns.map((c) => c.width)), "--narrow": of(columns.filter((c) => !c.spare).map((c) => c.tight ?? c.width)) } as CSSProperties;
}

/** The headings, each of which orders the list. */
export function Headings({ columns, sort, count, checked, some, onAll, onSort }: {
  columns: WorkColumn[];
  sort: ListState["sort"];
  /** How many of the shown items can be chosen. */
  count: number;
  checked: boolean;
  some: boolean;
  onAll: () => void;
  onSort: (sort: NonNullable<ListState["sort"]>) => void;
}) {
  return (
    <div role="group" aria-label="Sort" className={cn(LINE, "items-center border-b px-3 py-1 text-xs text-muted-foreground")}>
      {count > 0 ? <Tick label={`Select all ${count}`} checked={checked} some={some} onPick={onAll} className="h-7" /> : <span />}
      {columns.map((c) => <Heading key={c.id} column={c} sort={sort} onSort={onSort} />)}
    </div>
  );
}

const ORDERS = { asc: { said: "ascending", mark: "↑" }, desc: { said: "descending", mark: "↓" } };

function Heading({ column: { label, sort: key, lastFirst, spare }, sort, onSort }: { column: WorkColumn; sort: ListState["sort"]; onSort: (sort: NonNullable<ListState["sort"]>) => void }) {
  const className = spare ? SPARE : undefined;
  if (!key) return <span className={className}>{label}</span>;
  const now = sort?.key === key ? sort.dir : undefined;
  const [first, other] = lastFirst ? (["desc", "asc"] as const) : (["asc", "desc"] as const);
  const next = now === first ? other : first;
  return (
    <span className={className}>
      <Button type="button" variant="ghost" aria-pressed={now !== undefined} aria-label={`Sort by ${label}${now ? `, ${ORDERS[now].said}` : ""}`} className="-ml-1.5 h-7 px-1.5 text-xs font-normal text-muted-foreground aria-pressed:font-semibold aria-pressed:text-foreground" onClick={() => onSort({ key, dir: next })}>
        {label}{now && <span aria-hidden>{ORDERS[now].mark}</span>}
      </Button>
    </span>
  );
}

function RowMenu({ item: x, can, desk, onNavigate }: Pick<CellProps, "item" | "can" | "desk" | "onNavigate">) {
  const closed = x.state === "closed";
  return (
    <ActionMenu
      label={`More actions for ${short(x.title)}`}
      groups={[
        actions(closed && can && { id: "again", label: "Reopen", hint: "Moves to To Do", icon: Undo2, onSelect: () => void desk.go(x, "todo") }),
        desk.menu(x).filter((a) => !(closed && a.id === "due")),
        [{ id: "board", label: "Show on board", hint: `In “${short(x.project_name, 40)}”`, icon: FolderKanban, onSelect: () => onNavigate(toProject(x.project, `/work?q=${encodeURIComponent(x.reference)}`)) }],
      ]}
    />
  );
}

export interface RowsProps {
  columns: WorkColumn[];
  phone: boolean;
  chosen: ReadonlySet<string>;
  desk: Desk;
  find: string;
  can: (item: WorkItem) => boolean;
  isShelved: (item: WorkItem) => boolean;
  onPick: (item: WorkItem, range: boolean) => void;
  onNavigate: Navigate;
}

/** One work item. What of it can be changed is changed where it stands. */
export function ItemRow({ item: x, columns, phone, chosen, desk, find, can: mayChange, isShelved, onPick, onNavigate }: RowsProps & { item: WorkItem }) {
  const can = mayChange(x);
  const cell: CellProps = { item: x, can, shelved: isShelved(x), desk, find, onNavigate };
  const tick = can
    ? <Tick label={`Select ${x.reference}`} checked={chosen.has(x.id)} onPick={(range) => onPick(x, range)} className="h-control w-6 max-md:size-11" />
    : <span title="You can read this project, not change it" className="grid h-control w-6 place-items-center text-muted-foreground max-md:size-11"><Lock aria-hidden className="size-3.5" /><span className="sr-only">You can read this project, not change it</span></span>;
  const menu = <RowMenu item={x} can={can} desk={desk} onNavigate={onNavigate} />;
  return (
    <li data-item={x.id} className={cn("grid grid-cols-[minmax(0,1fr)] gap-1 border-t px-3 py-1 first:border-t-0", chosen.has(x.id) && "bg-selected")}>
      {phone ? <Stacked columns={columns} cell={cell} tick={tick} menu={menu} /> : (
        <div className={LINE}>
          {tick}
          {columns.map(({ id, spare, Cell }) => <div key={id} data-column={id} className={cn("min-w-0", spare && SPARE)}><Cell {...cell} /></div>)}
          {menu}
        </div>
      )}
      <Refused item={x.id} refusal={desk.refused[x.id]} onOk={() => { desk.dismiss(x.id); document.querySelector<HTMLElement>(`[data-focus="open-${CSS.escape(x.id)}"]`)?.focus(); }} />
    </li>
  );
}

/** The same cells on a phone: the title, and under it the rest, two in a line. */
function Stacked({ columns, cell, tick, menu }: { columns: WorkColumn[]; cell: CellProps; tick: React.ReactNode; menu: React.ReactNode }) {
  const title = columns.find((c) => c.id === "title")!;
  const rest = columns.filter((c) => c !== title && (!c.spare || c.stacks));
  return (
    <div className="grid grid-cols-[2.75rem_minmax(0,1fr)_2.75rem] items-start">
      {tick}<title.Cell {...cell} />{menu}
      <div className="col-span-2 col-start-2 flex flex-wrap items-center justify-between gap-x-3">
        {rest.map(({ id, Cell }) => <div key={id} data-column={id} className="min-w-0"><Cell {...cell} /></div>)}
      </div>
    </div>
  );
}
