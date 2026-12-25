import { useEffect, useRef } from "react";
import type { LucideIcon } from "lucide-react";
import { Marked } from "@/components/patterns/Marked";
import { cn } from "@/lib/utils";
import { WaitingCount } from "./NavMark";
import type { NavBadge } from "./useNavBadges";

export const ROW = "flex min-h-8 w-full min-w-0 cursor-pointer items-center gap-2 rounded-md scroll-my-4 px-1.5 py-1.5 text-left outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring max-md:min-h-12";

/** One line of a panel: where it goes, and what is there. */
export function PanelRow({ icon: Icon, label, detail, find = "", badge, here, strong, onClick }: {
  icon?: LucideIcon;
  label: string;
  detail?: string;
  /** What was typed to find it, marked in the label. */
  find?: string;
  badge?: NavBadge;
  here?: boolean;
  strong?: boolean;
  onClick: () => void;
}) {
  const row = useRef<HTMLButtonElement>(null);
  // The panel is longer than most screens: it shows where the person is.
  useEffect(() => {
    if (here) row.current?.scrollIntoView?.({ block: "nearest" });
  }, [here]);
  return (
    <button ref={row} type="button" className={cn(ROW, here && "bg-selected font-medium text-link")} aria-current={here ? "page" : undefined} onClick={onClick}>
      {Icon && <Icon aria-hidden className={cn("size-4 shrink-0", !here && "text-muted-foreground")} />}
      <span className="min-w-0 flex-1">
        <span className={cn("line-clamp-2 wrap-anywhere", strong && "font-medium")}><Marked text={label} find={find} /></span>
        {detail && <span className="block text-xs font-normal text-muted-foreground">{detail}</span>}
      </span>
      <WaitingCount badge={badge} />
      {badge && badge.count > 0 && <span className="sr-only">, {badge.label}</span>}
    </button>
  );
}

export function PanelGroup({ label, children }: { label?: string; children: React.ReactNode }) {
  return (
    <div role="group" aria-label={label} className="grid grid-cols-[minmax(0,1fr)] gap-px">
      {label && <h3 className="px-1.5 pt-1.5 pb-0.5 text-xs font-semibold text-muted-foreground">{label}</h3>}
      {children}
    </div>
  );
}
