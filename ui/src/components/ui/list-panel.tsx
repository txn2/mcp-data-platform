import * as React from "react";
import { ChevronDown } from "lucide-react";

import { cn } from "@/lib/utils";
import { Button } from "./button";

/** A list of choices that one of its fields opened, which is drawn at the end of the page. */
const LIST_OF_A_FIELD = "[data-slot=select-content]";

/** Closes on Escape, on a press outside and when the cursor leaves. Escape gives the cursor back to the button. */
function useClosing(open: boolean, close: () => void, box: React.RefObject<HTMLElement | null>, button: React.RefObject<HTMLElement | null>) {
  const latest = React.useRef(close);
  latest.current = close;
  React.useEffect(() => {
    if (!open) return;
    const outside = (e: Event) => {
      const { target } = e;
      if (target instanceof Element && !box.current?.contains(target) && !document.querySelector(LIST_OF_A_FIELD)) latest.current();
    };
    const escape = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || document.querySelector(LIST_OF_A_FIELD)) return;
      e.stopPropagation();
      latest.current();
      button.current?.focus();
    };
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("focusin", outside, true);
    document.addEventListener("keydown", escape, true);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("focusin", outside, true);
      document.removeEventListener("keydown", escape, true);
    };
  }, [open, box, button]);
}

const FIELDS = "input:not(:disabled), button:not(:disabled)";

/**
 * A button with a small panel of settings under it. Unlike a menu it stays
 * open while several of them are changed.
 */
export function ListPanel({ label, title, count = 0, footer, children }: {
  /** What the button says. */
  label: React.ReactNode;
  title: string;
  /** How many of its choices are in use. */
  count?: number;
  /** Below a line, always in view. Called with a way to close. */
  footer?: (close: () => void) => React.ReactNode;
  children: React.ReactNode;
}) {
  const [open, setOpen] = React.useState(false);
  const [right, setRight] = React.useState(false);
  const box = React.useRef<HTMLDivElement>(null);
  const panel = React.useRef<HTMLDivElement>(null);
  const button = React.useRef<HTMLButtonElement>(null);
  useClosing(open, () => setOpen(false), box, button);
  React.useLayoutEffect(() => {
    if (!open || !panel.current) return;
    // Under the button, or level with its other end where the window is too narrow.
    setRight(panel.current.getBoundingClientRect().right > document.documentElement.clientWidth - 8);
    panel.current.querySelector<HTMLElement>(FIELDS)?.focus();
  }, [open]);
  const close = () => {
    setOpen(false);
    button.current?.focus();
  };
  const toggle = () => {
    setRight(false);
    setOpen(!open);
  };
  return (
    <div ref={box} className="relative">
      <Button ref={button} type="button" variant="outline" className={cn(count > 0 && "border-primary bg-selected")} aria-haspopup="dialog" aria-expanded={open} onClick={toggle}>
        {label}
        {count > 0 && <span className="rounded-full bg-primary px-1.5 text-xs font-semibold text-primary-foreground">{count}<span className="sr-only"> chosen</span></span>}
        <ChevronDown aria-hidden />
      </Button>
      {open && (
        <div
          ref={panel}
          role="dialog"
          aria-label={title}
          className={cn("absolute top-full z-50 mt-1 flex w-68 max-w-[calc(100vw-1rem)] flex-col rounded-lg border bg-popover p-1.5 text-popover-foreground shadow-lg", right ? "right-0" : "left-0")}
        >
          <div className="max-h-80 min-h-0 overflow-y-auto">
            <div aria-hidden className="px-2 py-1 text-xs font-semibold text-muted-foreground">{title}</div>
            {children}
          </div>
          {footer && <div className="mt-1 border-t pt-1">{footer(close)}</div>}
        </div>
      )}
    </div>
  );
}
