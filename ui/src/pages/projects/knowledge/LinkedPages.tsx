import { useRef } from "react";
import { ArrowDownAZ, ChevronDown, ChevronUp, Pin, PinOff, Plus, X } from "lucide-react";

import type { PageList, PageRow } from "@/api/portal/hooks/projectPages";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { itemLook, Refused, Said, Saving } from "@/components/ui/board-parts";
import { Button, IconButton } from "@/components/ui/button";
import { beside, useDrag } from "@/lib/boardDrag";
import { byToast, useMoves, type Move, type MoveWords } from "@/lib/boardMoves";
import { countAt, put, stepsOf, type Placed } from "@/lib/boardOrder";
import { compareNames } from "@/lib/sortByName";
import { cn } from "@/lib/utils";
import { actions } from "../words";
import { short } from "./pageWords";
import { useArrange } from "./usePageMoves";

const PINNED = "pinned";
const REST = "rest";

const WORDS: MoveWords = { at: (items, id) => `${countAt(items, id)}, for everyone`, moved: "Now", is: "is now", back: () => "The page was moved back." };

type Row = Placed & { page: PageRow };

interface LinkedPagesProps {
  project: string;
  list: PageList;
  current: string;
  write: boolean;
  onOpen: (id: string) => void;
  onAdd: () => void;
  onTakeOut: (page: PageRow) => void;
}

/** The pages that others keep and this project uses. A Lead puts them in order for everyone. */
export function LinkedPages(props: LinkedPagesProps) {
  const { project, list, write, onAdd } = props;
  const { linked, can_arrange, hidden, pinned_page_id: pinned } = list;
  const arrange = useArrange(project, list);
  const box = useRef<HTMLDivElement>(null);
  const rows: Row[] = linked.map((page) => ({ id: page.id, in: page.id === pinned ? PINNED : REST, page }));
  const moves = useMoves<Row>({
    box, notify: byToast, words: WORDS,
    items: rows,
    nameOf: (id) => linked.find((p) => p.id === id)?.title ?? "",
    onMove: can_arrange ? ({ id, to }: Move) => arrange.save({ order: put(rows, id, to).map((x) => x.id) }) : undefined,
  });
  const drag = useDrag((id, to) => void moves.move(id, to, `open-${id}`));

  const pin = (page: PageRow) => {
    const off = page.id === pinned;
    const former = linked.find((p) => p.id === pinned);
    moves.dismiss(page.id);
    arrange.save({ pinned: off ? "" : page.id }).then(
      () => arrange.say(off ? "Page unpinned" : former ? `Page pinned instead of “${short(former.title)}”` : "Page pinned for everyone"),
      (e: Error) => moves.refuse(page.id, { text: `The change could not be saved. ${e.message}`, again: () => pin(page) }),
    );
  };
  const sort = () => {
    const order = [...linked].sort((a, b) => compareNames(a.title, b.title)).map((p) => p.id);
    arrange.save({ order }).then(() => arrange.say("Sorted from A to Z, for everyone"), (e: Error) => byToast(`The order could not be changed. ${e.message}`));
  };
  return (
    <section ref={box} aria-label="Pages from Knowledge" className="grid grid-cols-[minmax(0,1fr)] gap-1 border-t pt-2">
      <Said said={moves.said} />
      <div className="flex min-h-control items-center justify-between gap-1">
        <h3 className="text-base font-semibold">From Knowledge {linked.length > 0 && <span className="text-sm font-normal text-muted-foreground">{linked.length}</span>}</h3>
        <div className="flex items-center">
          {write && <IconButton label="Add page from Knowledge" data-focus="add-linked" onClick={onAdd}><Plus aria-hidden /></IconButton>}
          {can_arrange && linked.length > 1 && <ActionMenu label="Sort pages" groups={[[{ id: "az", label: "Sort A to Z", hint: "Applies to everyone. Pinned pages stay on top", icon: ArrowDownAZ, onSelect: sort }]]} />}
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{sayWhat(linked.length, hidden, write)}</p>
      <ul>
        {moves.items.map((row) => (
          <Linked key={row.id} row={row} {...props} moves={moves} drag={drag} onPin={() => pin(row.page)} />
        ))}
      </ul>
    </section>
  );
}

function sayWhat(n: number, hidden: number, write: boolean): string {
  if (n > 0) return hidden ? `These pages are maintained outside this project. ${hidden} more ${hidden === 1 ? "is" : "are"} hidden, because you do not have access.` : "These pages are maintained outside this project.";
  if (hidden) return `${hidden === 1 ? "1 page is" : `${hidden} pages are`} hidden, because you do not have access.`;
  return write ? "Add pages from Knowledge that this project uses." : "No pages.";
}

const ENDS = { up: "Already first.", down: "Already last." };
const ARROWS: Record<string, "up" | "down"> = { ArrowUp: "up", ArrowDown: "down" };
const pinning = (pinned: boolean, onSelect: () => void): Action => (pinned ? { id: "pin", label: "Unpin", icon: PinOff, onSelect } : { id: "pin", label: "Pin to the top", icon: Pin, onSelect });

function PageButton({ page, pinned, current, focus, onOpen, onKeyDown }: { page: Row["page"]; pinned: boolean; current: boolean; focus: string; onOpen: () => void; onKeyDown: (e: React.KeyboardEvent) => void }) {
  return (
    <Button type="button" variant="ghost" wrap data-focus={focus} aria-current={current ? "page" : undefined} title={page.title} className="flex-1 justify-start self-stretch px-1.5 py-1 font-normal hover:bg-transparent aria-[current]:font-semibold" onClick={onOpen} onKeyDown={onKeyDown}>
      {pinned && <><Pin aria-hidden className="size-3.5 shrink-0" /><span className="sr-only">Pinned. </span></>}
      <span className="line-clamp-3">{page.title}</span>
    </Button>
  );
}

function Linked({ row, list, current, moves, drag, onOpen, onPin, onTakeOut }: Omit<LinkedPagesProps, "onAdd" | "project" | "write"> & {
  row: Row;
  moves: ReturnType<typeof useMoves<Row>>;
  drag: ReturnType<typeof useDrag>;
  onPin: () => void;
}) {
  const { id, page } = row;
  const pinned = row.in === PINNED;
  const steps = stepsOf(moves.items, id);
  const focus = `open-${id}`;
  const step = (to: keyof typeof ENDS, label: string, icon: Action["icon"]): Action => ({ id: to, label, icon, reason: steps[to] ? undefined : ENDS[to], onSelect: () => void moves.move(id, steps[to]!, focus) });
  const keys = (e: React.KeyboardEvent) => {
    const way = ARROWS[e.key];
    const to = way && steps[way];
    if (!list.can_arrange || !e.altKey || !to) return;
    e.preventDefault();
    void moves.move(id, to, focus);
  };
  const target = drag.target((e, dragged) => {
    const r = e.currentTarget.getBoundingClientRect();
    const to = dragged === id ? null : beside(moves.items, dragged, id, e.clientY > r.top + r.height / 2);
    return to && moves.items.find((x) => x.id === dragged)?.in === to.in ? to : null;
  });
  return (
    <li>
      <div data-item={id} {...(list.can_arrange && !pinned && drag.source(id))} {...target} className={cn("flex min-h-control items-center rounded-sm hover:bg-accent", id === current && "bg-selected hover:bg-selected", itemLook(id, moves, drag))}>
        <PageButton page={page} pinned={pinned} current={id === current} focus={focus} onOpen={() => onOpen(id)} onKeyDown={keys} />
        {moves.isSaving(id) && <Saving />}
        {list.can_arrange && !moves.isSaving(id) && (
          <ActionMenu
            label={`Move or remove ${page.title}`}
            groups={[actions(pinning(pinned, onPin), step("up", "Move up", ChevronUp), step("down", "Move down", ChevronDown))]}
            destructive={[{ id: "out", label: "Remove from project…", icon: X, onSelect: () => onTakeOut(page) }]}
          />
        )}
      </div>
      <Refused item={id} refusal={moves.refused[id]} onOk={() => { moves.dismiss(id); moves.focus(focus); }} />
    </li>
  );
}
