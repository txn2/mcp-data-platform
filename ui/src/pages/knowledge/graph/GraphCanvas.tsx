import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Minus, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useLatest } from "@/lib/useLatest";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { fitted, zoomAt, type Kind, type Size } from "./camera";
import { wordsOf } from "./kinds";
import { onScreen, paint, radius, zoomed, type Camera, type Scene, type TitleBox } from "./paint";
import { aroundPlaces, networkPlaces, typePlaces } from "./places";
import type { Graph } from "./useGraph";
import { useLook } from "./useLook";
import { useMoves } from "./useMoves";

/** What is drawn for the address. */
function useScene(graph: Graph, size: Size | undefined): Scene | undefined {
  const { net, layout, topics, center, view: { view, steps, off }, item, topic, connection, lit, litLinks } = graph;
  const kind: Kind = center >= 0 ? "around" : view === "type" ? "type" : "network";
  const hidden = off.join();
  const { width, height } = size ?? { width: 0, height: 0 };
  const places = useMemo(() => {
    if (!width || !height) return undefined;
    const without = new Set(hidden.split(","));
    if (kind === "around") return aroundPlaces(net, center, steps, without);
    return kind === "type" ? typePlaces(net, topics, without, { width, height }) : networkPlaces(net, layout, without);
  }, [net, layout, topics, kind, center, steps, hidden, width, height]);
  return useMemo(() => places && { net, layout, topics, places, kind, center, selected: item, topic, connection, lit, litLinks }, [net, layout, topics, places, kind, center, item, topic, connection, lit, litLinks]);
}

/** What is selected, as text: the view moves there when it changes. */
const keyOf = ({ kind, center, selected, topic, connection }: Omit<Scene, "net" | "layout" | "topics" | "places" | "lit" | "litLinks">, steps: number, check: string) => [kind, center, steps, selected, topic, connection?.items.join("-"), check].join();

/** The items the view moves to: what is selected with what is near it, or all of them. */
function near({ net, layout, places, kind, lit, selected }: Scene): Iterable<number> {
  if (kind !== "network" || !lit) return places.x.keys();
  if (selected < 0) return lit;
  const beside = [...lit].filter((i) => places.on[i] && layout.of[i] === layout.of[selected]);
  return beside.length > 1 ? beside : net.items[selected]!.links ? lit : places.x.keys();
}

/** A finger or a pointer may be this far from an item, in pixels. */
const REACH = 9;

function itemAt({ net, places }: Scene, camera: Camera, x: number, y: number): number {
  let [found, least] = [-1, REACH];
  net.items.forEach(({ links }, i) => {
    if (!places.on[i]) return;
    const [px, py] = onScreen(places, camera, i);
    const away = Math.max(0, Math.hypot(px - x, py - y) - radius(links) * zoomed(camera.k));
    if (away < least) [found, least] = [i, away];
  });
  return found;
}

/** Names the item that is pointed at. */
function Pointed({ scene, item, camera, size }: { scene: Scene; item: number; camera: Camera; size: Size }) {
  const { name, kind, state, links } = scene.net.items[item]!;
  const [x, y] = onScreen(scene.places, camera, item);
  const { one } = wordsOf(kind);
  return (
    <div aria-hidden className="pointer-events-none absolute z-10 grid w-max max-w-70 rounded-md border bg-popover px-2.5 py-1.5 text-popover-foreground shadow-md" style={{ left: Math.max(8, Math.min(x + 14, size.width - 290)), top: Math.min(y + 14, size.height - 70) }}>
      <b className="font-semibold wrap-anywhere">{name}</b>
      <span className="text-xs text-muted-foreground">{state === "deleted" ? `${one}, deleted` : one} · {plural(links, "link")}</span>
    </div>
  );
}

const CANVAS = "absolute inset-0 size-full touch-none outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring";

/** At most two pixels of the canvas for one of the screen: more cannot be seen. */
const density = () => Math.min(2, window.devicePixelRatio || 1);

/** How large the element is, as it changes. */
function useSize(box: RefObject<HTMLElement | null>): Size | undefined {
  const [size, setSize] = useState<Size>();
  useLayoutEffect(() => {
    const el = box.current!;
    const measure = () => {
      const { clientWidth: width, clientHeight: height } = el;
      setSize((was) => (was?.width === width && was.height === height ? was : { width, height }));
    };
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    measure();
    return () => watch.disconnect();
  }, [box]);
  return size;
}

/** Draws the network, and moves the view to what is selected. */
function useDrawing(graph: Graph, canvas: RefObject<HTMLCanvasElement | null>) {
  const { view } = graph;
  const size = useSize(canvas);
  const [hover, setHover] = useState(-1);
  const camera = useRef<Camera>({ x: 0, y: 0, k: 1 });
  const titles = useRef<TitleBox[]>([]);
  /** The reader has moved it since it was last fitted. */
  const own = useRef(false);
  /** What a press on the drawing itself selects: the view stays where it is. */
  const pressed = useRef("");
  const look = useLook();
  const scene = useScene(graph, size);
  const live = useLatest({ scene, look, hover, size });

  const frame = useRef(0);
  const draw = useCallback(() => {
    cancelAnimationFrame(frame.current);
    frame.current = requestAnimationFrame(() => {
      const { scene: now, look: colors, hover: over, size: box } = live.current;
      const g = canvas.current?.getContext("2d");
      if (!g || !now || !box) return;
      g.setTransform(density(), 0, 0, density(), 0, 0);
      titles.current = paint({ g, ...box, camera: camera.current, look: colors, hover: over }, now);
    });
  }, [canvas, live]);
  const fit = useCallback((now: Scene, items: Iterable<number>, box: Size) => {
    camera.current = fitted(now.places, items, box, now.kind);
    own.current = false;
    draw();
  }, [draw]);

  const key = scene ? keyOf(scene, view.steps, view.check) : "";
  const shown = useRef({ key: "", size });
  useLayoutEffect(() => {
    if (!scene || !size) return;
    const changed = shown.current.key !== key;
    const stays = changed ? pressed.current === key : own.current || shown.current.size === size;
    if (changed) pressed.current = "";
    shown.current = { key, size };
    if (stays) draw();
    else fit(scene, near(scene), size);
  }, [scene, size, key, draw, fit]);

  useEffect(draw, [look, hover, draw]);
  useEffect(() => {
    // The names are drawn again once the portal's font is there.
    void document.fonts?.ready.then(draw);
    return () => cancelAnimationFrame(frame.current);
  }, [draw]);

  return {
    scene, size, hover, camera, titles, setHover,
    move: (to: (was: Camera) => Camera) => {
      camera.current = to(camera.current);
      own.current = true;
      setHover(-1);
      draw();
    },
    showAll: () => { if (scene && size) fit(scene, scene.places.x.keys(), size); },
    /** Selects something without moving the view. */
    selectHere: (item: number, select: () => void) => {
      if (scene) pressed.current = keyOf({ ...scene, selected: item, topic: -1, connection: null }, view.steps, "");
      select();
    },
  };
}

/** The network on a canvas, which the reader can move and zoom. */
export function GraphCanvas({ graph, children }: { graph: Graph; children?: ReactNode }) {
  const { act, net } = graph;
  const canvas = useRef<HTMLCanvasElement>(null);
  const { scene, size, hover, camera, titles, setHover, move, showAll, selectHere } = useDrawing(graph, canvas);

  const itemUnder = (x: number, y: number) => (scene ? itemAt(scene, camera.current, x, y) : -1);
  const zoom = (by: number) => move((was) => zoomAt(was, by, [size!.width / 2, size!.height / 2]));
  const clear = () => selectHere(-1, act.clear);
  const press = (x: number, y: number) => {
    const item = itemUnder(x, y);
    if (item >= 0) return selectHere(item, () => act.pick(item));
    const title = titles.current.find(({ box: [left, top, right, bottom] }) => x > left && x < right && y > top && y < bottom);
    return title ? act.pickTopic(title.topic) : clear();
  };
  const open = (x: number, y: number) => {
    const item = itemUnder(x, y);
    if (item >= 0 && net.items[item]!.links > 0) act.around(item);
  };
  const moves = useMoves(canvas, { move, press, open, zoom, clear, point: (at) => setHover(at ? itemUnder(...at) : -1) });

  return (
    <>
      <canvas
        ref={canvas}
        width={(size?.width ?? 0) * density()}
        height={(size?.height ?? 0) * density()}
        tabIndex={0}
        role="application"
        aria-label="Graph of the items and their links. Use the arrow keys to move and plus or minus to zoom. The Table view lists the same items as text."
        className={cn(CANVAS, hover >= 0 ? "cursor-pointer" : "cursor-grab active:cursor-grabbing")}
        {...moves}
      />
      {children}
      {scene && size && hover >= 0 && <Pointed scene={scene} item={hover} camera={camera.current} size={size} />}
      <div className="absolute right-3.5 bottom-3.5 flex gap-1.5">
        <Button type="button" variant="outline" size="icon" className="max-md:hidden" aria-label="Zoom in" title="Zoom in" onClick={() => zoom(1.5)}><Plus aria-hidden /></Button>
        <Button type="button" variant="outline" size="icon" className="max-md:hidden" aria-label="Zoom out" title="Zoom out" onClick={() => zoom(1 / 1.5)}><Minus aria-hidden /></Button>
        <Button type="button" variant="outline" onClick={showAll}>Show all</Button>
      </div>
    </>
  );
}
