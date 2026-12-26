import { useState } from "react";

import { SortableHead } from "@/components/patterns/SortableHead";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHeader, TableRow } from "@/components/ui/table";
import { compareNames } from "@/lib/sortByName";
import { sayNumber } from "@/lib/values";
import { kindOrder, wordsOf } from "./kinds";
import type { Graph } from "./useGraph";

type Column = "name" | "type" | "topic" | "links";

const PAGE = 100;

/** The items as rows, in the order of a column. Those that are the same in it keep the order by links. */
function rowsOf({ net, topics, layout, view: { off } }: Graph, by: Column, down: boolean): number[] {
  const { items } = net;
  const topic = (i: number) => topics[layout.of[i]!]?.id ?? topics.length;
  const order: Record<Column, (a: number, b: number) => number> = {
    name: (a, b) => compareNames(items[a]!.name, items[b]!.name),
    type: (a, b) => kindOrder(items[a]!.kind) - kindOrder(items[b]!.kind),
    topic: (a, b) => topic(a) - topic(b),
    links: (a, b) => items[a]!.links - items[b]!.links,
  };
  const shown = net.byLinks.filter((i) => !off.includes(items[i]!.kind));
  return shown.sort((a, b) => (down ? -1 : 1) * order[by](a, b));
}

/** The same items as text: for a screen reader, a phone, and to put in order. */
export function GraphTable({ graph }: { graph: Graph }) {
  const { net, topics, layout, item, act } = graph;
  const [{ by, down }, setOrder] = useState<{ by: Column; down: boolean }>({ by: "links", down: true });
  const [most, setMost] = useState(PAGE);
  const rows = rowsOf(graph, by, down);
  const head = { sortBy: by, sortDir: down ? "desc" as const : "asc" as const, onSort: (next: Column) => setOrder({ by: next, down: next === by ? !down : next === "links" }) };
  const left = rows.length - most;
  return (
    <div className="absolute inset-0 overflow-auto px-3 pb-4 sm:px-6">
      <Table scrolls={false} aria-label="Items of the graph">
        <TableHeader><TableRow>
          <SortableHead label="Name" sortKey="name" {...head} />
          <SortableHead label="Type" sortKey="type" {...head} />
          <SortableHead label="Topic" sortKey="topic" {...head} className="max-md:hidden" />
          <SortableHead label="Links" sortKey="links" {...head} className="text-right" />
        </TableRow></TableHeader>
        <TableBody>
          {rows.slice(0, most).map((i) => {
            const { ref, name, kind, state, links } = net.items[i]!;
            return (
              <TableRow key={ref} data-state={i === item ? "selected" : undefined}>
                <TableCell className="whitespace-normal"><Button type="button" variant="link" wrap className="h-auto min-h-control justify-start px-0 py-1 text-left font-normal wrap-anywhere no-underline hover:underline md:min-h-0" aria-pressed={i === item} onClick={() => act.pick(i)}>{name}</Button></TableCell>
                <TableCell>{wordsOf(kind).one}{state === "deleted" && ", deleted"}</TableCell>
                <TableCell className="whitespace-normal max-md:hidden"><span className="line-clamp-2 wrap-anywhere">{topics[layout.of[i]!]?.name ?? "None"}</span></TableCell>
                <TableCell className="text-right tabular-nums">{sayNumber(links)}</TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
      {left > 0 && <Button type="button" variant="outline" className="mt-3" onClick={() => setMost(most + PAGE)}>Show {sayNumber(Math.min(PAGE, left))} more of {sayNumber(left)}</Button>}
    </div>
  );
}
