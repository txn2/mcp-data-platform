import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { apiFetch } from "../client";
import type { WebhookSource } from "../types";

// The webhook sources with how each one stands, and what they refused (#3490).

export type SourceKind = "http" | "imap" | "postgres" | "form";
export type SourceState = "failing" | "silent" | "receiving" | "off";

/** What a source did not accept, by why. */
export type Outcome =
  | "unauthorized" | "too_large" | "rate_limited" | "buffer_full" | "spool_full" | "write_failed"
  | "sender_gone" | "invalid_body" | "unreadable";

export interface SourceProblem {
  kind: "cannot_read" | "files_not_made" | "all_refused" | "silent_too_long";
  /** What the server wrote down. */
  note?: string;
  count?: number;
  since: string | null;
}

export interface StartedAutomation {
  id: string;
  name: string;
  enabled: boolean;
  environment?: string;
}

export interface ListedSource {
  name: string;
  enabled: boolean;
  state: SourceState;
  /** null when nobody has to act. */
  problem: SourceProblem | null;
  kind: SourceKind;
  /** The mailbox's account, the database with its table or channels, the form's title. Empty for posted requests. */
  what: string;
  connection: string;
  table: string;
  last_event_at: string | null;
  accepted_24h: number;
  refused_24h: number;
  refused_most: { outcome: Outcome; reason: string; count: number; at: string } | null;
  /** 99 of 100 requests of the last day were answered within it. */
  answered_ms: number | null;
  /** 0: nobody is told. */
  silent_after_minutes: number;
  /** The time was chosen for this source, and is not the usual one. */
  silent_own: boolean;
  events: number;
  bytes: number;
  automations: StartedAutomation[];
  form?: { title: string; script_id: string; endpoint: string; gone?: boolean };
  /** The person who has to enter the password. */
  waits_for?: string;
  projects: { id: string; name: string }[];
  created_by?: string;
  created_at: string;
  updated_at: string;
  version: string;
}

export interface SourcePage extends ListedSource {
  /** The rows of a database's outbox that are not events yet. */
  waiting: { rows: number; more: boolean; oldest?: string } | null;
  waiting_error?: string;
  reminded_at: string | null;
}

export interface RefusedLine {
  id: string;
  source: string;
  outcome: Outcome;
  reason: string;
  at: string;
  first_at: string;
  count: number;
  request_hash: string;
  event_ids: string[];
}

export interface RefusedFacts {
  /** How many were refused in the time and sources asked for, by outcome. */
  totals: Partial<Record<Outcome, number>>;
  /** The lines that a source keeps of each outcome. */
  kept: number;
}

export const WEBHOOKS = ["webhook-sources"] as const;
export const sourcePath = (name: string) => `/webhooks/sources/${encodeURIComponent(name)}`;

const LOOKS_AGAIN = 30_000;

export const useSources = (state: ListState) =>
  useServerList<ListedSource, { need_attention: number }>({ queryKey: [...WEBHOOKS, "listed"], path: "/webhooks/list", state, admin: true, people: ["created_by"], refetchInterval: LOOKS_AGAIN });

/** The sources somebody has to act on, whatever the list is narrowed to. */
export const useSourcesInTrouble = () =>
  useQuery({
    queryKey: [...WEBHOOKS, "listed", "trouble"],
    queryFn: () => apiFetch<{ items: ListedSource[]; total: number }>("/webhooks/list?f.attention=yes&per_page=200"),
    refetchInterval: LOOKS_AGAIN,
  });

export const useRefused = (state: ListState) =>
  useServerList<RefusedLine, RefusedFacts>({ queryKey: [...WEBHOOKS, "refused"], path: "/webhooks/refused", state, admin: true, refetchInterval: LOOKS_AGAIN });

export const useSourcePage = (name: string) =>
  useQuery({ queryKey: [...WEBHOOKS, "page", name], queryFn: () => apiFetch<SourcePage>(`${sourcePath(name)}/page`), refetchInterval: LOOKS_AGAIN });

/** Everything that shows how a source stands is read again. */
export function useSourcesChanged() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: WEBHOOKS });
}

const put = <T,>(path: string, body: object) => apiFetch<T>(path, { method: "PUT", body: JSON.stringify(body) });

/** Turning on opens the mailbox or the database first, and says why when it cannot. */
export const setEnabled = (name: string, enabled: boolean) => put<ListedSource>(`${sourcePath(name)}/enabled`, { enabled });

export function useSetEnabled() {
  const changed = useSourcesChanged();
  return useMutation({ mutationFn: ({ name, enabled }: { name: string; enabled: boolean }) => setEnabled(name, enabled), onSettled: () => changed() });
}

/** After how many minutes people are told. 0: never. null: the time that holds for every source. */
export const setSilence = (name: string, minutes: number | null) => put<ListedSource & { before: { minutes: number | null } }>(`${sourcePath(name)}/silence`, { minutes });

export function useSetSilence() {
  const changed = useSourcesChanged();
  return useMutation({ mutationFn: ({ name, minutes }: { name: string; minutes: number | null }) => setSilence(name, minutes), onSettled: () => changed() });
}

export function useRemind(name: string) {
  const changed = useSourcesChanged();
  return useMutation({ mutationFn: () => apiFetch<{ to: string; at: string }>(`${sourcePath(name)}/remind`, { method: "POST" }), onSettled: () => changed() });
}

export function useDeleteSource() {
  const changed = useSourcesChanged();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => apiFetch<void>(sourcePath(name), { method: "DELETE" }),
    onSettled: () => Promise.all([changed(), qc.invalidateQueries({ queryKey: ["scratch-tables"] })]),
  });
}

/** Goes through every file a source holds and adds what its table does not have. */
export function useFindMissing(name: string) {
  const changed = useSourcesChanged();
  return useMutation({ mutationFn: () => apiFetch<void>(`${sourcePath(name)}/sync-partitions`, { method: "POST" }), onSettled: () => changed() });
}

const MOST_OFFERED = 50;

/** The sources whose name or what they read has these words, to choose one. */
export const findSources = (text: string, signal: AbortSignal) =>
  apiFetch<{ items: ListedSource[]; total: number }>(`/webhooks/list?${new URLSearchParams({ per_page: String(MOST_OFFERED), ...(text.trim() ? { q: text.trim() } : { sort: "name" }) })}`, { signal });

/** How many sources there are, whatever is narrowed. */
export const useSourceTotal = () =>
  useQuery({ queryKey: [...WEBHOOKS, "listed", "total"], queryFn: () => apiFetch<{ all: number }>("/webhooks/list?per_page=1"), select: (d) => d.all });

/** Every source, for a choice that names one. */
export const useWebhookSources = () =>
  useQuery({ queryKey: [...WEBHOOKS, "all"], queryFn: () => apiFetch<{ sources: WebhookSource[] }>("/webhooks/sources") });
