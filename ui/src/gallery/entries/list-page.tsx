import { useMemo, useState } from "react";
import { BarChart3, Download, FileText, FolderPlus, Globe, History, Image, LayoutGrid, Plus, Share2, Table2, Tag, Trash2, type LucideIcon } from "lucide-react";

import { DEFAULT_ASSET_SORT } from "@/components/listSort";
import { FilterChip } from "@/components/FilterChip";
import { FilterSelect } from "@/components/patterns/FilterSelect";
import { Pager } from "@/components/patterns/Pager";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { SortableHead } from "@/components/patterns/SortableHead";
import { SortControl } from "@/components/patterns/SortControl";
import { Button } from "@/components/ui/button";
import { ListMenu } from "@/components/ui/list-menu";
import { ListPage, type ListColumn, type ListFilter, type ListPageProps, type ListRow } from "@/components/ui/list";
import { dayColumn } from "@/components/ui/list-days";
import { ListSheet } from "@/components/ui/list-sheet";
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

/** What happened, day by day. A row opens beside the list. */
function Days() {
  const [state, setState] = useState(EMPTY_LIST);
  const [open, setOpen] = useState<number | null>(null);
  const [fresh, setFresh] = useState(3);
  const all = useMemo(() => made(9), []);
  const by = state.filters.owner ?? [];
  const rows = all.map((a, i) => ({ ...a, updated: new Date(Date.now() - i * 9 * 3_600_000) })).filter((a) => by.length === 0 || by.includes(a.owner));
  return (
    <div className="w-full">
      <ListPage
        within
        title="Changes"
        nouns={["change", "changes"]}
        icon={History}
        nameLabel="What was changed"
        nameSorts={false}
        ranked={false}
        wraps
        state={state}
        onState={setState}
        startSort={{ key: "at", dir: "desc" }}
        rows={rows}
        rowOf={(a) => ({
          // The last one is gone, so its name leads nowhere.
          id: a.id, name: a.name, ...(a === rows[rows.length - 1] ? {} : { href: `#${a.id}`, onOpen: () => setOpen(rows.indexOf(a)) }), says: "The name and the description were changed.", line: [a.kind, a.owner],
          only: [{ filter: "owner", value: a.owner, label: "Only changes of this person" }],
        })}
        open={open === null ? null : rows[open]!.id}
        total={rows.length}
        all={all.length}
        fresh={{ count: fresh, onShow: () => setFresh(0) }}
        columns={[dayColumn("at", "When", (a: Asset) => a.updated.toISOString()), { id: "owner", label: "Person", text: (a: Asset) => a.owner, width: 150, order: "text" }, { id: "kind", label: "Kind", text: (a: Asset) => a.kind, width: 110 }]}
        filters={[{ id: "owner", label: "Person", options: counts(all, state, "owner") }]}
        searchLabel="Search by name or person"
        empty="When someone saves something, it is listed here."
      />
      {open !== null && (
        <ListSheet id={rows[open]!.id} icon={History} title="Change" name={rows[open]!.name} what="This change" onAgain={() => {}} steps={{ at: open, total: rows.length, onStep: (n) => setOpen(open + n) }} onClose={() => setOpen(null)}>
          <h3 className="text-base font-semibold wrap-anywhere">{rows[open]!.name}</h3>
          <p>By {rows[open]!.owner}</p>
        </ListSheet>
      )}
    </div>
  );
}

/** The same rows drawn over time. Search and filters stay. */
function Drawn() {
  const all = useMemo(() => made(6), []);
  const [state, setState] = useState(EMPTY_LIST);
  return (
    <div className="w-full">
      <ListPage
        within
        title="Work in time"
        holds="The plan"
        nouns={["plan", "plans"]}
        icon={Globe}
        state={state}
        onState={setState}
        startSort={start}
        rows={all}
        rowOf={(a) => ({ id: a.id, name: a.name, href: `#${a.id}`, line: [] })}
        total={all.length}
        columns={columns}
        filters={[{ id: "kind", label: "Kind", options: counts(all, state, "kind") }]}
        searchLabel="Search by name"
        empty="Planned work appears here."
        drawing={<div className="grid gap-2 rounded-lg border bg-card p-4">{all.map((a, i) => <p key={a.id} className="truncate rounded-sm bg-accent px-2 py-1" style={{ marginLeft: `${i * 8}%`, width: "40%" }}>{a.name}</p>)}</div>}
      />
    </div>
  );
}

/** Rows that say more than a line: a picture, where a word was found, a star, and what is done most. */
function MoreInRows() {
  const [state, onState] = useState<ListState>(EMPTY_LIST);
  const [stars, setStars] = useState<ReadonlySet<string>>(new Set(["a1"]));
  const flip = (id: string) => setStars((now) => new Set(now.has(id) ? [...now].filter((x) => x !== id) : [...now, id]));
  const rows = useMemo(() => made(4), []);
  return (
    <ListPage
      within
      title="Found in assets"
      nouns={["asset", "assets"]}
      icon={LayoutGrid}
      state={state}
      onState={onState}
      columns={columns}
      total={rows.length}
      rows={rows}
      searchLabel="Search assets"
      startSort={start}
      empty="Nothing here yet."
      rowOf={(a) => ({
        ...rowOf(a),
        tile: <span className="grid size-10 place-items-center rounded-md border bg-muted"><FileText aria-hidden className="size-4" /></span>,
        after: <span className="text-xs text-muted-foreground">Verified</span>,
        below: <span className="text-muted-foreground">Page 3: “… the <b>opening hours</b> for the holidays …”</span>,
        starred: stars.has(a.id),
        onStar: () => flip(a.id),
        onPreview: say(`the preview of ${a.name}`),
        direct: { id: "get", label: "Download", icon: Download, onSelect: say(a.name) },
      })}
    />
  );
}

/** The page's own choice stands before the filters, which fold where the line is full. */
function Folds() {
  const [look, setLook] = useState<"here" | "all">("here");
  return <Assets title="Assets of this store" count={12} folds within="bar" views={undefined} tools={<SegmentedControl label="Look in" value={look} onChange={setLook} options={[{ value: "here", label: "This store", text: "This store" }, { value: "all", label: "All stores", text: "All stores" }]} />} />;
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
          <TableRow>
            <TableCell>Harbor Street <ListMenu quiet label="+2" said="2 more for Harbor Street" groups={[[{ id: "till", label: "One till is offline", onSelect: () => {} }, { id: "sign", label: "The sign is broken", onSelect: () => {} }]]} /></TableCell>
            <TableCell>yesterday</TableCell>
          </TableRow>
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
  covers: ["list", "list-chosen", "list-columns", "list-days", "list-filters", "list-menu", "list-name", "list-panel", "list-rows", "list-sheet", "list-views", "table"],
  use: "For every page, tab or section that lists things a person searches, filters or acts on. The page gives the rows and what they hold. Search, filters, columns, order, pages, selection and the phone's list come with it.",
  avoid: "Not for a handful of facts about one thing, nor for results that are read as a grid of numbers: use a plain table there.",
  specimens: [
    { name: "A list", show: () => <Assets title="Assets" count={138} /> },
    { name: "Filters behind one button where they need a second line", show: () => <Folds /> },
    { name: "Two filters", show: () => <Assets title="Assets of week 5" count={138} from={{ q: "week 5", filters: { kind: ["Document", "Data"], owner: PEOPLE } }} /> },
    { name: "Long names, some selected", show: () => <Assets title="Assets for every store" count={6} long chosen={2} /> },
    { name: "Pictures, a view that was changed", show: () => <Assets title="Images" count={9} from={{ layout: "pictures", view: "mine", filters: { owner: ["Priya Shah", "Jordan Lee"] } }} /> },
    { name: "Many, on the last page", show: () => <Assets title="Every asset" count={10_214} chosen={3} from={{ page: 205 }} pageFailed /> },
    { name: "Counted only so far, in groups, to read", show: () => <Events /> },
    { name: "Day by day, and one row beside it", show: () => <Days /> },
    { name: "Inside a tab, which has its name already", show: () => <Assets title="Blocked" count={6} within="tab" intro="What was asked for in the last 7 days." /> },
    { name: "Rows that say more", show: () => <MoreInRows /> },
    { name: "Drawn another way than in rows", show: () => <Drawn /> },
    { name: "Asked for something it does not have", show: () => <Assets title="Linked assets" count={0} load="refused" /> },
    { name: "More than can be read in time", show: () => <Assets title="Assets of all years" count={0} load="refused" tooMuch="Reading that many assets takes too long. Choose a shorter time under “When”." /> },
    { name: "Nothing yet", show: () => <Assets title="New assets" count={0} /> },
    { name: "Nothing matches", show: () => <Assets title="Shared assets" count={20} from={{ q: "zebra", filters: { kind: ["Data"] } }} /> },
    { name: "Loading", show: () => <Assets title="Old assets" count={0} load="loading" /> },
    { name: "Did not load", show: () => <Assets title="Team assets" count={0} load="failed" onAgain={() => {}} /> },
    { name: "Searching again", show: () => <Assets title="Recent assets" count={3} load="searching" /> },
    { name: "Its parts on their own", show: () => <Parts /> },
  ],
};
