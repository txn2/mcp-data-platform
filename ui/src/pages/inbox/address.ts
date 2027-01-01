import { useMemo, useRef } from "react";

import { conversationIn, INBOX, THREAD } from "@/lib/inboxAddress";
import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, fromAddress, toAddress, type ListState } from "@/lib/list";

export type InboxTab = "waiting" | "recent" | "general" | "notifications" | "timeline";
export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** The parts of the Inbox, as its tabs name them. */
export const INBOX_TABS: { id: InboxTab; label: string }[] = [
  { id: "waiting", label: "Waiting for you" },
  { id: "recent", label: "Recent" },
  { id: "general", label: "General" },
  { id: "notifications", label: "Notifications" },
  { id: "timeline", label: "Timeline" },
];

export interface InboxAddress {
  tab: InboxTab;
  /** The conversation that is open beside the list. */
  conversation: string;
  /** The row of "Waiting for you" that a link leads to. */
  open: string;
  state: ListState;
}

const isTab = (name: string): name is InboxTab => INBOX_TABS.some((t) => t.id === name);

/** Whether the reader has a tab: conversations come with the Feedback area. */
export const hasTab = (tab: InboxTab, talks: boolean): boolean => talks || (tab !== "recent" && tab !== "general");

/** Reads the address. A tab the reader does not have opens the first one. */
export function readInbox(path: string, talks: boolean): InboxAddress {
  const url = new URL(path, window.location.origin);
  const hash = url.hash.slice(1);
  const tab = isTab(hash) && hasTab(hash, talks) ? hash : "waiting";
  const conversation = talks ? conversationIn(url) : "";
  return { tab, conversation, open: url.searchParams.get("open") ?? "", state: fromAddress(url.search) };
}

export const inboxTabPath = (tab: InboxTab) => `${INBOX}#${tab}`;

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
