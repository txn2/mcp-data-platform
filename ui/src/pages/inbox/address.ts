import { useMemo, useRef } from "react";

import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, fromAddress, toAddress, type ListState } from "@/lib/list";

export type InboxTab = "waiting" | "recent" | "general" | "notifications";
export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const INBOX = "/feedback";
const TABS: readonly string[] = ["waiting", "recent", "general", "notifications"] satisfies InboxTab[];
const THREAD = "thread";

export interface InboxAddress {
  tab: InboxTab;
  /** The conversation that is open beside the list. */
  conversation: string;
  /** The row of "Waiting for you" that a link leads to. */
  open: string;
  state: ListState;
}

const isTab = (name: string): name is InboxTab => TABS.includes(name);
/** `#thread-<id>` is how every email sent so far names a conversation. */
const threadOf = (hash: string) => /^thread-([A-Za-z0-9_-]+)$/.exec(hash)?.[1] ?? "";
const needsFeedback = (tab: InboxTab) => tab === "recent" || tab === "general";

/** Reads the address. `talks` is whether the reader has the Feedback area. */
export function readInbox(path: string, talks: boolean): InboxAddress {
  const url = new URL(path, window.location.origin);
  const hash = url.hash.slice(1);
  const tab = isTab(hash) && (talks || !needsFeedback(hash)) ? hash : "waiting";
  const conversation = talks ? url.searchParams.get(THREAD) || threadOf(hash) : "";
  return { tab, conversation, open: url.searchParams.get("open") ?? "", state: fromAddress(url.search) };
}

function write(tab: InboxTab, state: ListState, conversation: string): string {
  return INBOX + toAddress(state, conversation && `${THREAD}=${encodeURIComponent(conversation)}`) + `#${tab}`;
}

/** Which part of the Inbox the address shows, and changing it. */
export function useInboxAddress(currentPath: string, navigate: Navigate, talks: boolean) {
  const at = useMemo(() => readInbox(currentPath, talks), [currentPath, talks]);
  const { tab, state, conversation } = at;
  // Back closes what was opened from the list. A link from elsewhere has no list behind it.
  const opened = useRef(false);
  if (!conversation) opened.current = false;
  return {
    ...at,
    onTab: (next: InboxTab) => navigate(write(next, EMPTY_LIST, ""), { replace: true }),
    onState: (next: ListState) => navigate(write(tab, next, conversation), { replace: true }),
    hrefOf: (id: string) => inBase(write(tab, state, id)),
    onConversation: (id: string) => {
      navigate(write(tab, state, id), { replace: conversation !== "" });
      opened.current = opened.current || conversation === "";
    },
    onClose: () => {
      if (opened.current) window.history.back();
      else navigate(write(tab, state, ""), { replace: true });
    },
  };
}
