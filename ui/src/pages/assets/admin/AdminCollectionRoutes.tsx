import { lazyPage } from "@/components/layout/lazyPage";
import { CollectionPage } from "../collections/CollectionPage";
import type { PageProps } from "../parts/AssetsFrame";
import { AdminCollectionsPage } from "./AdminCollectionsPage";

const AssetInCollection = lazyPage(() => import("../page/AssetInCollection").then((m) => ({ default: m.AssetInCollection })));
const CollectionEditor = lazyPage(() => import("../collections/editor/CollectionEditor").then((m) => ({ default: m.CollectionEditor })));

/** The collections of everybody: the list, one, its editor, and an asset inside it. */
export function AdminCollectionRoutes({ route, currentPath, onNavigate }: PageProps & { route: string }) {
  const [id, what, asset] = route.split("/").slice(3).map(decodeURIComponent);
  if (!id) return <AdminCollectionsPage currentPath={currentPath} onNavigate={onNavigate} />;
  if (what === "edit") return <CollectionEditor key={id} id={id} path="/admin/collections" onNavigate={onNavigate} />;
  if (what === "assets" && asset) return <AssetInCollection key={asset} admin collection={id} id={asset} currentPath={currentPath} onNavigate={onNavigate} />;
  return <CollectionPage id={id} admin onNavigate={onNavigate} />;
}
