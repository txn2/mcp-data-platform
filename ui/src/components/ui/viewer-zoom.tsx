import * as React from "react";
import { ZoomIn, ZoomOut } from "lucide-react";

import { canZoom, fitScale, nextZoom, startScale, type Size } from "@/lib/fileZoom";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { Counted, useViewerPlace, ViewerFrame, type ViewerFrameProps } from "./viewer";

const PRESSED = "aria-pressed:bg-selected aria-pressed:text-link";

/** Smaller, how large it is, larger, and the two sizes people ask for. */
export function ZoomTools({ scale, fitted, onStep, onFit, onActual, off = false }: {
  scale: number;
  fitted: boolean;
  onStep: (by: 1 | -1) => void;
  onFit: () => void;
  onActual: () => void;
  off?: boolean;
}) {
  return (
    <div role="group" aria-label="Zoom" className="flex items-center gap-1">
      <IconButton label="Zoom out" disabled={off || !canZoom(scale, -1)} onClick={() => onStep(-1)}><ZoomOut aria-hidden /></IconButton>
      <Counted><span className="inline-block min-w-[5ch] text-center">{Math.round(scale * 100)}%</span></Counted>
      <IconButton label="Zoom in" disabled={off || !canZoom(scale, 1)} onClick={() => onStep(1)}><ZoomIn aria-hidden /></IconButton>
      <Button type="button" variant="ghost" aria-pressed={fitted} disabled={off} className={cn(PRESSED, "max-md:min-w-11")} onClick={onFit}>Fit</Button>
      <Button type="button" variant="ghost" aria-pressed={!fitted && Math.abs(scale - 1) < 0.005} disabled={off} className={cn(PRESSED, "max-md:hidden")} onClick={onActual}>Actual size</Button>
    </div>
  );
}

/** The room there is for the drawing. In a page the height is what the page may give. */
function useRoom(fill: boolean | undefined) {
  const box = React.useRef<HTMLDivElement>(null);
  const [room, setRoom] = React.useState<Size>({ width: 0, height: 0 });
  React.useLayoutEffect(() => {
    const el = box.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const read = () => setRoom({ width: el.clientWidth - 32, height: (fill ? el.clientHeight : Math.min(window.innerHeight * 0.7, 640)) - 32 });
    const seen = new ResizeObserver(read);
    seen.observe(el);
    read();
    return () => seen.disconnect();
  }, [fill]);
  return { box, room };
}

/** Holding a mouse button moves the picture. A finger moves it without help. */
function useDrag(box: React.RefObject<HTMLDivElement | null>) {
  const from = React.useRef<{ x: number; y: number; left: number; top: number } | null>(null);
  return {
    onPointerDown: (e: React.PointerEvent<HTMLDivElement>) => {
      const el = box.current;
      if (e.pointerType !== "mouse" || e.button !== 0 || !el || !moves(el)) return;
      from.current = { x: e.clientX, y: e.clientY, left: el.scrollLeft, top: el.scrollTop };
    },
    onPointerMove: (e: React.PointerEvent<HTMLDivElement>) => {
      const el = box.current;
      if (!from.current || !el) return;
      el.scrollLeft = from.current.left - (e.clientX - from.current.x);
      el.scrollTop = from.current.top - (e.clientY - from.current.y);
    },
    onPointerUp: () => { from.current = null; },
    onPointerLeave: () => { from.current = null; },
  };
}

const moves = (el: HTMLElement) => el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1;

export interface ZoomFrameProps extends Omit<ViewerFrameProps, "still" | "bodyRef" | "bodyProps" | "children" | "tools"> {
  /** How large it is by itself. Null until it is drawn. */
  size: Size | null;
  /** fit: all of it. wide: the same, but a wide one starts where its words can be read. actual: its own size. */
  starts?: "fit" | "wide" | "actual";
  /** Behind something that can be seen through. */
  backing?: "plain" | "checked";
  /** Said in place of it, when it could not be drawn. The drawing stays in the page, so it can be drawn into again. */
  instead?: React.ReactNode;
  /** The size it is shown at, to give to what is drawn. */
  children: (shown: React.CSSProperties) => React.ReactNode;
}

/** How large it is: as it starts, until the reader says otherwise. */
function useScale(size: Size | null, room: Size, starts: "fit" | "wide" | "actual") {
  const [chosen, setChosen] = React.useState<number | "fit" | null>(null);
  const fit = size ? fitScale(size, room) : 1;
  const first = { fit: null, wide: startScale(fit), actual: 1 }[starts];
  const picked = chosen === "fit" ? null : chosen ?? first;
  return { scale: picked ?? fit, fit, fitted: picked === null, setChosen };
}

/** A picture or a drawing that can be made smaller, larger, and moved around. */
export function ZoomFrame({ size, starts = "fit", backing = "plain", instead, bodyClass, foot, children, ...frame }: ZoomFrameProps) {
  const { fill } = useViewerPlace();
  const { box, room } = useRoom(fill);
  const { scale, fit, fitted, setChosen } = useScale(size, room, starts);
  const drag = useDrag(box);
  const tools = <ZoomTools scale={scale} fitted={fitted} off={!size} onStep={(by) => setChosen(nextZoom(scale, by))} onFit={() => setChosen("fit")} onActual={() => setChosen(1)} />;
  const around = instead ? {} : { foot, tools };
  const larger = scale > fit + 0.005;
  return (
    <ViewerFrame
      {...frame}
      bodyRef={box}
      bodyProps={drag}
      bodyClass={cn("grid", !fill && "min-h-40", backing === "checked" && !instead && "checkerboard", larger && "cursor-grab active:cursor-grabbing", bodyClass)}
      {...around}
    >
      {instead}
      <div hidden={!!instead} className={cn("p-4", size ? "m-auto" : "w-full")}>{children(size ? { width: size.width * scale, height: size.height * scale } : {})}</div>
    </ViewerFrame>
  );
}

/** "1,200 × 800" */
export const saySides = (size: Size): string => `${Math.round(size.width).toLocaleString("en-US")} × ${Math.round(size.height).toLocaleString("en-US")}`;
