import type { LucideIcon } from "lucide-react";

import { Sheet } from "@/components/ui/sheet";

/**
 * A panel from the right with the whole of one row, over the list it came from.
 * Its title, its way out and its buttons stay in view while the rest scrolls,
 * and closing it goes back to the row.
 */
export function DrawerShell({
  title,
  icon,
  onClose,
  footer,
  busy = false,
  readOnly = false,
  className,
  children,
}: {
  title: string;
  icon?: LucideIcon;
  onClose: () => void;
  /** What the drawer leads to, in view below what scrolls. */
  footer?: React.ReactNode;
  /** Its own work is still going, so it cannot be closed. */
  busy?: boolean;
  /** Nothing can be typed in it, so a press on the dimmed page closes it. Without this that press does nothing, so nothing typed is lost to it. */
  readOnly?: boolean;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <Sheet open kind="side" modal wide icon={icon} onClose={onClose} title={title} startAt="title" busy={busy} dirty={readOnly ? false : undefined} footer={footer && <div className="w-full min-w-0">{footer}</div>} className={className}>
      {children}
    </Sheet>
  );
}
