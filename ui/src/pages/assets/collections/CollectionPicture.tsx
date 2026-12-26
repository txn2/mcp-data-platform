import { FolderOpen } from "lucide-react";

import type { CollectionRow, FirstAsset } from "@/api/portal/hooks/collectionList";
import { AssetThumb } from "../parts/AssetThumb";

// The list says whether an asset has a picture, not where the picture is kept.
const TAKEN = "taken";
const pictured = ({ has_thumbnail, ...asset }: FirstAsset) => ({
  ...asset,
  current_version: asset.thumbnail_version,
  thumbnail_s3_key: has_thumbnail ? TAKEN : undefined,
  thumbnail_dark_s3_key: has_thumbnail && asset.thumbnail_dark_version > 0 ? TAKEN : undefined,
});

/** The first four assets of a collection, as its picture. */
export function CollectionPicture({ first }: Pick<CollectionRow, "first">) {
  if (first.length === 0) return <FolderOpen />;
  if (first.length === 1) return <AssetThumb asset={pictured(first[0]!)} className="aspect-auto size-full" />;
  return <span className="grid size-full grid-cols-2 grid-rows-2 gap-px bg-border">{first.slice(0, 4).map((a) => <AssetThumb key={a.id} asset={pictured(a)} className="aspect-auto size-full min-h-0 [&>svg]:size-5" />)}</span>;
}
