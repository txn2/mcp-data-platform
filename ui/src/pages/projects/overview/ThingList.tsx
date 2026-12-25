import { useMemo, useState } from "react";
import { Link as LinkIcon, Lock, Plus } from "lucide-react";

import { hiddenOf, useProjectItems, type ItemsPage, type ListedItem } from "@/api/portal/hooks/projectItems";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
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

/** One list of everything the project is made of, with the kinds as headings (#3317). */
export function ThingList({ project, may, location, onNavigate, onAdd }: PartProps & { onAdd: () => void }) {
  const at = useAddress(location, onNavigate);
  const [sharing, setSharing] = useState<ListedItem | null>(null);
  const [leaving, setLeaving] = useState<ListedItem | null>(null);
  const read = useProjectItems(project.id, { q: at.find, kinds: at.kinds, below: at.below });
  const first = read.data?.pages[0];
  const row: RowProps = { project: project.id, find: at.find, onShare: setSharing, onTakeOut: setLeaving, onNavigate };
  return (
    <PartCard title="What belongs to it" side={may.write && <AddMore page={first} onAdd={onAdd} />}>
      {read.isLoadingError && <NotLoaded small what="What belongs to it" still="The rest of the project works." onRetry={() => void read.refetch()} />}
      {read.isPending && <LoadingRows rows={6} />}
      {first && (first.all > 0 ? <Things at={at} first={first} read={read} row={row} /> : <Nothing page={first} may={may.write} onAdd={onAdd} />)}
      {sharing && <ShareSheet project={project} item={sharing} onClose={() => setSharing(null)} />}
      {leaving && <TakeOutSheet project={project} item={leaving} onClose={() => setLeaving(null)} />}
    </PartCard>
  );
}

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
        <Section key={g.id} group={g} count={count(g)} items={here} whole={at.group === g} row={row} more={read.hasNextPage} busy={read.isFetchingNextPage} onMore={() => (at.group === g ? void read.fetchNextPage() : at.set({ kind: g.id }))} />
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
      <FindBox label="Find in this project" value={at.find} onChange={(q) => at.set({ q: q.trim() })} />
      {offered.length > 1 && (
        <Select value={at.group?.id ?? ALL} onValueChange={(v) => at.set({ kind: v === ALL ? "" : v })}>
          <SelectTrigger aria-label="Kind" className="max-md:flex-1"><SelectValue /></SelectTrigger>
          <SelectContent position="popper">
            <SelectItem value={ALL}>All kinds <span className="text-muted-foreground">{sayCount(all)}</span></SelectItem>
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
  /** This kind was chosen, so its list goes on. */
  whole: boolean;
  row: RowProps;
  more: boolean;
  busy: boolean;
  onMore: () => void;
}) {
  const shown = whole ? items : items.slice(0, FEW);
  const left = count - shown.length;
  return (
    <section aria-label={g.label} className="grid grid-cols-[minmax(0,1fr)] gap-0.5 pt-1.5">
      <h4 className="font-medium">{g.label} <span className="font-normal text-muted-foreground">{sayCount(count)}</span></h4>
      <ul className="grid grid-cols-[minmax(0,1fr)] border-t">{shown.map((i) => <ThingRow key={`${i.kind}:${i.id}:${i.project ?? ""}`} item={i} {...row} />)}</ul>
      {left > 0 && (more || !whole) && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" busy={busy && "Loading…"} onClick={onMore}>{whole ? `Show ${Math.min(MORE, left)} more` : `Show all ${sayCount(count)}`}</Button>}
    </section>
  );
}

const Hidden = ({ n }: { n: number }) => <p className="flex items-center gap-1.5 text-muted-foreground"><Lock aria-hidden className="size-3.25 shrink-0" />{sayCount(n)} more that you cannot open.</p>;

const NoneFound = ({ at }: { at: At }) => (
  <p role="status" className="flex flex-wrap items-center gap-x-2">
    Nothing here matches{at.find && ` “${at.find.slice(0, 40)}”`}{at.group && ` in ${at.group.label}`}.
    <Button type="button" variant="link" className="px-1" onClick={() => at.set({ q: "", kind: "" })}>Show everything</Button>
  </p>
);

function Nothing({ page, may, onAdd }: { page: ItemsPage; may: boolean; onAdd: () => void }) {
  if (page.hidden > 0) return <Say icon={Lock} small title="You cannot open what is here">{plural(page.hidden, "item belongs", "items belong")} to this project, but you cannot open {page.hidden === 1 ? "it" : "any of them"}. Ask a Lead who owns {page.hidden === 1 ? "it" : "them"}.</Say>;
  return (
    <Say icon={LinkIcon} small title="Nothing belongs to it yet" actions={may && <Button type="button" data-focus="add" variant="outline" onClick={onAdd}><Plus aria-hidden />Add something that exists</Button>}>
      {may ? "Add the sites, files, tables and reports this project uses, so the team can find them in one place." : "When the team adds something, it is listed here."}
    </Say>
  );
}
