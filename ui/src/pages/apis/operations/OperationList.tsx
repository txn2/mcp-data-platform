import * as React from "react";
import { ChevronDown, ChevronRight, Search } from "lucide-react";

import { useGroupOperations, WHOLE, type Does, type Look, type Operation, type OperationGroup, type OperationPage, type OperationRef, type OperationSource } from "@/api/apis/operations";
import { MethodBadge } from "@/components/patterns/MethodBadge";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ProgressBar } from "@/components/ui/job";
import { openHere } from "@/components/ui/list-name";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";

/** Goes to one operation. The address says which, so it is a link. */
export interface Ways {
  hrefOf: (op: OperationRef) => string;
  onOpen: (op: OperationRef) => void;
}

export const nameOf = ({ summary, path }: Pick<Operation, "summary" | "path">): string => summary || path;

/** Whether the address, which may leave out the part, names this one. */
export const isSame = (a: OperationRef | null, b: OperationRef) => a !== null && a.id === b.id && (a.spec === "" || a.spec === b.spec);
const isNarrowed = ({ q, does }: Look) => q.trim() !== "" || does !== "";

interface ListProps extends Ways {
  source: OperationSource;
  page?: OperationPage;
  failed: boolean;
  /** The rows shown are the ones from before. */
  waits: boolean;
  onAgain: () => void;
  look: Look;
  onLook: (look: Look) => void;
  /** The one that is open beside the list. */
  current: OperationRef | null;
  /** The topic it is listed under, opened with it. */
  currentGroup?: string;
  /** A word to search for, in the empty search box. */
  example: string;
  /** What `under` of a group is called above its topics. Without it, it stands beside each topic. */
  headings?: Record<string, string>;
  /** Before the search. */
  start?: React.ReactNode;
}

const LEAST = 320;
const EDGE = 12;

/** The list ends where the window does, so that each of its rows can be scrolled to. */
function useRoom(list: React.RefObject<HTMLElement | null>) {
  React.useLayoutEffect(() => {
    const fit = () => {
      const { current } = list;
      if (current) current.style.setProperty("--room", `${Math.max(LEAST, window.innerHeight - current.getBoundingClientRect().top - EDGE)}px`);
    };
    fit();
    const sized = new ResizeObserver(fit);
    sized.observe(document.body);
    window.addEventListener("resize", fit);
    window.addEventListener("scroll", fit, { capture: true, passive: true });
    return () => {
      sized.disconnect();
      window.removeEventListener("resize", fit);
      window.removeEventListener("scroll", fit, { capture: true });
    };
  }, [list]);
}

/** The operations of one service: a search, those that read or change, and the topics. */
export function OperationList(props: ListProps) {
  const { page, look, onLook, example, start, waits } = props;
  const mixed = page !== undefined && page.reads > 0 && page.changes > 0;
  const n = sayCount;
  const card = React.useRef<HTMLElement>(null);
  useRoom(card);
  return (
    <section ref={card} aria-label="Operations" className="flex min-w-0 flex-col rounded-lg border bg-card lg:max-h-(--room)">
      <div className="grid gap-2 border-b p-3.5">
        <h2 id="operations" tabIndex={-1} className="font-semibold outline-none">Operations {page && <span className="font-normal text-muted-foreground">{n(page.all)}</span>}</h2>
        {start}
        <SearchInput type="search" aria-label="Search the operations" placeholder={`Search, for example “${example}”`} value={look.q} onChange={(e) => onLook({ ...look, q: e.target.value })} />
        {mixed && (
          <SegmentedControl<Does>
            label="What the operations do"
            className="w-full"
            value={look.does}
            onChange={(does) => onLook({ ...look, does })}
            options={[{ value: "", label: "All operations", text: "All" }, { value: "read", label: "Only those that read", text: `Read ${n(page.reads)}` }, { value: "change", label: "Only those that change data", text: `Change ${n(page.changes)}` }]}
          />
        )}
      </div>
      {waits && <ProgressBar share={null} label="Searching" />}
      <div data-scrolls className="min-h-0 flex-1 overflow-y-auto p-1.5" aria-busy={waits || undefined}><Rows {...props} /></div>
    </section>
  );
}

function Rows(props: ListProps) {
  const { page, failed, onAgain, look, onLook } = props;
  if (!page) return failed ? <NotLoaded small what="The operations" onRetry={onAgain} /> : <Loading label="Loading the operations"><LoadingRows rows={8} /></Loading>;
  return (
    <>
      <p role="status" className={cn("px-2 pt-1 text-muted-foreground", !isNarrowed(look) && "sr-only")}>{isNarrowed(look) && `${sayCount(page.total)} of ${plural(page.all, "operation")}`}</p>
      {page.total === 0
        ? <Say icon={Search} title="No operation fits" actions={<Button type="button" variant="outline" onClick={() => onLook({ q: "", does: "" })}>Show all operations</Button>}>Search for another word, for example a topic or a part of the path.</Say>
        : <Groups {...props} page={page} />}
    </>
  );
}

const FEW = 40;

/** A search opens every topic it finds something in, as long as the list came whole. */
const startsOpen = (page: OperationPage, look: Look) => page.total <= (isNarrowed(look) ? WHOLE : FEW);

/**
 * Which topics a person opened or closed. A new search starts over; the plain
 * list keeps its own. Opening an operation opens its topic again.
 */
function useTurned(look: Look, shown?: string) {
  const asked = isNarrowed(look) ? `${look.does}|${look.q}` : "";
  const [turned, setTurned] = React.useState<Record<string, Record<string, boolean>>>({});
  const [last, setLast] = React.useState(shown);
  if (shown !== last) {
    setLast(shown);
    const closed = Object.entries(turned[asked] ?? {}).filter(([group, open]) => open || !shown?.startsWith(`${group}|`));
    setTurned({ ...turned, [asked]: Object.fromEntries(closed) });
  }
  return {
    of: (group: string) => turned[asked]?.[group],
    turn: (group: string, open: boolean) => setTurned({ "": turned[""] ?? {}, [asked]: { ...turned[asked], [group]: open } }),
  };
}

function Groups(props: ListProps & { page: OperationPage }) {
  const { page, look, currentGroup, headings } = props;
  const { of, turn } = useTurned(look, currentGroup && `${currentGroup}|${props.current?.id}`);
  const several = !headings && new Set(page.groups.map((g) => g.under)).size > 1;
  const whole = page.items.length === page.total;
  return page.groups.map((g, i) => (
    <React.Fragment key={g.value}>
      {headings && g.under !== page.groups[i - 1]?.under && <h3 className="px-2 pt-2 pb-1 font-semibold">{headings[g.under]}</h3>}
      <Group
        {...props}
        group={g}
        part={several ? g.under : ""}
        rows={whole ? page.items.filter((o) => groupOf(o) === g.value) : undefined}
        open={of(g.value) ?? (startsOpen(page, look) || g.value === currentGroup)}
        onTurn={(open) => turn(g.value, open)}
      />
    </React.Fragment>
  ));
}

/** The topic an operation is listed under: the first of its topics. */
export const groupOf = (o: Pick<Operation, "for" | "spec" | "topics">): string => `${o.for ?? o.spec}|${o.topics[0] ?? ""}`;

const STEP = 50;

interface GroupProps extends ListProps {
  group: OperationGroup;
  /** The part it is in, where there are several. */
  part: string;
  /** All of its operations, when the list came whole. */
  rows?: Operation[];
  open: boolean;
  onTurn: (open: boolean) => void;
}

function Group(props: GroupProps) {
  const { group, part, rows, open, onTurn } = props;
  const Arrow = open ? ChevronDown : ChevronRight;
  const id = React.useId();
  return (
    <section>
      <h3>
        <Button type="button" variant="ghost" wrap aria-expanded={open} aria-controls={id} data-group={group.value} onClick={() => onTurn(!open)} className="w-full justify-start px-2 text-left text-link">
          <Arrow aria-hidden />
          <span className="min-w-0 wrap-anywhere">{part && <span className="font-normal text-muted-foreground">{part}, </span>}{group.topic || "Other"} <span className="font-normal text-muted-foreground">{sayCount(group.count)}</span></span>
        </Button>
      </h3>
      <div id={id} hidden={!open}>{open && (rows ? <Here {...props} rows={rows} /> : <Fetched {...props} />)}</div>
    </section>
  );
}

function Here({ rows, ...props }: GroupProps & { rows: Operation[] }) {
  const at = rows.findIndex((o) => isSame(props.current, o));
  const [more, setShown] = React.useState(STEP);
  const shown = Math.max(more, Math.ceil((at + 1) / STEP) * STEP);
  return <Some {...props} rows={rows.slice(0, shown)} total={rows.length} onMore={() => setShown(shown + STEP)} />;
}

function Fetched(props: GroupProps) {
  const { source, look, group, current, currentGroup } = props;
  const read = useGroupOperations(source, look, group.value, true);
  const { hasNextPage, isFetching, isError, fetchNextPage } = read;
  // The open one may stand further down than what came first.
  const missing = !isNarrowed(look) && group.value === currentGroup && !read.data?.pages.some((p) => p.items.some((o) => isSame(current, o)));
  React.useEffect(() => {
    if (missing && hasNextPage && !isFetching && !isError) void fetchNextPage();
  }, [missing, hasNextPage, isFetching, isError, fetchNextPage]);
  if (!read.data) return read.isError ? <NotLoaded small what="These operations" onRetry={() => void read.refetch()} /> : <Loading label="Loading the operations"><LoadingRows rows={4} /></Loading>;
  return <Some {...props} rows={read.data.pages.flatMap((p) => p.items)} total={group.count} busy={read.isFetchingNextPage} onMore={() => void read.fetchNextPage()} />;
}

function Some({ rows, total, busy, onMore, current, hrefOf, onOpen }: GroupProps & { rows: Operation[]; total: number; busy?: boolean; onMore: () => void }) {
  const list = React.useRef<HTMLUListElement>(null);
  const had = React.useRef(0);
  // The cursor goes on with the first of the new rows.
  React.useEffect(() => {
    if (had.current > 0 && rows.length > had.current) list.current?.querySelectorAll<HTMLElement>("a")[had.current]?.focus();
    had.current = 0;
  }, [rows.length]);
  const more = () => {
    had.current = rows.length;
    onMore();
  };
  return (
    <>
      <ul ref={list}>{rows.map((o) => <Row key={`${o.spec}|${o.id}`} op={o} on={isSame(current, o)} href={hrefOf(o)} onOpen={() => onOpen(o)} />)}</ul>
      {rows.length < total && <Button type="button" variant="link" busy={busy && "Loading…"} onClick={more}>Show {Math.min(STEP, total - rows.length)} more of {sayCount(total)}</Button>}
    </>
  );
}

/** Moves the list, and not the page, so that the row can be seen. */
function bringIntoView(row: HTMLElement | null) {
  const list = row?.closest<HTMLElement>("[data-scrolls]");
  if (!row || !list) return;
  const [a, b] = [row.getBoundingClientRect(), list.getBoundingClientRect()];
  if (a.top < b.top || a.bottom > b.bottom) list.scrollTop += a.top - b.top - (b.height - a.height) / 2;
}

function Row({ op, on, href, onOpen }: { op: Operation; on: boolean; href: string; onOpen: () => void }) {
  const row = React.useRef<HTMLAnchorElement>(null);
  React.useEffect(() => {
    if (on) bringIntoView(row.current);
  }, [on]);
  return (
    <li>
      <a
        ref={row}
        href={href}
        onClick={openHere(onOpen)}
        aria-current={on || undefined}
        data-operation={op.id}
        className={cn("flex min-h-control items-start gap-2.5 rounded-md border-l-3 border-transparent px-2 py-2 outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring", on && "border-link bg-muted")}
      >
        <MethodBadge method={op.method} />
        <span className="grid min-w-0 gap-0.5">
          <span className="line-clamp-2 font-semibold wrap-anywhere">{nameOf(op)}</span>
          {op.summary && <span className="line-clamp-2 text-muted-foreground wrap-anywhere">{op.path}</span>}
          {op.deprecated && <span className="text-muted-foreground">Will be removed by the vendor</span>}
        </span>
      </a>
    </li>
  );
}
