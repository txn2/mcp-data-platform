import { useState } from "react";
import { ArrowDown, ArrowUp } from "lucide-react";

import { useTables, type TableStats } from "@/api/appdb/health";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { formatBytes } from "@/lib/format";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { withCount } from "@/pages/connections/parts";
import { shortName } from "../words";

const FEW = 10;
const MOST = 200;
const SEARCHED = 12;
/** From here on dead rows are drawn as something to look at. */
const MANY_DEAD = 0.2;

type Sort = NonNullable<ListState["sort"]>;
/** The server's name of each column, and the way it is sorted first. */
const COLUMNS: (Sort & { label: string; number?: boolean })[] = [
  { key: "name", label: "Table", dir: "asc" },
  { key: "size", label: "Size", number: true, dir: "desc" },
  { key: "rows", label: "Rows", number: true, dir: "desc" },
  { key: "dead", label: "Dead rows", number: true, dir: "desc" },
  { key: "vacuumed", label: "Cleaned up", dir: "asc" },
  { key: "analyzed", label: "Counted for planning", dir: "asc" },
];

const later = (a?: string, b?: string) => (a && b ? (a > b ? a : b) : (a ?? b));
const cleaned = (t: TableStats) => later(t.last_vacuum, t.last_autovacuum);
const counted = (t: TableStats) => later(t.last_analyze, t.last_autoanalyze);
const nameOf = (t: TableStats) => shortName(`${t.schema}.${t.name}`);

const At = ({ at }: { at?: string }) => (at ? <When at={at} /> : <span className="text-muted-foreground">Never</span>);
const Dead = ({ share }: { share: number }) => <span className={cn("tabular-nums", share >= MANY_DEAD && "font-semibold text-warn")}>{share > 0 && share < 0.005 ? "under 1%" : `${Math.round(share * 100)}%`}</span>;

function PhoneRows({ rows }: { rows: TableStats[] }) {
  return (
    <ul aria-label="Tables">
      {rows.map((t) => (
        <li key={nameOf(t)} className="grid gap-0.5 border-b py-2 last:border-b-0">
          <span className="font-mono text-code font-semibold wrap-anywhere">{nameOf(t)}</span>
          <span>{formatBytes(t.size_bytes)}, {sayCount(t.row_estimate)} {t.row_estimate === 1 ? "row" : "rows"}, <Dead share={t.dead_ratio} /> dead</span>
          <span className="text-xs text-muted-foreground">Cleaned up: <At at={cleaned(t)} />. Counted: <At at={counted(t)} /></span>
        </li>
      ))}
    </ul>
  );
}

function WideRows({ rows, sort, onSort }: { rows: TableStats[]; sort: Sort; onSort: (sort: Sort) => void }) {
  const down = sort.dir === "desc";
  return (
    <Table>
      <TableHeader>
        <TableRow>
          {COLUMNS.map(({ key, label, number, dir }) => (
            <TableHead key={key} aria-sort={sort.key === key ? (down ? "descending" : "ascending") : undefined} className={cn(number && "text-right")}>
              <Button variant="ghost" size="sm" className={cn("px-1.5", number ? "-mr-1.5" : "-ml-1.5")} onClick={() => onSort({ key, dir: sort.key === key ? (down ? "asc" : "desc") : dir })}>
                {label}{sort.key === key && (down ? <ArrowDown aria-hidden /> : <ArrowUp aria-hidden />)}
              </Button>
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((t) => (
          <TableRow key={nameOf(t)}>
            <TableCell className="font-mono text-code wrap-anywhere whitespace-normal">{nameOf(t)}</TableCell>
            <TableCell className="text-right tabular-nums">{formatBytes(t.size_bytes)}</TableCell>
            <TableCell className="text-right tabular-nums">{sayCount(t.row_estimate)}</TableCell>
            <TableCell className="text-right"><Dead share={t.dead_ratio} /></TableCell>
            <TableCell><At at={cleaned(t)} /></TableCell>
            <TableCell><At at={counted(t)} /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

interface Look {
  state: ListState;
  set: (change: Partial<ListState>) => void;
  phone: boolean;
}

/** Search when there are many, and the order where there are no headings to press. */
function Tools({ state, set, phone, count }: Look & { count: number }) {
  if (count <= SEARCHED && !phone) return null;
  return (
    <div className="flex flex-wrap items-end gap-2">
      {count > SEARCHED && <SearchInput value={state.q} onChange={(e) => set({ q: e.target.value })} placeholder="Search tables" aria-label="Search tables" />}
      {phone && <ListField label="Sort by" required value={state.sort?.key ?? null} onChange={(key) => set({ sort: COLUMNS.find((c) => c.key === key) })} options={COLUMNS.map((c) => ({ value: c.key, label: c.label }))} />}
    </div>
  );
}

function Rows({ rows, state, set, phone }: Look & { rows: TableStats[] }) {
  if (rows.length === 0) return <p>No table matches. <Button variant="link" size="text" onClick={() => set({ q: "" })}>Clear the search</Button></p>;
  if (phone) return <PhoneRows rows={rows} />;
  return <WideRows rows={rows} sort={state.sort ?? COLUMNS[1]!} onSort={({ key, dir }) => set({ sort: { key, dir } })} />;
}

/** Every table of the database, with what it takes and when it was cleaned up. */
export function TablesCard({ name }: { name: string }) {
  const [state, setState] = useState<ListState>({ ...EMPTY_LIST, sort: { key: "size", dir: "desc" } });
  const [all, setAll] = useState(false);
  const list = useTables(name, state, all ? MOST : FEW);
  const look: Look = { state, phone: useIsMobile(), set: (change) => setState((s) => ({ ...s, ...change })) };
  const { rows, total, load, all: count = 0 } = list;
  if (load === "loading") return <Part title="Tables"><Loading /></Part>;
  if (load === "failed") return <Part title="Tables"><NotLoaded small what="The tables" onRetry={list.onAgain} /></Part>;
  if (count === 0) return <Part title="Tables"><p>There are no tables yet. They are made by migrations.</p></Part>;
  const every = total > MOST ? `Show the first ${MOST}` : `Show all ${sayCount(total)}`;
  return (
    <Part title={withCount("Tables", count)}>
      <Tools {...look} count={count} />
      <Rows {...look} rows={rows} />
      {total > FEW && <Button variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setAll(!all)}>{all ? "Show fewer" : every}</Button>}
      <p className="text-xs text-muted-foreground">Dead rows were changed or deleted and still take room. The database cleans them up by itself. Counted for planning is when it last looked at what the table holds, to find the fastest way for a query.</p>
    </Part>
  );
}
