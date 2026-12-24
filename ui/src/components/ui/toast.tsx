import * as React from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";

import { holdToast, hushToast, releaseToast, useToastState } from "@/lib/toast";
import { cn } from "@/lib/utils";

const PRESS = "inline-flex h-control min-w-control cursor-pointer items-center justify-center rounded-sm px-2.5 font-semibold underline underline-offset-2 focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-background";

/**
 * The message at the bottom of the screen: something just happened. It needs no
 * answer and goes by itself, but waits for whoever is on it. Shown with
 * `toast()` from lib/toast. The portal's frame draws this once.
 */
export function Toasts() {
  const shown = useToastState((s) => s.shown);
  const places = useToastState((s) => s.places);
  const from = React.useRef<HTMLElement | null>(null);
  const place = places[places.length - 1];

  // The cursor goes back to where it was, since what it was on is gone.
  const close = (then?: () => void) => {
    hushToast();
    if (from.current?.isConnected) from.current.focus();
    then?.();
  };
  const entered = (e: React.FocusEvent) => {
    holdToast();
    if (e.relatedTarget instanceof HTMLElement && !e.currentTarget.contains(e.relatedTarget)) from.current = e.relatedTarget;
  };

  const box = (
    <div role="status" className={cn(!place && "pointer-events-none fixed inset-x-4 bottom-6 z-70 flex justify-center max-md:bottom-18", !shown && "contents")}>
      {shown && (
        <div
          data-slot="toast"
          onPointerEnter={holdToast}
          onPointerLeave={releaseToast}
          onFocus={entered}
          onBlur={releaseToast}
          className={cn("pointer-events-auto flex items-center gap-1 rounded-md bg-foreground py-1.5 pr-1.5 pl-3.5 text-background shadow-lg", place ? "w-full shadow-none" : "max-w-140")}
        >
          <span className="mr-1.5 min-w-0 flex-1 wrap-anywhere">{shown.text}</span>
          {shown.undo && <button type="button" className={PRESS} onClick={() => close(shown.undo)}>Undo</button>}
          {shown.open && <button type="button" className={PRESS} onClick={() => close(shown.open!.run)}>{shown.open.label ?? "Open"}</button>}
          <button type="button" aria-label="Close this message" className={cn(PRESS, "px-0")} onClick={() => close()}><X className="size-3.5" aria-hidden /></button>
        </div>
      )}
    </div>
  );
  return place ? createPortal(box, place) : box;
}
