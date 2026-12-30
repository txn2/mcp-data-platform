import * as React from "react";
import { ExternalLink, Eye, Link, ListFilter, Star, type LucideIcon } from "lucide-react";

import { SortableHead } from "@/components/patterns/SortableHead";
import { copyLink } from "@/lib/copyLink";
import { sayDirection, type SortDir } from "@/lib/list";
import { cn } from "@/lib/utils";
import { ActionMenu, type Action } from "./action-menu";
import { IconButton } from "./button";
import type { FittedColumns, ListColumn } from "./list-columns";
import { ProgressBar } from "./job";
import { ListName, openHere, TwoLineName } from "./list-name";
import { LoadingRows } from "./say";
import { Skeleton } from "./skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "./table";

/** What every row has, whatever the list is of. */
export interface ListRow {
  id: string;
  name: string;
  /** Its page. Left out for a thing that is gone, or that has none. */
  href?: string;
  onOpen?: () => void;
  /** What it is, in one line under its name, where the list has columns. */
  under?: string;
  /** On a phone, what it says about itself, between its name and the facts. Up to three lines. */
  says?: string;
  /** More under its name than one line of text, also on a phone: where it was found, with the words around it. */
  below?: React.ReactNode;
  /** What it looks like, before its name and what stands under it, also on a phone. */
  tile?: React.ReactNode;
  /** The few facts under its name on a phone, the most telling first. */
  line: React.ReactNode[];
  /** Before its name: a star, or what kind of thing it is. */
  mark?: React.ReactNode;
  /** After its name: a small sign, such as "Verified". */
  after?: React.ReactNode;
  /** The reader has just added it: it stands out from the rest. */
  fresh?: boolean;
  starred?: boolean;
  /** Stars it, or takes the star off. */
  onStar?: () => void;
  /** Shows what is in it without leaving the list. */
  onPreview?: () => void;
  /** What most people come to do with it, as a button of its own beside the menu. It needs an icon. */
  direct?: Action;
  /** What the list can be narrowed to from here: "Only changes of this person". */
  only?: { filter: string; value: string; label: string; icon?: LucideIcon }[];
  /** What can be done with it, after "Open in a new tab" and "Copy link", which every row has. What removes it goes in `destructive`. */
  actions?: Action[][];
  destructive?: Action[];
  /** Its picture, in the layout that shows pictures. */
  picture?: React.ReactNode;
  /** What stands under its picture: a line under its name, and one more. */
  card?: { line: React.ReactNode; foot?: React.ReactNode };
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
  /** The row that is open beside the list. */
  open?: string | null;
  /** Narrows the list to one value of a filter. */
  onOnly?: (filter: string, value: string) => void;
  /** On a phone the line of facts takes as many lines as it needs. */
  wraps?: boolean;
}

const TICK = "size-5 cursor-pointer accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring md:size-4";

/** A tick with room around it to press. Shift takes every row from the last one ticked. */
export function Tick({ label, checked, some = false, onPick, className }: { label: string; checked: boolean; some?: boolean; onPick: (range: boolean) => void; className?: string }) {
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

/** What every row can do: what its own parts and its address allow. */
function linkActions({ onPreview, onStar, starred, href }: ListRow): Action[] {
  return [
    ...(onPreview ? [{ id: "preview", label: "Preview", icon: Eye, onSelect: onPreview }] : []),
    ...(href ? [{ id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(href, "_blank", "noopener") }] : []),
    ...(onStar ? [{ id: "star", label: starred ? "Remove from favorites" : "Add to favorites", icon: Star, onSelect: onStar }] : []),
    ...(href ? [{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(href) }] : []),
  ];
}

function RowMenu<R>({ row, onOnly }: { row: ListRow } & Pick<RowsProps<R>, "onOnly">) {
  const only = (onOnly && row.only ? row.only : []).map(({ filter, value, label, icon = ListFilter }) => ({ id: `only-${filter}`, label, icon, onSelect: () => onOnly!(filter, value) }));
  const groups = [linkActions(row), only, ...(row.actions ?? [])].filter((g) => g.length > 0);
  if (groups.length === 0 && !row.destructive?.length) return null;
  return <ActionMenu label={`Actions for ${row.name}`} heading={row.name} groups={groups} destructive={row.destructive} />;
}

/** The name and the facts of a row on a phone, which open it where it has a page. */
function PhoneName({ row: { href, onOpen }, className, children }: { row: ListRow; className: string; children: React.ReactNode }) {
  if (!href) return <div className={className}>{children}</div>;
  return <a href={href} onClick={openHere(onOpen)} className={cn(className, "outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring")}>{children}</a>;
}

const Starred = () => <><Star aria-hidden className="size-3.5 shrink-0 fill-current text-warn" /><span className="sr-only">Favorite</span></>;

/** The star before a name: a button where it can be changed here. */
function RowStar({ row: { name, starred, onStar }, className }: { row: ListRow; className?: string }) {
  if (!onStar) return starred ? <Starred /> : null;
  return (
    <IconButton size="icon-sm" label={starred ? `Remove ${name} from favorites` : `Add ${name} to favorites`} className={className} onClick={onStar}>
      <Star aria-hidden className={cn(starred ? "fill-current text-foreground" : "text-muted-foreground")} />
    </IconButton>
  );
}

function DirectButton({ row: { direct, name } }: { row: ListRow }) {
  if (!direct?.icon) return null;
  const { icon: Icon, label, reason, onSelect } = direct;
  return <IconButton size="icon-sm" label={`${label} ${name}`} reason={reason} onClick={onSelect}><Icon aria-hidden /></IconButton>;
}

const PreviewButton = ({ row, className }: { row: ListRow; className?: string }) =>
  row.onPreview ? <IconButton size="icon-sm" label={`Preview ${row.name}`} className={className} onClick={row.onPreview}><Eye aria-hidden /></IconButton> : null;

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
export function TableRows<R>({ fitted, nameLabel, nameSorts = true, sort, onSort, ...props }: RowsProps<R> & {
  fitted: FittedColumns<R>;
  nameLabel: string;
  nameSorts?: boolean;
  /** null while the best match is first. */
  sort: { key: string; dir: SortDir } | null;
  onSort: (key: string) => void;
}) {
  const { rows, rowOf, find, chosen, onPick, onPickAll, open, onOnly } = props;
  const { shown, widths } = fitted;
  const { all, some } = howMany(props);
  const head = { sortBy: sort?.key ?? null, sortDir: sort?.dir ?? ("asc" as const), onSort };
  const said = rows.map(rowOf);
  const beside = said.some((row) => row.onPreview || row.direct);
  return (
    <Table scrolls={false} className="table-fixed">
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          {onPick && <TableHead className="w-8.5 p-0"><Tick label="Select all on this page" checked={all} some={some} onPick={() => onPickAll?.()} className="h-9" /></TableHead>}
          <SortableHead label={nameLabel} sortKey="name" {...head} onSort={nameSorts ? onSort : undefined} />
          {shown.map((c) => (
            <SortableHead key={c.id} label={c.label} sortKey={c.id} {...head} onSort={c.order && onSort} style={{ width: widths[c.id] }} className={cn(c.number && "text-right")} />
          ))}
          <TableHead className={beside ? "w-19" : "w-11"}><span className="sr-only">Actions</span></TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r, i) => {
          const row = said[i]!;
          const group = startsGroup(row, said[i - 1]);
          return (
            <React.Fragment key={row.id}>
              {group && <TableRow className="hover:bg-transparent"><TableCell colSpan={shown.length + (onPick ? 3 : 2)} className="bg-muted whitespace-normal"><GroupName group={group} /></TableCell></TableRow>}
              <TableRow data-row={row.id} data-state={chosen.has(row.id) || row.id === open ? "selected" : undefined} className={toneOf(row, chosen)}>
                {onPick && <TableCell className="p-0"><Tick label={`Select ${row.name}`} checked={chosen.has(row.id)} onPick={(range) => onPick(row.id, range)} className="h-9" /></TableCell>}
                <TableCell>
                  <TableName row={row} find={find} />
                </TableCell>
                {shown.map((c) => <Cell key={c.id} column={c} row={r} />)}
                <TableCell className="p-0 pr-1 text-right whitespace-nowrap"><PreviewButton row={row} /><DirectButton row={row} /><RowMenu row={row} onOnly={onOnly} /></TableCell>
              </TableRow>
            </React.Fragment>
          );
        })}
      </TableBody>
    </Table>
  );
}

function TableName({ row, find }: { row: ListRow; find: string }) {
  const { name, href, onOpen, mark, after, under, below, tile } = row;
  const words = (
    <>
      <span className="flex min-w-0 items-center gap-1.5">
        <RowStar row={row} className="-ml-1.5" />
        {mark}
        <ListName name={name} href={href} onOpen={onOpen} find={find} />
        {after}
      </span>
      {under && <span className="block truncate text-xs text-muted-foreground" title={under}>{under}</span>}
      {below && <div className="text-xs whitespace-normal text-muted-foreground wrap-anywhere">{below}</div>}
    </>
  );
  if (!tile) return words;
  return <div className="flex min-w-0 items-center gap-2.5"><span aria-hidden className="shrink-0">{tile}</span><div className="min-w-0 flex-1">{words}</div></div>;
}

function Cell<R>({ column, row }: { column: ListColumn<R>; row: R }) {
  const text = column.text(row);
  return (
    <TableCell className={cn("overflow-hidden", column.number && "text-right tabular-nums")}>
      <div className="truncate" title={text}>{column.cell ? column.cell(row) : text}</div>
    </TableCell>
  );
}

/** What was just added stands out, and what is chosen more so. */
const toneOf = ({ id, fresh }: ListRow, chosen: ReadonlySet<string>) => cn(fresh && "bg-selected/50", chosen.has(id) && "bg-selected");

/** The room before a name on a phone, where nothing else stands there. */
const phoneEdge = ({ tile }: ListRow, ticks: boolean) => {
  if (tile) return "pl-2.5";
  return !ticks && "pl-3.5";
};

/** The same rows on a phone: the name on up to two lines, and one line of facts. */
export function PhoneRows<R>(props: RowsProps<R>) {
  const { rows, rowOf, find, chosen, onPick, onPickAll, wraps, onOnly } = props;
  const { all, some } = howMany(props);
  const said = rows.map(rowOf);
  return (
    <>
      {onPick && (
        <label className="flex min-h-11 cursor-pointer items-center border-b">
          <Tick label={`Select all ${rows.length} on this page`} checked={all} some={some} onPick={() => onPickAll?.()} className="size-11" />
          <span aria-hidden>Select all {rows.length} on this page</span>
        </label>
      )}
      <ul>
        {said.map((row, i) => {
          const group = startsGroup(row, said[i - 1]);
          return (
            <React.Fragment key={row.id}>
              {group && <li className="border-b bg-muted px-3.5 py-2"><GroupName group={group} /></li>}
              <li data-row={row.id} className={cn("flex items-start border-b pr-0.5 last:border-b-0", toneOf(row, chosen))}>
                {onPick && <Tick label={`Select ${row.name}`} checked={chosen.has(row.id)} onPick={(range) => onPick(row.id, range)} className="h-14 w-11" />}
                {row.tile && <span aria-hidden className={cn("shrink-0 py-2.5", !onPick && "pl-3")}>{row.tile}</span>}
                <PhoneName row={row} className={cn("min-h-14 min-w-0 flex-1 py-2.5 pr-1", phoneEdge(row, onPick !== undefined))}>
                  <span className="flex min-w-0 gap-1.5 [&>svg]:mt-0.75">{row.starred && <Starred />}<TwoLineName key={`${row.name}${find}`} name={row.name} find={find} /></span>
                  {row.says && <span className="line-clamp-3 wrap-anywhere">{row.says}</span>}
                  <span className={cn("block text-muted-foreground", wraps ? "wrap-anywhere" : "truncate")}>{row.line.map((part, n) => <React.Fragment key={n}>{n > 0 && " · "}{part}</React.Fragment>)}</span>
                  {row.below && <span className="block text-xs text-muted-foreground wrap-anywhere">{row.below}</span>}
                </PhoneName>
                <DirectButton row={row} />
                <RowMenu row={row} onOnly={onOnly} />
              </li>
            </React.Fragment>
          );
        })}
      </ul>
    </>
  );
}

const OVER = "absolute top-1.5 border bg-card";

function PictureName({ row: { name, href, onOpen, starred, onStar, card, line }, find }: { row: ListRow; find: string }) {
  return (
    <>
      <span className="flex min-w-0 items-center gap-1">{starred && !onStar && <Starred />}<ListName name={name} href={href} onOpen={onOpen} find={find} /></span>
      <div className="truncate text-xs text-muted-foreground">{card?.line ?? <>{line[0]}{line.length > 1 && <> · {line[line.length - 1]}</>}</>}</div>
    </>
  );
}

/** The rows as pictures, for things that are known by how they look. */
export function PictureRows<R>({ rows, rowOf, find, chosen, onPick, onOnly }: RowsProps<R>) {
  return (
    <ul className="grid grid-cols-[repeat(auto-fill,minmax(11.875rem,1fr))] gap-3">
      {rows.map(rowOf).map((row) => (
        <li key={row.id} data-row={row.id} className={cn("min-w-0 overflow-hidden rounded-lg border bg-card", toneOf(row, chosen), chosen.has(row.id) && "border-primary")}>
          <div className="relative">
            <div aria-hidden className="grid h-26 place-items-center overflow-hidden bg-muted text-muted-foreground [&>svg]:size-6.5">{row.picture ?? row.tile ?? row.mark}</div>
            {row.onStar && <RowStar row={row} className={cn(OVER, "left-1.5")} />}
            <PreviewButton row={row} className={cn(OVER, "right-1.5")} />
          </div>
          <div className="flex items-center gap-1 py-1.5 pr-1 pl-2.5">
            {onPick && <Tick label={`Select ${row.name}`} checked={chosen.has(row.id)} onPick={(range) => onPick(row.id, range)} className="-ml-2.5 size-8.5" />}
            <div className="min-w-0 flex-1">
              <PictureName row={row} find={find} />
            </div>
            <RowMenu row={row} onOnly={onOnly} />
          </div>
          {row.card?.foot && <div className="flex min-h-7 flex-wrap items-center gap-x-2 px-2.5 pb-2 text-xs text-muted-foreground">{row.card.foot}</div>}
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

const BARS = ["w-3/5", "w-2/5", "w-1/2", "w-2/3", "w-[45%]"] as const;
const barOf = (row: number, column = 0) => BARS[(row * 2 + column) % BARS.length]!;
const WAITING = Array.from({ length: 8 }, (_, i) => i);

/** A list while its rows are read: the same headings, in the same places, as when they are here. */
export function WaitingRows<R>({ fitted: { shown, widths }, nameLabel, as, ticks }: { fitted: FittedColumns<R>; nameLabel: string; as: "table" | "phone" | "pictures" | "drawing"; ticks: boolean }) {
  if (as === "drawing") return <div className="h-96 px-3.5"><LoadingRows rows={7} /></div>;
  if (as === "pictures") {
    return (
      <div className="grid grid-cols-[repeat(auto-fill,minmax(11.875rem,1fr))] gap-3">
        {WAITING.map((i) => <div key={i} className="overflow-hidden rounded-lg border bg-card"><div className="h-26 bg-muted" /><div className="grid h-12 content-center gap-2 px-2.5"><Skeleton className={cn("h-2.5", barOf(i))} /><Skeleton className="h-2 w-2/5" /></div></div>)}
      </div>
    );
  }
  if (as === "phone") {
    return <>{WAITING.map((i) => <div key={i} className={cn("grid h-15.5 content-center gap-2 border-b pr-3.5 last:border-b-0", ticks ? "pl-11" : "pl-3.5")}><Skeleton className={cn("h-3", barOf(i))} /><Skeleton className={cn("h-2.5", barOf(i, 1))} /></div>)}</>;
  }
  return (
    <Table scrolls={false} className="table-fixed">
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          {ticks && <TableHead className="w-8.5 p-0" />}
          <TableHead>{nameLabel}</TableHead>
          {shown.map((c) => <TableHead key={c.id} style={{ width: widths[c.id] }} className={cn(c.number && "text-right")}>{c.label}</TableHead>)}
          <TableHead className="w-11" />
        </TableRow>
      </TableHeader>
      <TableBody>
        {WAITING.map((i) => (
          <TableRow key={i} className="h-11 hover:bg-transparent">
            {ticks && <TableCell />}
            <TableCell><Skeleton className={cn("h-2.5", barOf(i))} /></TableCell>
            {shown.map((c, n) => <TableCell key={c.id}><Skeleton className={cn("h-2.5", c.number ? "ml-auto w-8" : barOf(i, n + 1))} /></TableCell>)}
            <TableCell />
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** A drawing while other rows are read: the old one stays, pale, under a bar (#3644). */
export function Drawing({ reading, children }: { reading: boolean; children: React.ReactNode }) {
  return (
    <div aria-busy={reading || undefined} className="relative">
      {/* Over the edge of the drawing, so that nothing moves. */}
      {reading && <ProgressBar share={null} label="Searching" className="absolute inset-x-0 top-0 z-20" />}
      <div data-slot="drawing" className={cn(reading && "opacity-45")}>{children}</div>
    </div>
  );
}
