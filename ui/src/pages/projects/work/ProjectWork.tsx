import { useState, type ReactNode } from "react";
import { Eye, Filter, SquareKanban, X, Layers, Plus } from "lucide-react";
import type { ProjectView } from "@/api/portal/hooks/projects";
import { useBoard, WORK_STATES, type Board, type WorkItem } from "@/api/portal/hooks/work";
import { ApiError } from "@/api/portal/client";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ArchiveItemDialog, ClosedBeforeDialog } from "./ArchiveDialogs";
import { ArchiveView } from "./ArchiveView";
import { NewEpicDialog, NewItemDialog } from "./NewWorkDialogs";
import { RefusalToast, useMoves } from "./useMoves";
import { WorkBoard } from "./WorkBoard";
import { WorkList } from "./WorkList";
import { WorkPage } from "./WorkPage";
import { WorkToolbar, type WorkView } from "./WorkToolbar";
import { filterSentence, filtering, NO_FILTER, readArchive, readFilter, serverFilter, shown, STATE_LABEL, writeArchive, writeFilter, type WorkFilter } from "./workModel";
import { StateIcon } from "./StateIcon";
import { NotFound, teamOf } from "./WorkParts";

type Nav = (path: string, opts?: { replace?: boolean }) => void;

// ProjectWork is a project's Work tab (#3260): its work items on a board,
// its epics in a list or its archive (#3575), and one epic or work item when the address names it.
// The board reads again every poll_seconds while the page is in view.
export function ProjectWork({ view, page, location, onNavigate }: { view: ProjectView; page: string; location: string; onNavigate: Nav }) {
  if (page) return <WorkPage view={view} reference={page} onNavigate={onNavigate} />;
  return <WorkTab view={view} location={location} onNavigate={onNavigate} />;
}

/** readAddress is the Work tab's view and filters, as its address carries them. */
function readAddress(location: string): { filter: WorkFilter; mode: WorkView; search: string } {
  const search = location.split("?")[1]?.split("#")[0] ?? "";
  const asked = new URLSearchParams(search).get("view");
  return { filter: readFilter(search), mode: asked === "list" || asked === "archive" ? asked : "board", search };
}

function WorkTab({ view, location, onNavigate }: { view: ProjectView; location: string; onNavigate: Nav }) {
  const { filter, mode, search } = readAddress(location);
  const base = `/projects/${encodeURIComponent(view.id)}/work`;
  // The archive has filters of its own, so its board is read whole, for its epics.
  const { data: board, error, refetch } = useBoard(view.id, mode === "archive" ? {} : serverFilter(filter));
  const [creating, setCreating] = useState<"item" | "epic" | null>(null);
  const team = teamOf(view);
  const go = (f: WorkFilter, v: WorkView = mode) => onNavigate(base + (v === "archive" ? writeArchive({ epic: f.epics[0], assignee: f.assignee }) : writeFilter(f, v)), { replace: true });
  const open = (ref: string) => onNavigate(`${base}/${encodeURIComponent(ref)}`);

  if (error) return <BoardFailure error={error} />;
  return (
    <div className="space-y-3">
      <WorkToolbar
        view={mode}
        filter={filter}
        epics={board?.epics ?? []}
        team={team}
        canWrite={!!board?.can_write}
        onView={(v) => go(filter, v)}
        onFilter={(f) => go(f)}
        onNewEpic={() => setCreating("epic")}
        onNewItem={() => setCreating("item")}
      />
      {!board ? (
        <Loading />
      ) : (
        <>
          {!board.can_write && <ViewerNote />}
          {mode === "archive" ? (
            <ArchiveView project={view.id} filter={readArchive(search)} epics={board.epics} team={team} onFilter={(f) => onNavigate(base + writeArchive(f), { replace: true })} onOpen={open} />
          ) : (
            <WorkBody
              board={board}
              filter={filter}
              mode={mode}
              onClear={() => go(NO_FILTER)}
              onOpen={open}
              onShowEpic={(id) => go({ ...NO_FILTER, epics: [id] }, "board")}
              onNew={setCreating}
              onReload={() => void refetch()}
              onShowClosed={(all) => go({ ...filter, allClosed: all })}
            />
          )}
          <Creating creating={creating} board={board} project={view.id} team={team} onClose={() => setCreating(null)} onOpen={open} />
        </>
      )}
    </div>
  );
}

function Creating({ creating, board, project, team, onClose, onOpen }: { creating: "item" | "epic" | null; board: Board; project: string; team: string[]; onClose: () => void; onOpen: (ref: string) => void }) {
  if (creating === "item") return <NewItemDialog project={project} epics={board.epics} team={team} onClose={onClose} onCreated={(it) => onOpen(it.reference)} />;
  if (creating === "epic") return <NewEpicDialog project={project} team={team} onClose={onClose} onCreated={(e) => onOpen(e.reference)} />;
  return null;
}

function WorkBody({
  board,
  filter,
  mode,
  onClear,
  onOpen,
  onShowEpic,
  onNew,
  onReload,
  onShowClosed,
}: {
  board: Board;
  filter: WorkFilter;
  mode: "board" | "list";
  onClear: () => void;
  onOpen: (ref: string) => void;
  onShowEpic: (id: string) => void;
  onNew: (k: "item" | "epic") => void;
  onReload: () => void;
  onShowClosed: (all: boolean) => void;
}) {
  const moves = useMoves({ all: board.items });
  const archiving = useArchiving(board);
  const items = shown(board.items, filter).map((it): WorkItem => ({ ...it, state: moves.shownState(it) }));
  if (board.items.length === 0 && !board.closed_hidden && !filtering(filter)) return <Empty canWrite={board.can_write} onNew={onNew} said={archiving.notice} />;
  if (items.length === 0 && filtering(filter)) return <NoMatch sentence={filterSentence(filter, board.epics)} hidden={board.hidden + board.items.length} onClear={onClear} />;
  return (
    <>
      {archiving.notice}
      {mode === "list" ? (
        <WorkList epics={board.epics} items={items} onOpenEpic={(e) => onOpen(e.reference)} onOpenItem={(it) => onOpen(it.reference)} onShowEpic={(e) => onShowEpic(e.id)} />
      ) : (
        <WorkBoard
          items={items}
          canWrite={board.can_write}
          returned={moves.refusal?.id}
          closedMore={board.closed_hidden}
          closedAll={!!filter.allClosed}
          onShowClosed={onShowClosed}
          onMove={moves.request}
          onArchive={archiving.one}
          onArchiveClosed={archiving.closed}
          onOpen={(it) => onOpen(it.reference)}
        />
      )}
      {moves.dialog}
      {archiving.dialog}
      <RefusalToast
        refusal={moves.refusal}
        onDismiss={moves.dismiss}
        onReload={() => {
          moves.dismiss();
          onReload();
        }}
      />
    </>
  );
}

/**
 * useArchiving is what a Lead archives from the board (#3575): one card, or
 * every item closed before a date, each confirmed first. one and closed are
 * absent for everyone else.
 */
function useArchiving(board: Board) {
  const [asking, setAsking] = useState<WorkItem | "closed" | null>(null);
  const [said, setSaid] = useState("");
  const props = {
    onClose: () => setAsking(null),
    onDone: (text: string) => {
      setAsking(null);
      setSaid(text);
    },
  };
  const ask = (what: WorkItem | "closed") => {
    setSaid("");
    setAsking(what);
  };
  let dialog = null;
  if (asking === "closed") dialog = <ClosedBeforeDialog project={board.project} {...props} />;
  else if (asking) dialog = <ArchiveItemDialog item={asking} {...props} />;
  return {
    dialog,
    notice: (
      <p role="status" aria-live="polite" className="text-sm empty:hidden">
        {said}
      </p>
    ),
    one: board.can_archive ? (it: WorkItem) => ask(it) : undefined,
    closed: board.can_archive ? () => ask("closed") : undefined,
  };
}

function ViewerNote() {
  return (
    <div className="flex items-center gap-2 rounded-md border bg-muted/30 px-3 py-2 text-sm text-muted-foreground">
      <Eye className="size-4" aria-hidden="true" />
      You are a Viewer: you can read work items and join their discussions.
    </div>
  );
}

function Loading() {
  return (
    <div aria-label="Loading work items" aria-busy="true" className="grid gap-2.5 sm:grid-cols-4">
      {WORK_STATES.map((s, i) => (
        <section key={s} className="flex flex-col gap-2 rounded-md border bg-muted/30 p-2">
          <h3 className="flex items-center gap-1.5 px-1 text-xs font-semibold text-muted-foreground">
            <StateIcon state={s} />
            {STATE_LABEL[s]}
          </h3>
          {Array.from({ length: [3, 4, 1, 2][i] ?? 1 }, (_, n) => (
            <div key={n} className="h-20 animate-pulse rounded border bg-muted" />
          ))}
        </section>
      ))}
    </div>
  );
}

function Empty({ canWrite, onNew, said }: { canWrite: boolean; onNew: (k: "item" | "epic") => void; said: ReactNode }) {
  return (
    <>
      {said}
      <div className="flex flex-col items-center gap-2.5 rounded-md border px-6 py-14 text-center">
        <SquareKanban className="size-7 text-muted-foreground" aria-hidden="true" />
        <h2 className="text-base font-semibold">No work items on the board</h2>
        <p className="max-w-prose text-sm text-muted-foreground">
          {canWrite ? "Add one, or ask an agent to plan the work. New items go into Ongoing work unless you pick another epic." : "When the team adds work, it shows here."}
        </p>
        {canWrite && (
          <div className="flex gap-2">
            <Button type="button" variant="outline" size="sm" onClick={() => onNew("epic")}>
              <Layers aria-hidden="true" />
              New epic
            </Button>
            <Button type="button" size="sm" onClick={() => onNew("item")}>
              <Plus aria-hidden="true" />
              New work item
            </Button>
          </div>
        )}
      </div>
    </>
  );
}

/** hiddenText says how many work items the filters leave out. */
export function hiddenText(n: number): string {
  if (n <= 0) return "";
  return n === 1 ? " 1 work item is hidden by these filters." : ` ${n} work items are hidden by these filters.`;
}

function NoMatch({ sentence, hidden, onClear }: { sentence: string; hidden: number; onClear: () => void }) {
  return (
    <div className="flex flex-col items-center gap-2.5 rounded-md border px-6 py-14 text-center">
      <Filter className="size-6 text-muted-foreground" aria-hidden="true" />
      <h2 className="text-base font-semibold">No work items match</h2>
      <p className="max-w-prose text-sm text-muted-foreground">
        Nothing matches {sentence}.{hiddenText(hidden)}
      </p>
      <Button type="button" variant="outline" size="sm" onClick={onClear}>
        <X aria-hidden="true" />
        Clear filters
      </Button>
    </div>
  );
}

/** BoardFailure is a board that could not be read: one the reader cannot open reads as one that is not there. */
function BoardFailure({ error }: { error: Error }) {
  if (error instanceof ApiError && error.status === 404) return <NotFound />;
  return (
    <Alert variant="destructive">
      <AlertDescription>{error.message || "The board could not be read."}</AlertDescription>
    </Alert>
  );
}
