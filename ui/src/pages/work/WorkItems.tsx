import { useMemo, useRef, useState } from "react";
import { Search, SquareCheck, TriangleAlert } from "lucide-react";

import { useAllWork, type WorkItem } from "@/api/portal/hooks/work";
import { Pager } from "@/components/patterns/Pager";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { EMPTY_LIST, pick, pickPage } from "@/lib/list";
import { plural, sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import type { Navigate } from "../projects/words";
import { useDesk } from "../projects/work/useDesk";
import { useMe } from "../projects/work/usePeople";
import { askOf, cleared, isChosen, statesOf, type WorkLook } from "./address";
import { Bulk } from "./Bulk";
import { columnsOf } from "./columns";
import type { Facets } from "./filters";
import { groupItems, titleOf } from "./groups";
import { gridOf, Headings, ItemRow } from "./ItemRow";
import { InWords, Period, Tools } from "./Tools";

const PAGE = 100;
/** The most projects the server counts for a filter: with so many, how many there are is not known. */
const COUNTED = 200;

export interface PartProps {
  look: WorkLook;
  /** The address, for a part that reads its own choices from it. */
  location: string;
  onLook: (next: Partial<WorkLook>) => void;
  onNavigate: Navigate;
}

const NOTHING = {
  "my-work": ["No work items assigned to you", "Work items assigned to you in any project appear here."],
  "all-work": ["No work items yet", "Work items of every project you can open appear here."],
} as const;

/** The items that are chosen, as they were last read. They are given up when the list is narrowed in another way. */
function useChosen(look: WorkLook, rows: WorkItem[]) {
  const about = JSON.stringify([look.part, look.list.q, look.list.filters]);
  const [kept, setKept] = useState<{ about: string; items: WorkItem[] }>({ about, items: [] });
  const last = useRef<string>(undefined);
  const items = useMemo(() => (kept.about === about ? kept.items.map((x) => rows.find((r) => r.id === x.id) ?? x) : []), [kept, about, rows]);
  const ids = useMemo(() => new Set(items.map((x) => x.id)), [items]);
  const set = (next: ReadonlySet<string>) => {
    const known = new Map([...items, ...rows].map((x) => [x.id, x]));
    setKept({ about, items: [...next].flatMap((id) => known.get(id) ?? []) });
  };
  return { items, ids, set, last };
}

/** My work and All work: the items of every project the reader opens (#3709). */
export function WorkItems({ look, onLook, onNavigate }: PartProps) {
  const { state, own } = askOf(look);
  const read = useAllWork(state, { own, perPage: PAGE });
  const facets = read.query.data?.filters;
  const known = read.query.data?.projects ?? {};
  const phone = useIsMobile();
  const mayWrite = (x: WorkItem) => !x.archived_at && (known[x.project]?.can_write ?? false);
  const desk = useDesk({ mayWrite, mayArchive: (x) => !x.archived_at && (known[x.project]?.can_archive ?? false) });
  const chosen = useChosen(look, read.rows);
  const free = read.rows.filter(mayWrite).map((x) => x.id);

  if (read.load && read.load !== "searching") return <><Tools look={look} onLook={onLook} /><NotYet load={read.load} onAgain={read.onAgain} onClear={() => onLook({ ...cleared(look), list: EMPTY_LIST })} /></>;
  const tools = <Tools look={look} facets={facets} total={read.total} onLook={onLook} />;
  const line = <Line look={look} total={read.total} facets={facets} onLook={onLook} />;
  if (read.rows.length === 0) return <Empty look={look} done={countIn(facets, "state", "closed") > 0} tools={tools} line={line} onLook={onLook} onNavigate={onNavigate} />;
  return (
    <>
      {tools}
      {line}
      <Groups
        look={look} read={read} phone={phone} desk={desk} mayWrite={mayWrite} isShelved={(x) => known[x.project]?.status === "archived"} free={free} chosen={chosen} onLook={onLook} onNavigate={onNavigate}
      />
      {read.total > PAGE && <Pager page={look.list.page} perPage={PAGE} total={read.total} failed={read.pageFailed} onPage={(page) => onLook({ list: { ...look.list, page } })} />}
      <Bulk items={chosen.items} onChosen={(items) => chosen.set(new Set(items))} />
      {desk.sheets}
    </>
  );
}

/** A link can name an order or more projects than the server takes. */
function NotYet({ load, onAgain, onClear }: { load: "loading" | "failed" | "refused"; onAgain: () => void; onClear: () => void }) {
  return (
    <Card className="px-5 py-0">
      {load === "loading" && <Loading label="Loading work items" onRestart={onAgain} />}
      {load === "failed" && <NotLoaded what="Work items" onRetry={onAgain} />}
      {load === "refused" && <Say error icon={TriangleAlert} title="This link is outdated" actions={<Button type="button" onClick={onClear}>Show all work items</Button>}>A filter or sort order in the link no longer exists, or too many are chosen.</Say>}
    </Card>
  );
}

const countIn = (facets: Facets | undefined, filter: string, value: string) => facets?.[filter]?.find((f) => f.value === value)?.count ?? 0;

interface GroupsProps extends Omit<PartProps, "location"> {
  read: ReturnType<typeof useAllWork>;
  phone: boolean;
  desk: ReturnType<typeof useDesk>;
  mayWrite: (item: WorkItem) => boolean;
  isShelved: (item: WorkItem) => boolean;
  /** The items of the page that can be chosen. */
  free: string[];
  chosen: ReturnType<typeof useChosen>;
}

function Groups({ look, read, phone, desk, mayWrite, isShelved, free, chosen, onLook, onNavigate }: GroupsProps) {
  const me = useMe();
  const columns = columnsOf(look.part, read.rows);
  const { page = 1, groups = [], per_page: size = PAGE } = read.query.data ?? {};
  const above = useAbove(read);
  const shown = groupItems(read.rows, groups, (page - 1) * size, (g) => titleOf(g, me, above));
  const here = free.filter((id) => chosen.ids.has(id)).length;
  const onPick = (x: WorkItem, range: boolean) => {
    chosen.set(pick(free, chosen.ids, x.id, range ? chosen.last.current : undefined));
    chosen.last.current = x.id;
  };
  return (
    <div className={cn("@container grid grid-cols-[minmax(0,1fr)] gap-3", read.load === "searching" && "opacity-70")} aria-busy={read.load === "searching"} style={gridOf(columns)}>
      {shown.map((g, i) => (
        <Card key={g.key || i} role="region" aria-label={g.title || "Work items"} className="gap-0 overflow-clip py-0">
          {i === 0 && !phone && <Headings columns={columns} sort={look.list.sort ?? { key: "due", dir: "asc" }} count={free.length} checked={here > 0 && here === free.length} some={here > 0 && here < free.length} onAll={() => chosen.set(pickPage(free, chosen.ids))} onSort={(sort) => onLook({ list: { ...look.list, sort, page: 1 } })} />}
          {g.title && <h2 className={cn("border-b px-3.5 py-2 font-semibold wrap-anywhere", g.late && "text-destructive")}>{g.title} <span className="font-normal text-muted-foreground">{sayCount(g.count)}</span></h2>}
          <ul className="grid grid-cols-[minmax(0,1fr)]">
            {g.items.map((x) => <ItemRow key={x.id} item={x} columns={columns} phone={phone} chosen={chosen.ids} desk={desk} find={look.list.q} can={mayWrite} isShelved={isShelved} onPick={onPick} onNavigate={onNavigate} />)}
          </ul>
        </Card>
      ))}
    </div>
  );
}

/** What each project of the page is in, for its heading. */
const useAbove = (read: ReturnType<typeof useAllWork>) => Object.fromEntries(Object.entries(read.query.data?.projects ?? {}).flatMap(([id, p]) => (p.parent ? [[id, p.parent]] : [])));

/** " in 4 projects", where the server counted all of them. */
function sayProjects({ list }: WorkLook, facets?: Facets): string {
  const only = list.filters.project ?? [];
  const n = (facets?.project ?? []).filter((p) => p.count > 0 && (only.length === 0 || only.includes(p.value))).length;
  return n > 0 && n < COUNTED ? ` in ${plural(n, "project")}` : "";
}

/** How many there are, and what they were narrowed to. */
function Line({ look, total, facets, onLook }: Pick<PartProps, "look" | "onLook"> & { total: number; facets?: Facets }) {
  const states = statesOf(look.list);
  const late = (look.list.filters.due ?? ["late"]).includes("late") ? countIn(facets, "due", "late") : 0;
  const blocked = states.includes("blocked") ? countIn(facets, "state", "blocked") : 0;
  return (
    <div className="flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-muted-foreground">
      <InWords look={look} facets={facets} />
      <span role="status">{plural(total, "item")}{sayProjects(look, facets)}</span>
      {late > 0 && <span className="font-semibold text-destructive">{sayCount(late)} overdue</span>}
      {blocked > 0 && <span className="text-warn">{sayCount(blocked)} blocked</span>}
      {states.includes("closed") && <Period look={look} onLook={onLook} />}
      {isChosen(look) && <Button type="button" variant="link" size="text" onClick={() => onLook(cleared(look))}>Clear filters</Button>}
    </div>
  );
}

function Empty({ look, done, tools, line, onLook, onNavigate }: Omit<PartProps, "location"> & { /** There is closed work, and nothing else. */ done: boolean; tools: React.ReactNode; line: React.ReactNode }) {
  const part = look.part === "my-work" ? "my-work" : "all-work";
  const [title, text] = NOTHING[part];
  if (isChosen(look)) {
    return <>{tools}{line}<Card className="px-5 py-0"><Say icon={Search} title="No work items match" actions={<Button type="button" onClick={() => onLook(cleared(look))}>Clear filters</Button>}>Change or clear the filters to see more.</Say></Card></>;
  }
  return (
    <>
      {done && tools}
      <Card className="px-5 py-0">
        <Say icon={SquareCheck} title={done ? "No open work items" : title} actions={<Button type="button" variant={done ? "outline" : "default"} onClick={() => onNavigate("/projects")}>Go to Projects</Button>}>{done ? `${look.part === "my-work" ? "All your work items are" : "Every work item is"} closed. Select Closed to see the latest.` : text}</Say>
      </Card>
    </>
  );
}
