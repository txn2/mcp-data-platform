import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { resourceFetch } from "@/api/resources/client";
import type { ResourceListResponse } from "@/api/resources/types";
import { apiFetch } from "../client";
import type { WebhookReread, WebhookRereadInput, WebhookSourceDetail } from "../types";
import { sourcePath, useSourcesChanged, WEBHOOKS, type RefusedLine } from "./webhookList";

// One webhook source with its settings, its files, and what reads it (#3494 to
// #3497).

const LOOKS_AGAIN = 30_000;
const FOLLOWS = 3000;

/** A folder of the mailbox is being read again, or will be in a moment. */
export const isRereading = (reread: WebhookReread | null | undefined): boolean => reread?.state === "waiting" || reread?.state === "running";

export const useSourceDetail = (name: string) =>
  useQuery({
    queryKey: [...WEBHOOKS, "detail", name],
    queryFn: () => apiFetch<WebhookSourceDetail>(sourcePath(name)),
    refetchInterval: (q) => (isRereading(q.state.data?.reread) ? FOLLOWS : LOOKS_AGAIN),
  });

/** What one source refused in the last 14 days: the newest 50 for each reason. */
export const useRefusedOf = (source: string) =>
  useQuery({
    queryKey: [...WEBHOOKS, "refused", "of", source],
    queryFn: () => apiFetch<{ items: RefusedLine[]; total: number }>(`/webhooks/refused?${new URLSearchParams({ "f.source": source, per_page: "200" })}`),
    refetchInterval: LOOKS_AGAIN,
  });

/** How many messages a folder holds from a day on, and how many are read at once. */
export const useRereadCount = (name: string, { folder, since }: WebhookRereadInput, enabled: boolean) =>
  useQuery({
    queryKey: [...WEBHOOKS, "reread-count", name, folder, since],
    queryFn: ({ signal }) => apiFetch<{ messages: number; at_once: number }>(`${sourcePath(name)}/reread/count?${new URLSearchParams({ folder, since })}`, { signal }),
    enabled,
    retry: false,
    staleTime: 60_000,
  });

export function useStartReread(name: string) {
  const changed = useSourcesChanged();
  return useMutation({
    mutationFn: (body: WebhookRereadInput) => apiFetch<WebhookReread>(`${sourcePath(name)}/reread`, { method: "POST", body: JSON.stringify(body) }),
    onSettled: () => changed(),
  });
}

export function useStopReread(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<unknown>(`${sourcePath(name)}/reread/stop`, { method: "POST" }),
    onSettled: () => qc.invalidateQueries({ queryKey: [...WEBHOOKS, "detail", name] }),
  });
}

/** One file of the source among the resources, which says in whose library they are. null: the reader finds none. */
export const useSourceFile = (name: string, enabled: boolean) =>
  useQuery({
    queryKey: ["resources", "webhook-file", name],
    queryFn: async () => (await resourceFetch<ResourceListResponse>(`?${new URLSearchParams({ tag: name, path: `webhooks/${name}`, limit: "1" })}`)).resources[0] ?? null,
    enabled,
    staleTime: 5 * 60_000,
  });
