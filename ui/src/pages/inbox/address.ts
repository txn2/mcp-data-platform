import { useMemo, useRef } from "react";

import { inBase } from "@/lib/inApp";
import { EMPTY_LIST, fromAddress, toAddress, type ListState } from "@/lib/list";

export type InboxTab = "waiting" | "work" | "recent" | "general" | "notifications";
export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

const INBOX = "/feedback";
/** The parts of the Inbox, as its tabs name them. */
export const INBOX_TABS: { id: InboxTab; label: string }[] = [
  { id: "waiting", label: "Waiting for you" },
  { id: "work", label: "My work" },
  { id: "recent", label: "Recent" },
  { id: "general", label: "General" },
  { id: "notifications", label: "Notifications" },
];
const THREAD = "thread";

export interface InboxAddress {
  tab: InboxTab;
  /** The conversation that is open beside the list. */
  conversation: string;
  /** The row of "Waiting for you" that a link leads to. */
  open: string;
  state: ListState;
}

const isTab = (name: string): name is InboxTab => INBOX_TABS.some((t) => t.id === name);
/** `#thread-<id>` is how every email sent so far names a conversation. */
const threadOf = (hash: string) => /^thread-([A-Za-z0-9_-]+)$/.exec(hash)?.[1] ?? "";

/** What of the Inbox the reader has: conversations with the Feedback area, their work items as a person of the organization. */
export interface InboxAccess {
  talks: boolean;
  work: boolean;
}

export function hasTab(tab: InboxTab, { talks, work }: InboxAccess): boolean {
  if (tab === "work") return work;
  return talks || (tab !== "recent" && tab !== "general");
}

/** Reads the address. A tab the reader does not have opens the first one. */
export function readInbox(path: string, may: InboxAccess): InboxAddress {
  const url = new URL(path, window.location.origin);
  const hash = url.hash.slice(1);
  const tab = isTab(hash) && hasTab(hash, may) ? hash : "waiting";
  const conversation = may.talks ? url.searchParams.get(THREAD) || threadOf(hash) : "";
  return { tab, conversation, open: url.searchParams.get("open") ?? "", state: fromAddress(url.search) };
}

export const inboxTabPath = (tab: InboxTab) => `${INBOX}#${tab}`;

function write(tab: InboxTab, state: ListState, conversation: string): string {
  return INBOX + toAddress(state, conversation && `${THREAD}=${encodeURIComponent(conversation)}`) + `#${tab}`;
}

/** Which part of the Inbox the address shows, and changing it. */
export function useInboxAddress(currentPath: string, navigate: Navigate, { talks, work }: InboxAccess) {
  const at = useMemo(() => readInbox(currentPath, { talks, work }), [currentPath, talks, work]);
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
