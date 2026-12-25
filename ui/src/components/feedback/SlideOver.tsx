import { useRef, type ReactNode } from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { ToastPlace } from "@/components/ui/sheet";
import { DialogOverlay } from "@/components/ui/dialog";
import { useDraftGuard } from "./draftGuard";

/**
 * SlideOver is a panel at the right of the page for one conversation, or for
 * writing a new one. A press on the page beside it does nothing, and closing
 * it asks before losing what was typed (#2468).
 */
export function SlideOver({ title = "Feedback", onClose, children }: { /** For a screen reader. */ title?: string; onClose: () => void; children: ReactNode }) {
  const panel = useRef<HTMLDivElement>(null);
  const drafts = useDraftGuard();
  const start = (e: Event) => {
    e.preventDefault();
    (panel.current?.querySelector<HTMLElement>("textarea") ?? panel.current)?.focus();
  };
  return (
    <DialogPrimitive.Root open onOpenChange={(open) => !open && drafts.leave(onClose)}>
      <DialogPrimitive.Portal>
        <DialogOverlay />
        <DialogPrimitive.Content
          ref={panel}
          aria-describedby={undefined}
          onOpenAutoFocus={start}
          onInteractOutside={(e) => e.preventDefault()}
          className="fixed inset-y-0 right-0 z-50 flex w-full max-w-md flex-col border-l bg-card shadow-lg outline-none"
        >
          <DialogPrimitive.Title className="sr-only">{title}</DialogPrimitive.Title>
          {drafts.guard(children)}
          <ToastPlace />
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}
