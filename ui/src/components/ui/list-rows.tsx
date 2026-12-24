import * as React from "react";
import { Star } from "lucide-react";

import { SortableHead } from "@/components/patterns/SortableHead";
import { sayDirection, type SortDir } from "@/lib/list";
import { cn } from "@/lib/utils";
import { ActionMenu, type Action } from "./action-menu";
import type { FittedColumns, ListColumn } from "./list-columns";
import { ListName, openHere, TwoLineName } from "./list-name";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./table";

/** What every row has, whatever the list is of. */
export interface ListRow {
  id: string;
  name: string;
  href: string;
  onOpen?: () => void;
  /** The few facts under its name on a phone, the most telling first. */
  line: React.ReactNode[];
  /** Before its name: a star, or what kind of thing it is. */
  mark?: React.ReactNode;
  starred?: boolean;
  /** What can be done with it. What removes it goes in `destructive`. */
  actions?: Action[][];
  destructive?: Action[];
  /** Its picture, in the layout that shows pictures. */
  picture?: React.ReactNode;
  /** Rows of one group stand together, under its name. */
  group?: { id: string; title: string; note?: React.ReactNode; text?: string };
}

export interface RowsProps<R> {
  rows: R[];
  rowOf: (row: R) => ListRow;
  /** Typed words, marked in the names. */
  find: string;
  chosen: ReadonlySet<string>;
  /** Left out where nothing can be chosen. */
  onPick?: (id: string, range: boolean) => void;
  onPickAll?: () => void;
}

const TICK = "size-5 cursor-pointer accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring md:size-4";

/** A tick with room around it to press. Shift takes every row from the last one ticked. */
function Tick({ label, checked, some = false, onPick, className }: { label: string; checked: boolean; some?: boolean; onPick: (range: boolean) => void; className?: string }) {
  const box = React.useRef<HTMLInputElement>(null);
  React.useEffect(() => { if (box.current) box.current.indeterminate = some; }, [some]);
  return (
    <label className={cn("grid shrink-0 cursor-pointer place-items-center", className)}>
      <input ref={box} type="checkbox" aria-label={label} className={TICK} checked={checked} onChange={(e) => onPick((e.nativeEvent as MouseEvent).shiftKey === true)} />
    </label>
  );
}

const howMany = <R,>({ rows, rowOf, chosen }: RowsProps<R>) => {
  const here = rows.filter((r) => chosen.has(rowOf(r).id)).length;
  return { all: here > 0 && here === rows.length, some: here > 0 && here < rows.length };
};

function RowMenu({ row }: { row: ListRow }) {
  return <ActionMenu label={`Actions for ${row.name}`} heading={row.name} groups={row.actions} destructive={row.destructive} />;
}

const Starred = () => <><Star aria-hidden className="size-3.5 shrink-0 fill-current text-warn" /><span className="sr-only">Starred</span></>;

function GroupName({ group }: { group: NonNullable<ListRow["group"]> }) {
  return (
    <>
      <h2 className="font-semibold wrap-anywhere">{group.title} {group.note && <span className="font-normal text-muted-foreground">{group.note}</span>}</h2>
      {group.text && <p className="line-clamp-2 text-muted-foreground">{group.text}</p>}
    </>
  );
}

/** Whether a row is the first of its group. */
const startsGroup = (row: ListRow, before?: ListRow) => (row.group && row.group.id !== before?.group?.id ? row.group : undefined);

/** The rows as a table, for a screen with room for columns. */
export function TableRows<R>({ fitted, nameLabel, sort, onSort, ...props }: RowsProps<R> & {
  fitted: FittedColumns<R>;
  nameLabel: string;
  /** null while the best match is first. */
  sort: { key: string; dir: SortDir } | null;
  onSort: (key: string) => void;
}) {
  const { rows, rowOf, find, chosen, onPick, onPickAll } = props;
  const { shown, widths } = fitted;
  const { all, some } = howMany(props);
  const head = { sortBy: sort?.key ?? null, sortDir: sort?.dir ?? ("asc" as const), onSort };
  const said = rows.map(rowOf);
  return (
    <Table scrolls={false} className="table-fixed">
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          {onPick && <TableHead className="w-8.5 p-0"><Tick label="Select all on this page" checked={all} some={some} onPick={() => onPickAll?.()} className="h-9" /></TableHead>}
          <SortableHead label={nameLabel} sortKey="name" {...head} />
          {shown.map((c) => (
            <SortableHead key={c.id} label={c.label} sortKey={c.id} {...head} onSort={c.order && onSort} style={{ width: widths[c.id] }} className={cn(c.number && "text-right")} />
          ))}
          <TableHead className="w-11"><span className="sr-only">Actions</span></TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r, i) => {
          const row = said[i]!;
          const group = startsGroup(row, said[i - 1]);
          return (
            <React.Fragment key={row.id}>
              {group && <TableRow className="hover:bg-transparent"><TableCell colSpan={shown.length + (onPick ? 3 : 2)} className="bg-muted whitespace-normal"><GroupName group={group} /></TableCell></TableRow>}
              <TableRow data-state={chosen.has(row.id) ? "selected" : undefined}>
                {onPick && <TableCell className="p-0"><Tick label={`Select ${row.name}`} checked={chosen.has(row.id)} onPick={(range) => onPick(row.id, range)} className="h-9" /></TableCell>}
                <TableCell>
                  <span className="flex min-w-0 items-center gap-1.5">
                    {row.starred && <Starred />}
                    {row.mark}
                    <ListName name={row.name} href={row.href} onOpen={row.onOpen} find={find} />
                  </span>
                </TableCell>
                {shown.map((c) => <Cell key={c.id} column={c} row={r} />)}
                <TableCell className="p-0 pr-1 text-right"><RowMenu row={row} /></TableCell>
              </TableRow>
            </React.Fragment>
          );
        })}
      </TableBody>
    </Table>
  );
}

function Cell<R>({ column, row }: { column: ListColumn<R>; row: R }) {
  const text = column.text(row);
  return (
    <TableCell className={cn("overflow-hidden", column.number && "text-right tabular-nums")}>
      <div className="truncate" title={text}>{column.cell ? column.cell(row) : text}</div>
    </TableCell>
  );
}

/** The same rows on a phone: the name on up to two lines, and one line of facts. */
export function PhoneRows<R>(props: RowsProps<R>) {
  const { rows, rowOf, find, chosen, onPick, onPickAll } = props;
  const { all, some } = howMany(props);
  const said = rows.map(rowOf);
  return (
    <>
      {onPick && (
        <label className="flex min-h-11 cursor-pointer items-center border-b">
          <Tick label={`Select these ${rows.length}`} checked={all} some={some} onPick={() => onPickAll?.()} className="size-11" />
          <span aria-hidden>Select these {rows.length}</span>
        </label>
      )}
      <ul>
        {said.map((row, i) => {
          const group = startsGroup(row, said[i - 1]);
          return (
            <React.Fragment key={row.id}>
              {group && <li className="border-b bg-muted px-3.5 py-2"><GroupName group={group} /></li>}
              <li className={cn("flex items-start border-b pr-0.5 last:border-b-0", chosen.has(row.id) && "bg-selected")}>
                {onPick && <Tick label={`Select ${row.name}`} checked={chosen.has(row.id)} onPick={(range) => onPick(row.id, range)} className="h-14 w-11" />}
                <a
                  href={row.href}
                  onClick={openHere(row.onOpen)}
                  className={cn("min-h-14 min-w-0 flex-1 py-2.5 pr-1 outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring", !onPick && "pl-3.5")}
                >
                  <span className="flex min-w-0 gap-1.5 [&>svg]:mt-0.75">{row.starred && <Starred />}<TwoLineName key={`${row.name}${find}`} name={row.name} find={find} /></span>
                  <span className="block truncate text-muted-foreground">{row.line.map((part, n) => <React.Fragment key={n}>{n > 0 && " · "}{part}</React.Fragment>)}</span>
                </a>
                <RowMenu row={row} />
              </li>
            </React.Fragment>
          );
        })}
      </ul>
    </>
  );
}

/** The rows as pictures, for things that are known by how they look. */
export function PictureRows<R>({ rows, rowOf, find, chosen, onPick }: RowsProps<R>) {
  return (
    <ul className="grid grid-cols-[repeat(auto-fill,minmax(11.875rem,1fr))] gap-3">
      {rows.map(rowOf).map((row) => (
        <li key={row.id} className={cn("min-w-0 overflow-hidden rounded-lg border bg-card", chosen.has(row.id) && "border-primary bg-selected")}>
          <div aria-hidden className="grid h-26 place-items-center overflow-hidden bg-muted text-muted-foreground [&>svg]:size-6.5">{row.picture ?? row.mark}</div>
          <div className="flex items-center gap-1 py-1.5 pr-1 pl-2.5">
            {onPick && <Tick label={`Select ${row.name}`} checked={chosen.has(row.id)} onPick={(range) => onPick(row.id, range)} className="-ml-2.5 size-8.5" />}
            <div className="min-w-0 flex-1">
              <span className="flex min-w-0 items-center gap-1">{row.starred && <Starred />}<ListName name={row.name} href={row.href} onOpen={row.onOpen} find={find} /></span>
              <div className="truncate text-xs text-muted-foreground">{row.line[0]}{row.line.length > 1 && <> · {row.line[row.line.length - 1]}</>}</div>
            </div>
            <RowMenu row={row} />
          </div>
        </li>
      ))}
    </ul>
  );
}

/** Says how the list is ordered, for a screen reader, when a heading changed it. */
export const sayOrder = <R,>(columns: ListColumn<R>[], nameLabel: string, sort: { key: string; dir: SortDir }) => {
  const column = columns.find((c) => c.id === sort.key);
  return `${column?.label ?? nameLabel}: ${sayDirection(column?.order ?? "text", sort.dir).toLowerCase()}`;
};
