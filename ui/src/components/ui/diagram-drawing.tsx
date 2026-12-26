import * as React from "react";
import * as TooltipPrimitive from "@radix-ui/react-tooltip";
import { Folder, Minus, Plus } from "lucide-react";

import {
  BOX, CHANGE_WORDS, edgePath, failed, neighbor, onTheWay, pieces, reach,
  type BoxEdge, type DiagramBox, type DiagramNode,
} from "@/lib/diagram";
import { LARGEST, SMALLEST, type DiagramState } from "@/lib/diagramState";
import { useTip } from "@/lib/useTip";
import { cn } from "@/lib/utils";
import { Button, IconButton } from "./button";
import { TooltipContent } from "./tooltip";

/** The words a page uses for its own diagram. */
export interface DiagramWords {
  /** Over the links that come in, and those that go out. */
  from: string;
  to: string;
  /** When nothing comes in, and when nothing goes out. */
  start: string;
  end: string;
  /** What is counted along a wide line. */
  unit: string;
}

/** More links than this only make a gray cloud, so they show for what is chosen. */
const MOST_LINES = 70;
/** The widest line, in a small drawing and in a large one. */
const WIDEST = { few: 20, many: 7 };

export const aboutNode = (n: DiagramNode) => [n.kind, n.note].filter(Boolean).join(", ");

export function Marked({ text, query }: { text: string; query: string }) {
  return pieces(text, query).map((p, i) => (p.found ? <mark key={i} className="bg-selected font-semibold text-link">{p.text}</mark> : <React.Fragment key={i}>{p.text}</React.Fragment>));
}

/** Which boxes and lines stand out: those on the way to and from the chosen one, or
 * those that were found. */
function useLight({ layout, chosen, found, query }: DiagramState) {
  const id = chosen && layout.boxOf.get(chosen.id);
  const way = React.useMemo(() => (id ? reach(layout.edges, id) : null), [layout, id]);
  const hits = query.trim() ? new Set(found.map((n) => layout.boxOf.get(n.id))) : null;
  return {
    id,
    box: (b: string) => (way ? b === id || way.before.has(b) || way.after.has(b) : !hits || hits.has(b)),
    line: (e: BoxEdge) => way !== null && Boolean(id) && onTheWay(e, id!, way),
  };
}

type Light = ReturnType<typeof useLight>;

/** How thick a line is: by what goes along it, or a little thicker when it stands out. */
function thickness(edge: BoxEdge, on: boolean, most: number, lines: number) {
  if (edge.weight > 0) return Math.max(1.5, (edge.weight / most) * (lines > 20 ? WIDEST.many : WIDEST.few));
  return on ? 2.25 : 1.5;
}

function EdgeLine({ edge, state, light, most, marker }: { edge: BoxEdge; state: DiagramState; light: Light; most: number; marker: string }) {
  const { boxes, edges } = state.layout;
  const on = light.line(edge);
  if (!on && edges.length > MOST_LINES) return null;
  const wide = edge.weight > 0;
  return (
    <path
      data-line={on ? "on" : "off"}
      d={edgePath(boxes.get(edge.from)!, boxes.get(edge.to)!, wide)}
      className={cn("fill-none", on ? "stroke-primary" : light.id ? "stroke-input opacity-25" : "stroke-input")}
      strokeWidth={thickness(edge, on, most, edges.length)}
      strokeDasharray={edge.starts ? "5 4" : undefined}
      markerEnd={wide ? undefined : `url(#${marker}${on ? "-on" : ""})`}
    />
  );
}

function EdgeLines({ state, light }: { state: DiagramState; light: Light }) {
  const { layout } = state;
  const marker = React.useId();
  const most = Math.max(1, ...layout.edges.map((e) => e.weight));
  const arrow = (id: string, fill: string) => (
    <marker id={id} viewBox="0 0 8 8" refX="6" refY="4" markerUnits="userSpaceOnUse" markerWidth="10" markerHeight="10" orient="auto">
      <path d="M0 0L8 4L0 8z" className={fill} />
    </marker>
  );
  return (
    <svg width={layout.width} height={layout.height} aria-hidden className="absolute inset-0">
      <defs>{arrow(marker, "fill-input")}{arrow(`${marker}-on`, "fill-primary")}</defs>
      {layout.edges.map((e) => <EdgeLine key={`${e.from} ${e.to}`} edge={e} state={state} light={light} most={most} marker={marker} />)}
    </svg>
  );
}

const boxLook =
  "absolute z-1 flex cursor-pointer items-center gap-2 rounded-lg border border-input bg-card px-2.5 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:inset-ring aria-pressed:inset-ring-primary";
const faded = "border-border bg-background text-muted-foreground";
const place = (b: DiagramBox): React.CSSProperties => ({ left: b.x, top: b.y, width: BOX.width, height: BOX.height });

function GroupBox({ box, state, faint, tab }: { box: DiagramBox; state: DiagramState; faint: boolean; tab: number }) {
  const { key, name, count, failed: bad } = box.group!;
  const wrong = bad > 0 ? `. ${bad} failed` : "";
  return (
    <WholeName name={name}>{(line) => <button
      type="button"
      data-spot={`box:${box.id}`}
      tabIndex={tab}
      aria-expanded={false}
      className={cn(boxLook, "shadow-[3px_3px_0_-1px_hsl(var(--card)),3px_3px_0_0_hsl(var(--input))]", faint && faded, bad > 0 && "border-destructive")}
      style={place(box)}
      onClick={() => state.openGroup(key)}
    >
      <Folder aria-hidden className="size-4 shrink-0 text-soft-foreground" />
      <BoxWords name={name} line={line}>{count}, select to expand{wrong}</BoxWords>
    </button>}</WholeName>
  );
}

function BoxWords({ name, gone, line, children }: { name: React.ReactNode; gone?: boolean; line: React.Ref<HTMLSpanElement>; children: React.ReactNode }) {
  return (
    <span className="min-w-0 flex-1">
      <span ref={line} className={cn("block truncate font-medium", gone && "line-through")}>{name}</span>
      <span className="block truncate text-xs text-muted-foreground">{children}</span>
    </span>
  );
}

/** A box whose name is cut shows all of it when it is pointed at or reached by keyboard. */
function WholeName({ name, children }: { name: string; children: (line: React.Ref<HTMLSpanElement>) => React.ReactElement }) {
  const line = React.useRef<HTMLSpanElement>(null);
  const tip = useTip(() => line.current !== null && line.current.scrollWidth > line.current.clientWidth);
  return (
    <TooltipPrimitive.Root open={tip.open} onOpenChange={tip.onOpenChange}>
      <TooltipPrimitive.Trigger asChild {...tip.trigger}>{children(line)}</TooltipPrimitive.Trigger>
      <TooltipContent className="max-w-130 wrap-anywhere">{name}</TooltipContent>
    </TooltipPrimitive.Root>
  );
}

/** What a person sees in the drawing around a box, for one who hears it. */
function sayAround(n: DiagramNode, state: DiagramState, words: DiagramWords) {
  const { edges } = state.facts;
  const status = n.status && !failed(n) ? `, ${n.status.word}` : "";
  return `${status}. ${words.from}: ${edges.filter((e) => e.to === n.id).length}. ${words.to}: ${edges.filter((e) => e.from === n.id).length}`;
}

/** The second line of a box: what is wrong or different comes first. */
function NodeNote({ node: n }: { node: DiagramNode }) {
  return (
    <>
      {n.change && <><b className="font-semibold">{CHANGE_WORDS[n.change.mark]}</b>. </>}
      {failed(n) && <><b className="font-semibold text-destructive">{n.status!.word}</b>. </>}
      {aboutNode(n)}
    </>
  );
}

function NodeBox({ box, state, words, faint, tab }: { box: DiagramBox; state: DiagramState; words: DiagramWords; faint: boolean; tab: number }) {
  const n = box.node!;
  const gone = n.change?.mark === "gone";
  const current = state.query.trim() !== "" && state.found[state.match]?.id === n.id;
  const Icon = n.icon;
  return (
    <WholeName name={n.name}>{(line) => <button
      type="button"
      data-spot={`box:${box.id}`}
      tabIndex={tab}
      aria-pressed={state.chosen?.id === n.id}
      aria-current={current || undefined}
      className={cn(boxLook, faint && faded, failed(n) && "border-destructive", gone && "border-dashed", "aria-[current]:outline-3 aria-[current]:outline-solid aria-[current]:outline-offset-1 aria-[current]:outline-warn")}
      style={place(box)}
      onClick={() => state.pick(n.id)}
    >
      <Icon aria-hidden className="size-4 shrink-0 text-soft-foreground" />
      <BoxWords name={<Marked text={n.name} query={state.query} />} gone={gone} line={line}>
        <NodeNote node={n} /><span className="sr-only">{sayAround(n, state, words)}</span>
      </BoxWords>
    </button>}</WholeName>
  );
}

function Heading({ box, state }: { box: DiagramBox; state: DiagramState }) {
  const h = box.heading!;
  return (
    <div className="absolute flex h-6 items-center justify-between gap-1.5 text-xs text-soft-foreground" style={{ left: box.x, top: box.y - 25, width: BOX.width }}>
      <span className="truncate" title={h.name}>{h.name}</span>
      {h.closes && <button type="button" aria-label={`Close ${h.name}`} className="cursor-pointer rounded-md px-1 font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:-my-2.5 max-md:min-h-11 max-md:min-w-11" onClick={() => state.closeGroup(h.key)}>Close</button>}
    </div>
  );
}

/** Brings the box into view, or keeps the middle where it was when the size
 * changes. It moves only when it has to, so the drawing does not jump. */
function useMoves(canvas: React.RefObject<HTMLDivElement | null>, state: DiagramState) {
  const { layout, zoom, move, zoomTo } = state;
  React.useLayoutEffect(() => {
    const el = canvas.current;
    const next = move.current;
    if (!el || !next) return;
    move.current = null;
    if (next.to === "middle") {
      el.scrollTo(next.x * zoom - el.clientWidth / 2, next.y * zoom - el.clientHeight / 2);
      return;
    }
    if (next.to === "all") {
      const high = Math.min(TALLEST, parseFloat(getComputedStyle(el).maxHeight) || TALLEST);
      const fits = Math.min((el.clientWidth - 4) / layout.width, (high - 20) / layout.height);
      zoomTo(Math.max(0.02, Math.min(1, Math.floor(fits * 100) / 100)), { x: 0, y: 0 });
      return;
    }
    const box = layout.boxes.get(layout.boxOf.get(next.id) ?? next.id);
    if (box) bringIn(el, box, zoom, next.center ? BOX.width : 8);
  });
}

function bringIn(el: HTMLElement, box: DiagramBox, zoom: number, beside: number) {
  const x = box.x * zoom;
  const y = box.y * zoom;
  const width = BOX.width * zoom;
  const height = BOX.height * zoom;
  if (x < el.scrollLeft + beside || x + width > el.scrollLeft + el.clientWidth - beside) el.scrollLeft = x - (el.clientWidth - width) / 2;
  if (y < el.scrollTop + 8 || y + height > el.scrollTop + el.clientHeight - 8) el.scrollTop = y - (el.clientHeight - height) / 2;
}

const TALLEST = 520;

const middleOf = (el: HTMLElement | null, zoom: number) =>
  el ? { x: (el.scrollLeft + el.clientWidth / 2) / zoom, y: (el.scrollTop + el.clientHeight / 2) / zoom } : undefined;

/** Dragging the empty part moves the drawing. A finger scrolls it by itself. */
function useDrag(canvas: React.RefObject<HTMLDivElement | null>) {
  const from = React.useRef<{ x: number; y: number; left: number; top: number } | null>(null);
  const [dragging, setDragging] = React.useState(false);
  const stop = () => {
    from.current = null;
    setDragging(false);
  };
  return {
    dragging,
    handlers: {
      onPointerDown(e: React.PointerEvent<HTMLDivElement>) {
        const el = canvas.current;
        if (!el || e.button !== 0 || e.pointerType === "touch" || (e.target as Element).closest("button")) return;
        // The scroll bars are the browser's.
        if (e.nativeEvent.offsetX > el.clientWidth && e.target === el) return;
        from.current = { x: e.clientX, y: e.clientY, left: el.scrollLeft, top: el.scrollTop };
        el.setPointerCapture(e.pointerId);
        setDragging(true);
      },
      onPointerMove(e: React.PointerEvent) {
        if (!from.current) return;
        canvas.current!.scrollLeft = from.current.left - (e.clientX - from.current.x);
        canvas.current!.scrollTop = from.current.top - (e.clientY - from.current.y);
      },
      onPointerUp: stop,
      onPointerCancel: stop,
    },
  };
}

const bounded = (zoom: number, from: number) => Math.min(LARGEST, Math.max(Math.min(SMALLEST, from), Math.round(zoom * 100) / 100));

/** The wheel alone scrolls, as everywhere. With Ctrl or Command it changes the size,
 * which only a listener that is not passive can keep from the browser. */
function useWheelZoom(canvas: React.RefObject<HTMLDivElement | null>, state: DiagramState) {
  const latest = React.useRef(state);
  React.useEffect(() => { latest.current = state; });
  React.useEffect(() => {
    const el = canvas.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      const { zoom, zoomTo } = latest.current;
      const grown = e.deltaY < 0;
      // At a very small size a tenth more rounds to nothing.
      const next = Math.abs(zoom * 0.1) < 0.01 ? zoom + (grown ? 0.01 : -0.01) : zoom * (grown ? 1.1 : 0.9);
      zoomTo(bounded(next, zoom), middleOf(el, zoom));
    };
    el.addEventListener("wheel", onWheel, { passive: false });
    return () => el.removeEventListener("wheel", onWheel);
  }, [canvas]);
}

function sizeNote(zoom: number) {
  if (zoom < 0.12) return "Too many items to show. Collapse some groups";
  return zoom < 0.5 ? "Names are too small to read" : "";
}

function SizeBar({ canvas, state }: { canvas: React.RefObject<HTMLDivElement | null>; state: DiagramState }) {
  const { zoom, zoomTo, focusOn } = state;
  const by = (amount: number) => {
    const next = bounded(zoom + amount, zoom);
    // The button that was pressed turns off at the limit.
    if (next >= LARGEST) focusOn("smaller");
    if (next <= SMALLEST) focusOn("larger");
    zoomTo(next, middleOf(canvas.current, zoom));
  };
  const note = sizeNote(zoom);
  return (
    <div role="group" aria-label="Zoom" className="flex flex-wrap items-center gap-1.5 border-t bg-card px-2 py-1">
      <IconButton label="Zoom out" data-spot="smaller" disabled={zoom <= SMALLEST} onClick={() => by(-0.15)}><Minus aria-hidden /></IconButton>
      <span role="status" className="text-xs text-muted-foreground tabular-nums">{Math.round(zoom * 100)}%{note && <span className="block">{note}</span>}</span>
      <IconButton label="Zoom in" data-spot="larger" disabled={zoom >= LARGEST} onClick={() => by(0.15)}><Plus aria-hidden /></IconButton>
      <Button variant="ghost" data-spot="show-all" onClick={state.showAll}>Fit to view</Button>
      {zoom !== 1 && <Button variant="ghost" onClick={() => { focusOn("show-all"); zoomTo(1, middleOf(canvas.current, zoom)); }}>Actual size</Button>}
    </div>
  );
}

const ARROWS = new Set(["ArrowDown", "ArrowUp", "ArrowRight", "ArrowLeft", "Home", "End"]);

/**
 * The drawing: named columns read from left to right. It is one stop of the Tab key;
 * the arrows go from one box to the next, along the links.
 */
export function DiagramDrawing({ title, heads, state, words, legend }: {
  title: string;
  /** The name of each column, by its number. */
  heads: Readonly<Record<number, string>>;
  state: DiagramState;
  words: DiagramWords;
  legend: React.ReactNode;
}) {
  const canvas = React.useRef<HTMLDivElement>(null);
  const { layout, zoom, cursor } = state;
  const light = useLight(state);
  const drag = useDrag(canvas);
  useMoves(canvas, state);
  useWheelZoom(canvas, state);

  // One box holds the Tab stop, also when the one that did is gone.
  const stop = [cursor, light.id, layout.columns[0]?.[0]?.id].find((id) => id && layout.boxes.has(id));
  const onKeyDown = (e: React.KeyboardEvent) => {
    const spot = (e.target as HTMLElement).dataset["spot"];
    if (!ARROWS.has(e.key) || !spot?.startsWith("box:") || e.altKey || e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    const next = neighbor(layout, spot.slice(4), e.key);
    if (next) state.moveTo(next.id);
  };
  const shared = (b: DiagramBox) => ({ box: b, state, faint: !light.box(b.id), tab: b.id === stop ? 0 : -1 });
  return (
    <div className="min-w-0 overflow-hidden rounded-lg border">
      <div
        ref={canvas}
        data-slot="diagram-canvas"
        role="group"
        aria-label={`${title}, diagram. Use the arrow keys to move between items.`}
        className={cn("relative max-h-[min(64vh,520px)] overflow-auto bg-background max-md:max-h-100", drag.dragging ? "cursor-grabbing select-none" : "cursor-grab", state.chosen && "@max-5xl:max-h-80")}
        style={{ height: Math.min(TALLEST, Math.max(170, Math.round(layout.height * zoom) + 16)) }}
        onKeyDown={onKeyDown}
        {...drag.handlers}
      >
        <div style={{ width: layout.width * zoom, height: layout.height * zoom }}>
          <div className="relative origin-top-left" style={{ width: layout.width, height: layout.height, transform: `scale(${zoom})` }}>
            {state.facts.nodes.length > 1 && layout.columns.map((column) => (
              <div key={column[0]!.x} className="absolute top-2 truncate text-xs font-semibold text-soft-foreground" style={{ left: column[0]!.x, width: BOX.width }}>{heads[column[0]!.column]}</div>
            ))}
            <EdgeLines state={state} light={light} />
            <TooltipPrimitive.Provider delayDuration={300}>{layout.columns.flat().map((b) => (
              <React.Fragment key={b.id}>
                {b.heading && <Heading box={b} state={state} />}
                {b.group ? <GroupBox {...shared(b)} /> : <NodeBox {...shared(b)} words={words} />}
              </React.Fragment>
            ))}</TooltipPrimitive.Provider>
          </div>
        </div>
      </div>
      <SizeBar canvas={canvas} state={state} />
      <p className="border-t p-2 text-xs text-muted-foreground">{legend}</p>
    </div>
  );
}

export const tooManyLines = (state: DiagramState) => state.layout.edges.length > MOST_LINES;
