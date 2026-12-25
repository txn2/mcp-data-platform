import * as React from "react";
import { Lock, Maximize2, type LucideIcon } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { landingIn, useDrag, type Drag, type Landing } from "@/lib/boardDrag";
import { byToast, useMoves, wordsFor, type Move, type Moves, type Notify, type Refusal } from "@/lib/boardMoves";
import { inside, keyPlace, type Place, type Placed } from "@/lib/boardOrder";
import { useLatest } from "@/lib/useLatest";
import { cn } from "@/lib/utils";
import { ActionMenu, type Action } from "./action-menu";
import { columnActions, Grip, itemLook, OpenName, Refused, Said, Saving, stepActions, useShown } from "./board-parts";

export interface BoardColumn {
  id: string;
  title: string;
  /** Why nothing can be moved into it: "Items move here only after approval." */
  lock?: string;
  /** Beside the count, such as "last 14 days". */
  note?: React.ReactNode;
  /** Below the cards. */
  foot?: React.ReactNode;
}

export interface BoardCard extends Placed {
  title: string;
  /** What people call it by, such as "STORE-41". */
  code?: string;
  /** What stands out about it, one line each. */
  lines?: { icon: LucideIcon; text: string; warn?: boolean }[];
  /** Who, when and the rest, in one quiet row. */
  foot?: React.ReactNode;
  /** What else can be done with it, before the moves in its menu. */
  actions?: Action[];
  /** Something about it that went wrong and did not move it. */
  remark?: Refusal & { onOk: () => void };
}

export interface BoardProps<A = unknown> {
  label: string;
  columns: BoardColumn[];
  /** In order. A card names its column in `in`. */
  cards: BoardCard[];
  onOpen: (id: string) => void;
  /**
   * Saves a move. It resolves once `cards` holds the new order, and rejects
   * with an Error whose message says why not, in a sentence of its own.
   * Without it, nothing can be moved.
   */
  onMove?: (move: Move<A>) => Promise<unknown>;
  /** A question before some moves, such as what a blocked item waits for. Null leaves the card where it is. */
  ask?: (id: string, to: Place) => Promise<A | null> | undefined;
  /** Where a finished move is said, with Undo. The portal's own message when left out. */
  notify?: Notify;
  /** Which cards a filter leaves. Places are still counted among all of them. */
  visible?: (card: BoardCard) => boolean;
  /** The column a phone starts with, and goes to when this changes. */
  startAt?: string;
}

interface Shared {
  moves: Moves<BoardCard>;
  drag: Drag;
  columns: BoardColumn[];
  canMove: boolean;
  phone: boolean;
  onOpen: (id: string) => void;
}

/** Moving comes first where it is all there is to do. */
const menuOf = (own: Action[] | undefined, open: Action, steps: Action[][]) => (own ? [[open, ...own], ...steps] : [...steps, [open]]);

function CardMenu({ card, moves, columns, canMove, onOpen, move }: Pick<Shared, "moves" | "columns" | "canMove" | "onOpen"> & { card: BoardCard; move: (to: Place) => void }) {
  if ((!canMove && !card.actions) || moves.isSaving(card.id)) return null;
  const steps = canMove ? [columnActions(columns, card.in, move), stepActions(moves.items, card.id, move)] : [];
  return <ActionMenu label={`${canMove ? "Move or open" : "Actions for"} ${card.title}`} groups={menuOf(card.actions, { id: "open", label: "Open", icon: Maximize2, onSelect: () => onOpen(card.id) }, steps)} />;
}

function CardTop({ card, moves, columns, canMove, phone, onOpen }: Omit<Shared, "drag"> & { card: BoardCard }) {
  const { id } = card;
  const move = (to: Place) => void moves.move(id, to, `open-${id}`);
  const saving = moves.isSaving(id);
  return (
    <div className="flex min-h-control items-start gap-1 max-md:-mb-2.5 max-md:items-center">
      {canMove && !phone && (
        <Grip
          name={card.title}
          item={id}
          held={moves.held === id}
          onPick={(back) => moves.pick(id, back)}
          onArrow={(key, back) => moves.step(keyPlace(moves.items, columns.map((c) => c.id), id, key), back)}
          onPutBack={moves.putBack}
        />
      )}
      <div className="min-w-0 flex-1 md:pt-1.5">
        {card.code ? <span className="text-muted-foreground">{card.code}</span> : <OpenName item={id} name={card.title} onOpen={onOpen} className="line-clamp-6" />}
      </div>
      {saving && <Saving />}
      <CardMenu {...{ card, moves, columns, canMove, onOpen, move }} />
    </div>
  );
}

function Card({ card, ...shared }: Shared & { card: BoardCard }) {
  const { moves, drag, canMove, phone, onOpen } = shared;
  const { id } = card;
  return (
    <li
      data-item={id}
      {...(canMove && !phone && drag.source(id))}
      className={cn("grid grid-cols-[minmax(0,1fr)] gap-1 rounded-md border bg-card px-2 pt-1 pb-2", itemLook(id, moves, drag))}
    >
      <CardTop card={card} {...shared} />
      {card.code && <OpenName item={id} name={card.title} onOpen={onOpen} className="line-clamp-6 max-md:py-2" />}
      {card.lines?.map(({ icon: Icon, text, warn }) => (
        <p key={text} className={cn("flex gap-1.5 text-xs", warn ? "text-warn" : "text-muted-foreground")}>
          <Icon className="mt-0.5 size-3.5 shrink-0" aria-hidden /><span className="line-clamp-3 wrap-anywhere" title={text}>{text}</span>
        </p>
      ))}
      {card.foot && <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">{card.foot}</div>}
      <Refused item={id} refusal={moves.refused[id]} onOk={() => { moves.dismiss(id); moves.focus(`open-${id}`); }} />
      <Refused item={id} refusal={card.remark} onOk={() => { card.remark?.onOk(); moves.focus(`open-${id}`); }} />
    </li>
  );
}

const nothing = (column: BoardColumn, filtered: boolean, canDrop: boolean) => {
  if (column.lock) return column.lock;
  if (filtered) return "No matching items.";
  return canDrop ? "Nothing here yet. Drop one here." : "Nothing here yet.";
};

type Shown = ReturnType<typeof useShown>;

function ColumnHead({ column, count, of }: { column: BoardColumn; count: number; of: number }) {
  return (
    <h3 className="flex items-center gap-1.5 text-xs font-semibold">
      <span className="truncate">{column.title}</span>
      <span className="font-normal whitespace-nowrap text-muted-foreground">
        {count.toLocaleString("en-US")}{count !== of && ` of ${of.toLocaleString("en-US")}`}{column.note && <>, {column.note}</>}
      </span>
      {column.lock && <span title={column.lock}><Lock className="size-3.5 text-muted-foreground" aria-hidden /><span className="sr-only">{column.lock}</span></span>}
    </h3>
  );
}

/** A line goes above a card. A column lights up when the end of it is meant. */
function columnLook(column: string, over: Landing | null) {
  if (over?.in !== column) return "";
  if (over.refused) return "outline-2 outline-destructive outline-dashed";
  return over.mark ? "" : "outline-2 -outline-offset-1 outline-primary";
}

function Column({ column, visible, shown, ...shared }: Shared & { column: BoardColumn; visible: BoardProps["visible"]; shown: Shown }) {
  const { moves, drag, canMove, phone } = shared;
  const all = inside(moves.items, column.id);
  const cards = visible ? all.filter(visible) : all;
  const { limit, more } = shown(column.id, cards, moves.last);
  const onScreen = cards.slice(0, limit);
  const land = drag.target((e, dragged) => {
    const stays = all.some((c) => c.id === dragged);
    return column.lock && !stays ? { in: column.id, refused: true } : landingIn(e, moves.items, dragged, column.id);
  });
  return (
    <div
      role="group"
      aria-label={`${column.title}, ${cards.length} ${cards.length === 1 ? "card" : "cards"}`}
      {...land}
      className={cn("grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2 rounded-md bg-muted p-2", columnLook(column.id, drag.over))}
    >
      <ColumnHead column={column} count={cards.length} of={all.length} />
      {cards.length > 0
        ? <ul className="grid grid-cols-[minmax(0,1fr)] gap-2">{onScreen.map((card) => <Card key={card.id} card={card} {...shared} />)}</ul>
        : <p className="px-1 py-2.5 text-muted-foreground">{nothing(column, all.length > 0, canMove && !phone)}</p>}
      {more}
      {column.foot}
    </div>
  );
}

/** On a phone one column is on screen, and these change it. */
function ColumnPicker({ columns, now, countOf, onSee }: { columns: BoardColumn[]; now: string; countOf: (id: string) => number; onSee: (id: string) => void }) {
  return (
    <div role="group" aria-label="Column" className="flex gap-1.5 overflow-x-auto p-0.5 pr-7 [mask-image:linear-gradient(90deg,black_calc(100%-26px),transparent)]">
      {columns.map((c) => (
        <button
          key={c.id}
          type="button"
          aria-pressed={c.id === now}
          className="h-11 shrink-0 cursor-pointer rounded-md border border-input bg-card px-3 whitespace-nowrap outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:font-semibold aria-pressed:text-link"
          onClick={() => onSee(c.id)}
        >
          {c.title} <span className="font-normal text-muted-foreground">{countOf(c.id)}</span>
        </button>
      ))}
    </div>
  );
}

const firstOf = (columns: BoardColumn[]) => columns[0]?.id ?? "";

/** Cards in columns, for when the column is the question: how far is it? */
export function Board<A = unknown>({ label, columns, cards, onOpen, onMove, ask, notify = byToast, visible, startAt }: BoardProps<A>) {
  const phone = useIsMobile();
  const box = React.useRef<HTMLElement>(null);
  const [see, setSee] = React.useState(startAt ?? firstOf(columns));
  const moves = useMoves<BoardCard, A>({
    box,
    items: cards,
    nameOf: (id) => cards.find((c) => c.id === id)?.title ?? "",
    words: wordsFor(columns),
    notify,
    onMove,
    ask,
    locked: (where) => columns.find((c) => c.id === where)?.lock,
    onReveal: setSee,
  });
  const drag = useDrag((id, to) => void moves.move(id, to, `open-${id}`));
  const shown = useShown(moves.focus);
  const canMove = onMove !== undefined;
  React.useEffect(() => { if (startAt) setSee(startAt); }, [startAt]);
  // A filter that empties the column a phone shows leads to one that has
  // something. Only a new filter does: an empty column can still be chosen.
  const now = useLatest({ cards, columns });
  React.useEffect(() => {
    if (!visible) return;
    const left = now.current.cards.filter(visible);
    const has = (id: string) => left.some((c) => c.in === id);
    setSee((at) => (has(at) ? at : (now.current.columns.find((c) => has(c.id))?.id ?? at)));
  }, [visible, now]);
  const shared = { moves, drag, columns, canMove, phone, onOpen, visible, shown };
  const countOf = (id: string) => inside(cards, id).filter(visible ?? (() => true)).length;
  return (
    <section ref={box} aria-label={label} className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-3">
      <Said said={moves.said} />
      {phone ? (
        <>
          <ColumnPicker columns={columns} now={see} countOf={countOf} onSee={setSee} />
          {columns.filter((c) => c.id === see).map((column) => <Column key={column.id} column={column} {...shared} />)}
        </>
      ) : (
        <div className="grid items-start gap-2 overflow-x-auto p-0.5" style={{ gridTemplateColumns: `repeat(${columns.length}, minmax(158px, 1fr))` }}>
          {columns.map((column) => <Column key={column.id} column={column} {...shared} />)}
        </div>
      )}
      {canMove && !phone && <p className="text-xs text-muted-foreground">Drag a card, use its menu, or press Space on its handle and then the arrow keys.</p>}
    </section>
  );
}
