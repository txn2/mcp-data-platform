import { useRef } from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { ArrowLeft, PanelLeft, X } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import { useOpenedFrom } from "@/lib/openedFrom";
import { cn } from "@/lib/utils";

const BODY = "grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)] content-start gap-2.5 overflow-y-auto px-2 pb-4";
const HEAD = "flex min-h-12 items-center gap-1.5 py-2 pr-2 pl-3.5";

/** The panel as a column of the frame, for a screen with room for it. */
export function DockedPanel({ title, onHide, children }: { title: string; onHide: () => void; children: React.ReactNode }) {
  return (
    <aside aria-label={title} className="flex min-h-0 min-w-0 flex-col border-r bg-card">
      <div className={HEAD}>
        <h2 className="min-w-0 flex-1 text-base font-semibold wrap-anywhere">{title}</h2>
        <IconButton label={`Hide ${title}`} onClick={onHide}><PanelLeft /></IconButton>
      </div>
      <div className={BODY}>{children}</div>
    </aside>
  );
}

/**
 * The panel over the page: beside the bar, or from below on a phone. Escape, a
 * press outside and the corner close it, and the cursor goes back to what
 * opened it.
 */
export function FloatingPanel({ title, wide, bare, onClose, onBack, children }: {
  title: string | null;
  wide?: boolean;
  /** The bar shows only icons, so the panel starts further left. */
  bare: boolean;
  onClose: () => void;
  /** On a phone, back to the panel this was opened from. */
  onBack?: () => void;
  children: React.ReactNode;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  const opened = useOpenedFrom();
  return (
    <DialogPrimitive.Root open={title !== null} onOpenChange={(next) => { if (!next) onClose(); }}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-40 bg-scrim md:top-12" />
        <DialogPrimitive.Content
          aria-describedby={undefined}
          onOpenAutoFocus={(e) => { e.preventDefault(); opened.remember(); heading.current?.focus(); }}
          onCloseAutoFocus={(e) => { e.preventDefault(); opened.goBack(); }}
          className={cn(
            "fixed z-50 flex flex-col bg-card shadow-lg outline-none",
            "max-md:inset-x-0 max-md:bottom-0 max-md:h-[88dvh] max-md:rounded-t-xl max-md:pb-[env(safe-area-inset-bottom)]",
            "md:top-12 md:bottom-0 md:border-r",
            wide ? "md:w-90" : "md:w-75",
            bare ? "md:left-13" : "md:left-21",
          )}
        >
          <div className={HEAD}>
            {onBack && <IconButton label="All sections" onClick={onBack}><ArrowLeft /></IconButton>}
            <DialogPrimitive.Title ref={heading} tabIndex={-1} className="min-w-0 flex-1 text-base font-semibold wrap-anywhere outline-none">{title}</DialogPrimitive.Title>
            <IconButton label="Close" onClick={onClose}><X /></IconButton>
          </div>
          <div className={BODY}>{children}</div>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
