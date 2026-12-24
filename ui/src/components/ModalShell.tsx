import type { ReactNode } from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";

import { Scrolls } from "@/components/ui/scrolls";
import { useOpenedFrom } from "@/lib/openedFrom";
import { cn } from "@/lib/utils";
import {
  modalNaturalClass,
  modalOverlayClass,
  modalPanelClass,
  modalRowClass,
} from "@/lib/modal";

// The frame of the modals that draw their own heading, on pages not yet
// redesigned. A new one uses ui/sheet.
export { modalNaturalClass, modalOverlayClass, modalPanelClass, modalRowClass };

/** The props both shapes share. */
interface CommonProps {
  /**
   * onClose fires on Escape. A click on the backdrop does nothing: a modal
   * holding a form loses what was typed when a stray click closes it, as a
   * click back into the window after copying a value from another tab does
   * (#2468). Its own controls close it.
   */
  onClose: () => void;
  /** width is the Tailwind max-width class, e.g. "max-w-lg". */
  width?: string;
  /** label names the dialog for assistive technology. */
  label?: string;
  /**
   * busy refuses Escape for the span of a mutation the modal has already
   * started, so closing cannot discard the outcome. Pass the same
   * pending flag that disables the submit button.
   */
  busy?: boolean;
  children: ReactNode;
}

interface ShellProps extends CommonProps {
  /**
   * capped bounds the panel at the viewport and lays it out as a column, so
   * `header` and `footer` stay put while only the body scrolls. Without it the
   * panel keeps its natural height and the backdrop scrolls around it.
   */
  capped?: boolean;
  /**
   * header and footer stay fixed while the body scrolls. Omit both and the
   * whole of children scrolls, which is right for a modal that is one block
   * of content.
   */
  header?: ReactNode;
  footer?: ReactNode;
  /** bodyClass adds padding or layout to the scrolling region. */
  bodyClass?: string;
}

/** Both shapes: they differ in the panel, and in whether its middle scrolls. */
function Shell({ onClose, width = "max-w-lg", label, busy = false, capped = false, header, footer, bodyClass, children }: ShellProps) {
  const opened = useOpenedFrom();
  const escape = (e: KeyboardEvent) => {
    e.preventDefault();
    // While text is being composed, Escape is for the list of candidates.
    if (!busy && !e.isComposing) onClose();
  };
  return (
    <DialogPrimitive.Root open>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay data-testid="modal-overlay" className={modalOverlayClass}>
          <div className={modalRowClass}>
            <DialogPrimitive.Content
              aria-label={label}
              aria-labelledby={undefined}
              aria-describedby={undefined}
              data-testid="modal-panel"
              className={cn(capped ? modalPanelClass(width) : modalNaturalClass(width), "outline-none")}
              onOpenAutoFocus={(e) => { e.preventDefault(); opened.remember(); (e.currentTarget as HTMLElement).querySelector<HTMLElement>("[autofocus], input:not([type=hidden]):not(:disabled), textarea")?.focus(); }}
              onCloseAutoFocus={(e) => { e.preventDefault(); opened.goBack(); }}
              onEscapeKeyDown={escape}
              onPointerDownOutside={(e) => e.preventDefault()}
              onInteractOutside={(e) => e.preventDefault()}
            >
              {/* Radix asks for a title of its own; the page draws the heading, and the label names it. */}
              <DialogPrimitive.Title hidden />
              {capped ? (
                <>
                  {header}
                  <Scrolls label="Content" className={cn("min-h-0 flex-1", bodyClass)}>{children}</Scrolls>
                  {footer}
                </>
              ) : children}
            </DialogPrimitive.Content>
          </div>
        </DialogPrimitive.Overlay>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

/**
 * ModalScroll is the backdrop and centering behavior on their own, for a
 * modal whose child already carries its own panel chrome (border, background,
 * padding). The child grows to its natural height and the backdrop scrolls,
 * which needs no cooperation from the child at all -- the point being that
 * such a modal cannot be fixed by capping a panel it does not own.
 *
 * Take this shape only for a modal that is one block of bounded content -- a
 * confirmation, not a detail read whose sections grow with what it is showing.
 * ModalShell below is the other shape: it owns the panel, so it can cap the
 * height and keep a header and footer in place while only the body scrolls.
 */
export function ModalScroll(props: CommonProps) {
  return <Shell {...props} />;
}

/**
 * The frame that keeps a header and a footer in view while the middle scrolls.
 * It holds the cursor while it is open and gives it back when it closes.
 */
export function ModalShell(props: Omit<ShellProps, "capped">) {
  return <Shell {...props} capped />;
}
