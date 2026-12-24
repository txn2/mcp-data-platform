import type { LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";
import type { NavBadge } from "./useNavBadges";

const figure = (n: number) => (n > 999 ? "999+" : String(n));

/** How many wait in a section. The words for it are in the name of what holds it. */
export function WaitingCount({ badge, className }: { badge?: NavBadge; className?: string }) {
  if (!badge || badge.count <= 0) return null;
  return (
    <span aria-hidden className={cn("min-w-4 shrink-0 rounded-lg bg-primary px-1 text-center text-[length:11px] leading-4 font-semibold text-primary-foreground", className)}>
      {figure(badge.count)}
    </span>
  );
}

/** "Inbox, 3 items need you" */
export const spoken = (label: string, badge?: NavBadge) => (badge && badge.count > 0 ? `${label}, ${badge.label}` : label);

/** One entry of the bar: an icon, its name under it, and how many wait there. */
export function BarButton({ icon: Icon, label, badge, on, bare, phone, className, ...props }: {
  icon: LucideIcon;
  label: string;
  badge?: NavBadge;
  /** The section the reader is in, or the panel this opened. */
  on?: boolean;
  /** Only the icon: the name is then in the hint. */
  bare?: boolean;
  phone?: boolean;
} & React.ComponentProps<"button">) {
  const name = spoken(label, badge);
  return (
    <button
      type="button"
      title={phone ? undefined : name}
      className={cn(
        "grid w-full min-w-0 cursor-pointer justify-items-center gap-0.5 rounded-md text-xs leading-4 -tracking-[0.15px] outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring",
        phone ? "min-h-12 py-1.25" : bare ? "py-2.25" : "py-1.5",
        on ? "bg-selected text-link" : "text-muted-foreground hover:bg-accent hover:text-foreground",
        className,
      )}
      {...props}
    >
      <span className="relative grid">
        <Icon aria-hidden className="size-4.5" />
        <WaitingCount badge={badge} className={cn("absolute -top-1.5", bare ? "-right-2.5 text-[length:10px]" : "left-2.5")} />
      </span>
      {!bare && <span className="line-clamp-2 max-w-full px-px text-center">{label}</span>}
      {(bare || name !== label) && <span className="sr-only">{bare ? name : name.slice(label.length)}</span>}
    </button>
  );
}
