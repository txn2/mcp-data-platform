import { useMemo, useState } from "react";
import { BarChart3, Download, ExternalLink, FileText, FolderPlus, Globe, Image, LayoutGrid, Link, Plus, Share2, Table2, Tag, Trash2, type LucideIcon } from "lucide-react";

import { DEFAULT_ASSET_SORT } from "@/components/listSort";
import { FilterChip } from "@/components/FilterChip";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { SortableHead } from "@/components/patterns/SortableHead";
import { SortControl } from "@/components/patterns/SortControl";
import { Button } from "@/components/ui/button";
import { ListPage, type ListColumn, type ListFilter, type ListPageProps, type ListRow } from "@/components/ui/list";
import type { ListView } from "@/components/ui/list-views";
import { Note } from "@/components/ui/say";
import { Table, TableBody, TableCell, TableHeader, TableRow } from "@/components/ui/table";
import { When } from "@/components/ui/values";
import { EMPTY_LIST, type ListState } from "@/lib/list";
import { compareNames } from "@/lib/sortByName";
import { toast } from "@/lib/toast";
import { sayWhen } from "@/lib/values";
import { LONG_NAME, LONG_WORD, type GalleryEntry } from "../types";

interface Asset {
  id: string;
  name: string;
  kind: string;
  owner: string;
  status: string;
  tags: string[];
  size: number;
  updated: Date;
  starred: boolean;
}

const pick = <T,>(list: readonly T[], n: number): T => list[n % list.length]!;
const mix = (i: number) => (i * 7919 + 13) % 9973;

const NAMES = ["Weekly sales by store", "Returns by reason", "Opening hours", "Stock on hand", "Gift card balances", "Store visits by hour", "Delivery times", "Price changes", "Refund policy", "Store photos"];
const PEOPLE = ["Priya Shah", "Jordan Lee", "Sam Ortiz", "Zoë Ångström-Núñez"];
const ICONS: Record<string, LucideIcon> = { Dashboard: BarChart3, Document: FileText, Data: Table2, Image };

function kindOf(name: string, n: number) {
  if (/photo/.test(name)) return "Image";
  return /hours|policy/i.test(name) ? "Document" : pick(["Dashboard", "Data"], n >> 2);
}

const made = (count: number, long = false): Asset[] =>
  Array.from({ length: count }, (_, i) => {
    const n = mix(i);
    const name = pick(NAMES, n);
    return {
      id: `a${i}`,
      name: long ? `${LONG_NAME}, store ${String(i + 1).padStart(3, "0")}` : `${name}, ${i < 12 ? `week ${51 - i}` : `${pick(["north", "south", "east", "west"], i)} 2026-${String((i % 12) + 1).padStart(2, "0")}`}`,
      kind: kindOf(name, n),
      owner: long ? pick([LONG_WORD, "Priya Shah"], i) : pick(PEOPLE, n),
      status: pick(["Published", "Published", "Draft", "Published", "Outdated"], n >> 3),
      tags: long ? [LONG_WORD, "weekly", "sales"] : [pick(["weekly", "sales", "returns"], n), "finance"].slice(0, n % 3),
      size: (n * 3571) % 9_000_000,
      updated: new Date(Date.now() - (i * 240 + 4) * 60_000),
      starred: n % 9 === 0,
    };
  });

const say = (what: string) => () => toast({ text: `This would open “${what}”.` });

const columns: ListColumn<Asset>[] = [
  { id: "kind", label: "Kind", width: 100, order: "text", text: (a) => a.kind },
  { id: "owner", label: "Owner", width: 150, order: "text", text: (a) => a.owner },
  { id: "status", label: "Status", width: 100, order: "text", text: (a) => a.status },
  { id: "updated", label: "Updated", width: 116, order: "time", text: (a) => sayWhen(a.updated), cell: (a) => <When at={a.updated} /> },
  { id: "tags", label: "Tags", width: 170, hidden: true, text: (a) => a.tags.join(", ") },
  { id: "size", label: "Size", width: 90, order: "amount", number: true, hidden: true, text: (a) => `${Math.ceil(a.size / 1024)} KB` },
];

const rowOf = (a: Asset): ListRow => {
  const Icon = ICONS[a.kind] ?? FileText;
  return {
    id: a.id,
    name: a.name,
    href: `#${a.id}`,
    onOpen: say(a.name),
    line: [a.kind, a.owner, sayWhen(a.updated)],
    starred: a.starred,
    picture: <Icon />,
    actions: [[
      { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: say(a.name) },
      { id: "link", label: "Copy link", icon: Link, onSelect: () => toast({ text: "Link copied" }) },
      { id: "share", label: "Share…", icon: Share2, onSelect: say("Share") },
    ]],
    destructive: [{ id: "trash", label: "Move to Trash…", icon: Trash2, onSelect: say("Move to Trash") }],
  };
};

const valueOf: Record<string, (a: Asset) => string[]> = {
  kind: (a) => [a.kind],
  owner: (a) => [a.owner],
  status: (a) => [a.status],
  tag: (a) => (a.tags.length ? a.tags : ["None"]),
  star: (a) => (a.starred ? ["yes"] : []),
};
const orderOf: Record<string, (a: Asset, b: Asset) => number> = {
  name: (a, b) => compareNames(a.name, b.name),
  kind: (a, b) => compareNames(a.kind, b.kind),
  owner: (a, b) => compareNames(a.owner, b.owner),
  status: (a, b) => compareNames(a.status, b.status),
  updated: (a, b) => a.updated.getTime() - b.updated.getTime(),
  size: (a, b) => a.size - b.size,
};

const fits = (a: Asset, state: ListState, skip?: string) =>
  a.name.toLowerCase().includes(state.q.trim().toLowerCase())
  && Object.entries(state.filters).every(([id, chosen]) => id === skip || chosen.length === 0 || valueOf[id]!(a).some((v) => chosen.includes(v)));

function counts(all: Asset[], state: ListState, id: string) {
  const found = new Map<string, number>();
  for (const a of all) if (fits(a, state, id)) for (const v of valueOf[id]!(a)) found.set(v, (found.get(v) ?? 0) + 1);
  return [...found].map(([value, count]) => ({ value, count })).sort((a, b) => b.count - a.count);
}

const filtersFor = (all: Asset[], state: ListState): ListFilter[] => [
  { id: "kind", label: "Kind", options: counts(all, state, "kind") },
  { id: "owner", label: "Owner", options: counts(all, state, "owner") },
  { id: "status", label: "Status", options: counts(all, state, "status") },
  { id: "tag", label: "Tag", options: counts(all, state, "tag") },
  { id: "star", label: "Starred", kind: "only", options: [{ value: "yes", count: counts(all, state, "star")[0]?.count ?? 0 }] },
];

const READY: ListView[] = [
  { id: "mine", name: "Made by me", look: { ...EMPTY_LIST, filters: { owner: ["Priya Shah"] } } },
  { id: "drafts", name: "My drafts", look: { ...EMPTY_LIST, filters: { owner: ["Priya Shah"], status: ["Draft"] } } },
];

const start = { key: "updated", dir: "desc" } as const;

/** What the server would answer, so that the whole page can be used. */
function answer(all: Asset[], state: ListState, only: ReadonlySet<string> | null) {
  const sort = state.sort ?? start;
  const found = all.filter((a) => fits(a, state) && (!only || only.has(a.id))).sort((a, b) => orderOf[sort.key]!(a, b) * (sort.dir === "asc" ? 1 : -1));
  return { found, rows: found.slice((state.page - 1) * 50, state.page * 50) };
}

function Assets({ title, count, long, from, chosen, ...rest }: { title: string; count: number; long?: boolean; from?: Partial<ListState>; chosen?: number } & Partial<ListPageProps<Asset>>) {
  const all = useMemo(() => made(count, long), [count, long]);
  const [state, setState] = useState<ListState>({ ...EMPTY_LIST, ...from });
  const [ids, setIds] = useState<Set<string>>(() => new Set(all.slice(0, chosen ?? 0).map((a) => a.id)));
  const [only, setOnly] = useState(false);
  const [own, setOwn] = useState<ListView[]>([]);
  const { found, rows } = answer(all, state, only ? ids : null);
  return (
    <div className="w-full">
      <ListPage
        within
        title={title}
        nouns={["asset", "assets"]}
        icon={LayoutGrid}
        state={state}
        onState={setState}
        startSort={start}
        rows={rows}
        rowOf={rowOf}
        total={found.length}
        all={all.length}
        columns={columns}
        filters={filtersFor(all, state)}
        searchLabel="Search by name"
        pictures
        views={{
          ready: READY,
          own,
          onSave: (name, look) => {
            const id = `own-${own.length}`;
            setOwn([...own, { id, name, look }]);
            setState({ ...state, view: id });
          },
          onRename: (id, name) => setOwn(own.map((v) => (v.id === id ? { ...v, name } : v))),
          onUpdate: (id, look) => setOwn(own.map((v) => (v.id === id ? { ...v, look } : v))),
          onDelete: (id) => setOwn(own.filter((v) => v.id !== id)),
          onRestore: (view) => setOwn((now) => [...now, view]),
        }}
        action={<Button type="button"><Plus aria-hidden />New asset</Button>}
        more={[[
          { id: "link", label: "Copy link to this list", hint: "With its search, filters and sort", icon: Link, onSelect: () => toast({ text: "Link copied" }) },
          { id: "csv", label: "Download", hint: "All that match, not only this page", icon: Download, onSelect: say("Download") },
        ]]}
        selection={{
          ids,
          onChange: setIds,
          only,
          onOnly: setOnly,
          onAll: () => setIds(new Set(found.map((a) => a.id))),
          actions: [[
            { id: "tag", label: "Add tags…", icon: Tag, onSelect: say("Add tags") },
            { id: "project", label: "Add to project…", icon: FolderPlus, onSelect: say("Add to project") },
            { id: "share", label: "Share…", icon: Share2, onSelect: say("Share") },
          ]],
          destructive: [{ id: "trash", label: "Move to Trash…", icon: Trash2, onSelect: say("Move to Trash") }],
        }}
        empty="Reports, documents, data and images you make or save appear here."
        {...rest}
      />
    </div>
  );
}

/** A list somebody can only read, of which only the newest are counted. */
function Events() {
  const all = useMemo(() => made(60), []);
  const [state, setState] = useState(EMPTY_LIST);
  return (
    <div className="w-full">
      <ListPage
        within
        title="Events"
        nouns={["event", "events"]}
        intro="Every call to a tool, kept for 90 days."
        icon={Globe}
        nameLabel="Tool"
        state={state}
        onState={setState}
        startSort={start}
        rows={[...all.slice(0, 5)].sort((a, b) => compareNames(a.kind, b.kind)).map((a) => ({ ...a, status: "Done" }))}
        rowOf={(a) => ({ id: a.id, name: a.name.split(",")[0]!, href: `#${a.id}`, line: [a.status, a.owner], group: { id: a.kind, title: a.kind } })}
        total={10_000}
        atLeast
        columns={columns.map((c) => (c.id === "updated" ? { ...c, label: "When" } : c))}
        filters={[{ id: "when", label: "When", kind: "days", options: [{ value: "1h", label: "Last hour", count: 14 }, { value: "24h", label: "Last 24 hours", count: 412 }, { value: "7d", label: "Last 7 days", count: 2_940 }] }]}
        searchLabel="Search by person, tool or error"
        notes={<Note tone="warn">This link also asked for the project “Spring sale 2024”. The filter was removed because the project was deleted or you do not have access.</Note>}
        empty="Every call to a tool is recorded here."
      />
    </div>
  );
}

function Parts() {
  const [layout, setLayout] = useState<"rows" | "pictures">("rows");
  const [sort, setSort] = useState(DEFAULT_ASSET_SORT);
  const [page, setPage] = useState(2);
  const [on, setOn] = useState(true);
  const [status, setStatus] = useState("");
  return (
    <div className="grid w-full grid-cols-[minmax(0,1fr)] gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <SearchInput aria-label="Find a table" placeholder="Find a table" className="w-60" />
        <FilterSelect label="Status" value={status} onChange={setStatus} options={[{ value: "", label: "Every status" }, { value: "draft", label: "Draft" }]} />
        <SortControl value={sort} onChange={setSort} options={[{ value: "updated_at", label: "Updated" }, { value: "name", label: "Name" }, { value: "size_bytes", label: "Size" }]} />
        <SegmentedControl label="Rows or pictures" value={layout} onChange={setLayout} options={[{ value: "rows", label: "Rows", text: "Rows" }, { value: "pictures", label: "Pictures", text: "Pictures" }]} />
        <FilterChip label="Sales" count={12} active={on} onClick={() => setOn(!on)} />
        <FilterChip label="Returns" count={3} active={false} onClick={() => {}} />
      </div>
      <Table aria-label="Stores">
        <TableHeader>
          <TableRow>
            <SortableHead label="Store" sortKey="name" sortBy={sort.key} sortDir={sort.dir} onSort={() => setSort({ key: "name", dir: sort.dir === "asc" ? "desc" : "asc" })} />
            <SortableHead label="Updated" sortKey="updated_at" sortBy={sort.key} sortDir={sort.dir} />
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow><TableCell>Harbor Street</TableCell><TableCell>yesterday</TableCell></TableRow>
          <TableRow data-state="selected"><TableCell>Market Square</TableCell><TableCell>2 days ago</TableCell></TableRow>
        </TableBody>
      </Table>
      <Pager label="Pages of stores" page={page} perPage={50} total={138} onPage={setPage} />
    </div>
  );
}

export const listPage: GalleryEntry = {
  id: "list-page",
  title: "List pages",
  covers: ["list", "list-chosen", "list-columns", "list-filters", "list-menu", "list-name", "list-panel", "list-rows", "list-views", "table"],
  use: "For every page, tab or section that lists things a person searches, filters or acts on. The page gives the rows and what they hold. Search, filters, columns, order, pages, selection and the phone's list come with it.",
  avoid: "Not for a handful of facts about one thing, nor for results that are read as a grid of numbers: use a plain table there.",
  specimens: [
    { name: "A list", show: () => <Assets title="Assets" count={138} /> },
    { name: "Two filters", show: () => <Assets title="Assets of week 5" count={138} from={{ q: "week 5", filters: { kind: ["Document", "Data"], owner: PEOPLE } }} /> },
    { name: "Long names, some selected", show: () => <Assets title="Assets for every store" count={6} long chosen={2} /> },
    { name: "Pictures, a view that was changed", show: () => <Assets title="Images" count={9} from={{ layout: "pictures", view: "mine", filters: { owner: ["Priya Shah", "Jordan Lee"] } }} /> },
    { name: "Many, on the last page", show: () => <Assets title="Every asset" count={10_214} chosen={3} from={{ page: 205 }} pageFailed /> },
    { name: "Counted only so far, in groups, to read", show: () => <Events /> },
    { name: "Nothing yet", show: () => <Assets title="New assets" count={0} /> },
    { name: "Nothing matches", show: () => <Assets title="Shared assets" count={20} from={{ q: "zebra", filters: { kind: ["Data"] } }} /> },
    { name: "Loading", show: () => <Assets title="Old assets" count={0} load="loading" /> },
    { name: "Did not load", show: () => <Assets title="Team assets" count={0} load="failed" onAgain={() => {}} /> },
    { name: "Searching again", show: () => <Assets title="Recent assets" count={3} load="searching" /> },
    { name: "Its parts on their own", show: () => <Parts /> },
  ],
};
