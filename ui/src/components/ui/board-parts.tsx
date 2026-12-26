import * as React from "react";
import { ArrowRight, ChevronDown, ChevronsDown, ChevronsUp, ChevronUp, GripVertical, LoaderCircle, Undo2 } from "lucide-react";

import type { Drag } from "@/lib/boardDrag";
import type { Moves, Refusal } from "@/lib/boardMoves";
import { stepsOf, type Place, type Placed, type Step } from "@/lib/boardOrder";
import { cn } from "@/lib/utils";
import type { Action } from "./action-menu";
import { Button } from "./button";

/** Everything a move says, for those who do not see it. */
export function Said({ said }: { said: { text: string; n: number } }) {
  return <p className="sr-only" role="status" aria-live="assertive"><span key={said.n}>{said.text}</span></p>;
}

export const Saving = () => (
  <span className="inline-flex min-h-control items-center gap-1.5 text-xs text-muted-foreground">
    <LoaderCircle className="size-3.5 motion-safe:animate-spin" aria-hidden />Saving…
  </span>
);

const ARROWS = ["ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight"];

/** The handle: dragged with a mouse, or picked up with Space and moved with the arrow keys. */
export function Grip({ name, item, held, onPick, onArrow, onPutBack }: {
  name: string;
  item: string;
  held: boolean;
  onPick: (back: string) => void;
  onArrow: (key: string, back: string) => void;
  onPutBack: (back?: string) => void;
}) {
  const focus = `grip-${item}`;
  const keys = (e: React.KeyboardEvent) => {
    if (!held) return;
    if (ARROWS.includes(e.key)) onArrow(e.key, focus);
    else if (e.key === "Escape") onPutBack(focus);
    else if (e.key === "Tab") return onPutBack();
    else return;
    e.preventDefault();
    e.stopPropagation();
  };
  return (
    <button
      type="button"
      data-focus={focus}
      aria-pressed={held}
      aria-label={`Move ${name}. ${held ? "Use the arrow keys to move, Space to drop, Escape to cancel" : "Press Space to pick up"}`}
      title="Drag to move, or press Space and use the arrow keys"
      className="grid h-control w-6 shrink-0 cursor-grab place-items-center rounded-sm text-muted-foreground outline-none hover:bg-accent hover:text-foreground focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring aria-pressed:bg-primary aria-pressed:text-primary-foreground"
      onClick={() => onPick(focus)}
      onKeyDown={keys}
    >
      <GripVertical className="size-3.5" aria-hidden />
    </button>
  );
}

/** Why a move was refused, on the thing itself, until it is answered. */
export function Refused({ item, refusal, onOk }: { item: string; refusal?: Refusal; onOk: () => void }) {
  if (!refusal) return null;
  return (
    <div className="flex items-start gap-2 rounded-sm bg-warn-surface px-2 py-1.5 text-xs">
      <Undo2 className="mt-0.5 size-3.5 shrink-0" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="wrap-anywhere">{refusal.text}</p>
        <div className="flex flex-wrap gap-3">
          {refusal.again && <Button variant="link" className="px-0" data-focus={`again-${item}`} onClick={refusal.again}>Try again</Button>}
          <Button variant="link" className="px-0 max-md:min-w-11" onClick={onOk}>OK</Button>
        </div>
      </div>
    </div>
  );
}

const STEPS = [
  { step: "top", label: "Move to top", icon: ChevronsUp, reason: "Already first." },
  { step: "up", label: "Move up", icon: ChevronUp, reason: "Already first." },
  { step: "down", label: "Move down", icon: ChevronDown, reason: "Already last." },
  { step: "end", label: "Move to bottom", icon: ChevronsDown, reason: "Already last." },
] as const;

/** The same moves in a menu. */
export function stepActions(items: Placed[], id: string, onMove: (to: Place) => void, only: Step[] = ["top", "up", "down", "end"]): Action[] {
  const to = stepsOf(items, id);
  return STEPS.filter((s) => only.includes(s.step)).map(({ step, label, icon, reason }) => ({
    id: step, label, icon,
    reason: to[step] ? undefined : reason,
    onSelect: () => onMove(to[step]!),
  }));
}

export function columnActions(columns: { id: string; title: string; lock?: string }[], now: string, onMove: (to: Place) => void): Action[] {
  return columns.filter((c) => c.id !== now).map((c) => ({
    id: `to:${c.id}`, label: `Move to ${c.title}`, icon: ArrowRight, reason: c.lock, onSelect: () => onMove({ in: c.id }),
  }));
}

const STEP = 20;
const MORE = 50;

/** The first 20, and the rest on demand. What was just moved is never among the rest. */
export function useShown(focus: (name: string) => void) {
  const [limits, setLimits] = React.useState<Record<string, number>>({});
  return (where: string, items: Placed[], last: string) => {
    const at = items.findIndex((x) => x.id === last);
    const chosen = limits[where] ?? STEP;
    const limit = at >= chosen ? at + 5 : chosen;
    const left = items.length - limit;
    const more = left > 0 && (
      <Button variant="link" wrap className="justify-self-start px-1" onClick={() => {
        setLimits({ ...limits, [where]: limit + MORE });
        focus(`open-${items[limit]!.id}`);
      }}>
        Show {Math.min(MORE, left)} more{left > MORE && ` (${left.toLocaleString("en-US")} remaining)`}
      </Button>
    );
    return { limit, more };
  };
}

const MARKS = {
  above: "shadow-[0_-3px_0_0_var(--color-primary)]",
  below: "shadow-[0_3px_0_0_var(--color-primary)]",
  into: "outline-2 -outline-offset-1 outline-primary",
};

/** How a thing looks while it is held, dragged or saved, was refused, or has another above it soon. */
export const itemLook = (id: string, moves: Pick<Moves<Placed>, "held" | "refused" | "isSaving">, drag: Pick<Drag, "id" | "over">) =>
  cn(
    moves.held === id && "outline-2 outline-offset-1 outline-primary",
    moves.refused[id] && "border-warn",
    moves.isSaving(id) && "opacity-75",
    drag.id === id && "opacity-40",
    drag.over?.mark?.id === id && MARKS[drag.over.mark.side],
  );

/** The name of a thing, which opens it. */
export function OpenName({ item, name, onOpen, className }: { item: string; name: string; onOpen: (id: string) => void; className?: string }) {
  return (
    <button
      type="button"
      data-focus={`open-${item}`}
      className={cn("cursor-pointer rounded-sm text-left font-medium wrap-anywhere outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring max-md:min-h-11", className)}
      onClick={() => onOpen(item)}
    >
      {name}
    </button>
  );
}
