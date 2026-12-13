import { useEffect } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";
import { refreshWaiting } from "./waiting";

// --- Email notification preferences (#631, #2906) ---

export type NotificationMode = "off" | "immediate" | "daily";

/** The categories a person chooses email for, in the order Settings lists them (#2906). */
export const EMAIL_CATEGORIES = [
  "share",
  "comment",
  "mention",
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
  received_at: string;
  /** Not yet read in the portal (#2512). */
  unread: boolean;
}

export interface NotificationHistory {
  data: NotificationItem[];
  total: number;
  page: number;
  per_page: number;
  /** How long the Inbox keeps a notification; zero when the server reported none. */
  retention_days: number;
}

export interface NotificationHistoryQuery {
  category?: string;
  /** Only the notifications not yet read in the portal (#2512). */
  unread?: boolean;
  page?: number;
  per_page?: number;
}

// useMyNotifications reads the caller's own notification history. The endpoint
// is self-scoped server-side: there is no recipient parameter to pass.
export function useMyNotifications(query: NotificationHistoryQuery = {}) {
  const params = new URLSearchParams();
  if (query.category) params.set("category", query.category);
  if (query.unread) params.set("unread", "true");
  if (query.page && query.page > 1) params.set("page", String(query.page));
  if (query.per_page) params.set("per_page", String(query.per_page));
  const qs = params.toString();

  return useQuery({
    queryKey: ["my-notifications", query],
    queryFn: () => apiFetch<NotificationHistory>(`/notifications${qs ? `?${qs}` : ""}`),
  });
}

// useUnreadNotificationCount is how many of the caller's notifications they
// have not read in the portal (#2512). It is what tells a person someone
// replied or mentioned them when no email reaches them.
export function useUnreadNotificationCount() {
  return useQuery({
    queryKey: ["my-notifications", "unread-count"],
    queryFn: () => apiFetch<{ unread: number }>("/notifications/unread-count"),
    refetchInterval: 60_000,
  });
}

// useMarkNotificationsRead marks the caller's notifications read: the ids
// given, or every one when none are.
export function useMarkNotificationsRead() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (ids: number[] = []) =>
      apiFetch<{ marked: number }>("/notifications/read", {
        method: "POST",
        body: JSON.stringify({ ids }),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["my-notifications"] });
      // A mention read leaves Waiting on you (#2907).
      refreshWaiting(qc);
    },
  });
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
