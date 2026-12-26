import { useMemo, useState } from "react";
import { Link as LinkIcon, Lock, Plus } from "lucide-react";

import { hiddenOf, useProjectItems, type ItemsPage, type ListedItem } from "@/api/portal/hooks/projectItems";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { plural, sayCount } from "@/lib/values";
import { FindBox, PartCard } from "../parts";
import type { PartProps } from "../words";
import { ShareSheet } from "./ShareSheet";
import { TakeOutSheet } from "./TakeOutSheet";
import { GROUPS, type Group } from "./things";
import { ThingRow, type RowProps } from "./ThingRow";

const FIND_FROM = 6;
const ALL = "all";
const MORE = 50;

/** What is asked for stands in the address: a word, one kind, and the things of sub-projects. */
function useAddress(location: string, onNavigate: PartProps["onNavigate"]) {
  const [path = "", search = ""] = location.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  const set = (more: Record<string, string>) => {
    for (const [k, v] of Object.entries(more)) {
      if (v) q.set(k, v);
      else q.delete(k);
    }
    onNavigate(q.size ? `${path}?${q}` : path, { replace: true });
  };
  const group = GROUPS.find((g) => g.id === q.get("kind"));
  return { find: q.get("q") ?? "", group, kinds: group?.kinds ?? [], below: q.get("sub") === "1", set };
}

const countsOf = (page: ItemsPage | undefined) => {
  const by = new Map(page?.filters.kind?.map((v) => [v.value, v.count]));
  return (g: Group) => g.kinds.reduce((n, k) => n + (by.get(k) ?? 0), 0);
};

/** The items of a project, under a heading for each type (#3317). */
export function ThingList({ project, may, location, onNavigate, onAdd }: PartProps & { onAdd: () => void }) {
  const at = useAddress(location, onNavigate);
  const [sharing, setSharing] = useState<ListedItem | null>(null);
  const [leaving, setLeaving] = useState<ListedItem | null>(null);
  const read = useProjectItems(project.id, { q: at.find, kinds: at.kinds, below: at.below });
  const first = read.data?.pages[0];
  const row: RowProps = { project: project.id, find: at.find, below: at.below, onShare: setSharing, onTakeOut: setLeaving, onNavigate };
  return (
    <PartCard title="Related items" side={may.write && <AddMore page={first} onAdd={onAdd} />}>
      {read.isLoadingError && <NotLoaded small what="Related items" onRetry={() => void read.refetch()} />}
      {read.isPending && <Waiting />}
      {first && (first.all > 0 ? <Things at={at} first={first} read={read} row={row} /> : <Nothing page={first} may={may.write} onAdd={onAdd} />)}
      {sharing && <ShareSheet project={project} item={sharing} onClose={() => setSharing(null)} />}
      {leaving && <TakeOutSheet project={project} item={leaving} onClose={() => setLeaving(null)} />}
    </PartCard>
  );
}

/** The search row, and two types with a few items each. */
const Waiting = () => (
  <Loading label="Loading related items">
    <div className="flex gap-2 pb-1"><Skeleton className="h-8 w-60" /><Skeleton className="h-8 w-28" /></div>
    {["w-20", "w-32"].map((w) => (
      <div key={w} className="pt-1.5">
        <div className="grid h-6 content-center"><Skeleton className={`h-3 ${w}`} /></div>
        {[0, 1, 2].map((i) => <div key={i} className="grid h-12 content-center gap-2 border-t"><Skeleton className="h-3 w-2/5" /><Skeleton className="h-2 w-1/4" /></div>)}
      </div>
    ))}
  </Loading>
);

const AddMore = ({ page, onAdd }: { page?: ItemsPage; onAdd: () => void }) => page && page.all > 0 && <Button type="button" variant="outline" data-focus="add" onClick={onAdd}><Plus aria-hidden />Add</Button>;

type At = ReturnType<typeof useAddress>;

function Things({ at, first, read, row }: { at: At; first: ItemsPage; read: ReturnType<typeof useProjectItems>; row: RowProps }) {
  const items = useMemo(() => read.data?.pages.flatMap((p) => p.items) ?? [], [read.data]);
  const count = countsOf(first);
  const known = first.all + (at.below ? 0 : first.below);
  const asked = Boolean(at.find || at.group);
  const hidden = at.group ? hiddenOf(first, at.group.kinds) : first.hidden;
  return (
    <>
      {(known >= FIND_FROM || asked) && <Tools at={at} first={first} count={count} />}
      {items.length === 0 && <NoneFound at={at} />}
      {GROUPS.map((g) => ({ g, here: items.filter((i) => g.kinds.includes(i.kind)) })).filter(({ here }) => here.length > 0).map(({ g, here }) => (
        <Section key={g.id} group={g} count={count(g)} items={here} whole={at.group === g} row={row} more={read.hasNextPage} busy={read.isFetchingNextPage} onMore={() => void read.fetchNextPage()} />
      ))}
      {hidden > 0 && !at.find && <Hidden n={hidden} />}
    </>
  );
}

function Tools({ at, first, count }: { at: At; first: ItemsPage; count: (g: Group) => number }) {
  const offered = GROUPS.filter((g) => count(g) > 0 || at.group === g);
  const all = GROUPS.reduce((n, g) => n + count(g), 0);
  return (
    <div className="flex flex-wrap items-center gap-2 pb-1">
      <FindBox label="Search related items" value={at.find} onChange={(q) => at.set({ q: q.trim() })} />
      {offered.length > 1 && (
        <Select value={at.group?.id ?? ALL} onValueChange={(v) => at.set({ kind: v === ALL ? "" : v })}>
          <SelectTrigger aria-label="Type" className="max-md:flex-1"><SelectValue /></SelectTrigger>
          <SelectContent position="popper">
            <SelectItem value={ALL}>All types <span className="text-muted-foreground">{sayCount(all)}</span></SelectItem>
            {offered.map((g) => <SelectItem key={g.id} value={g.id}>{g.label} <span className="text-muted-foreground">{sayCount(count(g))}</span></SelectItem>)}
          </SelectContent>
        </Select>
      )}
      {(first.below > 0 || at.below) && <CheckField label="Include sub-projects" value={at.below} onChange={(on) => at.set({ sub: on ? "1" : "" })} />}
    </div>
  );
}

const FEW = 5;

function Section({ group: g, count, items, whole, row, more, busy, onMore }: {
  group: Group;
  count: number;
  items: ListedItem[];
  /** The list is filtered by this type, so it goes on below. */
  whole: boolean;
  row: RowProps;
  more: boolean;
  busy: boolean;
  onMore: () => void;
}) {
  const [opened, setOpen] = useState(false);
  const open = opened && !whole;
  const { all, read } = useAllOf(row, g, open);
  const held = all ?? items;
  const shown = open || whole ? held : held.slice(0, FEW);
  const next = whole ? { more, busy, onMore } : { more: read.hasNextPage && open, busy: read.isFetching, onMore: () => void read.fetchNextPage() };
  return (
    <section aria-label={g.label} className="grid grid-cols-[minmax(0,1fr)] gap-0.5 pt-1.5">
      <h4 className="font-medium">{g.label} <span className="font-normal text-muted-foreground">{sayCount(count)}</span></h4>
      <ul className="grid grid-cols-[minmax(0,1fr)] border-t">{shown.map((i) => <ThingRow key={`${i.kind}:${i.id}:${i.project ?? ""}`} item={i} {...row} />)}</ul>
      <Failed on={open} what={g.label} read={read} />
      <div className="flex flex-wrap gap-x-3 empty:hidden">
        <NextOnes {...next} left={count - shown.length} />
        {!whole && <AllOrFew count={count} open={open} busy={!all && read.isFetching} onOpen={setOpen} />}
      </div>
    </section>
  );
}

const Failed = ({ on, what, read }: { on: boolean; what: string; read: ReturnType<typeof useProjectItems> }) =>
  on && read.isError && <NotLoaded small what={what} onRetry={() => void read.refetch()} />;

const NextOnes = ({ more, busy, onMore, left }: { more: boolean; busy: boolean; onMore: () => void; left: number }) =>
  more && <Button type="button" variant="link" className="-ml-1 px-1" busy={busy && "Loading…"} onClick={onMore}>Show {Math.min(MORE, left)} more</Button>;

const AllOrFew = ({ count, open, busy, onOpen }: { count: number; open: boolean; busy: boolean; onOpen: (open: boolean) => void }) => count > FEW && (
  <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={open} busy={open && busy && "Loading…"} onClick={() => onOpen(!open)}>{open ? "Show fewer" : `Show all ${sayCount(count)}`}</Button>
);

/** Every item of one type, read when its section is opened. The rest of the list stays as it is. */
function useAllOf({ project, find, below }: RowProps & { below?: boolean }, group: Group, on: boolean) {
  const read = useProjectItems(project, { q: find, kinds: group.kinds, below: below ?? false }, on);
  // The answer before this one is of another type or search.
  const all = on && read.data && !read.isPlaceholderData ? read.data.pages.flatMap((p) => p.items) : undefined;
  return { all, read };
}

const Hidden = ({ n }: { n: number }) => <p className="flex items-center gap-1.5 text-muted-foreground"><Lock aria-hidden className="size-3.25 shrink-0" />{plural(n, "item")} not shown because you do not have access.</p>;

const NoneFound = ({ at }: { at: At }) => (
  <p role="status" className="flex flex-wrap items-center gap-x-2">
    No related items match{at.find && ` “${at.find.slice(0, 40)}”`}{at.group && ` in ${at.group.label}`}.
    <Button type="button" variant="link" className="px-1" onClick={() => at.set({ q: "", kind: "" })}>Show all</Button>
  </p>
);

function Nothing({ page, may, onAdd }: { page: ItemsPage; may: boolean; onAdd: () => void }) {
  if (page.hidden > 0) return <Say icon={Lock} small title="You do not have access to these items">This project has {plural(page.hidden, "related item")} you do not have access to. Ask a project lead for access.</Say>;
  return (
    <Say icon={LinkIcon} small title="No related items yet" actions={may && <Button type="button" data-focus="add" variant="outline" onClick={onAdd}><Plus aria-hidden />Add items</Button>}>
      {may ? "Add the files, reports, sites and tables this project uses, so the team can find them in one place." : "Files, reports, sites and tables the team adds to this project appear here."}
    </Say>
  );
}
