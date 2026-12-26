import { useEffect, useId, useMemo, useRef } from "react";

import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { cn } from "@/lib/utils";
import type { AppFlow, Item } from "./items";
import { HEIGHT, layOut, NARROW, pathOf, TIGHT, type Placed } from "./layOut";

interface Props {
  flow: AppFlow;
  /** The width there is for it, without the panel. */
  room: number;
  label: string;
  selected?: string;
  onSelect: (id: string | undefined) => void;
}

/** The selected item and what it is linked to. */
function nearTo({ wires }: AppFlow, id: string | undefined): Set<string> | undefined {
  if (!id) return undefined;
  return new Set([id, ...wires.flatMap((w) => (w.from === id ? [w.to] : w.to === id ? [w.from] : []))]);
}

const Mark = ({ children }: { children: string }) => <span className="shrink-0 rounded-xs border border-input px-1.25 text-soft-foreground">{children}</span>;

/** The small line under the name. In a narrow box only what is wrong or written fits. */
function Under({ item: { under, writes, problem, mark }, narrow }: { item: Item; narrow: boolean }) {
  const text = problem?.word ?? writes ?? (narrow ? undefined : under);
  return (
    <span className={cn("flex items-center gap-1.5 text-xs empty:hidden", problem ? "text-destructive" : "text-muted-foreground")}>
      {mark && <Mark>{mark}</Mark>}
      {text && <span className="min-w-0 truncate">{text}</span>}
    </span>
  );
}

interface BoxProps {
  item: Item;
  placed: Placed;
  on: boolean;
  dim: boolean;
  onSelect: Props["onSelect"];
}

function Box({ item, placed, on, dim, onSelect }: BoxProps) {
  const { id, icon: Icon, name, problem, mark } = item;
  const { x, y } = placed.at.get(id)!;
  const own = item.kind === "script";
  return (
    <Button
      type="button"
      variant="outline"
      id={`item-${id}`}
      aria-pressed={on}
      title={name}
      onClick={() => onSelect(on ? undefined : id)}
      style={{ left: x, top: y, width: placed.item, height: HEIGHT }}
      className={cn(
        "absolute justify-start gap-2 px-2.5 text-left font-normal whitespace-normal",
        placed.item < TIGHT && "gap-1.5 px-1.5", !own && "border-border", problem && "border-destructive", on && "border-primary ring-1 ring-primary", dim && "opacity-40", mark === "Removed" && "border-dashed",
      )}
    >
      <Icon aria-hidden className={cn("size-4 shrink-0", own ? "text-link" : "text-muted-foreground")} />
      <span className="min-w-0 flex-1">
        <span className="line-clamp-2 leading-tight font-medium wrap-anywhere">{name}</span>
        <Under item={item} narrow={placed.item < NARROW} />
      </span>
    </Button>
  );
}

function Wires({ flow: { wires }, placed, selected }: { flow: AppFlow; placed: Placed; selected?: string }) {
  const tip = useId();
  return (
    <svg aria-hidden width={placed.width} height={placed.height} className="pointer-events-none absolute inset-0 overflow-visible">
      <defs>
        {(["auto", "auto-start-reverse"] as const).map((orient) => (
          <marker key={orient} id={`${tip}${orient}`} viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient={orient}><path d="M1 1L7 4L1 7" fill="none" stroke="context-stroke" /></marker>
        ))}
      </defs>
      {wires.map((w) => {
        const on = selected !== undefined && (w.from === selected || w.to === selected);
        return (
          <path
            key={`${w.from}-${w.to}`}
            d={pathOf(w, placed)}
            fill="none"
            strokeDasharray={w.removed ? "4 4" : undefined}
            markerEnd={`url(#${tip}auto)`}
            markerStart={w.both ? `url(#${tip}auto-start-reverse)` : undefined}
            className={cn(on ? "stroke-primary stroke-[1.8]" : "stroke-input", selected && !on && "opacity-20")}
          />
        );
      })}
    </svg>
  );
}

/** The items from left to right, the way the data goes. Selecting one brings its connections forward. */
export function Drawing({ flow, room, label, selected, onSelect }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const placed = useMemo(() => layOut(flow, room), [flow, room]);
  const near = useMemo(() => nearTo(flow, selected), [flow, selected]);
  useEffect(() => {
    // Selected from a notice or in the panel, it can be out of view.
    if (selected) document.getElementById(`item-${selected}`)?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [selected]);
  return (
    <div ref={box} role="group" aria-label={label} tabIndex={-1} className="overflow-x-auto p-1">
      <div className="relative mx-auto" style={{ width: placed.width, height: placed.height }}>
        <Wires flow={flow} placed={placed} selected={selected} />
        {flow.items.map((i) => <Box key={i.id} item={i} placed={placed} on={i.id === selected} dim={near !== undefined && !near.has(i.id)} onSelect={onSelect} />)}
      </div>
    </div>
  );
}

const SHAPE = [2, 4, 2, 3];

/** The shape of the drawing, and on a phone of the list, while the parts are read. */
export const FlowShape = () => (
  <div className="flex items-center justify-center gap-16 p-1 max-lg:gap-10 max-md:block">
    {SHAPE.map((rows, i) => (
      <div key={i} className="grid min-w-0 max-w-52 flex-1 gap-2.5 max-md:mb-2.5 max-md:max-w-none">
        {Array.from({ length: rows }, (_, k) => <div key={k} className="flex items-center gap-2 rounded-md border bg-card px-2.5" style={{ height: HEIGHT }}><Skeleton className="size-4 shrink-0" /><Skeleton className="h-3 w-3/5" /></div>)}
      </div>
    ))}
  </div>
);
