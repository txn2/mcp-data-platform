import { useCallback, useMemo } from "react";
import { Archive, ArrowRight, Check, CircleAlert, ClipboardList, Layers, ListChecks, UserX, X } from "lucide-react";

import { useAttributeGroups } from "@/api/portal/hooks/attributes";
import type { Board as BoardData, WorkItem, WorkState } from "@/api/portal/hooks/work";
import { columnsInUse, sayShown } from "@/components/attributes/workAttributes";
import { BudgetBar } from "@/components/logs/Figures";
import { budgetIn, sayLogged } from "@/components/logs/logWords";
import { Person } from "@/components/patterns/Person";
import { Board, type BoardCard, type BoardColumn } from "@/components/ui/board";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { useLatest } from "@/lib/useLatest";
import { sayCount } from "@/lib/values";
import { toWork, type Navigate } from "../words";
import type { MoveAnswer } from "./MoveQuestions";
import type { Desk, Place } from "./useDesk";
import { useNews } from "./useNews";
import { capital, outcomeWord, sayDue, STATES } from "./workWords";

const waitsFor = (x: WorkItem) => (x.blocked_by ? `Blocked by ${x.blocked_by.reference}, ${x.blocked_by.title}` : capital(x.blocked_reason ?? "") || "The blocking item was deleted");

/** What is logged on it. Beside a budget it is drawn at the foot of the card. */
function loggedLine({ logged }: WorkItem): NonNullable<BoardCard["lines"]> {
  const said = budgetIn(logged) ? "" : sayLogged(logged);
  return said ? [{ icon: ClipboardList, text: `Logged: ${said}` }] : [];
}

function linesOf(x: WorkItem, news: ReadonlySet<string>, holds: string): BoardCard["lines"] {
  return [
    ...(news.has(x.id) ? [{ icon: ArrowRight, text: "Just moved here by someone else" }] : []),
    ...(x.state === "blocked" ? [{ icon: CircleAlert, text: waitsFor(x), warn: true }] : []),
    ...(x.state === "closed" ? [{ icon: x.outcome === "dropped" ? X : Check, text: outcomeWord(x.outcome) }] : []),
    ...(x.assignee_off_team ? [{ icon: UserX, text: "Not on the team", warn: true }] : []),
    ...(holds ? [{ icon: ListChecks, text: holds }] : []),
    ...loggedLine(x),
  ];
}

function Foot({ item: x }: { item: WorkItem }) {
  const budget = budgetIn(x.logged);
  return (
    <>
      {budget && <BudgetBar budget={budget} className="basis-full" />}
      {x.assignee ? <Person email={x.assignee} className="items-center max-w-3/5 [&_span]:truncate" /> : <span>Unassigned</span>}
      <span className="ml-auto" />
      {x.due && x.state !== "closed" && <span className={cn(x.late && "font-medium text-destructive")}>{capital(sayDue(x))}</span>}
      <span className="inline-flex max-w-full min-w-0 items-center gap-1"><Layers aria-hidden className="size-3.5 shrink-0" /><span className="sr-only">Epic </span><span className="truncate">{x.epic_title}</span></span>
    </>
  );
}

/** Where a card was put, as the server takes it: beside another one of the column. */
function placeOf(items: WorkItem[], id: string, to: { in: string; before?: string }): Place {
  const state = to.in as WorkState;
  if (to.before) return { state, before: to.before };
  const beside = items.filter((x) => x.state === state && x.id !== id);
  return { state, after: beside[beside.length - 1]?.id };
}

/** What is planned, in hand, stuck and finished, as cards that are moved between columns (#3318). */
export function WorkBoard({ board, desk, visible, startAt, whole, onWhole, onArchiveClosed, onNavigate }: {
  board: BoardData;
  desk: Desk;
  /** What the filters leave. */
  visible?: (item: WorkItem) => boolean;
  startAt: WorkState;
  /** Everything that was ever closed is shown. */
  whole: boolean;
  onWhole: (whole: boolean) => void;
  onArchiveClosed: () => void;
  onNavigate: Navigate;
}) {
  const news = useNews(board.items, desk.isMine);
  const attributes = columnsInUse(useAttributeGroups("work_item").data, board.items);
  const items = useLatest(new Map(board.items.map((x) => [x.id, x])));
  const old = board.closed_hidden > 0 || whole;
  const some = board.items.some((x) => x.state === "closed") || board.closed_hidden > 0;
  const foot = (
    <>
      {old && <Button type="button" variant="link" onClick={() => onWhole(!whole)}>{whole ? "Show only the last 14 days" : `Show ${sayCount(board.closed_hidden)} closed earlier`}</Button>}
      {board.can_archive && some && <Button type="button" variant="link" onClick={onArchiveClosed}><Archive aria-hidden />Archive closed items…</Button>}
    </>
  );
  const columns: BoardColumn[] = STATES.map(({ id, title }) => ({ id, title, ...(id === "closed" && { note: old ? (whole ? "all" : "last 14 days") : undefined, foot: <div className="grid justify-items-center">{foot}</div> }) }));
  const cards = board.items.map((x): BoardCard => ({
    id: x.id, in: x.state, title: x.title, code: x.reference, lines: linesOf(x, news, sayShown(attributes, x)), foot: <Foot item={x} />,
    actions: board.can_write ? desk.menu(x) : undefined,
    remark: desk.refused[x.id] && { ...desk.refused[x.id]!, onOk: () => desk.dismiss(x.id) },
  }));
  const see = useMemo(() => visible && ((card: BoardCard) => { const x = items.current.get(card.id); return x === undefined || visible(x); }), [visible, items]);
  const open = useCallback((id: string) => { const x = items.current.get(id); if (x) onNavigate(toWork(x.project, x.reference)); }, [items, onNavigate]);
  return (
    <Board<MoveAnswer>
      label="Work"
      columns={columns}
      cards={cards}
      startAt={startAt}
      visible={see}
      onOpen={open}
      ask={(id, to) => { const x = items.current.get(id); return x && desk.ask(x, to.in as WorkState); }}
      onMove={board.can_write ? async ({ id, to, answer, undo }) => {
        const x = items.current.get(id);
        if (!x) throw new Error("This item is no longer on the board.");
        await desk.move(x, placeOf(board.items, id, to), answer, undo);
      } : undefined}
    />
  );
}
