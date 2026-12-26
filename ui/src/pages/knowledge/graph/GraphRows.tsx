import { useState, type ReactNode } from "react";
import { X } from "lucide-react";

import { Button } from "@/components/ui/button";
import { plural, sayNumber } from "@/lib/values";
import { wordsOf } from "./kinds";
import { Mark } from "./Mark";
import type { Topic } from "./network";
import type { Graph } from "./useGraph";

// The parts that the panels beside the drawing are made of.

const ROW = "-mx-2 h-auto min-h-control w-[calc(100%+1rem)] justify-start gap-2 px-2 py-1 text-left font-normal whitespace-normal md:min-h-8";
const END = "shrink-0 text-xs text-muted-foreground";

export function Head({ title, onClose }: { title: string; onClose?: () => void }) {
  return (
    <div className="flex items-start gap-2">
      <h2 className="min-w-0 flex-1 text-base font-semibold wrap-anywhere">{title}</h2>
      {onClose && <Button type="button" variant="outline" size="icon" aria-label="Close" onClick={onClose}><X aria-hidden /></Button>}
    </div>
  );
}

export function Part({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
  return (
    <section aria-label={title} className="mt-4">
      <h3 className="mb-0.5 font-semibold">{title}{count !== undefined && <span className="ml-1 font-normal text-muted-foreground">{sayNumber(count)}</span>}</h3>
      {children}
    </section>
  );
}

export function ItemRow({ graph: { net, act }, item, end }: { graph: Graph; item: number; end?: string }) {
  const { kind, name, state } = net.items[item]!;
  return (
    <Button type="button" variant="ghost" className={ROW} onClick={() => act.pick(item)}>
      <Mark kind={kind} />
      <span className="line-clamp-2 min-w-0 flex-1 wrap-anywhere" title={name}>{name}</span>
      <span className={END}>{end ?? (state === "deleted" ? "Deleted" : wordsOf(kind).one)}</span>
    </Button>
  );
}

const FIRST = 8;

/** The first of them, and the rest when asked for. */
export function ItemRows({ graph, items, first = FIRST, end }: { graph: Graph; items: number[]; first?: number; end?: (item: number) => string }) {
  const [all, setAll] = useState(false);
  const shown = all ? items : items.slice(0, first);
  return (
    <>
      <ul>{shown.map((i) => <li key={i}><ItemRow graph={graph} item={i} end={end?.(i)} /></li>)}</ul>
      {items.length > shown.length && <Button type="button" variant="link" className="px-0 no-underline hover:underline" onClick={() => setAll(true)}>Show {sayNumber(items.length - shown.length)} more</Button>}
    </>
  );
}

export const sayLinks = ({ net }: Graph) => (item: number) => plural(net.items[item]!.links, "link");

/** A topic, with a thin line that is as long as it is large beside the others. */
export function TopicRow({ graph, topic: { id, name }, end, part }: { graph: Graph; topic: Topic; end: string; part: number }) {
  return (
    <Button type="button" variant="ghost" className={ROW} onClick={() => graph.act.pickTopic(id)}>
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="line-clamp-2 wrap-anywhere" title={name}>{name}</span>
        <span aria-hidden className="h-0.5 bg-input opacity-70" style={{ width: `${Math.max(1, Math.round(part * 100))}%` }} />
      </span>
      <span className={END}>{end}</span>
    </Button>
  );
}
