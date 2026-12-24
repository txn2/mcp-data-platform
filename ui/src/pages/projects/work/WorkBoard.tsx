import { useState, type DragEvent, type KeyboardEvent } from "react";
import { AlertTriangle, Archive, Check, CircleSlash, Ellipsis, Layers, Link2, User, X } from "lucide-react";
import { WORK_STATES, type WorkItem, type WorkState } from "@/api/portal/hooks/work";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { StateIcon } from "./StateIcon";
import { archivable, columns, dueText, initials, keyboardStep, movedText, person, placed, placeOf, spotOf, STATE_LABEL, type Columns, type Place, type Spot } from "./workModel";

// WorkBoard is a project's work items in four columns, one per state (#3260).
// A Member or Lead moves a card by dragging it, from its menu, or with the
// keyboard (Space to pick up, ← → to another column, ↑ ↓ within one, Space to
// drop, Esc to cancel); a column is in rank order, and a card dropped beside
// another is placed there. On a phone the board shows one column at a time,
// picked from the pills above it. A Lead archives a Closed or Backlog card
// from its menu, and closed items by date from the Closed column (#3575).

export interface BoardProps {
  items: WorkItem[];
  canWrite: boolean;
  /** closedMore is how many older closed items the board leaves out, shown as a link. */
  closedMore?: number;
  /** closedAll is a board holding every closed item, not only the last 14 days'. */
  closedAll?: boolean;
  /** returned is the item whose move was just refused, outlined until the next move. */
  returned?: string;
  /** onMove moves an item to a state and, when spot is given, beside another item there. */
  onMove: (item: WorkItem, to: WorkState, spot?: Spot) => void;
  onOpen: (item: WorkItem) => void;
  /** onShowClosed shows every closed item, or with false only the last 14 days'. */
  onShowClosed?: (all: boolean) => void;
  /** onArchive archives one item, and onArchiveClosed the items closed before a date; both only for a Lead. */
  onArchive?: (item: WorkItem) => void;
  onArchiveClosed?: () => void;
}

export function WorkBoard(props: BoardProps) {
  const [lifted, setLifted] = useState<Lifted | null>(null);
  const [heard, setHeard] = useState("");
  const [phoneState, setPhoneState] = useState<WorkState>("todo");
  const base = columns(props.items);
  const liftedItem = lifted ? props.items.find((it) => it.id === lifted.id) : undefined;
  const cols = lifted && liftedItem ? placed(base, liftedItem, lifted.at) : base;

  const onKey = (shownItem: WorkItem, e: KeyboardEvent) => {
    // A held card is drawn in the column it is carried to; the move is from where it is.
    const item = props.items.find((it) => it.id === shownItem.id) ?? shownItem;
    const next = boardKey(e.key, item, lifted, cols, props);
    if (!next) return;
    e.preventDefault();
    setLifted(next.lifted);
    setHeard(next.heard);
  };

  return (
    <div className="space-y-2">
      {props.canWrite && (
        <p className="sr-only" id="board-keys">
          Space to pick up a work item, left and right arrows to move it to another column, up and down arrows to move it within one, Space to drop, Escape to cancel.
        </p>
      )}
      <p role="status" aria-live="assertive" className="sr-only">
        {heard}
      </p>
      <PhonePills cols={cols} state={phoneState} onPick={setPhoneState} />
      <div className="sm:hidden">
        <Column state={phoneState} cols={cols} lifted={lifted?.id} onKey={onKey} props={props} phone />
      </div>
      <div className="hidden grid-cols-4 items-start gap-2.5 sm:grid">
        {WORK_STATES.map((s) => (
          <Column key={s} state={s} cols={cols} lifted={lifted?.id} onKey={onKey} props={props} />
        ))}
      </div>
    </div>
  );
}

/** Lifted is a card held by the keyboard: where it is carried, and where it was picked up. */
type Lifted = { id: string; at: Place; from: Place };
type KeyResult = { lifted: Lifted | null; heard: string } | null;

/** boardKey is what a key does on a card: pick it up, move it, drop it or put it back. */
function boardKey(key: string, item: WorkItem, lifted: Lifted | null, cols: Columns, props: BoardProps): KeyResult {
  if (!props.canWrite) return null;
  if (lifted?.id !== item.id) return key === " " ? pickUp(item, cols) : null;
  return carry(key, item, lifted, cols, props);
}

/** pickUp lifts a card where it stands. */
function pickUp(item: WorkItem, cols: Columns): KeyResult {
  const at = placeOf(cols, item.id);
  return at ? { lifted: { id: item.id, at, from: at }, heard: `${item.reference} picked up in ${STATE_LABEL[at.state]}.` } : null;
}

/** carry is what a key does to a card being held. */
function carry(key: string, item: WorkItem, lifted: Lifted, cols: Columns, props: BoardProps): KeyResult {
  if (key === "Escape") return { lifted: null, heard: `${item.reference} put back in ${STATE_LABEL[item.state]}.` };
  if (key === " " || key === "Enter") {
    const moved = lifted.at.state !== lifted.from.state || lifted.at.index !== lifted.from.index;
    if (moved) props.onMove(item, lifted.at.state, spotOf(cols, item.id));
    return { lifted: null, heard: `${item.reference} dropped in ${STATE_LABEL[lifted.at.state]}.` };
  }
  const at = keyboardStep(cols, lifted.at, key);
  if (!at) return null;
  const size = cols[at.state].length + (at.state === lifted.at.state ? 0 : 1);
  return { lifted: { ...lifted, at }, heard: movedText(item.reference, at, size) };
}

function PhonePills({ cols, state, onPick }: { cols: Columns; state: WorkState; onPick: (s: WorkState) => void }) {
  return (
    <div role="group" aria-label="Column" className="flex gap-1.5 overflow-x-auto sm:hidden">
      {WORK_STATES.map((s) => (
        <button
          key={s}
          type="button"
          aria-pressed={s === state}
          onClick={() => onPick(s)}
          className={`flex min-h-11 flex-none items-center gap-1.5 rounded-full border px-3.5 text-sm ${s === state ? "border-primary bg-muted font-medium" : "text-muted-foreground"}`}
        >
          <StateIcon state={s} />
          {STATE_LABEL[s]} <span className="text-muted-foreground">{cols[s].length}</span>
        </button>
      ))}
    </div>
  );
}

function Column({
  state,
  cols,
  lifted,
  onKey,
  props,
  phone = false,
}: {
  state: WorkState;
  cols: Columns;
  lifted?: string;
  onKey: (item: WorkItem, e: KeyboardEvent) => void;
  props: BoardProps;
  phone?: boolean;
}) {
  const [over, setOver] = useState(false);
  const items = cols[state];
  const drop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    const item = props.items.find((it) => it.id === e.dataTransfer.getData("text/plain"));
    if (!item) return;
    // Dropped below the cards: the end of the column.
    const others = items.filter((it) => it.id !== item.id);
    const last = others[others.length - 1];
    if (item.state !== state) props.onMove(item, state);
    else if (last && items[items.length - 1]?.id !== item.id) props.onMove(item, state, { after: last.reference });
  };
  return (
    <section
      aria-label={`${phone ? "Phone " : ""}${STATE_LABEL[state]}, ${items.length} work items`}
      className={`flex min-w-0 flex-col gap-2 rounded-md border bg-muted/30 p-2 ${over ? "border-primary" : ""}`}
      onDragOver={(e) => {
        if (!props.canWrite) return;
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={drop}
    >
      <h3 className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 px-1 text-xs font-semibold text-muted-foreground">
        <StateIcon state={state} />
        <span>{STATE_LABEL[state]}</span>
        <span className="font-normal">{items.length}</span>
        {state === "closed" && <span className="ml-auto font-normal">{props.closedAll ? "All" : "Last 14 days"}</span>}
      </h3>
      {items.length === 0 && <div aria-hidden="true" className="h-16 rounded border border-dashed" />}
      {items.map((it) => (
        <WorkCard key={it.id} item={it} lifted={lifted === it.id} returned={props.returned === it.id} onKey={onKey} props={props} />
      ))}
      {state === "closed" && <ClosedLink props={props} />}
      {state === "closed" && props.onArchiveClosed && (
        <button type="button" className="inline-flex min-h-6 items-center gap-1 px-1 text-left text-xs text-primary hover:underline" onClick={props.onArchiveClosed}>
          <Archive className="size-3 flex-none" aria-hidden="true" />
          Archive closed before…
        </button>
      )}
    </section>
  );
}

/** ClosedLink shows the older closed items the board leaves out, or hides them again. */
function ClosedLink({ props }: { props: BoardProps }) {
  if (props.closedAll) {
    return (
      <button type="button" className="px-1 text-left text-xs text-primary hover:underline" onClick={() => props.onShowClosed?.(false)}>
        Only the last 14 days
      </button>
    );
  }
  if (!props.closedMore) return null;
  return (
    <button type="button" className="px-1 text-left text-xs text-primary hover:underline" onClick={() => props.onShowClosed?.(true)}>
      {props.closedMore} more closed, show all
    </button>
  );
}

function cardRing(lifted: boolean, returned: boolean): string {
  if (lifted) return "outline outline-2 outline-offset-2 outline-primary -rotate-1 shadow-lg";
  if (returned) return "border-destructive ring-1 ring-destructive";
  return "hover:border-muted-foreground";
}

function WorkCard({
  item,
  lifted,
  returned,
  onKey,
  props,
}: {
  item: WorkItem;
  lifted: boolean;
  returned: boolean;
  onKey: (item: WorkItem, e: KeyboardEvent) => void;
  props: BoardProps;
}) {
  return (
    <article
      aria-label={`${item.reference} ${item.title}`}
      draggable={props.canWrite}
      onDragStart={(e) => e.dataTransfer.setData("text/plain", item.id)}
      onDrop={(e) => {
        // Dropped on a card: just before it, in its column.
        const dragged = props.items.find((it) => it.id === e.dataTransfer.getData("text/plain"));
        if (!props.canWrite || !dragged || dragged.id === item.id) return;
        e.preventDefault();
        e.stopPropagation();
        props.onMove(dragged, item.state, { before: item.reference });
      }}
      className={`relative flex flex-col gap-1.5 rounded border bg-background p-2 ${cardRing(lifted, returned)}`}
    >
      <div className="flex items-center gap-1.5">
        <span className="font-mono text-xs text-muted-foreground">{item.reference}</span>
        <span className="flex-1" />
        <CardMenu item={item} props={props} />
      </div>
      <button
        type="button"
        className="text-left text-sm leading-snug hover:underline"
        aria-describedby={props.canWrite ? "board-keys" : undefined}
        aria-pressed={props.canWrite ? lifted : undefined}
        onClick={() => props.onOpen(item)}
        onKeyDown={(e) => onKey(item, e)}
      >
        {item.title}
      </button>
      <CardChips item={item} />
      <div className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
        <Avatar email={item.assignee} />
        <span className="truncate">
          <Layers className="mr-0.5 inline size-3 align-[-2px]" aria-hidden="true" />
          {item.epic_title}
        </span>
        <span className="flex-1" />
        {item.due && !item.late && item.state !== "closed" && <span className="whitespace-nowrap font-mono">{dueText(item.due)}</span>}
      </div>
    </article>
  );
}

const CHIP = "inline-flex items-center gap-1 self-start rounded px-1.5 py-0.5 text-xs";

function CardChips({ item }: { item: WorkItem }) {
  return (
    <>
      <StateChips item={item} />
      {item.assignee_off_team && (
        <span className={`${CHIP} ${WARN}`}>
          <User className="size-3" aria-hidden="true" />
          Not on the team
        </span>
      )}
      {item.late && (
        <span className={`${CHIP} ${WARN}`}>
          <AlertTriangle className="size-3" aria-hidden="true" />
          Late, due {dueText(item.due)}
        </span>
      )}
    </>
  );
}

const WARN = "bg-amber-500/15 text-amber-700 dark:text-amber-400";
const DANGER = "bg-destructive/10 text-destructive";

/** StateChips is what a Blocked card waits on and how a Closed one ended. */
function StateChips({ item }: { item: WorkItem }) {
  if (item.state === "closed") return item.outcome ? <OutcomeChip outcome={item.outcome} /> : null;
  if (item.state !== "blocked") return null;
  return (
    <>
      {item.blocked_reason && (
        <span className={`${CHIP} ${DANGER}`}>
          <CircleSlash className="mt-0.5 size-3 flex-none" aria-hidden="true" />
          {item.blocked_reason}
        </span>
      )}
      {item.blocked_by && (
        <span className={`${CHIP} ${DANGER}`}>
          <Link2 className="size-3" aria-hidden="true" />
          Blocked by <span className="font-mono">{item.blocked_by.reference}</span>
          {item.blocked_by.archived && " (Archived)"}
        </span>
      )}
    </>
  );
}

function OutcomeChip({ outcome }: { outcome: string }) {
  const done = outcome === "done";
  return (
    <span className={`${CHIP} bg-muted ${done ? "text-green-700 dark:text-green-400" : "text-muted-foreground"}`}>
      {done ? <Check className="size-3" aria-hidden="true" /> : <X className="size-3" aria-hidden="true" />}
      {done ? "Done" : "Dropped"}
    </span>
  );
}

/** Avatar is an assignee's initials, or a dashed ring for nobody. */
export function Avatar({ email, size = 18 }: { email?: string; size?: number }) {
  const style = { width: size, height: size, fontSize: Math.round(size * 0.45) };
  if (!email) return <span title="No assignee" aria-label="No assignee" style={style} className="inline-flex flex-none rounded-full border border-dashed border-muted-foreground" />;
  return (
    <span title={email} aria-label={person(email)} style={style} className="inline-flex flex-none items-center justify-center rounded-full bg-primary/15 font-medium text-primary">
      {initials(email)}
    </span>
  );
}

function CardMenu({ item, props }: { item: WorkItem; props: BoardProps }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button type="button" aria-label={`Actions for ${item.reference}`} className="inline-flex size-6 items-center justify-center rounded hover:bg-muted">
          <Ellipsis className="size-3.5" aria-hidden="true" />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-52">
        {props.canWrite && (
          <>
            <DropdownMenuLabel className="text-xs text-muted-foreground">Move to</DropdownMenuLabel>
            {WORK_STATES.map((s) => (
              <DropdownMenuItem key={s} disabled={s === item.state} onSelect={() => props.onMove(item, s)}>
                <StateIcon state={s} />
                {STATE_LABEL[s]}
                {(s === "blocked" || s === "closed") && "…"}
                {s === item.state && <Check className="ml-auto size-3.5" aria-label="Where it is now" />}
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
          </>
        )}
        <DropdownMenuItem onSelect={() => props.onOpen(item)}>Open</DropdownMenuItem>
        {props.onArchive && archivable(item) && (
          <DropdownMenuItem onSelect={() => props.onArchive?.(item)}>
            <Archive aria-hidden="true" />
            Archive…
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
