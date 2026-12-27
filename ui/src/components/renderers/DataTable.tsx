import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, SearchX } from "lucide-react";
import { Button, IconButton } from "@/components/ui/button";
import { Marked } from "@/components/ui/document-parts";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { LOW_IN_A_LONG_PAGE, Counted, ViewerFrame, ViewerSays } from "@/components/ui/viewer";
import { columnKind, CUT, findRows, nextOrder, PAGE, placesOfWords, putInOrder, rowText, shownText, type ColumnKind, type Order, type Row } from "@/lib/fileRows";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { RowDetailDialog } from "./RowDetailDialog";

const PLAIN_TEXT: ColumnKind = { numeric: false, grouped: false };

/** Rows that are read as they are needed. */
export interface MoreRows {
  /** How many there are in all, read or not. */
  total: number;
  /** Reads on until this many rows are there. */
  need: (count: number) => void;
  /** The most that a search or a sort reads. Left out, it reads all of them. */
  most?: number;
  reading: boolean;
}

export interface DataTableProps {
  /** The file's name, or what it is. */
  name: string;
  columns: string[];
  rows: Row[];
  /** The number each row has in the file, where that is not its place. */
  numbers?: number[];
  /** What one of them is called. */
  one?: "row" | "record";
  searchLabel?: string;
  /** Another way to see the same file, before the search. */
  lead?: ReactNode;
  /** Whether the header is a row of the file, and the like. */
  options?: ReactNode;
  note?: ReactNode;
  tabs?: ReactNode;
  download?: ReactNode;
  more?: MoreRows;
  /** The values are written the way the file shows them, so nothing is added to a number. */
  asShown?: boolean;
  testId?: string;
}

/** Each row with the number it has, so that a search or a sort does not change it. */
interface Numbered {
  row: Row;
  n: number;
}

/** Reads on for what is shown. A search or a sort is about all the rows, the next page only about its own. */
function useReading(more: MoreRows | undefined, { read, shown, all, page }: { read: number; shown: number; all: boolean; page: number }) {
  const total = more?.total ?? read;
  const want = all ? Math.min(total, more?.most ?? total) : Math.min((page + 1) * PAGE, total);
  const need = more?.need;
  useEffect(() => {
    if (need && want > read) need(want);
  }, [need, want, read]);
  return { count: all ? shown : Math.max(shown, total), waiting: want > read, total };
}

/** What is looked for and in which order, with the rows that leaves. */
function useRows({ columns, rows, numbers, more, asShown }: Pick<DataTableProps, "columns" | "rows" | "numbers" | "more" | "asShown">) {
  const [query, setQuery] = useState("");
  const [chosen, setOrder] = useState<Order | null>(null);
  const [page, setPage] = useState(0);
  // The columns are others once the header is not one: the order then means nothing.
  const order = chosen && columns.includes(chosen.column) ? chosen : null;
  const kinds = useMemo(
    () => columns.map((c) => (asShown ? { ...columnKind(c, rows), grouped: false } : columnKind(c, rows))),
    [columns, rows, asShown],
  );
  const all = useMemo<Numbered[]>(() => rows.map((row, i) => ({ row, n: numbers?.[i] ?? i + 1 })), [rows, numbers]);
  // The text of each row is made once, when something is first looked for.
  const looking = query.trim() !== "";
  const texts = useMemo(() => (looking ? new Map(rows.map((r) => [r, rowText(r, columns, kinds)])) : null), [looking, rows, columns, kinds]);
  const found = useMemo(() => {
    if (!texts) return all;
    return findRows(all, query, (x) => texts.get(x.row) ?? "");
  }, [all, texts, query]);
  const shown = useMemo(() => {
    if (!order) return found;
    const kind = kinds[columns.indexOf(order.column)] ?? PLAIN_TEXT;
    return putInOrder(found, order, kind.numeric, (x) => x.row);
  }, [found, order, kinds, columns]);

  const { count, waiting, total } = useReading(more, { read: rows.length, shown: shown.length, all: looking || order !== null, page });
  return {
    query, order, page, kinds, shown, count, looking, setPage, waiting, total,
    look: (q: string) => { setQuery(q); setPage(0); },
    sort: (column: string) => { setOrder(nextOrder(order, column)); setPage(0); },
  };
}

/**
 * The table every table file is read in: CSV, a workbook's sheet, records and
 * Parquet. The table is for finding a row; the row's own window is for reading it.
 */
export function DataTable({ name, columns, rows, numbers, one = "row", searchLabel = "Search all rows", lead, options, note, tabs, download, more, asShown, testId }: DataTableProps) {
  const t = useRows({ columns, rows, numbers, more, asShown });
  // Which row is open, by its place among the rows found.
  const [open, setOpen] = useState<number | null>(null);
  const body = useRef<HTMLDivElement>(null);
  const from = t.page * PAGE;
  const drawn = t.shown.slice(from, from + PAGE);
  const goTo = (page: number) => {
    t.setPage(page);
    if (body.current) body.current.scrollTop = 0;
  };
  const show = (at: number | null) => {
    setOpen(at);
    if (at !== null) t.setPage(Math.floor(at / PAGE));
  };
  const said = t.looking ? saidOfSearch(t.shown.length, t.total, one) : `${plural(t.count, one)}, ${plural(columns.length, "column")}`;

  return (
    <ViewerFrame
      name={name}
      testId={testId}
      note={note}
      tabs={tabs}
      download={download}
      bodyRef={body}
      bodyClass={LOW_IN_A_LONG_PAGE}
      bodyProps={{ "aria-busy": t.waiting || undefined }}
      tools={<>
        {lead}
        <SearchInput type="search" className="min-w-0 flex-[1_1_12rem] md:max-w-70" value={t.query} onChange={(e) => t.look(e.target.value)} placeholder={searchLabel} aria-label={searchLabel} />
        {options}
      </>}
      foot={<>
        <span role="status">{t.waiting ? `Loading ${one}s…` : said}</span>
        <Pages from={from} to={from + drawn.length} count={t.count} one={one} onGo={(by) => goTo(t.page + by)} waiting={t.waiting} />
      </>}
    >
      {drawn.length === 0 && t.looking && !t.waiting ? (
        <NoMatch query={t.query} count={rows.length} one={one} onClear={() => t.look("")} />
      ) : (
        <Grid columns={columns} kinds={t.kinds} rows={drawn} query={t.query} order={t.order} onSort={t.sort} onOpen={(i) => show(from + i)} />
      )}
      <OpenRow columns={columns} kinds={t.kinds} shown={t.shown} open={open} one={one} onShow={show} />
    </ViewerFrame>
  );
}

const saidOfSearch = (found: number, total: number, one: string) => `${sayCount(found)} of ${plural(total, one)} ${found === 1 ? "matches" : "match"}`;

/** The row that is open, with the way to the ones beside it. */
function OpenRow({ columns, kinds, shown, open, one, onShow }: { columns: string[]; kinds: ColumnKind[]; shown: Numbered[]; open: number | null; one: "row" | "record"; onShow: (at: number | null) => void }) {
  const item = open === null ? undefined : shown[open];
  if (open === null || !item) return null;
  return (
    <RowDetailDialog
      columns={columns}
      kinds={kinds}
      row={item.row}
      one={one}
      number={item.n}
      at={open + 1}
      total={shown.length}
      onPrev={open > 0 ? () => onShow(open - 1) : undefined}
      onNext={open < shown.length - 1 ? () => onShow(open + 1) : undefined}
      onClose={() => onShow(null)}
    />
  );
}

function NoMatch({ query, count, one, onClear }: { query: string; count: number; one: string; onClear: () => void }) {
  return (
    <ViewerSays icon={SearchX} title={`No matching ${one}s`} actions={<Button type="button" variant="outline" onClick={onClear}>Clear search</Button>}>
      No match in the {plural(count, one)} for “{query.trim()}”.
    </ViewerSays>
  );
}

function Pages({ from, to, count, one, onGo, waiting }: { from: number; to: number; count: number; one: string; onGo: (by: 1 | -1) => void; waiting: boolean }) {
  if (count <= PAGE) return null;
  return (
    <span className="flex items-center gap-1">
      <IconButton label={`Previous ${one}s`} disabled={from === 0} onClick={() => onGo(-1)}><ArrowLeft aria-hidden /></IconButton>
      <Counted>{to > from ? `${sayCount(from + 1)} to ${sayCount(to)}` : "…"}</Counted>
      <IconButton label={`Next ${one}s`} disabled={waiting || from + PAGE >= count} onClick={() => onGo(1)}><ArrowRight aria-hidden /></IconButton>
    </span>
  );
}

const NUMBER = "sticky left-0 z-[1] w-14 max-lg:min-w-14! bg-card p-0 text-right group-hover/row:bg-accent";
const HEAD = "bg-background text-foreground";

function Grid({ columns, kinds, rows, query, order, onSort, onOpen }: {
  columns: string[];
  kinds: ColumnKind[];
  rows: Numbered[];
  query: string;
  order: Order | null;
  onSort: (column: string) => void;
  onOpen: (at: number) => void;
}) {
  // Text is selected in a row to copy it: that is not a press.
  const press = (at: number) => {
    if (!window.getSelection()?.toString()) onOpen(at);
  };
  return (
    <Table data-grid scrolls={false} className="w-max min-w-full">
      <TableHeader>
        <TableRow className="bg-background hover:bg-background">
          <TableHead className={cn(HEAD, "left-0 z-[3] w-14 max-lg:min-w-14! px-3 text-right max-md:first:z-[3]")}>Row</TableHead>
          {columns.map((c, i) => <Heading key={c} column={c} right={kinds[i]!.numeric} order={order} onSort={onSort} />)}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map(({ row, n }, i) => (
          <TableRow key={n} className="group/row cursor-pointer" onClick={() => press(i)}>
            <TableCell className={NUMBER}>
              <Button type="button" variant="ghost" aria-label={`Open row ${n}`} className="h-11 w-full justify-end rounded-none border-0 px-3 font-normal text-link tabular-nums hover:bg-transparent focus-visible:-outline-offset-2 md:h-9" onClick={(e) => { e.stopPropagation(); onOpen(i); }}>
                {n}
              </Button>
            </TableCell>
            {columns.map((c, j) => <Cell key={c} has={c in row} value={row[c]} kind={kinds[j]!} query={query} />)}
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function Heading({ column, right, order, onSort }: { column: string; right: boolean; order: Order | null; onSort: (column: string) => void }) {
  const on = order?.column === column;
  const Arrow = order?.down ? ArrowDown : ArrowUp;
  return (
    <TableHead aria-sort={on ? (order.down ? "descending" : "ascending") : "none"} className={cn(HEAD, "max-w-65 p-0")}>
      <Button type="button" variant="ghost" className={cn("h-11 w-full justify-start gap-1 rounded-none border-0 px-3 text-sm font-semibold hover:bg-accent focus-visible:-outline-offset-2 md:h-9", right && "justify-end")} onClick={() => onSort(column)}>
        <span className="truncate">{column}</span>
        {on && <Arrow aria-hidden className="size-3.5" />}
      </Button>
    </TableHead>
  );
}

/** Nothing in it, and not there at all, are two different things. */
function Cell({ has, value, kind, query }: { has: boolean; value: unknown; kind: ColumnKind; query: string }) {
  const text = shownText(value, kind);
  const shape = cn("max-w-65 truncate px-3", kind.numeric && "text-right tabular-nums");
  if (text === "") return <TableCell className={cn(shape, "text-muted-foreground")}>{has ? "empty" : "missing"}</TableCell>;
  const cut = text.length > CUT ? `${text.slice(0, CUT)}…` : text;
  return <TableCell className={shape}>{query ? <Marked text={cut} places={placesOfWords(cut, query)} /> : cut}</TableCell>;
}
