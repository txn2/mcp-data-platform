import { useState } from "react";
import { Waypoints } from "lucide-react";

import type { Hop } from "@/api/portal/catalog";
import type { CatalogTable } from "@/api/portal/hooks/catalogTables";
import { Button } from "@/components/ui/button";
import { graphPath } from "../graph/address";
import { lastName, placeOf } from "../parts/catalogPlaces";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Lines, RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";

const FIRST = 5;
const STEP = 20;

/** Each table once, at its nearest, though more than one way may lead to it. */
function nearest(hops: Hop[], end: "source" | "target"): [string, number][] {
  const seen = new Map<string, number>();
  for (const hop of hops) seen.set(hop[end], Math.min(seen.get(hop[end]) ?? hop.depth, hop.depth));
  return [...seen].sort((a, b) => a[1] - b[1]);
}

const where = (reference: string) => {
  const { connection, path } = placeOf(reference);
  return `${path} on ${connection}`;
};

function Side({ title, none, tables, onNavigate }: { title: string; none: string; tables: [string, number][]; onNavigate: Navigate }) {
  const [limit, setLimit] = useState(FIRST);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-1">
      <h3 className="font-medium">{title} {tables.length > 0 && <span className="font-normal text-muted-foreground">{tables.length}</span>}</h3>
      {tables.length === 0 && <p className="text-muted-foreground">{none}</p>}
      <Lines label={title}>
        {tables.slice(0, limit).map(([reference, steps]) => (
          <li key={reference} className="flex flex-wrap items-center gap-x-2" title={where(reference)}>
            <RefLink reference={reference} name={lastName(reference)} kind="table" onNavigate={onNavigate} />
            <span className="text-xs text-muted-foreground">{steps === 1 ? "directly" : `${steps} steps away`}</span>
          </li>
        ))}
      </Lines>
      {tables.length > limit && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setLimit(limit + STEP)}>Show {Math.min(STEP, tables.length - limit)} more of {tables.length}</Button>}
    </div>
  );
}

/** Where the rows come from, and what is made from them. */
export function ConnectedCard({ table, onNavigate }: { table: CatalogTable; onNavigate: Navigate }) {
  const from = nearest(table.upstream ?? [], "source");
  const to = nearest(table.downstream ?? [], "target");
  const none = from.length + to.length === 0;
  return (
    <Part title={<span className="flex flex-wrap items-center justify-between gap-2">Sources and dependent tables{!none && <Button type="button" variant="link" className="px-0" onClick={() => onNavigate(graphPath(table.reference))}><Waypoints aria-hidden />See it drawn</Button>}</span>}>
      {none
        ? <p className="text-muted-foreground">No source or dependent tables found yet. They are detected from queries that create one table from another.</p>
        : (
          <div className="grid gap-x-6 gap-y-3 md:grid-cols-2">
            <Side title="It comes from" none="Nothing is known about where it comes from." tables={from} onNavigate={onNavigate} />
            <Side title="It is used by" none="No items you can open use this." tables={to} onNavigate={onNavigate} />
          </div>
        )}
    </Part>
  );
}
