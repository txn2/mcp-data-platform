import { useState } from "react";

import type { FileRow } from "@/api/portal/hooks/resourceList";
import { contentTypeIcon } from "@/components/ContentTypeBadge";
import { TileImg } from "@/components/thumbnail/TileImg";
import { cn } from "@/lib/utils";
import { useResolvedDark } from "@/stores/theme";

type Pictured = Pick<FileRow, "id" | "content_type" | "updated_at" | "has_thumbnail" | "has_dark_thumbnail">;

function pictureOf(file: Pictured, dark: boolean): string | undefined {
  if (!file.has_thumbnail) return undefined;
  const asked = new URLSearchParams({ v: file.updated_at, ...(dark && file.has_dark_thumbnail && { variant: "dark" }) });
  return `/api/v1/resources/${encodeURIComponent(file.id)}/thumbnail?${asked}`;
}

/** A file's picture. Its place is taken before it loads, and stays when there is none, so nothing moves. */
export function FileThumb({ file, small, className }: { file: Pictured; small?: boolean; className?: string }) {
  const src = pictureOf(file, useResolvedDark());
  const [broken, setBroken] = useState<string>();
  const Icon = contentTypeIcon(file.content_type);
  const lost = () => setBroken(src);
  return (
    <span className={cn("grid place-items-center overflow-hidden bg-muted text-muted-foreground", small ? "size-9 rounded-sm" : "aspect-4/3 w-full", className)}>
      {src && broken !== src
        ? <TileImg src={src} alt="" className="size-full object-cover object-top" onError={lost} onLoadFailed={lost} />
        : <Icon aria-hidden className={small ? "size-4.5" : "size-8"} />}
    </span>
  );
}
