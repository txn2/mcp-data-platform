import { ChartColumnBig, Database, Globe, Rss, Zap } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import type { ApplicationPartKind } from "@/api/portal/hooks/applications";
import { cn } from "@/lib/utils";

/** Each kind's icon, the same on the card and in the dialog. */
const PART_TILE: Record<ApplicationPartKind, LucideIcon> = {
  script: Zap,
  asset: ChartColumnBig,
  source: Rss,
  schema: Database,
  site: Globe,
};

export function PartTile({ kind, muted = false, size = 36 }: { kind: ApplicationPartKind; muted?: boolean; size?: number }) {
  const Icon = PART_TILE[kind];
  return (
    <span
      aria-hidden="true"
      style={{ width: size, height: size }}
      className={cn(
        "flex shrink-0 items-center justify-center rounded-md",
        muted ? "bg-muted text-muted-foreground" : "bg-selected text-link",
      )}
    >
      <Icon className="size-[18px]" />
    </span>
  );
}

