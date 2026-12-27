import type { BenefitKind, Post, PostKind, PostStatus } from "@/api/admin/hooks/platformFeedback";
import { toAddress, type ListState } from "@/lib/list";
import type { Tone } from "@/lib/status";

// The parts of Platform feedback, their addresses, and the words of a post.

export type Go = (path: string, opts?: { replace?: boolean }) => void;

export const BASE = "/admin/platform-feedback";
export const SETTINGS = "/admin/settings/platform-feedback";
export const ASKED = `${BASE}/asked`;
export const LISTS: Record<PostKind, { name: string; path: string }> = {
  blocked: { name: "Blocked", path: BASE },
  improvement: { name: "Improvements", path: `${BASE}/improvements` },
};
/** The parts of the page, as its tabs name them. */
export const FEEDBACK_TABS: { label: string; path: string; kind?: PostKind }[] = [
  { label: LISTS.blocked.name, path: LISTS.blocked.path, kind: "blocked" },
  { label: LISTS.improvement.name, path: LISTS.improvement.path, kind: "improvement" },
  { label: "Feedback requests", path: ASKED },
];

export const STATUS: Record<PostStatus, { word: string; tone: Tone }> = {
  open: { word: "Open", tone: "wait" },
  planned: { word: "Planned", tone: "wait" },
  done: { word: "Shipped", tone: "ok" },
  declined: { word: "Declined", tone: "off" },
};
export const STATUSES = Object.keys(STATUS) as PostStatus[];

export const BENEFIT: Record<BenefitKind, string> = {
  possible: "New capability", fewer_steps: "Fewer steps", fewer_calls: "Fewer calls", fewer_tokens: "Fewer tokens",
};
export const sayBenefit = ({ benefit_kind: kind }: Post): string => (kind ? BENEFIT[kind] : "Not specified");

/** "Shipped in v1.196.0" */
export const sayStatus = ({ status, status_release: release }: Post): string => (status === "done" && release ? `Shipped in ${release}` : STATUS[status].word);

const oneLine = (text = "") => text.replace(/\s+/g, " ").trim();
/** What a post says first, on one line: what the agent was trying to do, or what it noticed. */
export const titleOf = (p: Post): string => oneLine(p.kind === "blocked" ? p.trying_to : p.observed) || "No text";
export const secondOf = (p: Post): string => oneLine(p.kind === "blocked" ? p.blocked_by : p.proposal);

/** "Blocked on trino_export", "Improvement to save_asset" */
export function headingOf({ kind, tool }: Post): string {
  if (kind === "blocked") return tool ? `Blocked on ${tool}` : "Blocked";
  return tool ? `Improvement to ${tool}` : "Improvement";
}

/** Every status, where an address names none: the open ones are shown then. */
export const EVERY = "all";
const isStatus = (value: string): value is PostStatus => value in STATUS;

/** Which status a list shows. */
export function statusOf(state: ListState): PostStatus | typeof EVERY {
  const asked = state.filters.st?.[0] ?? "open";
  return isStatus(asked) ? asked : EVERY;
}

/** What the server is asked for: one kind, and one status or all. */
export function askedOf(state: ListState, kind: PostKind): ListState {
  const status = statusOf(state);
  return { ...state, filters: { ...state.filters, kind: [kind], st: status === EVERY ? [] : [status] } };
}

/** A list as an address. The open posts need not be said. */
export function plain(state: ListState): ListState {
  const { kind: _kind, ...filters } = state.filters;
  return { ...state, filters: { ...filters, st: statusOf(state) === "open" ? [] : [statusOf(state)] } };
}

/** The address of one post, with the list it was opened from. */
export const postPath = (id: string, kind: PostKind, state: ListState): string => `${BASE}/${encodeURIComponent(id)}${toAddress({ ...state, page: 1, view: null, filters: { ...state.filters, kind: [kind], st: [statusOf(state)] } })}`;

/** The blocked posts, or the improvements, that agents of a persona reported. */
export function reportedBy(kind: PostKind, persona: string): string {
  const q = new URLSearchParams({ "f.st": EVERY });
  for (const one of persona.split("+")) q.append("f.persona", one);
  return `${LISTS[kind].path}?${q}`;
}
