import * as React from "react";

import { SortControl } from "@/components/patterns/SortControl";
import { useElementWidth } from "@/hooks/useElementWidth";
import { alike, fitColumns, spreadColumns, type ListOrder, type ListState, type SortDir } from "@/lib/list";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { CHOICE } from "./list-filters";
import { ListPanel } from "./list-panel";

export interface ListColumn<R> {
  id: string;
  label: string;
  /** What it says, as plain text: whether every row says the same, and how wide it is, are read from it. */
  text: (row: R) => string;
  /** How it is drawn, where that is more than its text. */
  cell?: (row: R) => React.ReactNode;
  /** The least it needs, in pixels. */
  width: number;
  /** Left out where the server cannot put the list in this order. */
  order?: ListOrder;
  /** Numbers, one under the other. */
  number?: boolean;
  /** It waits in "Columns and sort" until it is asked for. */
  hidden?: boolean;
  /** Set by `dayColumn`: when the row happened. */
  at?: (row: R) => string;
}

const isOn = <R,>(column: ListColumn<R>, flipped: string[]) => Boolean(column.hidden) === flipped.includes(column.id);

export interface FittedColumns<R> {
  shown: ListColumn<R>[];
  /** Wanted, and there is no room. */
  left: ListColumn<R>[];
  same: ListColumn<R>[];
  widths: Record<string, number>;
}

const NAME_MIN = { narrow: 190, wide: 230 };

/** Room taken by what stands beside the columns: ticks, the menu and the frame. */
const beside = (ticks: boolean) => (ticks ? 34 : 0) + 44;

/** Which columns are drawn, and how wide, from the room there is and what the rows say. */
export function useColumns<R>(box: React.RefObject<HTMLElement | null>, { columns, rows, nameOf, state, asked, ticks }: {
  columns: ListColumn<R>[];
  rows: R[];
  nameOf: (row: R) => string;
  state: Pick<ListState, "flipped" | "sort">;
  /** The ones a person has just turned on, the last one first. */
  asked: string[];
  ticks: boolean;
}): FittedColumns<R> {
  const width = useElementWidth(box, 1000);
  const on = columns.filter((c) => isOn(c, state.flipped));
  const same = alike(on, rows, (c, r) => c.text(r)).filter((c) => !asked.includes(c.id));
  const room = width - beside(ticks);
  const nameMin = width < 780 ? NAME_MIN.narrow : NAME_MIN.wide;
  const { shown, left } = fitColumns(on.filter((c) => !same.includes(c)), room - nameMin, [...asked, state.sort?.key]);
  const longest = (of: (row: R) => string) => rows.reduce((most, r) => Math.max(most, of(r).length), 0);
  const widths = spreadColumns(shown, room, { nameLetters: longest(nameOf), nameMin, letters: (c) => longest(c.text) });
  return { shown, left, same, widths };
}

type Sort = { key: string; dir: SortDir };

/** What a list can be put in order by, its name first. */
export function SortFields<R>({ columns, nameLabel, nameSorts = true, sort, onSort, className }: { columns: ListColumn<R>[]; nameLabel: string; nameSorts?: boolean; sort: Sort; onSort: (sort: Sort) => void; className?: string }) {
  const ordered = columns.filter((c) => c.order);
  const orders: Record<string, ListOrder> = { name: "text", ...Object.fromEntries(ordered.map((c) => [c.id, c.order])) };
  return <SortControl value={sort} onChange={onSort} orders={orders} options={[...(nameSorts ? [{ value: "name", label: nameLabel }] : []), ...ordered.map((c) => ({ value: c.id, label: c.label }))]} className={className} />;
}

function noteOf<R>(column: ListColumn<R>, { same, left }: FittedColumns<R>) {
  if (same.includes(column)) return "Same on every row";
  return left.includes(column) ? "Does not fit" : "";
}

export function ColumnsButton<R>({ columns, fitted, nameLabel, nameSorts, sort, onSort, onTurn, onReset }: {
  columns: ListColumn<R>[];
  fitted: FittedColumns<R>;
  nameLabel: string;
  nameSorts?: boolean;
  sort: Sort;
  onSort: (sort: Sort) => void;
  /** One of them is turned on or off. */
  onTurn: (column: ListColumn<R>, on: boolean) => void;
  onReset: () => void;
}) {
  const before = React.useRef<string[]>([]);
  const turned = React.useRef("");
  const names = fitted.shown.map((c) => c.id);
  const gone = turned.current && names.includes(turned.current) ? columns.filter((c) => before.current.includes(c.id) && !names.includes(c.id)) : [];
  const turn = (column: ListColumn<R>, on: boolean) => {
    before.current = names;
    turned.current = on ? column.id : "";
    onTurn(column, on);
  };
  return (
    <ListPanel label="Columns and sort" title="Columns and sort" footer={() => <Button type="button" variant="link" className="px-2" onClick={onReset}>Reset columns</Button>}>
      <div className="mb-1 border-b px-2 pb-2.5">
        <div className="mb-1 font-semibold">Sort by</div>
        <SortFields columns={columns} nameLabel={nameLabel} nameSorts={nameSorts} sort={sort} onSort={onSort} />
      </div>
      <Line label={nameLabel} note="Always" checked disabled />
      {columns.map((c) => <Line key={c.id} label={c.label} note={noteOf(c, fitted)} checked={fitted.shown.includes(c) || fitted.same.includes(c)} onTurn={(on) => turn(c, on)} />)}
      <div role="status" className="px-2 py-1.5 text-xs text-muted-foreground empty:hidden">
        {gone.length > 0 && `${gone.map((c) => c.label).join(" and ")} made room for it.`}
        {gone.length === 0 && fitted.left.length > 0 && "Columns marked “Does not fit” are hidden. Select one to show it in place of another column."}
      </div>
    </ListPanel>
  );
}

function Line({ label, note, checked, disabled, onTurn }: { label: string; note: string; checked: boolean; disabled?: boolean; onTurn?: (on: boolean) => void }) {
  return (
    <label className={cn(CHOICE, disabled && "cursor-default text-muted-foreground")}>
      <input type="checkbox" className="size-4 shrink-0 accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring" checked={checked} disabled={disabled} onChange={(e) => onTurn?.(e.target.checked)} />
      <span className="min-w-0 flex-1 wrap-anywhere">{label}</span>
      <span className="text-xs text-muted-foreground">{note}</span>
    </label>
  );
}
