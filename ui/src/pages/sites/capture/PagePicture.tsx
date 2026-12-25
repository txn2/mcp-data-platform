import { useEffect, useRef, useState, type CSSProperties, type PointerEvent } from "react";

import type { CapturePicture, PagePlace, Rect } from "@/api/sites/captures";
import { AuthImg } from "@/components/AuthImg";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { kindWord } from "./ElementField";

type Point = { x: number; y: number };

const share = (n: number) => `${(n * 100).toFixed(3)}%`;
/** Where a part of the page is on the picture. */
const boxOf = (r: Rect, on: Rect): CSSProperties => ({ left: share((r.x - on.x) / on.width), top: share((r.y - on.y) / on.height), width: share(r.width / on.width), height: share(r.height / on.height) });
const isOn = (r: Rect, on: Rect) => r.y < on.y + on.height && r.y + r.height > on.y && r.x < on.x + on.width && r.x + r.width > on.x;

const NEAR = 0.03;

/** The area between two corners, in pixels of the page. */
export function areaOf(a: Point, b: Point, on: Rect): Rect {
  return {
    x: Math.round(on.x + Math.min(a.x, b.x) * on.width), y: Math.round(on.y + Math.min(a.y, b.y) * on.height),
    width: Math.max(1, Math.round(Math.abs(a.x - b.x) * on.width)), height: Math.max(1, Math.round(Math.abs(a.y - b.y) * on.height)),
  };
}

export type Picking = "" | "element" | "area";

/** The picture, with marks on it, or with what can be selected in it. */
export function PagePicture({ src, picture: p, alt, marks, picking, places, area, corner, onElement, onArea, onCorner }: {
  src: string;
  picture: CapturePicture;
  alt: string;
  marks: Rect[];
  picking: Picking;
  places: PagePlace[];
  area: Rect | null;
  corner: Point | null;
  onElement: (selector: string) => void;
  onArea: (area: Rect) => void;
  onCorner: (corner: Point) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [from, setFrom] = useState<Point | null>(null);
  // A mark lower on a long page is brought into view.
  const first = marks[0];
  useEffect(() => { if (first) box.current?.querySelector("[data-mark]")?.scrollIntoView({ block: "nearest" }); }, [first]);
  const at = (e: PointerEvent): Point => {
    const r = box.current!.getBoundingClientRect();
    const within = (n: number) => Math.max(0, Math.min(1, n));
    return { x: within((e.clientX - r.left) / r.width), y: within((e.clientY - r.top) / r.height) };
  };
  const up = (e: PointerEvent) => {
    if (!from) return;
    const to = at(e);
    setFrom(null);
    // A drag gives both corners. A short press gives one, and the next press the other.
    if (Math.hypot(to.x - from.x, to.y - from.y) > NEAR) onArea(areaOf(from, to, p.shows));
    else if (corner) onArea(areaOf(corner, to, p.shows));
    else onCorner(to);
  };
  const pointer = picking === "area" ? { onPointerDown: (e: PointerEvent) => setFrom(at(e)), onPointerUp: up } : {};
  const tall = p.shows.height > p.shows.width * 1.3;
  const mark = "pointer-events-none absolute rounded-sm outline-3 outline-solid outline-destructive";
  return (
    <div className={"grid place-items-center rounded-md border bg-muted p-2.5"}>
      <div ref={box} {...pointer} className={cn("relative w-full overflow-hidden", tall && "max-w-72", picking === "area" && "cursor-crosshair touch-none select-none")} style={{ aspectRatio: `${p.shows.width} / ${p.shows.height}`, maxWidth: tall ? undefined : `min(100%, ${Math.max(60, Math.round(p.shows.width))}px)` }}>
        <AuthImg src={src} alt={alt} draggable={false} className="size-full border bg-card" />
        {marks.filter((m) => isOn(m, p.shows)).map((m, i) => <i key={i} aria-hidden data-mark className={mark} style={boxOf(m, p.shows)} />)}
        {picking === "element" && places.filter((e) => isOn(e, p.shows)).map((e) => (
          <Button key={e.selector} type="button" variant="ghost" title={e.name} aria-label={`${e.name || e.selector}, ${kindWord(e.kind)}`} className="absolute rounded-sm p-0 outline-2 outline-dashed outline-primary hover:bg-primary/20 focus-visible:bg-primary/20 focus-visible:outline-solid" style={boxOf(e, p.shows)} onClick={() => onElement(e.selector)} />
        ))}
        {area && <i aria-hidden className={mark} style={boxOf(area, p.shows)} />}
        {corner && !area && <i aria-hidden className="pointer-events-none absolute size-2.5 -translate-1/2 rounded-full bg-destructive" style={{ left: share(corner.x), top: share(corner.y) }} />}
      </div>
    </div>
  );
}
