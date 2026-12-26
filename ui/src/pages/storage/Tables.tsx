import { useState, type Ref } from "react";

import type { StorageReport, StorageTable } from "@/api/admin/types";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";

const FIRST = 8;
const SEARCH_FROM = 12;

const about = (t: StorageTable) => (t.index ? "Index, makes searching the table faster" : [t.holds, plural(t.rows, "row")].filter(Boolean).join(", "));
const fits = (t: StorageTable, words: string) => `${t.name} ${t.holds}`.toLowerCase().includes(words);

/** The tables of the database, the largest first. */
export function Tables({ database: { tables }, ref }: { database: StorageReport["database"]; ref: Ref<HTMLDivElement> }) {
  const [typed, setTyped] = useState("");
  const [all, setAll] = useState(false);
  const words = typed.trim().toLowerCase();
  const found = words ? tables.filter((t) => fits(t, words)) : tables;
  const largest = tables[0]?.bytes || 1;
  return (
    <div ref={ref} tabIndex={-1} aria-label="What takes the room in the database" role="region" className="rounded-xl outline-none">
      <SectionCard title="What takes the room in the database">
        <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2">
          {tables.length > SEARCH_FROM && <SearchInput className="w-full sm:max-w-80" type="search" aria-label="Search tables" placeholder="Search tables" value={typed} onChange={(e) => setTyped(e.target.value)} />}
          {found.length === 0 && <p className="text-muted-foreground">{words ? "No table matches." : "No table has anything in it yet."}</p>}
          <ul className="w-full empty:hidden">
            {(all ? found : found.slice(0, FIRST)).map((t) => (
              <li key={t.name} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-5 gap-y-1 border-b py-2 last:border-b-0 md:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_5rem]">
                <span className="grid wrap-anywhere"><code className="font-mono text-code">{t.name}</code><span className="text-muted-foreground">{about(t)}</span></span>
                <span aria-hidden className="h-2 overflow-hidden rounded-sm max-md:order-3 max-md:col-span-2"><i className="block h-full bg-chart-1" style={{ width: `${Math.max(1, (t.bytes / largest) * 100)}%` }} /></span>
                <span className="text-right tabular-nums">{formatBytes(t.bytes)}</span>
              </li>
            ))}
          </ul>
          {found.length > FIRST && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(found.length)}`}</Button>}
        </div>
      </SectionCard>
    </div>
  );
}
