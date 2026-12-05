import { keepPreviousData, useQueries, useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// --- Platform settings (SMTP, #631) ---

// SMTPSettings is the stored SMTP configuration as returned by the server.
// The password is never returned; password_set reports whether one is stored.
export interface SMTPSettings {
  enabled: boolean;
  host: string;
  port: number;
  username: string;
  password_set: boolean;
  from: string;
  from_name: string;
  tls_mode: string;
  updated_by?: string;
  updated_at?: string;
  // warnings describes accepted-but-hazardous combinations in the stored
  // configuration, e.g. credentials configured with TLS off (#1072). Absent
  // when the stored configuration raises none.
  warnings?: string[];
}

// SMTPSettingsInput is the PUT body. The password field is write-only:
// an empty password keeps the stored one.
export interface SMTPSettingsInput {
  enabled: boolean;
  host: string;
  port: number;
  username: string;
  password: string;
  from: string;
  from_name: string;
  tls_mode: string;
}

export function useSMTPSettings() {
  return useQuery({
    queryKey: ["settings", "smtp"],
    queryFn: () => apiFetch<SMTPSettings>("/settings/smtp"),
  });
}

export function useSetSMTPSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: SMTPSettingsInput) =>
      apiFetch<SMTPSettings>("/settings/smtp", {
        method: "PUT",
        body: JSON.stringify(input),
      }),
    // Seed the cache from the response so the form re-syncs to the stored
    // state (e.g. password_set flipping true) without a refetch round-trip.
    onSuccess: (data) => {
      qc.setQueryData(["settings", "smtp"], data);
    },
  });
}

// SMTPRecipientStatus reports whether a test-send target has opted out of
// notification emails (#1022). Informational only; a test still sends.
export interface SMTPRecipientStatus {
  to: string;
  opted_out: boolean;
}

// useSMTPRecipientStatus checks the opt-out state of a test-send target. It
// only fires for a plausible address, so keystrokes short of one cost nothing.
export function useSMTPRecipientStatus(to: string) {
  const plausible = /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(to);
  return useQuery({
    queryKey: ["settings", "smtp", "recipient-status", to],
    queryFn: () =>
      apiFetch<SMTPRecipientStatus>(
        `/settings/smtp/recipient-status?to=${encodeURIComponent(to)}`,
      ),
    enabled: plausible,
  });
}

export function useSendTestEmail() {
  return useMutation({
    mutationFn: (to: string) =>
      apiFetch<{ status: string; to: string }>("/settings/smtp/test", {
        method: "POST",
        body: JSON.stringify({ to }),
      }),
  });
}

// --- Who an alert tells (#2909) ---

// AlertRecipients is who one alert is sent to: addresses, personas (each
// member when it is sent) and notification channels. Every alert's settings
// carry it as `recipients`; the server reads a list left out of a PUT as the
// stored one, and serves each as [], never null.
export interface AlertRecipients {
  people: string[];
  personas: string[];
  channels: string[];
}

export const NO_RECIPIENTS: AlertRecipients = { people: [], personas: [], channels: [] };

// Bounds on one alert's recipients, as pkg/notification enforces them.
export const MAX_ALERT_PEOPLE = 50;
export const MAX_ALERT_PERSONAS = 20;
export const MAX_ALERT_CHANNELS = 10;

/** recipientsOf reads a served routing, tolerating a missing one or list. */
export function recipientsOf(r?: Partial<AlertRecipients> | null): AlertRecipients {
  return { people: r?.people ?? [], personas: r?.personas ?? [], channels: r?.channels ?? [] };
}

/** PersonaOption is one persona an alert may name, with how many people it reaches now. */
export interface PersonaOption {
  name: string;
  display_name: string;
  people: number;
}

// RecipientsView is who a routing tells now, and what is wrong with any
// recipient it names.
export interface RecipientsView {
  people: string[];
  channels: number;
  persona_options: PersonaOption[];
  unknown_personas: string[];
  empty_personas: string[];
  unknown_channels: string[];
  disabled_channels: string[];
  no_account: string[];
}

/** useAlertRecipients previews who a routing tells now; nothing is stored or sent. */
export function useAlertRecipients(to: AlertRecipients) {
  return useQuery({
    queryKey: ["settings", "alert-recipients", to],
    queryFn: () =>
      apiFetch<RecipientsView>("/settings/alert-recipients/resolve", {
        method: "POST",
        body: JSON.stringify(to),
      }),
    placeholderData: keepPreviousData,
  });
}

// --- Knowledge review-queue staleness alert (#803) ---

// ReviewQueueAlertSettings is one review queue's stored alert configuration. A
// threshold of 0 disables that condition; warnings describe a configuration
// that saves cleanly but delivers nothing.
export interface ReviewQueueAlertSettings {
  enabled: boolean;
  pending_threshold: number;
  oldest_pending_days: number;
  cooldown_hours: number;
  /** Who the alert tells (#2909). */
  recipients: AlertRecipients;
  updated_by?: string;
  updated_at?: string;
  warnings?: string[];
}

// ReviewQueueAlertInput is the PUT body: the same fields without the
// server-owned audit columns and warnings.
export type ReviewQueueAlertInput = Omit<
  ReviewQueueAlertSettings,
  "updated_by" | "updated_at" | "warnings"
>;

// ReviewAlertQueue is the settings path segment of one review queue. Both
// queues are the same mechanism with their own thresholds and recipients
// (#803, #2437), so they are one pair of hooks over a queue rather than two
// copies of it.
export type ReviewAlertQueue = "review-queue-alert" | "approval-queue-alert";

export function useReviewAlert(queue: ReviewAlertQueue) {
  return useQuery({
    queryKey: ["settings", queue],
    queryFn: () => apiFetch<ReviewQueueAlertSettings>(`/settings/${queue}`),
  });
}

export function useSetReviewAlert(queue: ReviewAlertQueue) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: ReviewQueueAlertInput) =>
      apiFetch<ReviewQueueAlertSettings>(`/settings/${queue}`, {
        method: "PUT",
        body: JSON.stringify(input),
      }),
    // The PUT answers with the stored state (recipients normalized, warnings
    // re-evaluated), so seed the cache from it rather than refetching.
    onSuccess: (data) => {
      qc.setQueryData(["settings", queue], data);
    },
  });
}

// --- Connection-revocation alert (#1694) ---

// ConnectionAlertSettings is the stored configuration for the alert raised
// when an upstream rejects a connection's refresh and the platform discards
// the credential. Recipients are the escalation only: the person who
// authorized the connection is told regardless, and an empty list is the
// default rather than a misconfiguration.
export interface ConnectionAlertSettings {
  enabled: boolean;
  escalate_after_hours: number;
  /** Who a revocation escalates to (#2909); the person who authorized the connection is told regardless. */
  recipients: AlertRecipients;
  updated_by?: string;
  updated_at?: string;
  warnings?: string[];
}

// ConnectionAlertInput is the PUT body: the same fields without the
// server-owned audit columns and warnings.
export type ConnectionAlertInput = Omit<
  ConnectionAlertSettings,
  "updated_by" | "updated_at" | "warnings"
>;

export function useConnectionAlert() {
  return useQuery({
    queryKey: ["settings", "connection-alert"],
    queryFn: () => apiFetch<ConnectionAlertSettings>("/settings/connection-alert"),
  });
}

export function useSetConnectionAlert() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: ConnectionAlertInput) =>
      apiFetch<ConnectionAlertSettings>("/settings/connection-alert", {
        method: "PUT",
        body: JSON.stringify(input),
      }),
    // The PUT answers with the stored state (recipients normalized, warnings
    // re-evaluated), so seed the cache from it rather than refetching.
    onSuccess: (data) => {
      qc.setQueryData(["settings", "connection-alert"], data);
    },
  });
}

// --- Scheduled-run failure alert (#1724) ---

// ScriptRunAlertSettings names who else is told of a failed scheduled run of
// any managed script, beside its owner, who always is (#2909).
export interface ScriptRunAlertSettings {
  recipients: AlertRecipients;
  updated_by?: string;
  updated_at?: string;
}

const scriptRunAlertKey = ["settings", "script-run-alert"];

export function useScriptRunAlert() {
  return useQuery({
    queryKey: scriptRunAlertKey,
    queryFn: () => apiFetch<ScriptRunAlertSettings>("/settings/script-run-alert"),
  });
}

export function useSetScriptRunAlert() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: { recipients: AlertRecipients }) =>
      apiFetch<ScriptRunAlertSettings>("/settings/script-run-alert", {
        method: "PUT",
        body: JSON.stringify(input),
      }),
    onSuccess: (data) => {
      qc.setQueryData(scriptRunAlertKey, data);
    },
  });
}

// --- Notification channels (#1720) ---

// NotificationChannel is one operator-configured destination. It carries no
// credential: the three HTTP kinds name an api connection, and what
// authorizes a post is that connection's credential, held and encrypted
// there.
export interface NotificationChannel {
  name: string;
  kind: string;
  description?: string;
  enabled: boolean;
  connection?: string;
  target?: string;
  recipients?: string[];
  mode: string;
  repeat_after: string;
  max_per_hour: number;
  // format is a webhook channel's payload, "text" or "json"; absent for the
  // other kinds.
  format?: string;
  // delivery_list is an email channel kept as a fixed list of outside
  // mailboxes (#2743): every address gets every message, with no
  // unsubscribe. Absent from a server that predates it.
  delivery_list?: boolean;
  // reply_to is an email channel's default Reply-To (#2903); absent when it
  // has none.
  reply_to?: string;
  // opted_out names an ordinary email channel's recipients who turned email
  // notifications off and are sent nothing it carries (#2743).
  opted_out?: string[];
  created_by?: string;
  updated_at?: string;
  // Warnings report a channel that saves cleanly but cannot deliver, such as
  // one naming a connection nothing serves.
  warnings?: string[];
}

// NotificationChannelInput is the PUT body. The name is the path, not a
// field, so a body cannot rename the channel it is addressed to.
export interface NotificationChannelInput {
  kind: string;
  description?: string;
  enabled?: boolean;
  connection?: string;
  target?: string;
  recipients?: string[];
  mode?: string;
  repeat_after?: string;
  max_per_hour?: number;
  format?: string;
  delivery_list?: boolean;
  reply_to?: string;
}

// NotificationChannelList is the collection response: the channels, and the
// kinds this deployment can deliver to.
export interface NotificationChannelList {
  channels: NotificationChannel[];
  kinds: string[];
}

// NotificationChannelTestResult is what the channel's upstream answered.
export interface NotificationChannelTestResult {
  delivered: boolean;
  detail: string;
}

// NotificationChannelStatus is what one channel has done recently, beside its
// hourly cap.
export interface NotificationChannelStatus {
  name: string;
  last_delivered_at?: string;
  last_error?: string;
  last_error_at?: string;
  sent_last_hour: number;
  max_per_hour: number;
  pending: number;
  suppressed: number;
}

const channelsKey = ["settings", "notification-channels"];

// useNotificationChannelStatus reads one channel's recent activity. It is
// refetched on the listing's key so a save or a test refreshes it too.
export function useNotificationChannelStatus(name: string) {
  return useQuery(notificationChannelStatusQuery(name));
}

// notificationChannelStatusQuery is the query one channel's status is read
// by, shared by the channel's own row and the settings nav's failing mark.
export function notificationChannelStatusQuery(name: string) {
  return {
    queryKey: [...channelsKey, name, "status"],
    queryFn: () =>
      apiFetch<NotificationChannelStatus>(
        `/notification-channels/${encodeURIComponent(name)}/status`,
      ),
  };
}

// useFailingChannelCount is how many channels' most recent delivery attempt
// failed, which the settings nav marks (#2093).
export function useFailingChannelCount(): number {
  const { data } = useNotificationChannels();
  const statuses = useQueries({
    queries: (data?.channels ?? []).map((ch) => notificationChannelStatusQuery(ch.name)),
  });
  return statuses.filter((q) => q.data && lastDeliveryFailed(q.data)).length;
}

// lastDeliveryFailed reports whether a channel's most recent delivery attempt
// failed: an error newer than its last delivery.
export function lastDeliveryFailed(st: NotificationChannelStatus): boolean {
  if (!st.last_error_at) return false;
  if (!st.last_delivered_at) return true;
  return new Date(st.last_error_at) > new Date(st.last_delivered_at);
}

export function useNotificationChannels() {
  return useQuery({
    queryKey: channelsKey,
    queryFn: () => apiFetch<NotificationChannelList>("/notification-channels"),
  });
}

export function useSetNotificationChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, input }: { name: string; input: NotificationChannelInput }) =>
      apiFetch<NotificationChannel>(`/notification-channels/${encodeURIComponent(name)}`, {
        method: "PUT",
        body: JSON.stringify(input),
      }),
    // The listing is refetched rather than patched: the PUT answers with one
    // channel, and a create has to appear in name order among the others.
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelsKey });
    },
  });
}

export function useDeleteNotificationChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) =>
      apiFetch<void>(`/notification-channels/${encodeURIComponent(name)}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelsKey });
    },
  });
}

// useTestNotificationChannel posts a test message through the channel's own
// transport. It is not a mutation of anything stored, so nothing is
// invalidated: what comes back is the upstream's answer, which the editor
// shows as it was given.
export function useTestNotificationChannel() {
  return useMutation({
    mutationFn: (name: string) =>
      apiFetch<NotificationChannelTestResult>(
        `/notification-channels/${encodeURIComponent(name)}/test`,
        { method: "POST" },
      ),
  });
}
