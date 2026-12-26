import { useMutation, useQuery } from "@tanstack/react-query";

import { basedOn } from "@/api/changes";
import { apiFetch } from "../client";
import type { WebhookAuthInput, WebhookConfig, WebhookIMAP, WebhookSource, WebhookSourceInput } from "../types";
import { sourcePath, useSourcesChanged, WEBHOOKS } from "./webhookList";

// Adding and changing a webhook source, and trying it before it is saved
// (#3491 to #3493, internal/admin/webhooktryapi).

export interface SourceName {
  available: boolean;
  reason?: string;
  path?: string;
  table?: string;
}

/** Whether a new source can have the name, and its address and table then. */
export const useSourceName = (name: string, connection: string) =>
  useQuery({
    queryKey: [...WEBHOOKS, "name", name, connection],
    queryFn: ({ signal }) => apiFetch<SourceName>(`/webhooks/name-available?${new URLSearchParams({ name, ...(connection ? { connection } : {}) })}`, { signal }),
    enabled: name !== "",
    gcTime: 0,
  });

export interface StoreConnection {
  name: string;
  description?: string;
  can_store: boolean;
  why?: string;
}

/** The Trino connections, those that can keep events first. */
export const useStoreConnections = (enabled = true) =>
  useQuery({
    queryKey: [...WEBHOOKS, "store-connections"],
    queryFn: () => apiFetch<{ items: StoreConnection[] | null }>("/webhooks/connections").then((a) => a.items ?? []),
    enabled,
  });

export interface StoreCheck {
  works: boolean;
  why?: string;
  details?: string;
}

/** Makes test tables on a connection and removes them again. */
export const useCheckStore = () => useMutation({ mutationFn: (name: string) => apiFetch<StoreCheck>(`/webhooks/connections/${encodeURIComponent(name)}/check`, { method: "POST" }) });

export type SignatureFit = Pick<WebhookAuthInput, "preset" | "algorithm" | "signature_header" | "encoding" | "prefix" | "signed" | "timestamp_header" | "id_header" | "header_format" | "secret_encoding">;

export interface TriedEvent {
  event_id: string;
  event_type: string;
  key: string;
  payload: unknown;
}

export interface TriedRequest {
  state: "accepted" | "refused" | "no_secret" | "setup_check";
  reason?: string;
  /** Settings that the signature of the example does fit. */
  fits?: SignatureFit;
  events: TriedEvent[] | null;
  total: number;
  events_error?: string;
  age_checked: boolean;
}

export interface ExampleInput {
  /** A saved source, whose stored secret is used while none is entered. */
  source?: string;
  request: string;
  auth: WebhookAuthInput;
  config: Pick<WebhookConfig, "split" | "event_id_path" | "event_type_path" | "key_path" | "handshake" | "challenge_field" | "max_body_bytes">;
}

/**
 * What would become of an example request. It holds what a person pasted and a
 * secret, so it is asked again each time and not kept.
 */
export const tryRequest = (body: ExampleInput, signal?: AbortSignal) => apiFetch<TriedRequest>("/webhooks/try/request", { method: "POST", body: JSON.stringify(body), signal });

export interface MailboxInput {
  source?: string;
  username: string;
  password?: string;
  imap: WebhookIMAP;
}

export interface MailboxLook {
  state: "works" | "refused" | "down" | "enter_again" | "waiting";
  message?: string;
  folders: { name: string; messages: number }[] | null;
  more_folders: boolean;
  /** The name the mail server signs its checks with, seen in `in` of `of` messages. */
  server_name: { name: string; in: number; of: number };
  server_name_certain: boolean;
}

export const useLookIntoMailbox = () => useMutation({ mutationFn: (body: MailboxInput) => apiFetch<MailboxLook>("/webhooks/try/mailbox", { method: "POST", body: JSON.stringify(body) }) });

export interface DatabaseTable {
  name: string;
  outbox: boolean;
  usable: boolean;
  waiting?: { rows: number; more: boolean; oldest: string | null } | null;
  why?: string;
}

/** The tables of an application's database, those the portal can read first. */
export const useDatabaseTables = (connection: string) =>
  useQuery({
    queryKey: [...WEBHOOKS, "tables", connection],
    queryFn: () => apiFetch<{ items: DatabaseTable[] | null; more: boolean }>(`/webhooks/databases/${encodeURIComponent(connection)}/tables`).then((a) => ({ ...a, items: a.items ?? [] })),
    enabled: connection !== "",
    retry: false,
  });

export const readSource = (name: string) => apiFetch<{ source: WebhookSource }>(sourcePath(name)).then((a) => a.source);

/** Adds a source, or changes the one that was opened with `version`. */
export function useSaveSource() {
  const changed = useSourcesChanged();
  return useMutation({
    mutationFn: ({ name, version, body }: { name: string; version?: string; body: WebhookSourceInput }) =>
      version === undefined
        ? apiFetch<WebhookSource>("/webhooks/sources", { method: "POST", body: JSON.stringify(body) })
        : apiFetch<WebhookSource>(sourcePath(name), { method: "PUT", body: JSON.stringify(body), headers: basedOn(version) }),
    onSuccess: () => { void changed(); },
  });
}
