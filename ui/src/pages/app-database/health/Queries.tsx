import { useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";

import type { Health, Query } from "@/api/appdb/health";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { CodeBlock } from "@/components/ui/code";
import { formatShare } from "@/lib/chart";
import { plural, sayCount, sayDate, sayDuration } from "@/lib/values";

type Sort = "total" | "one" | "calls";

const FEW = 6;
const SORTS: { value: Sort; label: string; of: (q: Query) => number }[] = [
  { value: "total", label: "Total time", of: (q) => q.total_ms },
  { value: "one", label: "Average time", of: (q) => q.mean_ms },
  { value: "calls", label: "Calls", of: (q) => q.calls },
];

const flat = (query: string) => query.replace(/\s+/g, " ").trim();

function QueryRow({ query: q, whole }: { query: Query; whole: number }) {
  const [open, setOpen] = useState(false);
  const Arrow = open ? ChevronDown : ChevronRight;
  return (
    <li className="border-b last:border-b-0">
      <Button variant="ghost" wrap aria-expanded={open} onClick={() => setOpen(!open)} className="h-auto min-h-11 w-full items-start justify-start gap-2 px-1 py-2 text-left font-normal">
        <Arrow aria-hidden className="mt-0.5 size-4 shrink-0" />
        <span className="grid min-w-0 flex-1 gap-1 md:grid-cols-[minmax(0,1fr)_6rem_6rem_7rem] md:gap-3">
          <span className="line-clamp-2 min-w-0 font-mono text-code wrap-anywhere">{flat(q.query)}</span>
          <span className="flex flex-wrap gap-x-3 text-muted-foreground md:contents">
            <span className="md:text-right"><span className="tabular-nums">{sayCount(q.calls)}</span> <span className="md:sr-only">{q.calls === 1 ? "call" : "calls"}</span></span>
            <span className="md:text-right"><span className="tabular-nums">{sayDuration(q.mean_ms)}</span> <span className="md:sr-only">on average</span></span>
            <span className="md:text-right"><span className="tabular-nums">{formatShare(q.total_ms, whole)}</span> <span className="md:sr-only">of total time</span></span>
          </span>
        </span>
      </Button>
      {open && (
        <div className="grid gap-2 pb-3 pl-7">
          <CodeBlock title="Full query" text={q.query} language="SQL" />
          <p className="text-muted-foreground">Total: {sayDuration(q.total_ms)}. Slowest call: {sayDuration(q.max_ms)}. {plural(Math.round(q.rows / Math.max(1, q.calls)), "row")} per call on average.</p>
        </div>
      )}
    </li>
  );
}

function None({ installed }: { installed: boolean }) {
  if (installed) return <p>No queries yet.</p>;
  return <p>Query statistics are not available. They require the extension pg_stat_statements and a restart of the database. Contact the administrator of the database.</p>;
}

/** Since when they are counted, and which are not here. */
function Counted({ since, hidden, some }: { since?: string; hidden: number; some: boolean }) {
  return (
    <div className="grid gap-1 text-xs text-muted-foreground">
      {some && <p>{since && `Counted since ${sayDate(new Date(since))}. `}The 20 queries with the highest total time are listed. Queries of the portal itself are not included.</p>}
      {hidden > 0 && <p>{plural(hidden, "query of another role is", "queries of other roles are")} not shown, because the portal has no permission to read {hidden === 1 ? "it" : "them"}.</p>}
    </div>
  );
}

function List({ queries }: { queries: Query[] }) {
  const [all, setAll] = useState(false);
  const whole = queries.reduce((sum, q) => sum + q.total_ms, 0);
  return (
    <>
      <div aria-hidden className="hidden grid-cols-[minmax(0,1fr)_6rem_6rem_7rem] gap-3 border-b pr-1 pb-1.5 pl-7 text-xs text-muted-foreground md:grid">
        <span>Query</span><span className="text-right">Calls</span><span className="text-right">Average time</span><span className="text-right">Share of total time</span>
      </div>
      <ul aria-label="Queries">{(all ? queries : queries.slice(0, FEW)).map((q) => <QueryRow key={q.query_id} query={q} whole={whole} />)}</ul>
      {queries.length > FEW && <Button variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${queries.length}`}</Button>}
    </>
  );
}

/** The queries that take the most time, the applications' own. */
export function QueriesCard({ statements: { installed, since, top, hidden_other_roles: hidden } }: Pick<Health, "statements">) {
  const [sort, setSort] = useState<Sort>("total");
  const { of } = SORTS.find((s) => s.value === sort)!;
  const queries = [...(top ?? [])].sort((a, b) => of(b) - of(a));
  const some = queries.length > 0;
  return (
    <Part
      title="Queries by total time"
      action={queries.length > 1 && <ListField<Sort> label="Sort by" required value={sort} onChange={setSort} options={SORTS} className="flex items-center gap-2 max-md:w-full" />}
    >
      {some ? <List queries={queries} /> : <None installed={installed} />}
      <Counted since={since} hidden={hidden} some={some} />
    </Part>
  );
}
