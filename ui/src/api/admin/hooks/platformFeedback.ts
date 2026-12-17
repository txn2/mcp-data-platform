import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch, apiFetchRaw } from "../client";
import type { AlertRecipients } from "./settings";

// Platform feedback (#2820, #2885): what agents report the platform could not
// do for them (blocked) and what they propose would make them faster or more
// capable (improvement), the settings that let them post, the posts an
// administrator reads and answers, and how often agents were prompted to post.

export type PlatformFeedbackStatus = "open" | "planned" | "done" | "declined";

export const PLATFORM_FEEDBACK_STATUSES: PlatformFeedbackStatus[] = ["open", "planned", "done", "declined"];

/** The two kinds of post (#2885). */
export type PlatformFeedbackKind = "blocked" | "improvement";

/** What an improvement claims it would buy, in the order the ranked list prefers. */
export type PlatformFeedbackBenefitKind = "possible" | "fewer_steps" | "fewer_calls" | "fewer_tokens";

/** The prompt periods the Prompts and posts tab offers, in days. */
export const PLATFORM_FEEDBACK_PROMPT_PERIODS = [7, 30, 90] as const;

export interface PlatformFeedbackSettings {
  enabled: boolean;
  /** Who a new post is sent to (#2909). */
  recipients: AlertRecipients;
  /** Personas that may post; empty is every persona except service accounts. */
  personas: string[];
  session_limit: number;
  persona_daily_limit: number;
}

export interface PlatformFeedbackSettingsView extends PlatformFeedbackSettings {
  updated_by?: string;
  updated_at?: string;
}

export interface PlatformFeedbackItem {
  id: string;
  kind: PlatformFeedbackKind;
  trying_to: string;
  blocked_by: string;
  tool: string;
  suggestion: string;
  /** An improvement's fields (#2885). */
  observed?: string;
  proposal?: string;
  benefit?: string;
  benefit_kind?: PlatformFeedbackBenefitKind | "";
  status: PlatformFeedbackStatus;
  /** The release a done item shipped in. */
  status_release?: string;
  /** Why a declined item was declined. */
  status_reason?: string;
  /** Who last set the status, and when (#3109). */
  status_changed_by?: string;
  status_changed_at?: string;
  report_count: number;
  /** How many distinct personas and sessions reported it. */
  personas: number;
  sessions: number;
  created_at: string;
  last_reported_at: string;
}

export interface PlatformFeedbackStats {
  /** Open blocked posts. */
  open: number;
  improvements_open: number;
  reports_this_week: number;
  refused_this_week: number;
  /** Deliveries that failed and have not been made since, and the posts they are of. */
  delivery_failures: number;
  blocked_failed: number;
  improvements_failed: number;
  /** Results that carried a prompt to post, this week. */
  prompts_this_week: number;
}

/** A status change: a release for done, a reason for declined. */
export interface PlatformFeedbackStatusChange {
  status: PlatformFeedbackStatus;
  release?: string;
  reason?: string;
}

/** The prompts each kind counts. */
export interface PlatformFeedbackPromptKinds {
  refusal: number;
  missing: number;
  gate: number;
  pattern: number;
}

/** One persona's prompts shown and posts made over a period. */
export interface PlatformFeedbackPersonaPrompts {
  persona: string;
  prompts: PlatformFeedbackPromptKinds;
  shown: number;
  posts: number;
}

export interface PlatformFeedbackPrompts {
  days: number;
  personas: PlatformFeedbackPersonaPrompts[];
}

export interface PlatformFeedbackList {
  posts: PlatformFeedbackItem[];
  total: number;
  stats: PlatformFeedbackStats;
  facets: PlatformFeedbackFacets;
}

/** A kind's posts by status and every tool they name, whatever the filter (#2923). */
export interface PlatformFeedbackFacets extends Record<PlatformFeedbackStatus, number> {
  tools: string[];
}

export interface PlatformFeedbackReport {
  persona: string;
  calls: string[] | null;
  reported_at: string;
}

export interface PlatformFeedbackDelivery {
  channel: string;
  /** The notification's state: pending, sending, sent or failed. */
  status: string;
  attempts: number;
  last_error?: string;
  sent_at?: string;
}

export interface PlatformFeedbackDetail extends PlatformFeedbackItem {
  reports: PlatformFeedbackReport[];
  deliveries: PlatformFeedbackDelivery[];
}

export interface PlatformFeedbackFilter {
  kind?: PlatformFeedbackKind;
  /** Order by demand: reports, personas, sessions, then the benefit claimed. */
  rank?: boolean;
  status?: string;
  tool?: string;
  q?: string;
  /** Only posts with a delivery that has not been made. */
  deliveryFailed?: boolean;
  limit?: number;
  offset?: number;
}

// noContent sends a change the server answers with 204, and throws the
// server's refusal.
async function noContent(path: string, method: string, body: unknown): Promise<void> {
  const res = await apiFetchRaw(path, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    const b = (await res.json().catch(() => ({}))) as { detail?: string };
    throw new Error(b.detail || `request failed: ${res.status}`);
  }
}

const SETTINGS = ["settings", "platform-feedback"] as const;
const SETTINGS_PATH = "/settings/platform-feedback";
const POSTS = ["platform-feedback"] as const;
const POSTS_PATH = "/platform-feedback";

export function usePlatformFeedbackSettings() {
  return useQuery({
    queryKey: SETTINGS,
    queryFn: () => apiFetch<PlatformFeedbackSettingsView>(SETTINGS_PATH),
  });
}

export function useSetPlatformFeedbackSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: PlatformFeedbackSettings) =>
      apiFetch<PlatformFeedbackSettingsView>(SETTINGS_PATH, { method: "PUT", body: JSON.stringify(input) }),
    onSuccess: (data) => qc.setQueryData(SETTINGS, data),
  });
}

export function usePlatformFeedbackList(filter: PlatformFeedbackFilter = {}) {
  const params = new URLSearchParams();
  if (filter.kind) params.set("kind", filter.kind);
  if (filter.rank) params.set("rank", "true");
  if (filter.status) params.set("status", filter.status);
  if (filter.tool) params.set("tool", filter.tool);
  if (filter.q) params.set("q", filter.q);
  if (filter.deliveryFailed) params.set("delivery", "failed");
  if (filter.limit) params.set("limit", String(filter.limit));
  if (filter.offset) params.set("offset", String(filter.offset));
  const qs = params.toString();
  return useQuery({
    queryKey: [...POSTS, "list", filter],
    queryFn: () => apiFetch<PlatformFeedbackList>(`${POSTS_PATH}${qs ? `?${qs}` : ""}`),
  });
}

export function usePlatformFeedbackPost(id: string) {
  return useQuery({
    queryKey: [...POSTS, "post", id],
    queryFn: () => apiFetch<PlatformFeedbackDetail>(`${POSTS_PATH}/${encodeURIComponent(id)}`),
  });
}

// useSetPlatformFeedbackStatus sets a post's status. The route answers the post
// as stored (#3109), so the open post and every loaded list row show the answer
// at once, without waiting on a read. The lists on screen are then read again:
// which posts a status filter holds, and the counts beside it, are the
// server's to compute.
export function useSetPlatformFeedbackStatus(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (change: PlatformFeedbackStatusChange) =>
      apiFetch<PlatformFeedbackDetail>(`${POSTS_PATH}/${encodeURIComponent(id)}/status`, {
        method: "PUT",
        body: JSON.stringify(change),
      }),
    onSuccess: (stored) => {
      qc.setQueryData([...POSTS, "post", id], stored);
      const { reports: _reports, deliveries: _deliveries, ...item } = stored;
      qc.setQueriesData<PlatformFeedbackList>({ queryKey: [...POSTS, "list"] }, (page) =>
        page && { ...page, posts: page.posts.map((p) => (p.id === id ? { ...p, ...item } : p)) },
      );
      void qc.invalidateQueries({ queryKey: [...POSTS, "list"] });
    },
  });
}

/** How often agents of each persona were prompted to post, and posted, over days. */
export function usePlatformFeedbackPrompts(days: number) {
  return useQuery({
    queryKey: [...POSTS, "prompts", days],
    queryFn: () => apiFetch<PlatformFeedbackPrompts>(`${POSTS_PATH}/prompts?days=${days}`),
  });
}

export function useResendPlatformFeedback(id: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (channel: string) =>
      noContent(`${POSTS_PATH}/${encodeURIComponent(id)}/resend`, "POST", { channel }),
    onSuccess: () => qc.invalidateQueries({ queryKey: [...POSTS, "post", id] }),
  });
}
