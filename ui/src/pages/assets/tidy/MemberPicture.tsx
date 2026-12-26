import { useState } from "react";
import { File } from "lucide-react";

import type { GroupMember } from "@/api/portal/hooks/duplicateGroups";
import { TileImg } from "@/components/thumbnail/TileImg";
import { ASSET_THUMBNAIL_BASE } from "@/lib/thumbnailSupport";
import { useResolvedDark } from "@/stores/theme";

/**
 * The small picture of an asset that looks like others. A group does not say
 * which pictures an asset has, so the dark one is asked for first on a dark
 * page, then the light one. Its place is kept when there is none.
 */
export function MemberPicture({ member: { id, version } }: { member: GroupMember }) {
  const dark = useResolvedDark();
  const [lost, setLost] = useState<string[]>([]);
  const at = `${ASSET_THUMBNAIL_BASE}/${encodeURIComponent(id)}/thumbnail`;
  const src = [...(dark ? [`${at}?variant=dark&c=${version}`] : []), `${at}?c=${version}`].find((s) => !lost.includes(s));
  const next = () => { if (src) setLost((all) => (all.includes(src) ? all : [...all, src])); };
  return (
    <span className="grid h-10.5 w-14 shrink-0 place-items-center overflow-hidden rounded-sm border bg-muted">
      {src ? <TileImg key={src} src={src} alt="" className="size-full object-cover object-top" onError={next} onLoadFailed={next} /> : <File aria-hidden className="size-5 text-muted-foreground" />}
    </span>
  );
}
