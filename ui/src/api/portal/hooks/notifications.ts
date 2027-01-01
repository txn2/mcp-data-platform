import { useEffect } from "react";
import { useQuery, useMutation, useQueryClient, type InfiniteData, type QueryClient } from "@tanstack/react-query";
import { toastWithUndo, undoChange, type UndoTicket } from "@/api/changes";
import { useStream } from "@/api/stream";
import type { ListState } from "@/lib/list";
import { plural } from "@/lib/values";
import { apiFetch } from "../client";
import { refreshWaiting } from "./waiting";

// --- Email notification preferences (#631, #2906) ---

export type NotificationMode = "off" | "immediate" | "daily";

/** The categories a person chooses email for, in the order Settings lists them (#2906). */
export const EMAIL_CATEGORIES = [
  "share",
  "comment",
  "mention",
  "chat",
  "assigned",
  "budget",
  "approval",
  "alert",
  "script_run",
  "connection_auth",
  "review_queue",
  "verification",
  "channel",
  "message",
] as const;

export type EmailCategory = (typeof EMAIL_CATEGORIES)[number];

export interface NotificationPrefs {
  /** Each category's mode. Account is not among them: it is always emailed. */
  categories: Record<EmailCategory, NotificationMode>;
  // delivery_available is server-computed and read-only: false when the
  // platform has no SMTP delivery path, so nothing is emailed and every
  // notification still reaches the Inbox (#1099, #2906).
  delivery_available: boolean;
  /** How long the Inbox keeps a notification, whatever is emailed. */
  inbox_retention_days: number;
  /** When the next daily email goes out. */
  daily_at?: string;
}

/** NotificationPrefsUpdate names the categories to change; the rest are left alone. */
export interface NotificationPrefsUpdate {
  categories: Partial<Record<EmailCategory, NotificationMode>>;
}

// --- My notifications, the Inbox's Notifications tab (#1016, #2906) ---

/**
 * NotificationItem is one notification as its recipient sees it in their
 * Inbox: the kind's sentence, who did it, the item and the excerpt the email
 * quotes. It carries no delivery state: a notification reaches the Inbox
 * whatever the person chose for email.
 */
export interface NotificationItem {
  id: number;
  category: string;
  kind: string;
  subject: string;
  item_id?: string;
  item_title?: string;
  actor?: string;
  /** The persona a share was addressed to, when the reader is one of its members. */
  persona?: string;
  /** The automation a message to people came from (#3044). */
  automation?: string;
  excerpt?: string;
  link?: string;
  /** The conversation it is about, for one that opens in the Inbox. */
  thread_id?: string;
  /** The channel a message went to: everyone in it got it. */
  channel?: string;
  received_at: string;
  /** Not yet read in the portal (#2512). */
  unread: boolean;
}

const NOTICES = ["my-notifications"] as const;
export const NOTICES_AT_ONCE = 20;

/** What the reader was told, the newest first. */
export const useNotices = (state: ListState) => useStream<NotificationItem, { /** How long they are kept. 0 is without end. */ retention_days: number }>({ queryKey: NOTICES, path: "/notifications/list", state, perPage: NOTICES_AT_ONCE });

type Read = InfiniteData<{ items: NotificationItem[] }>;

/**
 * Marks one as read, or as not read. It stays where it is until the list is
 * opened again, also when the list shows only what is not read.
 */
export function useMarkNotice() {
  const qc = useQueryClient();
  const put = (id: number, unread: boolean) =>
    qc.setQueriesData<Read>({ queryKey: [...NOTICES, "/notifications/list"] }, (was) => was && { ...was, pages: was.pages.map((p) => ({ ...p, items: p.items.map((n) => (n.id === id ? { ...n, unread } : n)) })) });
  return useMutation({
    mutationFn: ({ id, unread }: { id: number; unread: boolean }) => markNotices([id], unread),
    onMutate: ({ id, unread }) => put(id, unread),
    onError: (_, { id, unread }) => put(id, !unread),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: unreadCountKey });
      // A mention that is read no longer waits (#2907).
      refreshWaiting(qc);
    },
  });
}

/** Marks all of them as read. */
export function useReadAll() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<{ marked: number; undo?: UndoTicket }>("/notifications/read-all", { method: "POST" }),
    onSuccess: ({ marked, undo }) => {
      noticesChanged(qc);
      toastWithUndo(`${plural(marked, "notification")} marked as read`, undo && (() => undoChange(undo)), () => noticesChanged(qc), "Marked as unread");
    },
  });
}

/** How many are not read, for whoever learns that it changed (#3601). */
export const unreadCountKey = [...NOTICES, "unread-count"] as const;

// useUnreadNotificationCount is how many of the caller's notifications they
// have not read in the portal (#2512). It is what tells a person someone
// replied or mentioned them when no email reaches them.
export function useUnreadNotificationCount() {
  return useQuery({
    queryKey: unreadCountKey,
    queryFn: () => apiFetch<{ unread: number }>("/notifications/unread-count"),
    refetchInterval: 60_000,
  });
}

export const markNotices = (ids: number[], unread: boolean) =>
  apiFetch<{ marked: number }>(`/notifications/${unread ? "unread" : "read"}`, { method: "POST", body: JSON.stringify({ ids }) });

/** What marking a notification makes out of date. */
export function noticesChanged(qc: QueryClient) {
  void qc.invalidateQueries({ queryKey: ["my-notifications"] });
  // A mention that is read no longer waits (#2907).
  refreshWaiting(qc);
}

// useMarkReadAbout marks the reader's unread notifications about one item or
// thread read once it has opened (#2906): opening what a notification is
// about, from the Inbox, an email's link or anywhere in the portal, clears
// it. id is undefined until the item has loaded, so an item the reader cannot
// open marks nothing.
export function useMarkReadAbout(id: string | undefined) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!id) return;
    apiFetch<{ marked: number }>("/notifications/read", {
      method: "POST",
      body: JSON.stringify({ item_id: id }),
    })
      .then((res) => {
        if (res.marked > 0) {
          void qc.invalidateQueries({ queryKey: ["my-notifications"] });
          refreshWaiting(qc);
        }
      })
      .catch(() => undefined);
  }, [id, qc]);
}

export function useNotificationPrefs() {
  return useQuery({
    queryKey: ["notification-prefs"],
    queryFn: () => apiFetch<NotificationPrefs>("/notification-prefs"),
  });
}

// useSetNotificationPrefs sends the categories that changed and receives the
// full preference set back; the response seeds the cache so the page reflects
// the stored state without a refetch round-trip.
export function useSetNotificationPrefs() {
  const qc = useQueryClient();
  return useMutation({
    // One change after the other, so the last choice is the one that stays.
    scope: { id: "notification-prefs" },
    mutationFn: (input: NotificationPrefsUpdate) =>
      apiFetch<NotificationPrefs>("/notification-prefs", {
        method: "PUT",
        body: JSON.stringify(input),
      }),
    onSuccess: (data) => {
      qc.setQueryData(["notification-prefs"], data);
    },
  });
}
