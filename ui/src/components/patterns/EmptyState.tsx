import type { LucideIcon } from "lucide-react";

import { cn } from "@/lib/utils";

/**
 * "There is nothing here", with the button that changes it when there is one.
 * New pages use Say (components/ui/say), which has a title and says what
 * belongs in the empty place.
 */
export function EmptyState({ icon: Icon, action, className, children, ...props }: React.ComponentProps<"div"> & { icon?: LucideIcon; action?: React.ReactNode }) {
  return (
    <div className={cn("flex max-w-155 items-start gap-3.5 py-5.5 text-sm", className)} {...props}>
      {Icon && <Icon aria-hidden className="mt-0.5 size-6.5 shrink-0 text-muted-foreground" />}
      <div className="grid min-w-0 flex-1 justify-items-start gap-3 text-soft-foreground wrap-anywhere">
        <div>{children}</div>
        {action}
      </div>
    </div>
  );
}
