import { useState } from "react";

import { contentTypeIcon } from "@/components/ContentTypeBadge";
import { TileImg } from "@/components/thumbnail/TileImg";
import { assetThumbnailSrc } from "@/lib/thumbnailSupport";
import { cn } from "@/lib/utils";
import { useResolvedDark } from "@/stores/theme";

type Pictured = Parameters<typeof assetThumbnailSrc>[0] & { content_type: string };

/**
 * A document's picture. Its place is taken before it loads, and stays when
 * there is none, so nothing moves.
 */
export function AssetThumb({ asset, className }: { asset: Pictured; className?: string }) {
  const src = assetThumbnailSrc(asset, useResolvedDark());
  const [broken, setBroken] = useState<string | null>(null);
  const Icon = contentTypeIcon(asset.content_type);
  const lost = () => setBroken(src ?? null);
  return (
    <span className={cn("grid aspect-4/3 w-full place-items-center overflow-hidden bg-muted", className)}>
      {src && broken !== src
        ? <TileImg src={src} alt="" className="size-full object-cover object-top" onError={lost} onLoadFailed={lost} />
        : <Icon aria-hidden className="size-8 text-muted-foreground" />}
    </span>
  );
}
