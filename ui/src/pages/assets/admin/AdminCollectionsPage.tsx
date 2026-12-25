import { useMemo } from "react";
import { FolderOpen } from "lucide-react";

import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { useCollectionList } from "@/api/portal/hooks/collectionList";
import { termColumns, termFilters, useTermAddress } from "@/components/attributes/termList";
import { ListPage } from "@/components/ui/list";
import { COLLECTIONS } from "../collections/CollectionWindows";
import { collectionColumns, collectionFilters, useCollectionRows } from "../collections/useCollectionRows";
import { RemovedFilters, withoutLost } from "../list/AssetsPage";
import { ownerColumn } from "../list/columns";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { ownerActions, ownersLeft, OwnerSwitch } from "./everyones";

/** Everybody's collections, for an administrator (#3450). */
export function AdminCollectionsPage({ currentPath, onNavigate }: PageProps) {
  const [asked, onState] = useTermAddress(currentPath, onNavigate);
  const list = useCollectionList(asked, "/collections/list?everyone=true");
  const { data } = list.query;
  const removed = data?.removed_filters ?? [];
  const state = withoutLost(asked, removed);
  const groups = useFilterGroups("collection").data;
  const { nameOf } = list;
  const rows = useCollectionRows({
    list, admin: true, onNavigate,
    toCollection: (id) => `/admin/collections/${encodeURIComponent(id)}`,
    more: ownerActions("collections", { state, onState, nameOf, onOwner: (items) => rows.onDo("owner", items) }),
  });
  const columns = useMemo(() => [ownerColumn(nameOf), ...collectionColumns(nameOf).filter((c) => c.id !== "owner"), ...termColumns(groups, "collection")], [groups, nameOf]);
  // Said by the switch already.
  const left = ownersLeft(state);
  const all = collectionFilters(list.choices, true).filter((f) => f.id !== "starred" && !(left && f.id === "owner_state"));
  return (
    <AssetsFrame tab="collections" admin onNavigate={onNavigate}>
      <ListPage
        {...list}
        rows={rows.rows}
        total={rows.total}
        title="Collections of everyone"
        within="bar"
        parts={<OwnerSwitch label="Which collections" state={state} onState={onState} all={data?.all} counts={data?.filters.owner_state} />}
        partFilter="owner_state"
        nouns={COLLECTIONS}
        icon={FolderOpen}
        state={state}
        onState={onState}
        startSort={{ key: "updated", dir: "desc" }}
        columns={columns}
        rowOf={rows.rowOf}
        filters={[...all.filter((f) => f.id === "owner"), ...all.filter((f) => f.id !== "owner"), ...termFilters(state.filters, groups)]}
        searchLabel="Search all collections"
        pictures
        selection={rows.selection}
        notes={<>{rows.left}<RemovedFilters removed={removed} onHide={() => onState(state)} /></>}
        emptyTitle={left ? "No collection has an owner who left" : "No collections yet"}
        empty={left ? "When someone leaves, their collections are listed here until they get a new owner." : "A collection groups related assets. Collections that people make appear here."}
      />
      {rows.windows}
    </AssetsFrame>
  );
}
