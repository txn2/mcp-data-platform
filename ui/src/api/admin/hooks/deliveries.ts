import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { BulkResult } from "@/api/changes";
import { useListItem, useServerList, type ListPlace } from "@/api/list";
import type { ListState } from "@/lib/list";
import type { OpenRow } from "@/lib/useListAddress";
import { apiFetch } from "../client";

// What became of every email and every message to a channel (#3440).

export type DeliveryStatus = "failed" | "pending" | "sending" | "sent";

export interface Delivery {
  id: string;
  subject: string;
  kind: string;
  kind_name: string;
  status: DeliveryStatus;
  /** The person's address. Missing for a message to a channel's service. */
  to?: string;
  /** The person has an Inbox here. */
  has_account: boolean;
  /** The address it went to, where the person chose another one for their email. */
  sent_to?: string;
  channel?: string;
  /** Who caused it. */
  from?: string;
  /** It goes out in a daily summary. */
  digest?: boolean;
  tries: number;
  /** Of the last failure. A message that waits has them after a try that failed. */
  reason?: string;
  reason_name?: string;
  error?: string;
  can_resend: boolean;
  why_not?: string;
  /** How many of the same alert were left out before this one. */
  repeats?: number;
  created_at: string;
  /** When a waiting message is tried, or goes out. */
  next_at?: string;
  sent_at?: string;
  resent_at?: string;
}

export interface DeliveryPage extends Delivery {
  about?: { kind: string; id: string; name: string; gone?: boolean };
  place: ListPlace;
}

export interface DeliveryReason {
  value: string;
  name: string;
  /** What to do about it. */
  help?: string;
  /** The place that helps. */
  where?: "email" | "channels" | "person";
  count: number;
  first_at: string;
  newest_at: string;
}

export interface DeliveriesAnswer {
  capped?: boolean;
  /** The failures of the whole history, the most frequent reason first. */
  reasons: DeliveryReason[];
  mail_server: "ready" | "off" | "none";
  kept_days_people: number;
  kept_days_channels: number;
  most_tries: number;
}

const DELIVERIES = ["deliveries"] as const;
const PATH = "/notifications";

export const useDeliveries = (state: ListState) => useServerList<Delivery, DeliveriesAnswer>({ queryKey: DELIVERIES, path: `${PATH}/list`, state, admin: true, people: ["to"], grows: true });

export const useDelivery = (state: ListState, open: OpenRow, list: { rows: Delivery[]; total: number; perPage?: number; load?: string }) =>
  useListItem<DeliveryPage, Delivery>({ queryKey: DELIVERIES, path: PATH, under: "/page", admin: true, state, open, list });

/** What became of messages that were sent again together. */
export interface Batch {
  batch: string;
  resent_at: string;
  total: number;
  sending: number;
  /** Not tried yet, or tried without success: `retrying` are those of them that failed. */
  waiting: number;
  retrying: number;
  sent: number;
  failed: number;
}

const SOON = 3_000;

export const useBatch = (batch: string | undefined) =>
  useQuery({
    queryKey: [...DELIVERIES, "batch", batch],
    queryFn: () => apiFetch<Batch>(`/notification-batches/${encodeURIComponent(batch!)}`),
    enabled: batch !== undefined,
    refetchInterval: ({ state: { data } }) => (data && data.sending + data.waiting > 0 ? SOON : false),
  });

/** Sends failed messages again: some, or all with one reason. */
export function useSendAgain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { ids: string[] } | { reason: string }) => apiFetch<BulkResult & { batch?: string }>(`${PATH}/resend`, { method: "POST", body: JSON.stringify(body) }),
    onSettled: () => Promise.all([qc.invalidateQueries({ queryKey: DELIVERIES }), qc.invalidateQueries({ queryKey: ["dashboard", "attention"] })]),
  });
}
