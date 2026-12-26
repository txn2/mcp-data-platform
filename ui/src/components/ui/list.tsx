import * as React from "react";
import { LayoutGrid, Link, List as ListIcon, ListFilter as ListFilterIcon, Search, TriangleAlert, type LucideIcon } from "lucide-react";

import { Pager } from "@/components/patterns/Pager";
import { PaneButton } from "@/components/patterns/PaneButton";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { useElementWidth } from "@/hooks/useElementWidth";
import { useFoldedBar } from "@/hooks/useFolded";
import { useIsMobile } from "@/hooks/useIsMobile";
import { copyLink } from "@/lib/copyLink";
import { chosenFilters, EMPTY_LIST, isNarrowed, pick, pickPage, sayFound, sayTotal, startsAt, type ListState, type Nouns, type SortDir } from "@/lib/list";
import { useOwnHeading } from "@/lib/pageHeading";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { ActionMenu, type Action } from "./action-menu";
import { Button } from "./button";
import { ProgressBar } from "./job";
import { COUNT_ROOM, layoutOf, underTabs } from "./list-place";
import { ChosenBar, type ListSelection } from "./list-chosen";
import { ColumnsButton, SortFields, useColumns, type ListColumn } from "./list-columns";
import { inDays } from "./list-days";
import { FilterButton, FilterChoices, FiltersInUse, sayInUse, type InUse, type ListFilter } from "./list-filters";
import { PhoneRows, PictureRows, sayOrder, TableRows, WaitingRows, type ListRow, type RowsProps } from "./list-rows";
import { findView, ViewChanged, ViewsMenu, type ListViews } from "./list-views";
import { Loading, NotLoaded, Say } from "./say";
import { Sheet } from "./sheet";

type Sort = { key: string; dir: SortDir };

export interface ListPageProps<R> {
  title: string;
  /** "asset", "assets" */
  nouns: Nouns;
  /** What did not load, where the title names more than this list. */
  holds?: string;
  /** Inside a page that has a title of its own. "tab": the name of the tab says what the list is, so it is not repeated. "bar": the same, and the parts stand in its place. */
  within?: boolean | "tab" | "bar";
  /** All filters go behind one button, after the page's own `tools`, where they would take a second line. */
  folds?: boolean;
  /** What the list is for, when its title does not say it. */
  intro?: React.ReactNode;
  /** What needs attention in the list. It is known with the rows, so it stands in the line of the count, which has its place from the start. */
  heed?: React.ReactNode;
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
  /** How many of `total` stand first on the first page and are on no other, such as the folders of a folder. */
  unpaged?: number;
  /** searching: the rows shown are the ones from before. refused: the server does not know what the address asks for. */
  load?: "loading" | "failed" | "refused" | "searching";
  /** The server's sentence, where it refused because reading this much takes too long. */
  tooMuch?: string;
  onAgain?: () => void;
  pageFailed?: boolean;
  /** Rows that arrived since the list was read, and what shows them. */
  fresh?: { count: number; onShow: () => void };
  /** false where a search keeps the order of the list, and does not put the best match first. */
  ranked?: boolean;
  /** The row that is open beside the list. The cursor goes back to it. */
  open?: string | null;

  columns: ListColumn<R>[];
  /** What the first column is called. */
  nameLabel?: string;
  /** false where the server cannot put the list in the order of its names. */
  nameSorts?: boolean;
  filters?: ListFilter[];
  searchLabel: string;
  /** Rows can also be shown as pictures. */
  pictures?: boolean;
  /** The page's own ways to show the rows, in place of "List" and "Grid". */
  layouts?: React.ReactNode;
  /** On a phone the line of facts under a name is not cut. */
  wraps?: boolean;
  views?: ListViews;
  /** The one main thing to do here. */
  action?: React.ReactNode;
  /** Beside the filters: a way to narrow the list that is the page's own. */
  tools?: React.ReactNode;
  /** Set while `tools` narrow the list by something that is not in `state`: what by, "attributes", and what takes it off. */
  narrowedBy?: { name: string; onClear: () => void };
  /** Between the title and the search: which part of the list is shown. */
  parts?: React.ReactNode;
  /** The filter that `parts` sets. It says which list this is, so it narrows nothing, and clearing leaves it. */
  partFilter?: string;
  /** What else is done with the whole list, after "Copy link": download it. */
  more?: Action[][];
  selection?: ListSelection;
  /** Something about the whole list, above its rows. */
  notes?: React.ReactNode;
  /** In place of the rows: the same things drawn another way, such as over time. There are no columns, ticks or pages then. */
  drawing?: React.ReactNode;
  /** Why there is nothing yet, and what puts something here. */
  empty: React.ReactNode;
  /** In place of "No assets yet". */
  emptyTitle?: string;
}

const inline = (width: number) => {
  if (width < 730) return 1;
  if (width < 780) return 2;
  return width < 1060 ? 3 : 6;
};

const anyChosen = (selection?: ListSelection) => selection !== undefined && selection.ids.size > 0;
const bestFirst = (state: ListState, ranked: boolean) => ranked && state.q.trim() !== "" && state.sort === null;
const showsPictures = ({ pictures, state }: { pictures?: boolean; state: ListState }, phone: boolean) => Boolean(pictures) && state.layout === "pictures" && !phone;

/** The order the list is in now: null while the best match is first. */
function sortNow({ state, startSort, ranked = true }: Pick<ListPageProps<never>, "state" | "startSort" | "ranked">) {
  return bestFirst(state, ranked) ? null : (state.sort ?? startSort);
}

/** The filters a person narrowed the list with, and what is left when they are cleared. */
function withoutPart({ state, partFilter = "" }: { state: ListState; partFilter?: string }) {
  const { [partFilter]: part, ...filters } = state.filters;
  return { filters, cleared: part?.length ? { [partFilter]: part } : {} };
}

/** Whether something keeps rows out of the list: the search, a filter, the page's own filter or "selected items only". */
const showsPart = (props: Pick<ListPageProps<never>, "state" | "partFilter" | "selection" | "narrowedBy">) =>
  isNarrowed({ q: props.state.q, filters: withoutPart(props).filters }) || Boolean(props.selection?.only || props.narrowedBy);

/** A filter that is on or off is named by itself, so its one value says "Yes" and not how the server spells it. */
const sayYes = (f: ListFilter): ListFilter => (f.kind === "only" ? { ...f, options: f.options.map((o) => (o.label ? o : { ...o, label: "Yes" })) } : f);

/** What the page and its parts work from, worked out once. */
function useList<R>({ filters = [], nameLabel = "Name", nameSorts = true, perPage = 50, ...props }: ListPageProps<R>, box: React.RefObject<HTMLElement | null>) {
  const { state, onState, selection, total, load } = props;
  const sort = sortNow(props);
  const { columns, rowOf } = inDays(props.columns, props.rowOf, sort?.key);
  const phone = useIsMobile();
  const width = useElementWidth(box, 1000);
  const [asked, setAsked] = React.useState<string[]>([]);
  const [picking, setPicking] = React.useState(() => anyChosen(selection));
  const heading = React.useRef<HTMLHeadingElement>(null);
  const search = React.useRef<HTMLInputElement>(null);
  const fitted = useColumns(box, { columns, state, asked, ticks: selection !== undefined });
  const narrowed = showsPart(props);
  const none = !load && total === 0 && !narrowed;
  const change = (part: Partial<ListState>) => onState({ ...state, page: 1, ...part });
  return {
    ...props,
    columns, rowOf, sort,
    phone, width, asked, setAsked, picking, setPicking, heading, search, fitted, narrowed, best: sort === null, change,
    filters: filters.map(sayYes), nameLabel, nameSorts, perPage,
    picturesShown: showsPictures(props, phone),
    none,
    ...layoutOf(props, { none, phone, width }),
    onSort: (sort: Sort) => change({ sort }),
  };
}

/** Narrows the list to what one of its rows says. The cursor goes to the mark that takes it off again. */
function useOnly<R>(box: React.RefObject<HTMLElement | null>, list: ListParts<R>) {
  const next = React.useRef<string | null>(null);
  const { rows } = list;
  React.useEffect(() => {
    if (next.current) box.current?.querySelector<HTMLElement>(`[data-chip="${CSS.escape(next.current)}"]`)?.focus();
    next.current = null;
  }, [rows, box]);
  return (filter: string, value: string) => {
    next.current = filter;
    setFilter(list, filter, [value]);
  };
}

/** Closing the row beside the list gives the cursor back to it, also when the reader has moved on to another one. */
function useBackToRow<R>(box: React.RefObject<HTMLElement | null>, { open, heading }: ListParts<R>) {
  const last = React.useRef<string | null>(null);
  React.useEffect(() => {
    const closed = open ? null : last.current;
    last.current = open ?? null;
    if (closed) (box.current?.querySelector<HTMLElement>(`[data-row="${CSS.escape(closed)}"] a`) ?? heading.current)?.focus();
  }, [open, box, heading]);
}

type ListParts<R> = ReturnType<typeof useList<R>>;

/** The header, search, filters, columns, rows and pages that every list of the portal has. */
export function ListPage<R>(props: ListPageProps<R>) {
  const box = React.useRef<HTMLDivElement>(null);
  const list = useList(props, box);
  const settled = !props.load || props.load === "searching";
  useBackToRow(box, list);
  const onOnly = useOnly(box, list);
  return (
    <div ref={box} data-slot="list-page" className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <Top {...list} />
      <Used {...list} />
      <Fresh {...list} />
      {/* On a phone there is no room beside the title. It comes with the rows, right above them. */}
      {list.phone && props.heed && <div className="grid gap-1 text-soft-foreground">{props.heed}</div>}
      {props.notes}
      <Body {...list} onOnly={onOnly} />
      {settled && <Pages {...list} />}
      {settled && <Chosen {...list} />}
    </div>
  );
}

/** What stands above the rows. Under tabs the search comes first and what is found after it. */
function Top<R>(list: ListParts<R>) {
  const under = list.oneRow || list.bare;
  return (
    <>
      {!under && <Head {...list} />}
      {list.intro && <div className="max-w-[70ch] text-soft-foreground">{list.intro}</div>}
      {list.within !== "bar" && list.parts}
      {!list.none && <Tools {...list} />}
      {under && <Named {...list} parts={undefined} />}
    </>
  );
}

/** Says to the frame around the page that the title is drawn here. */
function PageTitle({ ref, children }: { ref: React.Ref<HTMLHeadingElement>; children: React.ReactNode }) {
  useOwnHeading();
  return <h1 ref={ref} tabIndex={-1} className="text-lg font-semibold wrap-anywhere outline-none">{children}</h1>;
}

function countLine<R>({ load, none, total, all, atLeast, allAtLeast, narrowed, narrowedBy, best, nouns }: ListParts<R>) {
  if (load === "searching") return "Searching…";
  if (load === "loading") return "Loading…";
  if (load || none) return "";
  // How many there are without the page's own filter is not known.
  return sayFound({ total, all: narrowedBy ? undefined : all, atLeast, allAtLeast, narrowed, best }, nouns);
}

/** What the list is, how many it has, and what stands in place of its name. */
function Named<R>(list: ListParts<R>) {
  const { title, within, heading, views, state, parts, heed, phone } = list;
  const { view, changed } = findView(views, state);
  const name = <>{view?.name ?? title}{changed && <span className="font-normal text-muted-foreground"> changed</span>}</>;
  const count = (
    <div className={cn("flex flex-wrap gap-x-3 text-muted-foreground", COUNT_ROOM[`${list.bare}`])}>
      <div role="status">{countLine(list)}</div>
      {!phone && heed}
    </div>
  );
  if (underTabs(within)) {
    return (
      <div className="flex min-w-0 flex-1 basis-25 flex-wrap items-center gap-x-3 gap-y-1 max-md:contents">
        {within === "bar" && parts && <div className="max-md:basis-full">{parts}</div>}
        <h2 ref={heading} tabIndex={-1} className={cn("font-semibold wrap-anywhere outline-none", !view && "sr-only")}>{name}</h2>
        {count}
      </div>
    );
  }
  return (
    <div className="min-w-0 flex-1 basis-25">
      {within ? <h2 ref={heading} tabIndex={-1} className="text-base font-semibold wrap-anywhere outline-none">{name}</h2> : <PageTitle ref={heading}>{name}</PageTitle>}
      {count}
    </div>
  );
}

function Head<R>(list: ListParts<R>) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Named {...list} />
      <div className="ml-auto flex flex-wrap items-center justify-end gap-2">{!list.within && <PaneButton />}<ForAll {...list} /></div>
    </div>
  );
}

/** What is done with the whole list: how it is laid out, its views, the page's own button and the rest. */
function ForAll<R>(list: ListParts<R>) {
  const { views, state, onState, nouns, action, layouts, more = [] } = list;
  return (
    <>
      {layouts}
      {views && <ViewsMenu views={views} state={state} onState={onState} nouns={nouns} says={sayLook(list)} />}
      {action}
      <ActionMenu label="More actions for this list" groups={[[{ id: "link", label: "Copy link", hint: "Includes the search, filters and sort order", icon: Link, onSelect: () => copyLink(window.location.href) }], ...more]} />
    </>
  );
}

function Fresh<R>({ fresh, nouns, change, heading, load }: ListParts<R>) {
  if (!fresh?.count || load) return null;
  const show = () => {
    change({});
    fresh.onShow();
    heading.current?.focus();
  };
  return <div role="status"><Button type="button" variant="outline" onClick={show}>Show {plural(fresh.count, `new ${nouns[0]}`, `new ${nouns[1]}`)}</Button></div>;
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
const inBar = <R,>({ filters, phone, width: all, tools, pictures, oneRow, parts, action }: ListParts<R>) => {
  const beside = oneRow ? 160 + (parts ? 180 : 0) + (action ? 140 : 0) : 0;
  const width = all - (tools ? 100 : 0) - (pictures ? 80 : 0) - beside;
  const own = filters.filter((f) => !f.elsewhere);
  return phone ? own.slice(0, 1).filter((f) => f.kind === "only") : own.slice(0, inline(width));
};

const partsInBar = <R,>({ within, parts }: ListParts<R>) => (within === "bar" ? parts : null);

const AtEnd = <R,>(list: ListParts<R>) => (
  <div className="ml-auto flex flex-wrap items-center justify-end gap-2 empty:hidden">{list.phone ? <SelectButton {...list} /> : <Layout {...list} />}{list.oneRow && <ForAll {...list} />}</div>
);

function Tools<R>(list: ListParts<R>) {
  const { filters, state, phone, change, search, searchLabel, tools, drawing, width, folds, oneRow } = list;
  const { bar, folded, open, setOpen } = useFoldedBar((Boolean(folds) || oneRow) && !phone, width, filters.map((f) => f.id).join(), filters);
  const beside = folded ? [] : inBar(list);
  const rest = filters.filter((f) => !beside.includes(f) && !f.elsewhere);
  const more = (rest.length > 0 || (phone && !drawing)) && <MoreFilters list={list} rest={rest} all={folded} open={open} onOpen={() => setOpen(true)} />;
  return (
    <div ref={bar} role="search" aria-label={`Search ${list.title}`} className="flex flex-wrap items-center gap-2">
      {oneRow && partsInBar(list)}
      <SearchInput ref={search} type="search" aria-label={searchLabel} placeholder={searchLabel} value={state.q} onChange={(e) => change({ q: e.target.value })} className="min-w-55 flex-1 max-md:basis-full md:max-w-85 md:grow-20" />
      {beside.map((f) => <FilterButton key={f.id} filter={f} chosen={state.filters[f.id] ?? []} onChange={(v) => setFilter(list, f.id, v)} />)}
      {!folded && more}
      {tools}
      {folded && more}
      <AtEnd {...list} />
      <FiltersSheet list={list} open={open} onClose={() => setOpen(false)} />
    </div>
  );
}

/** What the button says that opens every filter. */
const filtersWord = (phone: boolean, all: boolean) => {
  if (phone) return "Filters and sort";
  return all ? "Filters" : "More filters";
};

function MoreFilters<R>({ list, rest, all, open, onOpen }: { list: ListParts<R>; rest: ListFilter[]; all: boolean; open: boolean; onOpen: () => void }) {
  const used = rest.filter((f) => (list.state.filters[f.id]?.length ?? 0) > 0).length;
  return (
    <Button type="button" variant="outline" aria-haspopup="dialog" aria-expanded={open} className={cn(used > 0 && "border-primary bg-selected")} onClick={onOpen}>
      {all && <ListFilterIcon aria-hidden />}
      {filtersWord(list.phone, all)}
      {used > 0 && <span className="rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground">{used}<span className="sr-only"> chosen</span></span>}
    </Button>
  );
}

/** On a phone the ticks take room, so they are there only while something is chosen. */
function SelectButton<R>({ selection, picking, setPicking, drawing }: ListParts<R>) {
  if (!selection || drawing) return null;
  return <Button type="button" variant="outline" aria-label={picking ? "Done selecting" : undefined} onClick={() => setPicking(!picking)}>{picking ? "Done" : "Select"}</Button>;
}

function Columns<R>({ columns, fitted, nameLabel, nameSorts, sort, startSort, onSort, state, onState, asked, setAsked }: ListParts<R>) {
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
  return <ColumnsButton columns={columns} fitted={fitted} nameLabel={nameLabel} nameSorts={nameSorts} sort={sort ?? startSort} onSort={onSort} onTurn={turn} onReset={reset} />;
}

function Layout<R>(list: ListParts<R>) {
  const { pictures, picturesShown, drawing, columns, nameLabel, nameSorts, sort, startSort, onSort, state, onState, layouts } = list;
  if (drawing) return null;
  if (!pictures) return <Columns {...list} />;
  return (
    <>
      {!picturesShown && <Columns {...list} />}
      {picturesShown && <SortFields columns={columns} nameLabel={nameLabel} nameSorts={nameSorts} sort={sort ?? startSort} onSort={onSort} />}
      {!layouts && <SegmentedControl label="Layout" value={state.layout} onChange={(layout) => onState({ ...state, layout })} options={[{ value: "rows", label: "List", icon: ListIcon }, { value: "pictures", label: "Grid", icon: LayoutGrid }]} />}
    </>
  );
}

/** Every filter, and on a phone the order as well. What is chosen counts at once. */
function FiltersSheet<R>({ list, open, onClose }: { list: ListParts<R>; open: boolean; onClose: () => void }) {
  const { phone, filters, state, change, total, atLeast, nouns, columns, nameLabel, nameSorts, sort, startSort, onSort, drawing } = list;
  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={phone ? "Filters and sort" : "Filters"}
      dirty={false}
      startAt="title"
      footer={
        <>
          {chosenFilters(withoutPart(list)) > 0 && <Button type="button" variant="outline" onClick={() => change({ filters: withoutPart(list).cleared })}>Clear all</Button>}
          <Button type="button" onClick={onClose}>{total === 0 ? "No results" : `Show ${sayTotal(total, nouns, atLeast)}`}</Button>
        </>
      }
    >
      {!drawing && (
        <section className="grid gap-1">
          <h3 className="font-semibold">Sort by</h3>
          <SortFields columns={columns} nameLabel={nameLabel} nameSorts={nameSorts} sort={sort ?? startSort} onSort={onSort} />
        </section>
      )}
      {filters.filter((f) => !f.elsewhere).map((f) => (
        <section key={f.id}>
          <h3 className="font-semibold">{f.label}</h3>
          <FilterChoices filter={f} chosen={state.filters[f.id] ?? []} onChange={(v) => setFilter(list, f.id, v)} />
        </section>
      ))}
    </Sheet>
  );
}

/** Clears the search and every filter, and can be taken back. */
function clearAll<R>(list: ListParts<R>) {
  const { state: before, change, search, selection, onState } = list;
  selection?.onOnly?.(false);
  change({ q: "", filters: withoutPart(list).cleared, view: null });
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

type WithOnly<R> = ListParts<R> & Pick<RowsProps<R>, "onOnly">;

function Body<R>(list: WithOnly<R>) {
  const { load, holds, title, nouns, onAgain, none, icon, empty, emptyTitle, action, total } = list;
  const card = "rounded-lg border bg-card";
  if (load === "loading") return <Loading label={`Loading ${nouns[1]}`} onRestart={onAgain}><Waiting {...list} /></Loading>;
  if (load === "failed") return <div className={cn(card, "px-5")}><NotLoaded what={holds ?? title} still={list.narrowed ? "Your search and filters are kept." : undefined} onRetry={onAgain} /></div>;
  if (load === "refused") return <div className={cn(card, "px-5")}><Refused {...list} /></div>;
  if (none) return <div className={cn(card, "px-5")}><Say icon={icon} title={emptyTitle ?? `No ${nouns[1]} yet`} actions={action}>{empty}</Say></div>;
  if (total === 0) return <div className={cn(card, "px-5")}><NoMatch {...list} /></div>;
  return <Found {...list} />;
}

/** The headings that will stand there, with grey bars in place of the rows. */
function Waiting<R>({ fitted, nameLabel, phone, picturesShown, drawing, selection, picking }: ListParts<R>) {
  return <div className={cn(!picturesShown && "overflow-clip rounded-lg border bg-card")}><WaitingRows fitted={fitted} nameLabel={nameLabel} as={drawing ? "drawing" : picturesShown ? "pictures" : phone ? "phone" : "table"} ticks={selection !== undefined && (!phone || picking)} /></div>;
}

function Found<R>(list: WithOnly<R>) {
  if (list.drawing) return <div aria-busy={list.load === "searching" || undefined}>{list.drawing}</div>;
  return list.picturesShown ? <Rows {...list} /> : <div className="relative overflow-clip rounded-lg border bg-card"><Rows {...list} /></div>;
}

/** An old or mistyped link, where asking again would be refused again, or more than can be read in time. */
function Refused<R>({ nouns, onState, search, tooMuch, onAgain }: ListParts<R>) {
  const start = () => {
    onState(EMPTY_LIST);
    search.current?.focus();
  };
  if (tooMuch) return <Say error icon={TriangleAlert} title={`These ${nouns[1]} could not be loaded`} actions={<Button type="button" variant="outline" onClick={onAgain}>Try again</Button>}>{tooMuch}</Say>;
  return (
    <Say error icon={TriangleAlert} title="This link is outdated" actions={<Button type="button" onClick={start}>Show all {nouns[1]}</Button>}>
      A filter or sort order in the link no longer exists, or the search is too long.
    </Say>
  );
}

/** What the button clears. The page's own filter has a button of its own. */
function clearWords(single: boolean, byOwn: boolean, nouns: Nouns) {
  if (byOwn) return "Clear search and filters";
  return single ? `Show all ${nouns[1]}` : "Clear all";
}

/** Nothing matches: what was asked for, and the ways to ask for less. */
function NoMatch<R>(list: ListParts<R>) {
  const { nouns, state, selection, narrowedBy } = list;
  const used = usedFilters(list);
  const asked = [state.q.trim() && `“${state.q.trim()}”`, ...used.map((f) => sayInUse(f, state.filters[f.id]!)), selection?.only && "selected items only"].filter(Boolean);
  const single = asked.length === 1 && used.length === 1;
  const byOwn = narrowedBy !== undefined;
  return (
    <Say
      icon={Search}
      title={`No matching ${nouns[1]}`}
      actions={
        <>
          {(asked.length > 0 || !byOwn) && <Button type="button" onClick={() => clearAll(list)}>{clearWords(single, byOwn, nouns)}</Button>}
          {byOwn && <Button type="button" variant="outline" onClick={() => { narrowedBy.onClear(); list.search.current?.focus(); }}>Remove {narrowedBy.name}</Button>}
          {!single && used.slice(0, 2).map((f) => <Button key={f.id} type="button" variant="outline" onClick={() => { setFilter(list, f.id, []); list.search.current?.focus(); }}>Remove {f.label.toLowerCase()}</Button>)}
        </>
      }
    >
      {[...asked, narrowedBy?.name].filter(Boolean).join(", ")}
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

function Rows<R>(list: WithOnly<R>) {
  const { rows, rowOf, state, fitted, nameLabel, nameSorts, onOnly, sort, onSort, columns, load, open, wraps } = list;
  const shared: RowsProps<R> = { rows, rowOf, find: state.q.trim(), open, wraps, onOnly, ...usePicking(list) };
  const table = <TableRows {...shared} fitted={fitted} nameLabel={nameLabel} nameSorts={nameSorts} sort={sort} onSort={(key) => onSort(pressed(columns, sort, key))} />;
  const small = list.phone ? <PhoneRows {...shared} /> : table;
  return (
    <div aria-busy={load === "searching" || undefined}>
      {load === "searching" && <ProgressBar share={null} label="Searching" />}
      <span role="status" className="sr-only">{state.sort && sayOrder(columns, nameLabel, state.sort)}</span>
      {list.picturesShown ? <PictureRows {...shared} /> : small}
    </div>
  );
}

function Pages<R>({ title, state, onState, perPage, total: all, unpaged = 0, atLeast, pageFailed, heading, drawing }: ListParts<R>) {
  const total = all - unpaged;
  if (drawing || total <= perPage) return null;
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
