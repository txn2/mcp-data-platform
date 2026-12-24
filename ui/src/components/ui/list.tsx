import * as React from "react";
import { LayoutGrid, List as ListIcon, Search, type LucideIcon } from "lucide-react";

import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { useElementWidth } from "@/hooks/useElementWidth";
import { useIsMobile } from "@/hooks/useIsMobile";
import { chosenFilters, isNarrowed, pick, pickPage, sayFound, sayTotal, startsAt, type ListState, type Nouns, type SortDir } from "@/lib/list";
import { useOwnHeading } from "@/lib/pageHeading";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { ActionMenu, type Action } from "./action-menu";
import { Button } from "./button";
import { ProgressBar } from "./job";
import { ChosenBar, type ListSelection } from "./list-chosen";
import { ColumnsButton, SortFields, useColumns, type FittedColumns, type ListColumn } from "./list-columns";
import { FilterButton, FilterChoices, FiltersInUse, sayInUse, type InUse, type ListFilter } from "./list-filters";
import { PhoneRows, PictureRows, sayOrder, TableRows, type ListRow, type RowsProps } from "./list-rows";
import { findView, ViewChanged, ViewsMenu, type ListViews } from "./list-views";
import { Loading, LoadingRows, NotLoaded, Say } from "./say";
import { Sheet } from "./sheet";

type Sort = { key: string; dir: SortDir };

export interface ListPageProps<R> {
  title: string;
  /** "asset", "assets" */
  nouns: Nouns;
  /** Inside a page that has a title of its own, such as in a tab. */
  within?: boolean;
  /** What the list is for, when its title does not say it. */
  intro?: React.ReactNode;
  icon: LucideIcon;

  state: ListState;
  onState: (state: ListState) => void;
  /** The order it has before a person chooses one. */
  startSort: Sort;

  /** The rows of this page. */
  rows: R[];
  rowOf: (row: R) => ListRow;
  /** How many match in all. */
  total: number;
  /** The count stopped at `total`: there are more. */
  atLeast?: boolean;
  /** How many there are without search and filters. */
  all?: number;
  allAtLeast?: boolean;
  perPage?: number;
  /** searching: the rows shown are the ones from before. */
  load?: "loading" | "failed" | "searching";
  onAgain?: () => void;
  pageFailed?: boolean;

  columns: ListColumn<R>[];
  /** What the first column is called. */
  nameLabel?: string;
  filters?: ListFilter[];
  searchLabel: string;
  /** Rows can also be shown as pictures. */
  pictures?: boolean;
  views?: ListViews;
  /** The one main thing to do here. */
  action?: React.ReactNode;
  /** What else is done with the whole list: copy a link to it, download it. */
  more?: Action[][];
  selection?: ListSelection;
  /** Something about the whole list, above its rows. */
  notes?: React.ReactNode;
  /** Why there is nothing yet, and what puts something here. */
  empty: React.ReactNode;
}

const inline = (width: number) => {
  if (width < 730) return 1;
  if (width < 780) return 2;
  return width < 1070 ? 3 : 6;
};

const anyChosen = (selection?: ListSelection) => selection !== undefined && selection.ids.size > 0;
const bestFirst = (state: ListState) => state.q.trim() !== "" && state.sort === null;
const sortNow = (state: ListState, start: Sort) => (bestFirst(state) ? null : (state.sort ?? start));
const showsPictures = ({ pictures, state }: { pictures?: boolean; state: ListState }, phone: boolean) => Boolean(pictures) && state.layout === "pictures" && !phone;

/** What the page and its parts work from, worked out once. */
function useList<R>({ filters = [], nameLabel = "Name", perPage = 50, ...props }: ListPageProps<R>, box: React.RefObject<HTMLElement | null>) {
  const { state, onState, columns, rows, rowOf, startSort, selection, total, load } = props;
  const phone = useIsMobile();
  const width = useElementWidth(box, 1000);
  const [asked, setAsked] = React.useState<string[]>([]);
  const [picking, setPicking] = React.useState(() => anyChosen(selection));
  const heading = React.useRef<HTMLHeadingElement>(null);
  const search = React.useRef<HTMLInputElement>(null);
  const fitted = useColumns(box, { columns, rows, nameOf: (r) => rowOf(r).name, state, asked, ticks: selection !== undefined });
  const narrowed = isNarrowed(state) || Boolean(selection?.only);
  const best = bestFirst(state);
  const change = (part: Partial<ListState>) => onState({ ...state, page: 1, ...part });
  return {
    ...props,
    phone, width, asked, setAsked, picking, setPicking, heading, search, fitted, narrowed, best, change,
    filters, nameLabel, perPage,
    sort: sortNow(state, startSort),
    picturesShown: showsPictures(props, phone),
    none: !load && total === 0 && !narrowed,
    onSort: (sort: Sort) => change({ sort }),
  };
}

type ListParts<R> = ReturnType<typeof useList<R>>;

/** The header, search, filters, columns, rows and pages that every list of the portal has. */
export function ListPage<R>(props: ListPageProps<R>) {
  const box = React.useRef<HTMLDivElement>(null);
  const list = useList(props, box);
  const settled = !props.load || props.load === "searching";
  return (
    <div ref={box} data-slot="list-page" className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <Head {...list} />
      {props.intro && <p className="max-w-[70ch] text-soft-foreground">{props.intro}</p>}
      {!list.none && <Tools {...list} />}
      <Used {...list} />
      {props.notes}
      {settled && !list.phone && !list.picturesShown && <SameEverywhere {...list} />}
      <Body {...list} />
      {settled && props.total > list.perPage && <Pages {...list} />}
      {settled && <Chosen {...list} />}
    </div>
  );
}

/** Says to the frame around the page that the title is drawn here. */
function PageTitle({ ref, children }: { ref: React.Ref<HTMLHeadingElement>; children: React.ReactNode }) {
  useOwnHeading();
  return <h1 ref={ref} tabIndex={-1} className="text-lg font-semibold wrap-anywhere outline-none">{children}</h1>;
}

function countLine<R>({ load, none, total, all, atLeast, allAtLeast, narrowed, best, nouns }: ListParts<R>) {
  if (load === "searching") return "Searching…";
  if (load || none) return "";
  return sayFound({ total, all, atLeast, allAtLeast, narrowed, best }, nouns);
}

function Head<R>(list: ListParts<R>) {
  const { title, within, heading, views, state, onState, nouns, action, more = [] } = list;
  const { view, changed } = findView(views, state);
  const name = <>{view?.name ?? title}{changed && <span className="font-normal text-muted-foreground"> changed</span>}</>;
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <div className="min-w-0 flex-1 basis-25">
        {within ? <h2 ref={heading} tabIndex={-1} className="text-base font-semibold wrap-anywhere outline-none">{name}</h2> : <PageTitle ref={heading}>{name}</PageTitle>}
        <div role="status" className="min-h-[1.45em] text-muted-foreground">{countLine(list)}</div>
      </div>
      <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
        {views && <ViewsMenu views={views} state={state} onState={onState} nouns={nouns} says={sayLook(list)} />}
        {action}
        <ActionMenu label="More for this list" groups={more} />
      </div>
    </div>
  );
}

const usedFilters = <R,>({ filters, state }: ListParts<R>) => filters.filter((f) => (state.filters[f.id]?.length ?? 0) > 0);

function sayLook<R>(list: ListParts<R>): string {
  const { state, sort, columns, nameLabel } = list;
  return [
    state.q.trim() && `Search: “${state.q.trim()}”`,
    ...usedFilters(list).map((f) => sayInUse(f, state.filters[f.id]!)),
    sort && sayOrder(columns, nameLabel, sort),
  ].filter(Boolean).join(" · ");
}

function setFilter<R>({ state, change }: ListParts<R>, id: string, values: string[]) {
  change({ filters: { ...state.filters, [id]: values } });
}

/** The filters that stand in the bar. A phone has room for one that is only on or off. */
const inBar = <R,>({ filters, phone, width }: ListParts<R>) => (phone ? filters.slice(0, 1).filter((f) => f.kind === "only") : filters.slice(0, inline(width)));

function Tools<R>(list: ListParts<R>) {
  const { filters, state, phone, change, search, searchLabel } = list;
  const beside = inBar(list);
  const rest = filters.filter((f) => !beside.includes(f));
  return (
    <div role="search" aria-label={`Search ${list.title}`} className="flex flex-wrap items-center gap-2">
      <SearchInput ref={search} type="search" aria-label={searchLabel} placeholder={searchLabel} value={state.q} onChange={(e) => change({ q: e.target.value })} className="min-w-55 flex-1 max-md:basis-full md:max-w-85" />
      {beside.map((f) => <FilterButton key={f.id} filter={f} chosen={state.filters[f.id] ?? []} onChange={(v) => setFilter(list, f.id, v)} />)}
      {(rest.length > 0 || phone) && <MoreFilters list={list} rest={rest} />}
      <span className="flex-1 max-md:basis-0" />
      {phone ? <SelectButton {...list} /> : <Layout {...list} />}
    </div>
  );
}

function MoreFilters<R>({ list, rest }: { list: ListParts<R>; rest: ListFilter[] }) {
  const [open, setOpen] = React.useState(false);
  const used = rest.filter((f) => (list.state.filters[f.id]?.length ?? 0) > 0).length;
  return (
    <>
      <Button type="button" variant="outline" aria-haspopup="dialog" className={cn(used > 0 && "border-primary bg-selected")} onClick={() => setOpen(true)}>
        {list.phone ? "Filters and sort" : "More filters"}
        {used > 0 && <span className="rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground">{used}<span className="sr-only"> chosen</span></span>}
      </Button>
      <FiltersSheet list={list} open={open} onClose={() => setOpen(false)} />
    </>
  );
}

/** On a phone the ticks take room, so they are there only while something is chosen. */
function SelectButton<R>({ selection, picking, setPicking }: ListParts<R>) {
  if (!selection) return null;
  return <Button type="button" variant="outline" aria-label={picking ? "Done selecting" : undefined} onClick={() => setPicking(!picking)}>{picking ? "Done" : "Select"}</Button>;
}

function Columns<R>({ columns, fitted, nameLabel, sort, startSort, onSort, state, onState, asked, setAsked }: ListParts<R>) {
  const turn = (column: ListColumn<R>, on: boolean) => {
    const flips = Boolean(column.hidden) === on;
    const others = state.flipped.filter((id) => id !== column.id);
    onState({ ...state, flipped: flips ? [...others, column.id] : others });
    setAsked([...(on ? [column.id] : []), ...asked.filter((id) => id !== column.id)]);
  };
  const reset = () => {
    setAsked([]);
    onState({ ...state, flipped: [] });
  };
  return <ColumnsButton columns={columns} fitted={fitted} nameLabel={nameLabel} sort={sort ?? startSort} onSort={onSort} onTurn={turn} onReset={reset} />;
}

function Layout<R>(list: ListParts<R>) {
  const { pictures, picturesShown, columns, nameLabel, sort, startSort, onSort, state, onState } = list;
  if (!pictures) return <Columns {...list} />;
  return (
    <>
      {!picturesShown && <Columns {...list} />}
      {picturesShown && <SortFields columns={columns} nameLabel={nameLabel} sort={sort ?? startSort} onSort={onSort} />}
      <SegmentedControl label="Layout" value={state.layout} onChange={(layout) => onState({ ...state, layout })} options={[{ value: "rows", label: "Rows", icon: ListIcon }, { value: "pictures", label: "Pictures", icon: LayoutGrid }]} />
    </>
  );
}

/** Every filter, and on a phone the order as well. What is chosen counts at once. */
function FiltersSheet<R>({ list, open, onClose }: { list: ListParts<R>; open: boolean; onClose: () => void }) {
  const { phone, filters, state, change, total, atLeast, nouns, columns, nameLabel, sort, startSort, onSort } = list;
  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={phone ? "Filters and sort" : "Filters"}
      dirty={false}
      startAt="title"
      footer={
        <>
          {chosenFilters(state) > 0 && <Button type="button" variant="outline" onClick={() => change({ filters: {} })}>Clear all</Button>}
          <Button type="button" onClick={onClose}>{total === 0 ? "Nothing matches" : `Show ${sayTotal(total, nouns, atLeast)}`}</Button>
        </>
      }
    >
      <section className="grid gap-1">
        <h3 className="font-semibold">Sort by</h3>
        <SortFields columns={columns} nameLabel={nameLabel} sort={sort ?? startSort} onSort={onSort} />
      </section>
      {filters.map((f) => (
        <section key={f.id}>
          <h3 className="font-semibold">{f.label}</h3>
          <FilterChoices filter={f} chosen={state.filters[f.id] ?? []} onChange={(v) => setFilter(list, f.id, v)} />
        </section>
      ))}
    </Sheet>
  );
}

/** Clears the search and every filter, and can be taken back. */
function clearAll<R>({ state, change, search, selection, onState }: ListParts<R>) {
  const before = state;
  selection?.onOnly?.(false);
  change({ q: "", filters: {}, view: null });
  search.current?.focus();
  toast({ text: "Search and filters cleared", undo: () => onState(before) });
}

function inUseNow<R>(list: ListParts<R>): InUse[] {
  const { state, selection, nouns } = list;
  const only = selection?.only ? [{ id: "only", label: `Selected ${nouns[1]}`, onRemove: () => selection.onOnly?.(false) }] : [];
  return [...only, ...usedFilters(list).map((f) => ({ id: f.id, label: sayInUse(f, state.filters[f.id]!), onRemove: () => setFilter(list, f.id, []) }))];
}

function Used<R>(list: ListParts<R>) {
  const { state, onState, views, search } = list;
  const { view, changed } = findView(views, state);
  const items = inUseNow(list);
  const several = items.length > (state.q.trim() ? 0 : 1);
  if (items.length === 0 && !changed) return null;
  return (
    <FiltersInUse items={items} onClear={several ? () => clearAll(list) : undefined} onEmpty={() => search.current?.focus()}>
      {view && changed && views && <ViewChanged views={views} view={view} state={state} onState={onState} />}
    </FiltersInUse>
  );
}

const LONGEST_SAID = 80;
const short = (text: string) => (text.length > LONGEST_SAID ? `${text.slice(0, LONGEST_SAID - 1).replace(/\s+\S*$/, "")}…` : text);

function SameEverywhere<R>({ fitted, rows, state }: ListParts<R>) {
  const said = (fitted as FittedColumns<R>).same.filter((c) => !state.filters[c.id]?.length);
  if (said.length === 0 || rows.length === 0) return null;
  return <p className="text-muted-foreground wrap-anywhere">On every row: {said.map((c) => `${c.label} ${short(c.text(rows[0]!)) || "none"}`).join(" · ")}</p>;
}

function Body<R>(list: ListParts<R>) {
  const { load, title, nouns, onAgain, none, icon, empty, action, total, picturesShown } = list;
  const card = "rounded-lg border bg-card";
  if (load === "loading") return <div className={cn(card, "px-3.5")}><Loading label={`Loading ${nouns[1]}`} onRestart={onAgain}><LoadingRows rows={8} /></Loading></div>;
  if (load === "failed") return <div className={cn(card, "px-5")}><NotLoaded what={title} still={list.narrowed ? "Your search and filters are kept." : undefined} onRetry={onAgain} /></div>;
  if (none) return <div className={cn(card, "px-5")}><Say icon={icon} title={`No ${nouns[1]} yet`} actions={action}>{empty}</Say></div>;
  if (total === 0) return <div className={cn(card, "px-5")}><NoMatch {...list} /></div>;
  return picturesShown ? <Rows {...list} /> : <div className={cn(card, "relative overflow-clip")}><Rows {...list} /></div>;
}

/** Nothing matches: what was asked for, and the ways to ask for less. */
function NoMatch<R>(list: ListParts<R>) {
  const { nouns, state, selection } = list;
  const used = usedFilters(list);
  const asked = [state.q.trim() && `“${state.q.trim()}”`, ...used.map((f) => sayInUse(f, state.filters[f.id]!)), selection?.only && "only what you selected"].filter(Boolean);
  const single = asked.length === 1 && used.length === 1;
  return (
    <Say
      icon={Search}
      title={`No ${nouns[0]} matches`}
      actions={
        <>
          <Button type="button" onClick={() => clearAll(list)}>{single ? `Show all ${nouns[1]}` : "Clear all"}</Button>
          {!single && used.slice(0, 2).map((f) => <Button key={f.id} type="button" variant="outline" onClick={() => { setFilter(list, f.id, []); list.search.current?.focus(); }}>Remove {f.label.toLowerCase()}</Button>)}
        </>
      }
    >
      {asked.join(", ")}
    </Say>
  );
}

/** What choosing rows does, or nothing where that is not possible now. */
function usePicking<R>({ rows, rowOf, selection, phone, picking }: ListParts<R>): Pick<RowsProps<R>, "chosen" | "onPick" | "onPickAll"> {
  const last = React.useRef<string | undefined>(undefined);
  const ids = rows.map((r) => rowOf(r).id);
  if (!selection) return { chosen: NONE };
  if (phone && !picking) return { chosen: selection.ids };
  return {
    chosen: selection.ids,
    onPick: (id, range) => {
      selection.onChange(pick(ids, selection.ids, id, range ? last.current : undefined));
      last.current = id;
    },
    onPickAll: () => selection.onChange(pickPage(ids, selection.ids)),
  };
}

const NONE: ReadonlySet<string> = new Set();

/** The order a heading gives: the other way round when the list is already in its order. */
function pressed<R>(columns: ListColumn<R>[], now: Sort | null, key: string): Sort {
  if (now?.key === key) return { key, dir: now.dir === "asc" ? "desc" : "asc" };
  return { key, dir: startsAt(columns.find((c) => c.id === key)?.order ?? "text") };
}

function Rows<R>(list: ListParts<R>) {
  const { rows, rowOf, state, fitted, nameLabel, sort, onSort, columns, load } = list;
  const shared: RowsProps<R> = { rows, rowOf, find: state.q.trim(), ...usePicking(list) };
  const table = <TableRows {...shared} fitted={fitted} nameLabel={nameLabel} sort={sort} onSort={(key) => onSort(pressed(columns, sort, key))} />;
  const small = list.phone ? <PhoneRows {...shared} /> : table;
  return (
    <div aria-busy={load === "searching" || undefined}>
      {load === "searching" && <ProgressBar share={null} label="Searching" />}
      <span role="status" className="sr-only">{state.sort && sayOrder(columns, nameLabel, state.sort)}</span>
      {list.picturesShown ? <PictureRows {...shared} /> : small}
    </div>
  );
}

function Pages<R>({ title, state, onState, perPage, total, atLeast, pageFailed, heading }: ListParts<R>) {
  const go = (page: number) => {
    onState({ ...state, page });
    // The next page starts at its top, with the cursor there.
    heading.current?.focus();
    heading.current?.scrollIntoView?.({ block: "nearest" });
  };
  return <Pager label={`Pages of ${title}`} page={state.page} perPage={perPage} total={total} atLeast={atLeast} failed={pageFailed} onPage={go} />;
}

function Chosen<R>({ title, selection, rows, rowOf, total, atLeast, narrowed, nouns, heading, setPicking }: ListParts<R>) {
  if (!selection || selection.ids.size === 0) return null;
  const here = rows.filter((r) => selection.ids.has(rowOf(r).id)).length;
  const clear = () => {
    selection.onOnly?.(false);
    selection.onChange(new Set());
    setPicking(false);
    heading.current?.focus();
  };
  return <ChosenBar title={title} selection={selection} here={here} whole={here === rows.length} total={total} atLeast={atLeast} narrowed={narrowed} nouns={nouns} onClear={clear} />;
}

export type { ListColumn, ListFilter, ListRow, ListSelection, ListViews };
