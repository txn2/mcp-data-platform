import type { CSSProperties } from "react";
import { FolderKanban, Search, SquareCheck } from "lucide-react";

import { useWorkSummary, type WorkSummary, type WorkSummaryRow, type WorkTally } from "@/api/portal/hooks/work";
import { Person } from "@/components/patterns/Person";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { openHere } from "@/components/ui/list-name";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { useDebounced } from "@/lib/useDebounced";
import { inBase } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { askSummary, behind, cleared, isChosen, type Counted } from "./address";
import { NOBODY } from "./groups";
import { InWords, Period, Tools } from "./Tools";
import type { PartProps } from "./WorkItems";

/** The numbers of a row after its open work, each with how it stands out. */
const NUMBERS: { id: Exclude<Counted, "open">; label: string; look?: string }[] = [
  { id: "backlog", label: "Backlog" },
  { id: "todo", label: "To Do" },
  { id: "blocked", label: "Blocked", look: "font-semibold text-warn" },
  { id: "late", label: "Overdue", look: "font-semibold text-destructive" },
  { id: "closed", label: "Closed" },
];

/** What open work is made of, as its bar draws it. */
const PARTS = [
  { id: "backlog", label: "Backlog", fill: "bg-muted-foreground/60" },
  { id: "todo", label: "To Do", fill: "bg-primary" },
  { id: "blocked", label: "Blocked", fill: "bg-warn" },
] as const;

const BYS = [{ value: "person", label: "By person" }, { value: "project", label: "By project" }] as const;
const LINE = "grid items-center gap-x-3 border-t px-3.5 max-md:grid-cols-5 max-md:gap-x-1 max-md:py-2 md:grid-cols-[minmax(9rem,1fr)_4rem_repeat(5,minmax(4rem,0.5fr))] @min-[960px]:md:grid-cols-[minmax(11rem,1.3fr)_minmax(8rem,1.6fr)_repeat(5,minmax(4.5rem,0.55fr))]";
const NUMBER = "inline-flex min-h-7.5 min-w-9 items-center justify-end rounded-sm px-2 tabular-nums outline-none hover:bg-selected hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring md:-mr-2 max-md:-ml-2 max-md:min-h-11 max-md:min-w-11 max-md:justify-start";

/** Who has what, or how much each project has. A number leads to the items it counts. */
export function Summary({ look, onLook, onNavigate }: PartProps) {
  const { by } = look;
  const typed = useDebounced(look.list.q, 250);
  const read = useWorkSummary(by, askSummary({ ...look, list: { ...look.list, q: typed } }));
  const { data } = read;
  return (
    <>
      <Tools look={look} onLook={onLook} />
      <div className="flex flex-wrap items-center gap-x-3.5 gap-y-2 text-muted-foreground">
        <SegmentedControl label="Count by" value={by} options={[...BYS]} onChange={(next) => onLook({ by: next })} className="max-md:w-full" />
        <InWords look={look} />
        <Period look={look} onLook={onLook} />
        {isChosen(look) && <Button type="button" variant="link" size="text" onClick={() => onLook(cleared(look))}>Clear filters</Button>}
      </div>
      {!data && !read.isError && <Card className="px-4 py-1"><Loading label="Counting work items" onRestart={() => void read.refetch()} /></Card>}
      {!data && read.isError && <Card className="px-5 py-0"><NotLoaded what="Work items" onRetry={() => void read.refetch()} /></Card>}
      {data && (data.rows.length > 0 ? <Table data={data} look={look} onNavigate={onNavigate} /> : <None look={look} onLook={onLook} />)}
    </>
  );
}

function None({ look, onLook }: Pick<PartProps, "look" | "onLook">) {
  return (
    <Card className="px-5 py-0">
      {isChosen(look)
        ? <Say icon={Search} title="No work items match" actions={<Button type="button" onClick={() => onLook(cleared(look))}>Clear filters</Button>}>Change or clear the filters to see more.</Say>
        : <Say icon={SquareCheck} title="No work items yet">Work items of every project you can open are counted here.</Say>}
    </Card>
  );
}

function Table({ data, look, onNavigate }: { data: WorkSummary } & Pick<PartProps, "look" | "onNavigate">) {
  const most = Math.max(1, ...data.rows.map((r) => r.open));
  const heads = [data.by === "person" ? "Person" : "Project", "Open", ...NUMBERS.map((n) => n.label)];
  const deep = depths(data.rows);
  const line = { look: { ...look, by: data.by }, onNavigate };
  return (
    <div className="@container grid grid-cols-[minmax(0,1fr)] gap-2">
      <Card className="gap-0 overflow-clip py-0">
        <div role="table" aria-label={`Work items by ${data.by}`}>
          <div role="row" className={cn(LINE, "min-h-9 border-t-0 text-xs text-muted-foreground max-md:sr-only")}>
            {heads.map((h, i) => <span key={h} role="columnheader" className={cn(i > 1 && "text-right", i === 1 && "@max-[960px]:text-right")}>{h}</span>)}
          </div>
          {data.rows.map((r) => <Line key={r.key} {...line} rowKey={r.key} name={nameOf(data.by, r)} tally={r} most={most} depth={deep.get(r.key)}>{data.by === "person" ? <Who row={r} /> : <><FolderKanban aria-hidden className="size-4 shrink-0 text-muted-foreground" />{r.name}</>}</Line>)}
          <Line {...line} name="All" tally={data.total}>All</Line>
        </div>
      </Card>
      <p className="flex flex-wrap gap-x-3.5 gap-y-1 px-0.5 text-xs text-muted-foreground">
        {PARTS.map((p) => <span key={p.id} className="flex items-center gap-1.5 @max-[960px]:hidden"><i aria-hidden className={cn("size-2.5 rounded-xs", p.fill)} />{p.label}</span>)}
        <span>Overdue items are also counted under their status.</span>
      </p>
    </div>
  );
}

const nameOf = (by: WorkSummary["by"], r: WorkSummaryRow) => (by === "person" && r.key === "" ? NOBODY : r.name || r.key);

const Who = ({ row }: { row: WorkSummaryRow }) => (row.key ? <Person email={row.key} name={row.name || undefined} /> : <span className="text-muted-foreground">{NOBODY}</span>);

/** How far below another project of the summary each one is. The server lists a project after the one it is in. */
function depths(rows: WorkSummaryRow[]): Map<string, number> {
  const out = new Map<string, number>();
  for (const r of rows) out.set(r.key, r.parent !== undefined && out.has(r.parent) ? out.get(r.parent)! + 1 : 0);
  return out;
}

interface LineProps extends Pick<PartProps, "look" | "onNavigate"> {
  /** Left out for all of them together. */
  rowKey?: string;
  /** What the numbers are of, read out with each. */
  name: string;
  tally: WorkTally;
  /** The most open work a row has, which its bar is measured by. The row of all has no bar. */
  most?: number;
  depth?: number;
  children: React.ReactNode;
}

function Line({ look, onNavigate, rowKey, name, tally, most, depth = 0, children }: LineProps) {
  const whole = rowKey === undefined;
  const link = (counted: Counted) => {
    const to = behind(look, counted, rowKey);
    return { href: inBase(to), onClick: openHere(() => onNavigate(to)) };
  };
  return (
    <div role="row" className={cn(LINE, "min-h-11.5 hover:bg-accent/50", whole && "font-semibold")}>
      <span role="rowheader" className="min-w-0 max-md:col-span-full" style={depth ? { paddingLeft: `${depth * 1.25}rem` } : undefined}>
        <a {...link("open")} className="flex min-h-9 w-fit max-w-full max-md:min-h-11 max-md:min-w-11 items-center gap-2 rounded-sm font-medium wrap-anywhere outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{children}</a>
      </span>
      <span role="cell" className="flex min-w-0 items-center gap-2 max-md:hidden @max-[960px]:justify-end">
        {most !== undefined && tally.open > 0 && <OpenBar tally={tally} most={most} />}
        <Number n={tally.open} label="open" name={name} {...link("open")} />
      </span>
      {NUMBERS.map(({ id, label, look: color }) => (
        <span key={id} role="cell" className="min-w-0 md:text-right">
          <span aria-hidden className="block text-xs font-normal text-muted-foreground md:hidden">{label}</span>
          <Number n={tally[id]} label={label} name={name} className={tally[id] > 0 ? color : undefined} {...link(id)} />
        </span>
      ))}
    </div>
  );
}

function OpenBar({ tally, most }: { tally: WorkTally; most: number }) {
  return (
    <span aria-hidden className="flex h-2.5 min-w-1 gap-px overflow-hidden rounded-xs @max-[960px]:hidden" style={{ width: `${(tally.open / most) * 80}%` } as CSSProperties}>
      {PARTS.filter((p) => tally[p.id] > 0).map((p) => <i key={p.id} className={p.fill} style={{ flex: tally[p.id] }} />)}
    </span>
  );
}

function Number({ n, label, name, className, ...link }: { n: number; label: string; name: string; className?: string } & React.ComponentProps<"a">) {
  return <a {...link} aria-label={`${sayCount(n)} ${label}, ${name}`} className={cn(NUMBER, n === 0 && "text-muted-foreground", className)}>{sayCount(n)}</a>;
}
