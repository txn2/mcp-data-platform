import { useEffect, useLayoutEffect, useRef, type ReactNode, type RefObject } from "react";
import { X } from "lucide-react";

import { BottomSheet } from "@/components/patterns/BottomSheet";
import { IconButton } from "@/components/ui/button";
import { useIsMobile } from "@/hooks/useIsMobile";

const WIDE = 336;
const EDGE = 10;
/** From the side of a widget to past its three dots, and below its heading. */
const PAST_DOTS = 41;
const HEAD = 44;

/** What scrolls the page, or nothing where the window does. */
export function scrollerOf(el: HTMLElement | null): HTMLElement | null {
  for (let at = el?.parentElement ?? null; at; at = at.parentElement) {
    if (/auto|scroll/.test(getComputedStyle(at).overflowY)) return at;
  }
  return null;
}

/** The part of the screen the page is seen in, below what stays in sight while editing. */
function inSight(grid: HTMLElement, bar: number) {
  const box = scrollerOf(grid)?.getBoundingClientRect();
  return { top: Math.max(box?.top ?? 0, 0) + bar + EDGE, bottom: Math.min(box?.bottom ?? window.innerHeight, window.innerHeight) - EDGE };
}

const CONTROLS = "button:not(:disabled), input:not(:disabled)";

/** Whether a key went to a list that one of the fields opened. A hint that is fading takes Escape too, and is none. */
const ofAList = (at: HTMLElement, box: HTMLElement | null) => !box?.contains(at) || at.getAttribute("aria-expanded") === "true";

interface Props {
  title: string;
  /** Where the widget stands on Home. */
  beside: { x: number; y: number; w: number };
  /** How high the bar is that stays above the page while editing. */
  bar: number;
  opener: RefObject<HTMLButtonElement | null>;
  onClose: () => void;
  children: ReactNode;
}

/** The settings of a widget: beside it, all of them within the screen, and on a phone a sheet from below. */
export function SettingsPlace(props: Props) {
  if (useIsMobile()) return <BottomSheet open onOpenChange={(open) => { if (!open) props.onClose(); }} title={props.title}>{props.children}</BottomSheet>;
  return <Beside {...props} />;
}

function Beside({ title, beside, bar, opener, onClose, children }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);

  // After every render: the widget changes its place and height with its settings.
  useLayoutEffect(() => {
    const el = box.current;
    const grid = el?.offsetParent as HTMLElement | null;
    if (!el || !grid) return;
    const place = () => {
      const sight = inSight(grid, bar);
      const from = grid.getBoundingClientRect().top;
      el.style.maxHeight = `${sight.bottom - sight.top}px`;
      const before = beside.x >= WIDE + 8;
      const wanted = beside.y + (before ? 0 : HEAD);
      const top = Math.max(Math.min(wanted, sight.bottom - from - el.offsetHeight), sight.top - from);
      // Low on the screen it moves up, and then stands past the three dots that close it.
      const over = beside.x + (top < wanted ? PAST_DOTS : 8);
      el.style.top = `${top}px`;
      el.style.left = `${Math.max(0, Math.min(before ? beside.x - WIDE - 6 : over, grid.clientWidth - WIDE))}px`;
    };
    place();
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  });

  useEffect(() => {
    body.current?.querySelector<HTMLElement>(CONTROLS)?.focus({ preventScroll: true });
  }, []);

  // A press elsewhere closes it, but not one in a list that one of its fields opened, or on the message below.
  useEffect(() => {
    const press = (e: PointerEvent) => {
      const at = e.target as HTMLElement;
      if (box.current?.contains(at) || opener.current?.contains(at) || at.closest("[role=listbox],[data-radix-popper-content-wrapper],[data-slot=toast]")) return;
      onClose();
    };
    document.addEventListener("pointerdown", press);
    return () => document.removeEventListener("pointerdown", press);
  }, [onClose, opener]);

  return (
    <div
      ref={box}
      role="dialog"
      aria-label={title}
      data-no-drag
      onKeyDown={(e) => {
        if (e.key !== "Escape" || (e.defaultPrevented && ofAList(e.target as HTMLElement, box.current))) return;
        e.stopPropagation();
        onClose();
        opener.current?.focus();
      }}
      className="absolute z-20 flex w-84 cursor-default flex-col rounded-lg border border-input bg-card shadow-lg"
    >
      <div className="flex items-center gap-2 pt-2.5 pr-2 pb-1 pl-4">
        <h3 className="min-w-0 flex-1 font-semibold wrap-anywhere">{title.replace(/^Settings of /, "")}</h3>
        <IconButton label="Close" onClick={() => { onClose(); opener.current?.focus(); }}><X /></IconButton>
      </div>
      <div ref={body} className="flex min-h-0 flex-1 flex-col">{children}</div>
    </div>
  );
}
