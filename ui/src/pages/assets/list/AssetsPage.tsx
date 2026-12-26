import { useMemo, useState } from "react";
import { Boxes } from "lucide-react";

import { useAssetList } from "@/api/portal/hooks/assetList";
import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { AttributeTermButton } from "@/components/attributes/AttributeTermButton";
import { termColumns, termFilters, useTermAddress, type OldNames } from "@/components/attributes/termList";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import { sayInUse, type ListFilter } from "@/components/ui/list-filters";
import { Note } from "@/components/ui/say";
import type { ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { assetColumns, assetFilters } from "./columns";
import { ASSETS } from "./doing";
import { SaveViewSheet } from "./SaveViewSheet";
import { useAssetRows } from "./useAssetRows";
import { useAssetViews } from "./useAssetViews";

/** What this list's addresses called some of its filters before. */
const OLD: OldNames = {
  starred: (v) => (v === "1" ? ["starred", "yes"] : null),
  project: (v, all) => ["project", all.get("sub") === "0" && v !== "none" ? `only:${v}` : v],
  sub: () => null,
};

const NONE = {
  "": ["No assets yet", "Ask your assistant for a report, a page or a table, and tell it to save it as an asset. For example: “Make a page with the sales of each store, and save it.” A file that you already have belongs in Resources."],
  mine: ["You have not made an asset yet", "Ask your assistant for a report, a page or a table, and tell it to save it as an asset. For example: “Make a page with the sales of each store, and save it.”"],
  shared: ["Nothing is shared with you yet", "Assets that other people share with you appear here."],
} as const;

type Scope = keyof typeof NONE;

const scopeOf = ({ filters }: ListState): Scope => {
  const [value = ""] = filters.scope ?? [];
  return value in NONE ? (value as Scope) : "";
};

/** All of them, the reader's own, or what others shared: which list it is. */
export function ScopeSwitch({ label, state, onState, counts }: { label: string; state: ListState; onState: (state: ListState) => void; counts: { value: string; count?: number }[] }) {
  const n = (value: string) => (counts.length === 0 ? undefined : (counts.find((c) => c.value === value)?.count ?? 0));
  const [mine, shared] = [n("mine"), n("shared")];
  const all = mine === undefined || shared === undefined ? undefined : mine + shared;
  const option = (value: Scope, word: string, count?: number) => ({ value, label: word, text: count === undefined ? word : `${word} ${sayCount(count)}` });
  return (
    <SegmentedControl
      className="max-md:w-full max-md:*:grow max-md:*:px-2"
      label={label}
      value={scopeOf(state)}
      onChange={(value) => onState({ ...state, page: 1, filters: { ...state.filters, scope: value ? [value] : [] } })}
      options={[option("", "All", all), option("mine", "Mine", mine), option("shared", "Shared with me", shared)]}
    />
  );
}

const LOST: Record<string, string> = { project: "a project that was deleted or that you cannot open", collection: "a collection that was deleted or that you cannot open" };

/** The link asked for something the reader lost, so the list was read without it. */
export function RemovedFilters({ removed, onHide }: { removed: string[]; onHide: () => void }) {
  if (removed.length === 0) return null;
  return (
    <Note tone="warn" title={removed.length === 1 ? "One filter was removed" : "Some filters were removed"}>
      This link also asked for {removed.map((r) => LOST[r] ?? r).join(" and for ")}. The list is shown without {removed.length === 1 ? "it" : "them"}.
      <div><Button type="button" variant="link" className="px-0" onClick={onHide}>Hide this</Button></div>
    </Note>
  );
}

/** The state without the filters that the server left out, so that the marks over the list say what is shown. */
export const withoutLost = (state: ListState, removed: string[] = []): ListState =>
  (removed.length ? { ...state, filters: Object.fromEntries(Object.entries(state.filters).filter(([f]) => !removed.includes(f))) } : state);

const says = (filters: ListFilter[], state: ListState) => [
  ...(scopeOf(state) === "mine" ? ["Mine"] : scopeOf(state) === "shared" ? ["Shared with me"] : []),
  ...(state.q.trim() ? [`search “${state.q.trim()}”`] : []),
  ...filters.filter((f) => state.filters[f.id]?.length).map((f) => sayInUse(f, state.filters[f.id]!)),
  state.layout === "pictures" ? "pictures" : "rows",
].join(", ");

/** The assets a person made or was given (#3354). */
export function AssetsPage({ currentPath, onNavigate }: PageProps) {
  const [asked, onState, open] = useTermAddress(currentPath, onNavigate, OLD);
  const list = useAssetList(asked);
  const { data } = list.query;
  const removed = data?.removed_filters ?? [];
  const state = withoutLost(asked, removed);
  const groups = useFilterGroups("asset").data;
  const [saving, setSaving] = useState(false);
  const views = useAssetViews(state, onNavigate, () => setSaving(true));
  const rows = useAssetRows({ list, state, open, path: "/assets/list", toAsset: (a) => `/assets/${encodeURIComponent(a.id)}`, onNavigate });
  const columns = useMemo(() => {
    const c = assetColumns(list.nameOf);
    return [c.kind!, c.owner!, c.status!, c.updated!, c.access!, c.tags!, c.collections!, c.project!, c.size!, c.created!, ...termColumns(groups, "asset")];
  }, [groups, list.nameOf]);
  const filters = [...assetFilters(list.choices, { known: data !== undefined }), ...termFilters(state.filters, groups)];
  const [emptyTitle, empty] = NONE[scopeOf(state)];
  return (
    <AssetsFrame tab="assets" onNavigate={onNavigate}>
      <ListPage
        {...list}
        rows={rows.rows}
        total={rows.total}
        title="Assets"
        within="bar"
        parts={<ScopeSwitch label="Whose assets" state={state} onState={onState} counts={data?.filters.scope ?? []} />}
        partFilter="scope"
        nouns={ASSETS}
        icon={Boxes}
        state={state}
        onState={onState}
        startSort={{ key: "updated", dir: "desc" }}
        columns={columns}
        rowOf={rows.rowOf}
        open={open.id}
        filters={filters}
        tools={<AttributeTermButton kind="asset" filters={state.filters} onFilters={(f) => onState({ ...state, page: 1, filters: f })} nouns={ASSETS} total={list.total} />}
        searchLabel="Try: monthly sales by region"
        pictures
        views={views}
        selection={rows.selection}
        notes={<>{rows.left}<RemovedFilters removed={removed} onHide={() => onState(state)} /></>}
        emptyTitle={emptyTitle}
        empty={empty}
      />
      {rows.windows}
      {saving && <SaveViewSheet state={state} says={says(filters, state)} onClose={() => setSaving(false)} onSaved={(id) => { setSaving(false); onState({ ...state, view: id }); }} />}
    </AssetsFrame>
  );
}
