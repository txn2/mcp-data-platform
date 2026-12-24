import { useRef } from "react";

/**
 * Where the cursor was when a dialog opened, and the way back to it. Radix goes
 * back only to a trigger of its own, and the portal opens dialogs from ordinary
 * buttons and from menus, whose items are gone by the time the dialog closes:
 * then it is the menu's button.
 */
export function useOpenedFrom() {
  const from = useRef<HTMLElement | null>(null);
  return {
    remember() {
      const el = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      const menu = el?.closest('[role="menu"]')?.getAttribute("aria-labelledby");
      from.current = menu ? document.getElementById(menu) : el;
    },
    /** `closing` is what closes, for a part that is still on the page when it asks. */
    goBack(closing?: Element | null) {
      if (from.current?.isConnected && cursorIsFree(closing)) from.current.focus();
    },
  };
}

/**
 * Whether nothing has the cursor since the window closed. What the window led
 * to may have taken it already, as the title of the next page does. A window
 * under the closed one holds the cursor on its frame until it is given a place.
 */
export function cursorIsFree(closing?: Element | null): boolean {
  const at = document.activeElement;
  return !at || at === document.body || Boolean(closing?.contains(at)) || at.matches('[role="dialog"], [role="alertdialog"]');
}
