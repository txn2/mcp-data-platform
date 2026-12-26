import { useMemo } from "react";
import { Boxes } from "lucide-react";

import { useAssetList } from "@/api/portal/hooks/assetList";
import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { termColumns, termFilters, useTermAddress } from "@/components/attributes/termList";
import { ListPage } from "@/components/ui/list";
import { When } from "@/components/ui/values";
import { RemovedFilters, withoutLost } from "../list/AssetsPage";
import { assetColumns, assetFilters, ownerColumn, OwnerWords } from "../list/columns";
import { ASSETS } from "../list/doing";
import { StatusOf, useAssetRows } from "../list/useAssetRows";
import { AssetsFrame, type PageProps } from "../parts/AssetsFrame";
import { kindWord } from "../parts/words";
import { ownerActions, ownersLeft, OwnerSwitch } from "./everyones";

const PATH = "/assets/list?everyone=true";
const FIRST = ["owner", "kind", "status", "access", "tag", "project", "collection", "verified"];

/** Everybody's assets, for an administrator (#3449). */
export function AdminAssetsPage({ currentPath, onNavigate }: PageProps) {
  const [asked, onState, open] = useTermAddress(currentPath, onNavigate);
  const list = useAssetList(asked, PATH);
  const { data } = list.query;
  const removed = data?.removed_filters ?? [];
  const state = withoutLost(asked, removed);
  const groups = useFilterGroups("asset").data;
  const { nameOf } = list;
  const rows = useAssetRows({
    list, state, open, path: PATH, admin: true, onNavigate,
    toAsset: (a) => `/admin/assets/${encodeURIComponent(a.id)}`,
    more: ownerActions("assets", { state, onState, nameOf, onOwner: (items) => rows.onDo("owner", items) }),
    factsOf: (a) => [<OwnerWords key="owner" row={a} nameOf={nameOf} />, kindWord(a.kind_label), ...(a.status ? [<StatusOf key="status" asset={a} />] : []), <When key="at" at={a.updated_at} />],
  });
  const columns = useMemo(() => {
    const c = assetColumns(nameOf);
    return [ownerColumn(nameOf), c.kind!, c.status!, c.updated!, c.access!, c.size!, { ...c.tags!, hidden: true }, c.project!, c.collections!, c.created!, ...termColumns(groups, "asset")];
  }, [groups, nameOf]);
  // Said by the switch already.
  const left = ownersLeft(state);
  const all = assetFilters(list.choices, { known: data !== undefined, admin: true }).filter((f) => f.id !== "starred" && !(left && f.id === "owner_state"));
  const filters = [...FIRST.flatMap((id) => all.filter((f) => f.id === id)), ...all.filter((f) => !FIRST.includes(f.id)), ...termFilters(state.filters, groups)];
  return (
    <AssetsFrame tab="assets" admin onNavigate={onNavigate}>
      <ListPage
        {...list}
        rows={rows.rows}
        total={rows.total}
        title="Assets of everyone"
        within="bar"
        parts={<OwnerSwitch label="Which assets" state={state} onState={onState} all={data?.all} counts={data?.filters.owner_state} />}
        partFilter="owner_state"
        nouns={ASSETS}
        icon={Boxes}
        state={state}
        onState={onState}
        startSort={{ key: "updated", dir: "desc" }}
        columns={columns}
        rowOf={rows.rowOf}
        open={open.id}
        filters={filters}
        searchLabel="Search all assets"
        pictures
        selection={rows.selection}
        notes={<>{rows.left}<RemovedFilters removed={removed} onHide={() => onState(state)} /></>}
        emptyTitle={left ? "No asset has an owner who left" : "No assets yet"}
        empty={left ? "When someone leaves, their assets are listed here until they get a new owner." : "Assets that people save with their assistants appear here."}
      />
      {rows.windows}
    </AssetsFrame>
  );
}
