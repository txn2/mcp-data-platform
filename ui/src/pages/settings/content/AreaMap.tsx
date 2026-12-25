import { useRef, useState, type PointerEvent } from "react";
import { ZoomIn, ZoomOut } from "lucide-react";

import type { MapBounds } from "@/api/admin/hooks/mapRegions";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { closer, drawn, farther, isClosest, SHAPE, WORLD, type Edges, type Point, type View } from "./area";
import { CITIES, LAND } from "./outline";

const NAMES_FROM = 140;

function pointAt(svg: SVGSVGElement, e: PointerEvent): Point {
  const { x, y } = new DOMPoint(e.clientX, e.clientY).matrixTransform(svg.getScreenCTM()!.inverse());
  return { east: x, south: y };
}

const says = (b: MapBounds | null) => (b ? `A map with the area from ${b.min_lon} to ${b.max_lon} degrees east and ${b.min_lat} to ${b.max_lat} degrees north` : "A map of the world");

/** The world with one area on it. With `onDraw`, somebody drags over it to draw another. The four edges below it do the same by keyboard. */
export function AreaMap({ area, onDraw }: { area: MapBounds | null; onDraw?: (edges: Edges) => void }) {
  const svg = useRef<SVGSVGElement>(null);
  const [view, setView] = useState<View>(WORLD);
  const [line, setLine] = useState<{ from: Point; to: Point } | null>(null);
  const { x, y, width } = view;
  const start = (e: PointerEvent<SVGSVGElement>) => {
    if (!onDraw || e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const from = pointAt(e.currentTarget, e);
    setLine({ from, to: from });
  };
  const stop = () => {
    const edges = line && drawn(line.from, line.to, view);
    setLine(null);
    if (edges) onDraw?.(edges);
  };
  return (
    <div className="grid gap-1.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-muted-foreground">{onDraw && `Drag on the map to draw the area.${area ? "" : " Then you can zoom in and draw it more exactly."}`}</span>
        <span className="flex gap-1.5">
          <Button type="button" variant="outline" disabled={isClosest(view)} onClick={() => setView(closer(view, area))}><ZoomIn aria-hidden />Zoom in</Button>
          <Button type="button" variant="outline" disabled={width === WORLD.width} onClick={() => setView(farther(view))}><ZoomOut aria-hidden />Zoom out</Button>
        </span>
      </div>
      <svg
        ref={svg}
        role="img"
        aria-label={says(area)}
        viewBox={`${x} ${y} ${width} ${width * SHAPE}`}
        className={cn("w-full rounded-md border select-none", onDraw && "cursor-crosshair touch-none")}
        onPointerDown={start}
        onPointerMove={(e) => line && setLine({ ...line, to: pointAt(e.currentTarget, e) })}
        onPointerUp={stop}
        onPointerCancel={() => setLine(null)}
      >
        <rect x={-180} y={-90} width={360} height={180} className="fill-primary/10" />
        {LAND.map((points) => <polygon key={points} points={points} className="fill-card stroke-muted-foreground" strokeWidth={width / 700} />)}
        {width < NAMES_FROM && CITIES.map((c) => (
          <g key={c.name} className="fill-muted-foreground">
            <circle cx={c.east} cy={-c.north} r={width / 160} />
            <text x={c.east + width / 90} y={-c.north + width / 110} fontSize={width / 26}>{c.name}</text>
          </g>
        ))}
        <Box line={line} area={area} width={width} />
      </svg>
    </div>
  );
}

/** What is being drawn, or the area as it is. A small one keeps a size that can be seen. */
function Box({ line, area, width }: { line: { from: Point; to: Point } | null; area: MapBounds | null; width: number }) {
  const at = line
    ? { x: Math.min(line.from.east, line.to.east), y: Math.min(line.from.south, line.to.south), width: Math.abs(line.from.east - line.to.east), height: Math.abs(line.from.south - line.to.south) }
    : area && { x: area.min_lon, y: -area.max_lat, width: Math.max(width / 200, area.max_lon - area.min_lon), height: Math.max(width / 200, area.max_lat - area.min_lat) };
  return at && <rect {...at} className="fill-primary/20 stroke-primary" strokeWidth={width / 260} />;
}
