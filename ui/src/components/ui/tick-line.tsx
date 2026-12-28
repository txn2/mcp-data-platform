import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

/** A box to tick with its words beside it, in effect at once. In a form it is a CheckField. */
export function TickLine({ label, note, checked, disabled, onTurn, className }: { label: string; note?: ReactNode; checked: boolean; disabled?: boolean; onTurn?: (on: boolean) => void; className?: string }) {
  return (
    <label className={cn("flex cursor-pointer items-center gap-2 max-md:min-h-11", className, disabled && "cursor-default text-muted-foreground")}>
      <input type="checkbox" className="size-4 shrink-0 accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring" checked={checked} disabled={disabled} onChange={(e) => onTurn?.(e.target.checked)} />
      <span className="min-w-0 flex-1 wrap-anywhere">{label}</span>
      {note && <span className="text-xs text-muted-foreground">{note}</span>}
    </label>
  );
}
