import { useAllPlaced, useCollectionPage } from "@/api/portal/hooks/collectionList";
import type { PageProps } from "../parts/AssetsFrame";
import { AssetPage } from "./AssetPage";

/** An asset opened from a collection, with the ways to the ones before and after it there. */
export function AssetInCollection({ collection, id, admin = false, currentPath, onNavigate }: PageProps & { collection: string; id: string; admin?: boolean }) {
  const name = useCollectionPage(collection).data?.name ?? "the collection";
  // What the reader cannot open has no page to go to.
  const all = (useAllPlaced(collection).data ?? []).filter((p) => p.asset).map((p) => p.asset_id);
  const path = `${admin ? "/admin" : ""}/collections/${encodeURIComponent(collection)}`;
  const at = all.indexOf(id);
  const steps = at < 0 || all.length < 2 ? undefined : { at, total: all.length, onStep: (by: 1 | -1) => onNavigate(`${path}/assets/${encodeURIComponent(all[at + by]!)}`, { replace: true }) };
  return <AssetPage key={id} id={id} admin={admin} within={{ name, path, steps }} currentPath={currentPath} onNavigate={onNavigate} />;
}
