import type { ReactNode } from "react";
import { ArrowLeft, X } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import type { PanelSheetState } from "@/components/layout/PageArea";
import { cn } from "@/lib/utils";
import { useLeave } from "./draftGuard";
import { SheetSizeButton } from "./SheetControls";

/** What the panel around a view gives it: its size on a narrow screen, and the way to close it. */
export interface PanelFrame {
  sheet?: PanelSheetState | null;
  onClose?: () => void;
}

/** The first row of every view of the panel: the way back, what it is, and what can be done. Leaving asks before losing what was typed. */
export function ThreadHead({ title, onBack, children, sheet, onClose }: PanelFrame & { title: ReactNode; onBack?: () => void; children?: ReactNode }) {
  const leave = useLeave();
  return (
    <div className={cn("flex min-h-13 flex-none items-center gap-1 border-b px-3 py-1.5 md:px-4", onBack && "pl-1 md:pl-2")} data-testid="thread-head">
      {onBack && <IconButton label="Back to the list" onClick={() => leave(onBack)}><ArrowLeft aria-hidden /></IconButton>}
      <h2 tabIndex={-1} data-panel-title className="min-w-0 flex-1 truncate font-semibold outline-none">{title}</h2>
      {children}
      {/* A conversation's own row has no room for it. The handle above does the same. */}
      {sheet && !onBack && <SheetSizeButton sheet={sheet} />}
      {onClose && <IconButton label="Close feedback" onClick={() => leave(onClose)}><X aria-hidden /></IconButton>}
    </div>
  );
}
