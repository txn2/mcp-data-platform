import { useSyncExternalStore } from "react";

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

const looksHere = () => document.visibilityState === "visible" && document.hasFocus();

const follow = (changed: () => void) => {
  window.addEventListener("focus", changed);
  window.addEventListener("blur", changed);
  document.addEventListener("visibilitychange", changed);
  return () => {
    window.removeEventListener("focus", changed);
    window.removeEventListener("blur", changed);
    document.removeEventListener("visibilitychange", changed);
  };
};

/** Whether somebody looks at this tab, followed as it changes. */
export const useLooksHere = (): boolean => useSyncExternalStore(follow, looksHere);

/** Whether somebody looks at what `path` leads to, in this tab. */
export function isInFront(path: string): boolean {
  if (!looksHere()) return false;
  const { pathname, search, hash } = window.location;
  const item = named(path);
  return item !== "" && item === named(pathname + search + hash);
}
