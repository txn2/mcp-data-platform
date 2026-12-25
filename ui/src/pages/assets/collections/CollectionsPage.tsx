import { useMemo, useState } from "react";
import { FolderOpen } from "lucide-react";

import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { useCollectionList } from "@/api/portal/hooks/collectionList";
import { useListViews } from "@/api/portal/hooks/listViews";
import { AttributeTermButton } from "@/components/attributes/AttributeTermButton";
import { termColumns, termFilters, useTermAddress, type OldNames } from "@/components/attributes/termList";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import type { ListState } from "@/lib/list";
import { RemovedFilters, ScopeSwitch, withoutLost } from "../list/AssetsPage";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { COLLECTIONS } from "./CollectionWindows";
import { NewCollection } from "./NewCollection";
import { collectionColumns, collectionFilters, useCollectionRows } from "./useCollectionRows";

const OLD: OldNames = {
  project: (v, all) => ["project", all.get("sub") === "0" && v !== "none" ? `only:${v}` : v],
  sub: () => null,
};

const WHAT = "A collection groups related assets, such as every report for the monthly board meeting. You can share the whole group at once.";
const NONE: Record<string, [string, string]> = {
  "": ["No collections yet", WHAT],
  mine: ["You have not made a collection yet", WHAT],
  shared: ["No collection is shared with you yet", "Collections that other people share with you appear here."],
};

const noneIn = (scope: string) => NONE[scope] ?? NONE[""]!;
const scopeOf = (state: ListState) => state.filters.scope?.[0] ?? "";

/** Sets of assets that somebody put together (#3360). */
export function CollectionsPage({ currentPath, onNavigate }: PageProps) {
  const [asked, onState] = useTermAddress(currentPath, onNavigate, OLD);
  const list = useCollectionList(asked);
  const { data } = list.query;
  const removed = data?.removed_filters ?? [];
  const state = withoutLost(asked, removed);
  const groups = useFilterGroups("collection").data;
  const views = useListViews("collections", []);
  const owns = usePortalAccess().assets === "own";
  const [making, setMaking] = useState(false);
  const rows = useCollectionRows({ list, toCollection: (id) => `/collections/${encodeURIComponent(id)}`, onNavigate });
  const columns = useMemo(() => [...collectionColumns(list.nameOf), ...termColumns(groups, "collection")], [groups, list.nameOf]);
  const scope = scopeOf(state);
  const [emptyTitle, empty] = noneIn(scope);
  return (
    <AssetsFrame tab="collections" onNavigate={onNavigate}>
      <ListPage
        {...list}
        rows={rows.rows}
        total={rows.total}
        title="Collections"
        within="bar"
        parts={<ScopeSwitch label="Whose collections" state={state} onState={onState} counts={data?.filters.scope ?? []} />}
        partFilter="scope"
        nouns={COLLECTIONS}
        icon={FolderOpen}
        state={state}
        onState={onState}
        startSort={{ key: "updated", dir: "desc" }}
        columns={columns}
        rowOf={rows.rowOf}
        filters={[...collectionFilters(list.choices), ...termFilters(state.filters, groups)]}
        tools={<AttributeTermButton kind="collection" filters={state.filters} onFilters={(f) => onState({ ...state, page: 1, filters: f })} nouns={COLLECTIONS} total={list.total} />}
        searchLabel="Try: reports for the bank"
        pictures
        views={views}
        selection={rows.selection}
        action={owns && scope !== "shared" && <Button type="button" onClick={() => setMaking(true)}>New collection</Button>}
        notes={<>{rows.left}<RemovedFilters removed={removed} onHide={() => onState(state)} /></>}
        emptyTitle={emptyTitle}
        empty={empty}
      />
      {rows.windows}
      {making && <NewCollection onClose={() => setMaking(false)} onMade={(id) => onNavigate(`/collections/${encodeURIComponent(id)}/edit`)} />}
    </AssetsFrame>
  );
}
