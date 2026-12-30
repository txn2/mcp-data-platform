import { useMemo, useState } from "react";
import { Plus, Search, SquareCheck } from "lucide-react";

import { type Board, type Epic, useBoard, useBoardHeld, type WorkItem } from "@/api/portal/hooks/work";
import { FilterRefused } from "@/components/attributes/AttributeChips";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { useIsMobile } from "@/hooks/useIsMobile";
import { plural } from "@/lib/values";
import { useAsked } from "../frame/useAsked";
import { ProjectFigures } from "../logs/ProjectFigures";
import type { PartProps } from "../words";
import { ArchiveClosedSheet } from "./ArchiveClosedSheet";
import { NewEpicSheet } from "./NewEpicSheet";
import { NewItemSheet } from "./NewItemSheet";
import { useDesk, type Desk } from "./useDesk";
import { useMe } from "./usePeople";
import { WorkArchive } from "./WorkArchive";
import { WorkBoard } from "./WorkBoard";
import { WorkList } from "./WorkList";
import { useSaidFilters, ViewSwitch, WorkTools } from "./WorkTools";
import { archiveAddress } from "./oldAddress";
import { filterKeys, fits, isFiltered, isShut, NO_FILTER, readFilter, readLook, readView, STATES, withKeys, type View, type WorkFilter } from "./workWords";

/** The work of a project: on a board, epic by epic, and what is archived (#3318, #3319). */
export function WorkPage({ project, may, location, onNavigate }: PartProps) {
  const view = readView(location);
  const look = readLook(location);
  const { data, isError, isFetching, refetch } = useBoard(project.id, look.all);
  const go = (keys: Record<string, string | string[]>) => onNavigate(withKeys(location, keys), { replace: true });
  const onView = (to: View) => onNavigate(viewAddress(location, to), { replace: true });
  const sheets = useSheets(project.id, data, location, onNavigate);

  if (view === "archive") return <WorkArchive project={project.id} epics={data?.epics ?? []} boss={may.lead} location={archiveAddress(location)} onView={onView} onNavigate={onNavigate} />;
  if (!data) {
    if (isError) return <Card className="px-5 py-0"><NotLoaded what="The work items" onRetry={() => { if (!isFetching) void refetch(); }} /></Card>;
    return <><div><ViewSwitch view={view} onView={onView} /></div><Waiting board={view === "board"} /></>;
  }
  return <Loaded board={data} view={view} location={location} go={go} onView={onView} onNew={sheets.open} onNavigate={onNavigate} sheets={sheets.drawn} leads={may.lead} />;
}

/** The archive starts with the epics and people chosen on the board. After that each keeps its own. */
function viewAddress(location: string, to: View): string {
  const f = readFilter(location);
  const plain = location.split("?")[0]!;
  if (to !== "archive") return withKeys(readView(location) === "archive" ? plain : location, { view: to === "list" ? to : "" });
  return withKeys(plain, { view: "archive", q: f.q, epic: f.epics, assignee: f.people, attr: f.attributes });
}

const ADDS = ["item", "epic"] as const;
const NO_EPICS: Epic[] = [];

/** A chosen epic is the one that new work belongs to. */
const onlyEpic = (epics: Epic[], { epics: [one, ...more] }: WorkFilter) => (more.length ? undefined : epics.find((e) => e.id === one && !isShut(e))?.id);

type Opened = "item" | "epic" | "closed" | null;

/** The forms of the page. The Add menu of the project opens two of them through the address. */
function useSheets(project: string, board: Board | undefined, location: string, onNavigate: PartProps["onNavigate"]) {
  const { asked, close } = useAsked(location, onNavigate);
  const [own, setOwn] = useState<Opened>(null);
  const [made, setMade] = useState<WorkItem | null>(null);
  const me = useMe();
  // Whether a new item fits the attributes chosen is known once it is on the board.
  const filter = { ...readFilter(location), attributes: [] };
  const now: Opened = own ?? ADDS.find((a) => a === asked) ?? null;
  const shut = () => { setOwn(null); if (asked) close(); };
  const epics = board?.epics ?? NO_EPICS;
  return {
    open: setOwn,
    made,
    drawn: (
      <>
        {now === "item" && <NewItemSheet project={project} epics={epics} start={{ epic: onlyEpic(epics, filter) }} hides={(x) => isFiltered(filter) && !fits(filter, me)(x)} onClose={shut} onMade={setMade} />}
        {now === "epic" && <NewEpicSheet project={project} onClose={shut} />}
        {now === "closed" && <ArchiveClosedSheet project={project} onClose={shut} />}
      </>
    ),
  };
}

interface LoadedProps {
  board: Board;
  view: View;
  location: string;
  /** The reader leads the project. */
  leads: boolean;
  go: (keys: Record<string, string | string[]>) => void;
  onView: (view: View) => void;
  onNew: (what: Opened) => void;
  onNavigate: PartProps["onNavigate"];
  sheets: React.ReactNode;
}

/** The board as the filters leave it. The server says which items fit the attributes, and how many older closed ones do. */
function useFiltered(whole: Board, filter: WorkFilter, all: boolean, me: string) {
  const held = useBoardHeld(whole.project, all, filter.attributes);
  const ids = held.data?.ids;
  const keeps = useMemo(() => (isFiltered(filter) ? fits(filter, me, ids) : undefined), [filter, me, ids]);
  const asks = filter.attributes.length > 0;
  return {
    board: asks && held.data ? { ...whole, closed_hidden: held.data.closedHidden } : whole,
    held: ids,
    keeps,
    shown: keeps ? whole.items.filter(keeps) : whole.items,
    refused: asks && !held.data ? held.error : null,
    waits: asks && held.isPending,
  };
}

function Loaded(props: LoadedProps) {
  const { view, location, leads, go, onView, onNew, sheets } = props;
  const me = useMe();
  const search = location.split("?")[1] ?? "";
  const filter = useMemo(() => readFilter(`?${search}`), [search]);
  const look = readLook(location);
  const filtered = useFiltered(props.board, filter, look.all, me);
  const { board, keeps, held, shown } = filtered;
  const desk = useDesk({ mayWrite: () => board.can_write, mayArchive: () => board.can_archive, epics: board.epics, hides: keeps && ((x) => !keeps(x)) });
  const onFilter = (f: WorkFilter) => go(filterKeys(f));
  return (
    <>
      <ProjectFigures project={board.project} />
      <WorkTools view={view} filter={filter} items={board.items} held={held} shown={shown.length} leads={leads} epics={board.epics} me={me} can={board.can_write} onView={onView} onFilter={onFilter} onNew={onNew} />
      <Body {...props} {...filtered} filter={filter} me={me} desk={desk} look={look} onFilter={onFilter} />
      {!board.can_write && <p className="text-muted-foreground">You can view work items and comment. To make changes, ask a lead to make you a member.</p>}
      {desk.sheets}
      {sheets}
    </>
  );
}

type BodyProps = LoadedProps & ReturnType<typeof useFiltered> & { filter: WorkFilter; me: string; desk: Desk; look: ReturnType<typeof readLook>; onFilter: (filter: WorkFilter) => void };

/** The board or the list, or why there is none. */
function Body(props: BodyProps) {
  const { board, view, filter, me, desk, look, shown, keeps, refused, waits, go, onFilter, onNew, onNavigate } = props;
  if (view === "board" && isEmpty(board)) return <NothingYet can={board.can_write} onAdd={() => onNew("item")} />;
  if (refused) return <FilterRefused error={refused} nouns="work items" />;
  if (waits) return <Waiting board={view === "board"} />;
  if (keeps && shown.length === 0) return <NothingFits filter={filter} board={board} me={me} onAll={() => onFilter(NO_FILTER)} />;
  const shared = { board, desk, onArchiveClosed: () => onNew("closed"), onNavigate };
  if (view === "list") return <WorkList {...shared} items={shown} filtered={keeps !== undefined} find={filter.q} look={look} onLook={go} />;
  return <WorkBoard {...shared} visible={keeps} startAt={firstColumn(board)} whole={look.all} onWhole={(all) => go({ closed: all ? "all" : "" })} />;
}

const isEmpty = (board: Board) => board.items.length === 0 && board.closed_hidden === 0;

/** What a phone shows first: To Do, or the first column that has something. */
const firstColumn = (board: Board) => {
  const has = (state: string) => board.items.some((x) => x.state === state);
  return has("todo") ? "todo" : (STATES.find((s) => has(s.id))?.id ?? "todo");
};

function NothingYet({ can, onAdd }: { can: boolean; onAdd: () => void }) {
  return (
    <Card className="px-5 py-0">
      <Say icon={SquareCheck} title="No work items yet" actions={can && <Button type="button" onClick={onAdd}><Plus aria-hidden />New work item</Button>}>
        {can ? "Create work items to plan and track the project. New items start in Backlog. Use epics to group related items." : "Work items created by the team appear here."}
      </Say>
    </Card>
  );
}

function NothingFits({ filter, board, me, onAll }: { filter: WorkFilter; board: Board; me: string; onAll: () => void }) {
  const said = [filter.q.trim() && `“${filter.q.trim().slice(0, 60)}”`, ...useSaidFilters(filter, board.items, board.epics, me).map((s) => s.label)].filter(Boolean).join(", ");
  const n = board.items.length;
  return (
    <Card className="px-5 py-0">
      <Say icon={Search} title="No matching work items" actions={<Button type="button" onClick={onAll}>Show all work items</Button>}>{said}. {plural(n, "work item")} {n === 1 ? "is" : "are"} hidden.</Say>
    </Card>
  );
}

function Waiting({ board }: { board: boolean }) {
  const phone = useIsMobile();
  if (!board || phone) return <Card className="px-4 py-1"><Loading label="Loading work items" /></Card>;
  return (
    <Loading label="Loading work items">
      <div className="grid grid-cols-4 items-start gap-2">
        {STATES.map((s, i) => (
          <div key={s.id} className="grid gap-2 rounded-md bg-muted p-2">
            <span className="text-xs font-semibold">{s.title}</span>
            {Array.from({ length: [3, 2, 1, 2][i]! }, (_, n) => <div key={n} className="grid gap-2 rounded-md border bg-card p-2.5"><Skeleton className="h-2.5 w-1/3" /><Skeleton className="h-2.5 w-4/5" /><Skeleton className="h-2.5 w-1/2" /></div>)}
          </div>
        ))}
      </div>
    </Loading>
  );
}
