import { conversationIn, INBOX } from "@/lib/inboxAddress";
import { inApp } from "@/lib/inApp";

/**
 * What an address of the portal names: its page with the row that is open in it.
 * The Inbox is a list of everything, so there it is the conversation or the row
 * alone, and "" while nothing is open. A comment on an item is on the item's page.
 */
function named(address: string): string {
  const url = new URL(inApp(address), window.location.origin);
  const row = url.searchParams.get("open") ?? "";
  if (url.pathname !== INBOX) return `${url.pathname} ${row}`;
  const one = conversationIn(url) || row;
  return one && `${INBOX} ${one}`;
}

/** Whether somebody looks at what `path` leads to, in this tab. */
export function isInFront(path: string): boolean {
  if (document.visibilityState !== "visible" || !document.hasFocus()) return false;
  const { pathname, search, hash } = window.location;
  const item = named(path);
  return item !== "" && item === named(pathname + search + hash);
}
